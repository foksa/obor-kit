// answerquestion.go: the owner's answer to the question an agent's CLI asks (obor web's form): serve walks its dialog
// one action at a time, reading the screen after each, so every key is decided by the one rule (agents.NextKey) on the
// dialog as it is.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/terminal"
)

// The walk's pacing: at most walkActions actions, the screen read every walkPoll after an action until it took, and
// walkWait without progress ends the walk (partial). The whole walk is bounded by wire.AnswerWalkBound.
const (
	walkActions = 40
	walkPoll    = 150 * time.Millisecond
	walkWait    = 2 * time.Second
)

// paneReader is the reads a walk makes between its actions (port.Control's PaneControl has them): the pane, for its
// blocked status, and its screen.
type paneReader interface {
	Pane(ctx context.Context, id string) (port.Pane, error)
	Screen(ctx context.Context, pane string, lines int) (string, error)
}

// errMoved is a walk's check refusing an action: the screen at the action's own read is no longer the one the action
// was decided on.
var errMoved = errors.New("the dialog moved since the screen was read")

// answerQuestion is answer's call with a question (c.Question; admitted, its pane proven as w, r the terminal that
// answers): the question serve holds for the agent by that id, answered by c.Answers, one per question. Refused, nothing
// sent: no such question held (gone), another walk into the agent running (busy), answers that do not fit the question,
// a pane not blocked at the first read (gone), a kind whose facts cannot walk the question (mismatch:
// agents.QuestionWalkable), an own text where the row offers none (no_text: wire.OwnAnswer), a screen that does not
// show the first question untouched (mismatch: agents.QuestionAgrees). Then walkQuestion.
func (a *App) answerQuestion(ctx context.Context, p *proj, fx *Loop, call ownerCall, w Where, r port.Answerer,
	c wire.AnswerReq) (string, error) {
	rd, ok := fx.Prompter.(paneReader)
	if !ok {
		return "", refusal(wire.PromptServeDown, "answer: serve has no terminal that reads a dialog: nothing is sent")
	}
	a.mu.Lock()
	h, busy := a.questions[c.Agent], a.walks[c.Agent]
	held := h != nil && h.Q.ID == c.Question
	if held && !busy {
		a.walks[c.Agent] = true
	}
	var q wire.Question
	if held {
		q = h.Q
	}
	a.mu.Unlock()
	switch {
	case !held:
		return "", refusal(wire.AnswerGone, fmt.Sprintf("answer: %s holds no question %s (answered, dismissed or replaced): "+
			"nothing is sent", c.Agent, c.Question))
	case busy:
		return "", refusal(wire.AnswerBusy, fmt.Sprintf("answer: another answer is walking %s's dialog: nothing is sent",
			c.Agent))
	}
	defer func() {
		a.mu.Lock()
		delete(a.walks, c.Agent)
		a.mu.Unlock()
	}()
	if err := questionAnswers(q, c.Answers); err != nil {
		return "", err
	}
	pane, err := rd.Pane(ctx, w.Pane.ID)
	switch {
	case err != nil:
		return "", answerRefused(c.Agent, err)
	case pane.Status != "blocked":
		return "", refusal(wire.AnswerGone, fmt.Sprintf("answer: %s's question %s is not up (pane %s %s): nothing is sent",
			c.Agent, c.Question, w.Pane.ID, Dash(pane.Status)))
	}
	var k agents.Kind
	if found, ok := fx.Cfg.Kinds().Lookup(pane.Agent); ok {
		k = found
	}
	var facts agents.DialogFacts
	if k != nil {
		facts = k.Caps().Dialog.Question
	}
	if k == nil || !agents.QuestionWalkable(facts, q.Asked()) {
		return "", refusal(wire.AnswerMismatch, fmt.Sprintf("answer: %s's kind (%s) has no key rule for question %s: "+
			"nothing is sent (obor answer %s <key>… answers it)", c.Agent, Dash(pane.Agent), c.Question, c.Agent))
	}
	enterOnly := false
	if t, ok := terminal.Of(fx.Cfg.TerminalKind()); ok {
		enterOnly = t.EnterOnly
	}
	for i, item := range q.Questions {
		if c.Answers[i].Text != "" && !wire.OwnAnswer(call.class, facts, item.Multi, i == len(q.Questions)-1, enterOnly) {
			return "", refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's question %d takes no own answer here (%s on "+
				"%s): nothing is sent", c.Agent, i+1, Dash(pane.Agent), fx.Cfg.TerminalKind()))
		}
	}
	text, err := rd.Screen(ctx, w.Pane.ID, port.AnswerScreen)
	seen, ok := agents.QuestionOnScreen(k, text)
	if err != nil || !ok || !agents.QuestionAgrees(seen, q.Asked()) {
		return "", refusal(wire.AnswerMismatch, fmt.Sprintf("answer: %s's screen does not show its question %s at its "+
			"first question, untouched: nothing is sent (obor read %s shows it)", c.Agent, c.Question, c.Agent))
	}
	wk := walk{rd: rd, r: r, k: k, facts: facts, pane: w.Pane.ID, asked: q.Asked(), answers: c.Answers,
		enter: enterOnly, mark: a.markSent}
	sent, why, err := wk.run(ctx, seen)
	if err != nil {
		return "", err
	}
	reply, outcome := wire.QuestionAnswered(c.Agent, q.ID, sent), wire.AnswerDone
	if why != "" {
		reply, outcome = wire.QuestionPartial(c.Agent, q.ID, why), wire.AnswerPartial
	}
	choices := make([]event.AnswerChoice, 0, len(c.Answers))
	for _, ans := range c.Answers {
		choices = append(choices, event.AnswerChoice{Options: ans.Options, Len: len(ans.Text)})
	}
	d := event.OwnerAnswer{From: "owner", Agent: c.Agent, Pane: w.Pane.ID, Question: q.ID, Answers: choices,
		Outcome: outcome, Source: c.Source, Call: c.CallID, Reply: reply}
	if !a.record(p, event.Record{Task: event.PromptTask, Step: event.StepOwnerAnswer, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("answer: walked %s's question %s, but the event log of %s refused its record", c.Agent, q.ID,
			p.name)
	}
	return reply, nil
}

