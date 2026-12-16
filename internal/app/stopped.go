package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"obor/internal/app/event"
	"obor/internal/app/outbox"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"strings"
	"time"

	"obor/internal/agents"
)

// A Claude agent whose turn ended on an API error (docs/state-model.md row 50): Claude Code fires StopFailure
// instead of Stop, and its hook (`obor hook stop-failure`) sends serve the agent, the error (rate_limit, overloaded,
// billing_error, … unknown: any value, no mapping) and its details. Serve records fact stopped{agent, error, details}:
//   - a role agent (the reviewer, the deep dive, the advisor, the integrator, …): the fact carries the lead's line
//     "[obor] <agent> stopped: <error> (<details>)" and ends the agent's open brief, so no finished line follows for it
//     (a verify's brief ends failed, the line "[obor] <RV-n> verify failed: <agent> stopped: …; serve retries
//     when the reviewer is idle", reviewverify.go);
//   - a worker with an open task: the fact carries the task and the watchdog's needs-you{<agent> stopped: <error>
//     (<details>)} of it (cause stopped), folded from the fact itself, live and on replay (one record, no second
//     append to lose); its needs-you line "[obor] needs-you <T-xx> (<LANE>): …" to the lead as any other's.
//
// The stop ends with the agent's next turn. A role agent's next brief is a new one, its finished line as usual. A
// worker's needs-you ends (fact resumed, cause stopped) on evidence of a new turn: its next UserPromptSubmit or Stop
// hook sends serve a turn request (turnCall). Its pane's working status never ends it (judge): herdr's status and the
// time it was seen say nothing of which turn it is.
//
// A worker of a kind with no such hook whose transcript records its turns (agents.Caps.Status transcript: Codex) is read
// instead: idle with an open task, its transcript's last turn ended on an error (a usage limit) → the same fact
// stopped, its needs-you and lead line, with the turn (turnStop); once per turn, as its call id is the turn's. A later
// turn in the transcript (its start, read whatever the pane's status) ends it: fact resumed (cause stopped), and the
// same check goes on to judge what the worker shows (a turn that resumed into a dialog: needs-you{blocked} at once).
//
// A role agent's stop on a usage limit with its brief open keeps the brief open: the stop is on it (Brief,
// Reset) until the agent's next turn (fact turned: its UserPromptSubmit or Stop hook's turn request, or a Codex
// rollout's later turn, roleTurns), and serve wakes it after the reset (stopwake.go). Its finished line comes after.
//
// A turn's start and its end are different evidence. The evidence: a hook's turn request
// (UserPromptSubmit: the start; Stop: the end, TurnReq.Ended), or a transcript's last turn (Codex: task_started the
// start; task_complete, turn_aborted the end, with its error; agents.Turn.Ended). What it does is decided in one place,
// turnDecide, from the state it meets: an interrupt in force (a role agent's brief, a worker's wait: its agent's turn T
// interrupted, its next turn not begun); a stop in force; for the brief, a turn followed (one started since the stop or
// the interrupt, its end not seen yet) and the brief's turn: its work seen (its pane working since its line), or a
// transcript's turn that is the brief's own by its id (outbox.Brief.Owns; roleTurns); the transcript's turn read just
// before the brief's line went out (Brief.Prior) is never the brief's.
//
// An interrupt keeps T's identity (fact interrupted's Turn), and the evidence is compared to it (turnIs): a
// transcript's turn by its id (Codex: the rollout's turn_id; T is the transcript's last turn read before the keys go
// out); a hook's start is another turn's by its order (T began before the interrupt); a hook's end and a working status
// carry none (Claude, OpenCode, agy and pi report their turns by hook: no turn id). With no stop in force, the
// interrupt decides first:
//
//	interrupt  evidence                                  | act
//	yes        a start (or a working read) of turn ≠ T    | resume: the interrupt ends, the brief follows the turn, its
//	                                                      | finish not armed (a read: no ready sample needed first)
//	yes        any evidence of T itself                   | none: the interrupted turn's own end is no finish (nor a stop)
//	yes        a completed turn ≠ T, its start never seen | the turn's end as the table below has it, the turn followed:
//	                                                      | finish, or stop on an error; the interrupt ends with it
//	yes        a start, no identity                       | resume (a transcript's: read only once the pane was ready
//	                                                      | since the interrupt, Brief.IdleSeen; a worker's: judge's
//	                                                      | working rule, interruptEnds)
//	yes        an end, no identity                        | none
//
// The turn read just before the brief's line went out decides nothing (act none), whatever else is in force.
//
// A stop in force decides by its own rows below, an interrupt beside it or not: a stopped agent was idle, so the
// evidence of a later turn is no interrupted turn's. A held brief (outbox.Brief.Running: its agent's last stop
// reported background work still running) takes a turn's start as a stop in force does: the brief follows that turn,
// and only the turn's end (or its work seen and the pane idle again) finishes it; an end meets the hold unchanged
// (the stop's own fact hold, turnCall's, decides first).
//
//	stop  held  followed  evidence     work seen  the brief's own      | act
//	yes   -     -         start        -          -                    | resume: the stop ends, the brief stays open,
//	                                                                   | its finish not armed
//	yes   -     -         end          -          -                    | finish: the stop ends, the turn's work is done
//	                                                                   | (its line when idle)
//	yes   -     -         end, error   -          -                    | stop: a new stop (a usage limit: the brief
//	                                                                   | stays open)
//	no    yes   -         start        -          -                    | resume: the hold ends, the brief follows the
//	                                                                   | turn, its finish not armed
//	no    no    yes       start        -          -                    | none: the turn followed still runs
//	no    -     yes       end          -          -                    | finish
//	no    -     yes       end, error   -          -                    | stop
//	no    no    no        start        -          -                    | none: seen work arms the finish by itself
//	no    -     no        end          -          -                    | none: likewise (a turn that ended unseen: the
//	                                                                   | brief stays open)
//	no    -     no        end, error   yes        -                    | stop
//	no    -     no        end, error   no         yes                  | stop: a transcript's turn that failed between
//	                                                                   | two samples (Codex: its first turn on a usage
//	                                                                   | limit)
//	no    -     no        end, error   no         no                   | none: no turn of the brief (an earlier one, or
//	                                                                   | one no identity proves)
//
// "The brief's own" is a transcript's turn by its id (outbox.Brief.Owns): a brief's line records its agent's
// transcript's last turn read just before the line goes out, when it has ended (its delivery intent's Turn; for a fresh
// brief, before its running agent is stopped for the start; a turn still running may take the line: none recorded),
// and any other turn is the brief's; a brief a start carried, with no turn
// read (no line: a review's start; its line's delivery a start of the stopped agent), owns every turn of its new
// session. A line delivered with no turn read (its transcript unreadable then, or a delivery refused and tried again on
// the same intent) owns none: its work seen decides, never a bare end. A hook's evidence carries no turn id: never.
//
// A role agent's resume is fact turned{worked: false} (the brief follows the turn), its finish fact turned{worked:
// true}, its stop fact stopped (a transcript turn's stop ends the brief's interrupt too); the folds read those facts,
// live and on replay alike, an interrupt's T with it. A worker has no brief: never a turn followed, its open task its
// work; resume and finish are both fact resumed (cause stopped, or interrupted for its interrupt wait), and a new stop
// met with a stop or an interrupt in force ends that one first (fact resumed), the next check recording the new one.
// A transcript's error end counts once (its turn's call id) and only with the pane idle.

