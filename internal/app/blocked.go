// blocked.go: the blocked agent's rules over the pane observation: every agent pane obor resolves whose terminal
// status is blocked gets the owner one toast per wait (docs/research/owner-notifications.md), and one fact
// agent.waiting per wait (again when its hook wait changes, and agent.waiting.ended at its end) for the feed's consumers.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"time"

	"obor/internal/agents"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
)

// ruleBlocked is the blocked agent's rule: its key in the rule pass.
const ruleBlocked = "blocked"

// ruleBlockedLine is the lead line's Of kind prefix: one kind per agent, its Seq the wait's since, so the line goes
// once per wait and its did key does not hide the rule's blocked.noted.ended action (Of{ruleBlocked, since}).
const ruleBlockedLine = "blocked.wait"

// blockedWait is one agent pane of the project observed blocked now: the agent's name (p.reg.WhoIs), its pane (as
// its readers take it, evidencePane: sessionPane's, since its observation's) and the moment the observation of its
// blocked status began (seen.since, UnixNano).
type blockedWait struct {
	agent string
	pane  evidencePane
	since int64
}

// blockedWaits is p's agent panes observed blocked now, each resolved to its agent (under mu), by agent then pane id:
// the one read of the blocked observation the toast (blockedRule), the waiting facts (ownerWaitingRule) and the quiet
// summary (quietItems) take. The terminal's connection and the toast's skips (blockedSkipped) are the callers'.
func (a *App) blockedWaits(p *proj) []blockedWait {
	var waits []blockedWait
	for _, o := range a.obs {
		pane := o.pane
		if pane.Agent == "" || pane.Status != "blocked" || a.projectOf(pane) != p {
			continue
		}
		agent, ok := p.reg.WhoIs(pane)
		if !ok {
			continue
		}
		ep, kind := p.sessionPane(pane)
		waits = append(waits, blockedWait{agent: agent, pane: evidencePane{pane: ep, kind: kind, since: o.since},
			since: o.since.UnixNano()})
	}
	sort.Slice(waits, func(i, j int) bool {
		if waits[i].agent != waits[j].agent {
			return waits[i].agent < waits[j].agent
		}
		return waits[i].pane.pane.ID < waits[j].pane.pane.ID
	})
	return waits
}

// blockedNote is the blocked rule's memory of one agent's wait (notes.blocked): the moment its blocked observation
// began (UnixNano; 0 a replayed wait not matched to an observation yet, endBlockedNotes), the moment its note's outcome
// was recorded under (blocked.noted's since, the note key's; 0 none recorded), its pane, whether its toast went (one
// toast per wait), and the key of the note to withdraw once the wait ends ("" none: not shown).
type blockedNote struct {
	since int64
	noted int64
	pane  string
	toast bool
	key   string
}

// blockedNoteKey is the note key of agent's blocked wait since (UnixNano) in p.
func blockedNoteKey(p *proj, agent string, since int64) string {
	return fmt.Sprintf("%s/blocked/%s/%d", p.name, agent, since)
}

