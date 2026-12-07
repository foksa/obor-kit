package agents

import "strings"

// ScreenQuestion is a question dialog as a kind's reader reads it on a screen (Kind.Question): the neutral read that the
// agree rule (QuestionAgrees) compares with the question the agent's hook posted, and that the answer's key rule reads.
//   - Step is the question shown, 1-based, as the frame numbers it (agy's `Question 1/2`); 0: the frame does not say.
//   - Steps is how many questions the dialog holds as the frame shows them (Claude's tabs, agy's `1/2`); 0: it does not
//     say.
//   - Answered: the frame marks some question answered (Claude's `☒` tab).
//   - Review: the dialog's last step, its answers listed for a last Enter (Claude's `Review your answers`, OpenCode's
//     Submit page): no question is shown, and Rows are its own choices (Claude's `1. Submit answers`, `2. Cancel`).
//   - Reviewed: on the last step, the question texts its review lists, in order, each one's wrapped rows joined by one
//     space (Claude's `● Which colour do you prefer?`); none where it lists none (OpenCode's Submit page lists headers).
//   - Title is the question's text as shown, its wrapped rows joined by one space.
//   - Multi: the rows carry tick boxes (a multi-select); Rows are its numbered rows in order, at the choices' indent
//     only, the free row among them, each with its label as shown (a tick box aside) and whether it is ticked (on a single
//     choice: the frame marks it chosen, Claude's trailing `✔`).
//   - Free is the free row's digit (the own-answer choice; 0: none shown), Typed the own text it holds (in place of its
//     placeholder, or in its open box), Open whether its text box is open (OpenCode's `enter done`, agy's `Your
//     answer:`).
//   - Cursor is the digit of the numbered row the cursor mark is on (0: none shown, as OpenCode draws it in colour
//     alone, or the mark is on no numbered row), AtSubmit whether it is on the Submit row of Claude's multi-select.
//   - Tabs are the dialog's steps as its tab row names them (Claude's `☐ Colour  ☒ Fruits  ✔ Submit`, OpenCode's
//     `Colour  Fruits  Submit`; none where the frame draws no tab row, as agy's and a single OpenCode question's).
//   - Exits are the numbered rows that leave the dialog rather than answer it (Claude's `5. Chat about this` under the
//     choices' rule).
type ScreenQuestion struct {
	Step     int           `json:"step,omitempty"`
	Steps    int           `json:"steps,omitempty"`
	Answered bool          `json:"answered,omitempty"`
	Review   bool          `json:"review,omitempty"`
	Reviewed []string      `json:"reviewed,omitempty"`
	Title    string        `json:"title,omitempty"`
	Multi    bool          `json:"multi,omitempty"`
	Rows     []QuestionRow `json:"rows,omitempty"`
	Free     int           `json:"free,omitempty"`
	Typed    string        `json:"typed,omitempty"`
	Open     bool          `json:"open,omitempty"`
	Cursor   int           `json:"cursor,omitempty"`
	AtSubmit bool          `json:"at_submit,omitempty"`
	Tabs     []QuestionTab `json:"tabs,omitempty"`
	Exits    []QuestionRow `json:"exits,omitempty"`
}

// QuestionRow is one numbered row of a ScreenQuestion: its digit, its label as shown, whether its box is ticked (a
// single choice's: the frame marks the row chosen), and Row, the index of its screen row in the rows the reader read
// (0: the first; a page draws the highlight from it where the kind marks the cursor in colour alone).
type QuestionRow struct {
	Digit  int    `json:"digit"`
	Label  string `json:"label"`
	Ticked bool   `json:"ticked,omitempty"`
	Row    int    `json:"row,omitempty"`
}

// QuestionTab is one tab of a question dialog's tab row: its label, whether the frame marks it answered (Claude's `☒`),
// Marked, the tab draws a mark either way (Claude's `☐` and `☒`: its Answered is the frame's word; none on OpenCode's
// tabs, which say nothing of an answer), and Review, it is the dialog's last step (Claude's `✔ Submit`, the last tab of
// OpenCode's row).
type QuestionTab struct {
	Label    string `json:"label"`
	Answered bool   `json:"answered,omitempty"`
	Marked   bool   `json:"marked,omitempty"`
	Review   bool   `json:"review,omitempty"`
}

