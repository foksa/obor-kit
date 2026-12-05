package kind

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"obor/internal/agents"
)

// statusRows are the rows Claude draws below its input box: the status line and the mode line.
const statusRows = 2

// Chrome is Claude's input area on a screen's rows, found from the bottom up: the box's closing `─` rule with no more
// than the status rows after it (trailing blank rows aside), the `❯` row and the rows of a draft that grew the box
// above it, and a `─` rule of the same width directly above the `❯` row. Both rules are full width: as wide as every
// row of the area. From is the top rule, To the screen's end; Draft the box's rows after `❯ ` (a draft's further rows
// after their indent), joined by newlines, with trailing space trimmed ("" an empty box). Claude's question dialog (its
// `❯ 1. …` choice, the dialog running to the bottom row) and a shell have no such frame: ok false.
func Chrome(rows []string) (agents.Chrome, bool) {
	end := len(rows)
	for end > 0 && blank(rows[end-1]) {
		end--
	}
	bottom := -1
	for i := end - 1; i >= 0 && i >= end-1-statusRows; i-- {
		if rule(rows[i]) {
			bottom = i
			break
		}
	}
	if bottom < 2 {
		return agents.Chrome{}, false
	}
	for _, r := range rows[bottom+1 : end] {
		if blank(r) {
			return agents.Chrome{}, false
		}
	}
	prompt := -1
	for i := bottom - 1; i > 0; i-- {
		r := rows[i]
		if strings.HasPrefix(r, "❯") {
			prompt = i
			break
		}
		if !blank(r) && !strings.HasPrefix(r, "  ") {
			return agents.Chrome{}, false
		}
	}
	top := prompt - 1
	if prompt < 1 || choice.MatchString(rows[prompt]) || !rule(rows[top]) || width(rows[top]) != width(rows[bottom]) {
		return agents.Chrome{}, false
	}
	for _, r := range rows[top:end] {
		if width(r) > width(rows[bottom]) {
			return agents.Chrome{}, false
		}
	}
	draft := make([]string, 0, bottom-prompt)
	for i := prompt; i < bottom; i++ {
		line := strings.TrimPrefix(rows[i], "❯")
		if i > prompt {
			line = strings.TrimPrefix(line, " ")
		}
		line = strings.TrimPrefix(strings.TrimPrefix(line, " "), "\u00a0")
		draft = append(draft, strings.TrimRightFunc(line, unicode.IsSpace))
	}
	return agents.Chrome{From: top, To: len(rows), Draft: strings.TrimRight(strings.Join(draft, "\n"), "\n")}, true
}

// choice is a `❯` row that is a dialog's numbered choice (`❯ 1. Red`): never a box (a draft that begins so shows
// the screen whole).
var choice = regexp.MustCompile(`^❯[\s\x{a0}]*\d+\.\s`)

// rule is a row of `─` alone from its first column (trailing space aside).
func rule(r string) bool {
	r = strings.TrimRightFunc(r, unicode.IsSpace)
	return r != "" && strings.Trim(r, "─") == ""
}

// blank is a row of space alone.
func blank(r string) bool { return strings.TrimSpace(r) == "" }

// width is r's length in runes, trailing space aside.
func width(r string) int { return utf8.RuneCountInString(strings.TrimRightFunc(r, unicode.IsSpace)) }
