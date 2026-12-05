package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the hint row and the dialog's
// title and choices above it, each choice with its description row.
const dialogRows = 14

// Dialog is the type of the OpenCode dialog at the bottom of a screen's rows, read inside its `┃` gutter (rows with the
// gutter alone are blank), from its last row (one of the last two that are not blank: on hc the gutter's last row
// carries the project's path at its right) and one row above it, as OpenCode 2.2.0 draws them
// (docs/research/console-probes-dialogs.md, web/src/lib/testdata/dialogs/opencode-*):
//   - permission (opencode-herdr-permission.txt): the one row `Allow once   Always allow   Reject …` and its title
//     `△ Permission required`;
//   - question (opencode-herdr-question.txt): the hint `↑↓ select  enter submit  esc dismiss` and the free-text choice
//     `4. Type your own answer`.
//
// OpenCode has no trust dialog. ok false for any other bottom: the input box and its status row, the home screen.
func Dialog(rows []string) (string, bool) {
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
			return agents.DialogPermission, true
		case strings.HasPrefix(last, "↑↓ select") && strings.Contains(last, "enter submit") &&
			hasSuffixRow(above, ". Type your own answer"):
			return agents.DialogQuestion, true
		}
	}
	return "", false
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