const (
	causeStopped = "stopped" // a watchdog needs-you's cause: the worker's turn ended on an API error
	// causeInterrupted is a resumed fact's cause: the end of an interrupted worker's wait (interrupt.go)
	causeInterrupted = "interrupted"
	// causeUnreported is a resumed fact's cause: the end of a worker's unreported stop's question, its next turn's
	// start (turnCall)
	causeUnreported = "unreported"
)

// stoppedCall answers the socket's stopped request (the StopFailure hook of agent c.Agent). A call id is required and
// a repeated one gets the stored reply. The lead's own stop (and a session of no role) is recorded, no line.
func (a *App) stoppedCall(c wire.StoppedReq) (string, error) {
	if c.CallID == "" || c.Agent == "" {
		return "", errors.New(wire.MethodStopped + ": a call id and the agent are required")
	}
	p, reply, stored := a.callProj(wire.MethodStopped, c.Envelope)
	switch {
	case p == nil:
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodStopped, c.Root)
	case stored:
		return reply, nil
	}
	a.mu.Lock()
	task, w := "", (*watch)(nil)
	if c.Role == "worker" {
		task, w = p.stoppedTask(c.Lane, c.Agent)
	}
	role := c.Role != "worker" && c.Role != "lead" && c.Role != "none" && c.Role != "" && c.Agent != p.out.Lead()
	kind, pane := "", port.Pane{}
	if role {
		if wi := a.whereIs(p, c.Agent); wi.State == Identified {
			kind = wi.Pane.Agent
		}
	}
	if w != nil {
		pane = w.agent
		if at, _ := a.agentOf(p, w.lane); at.State == Identified {
			pane = at.Pane
		}
		kind = pane.Agent
	}
	d, said := newStop(c.Agent, c.Error, c.Details, c.CallID)
	if role {
		a.roleStop(p, &d, said, kind, time.Time{})
	}
	if w != nil {
		a.workerStop(p, &d, said, task, w, pane)
		d.NeedsYou.Limit, d.NeedsYou.Reset = p.limitOf(pane.Agent, d.Error, c.Details, time.Time{}, a.opt.Now())
	}
	a.mu.Unlock()

	if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepStopped, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodStopped, p.name)
	}
	a.wake()
	return d.Reply, nil
}

