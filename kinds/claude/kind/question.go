package kind

import (
	"strings"

	"obor/internal/agents"
)

// Question is Claude's question dialog (AskUserQuestion) on a screen's rows, read whole
// (tests/conformance/testdata/question/claude-*, web/src/lib/testdata/dialogs/claude-*-question.txt,
// web/src/lib/testdata/questions): from its bottom (the last row that is not blank, the session's named rule aside) up
// to its tab row (`←  ☐ Colour  ☒ Fruits  ✔ Submit  →`; a single question's ` ☐ Colour`), whose marks are its Tabs (`☐`
// a question, `☒` one answered: Answered; `✔` the review tab), each with its label; its question tabs count Steps.
// Each numbered row keeps its screen row (QuestionRow.Row). The bottom is one of:
//   - the question's hint (questionHint; on a narrow pane it wraps onto one more row, `cancel` on an 80-column Rex once
//     the hint names `ctrl+g to edit in Vim`): the title rows under the tab row (a `│` gutter aside), then the numbered
//     rows at the first one's indent down to the rule over `N+1. Chat about this`; the free row is the last of them when
//     that chat row follows (that row is the dialog's exit: Exits; else the row labelled `Type something.`, or `[ ]
//     Type something` in a multi-select), its text Typed unless it is the placeholder; a multi-select's rows carry tick
//     boxes (`[ ]`, `[✔]`), and the unnumbered row that leaves it (`Submit` on the last question, `Next` before it)
//     may hold the cursor `❯` (AtSubmit; live QST-claude-actnext); a single choice answered before
//     draws its chosen row with a trailing `✔` (`❯ 2. Green ✔`, back on it: live QST-claude-uptext): that row Ticked,
//     its label without the mark;
//   - the review tab: `Review your answers` and its last rows `1. Submit answers` and `2. Cancel` (Review).
//
// ok false for any other bottom, and for a question with no free row.
func Question(rows []string) (agents.ScreenQuestion, bool) {
	end := lastFilled(rows, len(rows))
	if end >= 0 && namedRule(rows[end]) {
		end = lastFilled(rows, end)
	}
	if end < 1 {
		return agents.ScreenQuestion{}, false
	}
	tab := -1
	for i := end - 1; i >= 0; i-- {
		if tabRow(rows[i]) {
			tab = i
			break
		}
	}
	if tab < 0 {
		return agents.ScreenQuestion{}, false
	}
	q := agents.ScreenQuestion{Tabs: tabs(rows[tab])}
	for _, t := range q.Tabs {
		if !t.Review {
			q.Steps++
		}
		q.Answered = q.Answered || t.Answered
	}
	if !questionHint(strings.TrimSpace(rows[end])) && end-1 > tab && questionHint(strings.TrimSpace(rows[end-1])) {
		end-- // the hint wrapped onto one more row
	}
	if !questionHint(strings.TrimSpace(rows[end])) {
		return review(q, rows[:end+1], tab+1)
	}
	body := rows[tab+1 : end]
	cut := len(body)
	for i, r := range body {
		if rule(r) {
			cut = i
			break
		}
	}
	var title []string
	col := -1
	for j, r := range body[:cut] {
		t := strings.TrimSpace(r)
		c, ok := agents.ParseChoice(r, "❯")
		switch {
		case t == "":
		case ok && (col < 0 || c.Col == col):
			col = c.Col
			if label, chosen := strings.CutSuffix(c.Label, " ✔"); chosen && !c.Boxed {
				c.Label, c.Ticked = strings.TrimSpace(label), true // an answered single choice's chosen row
			}
			q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label, Ticked: c.Ticked, Row: tab + 1 + j})
			q.Multi = q.Multi || c.Boxed
			if c.Cursor {
				q.Cursor = c.Digit
			}
		case col < 0:
			title = append(title, strings.TrimSpace(strings.TrimPrefix(t, "│")))
		case strings.HasPrefix(t, "❯") && leaveRow(strings.TrimSpace(strings.TrimPrefix(t, "❯"))):
			q.AtSubmit = true
		}
	}
	if len(q.Rows) == 0 {
		return agents.ScreenQuestion{}, false
	}
	q.Title = strings.Join(title, " ")
	last := q.Rows[len(q.Rows)-1]
	if chat, ok := chatAfter(rows, tab+1+cut, end, last.Digit); ok {
		q.Free, q.Exits = last.Digit, []agents.QuestionRow{chat}
		if !freePlaceholder(last.Label) {
			q.Typed = last.Label
		}
	} else {
		for _, r := range q.Rows {
			if freePlaceholder(r.Label) {
				q.Free = r.Digit
			}
		}
	}
	if q.Free == 0 {
		return agents.ScreenQuestion{}, false
	}
	return q, true
}

