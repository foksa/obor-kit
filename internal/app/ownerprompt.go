// ownerprompt.go: the owner's own prompt (obor prompt, obor web): serve types it untagged into the pane of the lead, a
// role agent or a drive agent, so every kind takes it as its user's turn, and records it. obor's own lines are posted
// or tagged (docs/design.md "Lines to the lead are posted, never typed"); this is that rule's one exception.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/store"
	"obor/internal/terminal"
)

// ownerPromptCall answers the socket's owner_prompt request (wire.OwnerPromptReq): the owner's c.Text typed into c.To's
// pane as the identity registry resolves it right before the send, through the loop's Prompter (port.Control's rule in
// front of it). Its input line is kept, so a draft there stays and the text lands after it, unless c.Clear: then the
// kind's clear keys go first, behind the same rule (port.InputReplacer: the pane read before the first key), and the
// text replaces what was there; keys sent and then a text that failed before a byte is an error that says the input
// line was cleared and nothing typed. The fact owner.prompt records who wrote it, where,
// to whom, the text's length and the stored reply; the text is a prompts row (kind owner), pruned with the rest after
// three days; to the lead, the owner-wait in force ends too (endOwnerWait: serve knows the owner wrote it, on every
// kind). A call id is required; a repeated one gets the stored reply, and one repeated while its first request still
// runs waits for that request's reply or refusal (joinCall): the text is typed once.
//
// Refused, nothing typed: no call id or agent (ownerWrite), a caller that is an agent, no text; then what admit
// refuses (a prompt takes the lead, a role agent and a drive agent: a lane worker is worker, the integrator integrator,
// serve's job agents that obor resume reaches), a drive agent with no open drive (stopped), what whereRefusal refuses,
// a text longer than the terminal takes in one prompt (too_long), no terminal (serve_down), an agent at a dialog
// (blocked, its note named), and one that takes no input yet (port.NoInput, no code: its CLI is still starting). A
// multi-line text is one prompt on every kind, so lines are never refused.
func (a *App) ownerPromptCall(ctx context.Context, c wire.OwnerPromptReq) (string, error) {
	return a.ownerWrite(ctx, verbPrompt, wire.MethodOwnerPrompt, c.Envelope, c.To, func(p *proj) (string, error) {
		return a.ownerPrompt(ctx, p, c)
	})
}

// ownerPrompt is ownerPromptCall's call in p once it holds the call id's claim.
func (a *App) ownerPrompt(ctx context.Context, p *proj, c wire.OwnerPromptReq) (string, error) {
	switch {
	case c.Agent != "" || c.Role != "":
		return "", fmt.Errorf("prompt: an owner prompt is the owner's own (obor prompt, obor web), not %s's (role %s)",
			Dash(c.Agent), Dash(c.Role))
	case strings.TrimSpace(c.Text) == "":
		return "", errors.New("prompt: a text is required")
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", fmt.Errorf("prompt: %v", err)
	}
	call, err := a.admission(p, fx.Cfg, verbPrompt, c.Source, c.To)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	lead := p.out.Lead()
	refused := p.driveOpen(fx.Cfg, call)
	w := a.whereIs(p, c.To)
	a.mu.Unlock()
	if refused != nil {
		return "", refused
	}
	if err := whereRefusal(call, w); err != nil {
		return "", err
	}
	if w.Pane.Status == "blocked" {
		return "", refusal(wire.PromptBlocked, blockedText(c.To, w.Pane.Note))
	}
	if err := promptFits(fx.Cfg, c.Text); err != nil {
		return "", err
	}
	if fx.Prompter == nil {
		return "", refusal(wire.PromptServeDown, "prompt: serve has no terminal to type into")
	}
	began, err := typeOwnerPrompt(ctx, fx, c, w)
	if err != nil && !began {
		return "", err
	}
	reply := "PROMPTED " + c.To + " (typed into pane " + w.Pane.ID + ")"
	if err != nil { // a byte went out: the text may have reached the agent, so it is recorded as typed
		reply = "PROMPTED " + c.To + " (typed into pane " + w.Pane.ID + "; the terminal then answered: " + err.Error() + ")"
	}
	if c.To == lead {
		why, ended, werr := a.endOwnerWait(p, fx.Cfg, "")
		switch {
		case werr != nil:
			reply += "; the wait on owner did not end: " + werr.Error()
		case ended:
			reply += "; " + wire.OwnerTypedEnded + why
		}
	}
	d := event.OwnerPrompt{From: "owner", To: c.To, Pane: w.Pane.ID, Len: len(c.Text), Source: c.Source, Call: c.CallID, Reply: reply}
	seq, ok := a.recordSeq(p, event.Record{Task: event.PromptTask, Step: event.StepOwnerPrompt, Kind: event.KindFact}, d)
	if !ok {
		return "", fmt.Errorf("prompt: typed into %s's pane %s, but the event log of %s refused its record", c.To,
			w.Pane.ID, p.name)
	}
	a.prompt(p, seq, store.PromptOwner, c.To, "", "", c.Text, 0)
	return reply, nil
}

