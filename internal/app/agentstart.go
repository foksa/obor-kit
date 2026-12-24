// agentstart.go: the owner's start of a stopped lead or role agent (obor web's Start): the launcher's one start, in
// the agent's pane or a pane serve places for it, refused rather than stopping anything.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
)

// agentStartCall answers the socket's agent_start request (wire.AgentStartReq): c.Agent, the project's lead or a role
// agent on no lane, started through the loop's launcher with NoStop (a running agent is refused, nothing stopped), in
// its pane, else in a new pane the loop's PlaceAgent places as obor setup role <role> --start does. Without c.Fresh the
// start resumes the agent's recorded session, as obor restart does; a role agent with none starts fresh, the lead
// with none is refused (no_session) and a fresh start gives it its role's first prompt. A start held by a trust dialog
// counts as started and raises the trust needs-you (trustNeeds). The fact owner.start records the agent, its pane,
// Fresh, the source, the call and the reply. A repeated call id gets the stored reply, and one repeated while its
// first request still runs waits for that request's reply or refusal (joinCall): the agent starts once.
//
// Refused, nothing started: no call id or agent (ownerWrite), a caller with a role; then what admit refuses (a start
// takes the lead and a role agent alone: the integrator is integrator, a lane's agent lane, a name of no agent of the
// project no_agent), a stopped project (stopped: serve runs none of obor start's steps), what whereRefusal refuses (the
// agent running is running), the lead with no session to resume and no fresh start asked (no_session), a new pane for
// a role with no type (no_type), and a start the launcher failed (failed, its line).
func (a *App) agentStartCall(ctx context.Context, c wire.AgentStartReq) (string, error) {
	return a.ownerWrite(ctx, verbStart, wire.MethodAgentStart, c.Envelope, c.Agent, func(p *proj) (string, error) {
		return a.agentStart(ctx, p, c)
	})
}

// agentStart is agentStartCall's call in p once it holds the call id's claim.
func (a *App) agentStart(ctx context.Context, p *proj, c wire.AgentStartReq) (string, error) {
	if c.Role != "" {
		// The envelope's agent is the target (InterruptReq's exception): a role names a caller that is an agent.
		return "", fmt.Errorf("start: a start of a stopped agent is the owner's own (obor web), not role %s's", c.Role)
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", fmt.Errorf("start: %v", err)
	}
	call, err := a.admission(p, fx.Cfg, verbStart, c.Source, c.Agent)
	if err != nil {
		return "", err
	}
	if project.Stopped(p.root) {
		return "", refusal(wire.PromptStopped, fmt.Sprintf("start: %s is stopped: serve starts no agent in it "+
			"(obor start wakes it)", p.name))
	}
	a.mu.Lock()
	w := a.whereIs(p, c.Agent)
	a.mu.Unlock()
	if err := whereRefusal(call, w); err != nil {
		return "", err
	}
	if fx.Agents == nil {
		return "", fmt.Errorf("start: serve has no launcher for %s", p.name)
	}
	st, err := fx.Agents.Launch(ctx, port.Launch{Agent: c.Agent, Fresh: c.Fresh, NoStop: true, Place: placerOf(fx, c.Agent)})
	trust, err := trustHeld(st, err)
	if err != nil {
		return "", ownerStartRefused(c.Agent, err)
	}
	reply := st.Line
	if st.Warning != "" {
		reply += "; warning: " + st.Warning
	}
	if trust != nil {
		reply += "; held at the trust dialog: " + trust.hint
	}
	d := event.OwnerStart{From: "owner", Agent: c.Agent, Pane: st.Pane, Fresh: c.Fresh, Source: c.Source, Call: c.CallID,
		Reply: reply}
	if !a.record(p, event.Record{Task: event.PromptTask, Step: event.StepOwnerStart, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("start: %s started in pane %s, but the event log of %s refused its record", c.Agent, st.Pane,
			p.name)
	}
	if trust != nil { // after the start's fact: the trust needs-you of the start the dialog holds
		a.trustNeeds(p, c.Agent, trust)
	}
	return reply, nil
}

// rolePlacer is the Launch.Place every start of a role agent passes (the owner's Start and serve's starts of the
// integrator, the reviewer and a brief's role agent): fx.PlaceAgent, behind the one rule that a new pane needs the
// role's type (roles.<role> must be set), and with a failed placement naming `obor setup role <role>`. why words the
// rule's refusal line for the caller; nil without a PlaceAgent.
func rolePlacer(fx *Loop, agent string, why func(string) error) *port.Placer {
	if fx.PlaceAgent == nil {
		return nil
	}
	return &port.Placer{Place: func(ctx context.Context, env []string) (string, error) {
		info, _ := fx.Cfg.AgentLookup(agent, "")
		if info.Type == "" {
			return "", why(fmt.Sprintf("roles.%s is not set (a model ref, e.g. <model>[:<effort>]): a new pane for %s "+
				"needs it", info.Role, agent))
		}
		pane, err := fx.PlaceAgent(ctx, agent, env)
		if err != nil {
			return "", fmt.Errorf("%w; obor setup role %s", err, info.Role)
		}
		return pane, nil
	}}
}

// placerOf is the owner Start's Launch.Place for agent: rolePlacer with the start's own wording and its no_type
// refusal code (as obor lead refuses a new lead pane without roles.lead).
func placerOf(fx *Loop, agent string) *port.Placer {
	return rolePlacer(fx, agent, func(text string) error {
		return refusal(wire.StartNoType, "start: "+text)
	})
}

// ownerStartRefused is a failed start's refusal with its code: a refusal keeps its own (the placement's no_type), the agent
// running is running, no session to resume is no_session, and any other failure is failed with the launcher's line
// (a retry hint in it says how to start the agent again).
func ownerStartRefused(agent string, err error) error {
	var r *wire.Refusal
	var running *port.Running
	switch {
	case errors.As(err, &r):
		return err
	case errors.As(err, &running):
		return refusal(wire.StartRunning, "start: "+running.Error())
	case port.NoSession(err):
		return refusal(wire.StartNoSession, fmt.Sprintf("start: no session to resume for %s (start it fresh: a new "+
			"session with its role's first prompt)", agent))
	}
	return refusal(wire.StartFailed, "start: "+err.Error())
}

// foldOwnerStart folds an owner start's fact: its call's stored reply.
func (p *proj) foldOwnerStart(r event.Record) {
	if r.Task != event.PromptTask || r.Kind != event.KindFact || r.Step != event.StepOwnerStart {
		return
	}
	var d event.OwnerStart
	_ = json.Unmarshal(r.Data, &d)
	if d.Call != "" {
		p.folded.calls[verdictStep(wire.MethodAgentStart, d.Call)] = d.Reply
	}
}
