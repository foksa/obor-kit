package agents

import "strings"

// ScreenQuestion is a question dialog as a kind's reader reads it on a screen (Kind.Question): the neutral read that the
// question match (showsQuestion, through QuestionShown) compares with the question the agent's hook posted, and that
// the kind's dialog rule reads a question frame as (Kind.Dialog).
//   - Step is the question shown, 1-based, as the frame numbers it (agy's `Question 1/2`); 0: the frame does not say.
//   - Steps is how many questions the dialog holds as the frame shows them (Claude's tabs, agy's `1/2`); 0: it does not
//     say.
//   - Review: the dialog's last step, its answers listed for a last Enter (Claude's `Review your answers`, OpenCode's
//     Submit page): no question is shown, and Rows are its own choices (Claude's `1. Submit answers`, `2. Cancel`).
//   - Reviewed: on the last step, the question texts its review lists, in order, each one's wrapped rows joined by one
//     space (Claude's `● Which colour do you prefer?`); none where it lists none (OpenCode's Submit page lists headers).
//   - Title is the question's text as shown, its wrapped rows joined by one space.
//   - Multi: the rows carry tick boxes (a multi-select); Rows are its numbered rows in order, at the choices' indent
//     only, the free row among them, each with its label as shown (a tick box and a chosen mark aside).
//   - Free is the free row's digit (the own-answer choice; 0: none shown), Typed the own text it holds (in place of its
//     placeholder, or in its open box), Open whether its text box is open (OpenCode's `enter done`, agy's `Your
//     answer:`).
type ScreenQuestion struct {
	Step     int           `json:"step,omitempty"`
	Steps    int           `json:"steps,omitempty"`
	Review   bool          `json:"review,omitempty"`
	Reviewed []string      `json:"reviewed,omitempty"`
	Title    string        `json:"title,omitempty"`
	Multi    bool          `json:"multi,omitempty"`
	Rows     []QuestionRow `json:"rows,omitempty"`
	Free     int           `json:"free,omitempty"`
	Typed    string        `json:"typed,omitempty"`
	Open     bool          `json:"open,omitempty"`
}

// QuestionRow is one numbered row of a ScreenQuestion: its digit and its label as shown.
type QuestionRow struct {
	Digit int    `json:"digit"`
	Label string `json:"label"`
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

// AskedQuestion is one question as the agent's hook posted it, the words the question match compares: its text, its
// options' labels in order and whether several may be chosen; and NoOwn, it allows no own answer (OpenCode's custom
// answers off): its dialog draws its options alone, with no free row after them.
type AskedQuestion struct {
	Question string
	Labels   []string
	Multi    bool
	NoOwn    bool
}

// QuestionShown is the index of the asked question the read shows: len(asked) for the dialog's last step (Review), the
// question its step numbers when the frame numbers one and shows it, else the one question it shows (showsQuestion, the
// one match); -1 for none, two questions it cannot tell apart, or nothing asked (no record places even the last step).
func QuestionShown(seen ScreenQuestion, asked []AskedQuestion) int {
	if len(asked) == 0 {
		return -1
	}
	if seen.Review {
		return len(asked)
	}
	if seen.Step > 0 {
		if j := seen.Step - 1; j < len(asked) && showsQuestion(seen, asked[j]) {
			return j
		}
		return -1
	}
	found := -1
	for j, a := range asked {
		if showsQuestion(seen, a) {
			if found >= 0 {
				return -1
			}
			found = j
		}
	}
	return found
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

// showsQuestion is the one question match (the proof places a read by it, through QuestionShown): the read shows a's
// words (its title a non-empty prefix of a's text, a narrow pane's cut and a trailing `…` aside, and the same Multi)
// and a's options in order (numbered from 1, each shown label a non-empty prefix of its asked label); then:
//   - a question with an own answer: one more row, the free row (the read's Free);
//   - one that allows none (NoOwn): no more rows and no box open. The reader, which cannot tell the two apart on the
//     screen, reads the last option as the free row holding its label as text (OpenCode).
func showsQuestion(seen ScreenQuestion, a AskedQuestion) bool {
	n := len(a.Labels)
	if seen.Multi != a.Multi || !shownPrefix(seen.Title, a.Question) {
		return false
	}
	if a.NoOwn {
		if len(seen.Rows) != n || seen.Open || (seen.Free != 0 && seen.Free != n) {
			return false
		}
	} else if len(seen.Rows) != n+1 || seen.Free != n+1 {
		return false
	}
	for i, r := range seen.Rows {
		if r.Digit != i+1 || (i < n && !shownPrefix(r.Label, a.Labels[i])) {
			return false
		}
	}
	return true
}

// shownPrefix: shown, as a screen draws it (its spaces collapsed, a trailing `…` aside), is a non-empty prefix of asked
// with its spaces collapsed.
func shownPrefix(shown, asked string) bool {
	s := strings.TrimSpace(strings.TrimSuffix(strings.Join(strings.Fields(shown), " "), "…"))
	return s != "" && strings.HasPrefix(strings.Join(strings.Fields(asked), " "), s)
}

// ChoiceLine is one numbered row of a question dialog as drawn (ParseChoice): Col, the rune column of its number (the
// choices' indent: a description that starts with `2. ` sits deeper); its number; its label, a tick box aside; Boxed,
// it has a tick box (`[ ]`, `[✔]`, `[✓]`, `[x]`).
type ChoiceLine struct {
	Col, Digit int
	Label      string
	Boxed      bool
}

// ParseChoice is the numbered row r of a question dialog (`❯ 1. Red`, `  2. [✔] Apple`, `> 4. Write-in...`), mark the
// kind's cursor mark ("": it draws none in text), which is skipped; ok false for a row that is not `N. <label>`.
func ParseChoice(r, mark string) (ChoiceLine, bool) {
	var c ChoiceLine
	rest := strings.TrimLeft(r, " ")
	if mark != "" && strings.HasPrefix(rest, mark) {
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
	for _, box := range []string{"[ ]", "[✔]", "[✓]", "[x]", "[X]"} {
		if after, ok := strings.CutPrefix(c.Label, box); ok && (after == "" || after[0] == ' ') {
			c.Boxed, c.Label = true, strings.TrimSpace(after)
			break
		}
	}
	return c, c.Label != "" || c.Boxed
}
