package agents

import "strings"

// The keys face's actions on a question dialog (QuestionRead's Actions, ActionKey): choose an option by its digit,
// type an own answer, move to the next or the previous step, submit the dialog from its last question or last step.
const (
	ActionChoose = "choose"
	ActionText   = "text"
	ActionNext   = "next"
	ActionBack   = "back"
	ActionSubmit = "submit"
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
// types.
type QuestionAct struct {
	Name  string
	Digit int
	Text  string
}

// DialogRead is a question dialog as the keys face reads it (the row's dialog.read): Steps, the dialog's steps in order
// (its questions, then its last step where it has one), Step the one shown (1-based; 0: not known), Choices the step's
// numbered rows, Actions those the step takes now (ActionKey names a key for each), Exits the rows that leave the
// dialog (Claude's `Chat about this`, its review's `Cancel`), pressed as their digit.
type DialogRead struct {
	Steps   []ReadStep    `json:"steps,omitempty"`
	Step    int           `json:"step,omitempty"`
	Choices []ReadChoice  `json:"choices,omitempty"`
	Actions []string      `json:"actions,omitempty"`
	Exits   []QuestionRow `json:"exits,omitempty"`
}

// ReadStep is one step of a DialogRead: its label ("": none known, as agy's without a record) and whether the frame
// marks it answered.
type ReadStep struct {
	Label    string `json:"label"`
	Answered bool   `json:"answered,omitempty"`
}

// ReadChoice is one numbered row of a DialogRead: its digit, its label, whether it is ticked, whether it is the free
// row, and its screen row (QuestionRow.Row).
type ReadChoice struct {
	Digit  int    `json:"digit"`
	Label  string `json:"label"`
	Ticked bool   `json:"ticked,omitempty"`
	Free   bool   `json:"free,omitempty"`
	Row    int    `json:"row,omitempty"`
}

// QuestionRead is the keys face's read of seen, the kind's read of a question dialog, by the kind's question facts f;
// asked is the question serve holds for the agent (nil: none, as for an old session or a lost record), own whether the
// owner may type an own answer into it (the row's own rule: not a lane worker, not a bare text on a terminal that types
// text only with Enter). The words come from asked while the read shows one of its questions or its last step
// (shownAt): each step's label is its question's header (else its text), each option row's label its asked label;
// else from the read: the tab row's labels, the rows as shown. The actions are those ActionKey names a key for now
// (text with own only). A question that allows no own answer is read without a free row (ownless).
func QuestionRead(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion, own bool) DialogRead {
	seen = ownless(seen, asked)
	j := shownAt(seen, asked)
	at := placeOf(f, seen, asked)
	r := DialogRead{Step: at.step}
	var labels []string
	if j >= 0 && j < len(asked) {
		labels = asked[j].Labels
	}
	tabs := questionTabs(seen.Tabs)
	if j >= 0 {
		for i, a := range asked {
			s := ReadStep{Label: a.Header}
			if s.Label == "" {
				s.Label = a.Question
			}
			if len(tabs) == len(asked) {
				s.Answered = tabs[i].Answered
			}
			r.Steps = append(r.Steps, s)
		}
		if at.hasLast {
			r.Steps = append(r.Steps, ReadStep{Label: lastLabel(seen.Tabs)})
		}
	} else {
		for _, t := range seen.Tabs {
			r.Steps = append(r.Steps, ReadStep{Label: t.Label, Answered: t.Answered})
		}
		for i := len(r.Steps); len(seen.Tabs) == 0 && i < seen.Steps; i++ {
			r.Steps = append(r.Steps, ReadStep{})
		}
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
			r.Choices = append(r.Choices, c)
		}
		r.Exits = seen.Exits
	}
	for _, act := range []QuestionAct{{Name: ActionChoose}, {Name: ActionText, Text: "x"}, {Name: ActionNext},
		{Name: ActionBack}, {Name: ActionSubmit}} {
		if act.Name == ActionChoose {
			act.Digit = firstOption(seen)
		}
		if act.Name == ActionText && !own {
			continue
		}
		if _, ok := ActionKey(f, seen, asked, act); ok {
			r.Actions = append(r.Actions, act.Name)
		}
	}
	return r
}

