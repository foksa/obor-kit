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
// Any other question frame read whole from its tab row (questionFrame: a multi-select tab, a question taller than these
// rows) is a question too. ok false for any other bottom: the input box (its status rows), a question with no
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
	return questionFrame(rows)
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

// questionFrame is Claude's question dialog (AskUserQuestion) on a screen's rows, read whole as a dialog
// (tests/conformance/testdata/question/claude-*, web/src/lib/testdata/questions): from its bottom (the last row that is
// not blank, the session's named rule aside) up to its tab row (`←  ☐ Colour  ☒ Fruits  ✔ Submit  →`; a single
// question's ` ☐ Colour`). The bottom is one of:
//   - the question's hint (questionHint; on a narrow pane it wraps onto one more row, `cancel` on an 80-column Rex once
//     the hint names `ctrl+g to edit in Vim`): the numbered rows under the tab row at the first one's indent (a `│`
//     gutter's title rows aside) down to the rule over `N+1. Chat about this`; the free row is the last of them when
//     that chat row follows (else the row labelled `Type something.`, or `[ ] Type something` in a multi-select),
//     typed unless its text is the placeholder; a single choice answered before draws its chosen row with a trailing
//     `✔` (`❯ 2. Green ✔`): its label without the mark. A single choice gives its free row, typed or not; a
//     multi-select (its rows carry tick boxes, `[ ]`, `[✔]`) gives none to a typed answer (text with Enter there is
//     not one answer);
//   - the review tab: `Review your answers` and its last rows `1. Submit answers` and `2. Cancel`: a question with no
//     free row.
//
// ok false for any other bottom, and for a question with no free row.
func questionFrame(rows []string) (agents.ScreenDialog, bool) {
	end := lastFilled(rows, len(rows))
	if end >= 0 && namedRule(rows[end]) {
		end = lastFilled(rows, end)
	}
	if end < 1 {
		return agents.ScreenDialog{}, false
	}
	tab := -1
	for i := end - 1; i >= 0; i-- {
		if tabRow(rows[i]) {
			tab = i
			break
		}
	}
	if tab < 0 {
		return agents.ScreenDialog{}, false
	}
	if !questionHint(strings.TrimSpace(rows[end])) && end-1 > tab && questionHint(strings.TrimSpace(rows[end-1])) {
		end-- // the hint wrapped onto one more row
	}
	if !questionHint(strings.TrimSpace(rows[end])) {
		if !reviewFrame(rows[:end+1], tab+1) {
			return agents.ScreenDialog{}, false
		}
		return agents.ScreenDialog{Type: agents.DialogQuestion}, true
	}
	body := rows[tab+1 : end]
	cut := len(body)
	for i, r := range body {
		if rule(r) {
			cut = i
			break
		}
	}
	var choices []agents.ChoiceLine
	multi := false
	col := -1
	for _, r := range body[:cut] {
		c, ok := agents.ParseChoice(r, "❯")
		if strings.TrimSpace(r) == "" || !ok || (col >= 0 && c.Col != col) {
			continue
		}
		col = c.Col
		if label, chosen := strings.CutSuffix(c.Label, " ✔"); chosen && !c.Boxed {
			c.Label = strings.TrimSpace(label) // an answered single choice's chosen row
		}
		choices = append(choices, c)
		multi = multi || c.Boxed
	}
	if len(choices) == 0 {
		return agents.ScreenDialog{}, false
	}
	free, typed := 0, false
	last := choices[len(choices)-1]
	if chatAfter(rows, tab+1+cut, end, last.Digit) {
		free, typed = last.Digit, !freePlaceholder(last.Label)
	} else {
		for _, c := range choices {
			if freePlaceholder(c.Label) {
				free = c.Digit
			}
		}
	}
	switch {
	case free == 0:
		return agents.ScreenDialog{}, false
	case multi:
		return agents.ScreenDialog{Type: agents.DialogQuestion}, true
	}
	return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free, Typed: typed}, true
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

// reviewFrame: rows[from:] (the tab row's next rows to the bottom) are the review tab: `Review your answers` among them
// and its last two filled rows the choices `1. Submit answers` and `2. Cancel`.
func reviewFrame(rows []string, from int) bool {
	var filled []int
	for i := from; i < len(rows); i++ {
		if strings.TrimSpace(rows[i]) != "" {
			filled = append(filled, i)
		}
	}
	n := len(filled)
	if n < 3 || !anyRow(rows[from:], func(r string) bool { return strings.TrimSpace(r) == "Review your answers" }) {
		return false
	}
	submit, ok1 := agents.ParseChoice(rows[filled[n-2]], "❯")
	cancel, ok2 := agents.ParseChoice(rows[filled[n-1]], "❯")
	return ok1 && ok2 && submit.Digit == 1 && cancel.Digit == 2 && submit.Label == "Submit answers" && cancel.Label == "Cancel"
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
