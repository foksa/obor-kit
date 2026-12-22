package kind

import (
	"slices"
	"strconv"
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows above its hint a permission or trust dialog is read from: its title and its
// choices (a permission's choices may wrap).
const dialogRows = 14

// Dialog is the Claude dialog at the bottom of a screen's rows, from its hint (hintRow) and the dialog above it
// (web/src/lib/testdata/dialogs/claude-*, web/src/lib/testdata/questions,
// tests/conformance/testdata/question/claude-*):
//   - question (AskUserQuestion): its title row and choices (question);
//   - permission: its title `Do you want to proceed?` (a file tool's `Do you want to create …?`), the hint `tab to
//     amend · … · esc to cancel`;
//   - trust: the choice `Yes, I trust this folder` (in a git worktree `… this repository`), the hint `enter to confirm ·
//     esc to cancel`.
//
// ok false for any other bottom: the input box (its status rows), another menu, a shell. The question is read first: its
// text may start `Do you want to`.
func Dialog(rows []string) (agents.ScreenDialog, bool) {
	hint, top := hintRow(rows)
	if len(hint) == 0 {
		return agents.ScreenDialog{}, false
	}
	if d, ok := question(rows[:top], hint); ok {
		return d, true
	}
	above := agents.BottomRows(rows[:top], dialogRows)
	switch {
	case slices.ContainsFunc(above, func(r string) bool { return strings.HasPrefix(r, "Do you want to ") }):
		return agents.ScreenDialog{Type: agents.DialogPermission}, true
	case slices.Contains(hint, "enter to confirm") && slices.ContainsFunc(above, func(r string) bool {
		return strings.Contains(r, "Yes, I trust this ")
	}):
		return agents.ScreenDialog{Type: agents.DialogTrust}, true
	}
	return agents.ScreenDialog{}, false
}

// hintRow is the parts of a dialog's hint (`↑/↓ to navigate · enter to select · esc to cancel`) and the index of its
// first row: the screen's last row that is not blank, the session's named rule aside (Claude draws it after the hint).
// Claude drops parts of the hint on a narrow pane, then wraps it after a `·`; `esc to cancel` is always its last part. No
// parts for any other bottom row.
func hintRow(rows []string) ([]string, int) {
	end := lastFilled(rows, len(rows))
	if end >= 0 && namedRule(rows[end]) {
		end = lastFilled(rows, end)
	}
	if end < 0 {
		return nil, 0
	}
	hint, top := strings.TrimSpace(rows[end]), end
	for top > 0 && strings.HasSuffix(strings.TrimSpace(rows[top-1]), " ·") {
		top--
		hint = strings.TrimSpace(rows[top]) + " " + hint
	}
	parts := strings.Split(hint, " · ")
	if parts[len(parts)-1] != "esc to cancel" {
		return nil, 0
	}
	return parts, top
}

// placeholder is the free-text choice's label while it holds no text.
const placeholder = "Type something else"

// question is Claude's question dialog (AskUserQuestion) in rows, the screen's rows above its hint. The dialog starts
// under the last rule: its title row (titleRow), the question's text (behind a `│` gutter when it takes more than one
// row), then the numbered choices, each with its description under it. The free-text choice is always the last one, typed
// when its label is not the placeholder. None is given for a multi-select (its choices carry tick boxes: text with Enter
// there is not one answer) and for the last tab of a several-question dialog, whose choices are `1. Submit answers` and
// `2. Cancel`.
//
// A pane too short for the choices scrolls them: the first and the last one shown carry `↑` and `↓`, and a row
// `+1 more option` counts the hidden ones, so the free-text choice's digit is the number of all of them.
//
// A dialog taller than the rows read has no rule in them: it is a question when it shows the placeholder or its hint says
// the free-text choice is being edited.
func question(rows []string, hint []string) (agents.ScreenDialog, bool) {
	body, titled := rows, false
	for i := len(rows) - 1; i >= 0 && !titled; i-- {
		if !rule(rows[i]) {
			continue
		}
		body = rows[i+1:]
		title := nextFilled(body, 0)
		if title == len(body) || !titleRow(body[title]) {
			return agents.ScreenDialog{}, false
		}
		// The row under the title is the question's text, never a choice, whatever it starts with.
		body = body[min(nextFilled(body, title+1)+1, len(body)):]
		titled = true
	}
	var choices []agents.ChoiceLine
	hidden := 0
	for _, r := range body {
		hidden = max(hidden, moreOptions(r))
		c, ok := agents.ParseChoice(unscrolled(r), "❯")
		if !ok || len(choices) > 0 && c.Col != choices[0].Col { // a description may start with a number too
			continue
		}
		choices = append(choices, c)
	}
	if len(choices) == 0 {
		return agents.ScreenDialog{}, false
	}
	last := choices[len(choices)-1]
	if !titled && last.Label != placeholder && !slices.Contains(hint, "ctrl+g to edit in Vim") {
		return agents.ScreenDialog{}, false
	}
	d := agents.ScreenDialog{Type: agents.DialogQuestion}
	review := len(choices) == 2 && choices[0].Label == "Submit answers" && last.Label == "Cancel"
	if review || last.Boxed {
		return d, true
	}
	d.Free = last.Digit
	if titled {
		d.Free = len(choices) + hidden
	}
	d.Typed = d.Free == last.Digit && last.Label != placeholder
	return d, true
}

// titleRow is a question dialog's title: `Ask · Colour`, or a several-question dialog's tabs `Ask  Colour ✔   Fruits
// Submit`.
func titleRow(r string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(r), "Ask")
	return ok && (strings.HasPrefix(rest, " · ") || strings.HasPrefix(rest, "  "))
}

// unscrolled is a choice's row without its scroll mark (`  ↓ 3. Blue`), its columns kept.
func unscrolled(r string) string {
	t := strings.TrimLeft(r, " ")
	for _, mark := range []string{"↑ ", "↓ "} {
		if rest, ok := strings.CutPrefix(t, mark); ok {
			return r[:len(r)-len(t)] + "  " + rest
		}
	}
	return r
}

// moreOptions is the count of the row under scrolled choices (`+1 more option`, `+2 more options · Option 4 selected`);
// 0 for any other row.
func moreOptions(r string) int {
	count, rest, ok := strings.Cut(strings.TrimSpace(r), " ")
	digits, plus := strings.CutPrefix(count, "+")
	n, err := strconv.Atoi(digits)
	if !ok || !plus || err != nil || n < 0 || !strings.HasPrefix(rest, "more option") {
		return 0
	}
	return n
}

// nextFilled is the index of the first row from from on that is not blank; len(rows) for none.
func nextFilled(rows []string, from int) int {
	for i := from; i < len(rows); i++ {
		if strings.TrimSpace(rows[i]) != "" {
			return i
		}
	}
	return len(rows)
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