// ActionKey is the next key of the keys-face action act on seen, the kind's read of a question dialog, by the kind's
// question facts f (asked as QuestionRead's: it places the read); ok false: the action is not one this read takes. An
// action runs as a walk of such keys until its own end (the step changed, the tick changed, the text went in), each key
// named on the read the one before it left:
//   - choose (an option row's digit, never the free row's): the digit; on a kind whose free row takes typed text (not
//     FreeOpens) with the cursor on that row, Up first (a digit there is typed as text). Not with the free row's box
//     open, nor on such a kind with an own text typed in the terminal's row;
//   - text: toward the own answer as the form's walk types it (NextKey's own text: the free row's digit, the text, its
//     Enter); not on agy's multi-select before the last question (its box's Enter submits the whole dialog);
//   - next: a multi-select left by the kind's way out (MultiLeave: Tab; Right before the last question; Down to
//     `Submit` and Enter there), a single choice by the kind's Next key; only where a step follows (the dialog has a last
//     step, or the read is known not to be its last question), with no box open and no own text typed in the
//     terminal's row (the arrows would edit it);
//   - back: the kind's Back key, past the first question (known) or on the last step, on the same terms as next;
//   - submit: on the last step (a kind with LastStep) Enter with the cursor on its first row; on the last question
//     (known), forward as next where the dialog has a last step, Enter on a multi-select a kind leaves by Enter (agy:
//     its Enter is Submit All); on any other question none: submit never walks past a question.
//
// A question that allows no own answer is read without a free row (ownless): its last option is chosen as any other.
func ActionKey(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion, act QuestionAct) (KeyAction, bool) {
	seen = ownless(seen, asked)
	at := placeOf(f, seen, asked)
	typedRow := !f.FreeOpens && seen.Typed != ""
	switch act.Name {
	case ActionChoose:
		if seen.Review || seen.Open || typedRow || !isOption(seen, act.Digit) {
			return KeyAction{}, false
		}
		return digitKey(f, seen, act.Digit), true
	case ActionText:
		if seen.Review || act.Text == "" || (!f.FreeOpens && !f.Text) ||
			(seen.Multi && f.MultiLeave == MultiLeaveEnter && !at.last) {
			return KeyAction{}, false
		}
		return ownKey(f, seen, act.Text, !seen.Multi)
	case ActionNext:
		if seen.Review || !at.forward() {
			return KeyAction{}, false
		}
		return forwardKey(f, seen, at)
	case ActionBack:
		if f.Back == "" || seen.Open || typedRow || !(seen.Review || at.step > 1) {
			return KeyAction{}, false
		}
		return KeyAction{Key: f.Back}, true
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

// forwardKey is the key that leaves the question seen shows for the next step (next, and submit from the last
// question): a multi-select by the kind's way out, a single choice by its Next key; none with a box open or, on a
// single choice of a kind whose free row takes typed text, an own text typed there.
func forwardKey(f DialogFacts, seen ScreenQuestion, at place) (KeyAction, bool) {
	if seen.Open {
		return KeyAction{}, false
	}
	if !seen.Multi {
		if f.Next == "" || (!f.FreeOpens && seen.Typed != "") {
			return KeyAction{}, false
		}
		return KeyAction{Key: f.Next}, true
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
// the questions), last, the read is known to show the dialog's last question, and hasLast, the dialog has a last step
// (a kind with LastStep whose tab row draws it, or the read is it).
type place struct {
	step    int
	last    bool
	hasLast bool
}

// forward: a step is known to follow the read's question.
func (p place) forward() bool { return p.hasLast || (p.step > 0 && !p.last) }

// placeOf places seen: by the question serve holds (shownAt), else by the frame's own count (agy's `Question 1/2`),
// else a frame of one question (Steps 1) is its first and last.
func placeOf(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion) place {
	p := place{hasLast: f.LastStep && (seen.Review || lastLabel(seen.Tabs) != "")}
	n := seen.Steps
	j := shownAt(seen, asked)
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

// shownAt is the index of the asked question the read shows, as QuestionShown finds it, or, for a read whose rows are
// all options of one asked question (a question that allows no own answer, ownless; a free row the reader read there
// is its last option), that question; -1 for none, or two it cannot tell apart.
func shownAt(seen ScreenQuestion, asked []AskedQuestion) int {
	if j := QuestionShown(seen, asked); j >= 0 || seen.Review || seen.Open {
		return j
	}
	bare := seen
	if bare.Free != 0 {
		if len(bare.Rows) == 0 || bare.Rows[len(bare.Rows)-1].Digit != bare.Free {
			return -1
		}
		bare.Free = 0
	}
	found := -1
	for j, a := range asked {
		if showsOptions(bare, a) {
			if found >= 0 {
				return -1
			}
			found = j
		}
	}
	return found
}

// ownless is seen read without its free row where its rows are all options of one asked question (shownAt, not
// QuestionShown): a question that allows no own answer (OpenCode's custom answers off) draws its last option where the
// free row would be, and the reader, which cannot tell the two apart on the screen, reads that option as the free row
// holding its label as text. With nothing asked the read stays as the reader reads it: the last row is no option to
// choose, and its text is one no action types over.
func ownless(seen ScreenQuestion, asked []AskedQuestion) ScreenQuestion {
	if seen.Free == 0 || QuestionShown(seen, asked) >= 0 || shownAt(seen, asked) < 0 {
		return seen
	}
	seen.Free, seen.Typed = 0, ""
	return seen
}

// showsOptions: every row of the read is one of a's options: its title, as many rows as a's labels, numbered from 1,
// each shown label a non-empty prefix of its asked label, and the same Multi.
func showsOptions(seen ScreenQuestion, a AskedQuestion) bool {
	if seen.Multi != a.Multi || !shownPrefix(seen.Title, a.Question) || len(seen.Rows) != len(a.Labels) {
		return false
	}
	for i, r := range seen.Rows {
		if r.Digit != i+1 || !shownPrefix(r.Label, a.Labels[i]) {
			return false
		}
	}
	return true
}

// sameStep: the reads a and b show the same step of their dialog: both its last step; else, where either shows one
// of the asked questions (shownAt), the same one; else (nothing asked, as for an old session or a lost record,
// or a read the question does not place) the same frame number, title and kind of question.
func sameStep(a, b ScreenQuestion, asked []AskedQuestion) bool {
	if a.Review || b.Review {
		return a.Review == b.Review
	}
	if ja, jb := shownAt(a, asked), shownAt(b, asked); ja >= 0 || jb >= 0 {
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
//   - text: another step shows, or a multi-select holds the text with no box open;
//   - next, back: another step shows;
//   - submit: never on a read (only the dialog closing ends it).
//
// halt: submit's walk reached a question other than the one it began on (it never walks past a question it cannot see
// answered), open that question's step (1-based; 0: not known).
func ActionEnd(f DialogFacts, from, cur ScreenQuestion, asked []AskedQuestion, act QuestionAct) (ended, halt bool, open int) {
	moved := !sameStep(from, cur, asked)
	switch act.Name {
	case ActionChoose:
		return moved || tickOf(from, act.Digit) != tickOf(cur, act.Digit), false, 0
	case ActionText:
		return moved || (cur.Multi && !cur.Open && typedIs(cur.Typed, act.Text)), false, 0
	case ActionNext, ActionBack:
		return moved, false, 0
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
