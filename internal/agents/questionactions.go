package agents

import (
	"slices"
	"strconv"
	"strings"
)

// The keys face's actions on a question dialog (QuestionRead's Actions, ActionKey): choose an option by its digit,
// type an own answer, move to the next or the previous step, submit the dialog from its last question or last step,
// go to a step by Back or Next.
const (
	ActionChoose = "choose"
	ActionText   = "text"
	ActionNext   = "next"
	ActionBack   = "back"
	ActionSubmit = "submit"
	ActionGo     = "go"
)

// The step keys a kind's facts may name (DialogFacts.Next, DialogFacts.Back), and the key that lifts the cursor off a
// free row.
const (
	keyLeft = "left"
	keyUp   = "up"
)

// StepKey is key when it is one a kind's facts may name as a step key (left, right, tab), else "" (the action is not
// offered).
func StepKey(key string) string {
	switch key {
	case keyLeft, keyRight, keyTab:
		return key
	}
	return ""
}

// QuestionAct is one keys-face action with its argument: Digit, the option row choose picks; Text, the own answer text
// types, and Typed the own text the free row held when the action began (the read it began on: what text sends goes
// after it); Step, the step go walks to (1-based, the last step counted after the questions).
type QuestionAct struct {
	Name  string
	Digit int
	Text  string
	Typed string
	Step  int
}

// DialogRead is a dialog as the keys face reads it (the row's dialog.read; NumberedRead's for a dialog no question
// reader reads): Steps, the dialog's steps in order (its questions, then its last step where it has one), Step the one
// shown (1-based; 0: not known), Choices the step's numbered rows, Actions those the step takes now (ActionKey names a
// key for each; go where the kind has both step keys, the step is known and the read takes back or next), Closing those
// of them that end the dialog now (ActionCloses), Exits the rows that leave the dialog (Claude's `Chat about this`, its
// review's `Cancel`), pressed as their digit; Multi, the step is a multi-select as the kind's reader reads it
// (ScreenQuestion.Multi; with no row ticked, as with no record, the page has no other way to tell it from a single
// choice). Cursor is the digit of the choice the terminal's cursor is on (0: not told: a highlight in colour alone, or
// on no numbered row); Question the shown step's question text (the posted one's while the read shows it, else the
// frame's title; none on the last step); Review, the read is the dialog's last step (Claude's review tab, OpenCode's
// Submit page); Typed, the own text the free row holds, and Open, its text box is open.
type DialogRead struct {
	Steps    []ReadStep    `json:"steps,omitempty"`
	Step     int           `json:"step,omitempty"`
	Choices  []ReadChoice  `json:"choices,omitempty"`
	Multi    bool          `json:"multi"`
	Actions  []string      `json:"actions,omitempty"`
	Closing  []string      `json:"closing,omitempty"`
	Exits    []QuestionRow `json:"exits,omitempty"`
	Cursor   int           `json:"cursor,omitempty"`
	Question string        `json:"question,omitempty"`
	Review   bool          `json:"review,omitempty"`
	Typed    string        `json:"typed,omitempty"`
	Open     bool          `json:"open,omitempty"`
}

// ReadStep is one step of a DialogRead: its label ("": none known, as agy's without a record) and whether it has an
// answer as far as the screen tells (nil: it does not tell; stepAnswered).
type ReadStep struct {
	Label    string `json:"label"`
	Answered *bool  `json:"answered,omitempty"`
}

// ReadChoice is one numbered row of a DialogRead: its digit, its label, whether it is ticked, whether it is the free
// row, and its screen row (QuestionRow.Row); Description, the posted option's description while the read shows its
// question (QuestionShown), Second, the indented rows the screen draws under it, joined (NumberedRead's).
type ReadChoice struct {
	Digit       int    `json:"digit"`
	Label       string `json:"label"`
	Ticked      bool   `json:"ticked,omitempty"`
	Free        bool   `json:"free,omitempty"`
	Row         int    `json:"row,omitempty"`
	Description string `json:"description,omitempty"`
	Second      string `json:"second,omitempty"`
}

