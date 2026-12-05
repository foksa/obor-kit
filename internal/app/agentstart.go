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
// Refused, nothing started: a caller with a role, a source other than cli or web, no call id or agent; then a
// web-sourced start while web.control is off (disabled), the integrator (integrator: serve's job agent), a lane's agent
// (lane: a worker's dispatch or a drive's obor drive starts it), a name of no agent of the project (no_agent), a
// stopped project (stopped: serve runs none of obor start's steps), two panes claiming the agent or serve cut off from
// its terminal (not_identified), the agent running (running), the lead with no session to resume and no fresh start
// asked (no_session), a new pane for a role with no type (no_type), and a start the launcher failed (failed, its line).
func (a *App) agentStartCall(ctx context.Context, c wire.AgentStartReq) (string, error) {
	if c.CallID == "" || c.Agent == "" {
		return "", refusal(wire.PromptNoAgent, "start: a call id and the agent are required")
	}
	a.mu.Lock()
	p := a.projAt(c.Root)
	a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("start: no served project at %s", c.Root)
	}
	return a.joinCall(ctx, p, wire.MethodAgentStart, c.CallID, func() (string, error) { return a.agentStart(ctx, p, c) })
}

// agentStart is agentStartCall's call in p once it holds the call id's claim.
func (a *App) agentStart(ctx context.Context, p *proj, c wire.AgentStartReq) (string, error) {
	switch {
	case c.Role != "":
		// The envelope's agent is the target (InterruptReq's exception): a role names a caller that is an agent.
		return "", fmt.Errorf("start: a start of a stopped agent is the owner's own (obor web), not role %s's", c.Role)
	case c.Source != wire.PromptCLI && c.Source != wire.PromptWeb:
		return "", fmt.Errorf("start: source %q is neither %s nor %s", c.Source, wire.PromptCLI, wire.PromptWeb)
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", fmt.Errorf("start: %v", err)
	}
	if c.Source == wire.PromptWeb && !fx.Cfg.WebControlOn() {
		return "", refusal(wire.Disabled, "start: obor web may not start an agent while web.control is off "+
			`(set web.control: "on" in .obor/config.json)`)
	}
	a.mu.Lock()
	err = p.startable(c.Agent, fx)
	a.mu.Unlock()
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
	switch {
	case w.State == Unavailable && w.Why == notConnected:
		return "", refusal(wire.PromptNotIdentified, "start: "+c.Agent+": "+notConnected+" (serve is not connected to the terminal)")
	case w.State == Ambiguous:
		return "", refusal(wire.PromptNotIdentified, "start: "+notIdentified(c.Agent, w))
	case w.State == Identified:
		return "", refusal(wire.StartRunning, fmt.Sprintf("start: %s already runs (pane %s)", c.Agent, w.Pane.ID))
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

// startable refuses agent unless an owner's start takes it in p (under mu): the lead, or a role agent on no lane (roleOf),
// never the integrator (integrator) or a lane's agent (lane); a name of no agent of the project is no_agent.
func (p *proj) startable(agent string, fx *Loop) error {
	switch {
	case agent == p.integrator:
		return refusal(wire.PromptIntegrator, fmt.Sprintf("start: %s is the integrator, serve's job agent: serve starts "+
			"it for its jobs (obor resume <T-xx> re-prompts a merge-loop task's job)", agent))
	case agent == p.out.Lead() || p.roleAgent(fx.Cfg, agent):
		return nil
	}
	if _, ok := fx.Cfg.AgentLookup(agent, ""); ok {
		return refusal(wire.StartLane, fmt.Sprintf("start: %s is a lane's agent: its dispatch starts a worker, obor drive "+
			"a drive agent", agent))
	}
	return refusal(wire.PromptNoAgent, fmt.Sprintf("start: %s is no agent of %s", agent, p.name))
}

// placerOf is the start's Launch.Place for agent: fx.PlaceAgent, behind the rule that a new pane needs the role's type
// (no_type, as obor lead refuses a new lead pane without roles.lead); nil without a PlaceAgent.
func placerOf(fx *Loop, agent string) *port.Placer {
	if fx.PlaceAgent == nil {
		return nil
	}
	return &port.Placer{Place: func(ctx context.Context, env []string) (string, error) {
		if info, _ := fx.Cfg.AgentLookup(agent, ""); info.Type == "" {
			return "", refusal(wire.StartNoType, fmt.Sprintf("start: roles.%s is not set (a model ref, e.g. "+
				"<model>[:<effort>]): a new pane for %s needs it", info.Role, agent))
		}
		return fx.PlaceAgent(ctx, agent, env)
	}}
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
