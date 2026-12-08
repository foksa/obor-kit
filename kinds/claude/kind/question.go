package kind

import (
	"strings"

	"obor/internal/agents"
)

// Question is Claude's question dialog (AskUserQuestion) on a screen's rows, read whole
// (tests/conformance/testdata/question/claude-*, web/src/lib/testdata/dialogs/claude-*-question.txt,
// web/src/lib/testdata/questions): from its bottom (the last row that is not blank, the session's named rule aside) up
// to its tab row (`←  ☐ Colour  ☒ Fruits  ✔ Submit  →`; a single question's ` ☐ Colour`), whose question tabs (`☐` a
// question, `☒` one answered; `✔` is the review tab) count Steps. The bottom is one of:
//   - the question's hint (questionHint; on a narrow pane it wraps onto one more row, `cancel` on an 80-column Rex once
//     the hint names `ctrl+g to edit in Vim`): the title rows under the tab row (a `│` gutter aside), then the numbered
//     rows at the first one's indent down to the rule over `N+1. Chat about this`; the free row is the last of them when
//     that chat row follows (else the row labelled `Type something.`, or `[ ] Type something` in a multi-select), its
//     text Typed unless it is the placeholder; a multi-select's rows carry tick boxes (`[ ]`, `[✔]`); a single choice
//     answered before draws its chosen row with a trailing `✔` (`❯ 2. Green ✔`, back on it): its label without the
//     mark;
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
	q := agents.ScreenQuestion{Steps: strings.Count(rows[tab], "☐") + strings.Count(rows[tab], "☒")}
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
	for _, r := range body[:cut] {
		t := strings.TrimSpace(r)
		c, ok := agents.ParseChoice(r, "❯")
		switch {
		case t == "":
		case ok && (col < 0 || c.Col == col):
			col = c.Col
			if label, chosen := strings.CutSuffix(c.Label, " ✔"); chosen && !c.Boxed {
				c.Label = strings.TrimSpace(label) // an answered single choice's chosen row
			}
			q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label})
			q.Multi = q.Multi || c.Boxed
		case col < 0:
			title = append(title, strings.TrimSpace(strings.TrimPrefix(t, "│")))
		}
	}
	if len(q.Rows) == 0 {
		return agents.ScreenQuestion{}, false
	}
	q.Title = strings.Join(title, " ")
	last := q.Rows[len(q.Rows)-1]
	if chatAfter(rows, tab+1+cut, end, last.Digit) {
		q.Free = last.Digit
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

// freePlaceholder is the free row's label while it holds no text: `Type something.` in a single choice, `Type
// something` (its box aside) in a multi-select.
func freePlaceholder(label string) bool { return label == placeholder || label == "Type something" }

// chatAfter: rows[from:end] are the rule under the choices and then the exit row `N. Chat about this`, numbered after
// the last choice's digit.
func chatAfter(rows []string, from, end, last int) bool {
	if end-from < 2 || !rule(rows[from]) {
		return false
	}
	for i := from + 1; i < end; i++ {
		if strings.TrimSpace(rows[i]) != "" {
			c, ok := agents.ParseChoice(rows[i], "❯")
			return ok && c.Label == "Chat about this" && c.Digit == last+1
		}
	}
	return false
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
	q.Rows = []agents.QuestionRow{{Digit: submit.Digit, Label: submit.Label}, {Digit: cancel.Digit, Label: cancel.Label}}
	return q, true
}

// tabRow is the question dialog's tab row: `←  ☐ Colour  ☒ Fruits  ✔ Submit  →`, or a single question's ` ☐ Colour`.
func tabRow(r string) bool {
	t := strings.TrimSpace(r)
	return (strings.HasPrefix(t, "←") || strings.HasPrefix(t, "☐ ") || strings.HasPrefix(t, "☒ ")) &&
		strings.ContainsAny(t, "☐☒")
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