// newStop is fact stopped's data for agent's error ("": unknown) and details, recorded by call id, and the stop as
// its lines say it: "<agent> stopped: <error> (<details>)".
func newStop(agent, errText, details, callID string) (outbox.Stopped, string) {
	if errText == "" {
		errText = "unknown"
	}
	said := agent + " stopped: " + errText
	if details != "" {
		said += " (" + details + ")"
	}
	return outbox.Stopped{Agent: agent, Error: errText, Details: details,
		Message: event.Message{From: "obor", Call: callID, Reply: "STOPPED " + agent + " (recorded)"}}, said
}

// workerStop makes d the stop of the worker with open task task (its watch w, its agent in pane): the task, and the
// needs-you of it that the fact puts in force (under mu).
func (a *App) workerStop(p *proj, d *outbox.Stopped, said, task string, w *watch, pane port.Pane) {
	d.Task, d.Reply = task, "STOPPED "+d.Agent+" (needs-you "+task+")"
	d.NeedsYou = &event.FactData{Lane: w.lane.Name, Machine: Machine, Group: pane.Group,
		Pane: pane.ID, Agent: a.shownAs(p, pane), Reason: said, Cause: causeStopped}
}

// roleStop makes d the stop of role agent d.Agent (not the lead), its kind kind ("": the default), the reset its
// transcript read turn (zero: none): the lead's line; with a brief open, a usage limit stops the brief (Brief, Reset:
// it stays open, its agent woken after the reset), any other error ends it (no finished line for it; a verify's brief:
// the verify rule briefs it again). Under mu.
func (a *App) roleStop(p *proj, d *outbox.Stopped, said, kind string, turn time.Time) {
	d.To, d.Line = p.out.Lead(), "[obor] "+said
	d.Reply = "STOPPED " + d.Agent + " (the lead is told)"
	b := p.out.Brief(d.Agent)
	if b == nil {
		return
	}
	limit, reset := p.limitOf(kind, d.Error, d.Details, turn, a.opt.Now())
	if !limit {
		d.Ends = d.Agent // the brief is over: this line, not a finished line
		return
	}
	d.Brief, d.Reset = b.Seq(), reset
}

// limitOf reads an agent's stop on errText (details), seen at at, by its agent's kind (agents.Kind.Reset): limit,
// it is a usage or rate limit; reset, when it resets as Unix seconds (the transcript's, turn, when it records one;
// 0: unknown).
func (p *proj) limitOf(kind, errText, details string, turn, at time.Time) (limit bool, reset int64) {
	k := p.kind(cmp.Or(kind, agents.Default))
	if k == nil {
		return false, 0
	}
	r, limit := k.Reset(errText, details, at)
	if !turn.IsZero() {
		r = turn
	}
	if !limit || r.IsZero() {
		return limit, 0
	}
	return true, r.Unix()
}

// turnsRead: the agents of kind have their turns read from their transcripts (agents.TurnsRead: Caps.Status transcript).
func (p *proj) turnsRead(kind string) bool {
	k := p.kind(kind)
	return k != nil && agents.TurnsRead(k)
}

// turnAct is what a turn's evidence does (turnDecide).
type turnAct int