// unplaced is q without its rows' screen places (QuestionRow.Row): the read a walk compares, so a dialog drawn a row
// higher or lower is the same read.
func (q ScreenQuestion) unplaced() ScreenQuestion {
	strip := func(rows []QuestionRow) []QuestionRow {
		if rows == nil {
			return nil
		}
		out := make([]QuestionRow, len(rows))
		for i, r := range rows {
			r.Row = 0
			out[i] = r
		}
		return out
	}
	q.Rows, q.Exits = strip(q.Rows), strip(q.Exits)
	return q
}

// QuestionOnScreen is the question dialog k's reader finds on the screen text (Kind.Question): ok false when k is nil
// or has no Caps.QuestionCall (such a kind is never asked), its reader finds none, or the read is not one a dialog can
// show (a row's digit or the free row's outside 1-9, a free row no row has, a step past the steps): fail closed.
func QuestionOnScreen(k Kind, text string) (ScreenQuestion, bool) {
	if k == nil || !k.Caps().QuestionCall {
		return ScreenQuestion{}, false
	}
	q, ok := k.Question(ScreenRows(text))
	if !ok || q.Free < 0 || q.Free > 9 || (q.Steps > 0 && q.Step > q.Steps) {
		return ScreenQuestion{}, false
	}
	free := q.Free == 0
	for _, r := range q.Rows {
		if r.Digit < 1 || r.Digit > 9 {
			return ScreenQuestion{}, false
		}
		free = free || r.Digit == q.Free
	}
	if !free {
		return ScreenQuestion{}, false
	}
	return q, true
}

// AskedQuestion is one question as the agent's hook posted it, the words the agree rule compares: its text, its
// options' labels in order and whether several may be chosen; its header, the step's label the keys face reads
// (QuestionRead; "": none, as agy's); and NoOwn, it allows no own answer (OpenCode's custom answers off): its dialog
// draws its options alone, with no free row after them. Answered is serve's record of whether it has an answer (nil:
// none), read by QuestionRead only where the screen does not tell (OpenCode's and agy's frames mark no step answered).
type AskedQuestion struct {
	Header   string
	Question string
	Labels   []string
	Multi    bool
	NoOwn    bool
	Answered *bool
}

// QuestionAgrees is the one agree rule (the stream's row and the answer's walk alike): the screen's read shows asked's
// first question untouched. The read is no review step, marks no question answered, numbers no step but the first nor
// a count of steps other than asked's; it shows the first question (showsQuestion: its words, and its free row where it
// allows an own answer); and, read as that question's dialog, it ticks no row, holds no own text and has no box open.
// A later question the read shows as well makes it no (two questions the screen cannot tell apart).
func QuestionAgrees(seen ScreenQuestion, asked []AskedQuestion) bool {
	if len(asked) == 0 || seen.Review || seen.Answered || seen.Step > 1 || (seen.Steps > 0 && seen.Steps != len(asked)) {
		return false
	}
	read, ok := showsQuestion(seen, asked[0])
	if !ok || read.Typed != "" || read.Open {
		return false
	}
	for _, r := range read.Rows {
		if r.Ticked {
			return false
		}
	}
	for _, other := range asked[1:] {
		if _, ok := showsQuestion(seen, other); ok {
			return false
		}
	}
	return true
}

// ReviewNames: the read is the dialog's last step and its review lines name asked's question texts, each in its place
// (Reviewed: as many as asked, each a non-empty prefix of its asked text, a trailing `…` aside). A last step that lists
// no texts (OpenCode's Submit page) names none.
func ReviewNames(seen ScreenQuestion, asked []AskedQuestion) bool {
	if !seen.Review || len(asked) == 0 || len(seen.Reviewed) != len(asked) {
		return false
	}
	for i, a := range asked {
		if !shownPrefix(seen.Reviewed[i], a.Question) {
			return false
		}
	}
	return true
}

