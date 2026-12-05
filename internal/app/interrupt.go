package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/identity"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
)

// interruptCall answers the socket's interrupt request (the owner's or the lead's, obor interrupt and the web):
// the first half of a stop, the kind's interrupt keys and nothing else. Serve resolves the target through its identity
// table (the same table the launcher's stop reads), sends the keys through the launcher and records fact interrupted
// with the agent, the caller's source, the pane and the reply. The agent keeps running: its job state is unchanged, and
// a worker's turn ending interrupted is an ordinary turn end to serve (the worker's own Stop hook reports it; no stop
// fact and no failed step), never a crash. A repeated call id gets the stored reply, and one repeated while its first
// request still runs waits for that request's reply or refusal (joinCall): the keys go out once.
//
// A lane worker's fact carries its open task: the worker waits on the owner (foldInterrupt), and the watchdog never
// stalls it: quiet for Idle, it records one needs-you{interrupted…} (sample, reasonInterrupted) until the wait ends
// (interruptEnds: its next turn, obor resume's line, its submission, or the task's end or drop), which ends that
// needs-you too. A role agent's fact carries its open brief: the brief's end-of-turn is no finish until its next turn
// (briefDone, turnDecide).
//
// Refused with a code a client decides on (task E's HTTP mapping): disabled (a web-sourced interrupt while the
// project's web.control is off), integrator (serve's job agent: obor resume re-prompts a merge-loop task's job),
// no_agent (no pane proves the agent), stopped (it is at its shell, exited, or the project is stopped), not_identified
// (two panes claim it, or serve is not connected to the terminal). serve_down is the caller's own: no serve answers its
// socket.
func (a *App) interruptCall(ctx context.Context, c wire.InterruptReq) (string, error) {
	if c.CallID == "" || c.Agent == "" {
		return "", interruptRefusal{"no_agent", "interrupt: a call id and the agent are required"}
	}
	if c.Source == "" {
		return "", errors.New("interrupt: a source is required (cli, web)")
	}
	a.mu.Lock()
	p := a.projAt(c.Root)
	a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("interrupt: no served project at %s", c.Root)
	}
	return a.joinCall(ctx, p, wire.MethodInterrupt, c.CallID, func() (string, error) { return a.interrupt(ctx, p, c) })
}

