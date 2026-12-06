package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the hint row and the dialog's
// title and choices above it (a permission's choices may wrap).
const dialogRows = 14

// Dialog is the Claude dialog at the bottom of a screen's rows, from its hint row (the last row that is not blank, the
// session's named rule at the screen's bottom aside: Claude draws it after the hint) and one row of the dialog above it
// (docs/research/console-probes-dialogs.md, web/src/lib/testdata/dialogs/claude-*, web/src/lib/testdata/questions):
//   - question (AskUserQuestion, claude-herdr-question.txt): the hint `Enter to select · ↑/↓ to navigate · Esc to
//     cancel`, or `Enter to select · Tab/Arrow keys to navigate · Esc to cancel` (with `ctrl+g to edit in Vim` while
//     the free choice holds text), and the free-text choice (free), whose digit it gives, typed when the choice holds
//     text; the last tab of a several-question dialog (claude-question-last.txt) has no hint and no free-text choice:
//     its choices `1. Submit answers` and `2. Cancel` are its last rows;
//   - permission (claude-herdr-permission.txt): the hint `Esc to cancel · Tab to amend · …` and its title `Do you want
//     to proceed?` (a file tool's `Do you want to make this edit to …?`);
//   - trust (claude-herdr-trust.txt): the hint `Enter to confirm · Esc to cancel` and the choice `Yes, I trust this
//     folder`.
//
// Any other question frame its reader reads whole (Question: a multi-select tab, a question taller than these rows) is a
// question too (questionDialog). ok false for any other bottom: the input box (its status rows), a question with no
// free-text choice, a shell.
func Dialog(rows []string) (agents.ScreenDialog, bool) {
	bottom := agents.BottomRows(rows, dialogRows+1)
	if n := len(bottom); n > 0 && namedRule(bottom[n-1]) {
		bottom = bottom[:n-1]
	}
	if len(bottom) > dialogRows {
		bottom = bottom[len(bottom)-dialogRows:]
	}
	if len(bottom) < 2 {
		return agents.ScreenDialog{}, false
	}
	hint, above := bottom[len(bottom)-1], bottom[:len(bottom)-1]
	if questionHint(hint) {
		if n, typed := free(above); n > 0 {
			return agents.ScreenDialog{Type: agents.DialogQuestion, Free: n, Typed: typed}, true
		}
	}
	switch {
	case reviewTab(bottom):
		return agents.ScreenDialog{Type: agents.DialogQuestion}, true
	case strings.HasPrefix(hint, "Esc to cancel") && anyRow(above, func(r string) bool {
		return strings.HasPrefix(r, "Do you want to ")
	}):
		return agents.ScreenDialog{Type: agents.DialogPermission}, true
	case strings.HasPrefix(hint, "Enter to confirm · Esc to cancel") && anyRow(above, func(r string) bool {
		return strings.HasSuffix(r, "Yes, I trust this folder")
	}):
		return agents.ScreenDialog{Type: agents.DialogTrust}, true
	}
	if q, ok := Question(rows); ok {
		return questionDialog(q), true
	}
	return agents.ScreenDialog{}, false
}

// questionDialog is a question frame the reader reads (Question) as a dialog: its free row, typed or not, on a single
// choice; a multi-select and the review tab show none to a typed answer (text with Enter there is not one answer).
func questionDialog(q agents.ScreenQuestion) agents.ScreenDialog {
	if q.Multi || q.Review {
		return agents.ScreenDialog{Type: agents.DialogQuestion}
	}
	return agents.ScreenDialog{Type: agents.DialogQuestion, Free: q.Free, Typed: q.Typed != ""}
}

// questionHint is the question's hint row, in either wording of its navigation.
func questionHint(r string) bool {
	return strings.HasPrefix(r, "Enter to select · ↑/↓ to navigate") ||
		strings.HasPrefix(r, "Enter to select · Tab/Arrow keys to navigate")
}

// placeholder is the free-text choice's label while it holds no text.
const placeholder = "Type something."

// free is the digit of the question's free-text choice and whether it holds typed text, 0 for none: found by its place
// (the numbered choice just above the rule that sits over `N+1. Chat about this`), typed unless its text is the
// placeholder (`❯ 3. Keep them for now`), else by the placeholder alone (`4. Type something.`, a question drawn
// without the chat choice). rows are the dialog's rows with blank ones dropped.
func free(rows []string) (int, bool) {
	for i := 0; i+2 < len(rows); i++ {
		n, text, ok := numbered(rows[i])
		chat, chatText, chatOK := numbered(rows[i+2])
		if ok && rule(rows[i+1]) && chatOK && chat == n+1 && chatText == "Chat about this" {
			return n, text != placeholder
		}
	}
	for _, r := range rows {
		if n, text, ok := numbered(r); ok && text == placeholder {
			return n, false
		}
	}
	return 0, false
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
