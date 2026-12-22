// project.go: loading a project, opening its log and folding records into its state.
package app

import (
	"cmp"
	"encoding/json"
	"obor/internal/app/event"
	"obor/internal/app/identity"
	"obor/internal/app/outbox"
	"obor/internal/app/port"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/store"
)

// load is the served project: its config's name and its replayed log (obor serve holds its serve.flock). Replay folds the facts into the active ones
// per task; their timers restart now (docs/state-model.md "Not recorded").
func (a *App) load(root string) (*proj, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return nil, err
	}
	name := cfg.ProjectName()
	start := time.Now()
	log, recs, err := a.openLog(root)
	if err != nil {
		return nil, err
	}
	rc, _ := cfg.Role("integrator")
	p := &proj{root: root, name: name, terminal: cfg.TerminalKind(), log: log, tasks: map[string]*watch{},
		integrator: cfg.AgentName("integrator", ""),
		out:        outbox.New(cfg.AgentName("lead", ""), roleKind(cfg, "lead")),
		merging:    a.opt.Loop != nil && rc.Configured, timers: map[string]*jobTimer{}, replies: map[string]string{},
		rules: map[string]ruleLive{}, nopane: map[string]time.Time{}, waitLine: map[string]waitRefusal{},
		unwritten: map[event.Key]json.RawMessage{}, exec: map[event.Key]time.Time{}, scratch: make(chan struct{}, 1),
		tests: map[string]event.Key{}, testCmd: map[string]string{},
		held: map[string]string{}, ended: map[string]bool{}, roleFail: map[string]time.Time{}, startBegan: map[int64]bool{}, launching: map[string]bool{}, cuts: map[event.Key]*cutWait{},
		laneAdds: map[string]*laneAdd{}, hookWaits: map[string]hookWait{}, calling: map[string]*callClaim{}, reg: identity.New(), folded: newFolded(),
		wtAgents: wtAgents(cfg), briefAgents: briefAgents(cfg)} // the last good sets (wtAgentsNow, briefAgentsNow)
	p.kinds = a.opt.Kinds
	if p.kinds == nil { // no serve to follow: the kinds of the config at load
		kinds := cfg.Kinds()
		p.kinds = func() agents.Kinds { return kinds }
	}
	for _, r := range recs {
		p.foldRecord(r)
	}
	if len(recs) > 0 { // the replay's last activity, before the settlements below or the first connect append
		p.lastBefore, _ = time.Parse(time.RFC3339, recs[len(recs)-1].TS)
		p.replaySeq = recs[len(recs)-1].Seq
	}
	a.rememberNeedsNotes(p)
	a.rememberBlockedNotes(p)
	p.seedHookWaits()
	// A task the log folds as ended keeps no step logs: the ones an upgrade or a serve down at its end left. A task
	// it does not know is not guessed at: its logs stay. One read of the logs dir for all of them.
	a.endTaskLogsAtLoad(p)
	p.dropLaneRows(cfg) // the rows of lanes the config no longer names
	p.folded.lr.live = true
	if err := p.syncLanes(); err != nil {
		a.logf("project %s: lanes table: %v", name, err)
	}
	pending := len(log.Pending())
	// What a crash left open (docs/state-model.md "Crash classes"): an ended task's intents are settled as nothing;
	// every other pending intent is the loop's to run again, its effect checking first what happened (a prompt is
	// sent again: prompt.go).
	settled := a.settleEnded(p, "")
	a.logf("project %s (%s): replayed %d records in %.2f s, %d tasks with watchdog facts, %d merge tasks, %d lanes, %d pending intents (%d settled)",
		name, root, len(recs), time.Since(start).Seconds(), len(p.folded.active), len(p.folded.loop), len(p.folded.lr.rows), pending, settled)
	return p, nil
}

// kind is p's kind of name (proj.kinds); nil: none.
func (p *proj) kind(name string) agents.Kind {
	k, _ := p.kinds().Lookup(name)
	return k
}