// interrupt is interruptCall's call in p once it holds the call id's claim.
func (a *App) interrupt(ctx context.Context, p *proj, c wire.InterruptReq) (string, error) {
	if c.Role != "" && c.Role != "lead" {
		// leadOrOwner names the envelope's agent as the caller, and this request's agent is the target: its refusal
		// would name the wrong agent.
		return "", fmt.Errorf("interrupt: the lead or the owner ends an agent's turn, not role %s", c.Role)
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", err
	}
	if c.Source == wire.PromptWeb {
		if !fx.Cfg.WebControlOn() {
			return "", interruptRefusal{wire.Disabled, "interrupt: obor web may not interrupt while web.control is off " +
				`(set web.control: "on" in .obor/config.json)`}
		}
		a.mu.Lock()
		class, known := p.webClass(fx.Cfg, c.Agent)
		a.mu.Unlock()
		if known && !wire.WebControls(class, fx.Cfg).Interrupt {
			return "", integratorInterruptRefusal(c.Agent)
		}
	}
	if c.Agent == p.integrator {
		return "", integratorInterruptRefusal(c.Agent)
	}
	if project.Stopped(p.root) {
		return "", interruptRefusal{"stopped", fmt.Sprintf("interrupt: %s is stopped (obor start wakes it)", p.name)}
	}
	a.mu.Lock()
	w := a.whereIs(p, c.Agent)
	read, transcript := w.State == Identified && p.turnsRead(w.Pane.Agent), ""
	if read {
		transcript = a.transcript(p, w.Pane)
	}
	a.mu.Unlock()
	switch w.State {
	case Ambiguous:
		return "", interruptRefusal{"not_identified", "interrupt: " + identity.NotIdentified(c.Agent, w.Panes)}
	case Unavailable:
		switch w.Why {
		case notConnected:
			return "", interruptRefusal{"not_identified", "interrupt: " + c.Agent + ": " + notConnected +
				" (serve is not connected to the terminal)"}
		case noProof:
			return "", interruptRefusal{"no_agent", fmt.Sprintf("interrupt: %s is no agent of %s (no pane proves it)",
				c.Agent, p.name)}
		default:
			return "", interruptRefusal{"stopped", fmt.Sprintf("interrupt: %s is stopped (%s)", c.Agent, w.Why)}
		}
	}
	if fx.Agents == nil {
		return "", fmt.Errorf("interrupt: serve has no launcher for %s", p.name)
	}
	turn := "" // the interrupted turn: the transcript's last before the keys go out (a kind whose turns are read)
	if read {
		if t, ok := a.activity.Turn(p.kind(w.Pane.Agent), w.Pane, transcript); ok {
			turn = t.ID
		}
	}
	line, err := fx.Agents.Interrupt(ctx, c.Agent, w.Pane.ID, w.Pane.Agent)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	task := p.workerTaskOf(fx.Cfg, c.Agent)
	var brief int64
	if b := p.out.Brief(c.Agent); b != nil {
		brief = b.Seq()
	}
	a.mu.Unlock()
	// The request's envelope names the target, not the caller (its one exception): the role says whether the lead or
	// the owner ended the turn.
	from := "owner"
	if c.Role != "" {
		from = c.Role
	}
	d := event.Interrupted{From: from, Agent: c.Agent, Task: task, Brief: brief, Turn: turn, Source: c.Source, Pane: w.Pane.ID,
		Call: c.CallID, Reply: line}
	if !a.record(p, event.Record{Task: event.InterruptTask, Step: event.StepInterrupted, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("interrupt: the event log of %s refused it", p.name)
	}
	return line, nil
}

// integratorInterruptRefusal is an interrupt of the integrator's refusal: serve's job agent takes an obor resume of
// the task its job works on.
func integratorInterruptRefusal(agent string) error {
	return interruptRefusal{"integrator", fmt.Sprintf("interrupt: %s is the integrator, serve's job agent "+
		"(obor resume <T-xx> re-prompts a merge-loop task's job)", agent)}
}

// webClass is agent's role class for the web's rule (under mu), and whether p knows the agent: the integrator, the
// lead, or the class of its config role.
func (p *proj) webClass(cfg *config.Config, agent string) (string, bool) {
	if agent == p.integrator {
		return wire.RoleIntegrator, true
	}
	if lead := p.out.Lead(); lead != "" && agent == lead {
		return wire.RoleLead, true
	}
	info, ok := cfg.AgentLookup(agent, "")
	if !ok {
		return "", false
	}
	return wire.RoleClass(info.Role), true
}

// interruptRefusal is an interrupt's refusal with the closed code a client decides on (the web's API, task E): its
// Error is the prose the CLI prints. The codes are integrator, no_agent, stopped and not_identified.
type interruptRefusal struct {
	code, line string
}

func (r interruptRefusal) Error() string { return r.line }

// Code is the refusal's code (integrator, no_agent, stopped, not_identified).
func (r interruptRefusal) Code() string { return r.code }

// As makes the refusal a wire.Refusal to a caller that reads its code: the socket puts a refused call's code in the
// answer through errors.As, and the web's API decides its status on it.
func (r interruptRefusal) As(target any) bool {
	p, ok := target.(**wire.Refusal)
	if !ok {
		return false
	}
	*p = &wire.Refusal{Code: r.code, Text: r.line}
	return true
}

// workerTaskOf is the open task whose lane's worker is agent (under mu): the lane's agent as read, else its derived
// worker name in cfg; "" for any other agent (the lead, a role agent, a drive agent) or a worker with no open task.
func (p *proj) workerTaskOf(cfg *config.Config, agent string) string {
	for _, task := range p.openTasks() {
		l := p.tasks[task].lane
		if l.Agent == agent || l.Agent == "" && cfg != nil && cfg.AgentName("worker", l.Name) == agent {
			return task
		}
	}
	return ""
}

// The interrupt wait of a task (its worker waits on the owner) ends by one rule, interruptEnds, from the evidence it
// meets while in force:
//
//	evidence                                                     ends
//	a turn's evidence: a turn hook, a transcript's last turn      by turnDecide (stopped.go), against the interrupted
//	                                                              turn's identity: fact resumed{interrupted} (turnCall,
//	                                                              turnStop)
//	a working status, a kind with no turn hook                    yes once its status was ready at a sample since the
//	                                                              interrupt (judge): a working status straight after
//	                                                              the interrupt is the interrupted turn ending
//	a working status, a kind whose hooks report its turns         no: its turn-start hook is the evidence
//	an active child or transcript sample while ready              yes: fact resumed{interrupted} (sample)
//	a resumed fact (an end above, a stall's or a stop's end)      yes (resume)
//	obor resume of the task (its answer)                          yes (answered)
//	the task's submission, end or drop                            yes (foldInterrupt, foldRecord)
//
// Live evidence ends it through the resumed fact it records, so a replay of the log leaves the wait as the facts left
// it: an interrupt with no end after it is in force with its turn's identity, an end recorded stays ended. After an end
// the stall timer runs as usual.

// waitEvidence is what the interrupt wait of a task meets (interruptEnds).
type waitEvidence int

const (
	waitWorking  waitEvidence = iota // a working status sample
	waitActive                       // an active child or transcript sample while ready
	waitResumed                      // a resumed fact of the task
	waitAnswered                     // obor resume of the task
	waitEnded                        // the task's submission, end or drop
)

// waitCase is the evidence the interrupt wait meets: for a working status, whether the worker's kind reports its turns
// by hook (hooked) and whether its status was ready at a sample since the interrupt (idleSeen).
type waitCase struct {
	ev               waitEvidence
	hooked, idleSeen bool
}

// interruptEnds is the table above: the interrupt wait in force ends on c.
func interruptEnds(c waitCase) bool {
	if c.ev == waitWorking {
		return !c.hooked && c.idleSeen
	}
	return true
}

// waitMeets folds evidence ev of task's interrupt wait that a fact carries (resume, answered, foldRecord,
// foldInterrupt): the wait in force ends when interruptEnds says so, and its needs-you (reasonInterrupted) with it.
func (p *proj) waitMeets(task string, ev waitEvidence) {
	if !p.interrupted(task) || !interruptEnds(waitCase{ev: ev}) {
		return
	}
	delete(p.folded.interrupted, task)
	var kept []event.Record
	for _, f := range p.folded.active[task] {
		if f.Step != event.StepNeedsYou || f.Fact().Reason != reasonInterrupted(task) {
			kept = append(kept, f)
		}
	}
	if len(kept) == 0 {
		delete(p.folded.active, task)
		return
	}
	p.folded.active[task] = kept
}

// reasonInterrupted is the reason of the watchdog's needs-you on an interrupted worker of task quiet for Idle (sample):
// the wait's end ends it (waitMeets).
func reasonInterrupted(task string) string {
	return "interrupted by the owner, waiting: obor resume " + task
}

// turnHooked: the agents of kind report their turns by hook (a turn-start hook ends an interrupt wait, not their
// working status). An unknown kind reports none.
func (p *proj) turnHooked(kind string) bool {
	k := p.kind(kind)
	return k != nil && k.Caps().Hooks != agents.HooksNone
}

// foldInterrupt folds an interrupt fact: its call's stored reply, so a retried call id answers the original line
// without sending the keys again, a role agent's open brief as interrupted (outbox.Interrupt), and a lane worker's
// task as interrupted (unless the task is closed), its stall timer starting afresh (a reset event: the time before the
// interrupt counts for nothing) and no ready status seen since; both keep the interrupted turn's identity. The task's
// submission ends the wait here; its other ends are above (interruptEnds).
func (p *proj) foldInterrupt(r event.Record) {
	if r.Kind == event.KindFact && r.Step == event.StepSubmitted {
		p.waitMeets(r.Task, waitEnded)
		return
	}
	if r.Kind != event.KindFact || r.Step != event.StepInterrupted {
		return
	}
	var d event.Interrupted
	if len(r.Data) == 0 || json.Unmarshal(r.Data, &d) != nil {
		return
	}
	if d.Call != "" {
		p.folded.calls[verdictStep(wire.MethodInterrupt, d.Call)] = d.Reply
	}
	if d.Brief != 0 {
		p.out.Interrupt(d.Agent, d.Brief, d.Turn, event.RecordTime(r))
	}
	if d.Task == "" || p.closed(d.Task) {
		return
	}
	p.folded.interrupted[d.Task] = interruptWait{turn: d.Turn, at: event.RecordTime(r)}
	if w := p.tasks[d.Task]; w != nil {
		w.quietSince, w.seenWrite, w.idleSeen = time.Time{}, time.Time{}, false
	}
}

// interruptWait is a task's interrupt wait as folded: the interrupted turn's id ("" when its kind's evidence gives
// none) and the interrupt fact's time (the wait's since).
type interruptWait struct {
	turn string
	at   time.Time
}

// interrupted: task's worker waits on the owner after an interrupt (foldInterrupt).
func (p *proj) interrupted(task string) bool {
	_, ok := p.folded.interrupted[task]
	return ok
}

// interruptTurn is the id of the turn task's worker had interrupted, the wait in force ("": none, or its kind's
// evidence gives none).
func (p *proj) interruptTurn(task string) string { return p.folded.interrupted[task].turn }

// interruptAt is when task's worker was interrupted, the wait in force (zero: none).
func (p *proj) interruptAt(task string) time.Time { return p.folded.interrupted[task].at }