// leaveRow is the label of the unnumbered row under a multi-select's choices that leaves it: `Submit` on the last
// question, `Next` before it.
func leaveRow(label string) bool { return label == "Submit" || label == "Next" }

// freePlaceholder is the free row's label while it holds no text: `Type something.` in a single choice, `Type
// something` (its box aside) in a multi-select.
func freePlaceholder(label string) bool { return label == placeholder || label == "Type something" }

// chatAfter is the exit row `N. Chat about this` (its screen row aside) when rows[from:end] are the rule under the
// choices and that choice numbered after the last choice's digit; ok false otherwise.
func chatAfter(rows []string, from, end, last int) (agents.QuestionRow, bool) {
	if end-from < 2 || !rule(rows[from]) {
		return agents.QuestionRow{}, false
	}
	for i := from + 1; i < end; i++ {
		if strings.TrimSpace(rows[i]) != "" {
			c, ok := agents.ParseChoice(rows[i], "❯")
			if !ok || c.Label != "Chat about this" || c.Digit != last+1 {
				return agents.QuestionRow{}, false
			}
			return agents.QuestionRow{Digit: c.Digit, Label: c.Label, Row: i}, true
		}
	}
	return agents.QuestionRow{}, false
}

// review is the review tab read from rows[from:] (the tab row's next rows to the bottom): `Review your answers` among
// them and its last two filled rows the choices `1. Submit answers` and `2. Cancel`; ok false for any other rows.
func review(q agents.ScreenQuestion, rows []string, from int) (agents.ScreenQuestion, bool) {
	var filled []int
	for i := from; i < len(rows); i++ {
		if strings.TrimSpace(rows[i]) != "" {
			filled = append(filled, i)
		}
	}
	n := len(filled)
	if n < 3 || !anyRow(rows[from:], func(r string) bool { return strings.TrimSpace(r) == "Review your answers" }) {
		return agents.ScreenQuestion{}, false
	}
	submit, ok1 := agents.ParseChoice(rows[filled[n-2]], "❯")
	cancel, ok2 := agents.ParseChoice(rows[filled[n-1]], "❯")
	if !ok1 || !ok2 || submit.Digit != 1 || cancel.Digit != 2 || submit.Label != "Submit answers" || cancel.Label != "Cancel" {
		return agents.ScreenQuestion{}, false
	}
	q.Review, q.Title = true, "Review your answers"
	for k, c := range []agents.ChoiceLine{submit, cancel} {
		q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label, Row: filled[n-2+k]})
		if c.Cursor {
			q.Cursor = c.Digit
		}
	}
	return q, true
}

// tabRow is the question dialog's tab row: `←  ☐ Colour  ☒ Fruits  ✔ Submit  →`, or a single question's ` ☐ Colour`.
func tabRow(r string) bool {
	t := strings.TrimSpace(r)
	return (strings.HasPrefix(t, "←") || strings.HasPrefix(t, "☐ ") || strings.HasPrefix(t, "☒ ")) &&
		strings.ContainsAny(t, "☐☒")
}

// tabs are the tabs of the tab row r: each mark (`☐` a question, `☒` an answered one, both Marked; `✔` the review tab) and the
// label after it up to the next mark, the row's arrows aside.
func tabs(r string) []agents.QuestionTab {
	var out []agents.QuestionTab
	var label strings.Builder
	end := func() {
		if len(out) > 0 {
			out[len(out)-1].Label = strings.TrimSpace(label.String())
		}
		label.Reset()
	}
	for _, c := range r {
		switch c {
		case '☐', '☒', '✔':
			end()
			out = append(out, agents.QuestionTab{Answered: c == '☒', Marked: c != '✔', Review: c == '✔'})
		case '←', '→':
		default:
			label.WriteRune(c)
		}
	}
	end()
	return out
}

// lastFilled is the index of the last row before end that is not blank; -1 for none.
func lastFilled(rows []string, end int) int {
	for i := end - 1; i >= 0; i-- {
		if strings.TrimSpace(rows[i]) != "" {
			return i
		}
	}
	return -1
}
