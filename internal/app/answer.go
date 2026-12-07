// answer.go: the owner's answer at the dialog an agent waits at (obor answer, obor web): keys from a closed set, and a
// question's text, sent into the agent's pane behind one read that finds it blocked.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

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
// (agents.Caps.Dialog; wire.DialogAnswer) and whose screen shows a free-text choice: never a permission or trust
// dialog, where Enter approves, never a question's tab without one (Claude's review tab, where Enter submits), and
// never to a lane worker, which takes keys only. The fact owner.answer records the agent, its pane, the keys, the text's length (never
// the text), the source, the call and the reply. A repeated call id gets the stored reply, and one repeated while its
// first request still runs waits for that request's reply or refusal (joinCall): the keys go out once.
//
// Refused, nothing sent: no call id or agent (ownerWrite), a caller with a role, no key and no text, a key outside
// port.AnswerKey's set (bad_key, before any read); then what admit refuses, a text to a lane worker (worker), a project
// that is stopped (stopped), what whereRefusal refuses, a terminal that cannot answer (serve_down); at the read, a pane
// whose agent waits at no dialog (not_blocked: there is no force) or that runs none (stopped), and a text into a
// dialog that takes none (no_text).
//
// An answer to a question (c.Question, obor web's form: its answers alone, no keys and no text; an own text to a lane
// worker refused as a text is) is admitted the same way, then walked into the dialog by answerQuestion; a keys-face
// action (c.Action, alone: actionArgs) likewise by answerAction. Keys while a walk into the agent runs are refused
// (busy), and a text with no key before it goes only to a kind with no question reader (textAnswerable).
func (a *App) answerCall(ctx context.Context, c wire.AnswerReq) (string, error) {
	return a.ownerWrite(ctx, verbAnswer, wire.MethodAnswer, c.Envelope, c.Agent, func(p *proj) (string, error) {
		return a.answer(ctx, p, c)
	})
}