const (
	turnNone   turnAct = iota // nothing
	turnResume                // the stop ends; the turn has only begun
	turnFinish                // the stop, or the turn followed, ends with the turn's end: the work is done
	turnStop                  // a new stop
)

// turnIs is what the evidence's turn is to the interrupted turn T (see above).
type turnIs int

const (
	turnUnknown turnIs = iota // no identity: a hook's end, a kind or a read that gives no id, T's id unknown
	turnSame                  // T itself
	turnOther                 // another turn
)

// turnOf compares a transcript's turn id to the interrupted turn's, t ("": either is unknown).
func turnOf(t, id string) turnIs {
	switch {
	case t == "" || id == "":
		return turnUnknown
	case id == t:
		return turnSame
	}
	return turnOther
}

// hookTurn is a hook's turn request to the interrupted turn: a start is another turn's (T began before the
// interrupt), an end carries no identity.
func hookTurn(ended bool) turnIs {
	if ended {
		return turnUnknown
	}
	return turnOther
}

// turnCase is a turn's evidence and the state it meets (see above): an interrupt in force and the evidence's turn to
// the interrupted one, a stop in force, a held brief (its last stop reported running work), a turn followed (a role
// agent's brief), the work seen (a worker: always); the evidence the turn's end (false: its start), on an error.
type turnCase struct {
	interrupted      bool
	turn             turnIs
	stopped, held    bool
	followed, worked bool
	own              bool // a transcript's turn that is the brief's by its id (outbox.Brief.Owns)
	prior            bool // the transcript's turn read just before the brief's line went out (Brief.Prior)
	ended, failed    bool
}

// turnDecide is the table above: what the evidence of c does.
func turnDecide(c turnCase) turnAct {
	if c.prior { // the turn before the brief's line: never the brief's
		return turnNone
	}
	if c.interrupted && !c.stopped {
		switch {
		case c.turn == turnSame:
			return turnNone
		case !c.ended:
			return turnResume
		case c.turn == turnUnknown:
			return turnNone
		}
		c.followed = true // a completed turn after the interrupt: the brief's turn, its start missed
	}
	switch {
	case !c.ended && (c.stopped || c.held):
		return turnResume
	case !c.ended:
		return turnNone
	case c.failed && (c.stopped || c.followed || c.worked || c.own):
		return turnStop
	case !c.failed && (c.stopped || c.followed):
		return turnFinish
	}
	return turnNone
}

// counts: a transcript's turn t is evidence now (pane's status, done: its stop is recorded already): an error end only
// with the pane idle, once.
func counts(t agents.Turn, status string, done bool) bool {
	return t.Error == "" || (Ready(status) && !done)
}