// blockedRule toasts the owner for the first agent an observation finds blocked that has not been toasted for this
// wait: keyed by the agent and the moment its status became blocked (notes.blocked), so a pass after the first sends
// nothing while the status stays blocked, and a status that leaves blocked and comes back is a new wait with its own
// toast. An agent whose lane holds an open task is skipped: the watchdog's needs-you{blocked} has its own delayed
// note (needsNoteRule), and so is a pane with a trust needs-you in force, which has one too.
// The toast's body is the text of the agent's open hook wait (hookwait.go), else worded from the dialog the pane waits
// at (blockedRead, the watchdog's read; the screen read is from the wait's due time): at a question
// describe.AtQuestion, at any other the pane's note, else the first line its screen shows.
// A wait counts once it has lasted its delay (waitDue from its observation's since; not the rule's settle, which would
// count from the first agent's key and make a second agent wait again after the first one's toast): wait_delay, or
// dialogFloor for a worker's or role agent's dialog. Younger waits are dropped before the first agent is picked, each
// noting its due time for the wake timer. A due wait whose agent's pane the owner looks at is held (lookHold): no note
// or line, asked again at the next pass. A role agent's due wait (not the lead's, and not a stopped project) also
// queues one lead line, "[obor] <agent> waits on the owner: <body> → obor read <agent>", with the body cut to one line:
// settings hold the note, never the line, and the same look check holds both.
// The rule has a line only for a role agent's wait, so another agent due waits a pass: each is its own key, and its due
// time wakes the loop at once. The wait's moment and the toast are the process's live state (notes.blocked, like the
// observation in App.obs); each toast's outcome is recorded too, fact blocked.noted{agent, pane, since, outcome} (no
// line), so a restart keeps a wait whose pane is still blocked at its agent: no withdrawal, no second toast and no
// second lead line (rememberBlockedNotes, endBlockedNotes). A note shown is withdrawn once its wait ends: the agent
// observed blocked no more at that since (endBlockedNotes); a recorded outcome whose wait ended gets its
// blocked.noted.ended, ahead of any toast (one action a pass, by agent). A terminal that is not connected is no
// evidence: no toast, no due time, no withdrawal and no end.
func blockedRule(ctx context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	if !a.connected {
		a.mu.Unlock()
		return 0, action{}, false
	}
	all := a.blockedWaits(p)
	ended := a.endBlockedNotes(p, all)
	var waits []blockedWait
	for _, w := range all {
		if n, ok := a.notes.blocked[w.agent]; p.blockedSkipped(w) || ok && n.toast && n.since == w.since {
			continue // skipped, or this wait's toast went
		}
		waits = append(waits, w)
	}
	end, ending := a.blockedNotedEnd(p)
	a.mu.Unlock()
	for _, key := range ended {
		a.withdraw(key)
	}
	if ending {
		if len(waits) > 0 {
			a.noteDue(now) // a wait due behind the end: the next pass at once
		}
		return waitSinceNano(end.Since), action{call: func(context.Context) error {
			if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepBlockedNotedEnded, Kind: event.KindFact}, end) {
				return fmt.Errorf("the event log refused blocked.noted.ended for %s", end.Agent)
			}
			return nil
		}}, true
	}
	if len(waits) == 0 {
		return 0, action{}, false
	}
	delay := a.waitDelay()
	cfg := (*config.Config)(nil)
	if fx != nil {
		cfg = fx.Cfg
	}
	looked := map[string]bool{} // by pane: the owner looks at it, asked at most once this pass
	var pick *blockedWait
	var pickAt time.Time
	for i, w := range waits {
		at, st := waitDue(time.Unix(0, w.since), dialogDelay(cfg, w.agent, delay), false, a.since, now)
		if st != noteGoes || pick != nil { // a younger wait, or one due after this pass's
			a.noteDue(at)
			continue
		}
		if a.lookHold(ctx, fx, w.agent, w.pane.pane.ID, looked, now) {
			continue
		}
		pick, pickAt = &waits[i], at
	}
	if pick == nil {
		return 0, action{}, false
	}
	w := *pick
	dialog, lines := a.blockedRead(ctx, p.kind(w.pane.kind), w.pane.pane, w.since, pickAt)
	ask, _ := a.hookWaitAt(w.pane.pane.ID)
	body := describe.AtQuestion
	if ask.Text != "" || dialog != agents.DialogQuestion {
		body = waitNote(ask, w.pane.pane, lines)
	}
	line := ""
	a.mu.Lock()
	role, lead := p.roleAgent(cfg, w.agent), p.out.Lead()
	a.mu.Unlock()
	if role && lead != "" && !project.Stopped(p.root) {
		line = "[obor] " + w.agent + " waits on the owner: " + oneLine(body) + " → obor read " + w.agent
	}
	note := osnotify.Note{
		Key:    blockedNoteKey(p, w.agent, w.since),
		Group:  p.name,
		Kind:   osnotify.KindDialog,
		Title:  "obor: " + p.name + ": " + w.agent + " waits on you",
		Body:   body,
		Target: osnotify.Target{Kind: osnotify.TargetAgent, Project: p.name, ID: w.agent},
	}
	return w.since, action{line: line, of: event.Of{Kind: ruleBlockedLine + "." + w.agent, Seq: w.since},
		after: func(ctx context.Context) {
			outcome, _ := a.notifyOutcome(ctx, p, note)
			n := blockedNote{since: w.since, noted: w.since, pane: w.pane.pane.ID, toast: true}
			if outcome == event.NotedShown {
				n.key = note.Key
			}
			d := event.BlockedNoted{Agent: w.agent, Pane: n.pane, Since: waitSinceText(w.since), Outcome: outcome}
			a.mu.Lock()
			a.notes.blocked[w.agent] = n
			ok := a.recordLocked(p, event.Record{Task: event.MsgTask, Step: event.StepBlockedNoted, Kind: event.KindFact}, d)
			a.mu.Unlock()
			if !ok {
				a.logf("%s: the event log refused blocked.noted for %s", p.name, w.agent)
			}
		}}, true
}