// QuestionRead is the keys face's read of seen, the kind's read of a question dialog, by the kind's question facts f;
// asked is the question serve holds for the agent (nil: none, as for an old session or a lost record), own whether the
// owner may type an own answer into it (the row's own rule: not a lane worker, not a bare text on a terminal that types
// text only with Enter). The words come from asked while the read shows one of its questions or its last step
// (QuestionShown): each step's label is its question's header (else its text), each option row's label its asked label
// and its description the asked one, the question its asked text; else from the read: the tab row's labels, the rows
// as shown, the frame's title. The cursor, the free row's own text and its box state are the read's. Each question step's answered state is stepAnswered's,
// else, where the read shows one of asked's steps, serve's record of it (AskedQuestion.Answered).
// The actions are those ActionKey names a key for now (text with own only, sent after the row's own text), then go
// where the kind has both step keys, the step shown is known and the read takes back or next; closing those of them
// ActionCloses names. A question that allows no own answer is read as its dialog (showsQuestion): no free row, its last
// option a choice like any other.
func QuestionRead(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion, own bool) DialogRead {
	j, seen := shownAs(seen, asked)
	at := placeOf(f, seen, asked)
	r := DialogRead{Step: at.step, Multi: seen.Multi && !seen.Review, Cursor: seen.Cursor, Review: seen.Review,
		Typed: seen.Typed, Open: seen.Open}
	var labels, descriptions []string
	switch {
	case j >= 0 && j < len(asked):
		labels, descriptions, r.Question = asked[j].Labels, asked[j].Descriptions, asked[j].Question
	case !seen.Review:
		r.Question = seen.Title
	}
	if j >= 0 {
		for _, a := range asked {
			s := ReadStep{Label: a.Header}
			if s.Label == "" {
				s.Label = a.Question
			}
			r.Steps = append(r.Steps, s)
		}
	} else {
		for _, t := range questionTabs(seen.Tabs) {
			r.Steps = append(r.Steps, ReadStep{Label: t.Label})
		}
		for i := len(r.Steps); len(seen.Tabs) == 0 && i < seen.Steps; i++ {
			r.Steps = append(r.Steps, ReadStep{})
		}
	}
	for i := range r.Steps {
		if r.Steps[i].Answered = stepAnswered(seen, at, len(r.Steps), i+1); r.Steps[i].Answered == nil && j >= 0 {
			r.Steps[i].Answered = asked[i].Answered
		}
	}
	if label := lastLabel(seen.Tabs); at.hasLast && (j >= 0 || label != "") {
		r.Steps = append(r.Steps, ReadStep{Label: label})
	}
	if seen.Review {
		if len(seen.Rows) > 1 {
			r.Exits = seen.Rows[1:]
		}
	} else {
		for _, row := range seen.Rows {
			c := ReadChoice{Digit: row.Digit, Label: row.Label, Ticked: row.Ticked, Free: row.Digit == seen.Free, Row: row.Row}
			if !c.Free && row.Digit >= 1 && row.Digit <= len(labels) {
				c.Label = labels[row.Digit-1]
			}
			if !c.Free && row.Digit >= 1 && row.Digit <= len(descriptions) {
				c.Description = descriptions[row.Digit-1]
			}
			r.Choices = append(r.Choices, c)
		}
		r.Exits = seen.Exits
	}
	for _, act := range []QuestionAct{{Name: ActionChoose, Digit: firstOption(seen)},
		{Name: ActionText, Text: "x", Typed: seen.Typed}, {Name: ActionNext}, {Name: ActionBack}, {Name: ActionSubmit}} {
		if act.Name == ActionText && !own {
			continue
		}
		if _, ok := ActionKey(f, seen, asked, act); ok {
			r.Actions = append(r.Actions, act.Name)
		}
	}
	if f.Next != "" && f.Back != "" && at.step > 0 &&
		(slices.Contains(r.Actions, ActionNext) || slices.Contains(r.Actions, ActionBack)) {
		r.Actions = append(r.Actions, ActionGo)
	}
	for _, name := range r.Actions {
		if ActionCloses(f, seen, asked, name) {
			r.Closing = append(r.Closing, name)
		}
	}
	return r
}