// turnStop decides task's stop and interrupt wait from its worker's transcript (ev, sampled by pane), for a kind whose
// turns are read (under mu; true: the turn ended on an error and its stop was recorded, so nothing else is decided for
// task in this check), by turnDecide:
//   - a stop in force read from the transcript, and a later turn there (another id), its start or its end → fact
//     resumed (cause stopped), and the check goes on to judge what the resumed worker shows now;
//   - else an interrupt wait in force with its turn's id, and a turn there of another id, its start (whatever the
//     pane's status) or its end → fact resumed (cause interrupted), the same; a turn on an error ends the wait first,
//     the next check recording its stop; the interrupted turn itself → nothing;
//   - none in force, its last turn ended on an error, the worker idle, no stop recorded for that turn → fact stopped
//     (call id "turn.<id>": a replay folds it into the calls, so the turn is never recorded twice).
//
// A stop the hook reported (no turn) is left to its hook (turnCall); a wait with no turn's id, to judge and sample.
func (a *App) turnStop(p *proj, task string, w *watch, ev map[string]*evidence) bool {
	at, _ := a.agentOf(p, w.lane)
	if at.State != Identified {
		return false
	}
	o := at.Pane
	e := ev[o.ID]
	if e == nil || !e.turned {
		return false
	}
	f, stopped := p.stop(task)
	if stopped && (f.Fact().Turn == "" || f.Fact().Turn == e.turn.ID) {
		return false
	}
	callID := "turn." + e.turn.ID
	_, done := p.folded.calls[verdictStep(wire.MethodStopped, callID)]
	if !counts(e.turn, o.Status, done) {
		return false
	}
	is := turnOf(p.interruptTurn(task), e.turn.ID)
	interrupted := p.interrupted(task) && is != turnUnknown // no identity: the wait is judge's and sample's
	act := turnDecide(turnCase{interrupted: interrupted, turn: is, stopped: stopped, worked: true, ended: e.turn.Ended,
		failed: e.turn.Error != ""})
	if act == turnNone {
		return false
	}
	if act != turnStop || stopped || interrupted { // the stop or the wait in force ends (a new stop: the next check)
		cause := causeStopped
		if !stopped {
			cause = causeInterrupted
		}
		a.fact(p, task, w, verdict{step: event.StepResumed, cause: cause, pane: o})
		return false // judge decides on the same check: a dialog the resumed turn shows is the owner's now
	}
	d, said := newStop(cmp.Or(w.lane.Agent, a.shownAs(p, o)), e.turn.Error, e.turn.Details, callID)
	a.workerStop(p, &d, said, task, w, o)
	d.NeedsYou.Turn = e.turn.ID
	d.NeedsYou.Limit, d.NeedsYou.Reset = p.limitOf(o.Agent, e.turn.Error, e.turn.Details, e.turn.Reset, a.opt.Now())
	data, _ := json.Marshal(d) // plain structs: cannot fail
	r, err := p.log.Append(event.Record{Task: event.MsgTask, Step: event.StepStopped, Kind: event.KindFact, Data: data}, a.opt.Now())
	if err != nil {
		a.logf("FAIL event log of %s: %v", p.name, err)
		return false
	}
	_ = a.appended(p, r) // the stop is recorded: a lane-row write that fails is tried again on the next change
	a.logf("%s %s %s (%s, turn %s)", p.name, task, r, w.lane.Name, e.turn.ID)
	return true
}

// foldStop puts in force the worker's needs-you a stopped fact r with data d carries (foldMsg): a fact of d's task
// with r's seq and time, unless the task has the same one in force or is closed (the task was picked before
// its merge, drop or reject and the stop recorded after it).
func (p *proj) foldStop(r event.Record, d outbox.Stopped) {
	if d.Task == "" || d.NeedsYou == nil || p.has(d.Task, event.StepNeedsYou, d.NeedsYou.Reason) || p.closed(d.Task) {
		return
	}
	data, _ := json.Marshal(d.NeedsYou) // strings: cannot fail
	p.folded.active[d.Task] = append(p.folded.active[d.Task], event.Record{Seq: r.Seq, TS: r.TS, Task: d.Task, Step: event.StepNeedsYou,
		Kind: event.KindFact, Data: data})
}