// typeOwnerPrompt types c.Text into w's pane through fx.Prompter: as Prompt types it, or with c.Clear behind the kind's
// clear keys in one guarded call (port.InputReplacer), so the rule's read of the pane comes before the first key. began:
// a byte of the text may have gone out; when it is false, err is the reply: a refusal before any key (promptRefused), or
// the clear keys sent and the text then failed before a byte (the input line cleared, nothing typed).
func typeOwnerPrompt(ctx context.Context, fx *Loop, c wire.OwnerPromptReq, w Where) (began bool, err error) {
	if !c.Clear {
		began, err = fx.Prompter.Prompt(ctx, w.Pane.ID, c.Text, false)
		if err != nil && !began {
			return false, promptRefused(c.To, err)
		}
		return began, err
	}
	keys, err := promptClearKeys(fx.Cfg, w)
	if err != nil {
		return false, err
	}
	r, ok := fx.Prompter.(port.InputReplacer)
	if !ok {
		return false, fmt.Errorf("prompt: nothing typed into %s's pane: this terminal cannot send its clear keys (%s)",
			c.To, strings.Join(keys, ", "))
	}
	cleared, began, err := r.ReplaceInput(ctx, w.Pane.ID, keys, c.Text)
	switch {
	case err == nil || began:
		return began, err
	case !cleared:
		return false, promptRefused(c.To, err)
	}
	return false, fmt.Errorf("prompt: %s's input line was cleared (%s), then nothing was typed into its pane: %v", c.To,
		strings.Join(keys, ", "), err)
}

// foldOwnerPrompt folds an owner prompt's fact: its call's stored reply.
func (p *proj) foldOwnerPrompt(r event.Record) {
	if r.Task != event.PromptTask || r.Kind != event.KindFact || r.Step != event.StepOwnerPrompt {
		return
	}
	var d event.OwnerPrompt
	_ = json.Unmarshal(r.Data, &d)
	if d.Call != "" {
		p.folded.calls[verdictStep(wire.MethodOwnerPrompt, d.Call)] = d.Reply
	}
}

// driveOpen refuses a prompt c admitted to a drive agent with no open drive on its lane (stopped: obor drive starts
// one; under mu); any other agent is not refused here.
func (p *proj) driveOpen(cfg *config.Config, c ownerCall) error {
	if c.class != wire.RoleDrive {
		return nil
	}
	info, _ := cfg.AgentLookup(c.agent, "")
	for _, t := range p.loopTasks() {
		if m := p.folded.loop[t]; m.drive && m.lane == info.Lane && !states[m.state].ended {
			return nil
		}
	}
	return refusal(wire.PromptStopped, fmt.Sprintf("prompt: %s drives no open drive on lane %s: obor drive <name> "+
		"starts one", c.agent, info.Lane))
}

// promptClearKeys is the keys that clear the input line of the kind running in w's pane: the kind's quit recipe names
// them (agents.Stop.ClearInput, the same keys a stop sends before its quit). A clear is the owner's choice, so a pane
// whose kind is unknown, or whose kind names no such keys, is an error: nothing is typed.
func promptClearKeys(cfg *config.Config, w Where) ([]string, error) {
	k, ok := cfg.Kinds().Lookup(w.Pane.Agent)
	if !ok {
		return nil, fmt.Errorf("prompt: cannot clear the input line: pane %s runs the unknown kind %q", w.Pane.ID, w.Pane.Agent)
	}
	keys := k.Stop().ClearInput
	if len(keys) == 0 {
		return nil, fmt.Errorf("prompt: kind %s names no keys that clear the input line", k.Name())
	}
	return keys, nil
}

// blockedText is the refusal of an owner prompt to agent at a dialog (note: the terminal's line on it, "" none).
func blockedText(agent, note string) string {
	if note == "" {
		return "prompt: " + agent + " is blocked: typing would answer its dialog (obor read " + agent + " shows it)"
	}
	return "prompt: " + agent + " is blocked (" + note + "): typing would answer its dialog (obor read " + agent +
		" shows it)"
}

// promptFits refuses text (too_long) longer than the project's terminal's PromptMax. Never cut: a cut prompt would
// carry a different request.
func promptFits(cfg *config.Config, text string) error {
	if t, ok := terminal.Of(cfg.TerminalKind()); ok && t.PromptMax > 0 && len(text) > t.PromptMax {
		return refusal(wire.PromptTooLong, fmt.Sprintf("prompt: %d bytes; %s types at most %d in one prompt: "+
			"shorten it, or put the rest in a file and name it", len(text), t.Name, t.PromptMax))
	}
	return nil
}

// promptRefused is a send's refusal before any key, with its code: the pane's agent at a dialog (blocked) or gone from
// it (stopped), as port.Control's rule read the pane; any other error is the terminal's and carries none.
func promptRefused(agent string, err error) error {
	switch {
	case port.Blocked(err):
		return refusal(wire.PromptBlocked, "prompt: "+err.Error()+" (obor read "+agent+" shows it)")
	case port.NotFound(err):
		return refusal(wire.PromptStopped, "prompt: "+agent+" is not running: "+err.Error())
	}
	return fmt.Errorf("prompt: nothing typed into %s's pane: %v", agent, err)
}
