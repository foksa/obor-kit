package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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
// fact and no failed step), never a crash.
//
// A lane worker's fact carries its open task: the worker waits on the owner (foldInterrupt), and the watchdog treats
// it as quiet on a question (sample: no stalled, no needs-you) until its next active sample (it took a turn: fact
// resumed), obor resume's line (fact answered), its submission, or the task's end or drop.
//
// Refused with a code a client decides on (task E's HTTP mapping): integrator (serve's job agent: obor resume
// re-prompts a merge-loop task's job), no_agent (no pane proves the agent), stopped (it is at its shell, exited, or
// the project is stopped), not_identified (two panes claim it, or serve is not connected to the terminal). serve_down
// is the caller's own: no serve answers its socket.
func (a *App) interruptCall(ctx context.Context, c wire.InterruptReq) (string, error) {
	if c.CallID == "" || c.Agent == "" {
		return "", interruptRefusal{"no_agent", "interrupt: a call id and the agent are required"}
	}
	if c.Source == "" {
		return "", errors.New("interrupt: a source is required (cli, web)")
	}
	p, reply, stored := a.callProj(wire.MethodInterrupt, c.Envelope)
	switch {
	case p == nil:
		return "", fmt.Errorf("interrupt: no served project at %s", c.Root)
	case stored:
		return reply, nil
	}
	if c.Role != "" && c.Role != "lead" {
		// leadOrOwner names the envelope's agent as the caller, and this request's agent is the target: its refusal
		// would name the wrong agent.
		return "", fmt.Errorf("interrupt: the lead or the owner ends an agent's turn, not role %s", c.Role)
	}
	if c.Agent == p.integrator {
		return "", interruptRefusal{"integrator", fmt.Sprintf("interrupt: %s is the integrator, serve's job agent "+
			"(obor resume <T-xx> re-prompts a merge-loop task's job)", c.Agent)}
	}
	if project.Stopped(p.root) {
		return "", interruptRefusal{"stopped", fmt.Sprintf("interrupt: %s is stopped (obor start wakes it)", p.name)}
	}
	a.mu.Lock()
	w := a.whereIs(p, c.Agent)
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
	fx, err := a.loopOf(p)
	if err != nil {
		return "", err
	}
	if fx.Agents == nil {
		return "", fmt.Errorf("interrupt: serve has no launcher for %s", p.name)
	}
	line, err := fx.Agents.Interrupt(ctx, c.Agent, w.Pane.ID, w.Pane.Agent)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	task := p.workerTaskOf(fx.Cfg, c.Agent)
	a.mu.Unlock()
	d := event.Interrupted{Agent: c.Agent, Task: task, Source: c.Source, Pane: w.Pane.ID, Call: c.CallID, Reply: line}
	if !a.record(p, event.Record{Task: event.InterruptTask, Step: event.StepInterrupted, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("interrupt: the event log of %s refused it", p.name)
	}
	return line, nil
}

// interruptRefusal is an interrupt's refusal with the closed code a client decides on (the web's API, task E): its
// Error is the prose the CLI prints. The codes are integrator, no_agent, stopped and not_identified.
type interruptRefusal struct {
	code, line string
}

func (r interruptRefusal) Error() string { return r.line }

// Code is the refusal's code (integrator, no_agent, stopped, not_identified).
func (r interruptRefusal) Code() string { return r.code }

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

// foldInterrupt folds an interrupt fact: its call's stored reply, so a retried call id answers the original line
// without sending the keys again, and a lane worker's task as interrupted (unless the task is closed), its stall timer
// starting afresh (a reset event: the time before the interrupt counts for nothing). The task's submission ends it;
// a resumed fact, an answer and the task's end or drop end it beside its watchdog facts (resume, answered, foldRecord).
func (p *proj) foldInterrupt(r event.Record) {
	if r.Kind == event.KindFact && r.Step == event.StepSubmitted {
		delete(p.folded.interrupted, r.Task)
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
	if d.Task == "" || p.closed(d.Task) {
		return
	}
	p.folded.interrupted[d.Task] = true
	if w := p.tasks[d.Task]; w != nil {
		w.quietSince, w.seenWrite = time.Time{}, time.Time{}
	}
}

// interrupted: task's worker waits on the owner after an interrupt (foldInterrupt).
func (p *proj) interrupted(task string) bool { return p.folded.interrupted[task] }
