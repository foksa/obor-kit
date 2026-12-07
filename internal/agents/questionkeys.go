package agents

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// How a kind's multi-select question is left once its ticks and own text are right (DialogFacts.MultiLeave): Tab to
// the next tab (OpenCode); Enter, where Enter anywhere in a multi-select submits the whole dialog (agy's `enter Submit`,
// `enter Submit All`, its write-in box's too: a multi-select before the last question is left by Right, `→ Next`, and
// takes an own text only as the last question); or the cursor down to the unnumbered `Submit` row and Enter there
// (Claude: Enter on an option row toggles it, and Tab from its text row only moves to `Submit`).
const (
	MultiLeaveTab    = "tab"
	MultiLeaveEnter  = "enter"
	MultiLeaveSubmit = "submit"
)

// The keys the answer rule names, as the terminals' send takes them (port's key names: port imports no kind).
const (
	keyEnter = "enter"
	keyTab   = "tab"
	keyDown  = "down"
	keyRight = "right"
)

// QuestionAnswer is the owner's answer to one asked question: the chosen options (0-based, in the asked order) and the
// own answer's text ("": none). A single choice has one option or a text, a multi-select any options and a text.
type QuestionAnswer struct {
	Options []int  `json:"options"`
	Text    string `json:"text"`
}

// KeyAction is one action of an answer walk: one key (Key, a port key name or a digit), or a text (Text) typed with
// Enter after it when Enter is set. The zero action is none.
type KeyAction struct {
	Key   string `json:"key,omitempty"`
	Text  string `json:"text,omitempty"`
	Enter bool   `json:"enter,omitempty"`
}

// String is the action as a log or test names it: the key, or `text` (`text+enter`) with the text's length, never the
// text.
func (a KeyAction) String() string {
	switch {
	case a.Key != "":
		return a.Key
	case a.Text != "" && a.Enter:
		return "text(" + strconv.Itoa(len(a.Text)) + ")+enter"
	case a.Text != "":
		return "text(" + strconv.Itoa(len(a.Text)) + ")"
	}
	return "none"
}

// QuestionShown is the index of the asked question the read shows: len(asked) for the dialog's last step (Review), the
// question its step numbers when the frame numbers one and shows it, else the one question it shows (showsQuestion, the
// one match); -1 for none, two questions it cannot tell apart, or nothing asked (no record places even the last step).
func QuestionShown(seen ScreenQuestion, asked []AskedQuestion) int {
	j, _ := shownAs(seen, asked)
	return j
}

// shownAs is QuestionShown's index with the read as that question's dialog (showsQuestion: a question that allows no
// own answer has no free row); the read as read for the last step, none or two.
func shownAs(seen ScreenQuestion, asked []AskedQuestion) (int, ScreenQuestion) {
	if len(asked) == 0 {
		return -1, seen
	}
	if seen.Review {
		return len(asked), seen
	}
	if seen.Step > 0 {
		if j := seen.Step - 1; j < len(asked) {
			if read, ok := showsQuestion(seen, asked[j]); ok {
				return j, read
			}
		}
		return -1, seen
	}
	found, as := -1, seen
	for j, a := range asked {
		if read, ok := showsQuestion(seen, a); ok {
			if found >= 0 {
				return -1, seen
			}
			found, as = j, read
		}
	}
	return found, as
}

// NextKey is the one answer rule, pure: on the kind's read of the screen (seen), the question the agent asked, the
// owner's answers (one per question) and the index of the question being answered (len(asked): the dialog's last step,
// every question done), the next action, by the kind's question facts f (FreeOpens, MultiLeave, LastStep,
// MultiTextBare); ok false: none (the read is not question i, or shows a state the rule does not know, such as a text
// the owner typed). Question i, as QuestionShown finds it and read as its dialog (a question that allows no own answer
// has no free row and takes no own text):
//   - a single choice with an option: that option's digit (and a multi-select's tick below), Up first on a kind whose
//     free row takes typed text (not FreeOpens) while the cursor is on that row;
//   - an own text (a single choice's, or a multi-select's once its ticks are right): where the free row opens by its
//     digit (FreeOpens) the free row's digit while its box is closed and empty, the text into the open empty box
//     (bare: Enter is the next action, once the screen shows the text; on herdr, text and Enter in one send let OpenCode
//     carry the text into the next question), Enter while the open box holds the text; else the text typed (with Enter on a single choice, without on a
//     multi-select whose own text goes in bare, MultiTextBare);
//   - a multi-select: the lowest option row whose tick differs from the answer, then the own text as above, then left
//     by MultiLeave: Tab; Enter on the last question and Right before it (where Enter submits the dialog, which then
//     takes no own text before the last question); or Down until the cursor is on `Submit` and Enter there;
//   - the last step (Review, i len(asked), a kind with LastStep): Enter, with the cursor on its first row when it draws
//     rows (Claude's `1. Submit answers`).
func NextKey(f DialogFacts, seen ScreenQuestion, asked []AskedQuestion, answers []QuestionAnswer, i int) (KeyAction, bool) {
	j, seen := shownAs(seen, asked)
	if len(answers) != len(asked) || i < 0 || i > len(asked) || j != i {
		return KeyAction{}, false
	}
	if i == len(asked) {
		if !f.LastStep || (len(seen.Rows) > 0 && seen.Cursor != 1) {
			return KeyAction{}, false
		}
		return KeyAction{Key: keyEnter}, true
	}
	q, a := asked[i], answers[i]
	if !q.Multi {
		return singleKey(f, seen, q, a)
	}
	return multiKey(f, seen, q, a, i == len(asked)-1)
}