// answer is answerCall's call in p once it holds the call id's claim.
func (a *App) answer(ctx context.Context, p *proj, c wire.AnswerReq) (string, error) {
	if c.Role != "" {
		// The envelope's agent is the target (InterruptReq's exception): a role names a caller that is an agent.
		return "", fmt.Errorf("answer: an answer at a dialog is the owner's own (obor answer, obor web), not role %s's", c.Role)
	}
	switch {
	case c.Action != "":
		if err := actionArgs(c); err != nil {
			return "", err
		}
	case c.Question != "" && (len(c.Keys) > 0 || c.Text != ""):
		return "", errors.New("answer: a question's answers go alone, with no keys and no text")
	case c.Question == "":
		if err := answerKeys(c.Keys, c.Text); err != nil {
			return "", err
		}
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", fmt.Errorf("answer: %v", err)
	}
	call, err := a.admission(p, fx.Cfg, verbAnswer, c.Source, c.Agent)
	if err != nil {
		return "", err
	}
	if (c.Text != "" || ownText(c.Answers)) && call.class == wire.RoleWorker {
		return "", refusal(wire.PromptWorker, fmt.Sprintf("answer: %s is a lane worker: it takes keys only, never a text "+
			"(obor resume <T-xx> \"<text>\" sends your word to its task)", c.Agent))
	}
	if project.Stopped(p.root) {
		return "", refusal(wire.PromptStopped, fmt.Sprintf("answer: %s is stopped (obor start wakes it)", p.name))
	}
	a.mu.Lock()
	w := a.whereIs(p, c.Agent)
	a.mu.Unlock()
	if err := whereRefusal(call, w); err != nil {
		return "", err
	}
	r, ok := fx.Prompter.(port.Answerer)
	if !ok {
		return "", refusal(wire.PromptServeDown, "answer: serve has no terminal that answers a dialog: nothing is sent")
	}
	switch {
	case c.Action != "":
		return a.answerAction(ctx, p, fx, call, w, r, c)
	case c.Question != "":
		return a.answerQuestion(ctx, p, fx, call, w, r, c)
	}
	a.mu.Lock()
	busy := a.walks[c.Agent]
	a.mu.Unlock()
	if busy {
		return "", walkBusy(c.Agent)
	}
	var check port.AnswerCheck
	if c.Text != "" {
		check = func(pane port.Pane, screen func() (string, error)) error {
			return textAnswerable(fx.Cfg, c.Agent, call.class, len(c.Keys) == 0, pane, screen)
		}
	}
	undo := a.markSent(w.Pane.ID) // a question that ends now ended from the web
	sent, err := r.Answer(ctx, w.Pane.ID, port.AnswerSend{Keys: c.Keys, Text: c.Text}, check)
	if !sent {
		undo()
	}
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

// walkBusy is the refusal of an answer while a walk into agent's dialog runs (busy): its keys would land between the
// walk's.
func walkBusy(agent string) error {
	return refusal(wire.AnswerBusy, fmt.Sprintf("answer: another answer is walking %s's dialog: nothing is sent", agent))
}

// actionArgs refuses a keys-face action that is not one (agents.QuestionAct): alone (no keys, no question, no
// answers); choose with an option row's digit 1-9; text with a text of one line (a newline would submit the dialog
// early); go with a step, 1 or more; next, back and submit with none of them. Only go takes a step.
func actionArgs(c wire.AnswerReq) error {
	switch {
	case len(c.Keys) > 0 || c.Question != "" || len(c.Answers) > 0:
		return errors.New("answer: an action goes alone, with no keys and no question")
	case c.Action == agents.ActionChoose:
		if c.Digit < 1 || c.Digit > 9 || c.Text != "" || c.Step != 0 {
			return errors.New("answer: choose takes an option's digit, 1-9, and no text and no step")
		}
	case c.Action == agents.ActionText:
		if c.Digit != 0 || c.Step != 0 || strings.TrimSpace(c.Text) == "" ||
			strings.IndexFunc(c.Text, unicode.IsControl) >= 0 {
			return errors.New("answer: text takes one line of text, no digit and no step")
		}
	case c.Action == agents.ActionGo:
		if c.Step < 1 || c.Digit != 0 || c.Text != "" {
			return errors.New("answer: go takes a step, 1 or more, and no digit and no text")
		}
	case c.Action == agents.ActionNext || c.Action == agents.ActionBack || c.Action == agents.ActionSubmit:
		if c.Digit != 0 || c.Text != "" || c.Step != 0 {
			return fmt.Errorf("answer: %s takes no digit, no text and no step", c.Action)
		}
	default:
		return fmt.Errorf("answer: %q is no action (choose, text, next, back, submit, go)", c.Action)
	}
	return nil
}

// ownText: some answer of a question's carries an own text.
func ownText(answers []agents.QuestionAnswer) bool {
	for _, ans := range answers {
		if ans.Text != "" {
			return true
		}
	}
	return false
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
// dialog's type, the one its note names or else the one its kind's rule finds on its screen, must take a text by its
// kind's facts and the agent's role class, and the screen (read once, after the pane's read and before any key, also
// under a note that names the type) must show a free-text choice; refused (no_text) otherwise, naming why. A text
// with no key before it (bare) goes only to a kind with no question reader (Codex): a kind that reads its question
// dialog takes its own answer as the text action, which opens the free row where the kind needs it.
func textAnswerable(cfg *config.Config, agent, class string, bare bool, pane port.Pane,
	screen func() (string, error)) error {
	var k agents.Kind
	if found, ok := cfg.Kinds().Lookup(pane.Agent); ok {
		k = found
	}
	if bare && k != nil && k.Caps().QuestionCall {
		return refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's kind (%s) reads its question dialog: an own answer "+
			"goes as the text action (obor answer %s text \"<text>\"); nothing is sent", agent, Dash(pane.Agent), agent))
	}
	d, facts := wire.DialogAnswer(class, k, pane.Note, screen)
	switch {
	case d.Type == "":
		return refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's terminal names no dialog type (note %q) and its "+
			"screen shows none its kind (%s) knows: a text goes only into a question with a free-text choice; nothing "+
			"is sent", agent, pane.Note, Dash(pane.Agent)))
	case !facts.Text && d.Type == agents.DialogQuestion && d.Free == 0:
		return refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's question (%s) shows no free-text choice on its "+
			"screen: keys answer it; nothing is sent", agent, Dash(pane.Agent)))
	case !facts.Text:
		return refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's %s dialog (%s) takes no text: keys answer it; "+
			"nothing is sent", agent, d.Type, Dash(pane.Agent)))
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