// endBlockedNotes forgets each wait of notes.blocked that waits (the blocked observation now) no longer holds, its
// agent observed blocked at that since no more, and returns the keys of their notes to withdraw (under mu): the end of
// the wait, as ownerWaitingRule's agent.waiting.ended. A replayed wait (since 0) is matched first (replayedWait): the
// same wait takes its observation's since and keeps its key, no withdrawal and no second toast; one not matched yet
// waits; any other ends. By key, so a caller withdraws in a stable order.
func (a *App) endBlockedNotes(p *proj, waits []blockedWait) []string {
	held := map[blockedWait]bool{}
	for _, w := range waits {
		held[blockedWait{agent: w.agent, since: w.since}] = true
	}
	var keys []string
	for agent, n := range a.notes.blocked {
		if n.since == 0 {
			// With no recorded outcome (an open wait of the log) it ends: its note, if the serve before showed one, is
			// withdrawn, and a still blocked agent's wait is noted after its delay.
			since, st := int64(0), replayEnded
			if n.toast {
				since, st = a.replayedWait(p, agent, n.pane, waits)
			}
			if st == replayHeld {
				n.since = since
				a.notes.blocked[agent] = n
			}
			if st != replayEnded {
				continue
			}
		} else if held[blockedWait{agent: agent, since: n.since}] {
			continue
		}
		if n.key != "" {
			keys = append(keys, n.key)
		}
		delete(a.notes.blocked, agent)
	}
	sort.Strings(keys)
	return keys
}

// A replayed wait's state at a connected observation (replayedWait).
const (
	replayHeld    = iota // the same wait: its pane still blocked at agent
	replayUnknown        // its pane blocked, its agent not resolved yet: asked again at the next pass
	replayEnded          // over: its pane not blocked, gone or another agent's
)

// replayedWait is the state of agent's replayed wait at pane at the observation now (under mu), and the since of the
// wait it is (replayHeld): a pane still blocked at agent is the same wait, whose observation began anew at the restart.
func (a *App) replayedWait(p *proj, agent, pane string, waits []blockedWait) (int64, int) {
	for _, w := range waits {
		if w.agent == agent && w.pane.pane.ID == pane {
			return w.since, replayHeld
		}
	}
	if o := a.obs[pane]; o != nil && o.pane.Status == "blocked" && a.projectOf(o.pane) == p {
		if _, ok := p.reg.WhoIs(o.pane); !ok {
			return 0, replayUnknown
		}
	}
	return 0, replayEnded
}

// blockedNotedEnd is the first recorded outcome not ended (folded.blockedNoted, by agent) whose wait notes.blocked
// holds no more, as its blocked.noted.ended fact's data (under mu); ok false when none.
func (a *App) blockedNotedEnd(p *proj) (event.BlockedNoted, bool) {
	var ends []event.BlockedNoted
	for agent, d := range p.folded.blockedNoted {
		if n, ok := a.notes.blocked[agent]; ok && n.noted == waitSinceNano(d.Since) {
			continue
		}
		ends = append(ends, event.BlockedNoted{Agent: agent, Since: d.Since})
	}
	if len(ends) == 0 {
		return event.BlockedNoted{}, false
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i].Agent < ends[j].Agent })
	return ends[0], true
}

// rememberBlockedNotes seeds notes.blocked at load, each wait replayed (since 0: matched at the first connected pass,
// endBlockedNotes): an outcome recorded and not ended (folded.blockedNoted) with its pane and the key of its note when
// shown; else an open wait of the log (folded.waits: an agent.waiting with no end) not of a lane's open task (the
// watchdog's needs-you notes those), with the key of the note the serve before may have shown for it and no toast, so
// the first connected pass withdraws it; withdrawing a key never shown is harmless (Options.Withdraw). It seeds
// notes.waits with every open wait of the log, not matched yet (heldWaits).
func (a *App) rememberBlockedNotes(p *proj) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.notes.waits = map[string]int64{}
	for agent := range p.folded.waits {
		a.notes.waits[agent] = 0
	}
	if a.notes.blocked == nil {
		a.notes.blocked = map[string]blockedNote{}
	}
	for agent, d := range p.folded.blockedNoted {
		since := waitSinceNano(d.Since)
		if _, ok := a.notes.blocked[agent]; ok || since == 0 {
			continue
		}
		n := blockedNote{noted: since, pane: d.Pane, toast: true}
		if d.Outcome == event.NotedShown {
			n.key = blockedNoteKey(p, agent, since)
		}
		a.notes.blocked[agent] = n
	}
	for agent, w := range p.folded.waits {
		since := waitSinceNano(w.Since)
		if _, ok := a.notes.blocked[agent]; ok || w.Task != "" || since == 0 {
			continue
		}
		a.notes.blocked[agent] = blockedNote{key: blockedNoteKey(p, agent, since)}
	}
}

