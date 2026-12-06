package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the hint row and the dialog's
// title and choices above it (a permission's choices may wrap).
const dialogRows = 14

// Dialog is the type of the Claude dialog at the bottom of a screen's rows, from its hint row (the last row that is not
// blank, the session's named rule at the screen's bottom aside: Claude draws it after the hint) and one row of the
// dialog above it (docs/research/console-probes-dialogs.md, web/src/lib/testdata/dialogs/claude-*,
// kinds/claude/kind/testdata/screens):
//   - question (AskUserQuestion, claude-herdr-question.txt): the hint `Enter to select · ↑/↓ to navigate · Esc to
//     cancel`, or `Enter to select · Tab/Arrow keys to navigate · Esc to cancel` (with `ctrl+g to edit in Vim` while
//     the free choice holds text), and the free-text choice (freeChoice); the last tab of a several-question dialog
//     (claude-question-last.txt) has no hint: its choices `1. Submit answers` and `2. Cancel` are its last rows;
//   - permission (claude-herdr-permission.txt): the hint `Esc to cancel · Tab to amend · …` and its title `Do you want
//     to proceed?` (a file tool's `Do you want to make this edit to …?`);
//   - trust (claude-herdr-trust.txt): the hint `Enter to confirm · Esc to cancel` and the choice `Yes, I trust this
//     folder`.
//
// ok false for any other bottom: the input box (its status rows), a question with no free-text choice, a shell.
func Dialog(rows []string) (string, bool) {
	bottom := agents.BottomRows(rows, dialogRows+1)
	if n := len(bottom); n > 0 && namedRule(bottom[n-1]) {
		bottom = bottom[:n-1]
	}
	if len(bottom) > dialogRows {
		bottom = bottom[len(bottom)-dialogRows:]
	}
	if len(bottom) < 2 {
		return "", false
	}
	hint, above := bottom[len(bottom)-1], bottom[:len(bottom)-1]
	switch {
	case questionHint(hint) && (anyRow(above, typeSomething) || freeChoice(above)):
		return agents.DialogQuestion, true
	case reviewTab(bottom):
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

// questionHint is the question's hint row, in either wording of its navigation.
func questionHint(r string) bool {
	return strings.HasPrefix(r, "Enter to select · ↑/↓ to navigate") ||
		strings.HasPrefix(r, "Enter to select · Tab/Arrow keys to navigate")
}

// typeSomething is the question's numbered free-text choice (`4. Type something.`), its selection mark aside.
func typeSomething(r string) bool {
	_, text, ok := numbered(r)
	return ok && text == "Type something."
}

// freeChoice is the question's free-text choice found by its place, for the row that holds typed text instead of
// `Type something.` (`❯ 3. Keep them for now`): the numbered choice just above the rule that sits over `N+1. Chat about
// this`. rows are the dialog's rows with blank ones dropped.
func freeChoice(rows []string) bool {
	for i := 0; i+2 < len(rows); i++ {
		n, _, ok := numbered(rows[i])
		chat, text, chatOK := numbered(rows[i+2])
		if ok && rule(rows[i+1]) && chatOK && chat == n+1 && text == "Chat about this" {
			return true
		}
	}
	return false
}

// reviewTab is the last tab of a several-question dialog: its last two rows are the choices `1. Submit answers` and
// `2. Cancel`, the selection mark on either; it has no hint row.
func reviewTab(rows []string) bool {
	n := len(rows)
	one, submit, ok1 := numbered(rows[n-2])
	two, cancel, ok2 := numbered(rows[n-1])
	return ok1 && ok2 && one == 1 && two == 2 && submit == "Submit answers" && cancel == "Cancel"
}

// numbered is the number and the text of a numbered choice row (`❯ 3. Keep them`, `  4. Type something.`), its selection
// mark aside.
func numbered(r string) (int, string, bool) {
	r = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r), "❯"))
	i, n := 0, 0
	for i < len(r) && r[i] >= '0' && r[i] <= '9' && n < 1000 {
		n = n*10 + int(r[i]-'0')
		i++
	}
	if i == 0 || !strings.HasPrefix(r[i:], ". ") {
		return 0, "", false
	}
	return n, strings.TrimSpace(r[i+2:]), true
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
