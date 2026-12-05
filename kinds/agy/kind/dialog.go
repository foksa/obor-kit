package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the status row, the hint row and
// the dialog's title and choices above them.
const dialogRows = 14

// Dialog is the type of the agy dialog at the bottom of a screen's rows, from its hint row (one of the last two rows that
// are not blank: agy draws its `esc to cancel` and mode row below it, or the mode row alone) and one row of the dialog
// above it, as agy 1.5.25 draws them (docs/research/console-probes-dialogs.md, web/src/lib/testdata/dialogs/agy-*):
//   - permission (agy-herdr-permission.txt): the hint `↑/↓ Navigate · tab Amend · …` and the title `Run this command?`
//     or `Requesting permission for:`;
//   - question (agy-herdr-question.txt): the hint `↑/↓ Navigate · enter Select · esc Skip` and the title `Question 1/1:
//     …`;
//   - trust (agy-herdr-trust.txt): the hint `↑/↓ Navigate · enter Confirm` and the choice `Yes, I trust this folder`.
//
// ok false for any other bottom: the input box, a shell.
func Dialog(rows []string) (string, bool) {
	bottom := agents.BottomRows(rows, dialogRows)
	for h := len(bottom) - 1; h >= 1 && h >= len(bottom)-2; h-- {
		hint, above := bottom[h], bottom[:h]
		switch {
		case strings.HasPrefix(hint, "↑/↓ Navigate · tab Amend") && anyRow(above, func(r string) bool {
			return r == "Run this command?" || r == "Requesting permission for:"
		}):
			return agents.DialogPermission, true
		case strings.HasPrefix(hint, "↑/↓ Navigate · enter Select") && anyRow(above, func(r string) bool {
			return strings.HasPrefix(r, "Question ") && strings.Contains(r, ": ")
		}):
			return agents.DialogQuestion, true
		case hint == "↑/↓ Navigate · enter Confirm" && anyRow(above, func(r string) bool {
			return strings.HasSuffix(r, "Yes, I trust this folder")
		}):
			return agents.DialogTrust, true
		}
	}
	return "", false
}

// anyRow: some row of rows is one ok says.
func anyRow(rows []string, ok func(string) bool) bool {
	for _, r := range rows {
		if ok(r) {
			return true
		}
	}
	return false
}