// stepAnswered is whether step (1-based) of a dialog of steps questions, seen placed at at, has an answer as far as the
// screen tells (nil: it does not tell): the step the read shows by its own rows first (a row ticked, a single choice's
// row marked chosen, has one; a multi-select's own text in its closed row has one, and with neither a multi-select has
// none; a single choice's own text is no answer until sent); then, and for every other step, its tab's mark where the
// kind's tab row draws marks (Claude's `☒` true, `☐` false); else nil (OpenCode's and agy's frames mark no step
// answered).
func stepAnswered(seen ScreenQuestion, at place, steps, step int) *bool {
	if !seen.Review && step == at.step {
		for _, r := range seen.Rows {
			if r.Ticked {
				return flag(true)
			}
		}
		if seen.Multi {
			return flag(seen.Typed != "" && !seen.Open)
		}
	}
	tabs := questionTabs(seen.Tabs)
	if len(tabs) != steps || !tabs[step-1].Marked {
		return nil
	}
	return flag(tabs[step-1].Answered)
}

// Unanswered is the first step of r (1-based) that reads answered false (0: none) for the closing action name
// (ActionCloses): the action would send the dialog with that question skipped. The step shown (judged by its own rows,
// stepAnswered) counts unless the action answers it: a closing choose or text gives it its answer, submit (and Enter
// as submit) gives none.
func (r DialogRead) Unanswered(name string) int {
	answers := name == ActionChoose || name == ActionText
	for i, s := range r.Steps {
		if (i+1 != r.Step || !answers) && s.Answered != nil && !*s.Answered {
			return i + 1
		}
	}
	return 0
}

// flag is a pointer to b (a three-valued answer: nil is not known).
func flag(b bool) *bool { return &b }

// ActionCloses: the keys-face action name, taken on seen (asked placing it), ends the dialog now: submit always; on
// the dialog's last question where it has no last step (agy's, a lone question's), choose on a single choice and text
// on either (its Enter submits). Every other action stays in the dialog (next and back move, go walks them, a
// multi-select's choose toggles).
func ActionCloses(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion, name string) bool {
	_, seen = shownAs(seen, asked)
	at := placeOf(f, seen, asked)
	switch name {
	case ActionSubmit:
		return true
	case ActionChoose:
		return !seen.Review && !seen.Multi && at.last && !at.hasLast
	case ActionText:
		return !seen.Review && at.last && !at.hasLast
	}
	return false
}

// ActionKey is the next key of the keys-face action act on seen, the kind's read of a question dialog, by the kind's
// question facts f (asked as QuestionRead's: it places the read); ok false: the action is not one this read takes. An
// action runs as a walk of such keys until its own end (ActionEnd), each key named on the read the one before it left.
// One cursor rule (liftKey): on a kind whose free row takes typed text (not FreeOpens), a key that would be typed there
// (a digit, Back, a single choice's Next) goes after Up while the cursor is on the free row, and is refused where the
// cursor's row is not read; an own text in that row stops none of them.
//   - choose (an option row's digit, never the free row's): the digit, by the cursor rule; not with the free row's box
//     open;
//   - text: the own answer typed after the text the free row held at the action's start (act.Typed), then on to the
//     next step: where the free row opens by its digit (FreeOpens) the digit while its box is closed and empty, the text
//     into the open box, its Enter; else the text typed (with Enter on a single choice, bare on a multi-select whose
//     own text goes in bare, MultiTextBare); once the row holds the whole text with no box open, a multi-select is left
//     as next leaves it (a single choice's own text moved on with its Enter). Not on agy's multi-select before the last
//     question (its box's Enter submits the whole dialog), nor on a row whose text is neither the start's nor the
//     whole;
//   - next: a multi-select left by the kind's way out (MultiLeave: Tab; Right before the last question; Down to
//     `Submit` and Enter there), a single choice by the kind's Next key, by the cursor rule; only where a step follows
//     (the dialog has a last step, or the read is known not to be its last question), with no box open;
//   - back: the kind's Back key, past the first question (known) or on the last step, by the cursor rule, with no box
//     open;
//   - go (act.Step): back's key while the read shows a later step, next's while it shows an earlier one; only on a kind
//     with both step keys, the read's step known, the target another step of the dialog;
//   - submit: on the last step (a kind with LastStep) Enter with the cursor on its first row; on the last question
//     (known), forward as next where the dialog has a last step, Enter on a multi-select a kind leaves by Enter (agy:
//     its Enter is Submit All); on any other question none: submit never walks past a question.
//
// A question that allows no own answer is read as its dialog (showsQuestion): no free row, its last option chosen as
// any other, no own text.
func ActionKey(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion, act QuestionAct) (KeyAction, bool) {
	_, seen = shownAs(seen, asked)
	return actionKey(f, seen, placeOf(f, seen, asked), act)
}

