// watchdog.go: the watchdogs (check, plan, decide, judge, sample) over the agents herdr reports.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"sort"
	"strings"
	"time"

	"obor/internal/agents"
)

// check is one decision over the project (full: a tick's or a connect's, counted for the tests, which scans its lanes
// first; else the refresher's, on the table it just scanned for the pane events and own operations that marked it:
// lanescan.go). It asks herdr about the agents whose idle timers are due and records the facts due. Only the
// steps that decide hold mu.
func (a *App) check(ctx context.Context, full bool) {
	a.mu.Lock()
	if !a.connected {
		a.mu.Unlock()
		return
	}
	p := a.p
	if p != nil {
		a.reconcile(p)
	}
	a.mu.Unlock()
	if p != nil {
		if full {
			a.scan(ctx, p)
		}
		a.decideLanes(ctx, p)
	}
	a.mu.Lock()
	if full {
		a.checks++
	}
	a.mu.Unlock()
	a.wake()
}

// decideLanes decides on p's lane table as last scanned: it asks herdr about the agents whose idle timers are due and
// records the facts due. A table that is no observation (its scan failed, or it is older than lanesBound) is not
// decided on, and every open task's elapsed-time baselines drop (forget): no time it did not observe counts. Each pane
// is sampled as its agent's readers take it (sessionPane: the recorded session's transcript and kind).
func (a *App) decideLanes(ctx context.Context, p *proj) {
	now := a.opt.Now()
	a.mu.Lock()
	ls, ok := p.scan.observed(now, a.lanesBound())
	if !ok {
		for _, w := range p.tasks {
			w.forget()
		}
		a.mu.Unlock()
		return
	}
	if p.folded.lr.err != nil { // the last write of the lanes table failed: again
		if err := p.syncLanes(); err != nil {
			a.logf("lanes table of %s: %v", p.root, err)
		}
	}
	ask := a.plan(p, ls, now)
	panes := map[string]evidencePane{}
	for _, o := range ask {
		pane, kind := p.sessionPane(o)
		var since time.Time
		if seen := a.obs[o.ID]; seen != nil {
			since = seen.since
		}
		panes[o.ID] = evidencePane{pane: pane, kind: kind, since: since}
	}
	a.mu.Unlock()
	ev := map[string]*evidence{}
	for _, o := range ask {
		ep := panes[o.ID]
		e := a.evidence(ctx, p, ep)
		if p.turnsRead(o.Agent) {
			e.turn, e.turned = a.activity.Turn(p.kind(ep.kind), ep.pane, ep.pane.Transcript)
		}
		ev[o.ID] = e
	}
	a.mu.Lock()
	a.decide(p, ev, now)
	a.mu.Unlock()
}

// openTasks is p's open tasks, sorted.
func (p *proj) openTasks() []string {
	tasks := make([]string, 0, len(p.tasks))
	for task := range p.tasks {
		tasks = append(tasks, task)
	}
	sort.Strings(tasks)
	return tasks
}

// plan installs the lanes read and observes each open task's agent (a task on an unknown lane: none, its
// baselines dropped): another agent or pane, none, or a status that is not ready resets the stall timer (see
// sample). It is the panes to sample: every ready agent with an open task, at every check; a blocked one while its
// needs-you is not in force, for the question it shows; and a stopped or interrupted worker whose next turn its
// transcript tells whatever its status (turnWaits: its next turn ends the stop or the wait, turnStop).
func (a *App) plan(p *proj, ls []port.Lane, now time.Time) []port.Pane {
	var ask []port.Pane
	p.setLanes(ls)
	a.reconcile(p) // the lanes' agents are candidates
	for _, task := range p.openTasks() {
		w := p.tasks[task]
		if w.unread() { // no observation: its facts stay, no time counts until a read succeeds
			w.forget()
			continue
		}
		at, _ := a.agentOf(p, w.lane)
		if at.State != Identified {
			w.quietSince, w.seenWrite = time.Time{}, time.Time{}
			if (w.agent.ID != "" || at.State == Ambiguous) && w.lost.IsZero() {
				w.lost = now
			}
			continue
		}
		pane := at.Pane
		if pane.ID != w.agent.ID || pane.Agent != w.agent.Agent {
			w.quietSince, w.seenWrite = time.Time{}, time.Time{}
		}
		w.agent, w.lost = pane, time.Time{}
		switch {
		case Ready(pane.Status):
			ask = append(ask, pane)
			continue
		case pane.Status == "blocked":
			w.quietSince, w.seenWrite = time.Time{}, time.Time{}
			// The needs-you is due at once (judge), its question read from the pane: ask only while there is none
			// to record, or for the turn that ends a stopped or interrupted worker's wait.
			if !p.has(task, event.StepNeedsYou, "blocked") || p.turnWaits(task, pane) {
				ask = append(ask, pane)
			}
			continue
		default:
			w.quietSince, w.seenWrite = time.Time{}, time.Time{}
		}
		if p.turnWaits(task, pane) {
			ask = append(ask, pane)
		}
	}
	return ask
}

