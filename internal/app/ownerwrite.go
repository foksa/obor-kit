// ownerwrite.go: the one admission rule of the owner's writes to an agent (prompt, interrupt, answer, start), from the
// CLI and from obor web: the call's preamble, the agent's role class, whether the verb is admitted for it, and the
// refusal of the agent as serve resolves its pane.
package app

import (
	"context"
	"fmt"

	"obor/internal/app/wire"
	"obor/internal/config"
)

// The owner's writes to an agent, each refusal's first word.
const (
	verbPrompt    = "prompt"
	verbInterrupt = "interrupt"
	verbAnswer    = "answer"
	verbStart     = "start"
)

// ownerCall is an owner's write as admit and whereRefusal read it: the verb, the source it came from (wire.PromptCLI,
// wire.PromptWeb), the agent it acts on, that agent's role class (classOf; "" when serve cannot classify it) and the
// project's name (a refusal's text).
type ownerCall struct {
	verb, source, agent, class, project string
}

// ownerWrite is the preamble of an owner's write: a call id and the agent are required (no_agent), the envelope's
// root is a served project, and the call runs once per call id (joinCall: a repeated id gets the stored reply, one
// repeated while the first still runs waits for it). do is the write in that project.
func (a *App) ownerWrite(ctx context.Context, verb, method string, env wire.Envelope, agent string,
	do func(p *proj) (string, error)) (string, error) {
	if env.CallID == "" || agent == "" {
		return "", refusal(wire.PromptNoAgent, verb+": a call id and the agent are required")
	}
	a.mu.Lock()
	p := a.projAt(env.Root)
	a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", verb, env.Root)
	}
	return a.joinCall(ctx, p, method, env.CallID, func() (string, error) { return do(p) })
}

// admission is verb from source on agent in p, its class read now (classOf), and admit's decision on it.
func (a *App) admission(p *proj, cfg *config.Config, verb, source, agent string) (ownerCall, error) {
	a.mu.Lock()
	c := ownerCall{verb: verb, source: source, agent: agent, class: p.classOf(cfg, agent), project: p.name}
	a.mu.Unlock()
	return c, admit(c, cfg)
}

// classOf is agent's role class in p (under mu): the integrator, the lead, or the class of its config role; "" when p
// knows no agent of that name.
func (p *proj) classOf(cfg *config.Config, agent string) string {
	if agent == p.integrator {
		return wire.RoleIntegrator
	}
	if lead := p.out.Lead(); lead != "" && agent == lead {
		return wire.RoleLead
	}
	if cfg == nil {
		return ""
	}
	info, ok := cfg.AgentLookup(agent, "")
	if !ok {
		return ""
	}
	return wire.RoleClass(info.Role)
}

// admit is the one rule of whether the owner's write c is admitted, before serve resolves the agent's pane: the role
// table (wire.Controls) for every source, the web's switch in front of it for a web call (wire.WebControls, cfg's
// web.control). Refused: a source other than cli or web (no code); a web call while web.control is off (disabled); an
// agent serve cannot classify from the web (no_agent: it has no row) or for a start (no_agent: a start has no pane to
// prove it), while the CLI's other verbs take the pane's proof (whereRefusal); a verb the table denies the class: the
// integrator (integrator, serve's job agent), a lane's agent's start (lane), a lane worker's prompt (worker).
func admit(c ownerCall, cfg *config.Config) error {
	can := wire.Controls(c.class)
	switch c.source {
	case wire.PromptCLI:
	case wire.PromptWeb:
		if cfg == nil || !cfg.WebControlOn() {
			return refusal(wire.Disabled, fmt.Sprintf("%s: obor web may not %s %s while web.control is off (set "+
				`web.control: "on" in .obor/config.json)`, c.verb, c.verb, c.agent))
		}
		can = wire.WebControls(c.class, cfg)
	default:
		return fmt.Errorf("%s: source %q is neither %s nor %s", c.verb, c.source, wire.PromptCLI, wire.PromptWeb)
	}
	if c.class == "" {
		if c.source == wire.PromptWeb || c.verb == verbStart {
			return refusal(wire.PromptNoAgent, fmt.Sprintf("%s: %s is no agent of %s", c.verb, c.agent, c.project))
		}
		return nil
	}
	if allows(can, c.verb) {
		return nil
	}
	switch {
	case c.class == wire.RoleIntegrator:
		return refusal(wire.PromptIntegrator, fmt.Sprintf("%s: %s is the integrator, serve's job agent: obor resume "+
			`<T-xx> "<text>" sends your word to the task it works on`, c.verb, c.agent))
	case c.verb == verbStart:
		return refusal(wire.StartLane, fmt.Sprintf("%s: %s is a lane's agent: a task's dispatch starts its worker, "+
			"obor drive its drive agent", c.verb, c.agent))
	}
	return refusal(wire.PromptWorker, fmt.Sprintf("%s: %s is a lane worker, serve's job agent: obor resume <T-xx> "+
		`"<text>" sends your word to its task`, c.verb, c.agent))
}

// allows: can takes verb.
func allows(can wire.Can, verb string) bool {
	switch verb {
	case verbPrompt:
		return can.Prompt
	case verbInterrupt:
		return can.Interrupt
	case verbAnswer:
		return can.Answer
	case verbStart:
		return can.Start
	}
	return false
}

// whereRefusal is the one refusal of c's agent as serve resolves its pane now (w): serve cut off from its terminal
// (serve_down), two panes claiming it (not_identified); a start wants none running it (running), every other verb one
// pane running it: no pane proving an agent serve cannot classify is no_agent, any other agent no pane runs stopped.
// nil: the call goes on.
func whereRefusal(c ownerCall, w Where) error {
	switch {
	case w.State == Unavailable && w.Why == notConnected:
		return refusal(wire.PromptServeDown, fmt.Sprintf("%s: serve is not connected to its terminal: nothing reaches %s",
			c.verb, c.agent))
	case w.State == Ambiguous:
		return refusal(wire.PromptNotIdentified, c.verb+": "+notIdentified(c.agent, w))
	case c.verb == verbStart && w.State == Identified:
		return refusal(wire.StartRunning, fmt.Sprintf("%s: %s already runs (pane %s)", c.verb, c.agent, w.Pane.ID))
	case c.verb == verbStart || w.State == Identified:
		return nil
	case w.Why == noProof && c.class == "":
		return refusal(wire.PromptNoAgent, fmt.Sprintf("%s: %s is no agent of %s (no pane proves it)", c.verb, c.agent,
			c.project))
	}
	return refusal(wire.PromptStopped, fmt.Sprintf("%s: %s is not running (%s)", c.verb, c.agent, Dash(w.Why)))
}

// refusal is an owner write's refusal with its code (wire.Refusal; the socket puts the code in the answer).
func refusal(code, text string) error { return &wire.Refusal{Code: code, Text: text} }