// actionKey is ActionKey on seen as its question's dialog, placed at at.
func actionKey(f DialogFacts, seen ScreenQuestion, at place, act QuestionAct) (KeyAction, bool) {
	switch act.Name {
	case ActionChoose:
		if seen.Review || seen.Open || !isOption(seen, act.Digit) {
			return KeyAction{}, false
		}
		return liftKey(f, seen, strconv.Itoa(act.Digit))
	case ActionText:
		if seen.Review || act.Text == "" || (!f.FreeOpens && !f.Text) ||
			(seen.Multi && f.MultiLeave == MultiLeaveEnter && !at.last) {
			return KeyAction{}, false
		}
		return textKey(f, seen, at, act)
	case ActionNext:
		if seen.Review || !at.forward() {
			return KeyAction{}, false
		}
		return forwardKey(f, seen, at)
	case ActionBack:
		switch {
		case f.Back == "" || seen.Open || !(seen.Review || at.step > 1):
			return KeyAction{}, false
		case seen.Review:
			return KeyAction{Key: f.Back}, true
		}
		return liftKey(f, seen, f.Back)
	case ActionGo:
		switch {
		case f.Next == "" || f.Back == "" || at.step == 0 || act.Step < 1 || act.Step == at.step ||
			(at.steps > 0 && act.Step > at.steps):
			return KeyAction{}, false
		case act.Step < at.step:
			return actionKey(f, seen, at, QuestionAct{Name: ActionBack})
		}
		return actionKey(f, seen, at, QuestionAct{Name: ActionNext})
	case ActionSubmit:
		switch {
		case seen.Review:
			if !f.LastStep || (len(seen.Rows) > 0 && seen.Cursor != 1) {
				return KeyAction{}, false
			}
			return KeyAction{Key: keyEnter}, true
		case !at.last:
			return KeyAction{}, false
		case at.hasLast:
			return forwardKey(f, seen, at)
		case seen.Multi && f.MultiLeave == MultiLeaveEnter && !seen.Open:
			return KeyAction{Key: keyEnter}, true
		}
	}
	return KeyAction{}, false
}

// liftKey is key on seen by the one cursor rule: on a kind whose free row takes typed text (not FreeOpens) and a read
// with a free row, Up while the cursor is on that row (the key would be typed there; live: QST-claude-upfree,
// QST-claude-uptext, QST-claude-upback), none where the cursor's row is not read (no numbered row marked, not on
// `Submit`); else key.
func liftKey(f DialogFacts, seen ScreenQuestion, key string) (KeyAction, bool) {
	switch {
	case f.FreeOpens || seen.Free == 0 || seen.AtSubmit:
	case seen.Cursor == 0:
		return KeyAction{}, false
	case seen.Cursor == seen.Free:
		return KeyAction{Key: keyUp}, true
	}
	return KeyAction{Key: key}, true
}

// textKey is text's next key on seen (ActionKey): the own text act.Text after act.Typed, then on.
func textKey(f DialogFacts, seen ScreenQuestion, at place, act QuestionAct) (KeyAction, bool) {
	whole := act.Typed + act.Text
	switch {
	case seen.Free == 0:
	case typedIs(seen.Typed, whole) && !seen.Open:
		if seen.Multi {
			return forwardKey(f, seen, at)
		}
	case typedIs(seen.Typed, whole) && seen.Open:
		return KeyAction{Key: keyEnter}, true
	case !(seen.Typed == "" && act.Typed == "") && !typedIs(seen.Typed, act.Typed):
	case f.FreeOpens && !seen.Open && seen.Typed == "":
		return KeyAction{Key: strconv.Itoa(seen.Free)}, true
	case f.FreeOpens && seen.Open:
		return KeyAction{Text: act.Text}, true
	case !f.FreeOpens:
		return KeyAction{Text: act.Text, Enter: !seen.Multi || !f.MultiTextBare}, true
	}
	return KeyAction{}, false
}

