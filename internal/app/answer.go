// answer.go: the owner's answer at the dialog an agent waits at (obor answer, obor web): keys from a closed set, and a
// question's text, sent into the agent's pane behind one read that finds it blocked.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
)

// answerCall answers the socket's answer request (wire.AnswerReq): the owner's c.Keys, then c.Text with Enter, into
// the pane serve's identity table proves for c.Agent, through the loop's Prompter as an Answerer (port.Control): one
// read of the pane, refused unless its agent is blocked at that read, then every key of the call. A text goes only
// into a dialog whose type, as the read's note names it or else its kind's rule finds on the pane's screen (one screen
// read after the pane's, before any key: herdr's blocked status names none), takes one by the kind's facts
// (agents.Caps.Dialog; wire.DialogAnswer): never a permission or trust dialog, where Enter approves, and never to a lane
// worker, which takes keys only. The fact owner.answer records the agent, its pane, the keys, the text's length (never
// the text), the source, the call and the reply. A repeated call id gets the stored reply, and one repeated while its
// first request still runs waits for that request's reply or refusal (joinCall): the keys go out once.
//
// Refused, nothing sent: a caller with a role, a source other than cli or web, no call id or agent, no key and no
// text, a key outside port.AnswerKey's set (bad_key, before any read); then a web-sourced answer while web.control is
// off (disabled), a text to a lane worker (worker), a project that is stopped or an agent no pane runs (stopped), one
// no pane proves (no_agent), two panes claiming it or serve cut off from its terminal (not_identified), a terminal that
// cannot answer (serve_down); at the read, a pane whose agent waits at no dialog (not_blocked: there is no force) or
// that runs none (stopped), and a text into a dialog that takes none (no_text).
func (a *App) answerCall(ctx context.Context, c wire.AnswerReq) (string, error) {
	if c.CallID == "" || c.Agent == "" {
		return "", refusal(wire.PromptNoAgent, "answer: a call id and the agent are required")
	}
	a.mu.Lock()
	p := a.projAt(c.Root)
	a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("answer: no served project at %s", c.Root)
	}
	return a.joinCall(ctx, p, wire.MethodAnswer, c.CallID, func() (string, error) { return a.answer(ctx, p, c) })
}

