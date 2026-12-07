// answerquestion.go: the owner's answer to the question an agent's CLI asks (obor web's form, the keys face's actions):
// serve walks its dialog one key at a time, reading the screen after each, so every key is decided by the one rule
// (agents.NextKey for the form, agents.ActionKey for an action) on the dialog as it is.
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
// was decided on (another decision on it, agents.SameDecision, or another next action).
var errMoved = errors.New("the dialog moved since the screen was read")

// answerQuestion is answer's call with a question (c.Question; admitted, its pane proven as w, r the terminal that
// answers): the question serve holds for the agent by that id, answered by c.Answers, one per question. Refused, nothing
// sent: no such question held (gone), another walk into the agent running (busy), answers that do not fit the question,
// a pane not blocked at the first read (gone), a kind whose facts cannot walk the question (mismatch:
// agents.QuestionWalkable), an own text where the row offers none (no_text: wire.OwnAnswer, or a question that allows
// no own answer), a screen that does not
// show the first question untouched (mismatch: agents.QuestionAgrees). Then the record's answer record starts over
// (keepRecord: nothing recorded before holds for answers from the start) and the walk.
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
		return "", walkBusy(c.Agent)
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
	k, facts := walkKind(fx, pane.Agent)
	if k == nil || !agents.QuestionWalkable(facts, q.Asked()) {
		return "", refusal(wire.AnswerMismatch, fmt.Sprintf("answer: %s's kind (%s) has no key rule for question %s: "+
			"nothing is sent (obor answer %s <key>… answers it)", c.Agent, Dash(pane.Agent), c.Question, c.Agent))
	}
	enterOnly := terminalEnterOnly(fx)
	for i, item := range q.Questions {
		if c.Answers[i].Text != "" && (item.NoOwn ||
			!wire.OwnAnswer(call.class, facts, item.Multi, i == len(q.Questions)-1, enterOnly)) {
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
	a.keepRecord(c.Agent, h.Held, nil, 0) // the form answers every question from the start: nothing recorded holds
	wk := walk{rd: rd, r: r, k: k, pane: w.Pane.ID, enter: enterOnly, mark: a.markSent,
		goal: &formGoal{facts: facts, asked: q.Asked(), answers: c.Answers}}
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

// answerAction is answer's call with a keys-face action (c.Action, its digit, text or step; admitted, its pane proven
// as w, r the terminal that answers): the action walked into the question dialog the agent's screen shows, from the
// read as it is (no start asked of it), with the question serve holds for the agent while that record is proven for the
// pane (heldQuestion: the status entry's gate; its words place the read), else none (the read's own), until the action's
// own end or the dialog closing. Where the screen's tab row marks no step answered (OpenCode, agy), the record's answer
// record goes with its words (agents.AnswerRecord): cleared first when the walk's first read shows another step than serve's
// last walk ended on (the terminal moved the dialog). Refused, nothing sent: another walk into the agent running (busy),
// a pane not blocked at the first read or a screen that shows no question dialog its kind reads (gone), a kind with no
// question reader (mismatch), a text the owner cannot type there (no_text: the row's own rule, wire.OwnAnswer, or a read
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
	act := agents.QuestionAct{Name: c.Action, Digit: c.Digit, Text: c.Text, Step: c.Step}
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
	_, takes := agents.ActionKey(facts, seen, asked, act)
	// the own rule read as at the last question: ActionKey already takes no text on a multi-select before it
	switch {
	case act.Name == agents.ActionText && (!takes || !wire.OwnAnswer(call.class, facts, seen.Multi, true, enterOnly)):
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
	g := &actionGoal{facts: facts, asked: asked, act: act, from: seen}
	wk := walk{rd: rd, r: r, k: k, pane: w.Pane.ID, enter: enterOnly, mark: a.markSent, goal: g}
	sent, why, err := wk.run(ctx, seen)
	if err != nil {
		return "", err
	}
	if keeps {
		reads := g.reads()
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

// walk is one walk of a question dialog: the pane's reads, the terminal that answers, the agent's kind, the pane, and
// the goal it walks toward (the form's answers, or one keys-face action).
type walk struct {
	rd    paneReader
	r     port.Answerer
	k     agents.Kind
	pane  string
	goal  goal
	enter bool                // the terminal types text only with Enter (terminal.Descriptor.EnterOnly)
	mark  func(string) func() // notes a send into the pane before it goes, undone when it went nowhere (App.markSent)
}

// goal is what a walk walks toward, one engine for both: the form's answers (formGoal) or one keys-face action
// (actionGoal).
type goal interface {
	// key is the next key on the read cur; ok false: the rule names none there.
	key(cur agents.ScreenQuestion) (agents.KeyAction, bool)
	// took: cur, read after act went out on the read prev, shows that act took.
	took(prev, cur agents.ScreenQuestion, act agents.KeyAction) bool
	// after is the walk on next, the read that showed the action sent (the sent-th) took: end, with why "" done and
	// else partial's reason; or go on from next.
	after(next agents.ScreenQuestion, sent int, act agents.KeyAction) (end bool, why string)
	// closed is the walk's end when the dialog closed after the sent-th action act: "" done, else partial's reason.
	closed(sent int, act agents.KeyAction) string
	// why is a partial's reason around what stopped the walk; at names the walk's place in it ("" none).
	why(what string) string
	at() string
}

// formGoal is the form's answers: one per question asked, typed by the one answer rule (agents.NextKey); i is the
// question being answered (len(asked): the dialog's last step).
type formGoal struct {
	facts   agents.DialogFacts
	asked   []agents.AskedQuestion
	answers []agents.QuestionAnswer
	i       int
}

func (g *formGoal) key(cur agents.ScreenQuestion) (agents.KeyAction, bool) {
	return agents.NextKey(g.facts, cur, g.asked, g.answers, g.i)
}

func (g *formGoal) took(prev, cur agents.ScreenQuestion, act agents.KeyAction) bool {
	return agents.KeyTook(prev, cur, g.asked, g.i, act)
}

// after goes on at the question next shows, and stops partial when the dialog went back.
func (g *formGoal) after(next agents.ScreenQuestion, sent int, act agents.KeyAction) (bool, string) {
	j := agents.QuestionShown(next, g.asked)
	if j < g.i {
		return true, g.why(fmt.Sprintf("the dialog went back to question %d after action %d (%s)", j+1, sent, act))
	}
	g.i = j
	return false, ""
}

// closed is done after an action that could end the dialog (one on the last question, or the last step's Enter).
func (g *formGoal) closed(sent int, act agents.KeyAction) string {
	if g.i >= len(g.asked)-1 {
		return ""
	}
	return g.why(fmt.Sprintf("the dialog closed after action %d (%s) at question %d of %d", sent, act, g.i+1,
		len(g.asked)))
}

func (g *formGoal) why(what string) string { return "not all answers went in: " + what }
func (g *formGoal) at() string             { return fmt.Sprintf(" at question %d", g.i+1) }

// actionGoal is one keys-face action (agents.ActionKey), begun on the read from as it is, with the question serve
// holds for the agent (asked; nil: none, as for an old session or a lost record), until its own end (agents.ActionEnd)
// or the dialog closing; steps, the reads that showed each of its keys took, in order (the answer record's, agents.AnswerRecord).
type actionGoal struct {
	facts agents.DialogFacts
	asked []agents.AskedQuestion
	act   agents.QuestionAct
	from  agents.ScreenQuestion
	steps []agents.ScreenQuestion
}

// reads are the walk's reads in order: the one it began on, then the one each key left.
func (g *actionGoal) reads() []agents.ScreenQuestion {
	return append([]agents.ScreenQuestion{g.from}, g.steps...)
}

func (g *actionGoal) key(cur agents.ScreenQuestion) (agents.KeyAction, bool) {
	return agents.ActionKey(g.facts, cur, g.asked, g.act)
}

func (g *actionGoal) took(prev, cur agents.ScreenQuestion, act agents.KeyAction) bool {
	return agents.ActionTook(prev, cur, g.asked, act)
}

// after ends the walk at the action's own end, and partial where submit reached a question still open.
func (g *actionGoal) after(next agents.ScreenQuestion, _ int, _ agents.KeyAction) (bool, string) {
	g.steps = append(g.steps, next)
	ended, halt, open := agents.ActionEnd(g.facts, g.from, next, g.asked, g.act)
	switch {
	case halt && open > 0:
		return true, g.why(fmt.Sprintf("question %d is still open", open))
	case halt:
		return true, g.why("the dialog shows a question that is still open")
	}
	return ended, ""
}

// closed is done: any action ends with its dialog.
func (g *actionGoal) closed(int, agents.KeyAction) string { return "" }

func (g *actionGoal) why(what string) string { return g.act.Name + " stopped: " + what }
func (g *actionGoal) at() string             { return "" }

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

// next is the goal's key on read cur, a text with Enter on a terminal that types text only with it (a box's text: its
// Enter, the rule's next key, goes with it; a text that must go in bare is never offered there, wire.OwnAnswer).
func (wk walk) next(cur agents.ScreenQuestion) (agents.KeyAction, bool) {
	act, ok := wk.goal.key(cur)
	if wk.enter && act.Text != "" {
		act.Enter = true
	}
	return act, ok
}

// run walks the dialog from seen toward the walk's goal, within wire.AnswerWalkBound: per action, the goal's rule on
// the last read (formGoal: agents.NextKey from the first question, untouched; actionGoal: agents.ActionKey from the
// read as it is), sent through the Answerer, whose check is its own read holding the same decisions as the read the
// action was chosen on (agents.SameDecision: step, ticks, own text, free row, choices; the cursor aside) and the same
// rule naming the same action on it (so the pane's blocked status and the frame are proved again at the key: a press
// in the terminal since the last read stops the walk, even one that leaves the next key as it was); then
// the screen read every walkPoll until the action took (the goal's took: the same action is never sent twice on one
// read, a stale read only waits), the pane leaves blocked or shows another dialog, or walkWait passes. An action after
// the first that Answer refuses because the pane is not blocked, with the dialog still on screen, waits for the pane to
// read blocked again (blockedAgain) and goes out then, its frame checked as always; a pane that stays not blocked ends
// the walk. sent: the actions that went out; why: the walk stopped before its goal (the goal's after and closed: the
// form's dialog closed early or went back, an action's submit reached a question still open), with no progress, a
// state the rule names nothing for, walkActions actions, the bound ("": done). err: the first action was refused
// (nothing sent): its refusal (gone, mismatch, the terminal's).
func (wk walk) run(ctx context.Context, seen agents.ScreenQuestion) (sent int, why string, err error) {
	ctx, cancel := context.WithTimeout(ctx, wire.AnswerWalkBound)
	defer cancel()
	g, cur := wk.goal, seen
	for {
		act, ok := wk.next(cur)
		switch {
		case !ok:
			return sent, g.why("the screen shows the dialog" + g.at() + " in a state the walk cannot go on from"), nil
		case sent == walkActions:
			return sent, g.why(fmt.Sprintf("%d actions went out and the dialog is still up", walkActions)), nil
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
			return sent, g.why(fmt.Sprintf("action %d (%s)%s was not sent: %v", sent+1, act, g.at(), err)), nil
		}
		sent++
		next, closed, err := wk.took(ctx, cur, act)
		switch {
		case closed:
			return sent, g.closed(sent, act), nil
		case err != nil:
			return sent, g.why(fmt.Sprintf("%v after action %d (%s)%s", err, sent, act, g.at())), nil
		}
		if end, why := g.after(next, sent, act); end {
			return sent, why, nil
		}
		cur = next
	}
}

// took reads the pane and screen every walkPoll after act went out on the read prev: the read that shows act took
// (the goal's took); closed, the pane runs no agent, or its screen shows no question and either another dialog
// type (a permission after the question) or a pane no longer blocked (a status alone does not close it: herdr can read
// agy's open dialog as working); err, walkWait passed with neither (no progress) or the walk's bound ended.
func (wk walk) took(ctx context.Context, prev agents.ScreenQuestion, act agents.KeyAction) (agents.ScreenQuestion,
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
			case ok && wk.goal.took(prev, seen, act):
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