// turnWaits: task's worker, in pane, waits on a turn its transcript tells (its kind's turns are read): a stop in
// force, or an interrupt wait whose interrupted turn's id is known (turnStop compares the transcript's turn to it).
func (p *proj) turnWaits(task string, pane port.Pane) bool {
	return (p.stops(task) || p.interruptTurn(task) != "") && p.turnsRead(pane.Agent)
}

// decide records the facts due for p's open tasks (its lanes just read), with the evidence sampled.
func (a *App) decide(p *proj, ev map[string]*evidence, now time.Time) {
	for _, task := range p.openTasks() {
		w := p.tasks[task]
		if w.unread() { // an unknown lane is never judged
			continue
		}
		if a.turnStop(p, task, w, ev) {
			continue
		}
		v := a.judge(p, task, w, now, ev)
		if v.step != "" && a.fact(p, task, w, v) && v.step == event.StepStalled {
			w.quietSince = now // the escalation counts from the stall
		}
	}
}

// verdict is what judge finds for one open task.
type verdict struct {
	step, reason string    // the fact due ("": none)
	cause        string    // its cause (a worker's stop: causeStopped)
	question     string    // a blocked pane's question, its visible lines ("" when not read, or at a question dialog)
	dialog       string    // a blocked pane's dialog type (blockedRead; "": none known)
	note         string    // a blocked pane's note (port.Pane.Note), shown after the reason
	pane         port.Pane // the pane the fact names
}

// judge is the watchdogs' decision for task (docs/state-model.md rows 10–15), from the observed panes, the task's
// facts and ev, the evidence sampled by pane. Its lane's panes running no agent after one ran for the task: the pane
// exited, or the agent did and its shell stays (after Gone: a restart takes a moment). Working: activity, the stall
// ends (an interrupt wait by its own rule, interruptEnds). Blocked: the owner is needed at once, worded from the dialog
// the pane waits at (blockedRead). Ready: sample.
func (a *App) judge(p *proj, task string, w *watch, now time.Time, ev map[string]*evidence) verdict {
	at, panes := a.agentOf(p, w.lane)
	if at.State == Ambiguous { // two panes claim the lane's agent: the owner says which, after Gone
		v := verdict{step: event.StepNeedsYou, pane: w.agent, reason: "agent " + notIdentified(cmp.Or(w.lane.Agent, "the lane's agent"), at)}
		if now.Sub(w.lost) < a.opt.Gone || p.has(task, event.StepNeedsYou, v.reason) {
			return verdict{}
		}
		return v
	}
	if at.State != Identified {
		v := verdict{pane: w.agent, reason: "pane exited"}
		if panes > 0 {
			v.reason = "agent exited"
			if now.Sub(w.lost) < a.opt.Gone {
				return verdict{}
			}
		}
		if w.agent.ID == "" || p.has(task, event.StepNeedsYou, v.reason) {
			return verdict{}
		}
		v.step = event.StepNeedsYou
		return v
	}
	o := at.Pane
	v := verdict{pane: o}
	switch {
	case o.Status == "working":
		switch {
		case p.stops(task): // only the next turn's hook ends a stop (turnCall)
		case p.interrupted(task): // the interrupt wait's rule decides: a working status straight after it is no turn
			if interruptEnds(waitCase{ev: waitWorking, hooked: p.turnHooked(o.Agent), idleSeen: w.idleSeen}) {
				v.step, v.cause = event.StepResumed, causeInterrupted
			}
		case p.watched(task): // a worker's question stays: working does not end it
			v.step = event.StepResumed
		}
	case o.Status == "blocked":
		if !p.has(task, event.StepNeedsYou, "blocked") {
			v.step, v.reason, v.note = event.StepNeedsYou, "blocked", o.Note
			if e := ev[o.ID]; e != nil {
				v.question, v.dialog = e.question, e.dialog
			}
		}
	case Ready(o.Status):
		w.idleSeen = true // an interrupt resets it (foldInterrupt)
		if e := ev[o.ID]; e != nil {
			a.sample(p, task, w, now, e, &v)
		}
	}
	return v
}