// forwardKey is the key that leaves the question seen shows for the next step (next, and submit from the last
// question): a multi-select by the kind's way out, a single choice by its Next key (by the cursor rule, liftKey); none
// with a box open.
func forwardKey(f DialogFacts, seen ScreenQuestion, at place) (KeyAction, bool) {
	if seen.Open {
		return KeyAction{}, false
	}
	if !seen.Multi {
		if f.Next == "" {
			return KeyAction{}, false
		}
		return liftKey(f, seen, f.Next)
	}
	switch f.MultiLeave {
	case MultiLeaveTab:
		return KeyAction{Key: keyTab}, true
	case MultiLeaveEnter:
		if !at.last && at.step > 0 {
			return KeyAction{Key: keyRight}, true
		}
	case MultiLeaveSubmit:
		if seen.AtSubmit {
			return KeyAction{Key: keyEnter}, true
		}
		if seen.Cursor > 0 {
			return KeyAction{Key: keyDown}, true
		}
	}
	return KeyAction{}, false
}

// place is where a read stands in its dialog: step, the step shown (1-based; 0: not known; the last step counts after
// the questions), steps, how many steps the dialog has (its questions, then its last step where it has one; 0: not
// known), last, the read is known to show the dialog's last question, and hasLast, the dialog has a last step (a kind
// with LastStep whose tab row draws it, or the read is it).
type place struct {
	step    int
	steps   int
	last    bool
	hasLast bool
}

// forward: a step is known to follow the read's question.
func (p place) forward() bool { return p.hasLast || (p.step > 0 && !p.last) }

// placeOf places seen: by the question serve holds (QuestionShown), else by the frame's own count (agy's `Question 1/2`),
// else a frame of one question (Steps 1) is its first and last.
func placeOf(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion) place {
	p := place{hasLast: f.LastStep && (seen.Review || lastLabel(seen.Tabs) != "")}
	n := seen.Steps
	j := QuestionShown(seen, asked)
	switch {
	case j >= 0:
		p.step, n = j+1, len(asked)
	case seen.Review && n > 0:
		p.step = n + 1
	case seen.Step > 0:
		p.step = seen.Step
	case n == 1:
		p.step = 1
	}
	p.last = !seen.Review && p.step > 0 && p.step == n
	if p.steps = n; n > 0 && p.hasLast {
		p.steps++
	}
	return p
}

// questionTabs are tabs without the last step's.
func questionTabs(tabs []QuestionTab) []QuestionTab {
	var out []QuestionTab
	for _, t := range tabs {
		if !t.Review {
			out = append(out, t)
		}
	}
	return out
}

// lastLabel is the label of the last step's tab ("": the tab row draws none).
func lastLabel(tabs []QuestionTab) string {
	for _, t := range tabs {
		if t.Review {
			return t.Label
		}
	}
	return ""
}

// isOption: digit is one of seen's option rows (a numbered row other than the free row).
func isOption(seen ScreenQuestion, digit int) bool {
	for _, r := range seen.Rows {
		if r.Digit == digit {
			return digit != seen.Free
		}
	}
	return false
}

// firstOption is the digit of seen's first option row (0: none).
func firstOption(seen ScreenQuestion) int {
	for _, r := range seen.Rows {
		if r.Digit != seen.Free {
			return r.Digit
		}
	}
	return 0
}

// sameStep: the reads a and b show the same step of their dialog: both its last step; else, where either shows one
// of the asked questions (QuestionShown), the same one; else (nothing asked, as for an old session or a lost record,
// or a read the question does not place) the same frame number, title and kind of question.
func sameStep(a, b ScreenQuestion, asked []AskedQuestion) bool {
	if a.Review || b.Review {
		return a.Review == b.Review
	}
	if ja, jb := QuestionShown(a, asked), QuestionShown(b, asked); ja >= 0 || jb >= 0 {
		return ja == jb
	}
	return a.Step == b.Step && a.Multi == b.Multi && strings.Join(strings.Fields(a.Title), " ") ==
		strings.Join(strings.Fields(b.Title), " ")
}

// ActionTook: the read cur, after key act of an action's walk went out on the read prev, shows that it took: another
// step (sameStep), or the same step read otherwise than prev (the rows' screen places aside), except, after a text
// with Enter, a read that holds that text in the box state prev had (the text landed, its Enter not yet: the walk
// waits for more, so it never names that Enter a second time).
func ActionTook(prev, cur ScreenQuestion, asked []AskedQuestion, act KeyAction) bool {
	return !sameStep(prev, cur, asked) || readMoved(prev, cur, act)
}