// foldBlockedNoted folds a blocked agent's note outcome (fact blocked.noted) into folded.blockedNoted, and its end
// (blocked.noted.ended, matched by since) out of it.
func (p *proj) foldBlockedNoted(r event.Record) {
	if r.Task != event.MsgTask || r.Kind != event.KindFact ||
		(r.Step != event.StepBlockedNoted && r.Step != event.StepBlockedNotedEnded) {
		return
	}
	var d event.BlockedNoted
	if json.Unmarshal(r.Data, &d) != nil || d.Agent == "" || d.Since == "" {
		return
	}
	if r.Step == event.StepBlockedNoted {
		p.folded.blockedNoted[d.Agent] = d
		return
	}
	if cur, ok := p.folded.blockedNoted[d.Agent]; ok && cur.Since == d.Since {
		delete(p.folded.blockedNoted, d.Agent)
	}
}

// blockedSkipped: the toast skips blocked wait w (under mu), and so does the quiet summary's list of agents at a
// dialog: a trust needs-you is in force for its pane (that needs-you has its own note), or its agent is the worker of
// a lane that holds an open task (openLaneTask: the watchdog's needs-you{blocked} is the owner's toast).
func (p *proj) blockedSkipped(w blockedWait) bool {
	return p.trustShown(w.pane.pane.ID) || p.openLaneTask(w.agent, w.pane.pane) != ""
}

// ruleOwnerWaiting is the owner-wait facts' rule: its key in the rule pass.
const ruleOwnerWaiting = "owner.waiting"

// ownerWaitNow is one agent blocked now for the waiting fact: its blocked wait, the open task of its lane, if it is a
// lane's worker, and its open hook wait at that pane (zero: none).
type ownerWaitNow struct {
	blockedWait
	task string
	ask  hookWait
}

// waitSinceText is a wait's since (UnixNano) as a fact carries it.
func waitSinceText(nano int64) string { return time.Unix(0, nano).UTC().Format(time.RFC3339Nano) }

// waitSinceNano is a wait's since text as UnixNano (0 when unreadable).
func waitSinceNano(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.UnixNano()
}

// openLaneTask is the open task agent's lane holds (under mu): "" when agent is no lane's worker with one. The
// watchdog watches the lane's agent, whose pane runs in the lane's dir; a lane that names no agent is watched by the
// one agent its dir proves (the watchdogs' agentOf), so any of its panes is that lane's worker.
func (p *proj) openLaneTask(agent string, pane port.Pane) string {
	for _, l := range p.lanes {
		if p.tasks[l.Task] == nil || !inDir(pane.Cwd, l.Dir) {
			continue
		}
		if l.Agent == "" || l.Agent == agent {
			return l.Task
		}
	}
	return ""
}