// turnCall answers the socket's turn request (a worker's UserPromptSubmit or Stop hook): a new turn of agent c.Agent
// began or ended (c.Ended), decided by turnDecide: its task's stop, in force, ends: fact resumed (cause stopped); else
// its interrupt wait, in force, ends at the turn's start: fact resumed (cause interrupted). Nothing in force (the usual
// case), or no open task: nothing recorded. A repeat finds it ended: no call id needed. First, for any agent with an
// open brief, a stop (c.Ended) sets its running-work hold (Brief.Running, briefDone) when it reports background work
// still running (c.Running) and clears it when it reports none; each change of it is a fact hold (none for an
// unchanged value), so a restart keeps it. A turn's start writes no hold: it ends a hold by the brief following the
// turn (roleTurn, turnDecide). A role agent's request goes on to roleTurn.
//
// A worker's Stop hook that lets a stop through on stop_hook_active while its lane's task awaits its task_done and
// no background work runs (guard.Stop) marks its turn request Unreported: the worker stopped with no report, most
// likely on a question asked in chat. If the task still awaits its task_done in the loop when the call arrives, with
// no question in force (its Blocked: report's, or this one already), serve records the worker's unreported stop at
// once: fact needs-you{unreported: <agent> stopped without a report (a question in chat?): read its pane <pane>}. Its
// own reason, not a Blocked: report's question (asks), though the rules of a question reach it too (question: the
// lead's line, obor resume's answer, no stall), its owner note the dialog note's (atDialogNeeds: the lane floor, held
// while the owner looks, withdrawn when it ends). It ends at the worker's next turn's start (this call with c.Ended
// unset, the kind's prompt hook: the owner typed in the pane, a line, any prompt): fact resumed{cause unreported},
// which a replay folds the same; a later unreported stop raises a fresh one. The Stop hook's own continuation in its
// stop loop is no turn's start: no kind runs its prompt hook for it (Claude's and agy's continue the turn, OpenCode's
// marked prompt and pi's custom run skip it). It ends too as a question does: obor resume, the task's submission, a
// drop, or the worker's Blocked: report (fold). It leaves the lane row's blocked unset (asks), so the worker's next
// stop loop is nudged again.
func (a *App) turnCall(c wire.TurnReq) (string, error) {
	if c.Agent == "" {
		return "", errors.New(wire.MethodTurn + ": the agent is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.projAt(c.Root)
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodTurn, c.Root)
	}
	if b := p.out.Brief(c.Agent); b != nil && c.Ended {
		was, on := b.Running, c.Running
		if was != on {
			if !a.recordLocked(p, event.Record{Task: event.MsgTask, Step: event.StepHold, Kind: event.KindFact},
				outbox.Hold{To: c.Agent, Brief: b.Seq(), On: on}) {
				return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodTurn, p.name)
			}
			if was {
				a.wake() // its idle pane may finish the brief now: the next pass looks
			}
		}
	}
	if c.Role != "worker" {
		return a.roleTurn(p, c)
	}
	task, w := p.stoppedTask(c.Lane, c.Agent)
	if w == nil {
		return "TURN " + c.Agent + " (no stop)", nil
	}
	pane := w.agent
	if at, _ := a.agentOf(p, w.lane); at.State == Identified {
		pane = at.Pane
	}
	reply := "TURN " + c.Agent + " (no stop)"
	stopped := p.stops(task)
	if turnDecide(turnCase{interrupted: p.interrupted(task), turn: hookTurn(c.Ended), stopped: stopped, worked: true,
		ended: c.Ended}) != turnNone {
		v, ended := verdict{step: event.StepResumed, pane: pane, cause: causeInterrupted}, "interrupt"
		if stopped {
			v.cause, ended = causeStopped, "stop"
		}
		if !a.fact(p, task, w, v) {
			return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodTurn, p.name)
		}
		reply = "TURN " + c.Agent + " (the " + ended + " of " + task + " ended)"
	}
	if !c.Ended {
		if !p.unreported(task) {
			return reply, nil
		}
		if !a.fact(p, task, w, verdict{step: event.StepResumed, cause: causeUnreported, pane: pane}) {
			return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodTurn, p.name)
		}
		return "TURN " + c.Agent + " (the unreported stop of " + task + " ended)", nil
	}
	if !c.Unreported {
		return reply, nil
	}
	if current, _ := p.workerTask(c.Lane, c.Agent); current != task || p.question(task) {
		return reply, nil // submitted, its Blocked: report (or this question) in force, or no task awaits its report
	}
	agent := cmp.Or(a.shownAs(p, pane), c.Agent)
	v := verdict{step: event.StepNeedsYou, reason: unreportedReason(agent, pane.ID), pane: pane}
	if !a.fact(p, task, w, v) {
		return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodTurn, p.name)
	}
	a.wake() // the needs rule lines it and the dialog-note rule notes it at the next pass
	return "TURN " + c.Agent + " (needs-you " + task + ": stopped without a report)", nil
}

// reasonUnreported starts the reason of a worker's unreported stop (needs-you{unreported: …}).
const reasonUnreported = "unreported: "

// unreportedReason is the reason of a worker's unreported stop: agent stopped with its task awaiting its task_done,
// its pane pane ("": unknown).
func unreportedReason(agent, pane string) string {
	r := reasonUnreported + agent + " stopped without a report (a question in chat?): read its pane"
	if pane != "" {
		r += " " + pane
	}
	return r
}

// isUnreported: the fact f is a worker's unreported stop: its question in chat, read from its pane.
func isUnreported(f event.Record) bool {
	return f.Step == event.StepNeedsYou && strings.HasPrefix(f.Fact().Reason, reasonUnreported)
}