// showsQuestion is the one question match (the proof, the row's read and the action's admission all place a read by
// it, through QuestionShown): the read shows a's step, and the read as a's dialog. The read shows a's words (its title
// a non-empty prefix of a's text, a narrow pane's cut and a trailing `…` aside, and the same Multi) and a's options in
// order (numbered from 1, each shown label a non-empty prefix of its asked label); then:
//   - a question with an own answer: one more row, the free row (the read's Free), and the read is a's dialog as read;
//   - one that allows none (NoOwn): no more rows and no box open. The reader, which cannot tell the two apart on the
//     screen, reads the last option as the free row holding its label as text (OpenCode); as a's dialog the read has no
//     free row and no own text, its last option chosen as any other.
func showsQuestion(seen ScreenQuestion, a AskedQuestion) (ScreenQuestion, bool) {
	n := len(a.Labels)
	if seen.Multi != a.Multi || !shownPrefix(seen.Title, a.Question) {
		return ScreenQuestion{}, false
	}
	if a.NoOwn {
		if len(seen.Rows) != n || seen.Open || (seen.Free != 0 && seen.Free != n) {
			return ScreenQuestion{}, false
		}
	} else if len(seen.Rows) != n+1 || seen.Free != n+1 {
		return ScreenQuestion{}, false
	}
	for i, r := range seen.Rows {
		if r.Digit != i+1 || (i < n && !shownPrefix(r.Label, a.Labels[i])) {
			return ScreenQuestion{}, false
		}
	}
	if a.NoOwn {
		seen.Free, seen.Typed = 0, ""
	}
	return seen, true
}

// shownPrefix: shown, as a screen draws it (its spaces collapsed, a trailing `…` aside), is a non-empty prefix of asked
// with its spaces collapsed.
func shownPrefix(shown, asked string) bool {
	s := strings.TrimSpace(strings.TrimSuffix(strings.Join(strings.Fields(shown), " "), "…"))
	return s != "" && strings.HasPrefix(strings.Join(strings.Fields(asked), " "), s)
}

// ChoiceLine is one numbered row of a question dialog as drawn (ParseChoice): Col, the rune column of its number (the
// choices' indent: a description that starts with `2. ` sits deeper); its number; its label, a tick box aside; Boxed,
// it has a tick box (`[ ]`, `[✔]`, `[✓]`, `[x]`), Ticked, the box is ticked; Cursor, the kind's cursor mark is before it.
type ChoiceLine struct {
	Col, Digit            int
	Label                 string
	Boxed, Ticked, Cursor bool
}

// ParseChoice is the numbered row r of a question dialog (`❯ 1. Red`, `  2. [✔] Apple`, `> 4. Write-in...`), mark the
// kind's cursor mark ("": it draws none in text); ok false for a row that is not `N. <label>`.
func ParseChoice(r, mark string) (ChoiceLine, bool) {
	var c ChoiceLine
	rest := strings.TrimLeft(r, " ")
	if mark != "" && strings.HasPrefix(rest, mark) {
		c.Cursor = true
		rest = strings.TrimLeft(strings.TrimPrefix(rest, mark), " ")
	}
	c.Col = len([]rune(r)) - len([]rune(rest))
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' && i < 3 {
		c.Digit = c.Digit*10 + int(rest[i]-'0')
		i++
	}
	if i == 0 || !strings.HasPrefix(rest[i:], ". ") {
		return ChoiceLine{}, false
	}
	c.Label = strings.TrimSpace(rest[i+2:])
	for box, ticked := range map[string]bool{"[ ]": false, "[✔]": true, "[✓]": true, "[x]": true, "[X]": true} {
		if after, ok := strings.CutPrefix(c.Label, box); ok && (after == "" || after[0] == ' ') {
			c.Boxed, c.Ticked, c.Label = true, ticked, strings.TrimSpace(after)
			break
		}
	}
	return c, c.Label != "" || c.Boxed
}