// ActionEnd is where the keys-face action act, begun on the read from, stands on the read cur (asked as QuestionRead's:
// it places the reads; a dialog that closed is the walk's to see). ended: the action is at its own end:
//   - choose: another step shows, or the chosen row's tick changed (a multi-select's toggle);
//   - text, next, back: another step shows (an own answer moves on: the next question, or the last step after the
//     last question);
//   - go: the read shows act.Step;
//   - submit: never on a read (only the dialog closing ends it).
//
// halt: submit's walk reached a question other than the one it began on (it never walks past a question it cannot see
// answered), open that question's step (1-based; 0: not known).
func ActionEnd(f DialogFacts, from, cur ScreenQuestion, asked []AskedQuestion, act QuestionAct) (ended, halt bool, open int) {
	moved := !sameStep(from, cur, asked)
	switch act.Name {
	case ActionChoose:
		return moved || tickOf(from, act.Digit) != tickOf(cur, act.Digit), false, 0
	case ActionText, ActionNext, ActionBack:
		return moved, false, 0
	case ActionGo:
		return act.Step > 0 && placeOf(f, cur, asked).step == act.Step, false, 0
	case ActionSubmit:
		if moved && !cur.Review {
			return false, true, placeOf(f, cur, asked).step
		}
	}
	return false, false, 0
}

// tickOf: seen's row digit is ticked.
func tickOf(seen ScreenQuestion, digit int) bool {
	for _, r := range seen.Rows {
		if r.Digit == digit {
			return r.Ticked
		}
	}
	return false
}

// MarksSteps: seen's tab row marks its steps answered or not (Claude's `☐` and `☒`): the screen tells each step's
// answer, and serve keeps no answer record of its own (AnswerRecord).
func MarksSteps(seen ScreenQuestion) bool {
	return slices.ContainsFunc(seen.Tabs, func(t QuestionTab) bool { return t.Marked })
}

// AnswerRecord is serve's record of a held question's answers after a keys-face action's walk, for a kind whose tab
// row marks no step answered (not MarksSteps: OpenCode, agy): rec, the record before it (one entry per question of
// asked, nil: none), changed along reads, the walk's reads in order (its first, then the one each key left), for the
// action act, done when the walk reached the action's own end. Per question:
//   - true where choose or text, done, began on it and the walk moved on from it (a single choice's choose, a text);
//     a multi-select's choose that stays on it sets true while a row is ticked, and clears it when none is;
//   - false where next, back or go left it (a read of it, then a read of another step) with no row ticked, no own text
//     in a multi-select's closed row and no true.
//
// QuestionRead reads the record where the screen tells nothing (AskedQuestion.Answered).
func AnswerRecord(rec []*bool, asked []AskedQuestion, act string, reads []ScreenQuestion, done bool) []*bool {
	out := make([]*bool, len(asked))
	copy(out, rec)
	if len(reads) == 0 {
		return out
	}
	last := reads[len(reads)-1]
	switch act {
	case ActionChoose, ActionText:
		j := QuestionShown(reads[0], asked)
		if !done || j < 0 || j >= len(asked) {
			break
		}
		switch {
		case QuestionShown(last, asked) != j, ticked(last):
			out[j] = flag(true)
		default:
			out[j] = nil
		}
	case ActionNext, ActionBack, ActionGo:
		for i := 1; i < len(reads); i++ {
			j := QuestionShown(reads[i-1], asked)
			if j < 0 || j >= len(asked) || QuestionShown(reads[i], asked) == j {
				continue
			}
			if !answeredOn(reads[i-1]) && (out[j] == nil || !*out[j]) {
				out[j] = flag(false)
			}
		}
	}
	return out
}

// answeredOn: the question seen shows has an answer on screen: a row ticked, or a multi-select's own text in its closed
// row (a single choice's own text is no answer until sent; stepAnswered's rule).
func answeredOn(seen ScreenQuestion) bool {
	return ticked(seen) || seen.Multi && seen.Typed != "" && !seen.Open
}

// ticked: a row of seen is ticked.
func ticked(seen ScreenQuestion) bool {
	return slices.ContainsFunc(seen.Rows, func(r QuestionRow) bool { return r.Ticked })
}
