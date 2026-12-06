package kind

import (
	"strings"

	"obor/internal/agents"
)

// ownPlaceholder is the free row's label while it holds no text.
const ownPlaceholder = "Type your own answer"

// Question is OpenCode's question dialog on a screen's rows, read whole inside its `┃` gutter
// (tests/conformance/testdata/question/opencode-*, web/src/lib/testdata/dialogs/opencode-*-question.txt): from its hint
// (one of the last two rows that are not blank: on hc the gutter's last row carries the project's path) up to its
// `Questions` row. The hint is a single question's `↑↓ select  enter submit  esc dismiss`, or with several questions
// `⇆ tab` and then `↑↓ select  enter confirm` (a single choice), `↑↓ select  enter toggle` (a multi-select), `enter
// done  esc close` (the free row's text box open, Open: every hint that ends `esc close`; a single question's box hint
// is `enter submit  esc close`, a single choice's among several `⇆ tab  enter confirm  esc close`) or
// `enter submit` alone (the Submit page: Review, no rows). Under
// `Questions` sits the tab row when there are several (its current tab drawn in colour alone: Step stays unknown), then
// the title rows, then the numbered rows at the first one's indent (descriptions sit deeper), tick boxes `[ ]`/`[✓]` on
// a multi-select. The free row is the last numbered row (OpenCode adds it last; a question that allows no own answer
// has its last option there, and the agree rule's count tells that read apart), Typed its text unless it is the
// placeholder `Type your own answer`. OpenCode draws its cursor in colour alone: Cursor stays 0.
//
// ok false for any other bottom, and for a question frame with no numbered row.
func Question(rows []string) (agents.ScreenQuestion, bool) {
	inner := make([]string, len(rows))
	for i, r := range rows {
		inner[i] = strings.TrimRight(strings.TrimPrefix(strings.TrimLeft(r, " "), "┃"), " ")
	}
	hint := -1
	for i, seen := len(inner)-1, 0; i >= 0 && seen < 2; i-- {
		if t := strings.TrimSpace(inner[i]); t != "" {
			seen++
			if questionHint(t) {
				hint = i
				break
			}
		}
	}
	top := -1
	for i := hint - 1; i >= 0; i-- {
		if strings.TrimSpace(inner[i]) == "Questions" {
			top = i
			break
		}
	}
	if hint < 0 || top < 0 {
		return agents.ScreenQuestion{}, false
	}
	h := strings.TrimSpace(inner[hint])
	tabbed := strings.HasPrefix(h, "⇆ tab")
	h = strings.TrimSpace(strings.TrimPrefix(h, "⇆ tab"))
	q := agents.ScreenQuestion{Open: strings.HasSuffix(h, "esc close")}
	var title []string
	col, tabSeen := -1, !tabbed
	for _, r := range inner[top+1 : hint] {
		t := strings.TrimSpace(r)
		c, ok := agents.ParseChoice(r, "")
		switch {
		case t == "":
		case !tabSeen:
			tabSeen = true
		case ok && (col < 0 || c.Col == col):
			col = c.Col
			q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label, Ticked: c.Ticked})
			q.Multi = q.Multi || c.Boxed
		case col < 0:
			title = append(title, t)
		}
	}
	if len(q.Rows) == 0 {
		if tabbed && strings.HasPrefix(h, "enter submit") {
			return agents.ScreenQuestion{Review: true}, true
		}
		return agents.ScreenQuestion{}, false
	}
	q.Title = strings.Join(title, " ")
	last := q.Rows[len(q.Rows)-1]
	q.Free = last.Digit
	if last.Label != ownPlaceholder {
		q.Typed = last.Label
	}
	return q, true
}

// questionHint is the question dialog's hint row, `⇆ tab` aside: `↑↓ select …`, `enter done …`, `enter submit …` or
// `enter confirm …` (a single choice's own-answer box among several), each with its `esc` key.
func questionHint(t string) bool {
	t = strings.TrimSpace(strings.TrimPrefix(t, "⇆ tab"))
	return (strings.HasPrefix(t, "↑↓ select") || strings.HasPrefix(t, "enter done") || strings.HasPrefix(t, "enter submit") ||
		strings.HasPrefix(t, "enter confirm")) &&
		strings.Contains(t, "esc ")
}