// openLog opens root's database as its one writer and replays its event log.
func (a *App) openLog(root string) (*event.Log, []event.Record, error) {
	db, err := store.OpenRW(event.DBFile(root))
	if err != nil {
		return nil, nil, err
	}
	log, recs, err := event.OpenLog(db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return log, recs, nil
}

// foldRecord folds one record into p: the watchdog facts, the integrator's jobs and the merge loop's tasks. An ended
// task's intent settled as nothing (settleEnded) has no outcome to fold.
func (p *proj) foldRecord(r event.Record) {
	if notRunResult(r) || p.lateSubmission(r) {
		return
	}
	if r.Kind == event.KindFact {
		p.fold(r)
	}
	p.foldJob(r)
	was := p.closed(r.Task)
	p.foldLoop(r)
	if !was && p.closed(r.Task) || r.Kind == event.KindFact && r.Step == event.StepDropped {
		p.clear(r.Task) // merged, dropped or rejected: its watchdog facts end, an asks too (state model rows 12/16a)
		p.waitMeets(r.Task, waitEnded)
	}
	p.foldLanes(r)
	p.foldStart(r)
	p.foldNightly(r)
	p.foldPause(r)
	p.foldConfig(r)
	p.foldSpecSet(r)
	p.foldInterrupt(r)
	p.foldSession(r)
	p.foldSessionDelete(r)
	p.foldMsg(r)
	p.foldWatch(r)
	if d, ok := p.folded.rv.Fold(r); ok {
		p.foldReview(r, d) // before idle: a review request in flight ends the idle epoch
	}
	p.foldIdle(r)
	p.foldOwnerPrompt(r)
	p.foldOwnerAnswer(r)
	p.foldOwnerStart(r)
	p.foldVersion(r)
	p.foldOwnerWaiting(r)
	p.foldNeedsNoted(r)
	p.foldBlockedNoted(r)
	p.foldWake(r)
	if p.folded.lr.live {
		_ = p.syncLanes() // a failed write is tried again (the check's pass logs it)
	}
}

// lateSubmission: r submits a task that is ended or being dropped: it cannot reopen the task or reclaim its old lane.
func (p *proj) lateSubmission(r event.Record) bool {
	if r.Kind != event.KindFact || r.Step != event.StepSubmitted {
		return false
	}
	mt := p.folded.loop[r.Task]
	return mt != nil && (states[mt.state].ended || mt.state == stDropping)
}

// fold folds a watchdog fact (a merge-loop needs-you is the loop's: foldLoop); one of a closed task is discarded
// (recorded after its end, as a stop picked before it; a new dispatch reopens the task).
func (p *proj) fold(r event.Record) {
	switch r.Step {
	case event.StepStalled, event.StepNeedsYou:
		if !r.Fact().Merge && !p.closed(r.Task) {
			if isAsk(r) { // the worker's Blocked: report ends its unreported stop's question
				p.unreportedEnds(r.Task)
			}
			p.folded.active[r.Task] = append(p.folded.active[r.Task], r)
		}
	case event.StepResumed:
		switch {
		case r.Task == event.TrustTask: // one pane's dialog answered: the others stay
			p.trustAnswered(r.Fact().Pane)
		case r.Fact().Cause == causeUnreported: // the worker's next turn began: its unreported stop's question ends
			p.unreportedEnds(r.Task)
		default:
			p.resume(r.Task)
		}
	case event.StepUnblocked:
		if p.question(r.Task) { // obor resume --regate of a worker's question: the question ends with it
			p.answered(r.Task)
		}
	}
}

// resume ends task's watchdog facts that its worker's activity ends (a resumed fact's fold): all but a question
// (its Blocked: report's: obor resume, the task's submission or a drop ends it, state model row 12; its unreported
// stop's: its next turn's start too, unreportedEnds).
func (p *proj) resume(task string) {
	delete(p.folded.woke, task)
	p.waitMeets(task, waitResumed)
	var kept []event.Record
	for _, f := range p.folded.active[task] {
		if isAsk(f) || isUnreported(f) {
			kept = append(kept, f)
		}
	}
	if len(kept) == 0 {
		p.clear(task)
		return
	}
	p.folded.active[task] = kept
}

// closed: task ended (its merge loop ended: merged, dropped or rejected; a new dispatch reopens it): the state
// table's ended column.
func (p *proj) closed(task string) bool {
	mt := p.folded.loop[task]
	return mt != nil && states[mt.state].ended
}

// clear drops task's watchdog facts in force.
func (p *proj) clear(task string) {
	delete(p.folded.active, task)
	delete(p.folded.woke, task)
}

// asks: task has its worker's Blocked: report's question in force (needs-you{asks: …}; its lane row's blocked). An
// unreported stop's question is not one, so the Stop hook nudges the worker's next stop loop again.
func (p *proj) asks(task string) bool {
	return slices.ContainsFunc(p.folded.active[task], isAsk)
}

// question: task has a worker's question in force, its Blocked: report's (asks) or its unreported stop's (isUnreported):
// the rules both reach read it (the watchdog's wait, obor resume's answer, one question at a time).
func (p *proj) question(task string) bool {
	return slices.ContainsFunc(p.folded.active[task], func(f event.Record) bool { return isAsk(f) || isUnreported(f) })
}

// unreported: task has its worker's unreported stop's question in force (needs-you{unreported: …}).
func (p *proj) unreported(task string) bool {
	return slices.ContainsFunc(p.folded.active[task], isUnreported)
}

// isAsk: the fact f is a worker's Blocked: report's question.
func isAsk(f event.Record) bool {
	return f.Step == event.StepNeedsYou && strings.HasPrefix(f.Fact().Reason, reasonAsks)
}

// unreportedEnds ends task's unreported stop's question (fact resumed{cause unreported}: its worker's next turn began;
// or its Blocked: report, which asks in its place), the other facts in force kept; its stall timer starts afresh (the
// time the worker waited on its question is no stall).
func (p *proj) unreportedEnds(task string) {
	if !p.unreported(task) {
		return
	}
	p.folded.active[task] = slices.DeleteFunc(p.folded.active[task], isUnreported)
	if len(p.folded.active[task]) == 0 {
		delete(p.folded.active, task)
	}
	if w := p.tasks[task]; w != nil {
		w.quietSince, w.seenWrite = time.Time{}, time.Time{}
	}
}

// watched: task has a watchdog fact in force that its worker's activity ends: any but a question (obor resume ends
// it; an unreported stop's, its next turn's start).
func (p *proj) watched(task string) bool {
	return slices.ContainsFunc(p.folded.active[task], func(f event.Record) bool { return !isAsk(f) && !isUnreported(f) })
}

// has: task has an active fact step{reason}.
func (p *proj) has(task, step, reason string) bool {
	for _, f := range p.folded.active[task] {
		if f.Step == step && f.Fact().Reason == reason {
			return true
		}
	}
	return false
}

// onAPerson: task has a needs-you in force, of any cause: the watchdog's blocked, agent exited or stalled, the merge
// loop's failed step or undelivered job, a hold. Someone answers it (obor resume, obor drop), however long that takes.
// A project key (msg, nightly, …) names no task and is on nobody's person. Under mu.
func (p *proj) onAPerson(task string) bool {
	if task == "" || event.ProjectKey(task) {
		return false
	}
	for _, f := range p.folded.active[task] {
		if f.Step == event.StepNeedsYou {
			return true
		}
	}
	return false
}

// setLanes installs p's lanes as read now. A task a lane took since the last read starts with no timer running; a
// task no lane holds open any more (submitted and in the merge loop, lane freed or moved on) has no watchdog in force
// (nothing recorded; the lanes table follows). An unknown lane (its read failed) is no observation: it keeps the task
// it held (keptTask) and that task its facts; a lane read now that holds the task wins.
func (p *proj) setLanes(ls []port.Lane) {
	ls = append([]port.Lane(nil), ls...)
	for i, l := range ls {
		if l.State == port.LaneUnknown && l.Task == "" {
			ls[i] = p.keptTask(l)
		}
	}
	p.lanes = ls
	open := map[string]port.Lane{}
	for _, unknown := range []bool{true, false} { // the lanes read last: one read now wins over an unknown one
		for _, l := range ls {
			if (l.State == port.LaneUnknown) == unknown && l.Task != "" && !p.folded.loop[l.Task].inLoop() {
				open[l.Task] = l
			}
		}
	}
	for task, w := range p.tasks {
		if l, ok := open[task]; !ok || l.Name != w.lane.Name {
			delete(p.tasks, task)
		}
	}
	for task, l := range open {
		if w := p.tasks[task]; w != nil {
			w.lane = l
		} else {
			p.tasks[task] = &watch{lane: l}
		}
	}
	cleared := false
	for task := range p.folded.active {
		if _, ok := open[task]; !ok && !event.ProjectKey(task) {
			p.clear(task)
			cleared = true
		}
	}
	if cleared && p.folded.lr.live {
		_ = p.syncLanes() // the rows follow this clear as they follow a fold (a row's blocked); a failed write is tried again
	}
}

// keptTask is unknown lane l with the task it held before its read failed: its watch's (the watchdog's last
// look, or a worker's stop since), else the last read's, else (a restart: none of those) the newest folded dispatch on
// it whose attempt awaits its worker's task_done; none of these: l as read. Its agent, the store's row unread, is the
// last read's.
func (p *proj) keptTask(l port.Lane) port.Lane {
	var prev port.Lane
	for _, x := range p.lanes {
		if x.Name == l.Name {
			prev = x
		}
	}
	l.Agent = cmp.Or(l.Agent, prev.Agent)
	for _, task := range p.openTasks() {
		if w := p.tasks[task]; w.lane.Name == l.Name {
			l.Task, l.Agent = task, cmp.Or(l.Agent, w.lane.Agent)
			return l
		}
	}
	if prev.Task != "" {
		l.Task = prev.Task
		return l
	}
	var newest int64
	for _, t := range p.loopTasks() {
		if m := p.folded.loop[t]; m.lane == l.Name && m.awaitsTaskDone() && (l.Task == "" || m.dispSeq > newest) {
			l.Task, newest = t, m.dispSeq
		}
	}
	if l.Task != "" {
		l.Agent = cmp.Or(l.Agent, p.folded.loop[l.Task].agent)
	}
	return l
}

// roleKind is role's kind as configured: its type's kind, else agents.Default (as launch starts it).
func roleKind(cfg *config.Config, role string) string {
	rc, _ := cfg.Role(role)
	if lt, ok := cfg.Model(rc.Type); ok && lt.Kind != "" {
		return lt.Kind
	}
	return agents.Default
}
