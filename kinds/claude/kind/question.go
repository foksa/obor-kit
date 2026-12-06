package kind

import (
	"strings"

	"obor/internal/agents"
)

// Question is Claude's question dialog (AskUserQuestion) on a screen's rows, read whole
// (tests/conformance/testdata/question/claude-*, web/src/lib/testdata/dialogs/claude-*-question.txt,
// web/src/lib/testdata/questions): from its bottom (the last row that is not blank, the session's named rule aside) up
// to its tab row (`←  ☐ Colour  ☒ Fruits  ✔ Submit  →`; a single question's ` ☐ Colour`), whose `☐`/`☒` marks count its
// questions (Steps) and mark them answered (`☒`: Answered). The bottom is one of:
//   - the question's hint (questionHint; on a narrow pane it wraps onto one more row, `cancel` on an 80-column Rex once
//     the hint names `ctrl+g to edit in Vim`): the title rows under the tab row (a `│` gutter aside), then the numbered
//     rows at the first one's indent down to the rule over `N+1. Chat about this`; the free row is the last of them when
//     that chat row follows (else the row labelled `Type something.`, or `[ ] Type something` in a multi-select), its text
//     Typed unless it is the placeholder; a multi-select's rows carry tick boxes (`[ ]`, `[✔]`), and its `Submit` row
//     may hold the cursor `❯` (AtSubmit);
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
	var q agents.ScreenQuestion
	for _, r := range rows[tab] {
		if r == '☐' || r == '☒' {
			q.Steps++
		}
		q.Answered = q.Answered || r == '☒'
	}
	if !questionHint(strings.TrimSpace(rows[end])) && end-1 > tab && questionHint(strings.TrimSpace(rows[end-1])) {
		end-- // the hint wrapped onto one more row
	}
	if !questionHint(strings.TrimSpace(rows[end])) {
		return review(q, rows[tab+1:end+1])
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
			q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label, Ticked: c.Ticked})
			q.Multi = q.Multi || c.Boxed
			if c.Cursor {
				q.Cursor = c.Digit
			}
		case col < 0:
			title = append(title, strings.TrimSpace(strings.TrimPrefix(t, "│")))
		case strings.TrimSpace(strings.TrimPrefix(t, "❯")) == "Submit" && strings.HasPrefix(t, "❯"):
			q.AtSubmit = true
		}
	}
	if len(q.Rows) == 0 {
		return agents.ScreenQuestion{}, false
	}
	q.Title = strings.Join(title, " ")
	last := q.Rows[len(q.Rows)-1]
	if chatAfter(body[cut:], last.Digit) {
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

// chatAfter: rows (from the rule under the choices on) are that rule and the choice `N. Chat about this` numbered after
// the last choice's digit.
func chatAfter(rows []string, last int) bool {
	if len(rows) < 2 || !rule(rows[0]) {
		return false
	}
	for _, r := range rows[1:] {
		if strings.TrimSpace(r) != "" {
			c, ok := agents.ParseChoice(r, "❯")
			return ok && c.Label == "Chat about this" && c.Digit == last+1
		}
	}
	return false
}

// review is the review tab read from rows (the tab row's next rows to the bottom): `Review your answers` among them and
// its last two filled rows the choices `1. Submit answers` and `2. Cancel`; ok false for any other rows.
func review(q agents.ScreenQuestion, rows []string) (agents.ScreenQuestion, bool) {
	var filled []string
	for _, r := range rows {
		if strings.TrimSpace(r) != "" {
			filled = append(filled, r)
		}
	}
	n := len(filled)
	if n < 3 || !anyRow(filled, func(r string) bool { return strings.TrimSpace(r) == "Review your answers" }) {
		return agents.ScreenQuestion{}, false
	}
	submit, ok1 := agents.ParseChoice(filled[n-2], "❯")
	cancel, ok2 := agents.ParseChoice(filled[n-1], "❯")
	if !ok1 || !ok2 || submit.Digit != 1 || cancel.Digit != 2 || submit.Label != "Submit answers" || cancel.Label != "Cancel" {
		return agents.ScreenQuestion{}, false
	}
	q.Review, q.Title = true, "Review your answers"
	for _, c := range []agents.ChoiceLine{submit, cancel} {
		q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label})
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

// lastFilled is the index of the last row before end that is not blank; -1 for none.
func lastFilled(rows []string, end int) int {
	for i := end - 1; i >= 0; i-- {
		if strings.TrimSpace(rows[i]) != "" {
			return i
		}
	}
	return -1
}
