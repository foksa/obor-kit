package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the hint row and the dialog's
// title and choices above it, each choice with its description row.
const dialogRows = 14

// Dialog is the OpenCode dialog at the bottom of a screen's rows, read inside its `┃` gutter (rows with the
// gutter alone are blank), from its last row (one of the last two that are not blank: on hc the gutter's last row
// carries the project's path at its right) and one row above it, as OpenCode 2.2.0 draws them
// (docs/research/console-probes-dialogs.md, web/src/lib/testdata/dialogs/opencode-*):
//   - permission (opencode-herdr-permission.txt): the one row `Allow once   Always allow   Reject …` and its title
//     `△ Permission required`;
//   - question (opencode-herdr-question.txt): the hint `↑↓ select  enter submit  esc dismiss` and the free-text choice
//     `4. Type your own answer`, whose digit it gives (agents.FreeChoice).
//
// Any other question frame read whole (questionFrame: several questions, a multi-select, the free row's open box, the
// Submit page) is a question too. OpenCode has no trust dialog. ok false for any other bottom: the
// input box and its status row, the home screen.
func Dialog(rows []string) (agents.ScreenDialog, bool) {
	inner := make([]string, len(rows))
	for i, r := range rows {
		inner[i] = strings.TrimPrefix(strings.TrimSpace(r), "┃")
	}
	bottom := agents.BottomRows(inner, dialogRows)
	for h := len(bottom) - 1; h >= 1 && h >= len(bottom)-2; h-- {
		last, above := bottom[h], bottom[:h]
		switch {
		case strings.HasPrefix(last, "Allow once") && strings.Contains(last, "Reject") &&
			hasRow(above, "△ Permission required"):
			return agents.ScreenDialog{Type: agents.DialogPermission}, true
		case strings.HasPrefix(last, "↑↓ select") && strings.Contains(last, "enter submit") &&
			hasSuffixRow(above, ". Type your own answer"):
			return agents.ScreenDialog{Type: agents.DialogQuestion, Free: agents.FreeChoice(above)}, true
		}
	}
	return questionFrame(rows)
}

// ownPlaceholder is the free row's label while it holds no text.
const ownPlaceholder = "Type your own answer"

// questionFrame is OpenCode's question dialog on a screen's rows, read whole as a dialog inside its `┃` gutter
// (tests/conformance/testdata/question/opencode-*, web/src/lib/testdata/dialogs/opencode-*-question.txt): from its hint
// (one of the last two rows that are not blank: on hc the gutter's last row carries the project's path) up to its
// `Questions` row. The hint is a single question's `↑↓ select  enter submit  esc dismiss`, or with several questions
// `⇆ tab` and then `↑↓ select  enter confirm` (a single choice), `↑↓ select  enter toggle` (a multi-select), `enter
// done  esc close` (the free row's text box open: every hint that ends `esc close`; a single question's box hint is
// `enter submit  esc close`, a single choice's among several `⇆ tab  enter confirm  esc close`) or `enter submit` alone
// (the Submit page, no rows). Under `Questions` sits the tab row when there are several, then the title rows, then the
// numbered rows at the first one's indent (descriptions sit deeper), tick boxes `[ ]`/`[✓]` on a multi-select. The
// free row is the last numbered row (OpenCode adds it last). On a single choice with its box closed it gives the free
// row while that shows its placeholder `Type your own answer`; a multi-select, an open box, typed text and the Submit
// page give none to a typed answer (text with Enter there is not one answer).
//
// ok false for any other bottom, and for a question frame with no numbered row.
func questionFrame(rows []string) (agents.ScreenDialog, bool) {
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
		return agents.ScreenDialog{}, false
	}
	h := strings.TrimSpace(inner[hint])
	tabbed := strings.HasPrefix(h, "⇆ tab")
	h = strings.TrimSpace(strings.TrimPrefix(h, "⇆ tab"))
	open := strings.HasSuffix(h, "esc close")
	var choices []agents.ChoiceLine
	multi := false
	col, tabSeen := -1, !tabbed
	for _, r := range inner[top+1 : hint] {
		c, ok := agents.ParseChoice(r, "")
		switch {
		case strings.TrimSpace(r) == "":
		case !tabSeen:
			tabSeen = true
		case ok && (col < 0 || c.Col == col):
			col = c.Col
			choices = append(choices, c)
			multi = multi || c.Boxed
		}
	}
	question := agents.ScreenDialog{Type: agents.DialogQuestion}
	if len(choices) == 0 {
		if tabbed && strings.HasPrefix(h, "enter submit") {
			return question, true // the Submit page
		}
		return agents.ScreenDialog{}, false
	}
	last := choices[len(choices)-1]
	if multi || open || last.Label != ownPlaceholder {
		return question, true
	}
	question.Free = last.Digit
	return question, true
}

// questionHint is the question dialog's hint row, `⇆ tab` aside: `↑↓ select …`, `enter done …`, `enter submit …` or
// `enter confirm …` (a single choice's own-answer box among several), each with its `esc` key.
func questionHint(t string) bool {
	t = strings.TrimSpace(strings.TrimPrefix(t, "⇆ tab"))
	return (strings.HasPrefix(t, "↑↓ select") || strings.HasPrefix(t, "enter done") || strings.HasPrefix(t, "enter submit") ||
		strings.HasPrefix(t, "enter confirm")) &&
		strings.Contains(t, "esc ")
}

// hasRow: some row of rows is row.
func hasRow(rows []string, row string) bool {
	for _, r := range rows {
		if r == row {
			return true
		}
	}
	return false
}

// hasSuffixRow: some row of rows ends in suffix.
func hasSuffixRow(rows []string, suffix string) bool {
	for _, r := range rows {
		if strings.HasSuffix(r, suffix) {
			return true
		}
	}
	return false
}