// questionAnswers refuses answers that do not fit q: one answer per question; options among the question's, each
// once; a single choice with one option or an own text, a multi-select with an option or an own text; an own text of
// one line (no control character: a newline would submit the dialog early).
func questionAnswers(q wire.Question, answers []agents.QuestionAnswer) error {
	if len(answers) != len(q.Questions) {
		return fmt.Errorf("answer: question %s asks %d questions, the answer has %d answers", q.ID, len(q.Questions),
			len(answers))
	}
	for i, item := range q.Questions {
		ans := answers[i]
		chosen := map[int]bool{}
		for _, o := range ans.Options {
			if o < 0 || o >= len(item.Options) || chosen[o] {
				return fmt.Errorf("answer: question %d has no option %d to choose (or it is chosen twice)", i+1, o)
			}
			chosen[o] = true
		}
		if strings.IndexFunc(ans.Text, unicode.IsControl) >= 0 {
			return fmt.Errorf("answer: question %d's own answer is not one line of text", i+1)
		}
		given := len(ans.Options)
		if ans.Text != "" {
			given++
		}
		switch {
		case !item.Multi && given != 1:
			return fmt.Errorf("answer: question %d is a single choice: one option or an own answer", i+1)
		case item.Multi && given == 0:
			return fmt.Errorf("answer: question %d has no answer", i+1)
		}
	}
	return nil
}

