package kind

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"obor/internal/agents"
)

// statusRows are the rows pi draws below its input box: the cwd (and branch) row and the token, cost and model row.
const statusRows = 2

// Chrome is pi's input area on a screen's rows, found from the bottom up: the last two full-width `─` rules, the two
// status rows after the bottom one and the input rows between them (a draft's rows included: the box grows upward, the
// bottom rule and the status rows stay put). While working, pi writes its spinner into the top
// rule (`── ⠦ Working ──`), which still counts as a rule. From is the top rule, To the screen's end; Draft the rows
// between the rules, joined by newlines, with trailing space trimmed ("" an empty box). A shell, or a screen whose last
// two rules are not pi's box, finds none: ok false.
func Chrome(rows []string) (agents.Chrome, bool) {
	end := len(rows)
	for end > 0 && blank(rows[end-1]) {
		end--
	}
	bottom := -1
	for i := end - 1; i >= 0; i-- {
		if rule(rows[i]) {
			bottom = i
			break
		}
	}
	if bottom < 2 || end-1-bottom != statusRows {
		return agents.Chrome{}, false
	}
	for _, r := range rows[bottom+1 : end] {
		if blank(r) {
			return agents.Chrome{}, false
		}
	}
	top := -1
	for i := bottom - 1; i >= 0; i-- {
		if rule(rows[i]) {
			top = i
			break
		}
	}
	if top < 0 || bottom-top < 2 || width(rows[top]) != width(rows[bottom]) {
		return agents.Chrome{}, false
	}
	draft := make([]string, 0, bottom-top-1)
	for _, r := range rows[top+1 : bottom] {
		draft = append(draft, strings.TrimRightFunc(r, unicode.IsSpace))
	}
	return agents.Chrome{From: top, To: len(rows), Draft: strings.TrimRight(strings.Join(draft, "\n"), "\n")}, true
}

// rule is a row of `─` alone from its first column (trailing space aside), or its top form with pi's working label
// between the dashes (`── ⠦ Working ──`): the row starts `── `, ends with a dash, and the text between its leading and
// trailing dashes carries no dash.
func rule(r string) bool {
	r = strings.TrimRightFunc(r, unicode.IsSpace)
	if r == "" || !strings.HasPrefix(r, "─") || !strings.HasSuffix(r, "─") {
		return false
	}
	middle := strings.Trim(r, "─")
	return middle == "" || strings.HasPrefix(r, "── ") && !strings.Contains(middle, "─") && strings.TrimSpace(middle) != ""
}

// blank is a row of space alone.
func blank(r string) bool { return strings.TrimSpace(r) == "" }

// width is r's length in runes, trailing space aside.
func width(r string) int { return utf8.RuneCountInString(strings.TrimRightFunc(r, unicode.IsSpace)) }