// QuestionWalkable: the kind's question facts f let NextKey answer asked: its options go in by digit (Digits), and every
// multi-select has a way out (MultiLeave). A question it is not obor web's to answer: its row carries none.
func QuestionWalkable(f DialogFacts, asked []AskedQuestion) bool {
	if !f.Digits {
		return false
	}
	for _, q := range asked {
		if q.Multi && f.MultiLeave == "" {
			return false
		}
	}
	return true
}

// singleKey is NextKey on a single choice: its option's digit on an untouched read, or the own text's action.
func singleKey(f DialogFacts, seen ScreenQuestion, q AskedQuestion, a QuestionAnswer) (KeyAction, bool) {
	if a.Text != "" {
		if len(a.Options) != 0 {
			return KeyAction{}, false
		}
		return ownKey(f, seen, a.Text, true)
	}
	if len(a.Options) != 1 || a.Options[0] < 0 || a.Options[0] >= len(q.Labels) || seen.Typed != "" || seen.Open {
		return KeyAction{}, false
	}
	return digitKey(f, seen, a.Options[0]+1), true
}

// digitKey is the key toward option row digit on seen: the digit, or Up first on a kind whose free row takes typed text
// (not FreeOpens) while the cursor is on that row (a digit there is typed as text; live: QST-claude-upfree).
func digitKey(f DialogFacts, seen ScreenQuestion, digit int) KeyAction {
	if !f.FreeOpens && seen.Free != 0 && seen.Cursor == seen.Free {
		return KeyAction{Key: keyUp}
	}
	return KeyAction{Key: strconv.Itoa(digit)}
}