// ownerWaitingRule is the owner-wait facts' rule: one agent.waiting fact when a blocked wait begins, keyed by the agent
// and the wait's since as the toast is, and one agent.waiting.ended when that wait's status leaves blocked or its pane
// goes. While it stays blocked a pass writes nothing, unless the agent's hook wait is another than the open fact's
// (opened, replaced or ended since: Waiting.HookWait): the fact is recorded again under its own since, read as now, so
// its consumers follow the hook and count the wait from its begin. Every agent the observation resolves counts (lead,
// workers, role agents): the toast's worker and trust skips do not apply here. The open waits are the log's fold
// (foldOwnerWaiting), so at a restart's first connected pass a blocked agent with no open wait gets its agent.waiting,
// an open wait whose pane is still blocked at its agent goes on under its own since (heldWaits), and any other gets its
// ended. With no terminal the rule does not run (needsTerminal): no observation is no end. An end goes before a start
// (one action a pass, oldest agent first: a wait replaced unseen since its end ends first). Task is the lane's open
// task when the agent is its worker. The fact's dialog and note are the toast body's read (blockedRead, waitNote); one
// whose agent has an open hook wait carries its source, id, session and seq.
func ownerWaitingRule(ctx context.Context, a *App, p *proj, _ *Loop, _ time.Time) (int64, action, bool) {
	a.mu.Lock()
	var now []ownerWaitNow
	all := a.blockedWaits(p)
	for _, w := range all {
		n := ownerWaitNow{blockedWait: w, task: p.openLaneTask(w.agent, w.pane.pane)}
		if ask := p.folded.hookWaits[w.agent]; ask.Pane == w.pane.pane.ID {
			n.ask = ask
		}
		now = append(now, n)
	}
	open := make(map[string]event.Waiting, len(p.folded.waits))
	for agent, w := range p.folded.waits {
		open[agent] = w
	}
	replayed := a.heldWaits(p, all)
	a.mu.Unlock()
	same := func(w event.Waiting, since int64) bool { // w is the wait whose observation began at since
		return w.Since == waitSinceText(since) || replayed[w.Agent] == since
	}
	blocked := map[string]ownerWaitNow{}
	var waits []ownerWaitNow
	for _, c := range now {
		if _, dup := blocked[c.agent]; dup {
			continue
		}
		blocked[c.agent] = c
		waits = append(waits, c)
	}
	type ending struct{ agent, since string }
	var ends []ending
	for agent, w := range open {
		if since, ok := replayed[agent]; ok && since == 0 {
			continue // its pane is blocked, its agent not resolved yet
		}
		if cur, ok := blocked[agent]; !ok || !same(w, cur.since) {
			ends = append(ends, ending{agent, w.Since})
		}
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i].agent < ends[j].agent })
	if len(ends) > 0 {
		e := ends[0]
		d := event.Waiting{Agent: e.agent, Since: e.since}
		return waitSinceNano(e.since), action{call: func(context.Context) error {
			if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepAgentWaitingEnded, Kind: event.KindFact}, d) {
				return fmt.Errorf("the event log refused agent.waiting.ended for %s", e.agent)
			}
			return nil
		}}, true
	}
	for _, c := range waits {
		since := waitSinceText(c.since)
		if w, ok := open[c.agent]; ok && same(w, c.since) {
			if w.HookWait == c.ask.seq {
				continue
			}
			since = w.Since
		}
		dialog, lines := a.blockedRead(ctx, p.kind(c.pane.kind), c.pane.pane, c.since, time.Time{})
		d := event.Waiting{Agent: c.agent, Task: c.task, Pane: c.pane.pane.ID, Dialog: dialog, Since: since,
			Note: waitNote(c.ask, c.pane.pane, lines), HookWait: c.ask.seq}
		if c.ask.seq != 0 {
			d.Dialog, d.Source, d.ID, d.Session = c.ask.Dialog, event.WaitingByHook, c.ask.ID, c.ask.Session
		}
		return c.since, action{call: func(context.Context) error {
			if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepAgentWaiting, Kind: event.KindFact}, d) {
				return fmt.Errorf("the event log refused agent.waiting for %s", c.agent)
			}
			return nil
		}}, true
	}
	return 0, action{}, false
}

// heldWaits matches the replayed open waits (notes.waits) to waits, the connected observation now (under mu), and
// returns them: the same wait takes its observation's since (replayedWait), one whose agent is not resolved yet stays 0,
// and one that is over is forgotten, so that a later wait in its pane is a new one.
func (a *App) heldWaits(p *proj, waits []blockedWait) map[string]int64 {
	for agent, since := range a.notes.waits {
		w, open := p.folded.waits[agent]
		if !open {
			delete(a.notes.waits, agent)
			continue
		}
		if since != 0 {
			continue
		}
		switch since, st := a.replayedWait(p, agent, w.Pane, waits); st {
		case replayHeld:
			a.notes.waits[agent] = since
		case replayEnded:
			delete(a.notes.waits, agent)
		}
	}
	return maps.Clone(a.notes.waits)
}

// foldOwnerWaiting folds one agent.waiting or agent.waiting.ended fact (its task MsgTask; a dispatch's waiting fact of a task
// is foldWaiting's): the agent's open wait, ended by its matching ended fact.
func (p *proj) foldOwnerWaiting(r event.Record) {
	if r.Task != event.MsgTask || r.Kind != event.KindFact ||
		(r.Step != event.StepAgentWaiting && r.Step != event.StepAgentWaitingEnded) {
		return
	}
	var d event.Waiting
	if json.Unmarshal(r.Data, &d) != nil || d.Agent == "" || d.Since == "" {
		return
	}
	if p.folded.waits == nil {
		p.folded.waits = map[string]event.Waiting{}
	}
	if r.Step == event.StepAgentWaiting {
		p.folded.waits[d.Agent] = d
		return
	}
	if cur, ok := p.folded.waits[d.Agent]; ok && cur.Since == d.Since {
		delete(p.folded.waits, d.Agent)
	}
}