// walk is one question walk: the pane's reads, the terminal that answers, the agent's kind and its question facts, the
// pane, the questions asked and the owner's answers.
type walk struct {
	rd      paneReader
	r       port.Answerer
	k       agents.Kind
	facts   agents.DialogFacts
	pane    string
	asked   []agents.AskedQuestion
	answers []agents.QuestionAnswer
	enter   bool                // the terminal types text only with Enter (terminal.Descriptor.EnterOnly)
	mark    func(string) func() // notes a send into the pane before it goes, undone when it went nowhere (App.markSent)
}

// send is one action through the Answerer behind check, its send noted first (mark; nil: not noted) and the note undone
// when nothing went.
func (wk walk) send(ctx context.Context, send port.AnswerSend, check port.AnswerCheck) (bool, error) {
	undo := func() {}
	if wk.mark != nil {
		undo = wk.mark(wk.pane)
	}
	went, err := wk.r.Answer(ctx, wk.pane, send, check)
	if !went {
		undo()
	}
	return went, err
}

// next is the rule's action on read cur at question i (agents.NextKey), a text with Enter on a terminal that types
// text only with it (a box's text: its Enter, the rule's next action, goes with it; a text that must go in bare is
// never offered there, wire.OwnAnswer).
func (wk walk) next(cur agents.ScreenQuestion, i int) (agents.KeyAction, bool) {
	act, ok := agents.NextKey(wk.facts, cur, wk.asked, wk.answers, i)
	if wk.enter && act.Text != "" {
		act.Enter = true
	}
	return act, ok
}

// run walks the dialog from seen (its first question, untouched), within wire.AnswerWalkBound: per action, the rule on
// the last read (agents.NextKey), sent through the Answerer, whose check is the same rule on its own read (so the
// pane's blocked status and the frame are proved again at the key); then the screen read every walkPoll until the
// action took (agents.KeyTook: the same action is never sent twice on one read, a stale read only waits), the pane
// leaves blocked or shows another dialog, or walkWait passes. An action after the first that Answer refuses because the
// pane is not blocked, with the dialog still on screen, waits for the pane to read blocked again (blockedAgain) and
// goes out then, its frame checked as always; a pane that stays not blocked ends the walk. sent: the actions that went out; why: the walk stopped
// before the dialog ended after an action that could end it (one on the last question, or the last step's Enter): no
// progress, a dialog that closed early or went back, a state the rule names nothing for, walkActions actions, the
// bound ("": done). err: the first action was refused (nothing sent): its refusal (gone, mismatch, the terminal's).
func (wk walk) run(ctx context.Context, seen agents.ScreenQuestion) (sent int, why string, err error) {
	ctx, cancel := context.WithTimeout(ctx, wire.AnswerWalkBound)
	defer cancel()
	cur, i := seen, 0
	for {
		act, ok := wk.next(cur, i)
		switch {
		case !ok:
			return sent, fmt.Sprintf("not all answers went in: the screen shows question %d in a state the answer "+
				"cannot go on from", i+1), nil
		case sent == walkActions:
			return sent, fmt.Sprintf("not all answers went in: %d actions went out and the dialog is still up",
				walkActions), nil
		}
		check := func(_ port.Pane, screen func() (string, error)) error {
			text, err := screen()
			if err != nil {
				return err
			}
			now, ok := agents.QuestionOnScreen(wk.k, text)
			if again, same := wk.next(now, i); !ok || !same || again != act {
				return errMoved
			}
			return nil
		}
		send := port.AnswerSend{Text: act.Text, Bare: act.Text != "" && !act.Enter}
		if act.Key != "" {
			send.Keys = []string{act.Key}
		}
		went, err := wk.send(ctx, send, check)
		if !went && sent > 0 && port.NotBlocked(err) {
			if wk.blockedAgain(ctx) {
				went, err = wk.send(ctx, send, check)
			} else {
				err = fmt.Errorf("the agent stopped reading as blocked for %s while its dialog is still up", walkWait)
			}
		}
		if !went {
			if sent == 0 {
				return 0, "", firstRefused(err)
			}
			return sent, fmt.Sprintf("not all answers went in: action %d (%s) at question %d was not sent: %v", sent+1,
				act, i+1, err), nil
		}
		sent++
		ends := i >= len(wk.asked)-1
		next, closed, err := wk.took(ctx, cur, i, act)
		switch {
		case closed && ends:
			return sent, "", nil
		case closed:
			return sent, fmt.Sprintf("not all answers went in: the dialog closed after action %d (%s) at question %d of "+
				"%d", sent, act, i+1, len(wk.asked)), nil
		case err != nil:
			return sent, fmt.Sprintf("not all answers went in: %v after action %d (%s) at question %d", err, sent, act,
				i+1), nil
		}
		j := agents.QuestionShown(next, wk.asked)
		if j < i {
			return sent, fmt.Sprintf("not all answers went in: the dialog went back to question %d after action %d (%s)",
				j+1, sent, act), nil
		}
		cur, i = next, j
	}
}