// multiKey is NextKey on a multi-select: a tick to change, the own text, then the way out; last: it is the last question.
func multiKey(f DialogFacts, seen ScreenQuestion, q AskedQuestion, a QuestionAnswer, last bool) (KeyAction, bool) {
	want := map[int]bool{}
	for _, o := range a.Options {
		if o < 0 || o >= len(q.Labels) {
			return KeyAction{}, false
		}
		want[o+1] = true
	}
	if !seen.Open {
		for _, r := range seen.Rows[:len(q.Labels)] {
			if r.Ticked != want[r.Digit] {
				return digitKey(f, seen, r.Digit), true
			}
		}
	}
	freeTicked := len(seen.Rows) > len(q.Labels) && seen.Rows[len(q.Labels)].Ticked
	switch {
	case a.Text != "" && f.MultiLeave == MultiLeaveEnter && !last:
		return KeyAction{}, false
	case a.Text != "" && !typedIs(seen.Typed, a.Text):
		return ownKey(f, seen, a.Text, false)
	case a.Text != "" && seen.Open:
		return KeyAction{Key: keyEnter}, true
	case a.Text == "" && (seen.Typed != "" || seen.Open || freeTicked):
		return KeyAction{}, false
	}
	switch f.MultiLeave {
	case MultiLeaveTab:
		return KeyAction{Key: keyTab}, true
	case MultiLeaveEnter:
		if !last {
			return KeyAction{Key: keyRight}, true
		}
		return KeyAction{Key: keyEnter}, true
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

// ownKey is the action toward the own text on question i's read: the free row's digit, the text, or Enter (NextKey).
// single: the question is a single choice (its text goes with Enter; a multi-select's bare when the kind's does).
func ownKey(f DialogFacts, seen ScreenQuestion, text string, single bool) (KeyAction, bool) {
	switch {
	case seen.Free == 0:
	case f.FreeOpens && !seen.Open && seen.Typed == "":
		return KeyAction{Key: strconv.Itoa(seen.Free)}, true
	case f.FreeOpens && seen.Open && seen.Typed == "":
		return KeyAction{Text: text}, true
	case f.FreeOpens && seen.Open && typedIs(seen.Typed, text):
		return KeyAction{Key: keyEnter}, true
	case !f.FreeOpens && seen.Typed == "" && !seen.Open:
		return KeyAction{Text: text, Enter: single || !f.MultiTextBare}, true
	}
	return KeyAction{}, false
}

// KeyTook: the read cur, after act went out on the read prev of question i, shows that act took: the read shows
// another question or the last step, or question i read otherwise than prev (the rows' screen places aside: a dialog
// drawn a row lower took nothing), except, after a text with Enter, a read
// that holds that text in the box state prev had (the text landed, its Enter not yet: an answer walk waits for more, so
// it never names that Enter a second time). A read that shows no asked question (QuestionShown -1: a frame mid-draw,
// or no dialog) took nothing: the walk asks the pane whether the dialog ended.
func KeyTook(prev, cur ScreenQuestion, asked []AskedQuestion, i int, act KeyAction) bool {
	switch j := QuestionShown(cur, asked); {
	case j < 0:
		return false
	case j != i:
		return true
	}
	return readMoved(prev, cur, act)
}

// readMoved: cur, a read of the same step as prev after act went out on prev, reads otherwise than prev (the rows'
// screen places aside), except, after a text with Enter, a read that holds that text after prev's own text in the box
// state prev had (the text landed, its Enter not yet).
func readMoved(prev, cur ScreenQuestion, act KeyAction) bool {
	switch {
	case reflect.DeepEqual(prev.unplaced(), cur.unplaced()):
		return false
	case act.Text != "" && act.Enter && typedIs(cur.Typed, prev.Typed+act.Text) && cur.Open == prev.Open:
		return false
	}
	return true
}

// SameDecision: now, the read at an action's own send, holds what was, the read the action was chosen on, holds for any
// decision: the same step and steps, the same review and answered marks and reviewed texts, the same title, the same
// choices (each row's digit, label and tick, the free row's among them, and the exits), the same free row and own
// text and box state, the same tabs. The cursor (the highlight row a key itself moves: Cursor, AtSubmit) and pure
// presentation (the rows' screen places, a text's spacing, a narrow pane's cut with its trailing `…`) are no decision.
// False: the dialog was edited between the two reads (a press in the terminal), though the next key may be the same.
func SameDecision(was, now ScreenQuestion) bool {
	return was.Step == now.Step && was.Steps == now.Steps && was.Answered == now.Answered &&
		was.Review == now.Review && was.Multi == now.Multi && was.Free == now.Free && was.Open == now.Open &&
		sameShown(was.Title, now.Title) && sameShown(was.Typed, now.Typed) &&
		slices.EqualFunc(was.Reviewed, now.Reviewed, sameShown) &&
		slices.EqualFunc(was.Rows, now.Rows, sameRow) && slices.EqualFunc(was.Exits, now.Exits, sameRow) &&
		slices.EqualFunc(was.Tabs, now.Tabs, func(a, b QuestionTab) bool {
			return a.Answered == b.Answered && a.Review == b.Review && sameShown(a.Label, b.Label)
		})
}

// sameRow: two reads' rows are one choice (their screen places aside).
func sameRow(a, b QuestionRow) bool {
	return a.Digit == b.Digit && a.Ticked == b.Ticked && sameShown(a.Label, b.Label)
}

// sameShown: two reads draw the same text, their spaces collapsed, a cut one (a trailing `…`) a non-empty prefix of
// the other.
func sameShown(a, b string) bool {
	a, b = strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " ")
	ca, cutA := strings.CutSuffix(a, "…")
	cb, cutB := strings.CutSuffix(b, "…")
	ca, cb = strings.TrimSpace(ca), strings.TrimSpace(cb)
	switch {
	case !cutA && !cutB:
		return a == b
	case ca == "" || cb == "":
		return false
	}
	return (cutA && strings.HasPrefix(cb, ca)) || (cutB && strings.HasPrefix(ca, cb))
}

// typedIs: the own text a read shows is text, as a screen draws it (its spaces collapsed; a narrow pane's cut, a
// trailing `…`, leaves a non-empty prefix).
func typedIs(shown, text string) bool {
	s := strings.Join(strings.Fields(shown), " ")
	t := strings.Join(strings.Fields(text), " ")
	if cut, ok := strings.CutSuffix(s, "…"); ok {
		return shownPrefix(cut, text)
	}
	return s != "" && s == t
}