// roleTurn is turnCall for role agent c.Agent (under mu, released while the fact is recorded), by turnDecide: its
// brief's interrupt, stop or running-work hold in force ends at the turn's start (fact turned: the brief follows the
// turn, its finished line waits for the turn's end or its work), the turn's end finishes a stop or a turn followed
// (fact turned, worked: the finished line when idle), also when the start was missed; an end hook while interrupted
// (it carries no turn's identity: the interrupted turn's own) does nothing. Neither: nothing.
func (a *App) roleTurn(p *proj, c wire.TurnReq) (string, error) {
	b := p.out.Brief(c.Agent)
	if b == nil {
		return "TURN " + c.Agent + " (no stop)", nil
	}
	stopped := b.Stop() != nil
	act := turnDecide(turnCase{interrupted: b.Interrupted(), turn: hookTurn(c.Ended), stopped: stopped,
		held: b.Running, followed: b.Followed(), worked: b.Worked(), ended: c.Ended})
	if act == turnNone {
		return "TURN " + c.Agent + " (no stop)", nil
	}
	reply := "TURN " + c.Agent + " (the stop of its brief ended)"
	switch {
	case stopped:
	case b.Interrupted():
		reply = "TURN " + c.Agent + " (the interrupt of its brief ended)"
	case b.Running && !c.Ended:
		reply = "TURN " + c.Agent + " (the hold of its brief ended: the brief follows the turn)"
	}
	if act == turnFinish {
		reply = "TURN " + c.Agent + " (its brief's turn ended)"
	}
	d := outbox.Turned{To: c.Agent, Brief: b.Seq(), Worked: act == turnFinish}
	a.mu.Unlock()
	ok := a.record(p, event.Record{Task: event.MsgTask, Step: event.StepTurned, Kind: event.KindFact}, d)
	a.mu.Lock()
	if !ok {
		return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodTurn, p.name)
	}
	return reply, nil
}

// stoppedTask is the open task of the worker a call names (its lane on, else the lane its agent works in) and its
// watch; "" and nil when it has none (under mu). The loop decides which task that is (workerTask): a watch is used only
// if it is that task's, and a watch of another task on its lane is stale (the lane's old task ended and this one was dispatched
// since the watchdog's last look), dropped as the next check would. A task dispatched since that look has no
// watch yet: one is installed as the check would (a worker may stop before that look). With no such loop task
// the watch on the call's lane stands.
func (p *proj) stoppedTask(on, agent string) (string, *watch) {
	if task, lane := p.workerTask(on, agent); task != "" {
		if w := p.tasks[task]; w != nil && w.lane.Name == lane {
			return task, w
		}
		for other, w := range p.tasks {
			if w.lane.Name == lane {
				delete(p.tasks, other)
			}
		}
		l := port.Lane{Name: lane}
		for _, row := range p.lanes {
			if row.Name == lane {
				l = row
				break
			}
		}
		l.Task = task
		w := &watch{lane: l}
		p.tasks[task] = w
		return task, w
	}
	for _, task := range p.openTasks() {
		w := p.tasks[task]
		if (on != "" && w.lane.Name == on) || (on == "" && w.lane.Agent == agent) {
			return task, w
		}
	}
	return "", nil
}

// workerTask is the current task of the worker a call names and its lane, as the loop holds it (under mu): the task
// whose attempt awaits its worker's task_done on the call's lane on, else on the lane its agent works in; "" when none
// does. Of two such tasks the newest dispatch (highest dispSeq) is the current one, as a lane's task is settled.
func (p *proj) workerTask(on, agent string) (task, lane string) {
	var newest int64
	for _, t := range p.loopTasks() {
		mt := p.folded.loop[t]
		if !mt.awaitsTaskDone() || mt.lane == "" {
			continue
		}
		if (on != "" && mt.lane != on) || (on == "" && p.workerIn(mt.lane) != agent) {
			continue
		}
		if task == "" || mt.dispSeq > newest {
			task, lane, newest = t, mt.lane, mt.dispSeq
		}
	}
	return task, lane
}

// isStop: the fact f is a worker's stop (needs-you, cause stopped).
func isStop(f event.Record) bool {
	return f.Step == event.StepNeedsYou && f.Fact().Cause == causeStopped
}

// stops: task has a worker's stop in force.
func (p *proj) stops(task string) bool {
	_, ok := p.stop(task)
	return ok
}

// stop is task's worker's stop in force (ok false: none).
func (p *proj) stop(task string) (event.Record, bool) {
	for _, f := range p.folded.active[task] {
		if isStop(f) {
			return f, true
		}
	}
	return event.Record{}, false
}