// answer is answerCall's call in p once it holds the call id's claim.
func (a *App) answer(ctx context.Context, p *proj, c wire.AnswerReq) (string, error) {
	switch {
	case c.Role != "":
		// The envelope's agent is the target (InterruptReq's exception): a role names a caller that is an agent.
		return "", fmt.Errorf("answer: an answer at a dialog is the owner's own (obor answer, obor web), not role %s's", c.Role)
	case c.Source != wire.PromptCLI && c.Source != wire.PromptWeb:
		return "", fmt.Errorf("answer: source %q is neither %s nor %s", c.Source, wire.PromptCLI, wire.PromptWeb)
	}
	if err := answerKeys(c.Keys, c.Text); err != nil {
		return "", err
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", fmt.Errorf("answer: %v", err)
	}
	a.mu.Lock()
	class, known := p.webClass(fx.Cfg, c.Agent)
	a.mu.Unlock()
	if c.Source == wire.PromptWeb && (!fx.Cfg.WebControlOn() || known && !wire.WebControls(class, fx.Cfg).Answer) {
		return "", refusal(wire.Disabled, "answer: obor web may not answer while web.control is off "+
			`(set web.control: "on" in .obor/config.json)`)
	}
	if c.Text != "" && class == wire.RoleWorker {
		return "", refusal(wire.PromptWorker, fmt.Sprintf("answer: %s is a lane worker: it takes keys only, never a text "+
			"(obor resume <T-xx> \"<text>\" sends your word to its task)", c.Agent))
	}
	if project.Stopped(p.root) {
		return "", refusal(wire.PromptStopped, fmt.Sprintf("answer: %s is stopped (obor start wakes it)", p.name))
	}
	a.mu.Lock()
	w := a.whereIs(p, c.Agent)
	a.mu.Unlock()
	switch {
	case w.State == Unavailable && w.Why == notConnected:
		return "", refusal(wire.PromptNotIdentified, "answer: "+c.Agent+": "+notConnected+" (serve is not connected to the terminal)")
	case w.State == Ambiguous:
		return "", refusal(wire.PromptNotIdentified, "answer: "+notIdentified(c.Agent, w))
	case w.State == Unavailable && w.Why == noProof:
		return "", refusal(wire.PromptNoAgent, fmt.Sprintf("answer: %s is no agent of %s (no pane proves it)", c.Agent, p.name))
	case w.State == Unavailable:
		return "", refusal(wire.PromptStopped, fmt.Sprintf("answer: %s is not running (%s)", c.Agent, Dash(w.Why)))
	}
	r, ok := fx.Prompter.(port.Answerer)
	if !ok {
		return "", refusal(wire.PromptServeDown, "answer: serve has no terminal that answers a dialog: nothing is sent")
	}
	var check port.AnswerCheck
	if c.Text != "" {
		check = func(pane port.Pane, screen func() (string, error)) error {
			return textAnswerable(fx.Cfg, c.Agent, class, pane, screen)
		}
	}
	sent, err := r.Answer(ctx, w.Pane.ID, c.Keys, c.Text, check)
	if err != nil && !sent {
		return "", answerRefused(c.Agent, err)
	}
	reply := "ANSWERED " + c.Agent + " (" + answerWhat(c.Keys, c.Text) + ")"
	if err != nil { // the keys went out, then the text failed: the call answered, so a retry must not send them again
		reply = "ANSWERED " + c.Agent + " (" + strings.Join(c.Keys, ", ") + "; the text then failed: " + err.Error() + ")"
	}
	d := event.OwnerAnswer{From: "owner", Agent: c.Agent, Pane: w.Pane.ID, Keys: c.Keys, Len: len(c.Text),
		Source: c.Source, Call: c.CallID, Reply: reply}
	if !a.record(p, event.Record{Task: event.PromptTask, Step: event.StepOwnerAnswer, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("answer: sent into %s's pane %s, but the event log of %s refused its record", c.Agent,
			w.Pane.ID, p.name)
	}
	return reply, nil
}

// answerKeys refuses an answer of no key and no text, and any key outside port.AnswerKey's set (bad_key): before any
// read of the pane.
func answerKeys(keys []string, text string) error {
	if len(keys) == 0 && text == "" {
		return errors.New("answer: a key or a text is required")
	}
	for _, k := range keys {
		if !port.AnswerKey(k) {
			return refusal(wire.AnswerBadKey, fmt.Sprintf("answer: %q is no key an answer sends (enter, esc, up, down, "+
				"left, right, shift+left, tab, space, 1-9)", k))
		}
	}
	return nil
}

// textAnswerable is the text rule on pane as the answer's read found it, wire.DialogAnswer's (the row's rule too): the
// dialog's type, the one its note names or else the one its kind's rule finds on its screen (read once, after the
// pane's read and before any key), must take a text by its kind's facts and the agent's role class; refused (no_text)
// otherwise, naming why.
func textAnswerable(cfg *config.Config, agent, class string, pane port.Pane, screen func() (string, error)) error {
	var k agents.Kind
	if found, ok := cfg.Kinds().Lookup(pane.Agent); ok {
		k = found
	}
	dialog, facts := wire.DialogAnswer(class, k, pane.Note, screen)
	if dialog == "" {
		return refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's terminal names no dialog type (note %q) and its "+
			"screen shows none its kind (%s) knows: a text goes only into a question with a free-text choice; nothing "+
			"is sent", agent, pane.Note, Dash(pane.Agent)))
	}
	if !facts.Text {
		return refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's %s dialog (%s) takes no text: keys answer it; "+
			"nothing is sent", agent, dialog, Dash(pane.Agent)))
	}
	return nil
}

// answerRefused is an answer's refusal at the read, before any key, with its code: the agent at no dialog
// (not_blocked) or no agent in the pane (stopped); a check's refusal keeps its own; any other error is the terminal's.
func answerRefused(agent string, err error) error {
	var r *wire.Refusal
	switch {
	case errors.As(err, &r):
		return err
	case port.NotBlocked(err):
		return refusal(wire.AnswerNotBlocked, "answer: "+err.Error()+"; nothing is sent (obor read "+agent+" shows it)")
	case port.NotFound(err):
		return refusal(wire.PromptStopped, "answer: "+agent+" is not running: "+err.Error())
	}
	return fmt.Errorf("answer: nothing sent into %s's pane: %v", agent, err)
}

// answerWhat is the reply's account of what an answer sent: its keys, then the text's length.
func answerWhat(keys []string, text string) string {
	what := append([]string{}, keys...)
	if text != "" {
		what = append(what, fmt.Sprintf("a text of %d bytes, enter", len(text)))
	}
	return strings.Join(what, ", ")
}

// foldOwnerAnswer folds an owner answer's fact: its call's stored reply.
func (p *proj) foldOwnerAnswer(r event.Record) {
	if r.Task != event.PromptTask || r.Kind != event.KindFact || r.Step != event.StepOwnerAnswer {
		return
	}
	var d event.OwnerAnswer
	_ = json.Unmarshal(r.Data, &d)
	if d.Call != "" {
		p.folded.calls[verdictStep(wire.MethodAnswer, d.Call)] = d.Reply
	}
}