// reasonStalled is the reason of the watchdog's needs-you on a stalled worker (needs-you{stalled}; obor resume ends it).
const reasonStalled = "stalled"

// sample is the stall timer (rows 10, 12, 14), a state machine over observed quiet time. Its state per open task is
// quietSince (zero: no baseline) and seenWrite, the newest transcript write accounted for (zero: not sampled yet; the
// first sample only sets it, to the transcript's write or, none known, its own time, so an old transcript is never
// activity), with the stalled{idle} and needs-you{stalled} facts in force. A ready agent is sampled at every check;
// a sample is
//   - active: a child runs (Busy true), or the transcript was written after seenWrite (then seenWrite = that write),
//     even when Busy failed: a fresh write is evidence;
//   - quiet: no child runs, no newer transcript;
//   - unknown: Busy failed, no newer transcript.
//
// Reset events take no sample and drop the baseline and seenWrite (plan, setLanes, load): the status became working
// or blocked, the agent or its pane changed, the task changed, a replay.
//
//	active                                       → quietSince = 0; stalled, escalated or interrupted in force: fact
//	                                             resumed, cause interrupted for an interrupt (interruptEnds; asks
//	                                             stays: obor resume ends it)
//	unknown, or a reset event                    → quietSince = 0 (unknown keeps seenWrite)
//	quiet, no baseline                           → quietSince = now (no fact)
//	quiet, a question or a stop in force         → nothing (the worker waits on its question, row 16a or 16c, or on its
//	                                             API error)
//	quiet, interrupted, ≥ Idle                   → fact needs-you{interrupted…} unless in force (once per interrupt:
//	                                             the wait's end ends it, waitMeets); never stalled
//	quiet, not stalled, now − quietSince ≥ Idle  → fact stalled, quietSince = now
//	quiet, stalled, not escalated, ≥ Idle        → fact needs-you{stalled}
//	otherwise                                    → nothing
//
// So a timer counts only time between quiet samples: the first quiet one is a baseline, never a verdict, and status
// age, the task's start or a pane's joining only reset it, never count.
func (a *App) sample(p *proj, task string, w *watch, now time.Time, e *evidence, v *verdict) {
	stalled := p.has(task, event.StepStalled, "idle")
	escalated := p.has(task, event.StepNeedsYou, reasonStalled)
	interrupted := p.interrupted(task)
	// a stopped worker waits on its API error, an interrupted one on the owner: neither is stalled
	asked := p.question(task) || p.stops(task)
	active, due := w.sample(now, e, a.opt.Idle)
	switch {
	case active:
		switch {
		case p.stops(task): // a stop ends only with the next turn's hook (turnCall)
		case interrupted && interruptEnds(waitCase{ev: waitActive}):
			v.step, v.cause = event.StepResumed, causeInterrupted
		case stalled || escalated:
			v.step = event.StepResumed
		}
	case !due, asked: // a worker waiting on its question is not stalled: the owner is told already
	case interrupted: // waits on the owner: told once, while the wait lasts
		if !p.has(task, event.StepNeedsYou, reasonInterrupted(task)) {
			v.step, v.reason = event.StepNeedsYou, reasonInterrupted(task)
		}
	case !stalled:
		v.step, v.reason = event.StepStalled, "idle"
	case !escalated:
		v.step, v.reason = event.StepNeedsYou, reasonStalled
	}
}

// sample is one sample e at now of q's quiet time: active (the baseline drops), else due when it has been quiet for
// idle since the baseline. The first quiet sample only sets the baseline; an unknown one drops it.
func (q *quietTimer) sample(now time.Time, e *evidence, idle time.Duration) (active, due bool) {
	wrote := e.known && !q.seenWrite.IsZero() && e.last.After(q.seenWrite)
	switch {
	case wrote, e.known && q.seenWrite.IsZero():
		q.seenWrite = e.last
	case q.seenWrite.IsZero():
		q.seenWrite = now // no transcript known yet: a later one is a write
	}
	switch {
	case e.busy || wrote: // active
		q.quietSince = time.Time{}
		return true, false
	case e.err != nil: // unknown is never idle
		q.quietSince = time.Time{}
	case q.quietSince.IsZero():
		q.quietSince = now
	default:
		return false, now.Sub(q.quietSince) >= idle
	}
	return false, false
}