// took reads the pane and screen every walkPoll after act went out on the read prev of question i: the read that shows
// act took (agents.KeyTook); closed, the pane runs no agent, or its screen shows no question and either another dialog
// type (a permission after the question) or a pane no longer blocked (a status alone does not close it: herdr can read
// agy's open dialog as working); err, walkWait passed with neither (no progress) or the walk's bound ended.
func (wk walk) took(ctx context.Context, prev agents.ScreenQuestion, i int, act agents.KeyAction) (agents.ScreenQuestion,
	bool, error) {
	start := time.Now()
	for {
		select {
		case <-ctx.Done():
			return agents.ScreenQuestion{}, false, errors.New("the walk's bound ended")
		case <-time.After(walkPoll):
		}
		p, err := wk.rd.Pane(ctx, wk.pane)
		if (err != nil && port.NotFound(err)) || (err == nil && p.Agent == "") {
			return agents.ScreenQuestion{}, true, nil
		}
		if text, serr := wk.rd.Screen(ctx, wk.pane, port.AnswerScreen); serr == nil {
			seen, ok := agents.QuestionOnScreen(wk.k, text)
			switch d := agents.DialogOnScreen(wk.k, text); {
			case ok && agents.KeyTook(prev, seen, wk.asked, i, act):
				return seen, false, nil
			case ok:
			case d.Type != "" && d.Type != agents.DialogQuestion, err == nil && p.Status != "blocked":
				return agents.ScreenQuestion{}, true, nil
			}
		}
		if time.Since(start) >= walkWait {
			return agents.ScreenQuestion{}, false, fmt.Errorf("the screen showed no progress in %s", walkWait)
		}
	}
}

// blockedAgain waits for the pane to read blocked again after an action after the first was refused for it (herdr can
// read agy's open dialog as working for a moment): the pane read every walkPoll for up to walkWait, within the walk's
// bound. False: it did not (still another status, no agent, a read that failed, or the bound ended). The action goes
// out only through Answer, which reads the status and the frame again at its key.
func (wk walk) blockedAgain(ctx context.Context) bool {
	start := time.Now()
	for time.Since(start) < walkWait {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(walkPoll):
		}
		p, err := wk.rd.Pane(ctx, wk.pane)
		if err != nil || p.Agent == "" {
			return false
		}
		if p.Status == "blocked" {
			return true
		}
	}
	return false
}

// firstRefused is the refusal of a walk's first action, nothing sent: the pane no longer blocked is gone, the screen
// moved since it was read is mismatch, any other the answer's refusal at a read (answerRefused's).
func firstRefused(err error) error {
	switch {
	case port.NotBlocked(err):
		return refusal(wire.AnswerGone, "answer: the question is no longer up: "+err.Error()+"; nothing is sent")
	case errors.Is(err, errMoved):
		return refusal(wire.AnswerMismatch, "answer: "+err.Error()+": nothing is sent")
	}
	return fmt.Errorf("answer: nothing sent: %v", err)
}
