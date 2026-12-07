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
// takes an own text only as the last question); or the cursor down to the unnumbered `Submit` row (`Next` before the
// last question) and Enter there (Claude: Enter on an option row toggles it, and Tab from its text row only moves to
// that row).
const (
	MultiLeaveTab    = "tab"
	MultiLeaveEnter  = "enter"
	MultiLeaveSubmit = "submit"
)

// The keys the action rule names, as the terminals' send takes them (port's key names: port imports no kind).
const (
	keyEnter = "enter"
	keyTab   = "tab"
	keyDown  = "down"
	keyRight = "right"
)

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