// evidence is what herdr says of an agent's activity: busy (a child runs), quiet (none runs, and its transcript, when
// known, is old) or unknown (the process check failed).
type evidence struct {
	busy  bool
	err   error     // Busy failed
	last  time.Time // the transcript's last write
	known bool      // last is known
	// dialog and question are what a blocked pane shows (blockedRead): the dialog's type and the lines a person answers
	dialog, question string
	// turn is the last turn the transcript records, of a kind whose turns are read (turned: it is known)
	turn   agents.Turn
	turned bool
}

// questionScreen is the visible lines blockedRead reads: an agent TUI's bottom rows are blank rows, a border and the
// footer, so the question sits well above the last questionLines raw lines. questionLines is how many non-empty lines
// of that window the needs-you carries, questionChars their cap: a permission dialog's header, its command wrapped over
// a few lines and the command's description, the auto-block warning, the question and its three options.
const (
	questionScreen = 40
	questionLines  = 14
	questionChars  = 800
)

// screenReadLife is how long a good blockedRead stays cached: long enough for the watchdog, the toast rule and the
// owner-wait facts of one check to share its read. A delayed caller passes the earliest read it accepts (blockedRead),
// so a cached read from before it is not used. A failed read is never cached.
const screenReadLife = time.Second

// blockedScreen is what one blocked pane's screen showed for an observation (blockedRead), and when its read began.
type blockedScreen struct {
	dialog, question string
	at               time.Time
}

// blockedKey is a pane observation's identity for blockedRead's cache: the pane, the moment its status and agent
// began (since, UnixNano; 0: none known), and the status, agent and note it was observed with. A status or agent
// transition is a new observation (observe restarts since then), so it reads the screen afresh; a read still in
// flight for an older observation fills only its own entry, never the newer observation's.
type blockedKey struct {
	pane          string
	since         int64
	status, agent string
	note          string
}

// blockedRead is what blocked pane shows a person, its screen read once per observation (outside mu; k its kind,
// nil for one serve does not know; since the observation's moment, UnixNano, 0 when none is known; earliest the
// earliest read the caller accepts, zero for any): the dialog it waits at (agents.DialogAt: the type its note names,
// else the one k's rule finds on the screen) and, at any dialog but a question, the screen's lines (screenLines: a
// permission's command and options). At a question no text: the needs-you and the toast say where to answer it
// (describe.AtQuestion). An open hook wait with a text answers for the screen, at a question too: its type and its
// text (hookwait.go), no read. No screen read (none, or an error): the note's type alone, no lines; the fact is
// recorded without them. The watchdog, the toast rule and the owner-wait facts share a good read of an observation
// (a.screens, keyed by blockedKey) for screenReadLife; a cached read before earliest is not used and the fresh read
// takes its place; an error leaves no entry, so the next reader tries again.
func (a *App) blockedRead(ctx context.Context, k agents.Kind, pane port.Pane, since int64, earliest time.Time) (dialog, question string) {
	if w, ok := a.hookWaitAt(pane.ID); ok && w.Text != "" {
		return w.Dialog, w.Text
	}
	key := blockedKey{pane: pane.ID, since: since, status: pane.Status, agent: pane.Agent, note: pane.Note}
	now := a.opt.Now()
	a.screensMu.Lock()
	for k, s := range a.screens {
		if now.Sub(s.at) >= screenReadLife {
			delete(a.screens, k)
		}
	}
	if s, ok := a.screens[key]; ok && !s.at.Before(earliest) {
		a.screensMu.Unlock()
		return s.dialog, s.question
	}
	a.screensMu.Unlock()
	screen, err := "", errors.New("serve reads no screens")
	if a.opt.Screen != nil {
		if screen, err = a.opt.Screen(ctx, pane.ID, questionScreen); err != nil {
			a.logf("screen of %s: %v (the blocked needs-you without its question)", pane.ID, err)
		}
	}
	d := agents.DialogAt(k, pane.Note, func() (string, error) { return screen, err })
	if d.Type == agents.DialogQuestion || err != nil {
		dialog, question = d.Type, ""
	} else {
		dialog, question = d.Type, screenLines(screen)
	}
	if err == nil {
		finish := a.opt.Now()
		a.screensMu.Lock()
		if a.screens == nil {
			a.screens = map[blockedKey]blockedScreen{}
		}
		for k, s := range a.screens {
			if finish.Sub(s.at) >= screenReadLife || k.pane == key.pane && k.since < key.since {
				delete(a.screens, k)
			}
		}
		a.screens[key] = blockedScreen{dialog, question, now}
		a.screensMu.Unlock()
	}
	return dialog, question
}

