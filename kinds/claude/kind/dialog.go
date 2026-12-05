package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the hint row and the dialog's
// title and choices above it (a permission's choices may wrap).
const dialogRows = 14

// Dialog is the type of the Claude dialog at the bottom of a screen's rows, from its hint row (the last row that is not
// blank) and one row of the dialog above it, as Claude 2.1.337 draws them (docs/research/console-probes-dialogs.md,
// web/src/lib/testdata/dialogs/claude-*):
//   - question (AskUserQuestion, claude-herdr-question.txt): the hint `Enter to select · ↑/↓ to navigate · Esc to
//     cancel` and the free-text choice `4. Type something.`;
//   - permission (claude-herdr-permission.txt): the hint `Esc to cancel · Tab to amend · …` and its title `Do you want
//     to proceed?` (a file tool's `Do you want to make this edit to …?`);
//   - trust (claude-herdr-trust.txt): the hint `Enter to confirm · Esc to cancel` and the choice `Yes, I trust this
//     folder`.
//
// ok false for any other bottom: the input box (its status rows), a question with no free-text choice, a shell.
func Dialog(rows []string) (string, bool) {
	bottom := agents.BottomRows(rows, dialogRows)
	if len(bottom) < 2 {
		return "", false
	}
	hint, above := bottom[len(bottom)-1], bottom[:len(bottom)-1]
	switch {
	case strings.HasPrefix(hint, "Enter to select · ↑/↓ to navigate") && anyRow(above, typeSomething):
		return agents.DialogQuestion, true
	case strings.HasPrefix(hint, "Esc to cancel") && anyRow(above, func(r string) bool {
		return strings.HasPrefix(r, "Do you want to ")
	}):
		return agents.DialogPermission, true
	case strings.HasPrefix(hint, "Enter to confirm · Esc to cancel") && anyRow(above, func(r string) bool {
		return strings.HasSuffix(r, "Yes, I trust this folder")
	}):
		return agents.DialogTrust, true
	}
	return "", false
}

// typeSomething is the question's numbered free-text choice (`4. Type something.`), its selection mark aside.
func typeSomething(r string) bool {
	r = strings.TrimSpace(strings.TrimPrefix(r, "❯"))
	i := 0
	for i < len(r) && r[i] >= '0' && r[i] <= '9' {
		i++
	}
	return i > 0 && r[i:] == ". Type something."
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
