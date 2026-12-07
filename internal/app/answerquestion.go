// answerquestion.go: the owner's answer to the question an agent's CLI asks (the keys face's actions): serve walks its
// dialog one key at a time, reading the screen after each, so every key is decided by the one rule (agents.ActionKey)
// on the dialog as it is.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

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
// was decided on (another decision on it, agents.SameDecision, or another next action).
var errMoved = errors.New("the dialog moved since the screen was read")

// answerAction is answer's call with a keys-face action (c.Action, its digit, text or step; admitted, its pane proven
// as w, r the terminal that answers): the action walked into the question dialog the agent's screen shows, from the
// read as it is, with the question serve holds for the agent while that record is proven for the
// pane (heldQuestion: the status entry's gate; its words place the read), else none (the read's own), until the action's
// own end or the dialog closing. Where the screen's tab row marks no step answered (OpenCode, agy), the record's answer
// record goes with its words (agents.AnswerRecord): cleared first when the walk's first read shows another step than serve's
// last walk ended on (the terminal moved the dialog). Refused, nothing sent: another walk into the agent running (busy),
// a pane not blocked at the first read or a screen that shows no question dialog its kind reads (gone), a kind with no
// question reader (mismatch), a first read on another step than the one the action was pressed on (mismatch: c.Step,
// for any action but go, against the step the read shows as agents.QuestionRead places it; a key typed in the terminal
// moved the dialog since the keys face drew it), a text the owner cannot type there (no_text: the row's own rule, wire.OwnAnswer, or a read
// that takes no text now), any other action the read does not take now (mismatch: agents.ActionKey), an action that
// ends the dialog (agents.ActionCloses) while a step it does not answer reads answered false (unanswered:
// agents.DialogRead.Unanswered: the shown step, judged by its own rows, counts for submit, not for a closing choose or
// text that answers it). Then the walk; its reply ActionAnswered or ActionPartial, its fact owner.answer (the action,
// its digit and its text's length, never the text), and the answer record after it.
func (a *App) answerAction(ctx context.Context, p *proj, fx *Loop, call ownerCall, w Where, r port.Answerer,
	c wire.AnswerReq) (string, error) {
	rd, ok := fx.Prompter.(paneReader)
	if !ok {
		return "", refusal(wire.PromptServeDown, "answer: serve has no terminal that reads a dialog: nothing is sent")
	}
	a.mu.Lock()
	h, busy := a.questions[c.Agent], a.walks[c.Agent]
	if !busy {
		a.walks[c.Agent] = true
	}
	var held heldQuestion // the record as the walk began (Held 0: none proven for the pane)
	if h != nil && h.Pane == w.Pane.ID && h.proven() {
		held = *h
	}
	a.mu.Unlock()
	if busy {
		return "", walkBusy(c.Agent)
	}
	defer func() {
		a.mu.Lock()
		delete(a.walks, c.Agent)
		a.mu.Unlock()
	}()
	act := agents.QuestionAct{Name: c.Action, Digit: c.Digit, Text: c.Text}
	if c.Action == agents.ActionGo {
		act.Step = c.Step // go's step is where it walks to; any other action's is the step it was pressed on
	}
	pane, err := rd.Pane(ctx, w.Pane.ID)
	switch {
	case err != nil:
		return "", answerRefused(c.Agent, err)
	case pane.Status != "blocked":
		return "", refusal(wire.AnswerGone, fmt.Sprintf("answer: %s waits at no question (pane %s %s): nothing is sent",
			c.Agent, w.Pane.ID, Dash(pane.Status)))
	}
	k, facts := walkKind(fx, pane.Agent)
	if k == nil || !k.Caps().QuestionCall {
		return "", refusal(wire.AnswerMismatch, fmt.Sprintf("answer: %s's kind (%s) reads no question dialog: nothing "+
			"is sent (obor answer %s <key>… answers it)", c.Agent, Dash(pane.Agent), c.Agent))
	}
	text, err := rd.Screen(ctx, w.Pane.ID, port.AnswerScreen)
	seen, ok := agents.QuestionOnScreen(k, text)
	if err != nil || !ok {
		return "", refusal(wire.AnswerGone, fmt.Sprintf("answer: %s's screen shows no question dialog its kind (%s) "+
			"reads: nothing is sent (obor read %s shows it)", c.Agent, Dash(pane.Agent), c.Agent))
	}
	enterOnly := terminalEnterOnly(fx)
	act.Typed = seen.Typed // a text goes after the row's own text at the start
	var asked []agents.AskedQuestion
	keeps := held.Held != 0 && !agents.MarksSteps(seen) // a record only where the tab row marks no step answered
	if held.Held != 0 {
		if keeps && held.ended > 0 && dialogStep(seen, held.Q.Asked()) != held.ended {
			held.answered, held.ended = nil, 0 // the terminal moved the dialog since serve's last walk ended
			a.keepRecord(c.Agent, held.Held, nil, 0)
		}
		if !keeps {
			held.answered = nil
		}
		asked = held.Q.AskedAs(held.answered)
	}
	if c.Step > 0 && act.Name != agents.ActionGo {
		if shown := agents.QuestionRead(facts, seen, asked, false).Step; shown != c.Step {
			return "", refusal(wire.AnswerMismatch, fmt.Sprintf("answer: %s's dialog shows %s, not step %d where %s was "+
				"pressed: nothing is sent (obor read %s shows it)", c.Agent, stepWords(shown), c.Step, act.Name, c.Agent))
		}
	}
	_, takes := agents.ActionKey(facts, seen, asked, act)
	switch {
	case act.Name == agents.ActionText && (!takes || !wire.OwnAnswer(call.class, facts, seen.Multi, enterOnly)):
		return "", refusal(wire.AnswerNoText, fmt.Sprintf("answer: %s's question takes no own answer on its screen now "+
			"(%s on %s): nothing is sent", c.Agent, Dash(pane.Agent), fx.Cfg.TerminalKind()))
	case !takes:
		return "", refusal(wire.AnswerMismatch, fmt.Sprintf("answer: %s's dialog does not take %s on its screen now: "+
			"nothing is sent (obor read %s shows it)", c.Agent, act.Name, c.Agent))
	}
	if agents.ActionCloses(facts, seen, asked, act.Name) {
		if step := agents.QuestionRead(facts, seen, asked, false).Unanswered(act.Name); step > 0 {
			return "", refusal(wire.AnswerUnanswered, fmt.Sprintf("answer: %s's dialog has no answer at step %d, and %s "+
				"would send it without one: nothing is sent", c.Agent, step, act.Name))
		}
	}
	wk := &walk{rd: rd, r: r, k: k, facts: facts, pane: w.Pane.ID, asked: asked, act: act, from: seen, enter: enterOnly,
		mark: a.markSent}
	sent, why, err := wk.run(ctx, seen)
	if err != nil {
		return "", err
	}
	if keeps {
		reads := wk.reads()
		rec := agents.AnswerRecord(held.answered, asked, act.Name, reads, why == "")
		a.keepRecord(c.Agent, held.Held, rec, dialogStep(reads[len(reads)-1], held.Q.Asked()))
	}
	reply, outcome := wire.ActionAnswered(c.Agent, act.Name, sent), wire.AnswerDone
	if why != "" {
		reply, outcome = wire.ActionPartial(c.Agent, act.Name, why), wire.AnswerPartial
	}
	d := event.OwnerAnswer{From: "owner", Agent: c.Agent, Pane: w.Pane.ID, Action: act.Name, Digit: act.Digit,
		Len: len(act.Text), Outcome: outcome, Source: c.Source, Call: c.CallID, Reply: reply}
	if !a.record(p, event.Record{Task: event.PromptTask, Step: event.StepOwnerAnswer, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("answer: walked %s into %s's dialog, but the event log of %s refused its record", act.Name,
			c.Agent, p.name)
	}
	return reply, nil
}

// stepWords names a read's step in a refusal: "step N", or "a step it cannot place" for 0.
func stepWords(step int) string {
	if step == 0 {
		return "a step it cannot place"
	}
	return fmt.Sprintf("step %d", step)
}

// dialogStep is the step seen shows of asked's dialog (1-based; its last step after the questions; 0: the read places
// none, agents.QuestionShown).
func dialogStep(seen agents.ScreenQuestion, asked []agents.AskedQuestion) int {
	return agents.QuestionShown(seen, asked) + 1
}

// keepRecord puts rec and ended as the answer record of agent's held question (under its own lock) while it is still
// the one held at held (heldQuestion.Held): a newer question, or none, keeps nothing.
func (a *App) keepRecord(agent string, held int64, rec []*bool, ended int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := a.questions[agent]; h != nil && h.Held == held {
		h.answered, h.ended = rec, ended
	}
}

// walkKind is the kind fx's config knows by name (nil: none) and its question facts.
func walkKind(fx *Loop, name string) (agents.Kind, agents.DialogFacts) {
	k, ok := fx.Cfg.Kinds().Lookup(name)
	if !ok || k == nil {
		return nil, agents.DialogFacts{}
	}
	return k, k.Caps().Dialog.Question
}

// terminalEnterOnly: fx's terminal types text only with Enter (terminal.Descriptor.EnterOnly).
func terminalEnterOnly(fx *Loop) bool {
	t, ok := terminal.Of(fx.Cfg.TerminalKind())
	return ok && t.EnterOnly
}

// walk is one walk of a question dialog toward one keys-face action (agents.ActionKey): the pane's reads, the terminal
// that answers, the agent's kind and its question facts, the pane, the question serve holds for the agent (asked; nil:
// none, as for an old session or a lost record), the action and the read it began on (from), until the action's own
// end (agents.ActionEnd) or the dialog closing; steps, the reads that showed each of its keys took, in order (the
// answer record's, agents.AnswerRecord).
type walk struct {
	rd    paneReader
	r     port.Answerer
	k     agents.Kind
	facts agents.DialogFacts
	pane  string
	asked []agents.AskedQuestion
	act   agents.QuestionAct
	from  agents.ScreenQuestion
	steps []agents.ScreenQuestion
	enter bool                // the terminal types text only with Enter (terminal.Descriptor.EnterOnly)
	mark  func(string) func() // notes a send into the pane before it goes, undone when it went nowhere (App.markSent)
}

// reads are the walk's reads in order: the one it began on, then the one each key left.
func (wk *walk) reads() []agents.ScreenQuestion {
	return append([]agents.ScreenQuestion{wk.from}, wk.steps...)
}

// after is the walk on next, the read that showed the last key took: it ends at the action's own end (why ""), and
// partial where submit reached a question still open; else it goes on from next.
func (wk *walk) after(next agents.ScreenQuestion) (end bool, why string) {
	wk.steps = append(wk.steps, next)
	ended, halt, open := agents.ActionEnd(wk.facts, wk.from, next, wk.asked, wk.act)
	switch {
	case halt && open > 0:
		return true, wk.why(fmt.Sprintf("question %d is still open", open))
	case halt:
		return true, wk.why("the dialog shows a question that is still open")
	}
	return ended, ""
}

// why is a partial's reason around what stopped the walk.
func (wk *walk) why(what string) string { return wk.act.Name + " stopped: " + what }

// send is one action through the Answerer behind check, its send noted first (mark; nil: not noted) and the note undone
// when nothing went.
func (wk *walk) send(ctx context.Context, send port.AnswerSend, check port.AnswerCheck) (bool, error) {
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

// next is the action's key on read cur, a text with Enter on a terminal that types text only with it (a box's text: its
// Enter, the rule's next key, goes with it; a text that must go in bare is never offered there, wire.OwnAnswer).
func (wk *walk) next(cur agents.ScreenQuestion) (agents.KeyAction, bool) {
	act, ok := agents.ActionKey(wk.facts, cur, wk.asked, wk.act)
	if wk.enter && act.Text != "" {
		act.Enter = true
	}
	return act, ok
}

// run walks the dialog from seen toward the walk's action, within wire.AnswerWalkBound: per key, the action's rule on
// the last read (agents.ActionKey, from the read as it is), sent through the Answerer, whose check is its own read
// holding the same decisions as the read the key was chosen on (agents.SameDecision: step, ticks, own text, free row,
// choices; the cursor aside) and the same rule naming the same key on it (so the pane's blocked status and the frame
// are proved again at the key: a press in the terminal since the last read stops the walk, even one that leaves the
// next key as it was); then the screen read every walkPoll until the key took (agents.ActionTook: the same key is
// never sent twice on one read, a stale read only waits), the pane leaves blocked or shows another dialog, or walkWait
// passes. A key after the first that Answer refuses because the pane is not blocked, with the dialog still on screen,
// waits for the pane to read blocked again (blockedAgain) and goes out then, its frame checked as always; a pane that
// stays not blocked ends the walk. The dialog closing ends the walk done. sent: the keys that went out; why: the walk
// stopped before the action's end (after: submit reached a question still open), with no progress, a state the rule
// names nothing for, walkActions keys, the bound ("": done). err: the first key was refused (nothing sent): its
// refusal (gone, mismatch, the terminal's).
func (wk *walk) run(ctx context.Context, seen agents.ScreenQuestion) (sent int, why string, err error) {
	ctx, cancel := context.WithTimeout(ctx, wire.AnswerWalkBound)
	defer cancel()
	cur := seen
	for {
		act, ok := wk.next(cur)
		switch {
		case !ok:
			return sent, wk.why("the screen shows the dialog in a state the walk cannot go on from"), nil
		case sent == walkActions:
			return sent, wk.why(fmt.Sprintf("%d actions went out and the dialog is still up", walkActions)), nil
		}
		was := cur
		check := func(_ port.Pane, screen func() (string, error)) error {
			text, err := screen()
			if err != nil {
				return err
			}
			now, ok := agents.QuestionOnScreen(wk.k, text)
			if !ok || !agents.SameDecision(was, now) {
				return errMoved
			}
			if again, same := wk.next(now); !same || again != act {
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
			return sent, wk.why(fmt.Sprintf("action %d (%s) was not sent: %v", sent+1, act, err)), nil
		}
		sent++
		next, closed, err := wk.took(ctx, cur, act)
		switch {
		case closed: // any action ends with its dialog
			return sent, "", nil
		case err != nil:
			return sent, wk.why(fmt.Sprintf("%v after action %d (%s)", err, sent, act)), nil
		}
		if end, why := wk.after(next); end {
			return sent, why, nil
		}
		cur = next
	}
}

// took reads the pane and screen every walkPoll after act went out on the read prev: the read that shows act took
// (agents.ActionTook); closed, the pane runs no agent, or its screen shows no question and either another dialog
// type (a permission after the question) or a pane no longer blocked (a status alone does not close it: herdr can read
// agy's open dialog as working); err, walkWait passed with neither (no progress) or the walk's bound ended.
func (wk *walk) took(ctx context.Context, prev agents.ScreenQuestion, act agents.KeyAction) (agents.ScreenQuestion,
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
			case ok && agents.ActionTook(prev, seen, wk.asked, act):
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
func (wk *walk) blockedAgain(ctx context.Context) bool {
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