// screenLines is a screen's last non-empty lines, trimmed, at most questionLines of them and questionChars runes. The
// cap cuts the text's beginning: the end is what a person answers (the options), and the command sits above them.
func screenLines(screen string) string {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > questionLines {
		lines = lines[len(lines)-questionLines:]
	}
	text := strings.Join(lines, "\n")
	if r := []rune(text); len(r) > questionChars {
		text = strings.TrimSpace(string(r[len(r)-questionChars:]))
	}
	return text
}

// evidencePane is a pane a check samples as its readers take it (under mu): the pane overlaid with its agent's recorded
// session (sessionPane, its recorded transcript taking the pane's), the kind that reads it and the moment its
// observation began (since; zero when none is known: blockedRead's cache key).
type evidencePane struct {
	pane  port.Pane
	kind  string
	since time.Time
}

// sessionPane is pane overlaid with its agent's recorded current session and the kind that reads it (under mu): when
// the pane's agent has a recorded session with a kind, its recorded transcript (when any) takes pane.Transcript and
// the session's kind is returned; else pane and pane.Agent.
func (p *proj) sessionPane(pane port.Pane) (port.Pane, string) {
	if agent, ok := p.reg.WhoIs(pane); ok {
		if s, ok := p.session(agent); ok && s.Kind != "" {
			pane.Transcript = cmp.Or(s.Transcript, pane.Transcript)
			return pane, s.Kind
		}
	}
	return pane, pane.Agent
}

// evidence asks for the pane's activity (outside mu): the child-process check is a process check and the pane's
// process info from the terminal; its transcript is the session's recorded one, the pane's own when none was recorded
// (evidencePane). A blocked pane asks a person: what it shows (blockedRead), not its activity.
func (a *App) evidence(ctx context.Context, p *proj, ep evidencePane) *evidence {
	e := &evidence{}
	if ep.pane.Status == "blocked" {
		var since int64
		if !ep.since.IsZero() {
			since = ep.since.UnixNano()
		}
		e.dialog, e.question = a.blockedRead(ctx, p.kind(ep.kind), ep.pane, since, time.Time{})
		return e
	}
	e.busy, e.err = a.activity.Busy(ctx, ep.pane)
	if e.err != nil {
		e.busy = false
		a.logf("process info of %s: %v (activity unknown)", ep.pane.ID, e.err)
	}
	e.last, e.known = a.activity.Activity(p.kind(ep.kind), ep.pane)
	return e
}

// fact records v's step for task and folds it in (false: the log failed). A needs-you's line and toast go with the
// next rule pass (rules.go, the needs rule). A lane-row write that fails is not its result (the rule at appended): a
// caller whose reply promises a row value checks laneRowsErr itself (ask).
func (a *App) fact(p *proj, task string, w *watch, v verdict) bool {
	data, _ := json.Marshal(event.FactData{Lane: w.lane.Name, Machine: Machine, Group: v.pane.Group,
		Pane: v.pane.ID, Agent: a.shownAs(p, v.pane), Reason: v.reason, Question: v.question,
		Dialog: v.dialog, PaneNote: v.note, Cause: v.cause}) // strings: cannot fail
	now := a.opt.Now()
	r, err := p.log.Append(event.Record{Task: task, Step: v.step, Kind: event.KindFact, Data: data}, now)
	if err != nil {
		a.logf("FAIL event log of %s: %v", p.name, err)
		return false
	}
	_ = a.appended(p, r) // the fact is recorded: a lane-row write that fails is tried again on the next check
	a.logf("%s %s %s (%s, pane %s)", p.name, task, r, w.lane.Name, v.pane.ID)
	return true
}
