package kind

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"obor/internal/agents"
)

// statusRows are the rows Claude draws below its input box: the status line and the mode line.
const statusRows = 2

// Chrome is Claude's input area on a screen's rows, found from the bottom up: the box's closing rule (`─` alone, or
// ending in the session's name, ruleRow) with no more than the status rows after it (trailing blank rows aside), the
// `❯` row and the rows of a draft that grew the box above it, and a rule of the same width directly above the `❯` row
// (Claude draws the session's name in it: `─── … ─── obor-kit ob-lead ─`). Both rules are full width: as wide as every
// row of the area. From is the top rule, To the screen's end; Draft the box's rows after `❯ ` (a draft's further rows
// after their indent), joined by newlines, with trailing space trimmed ("" an empty box). The draft's words decide
// nothing: `❯ 1. Fix the bug` is a box. Claude's question dialog has rows below its closing rule where the box has its
// status rows (`  /path | Haiku 5.5`, `  ⏵⏵ auto mode on`): further numbered choices (`  5. Chat about this`) and a
// blank row before its hint (`Enter to select · ↑/↓ to navigate · Esc to cancel`); a shell has no frame. ok false.
func Chrome(rows []string) (agents.Chrome, bool) {
	end := len(rows)
	for end > 0 && blank(rows[end-1]) {
		end--
	}
	bottom := -1
	for i := end - 1; i >= 0 && i >= end-1-statusRows; i-- {
		if ruleRow(rows[i]) {
			bottom = i
			break
		}
	}
	if bottom < 2 {
		return agents.Chrome{}, false
	}
	for _, r := range rows[bottom+1 : end] {
		if blank(r) || choiceRow(r) {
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
	if prompt < 1 || !ruleRow(rows[top]) || width(rows[top]) != width(rows[bottom]) {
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

// ruleRow is a rule of either form: `─` alone, or a full-width rule that ends in a label (namedRule).
func ruleRow(r string) bool { return rule(r) || namedRule(r) }

// namedRule is a rule that ends in a label, the session's name Claude draws in the box's top border and again at the
// screen's bottom: a run of `─`, then ` <label> ─` (trailing space aside).
func namedRule(r string) bool {
	r = strings.TrimSpace(r)
	rest := strings.TrimLeft(r, "─")
	if utf8.RuneCountInString(r)-utf8.RuneCountInString(rest) < 3 || !strings.HasPrefix(rest, " ") || !strings.HasSuffix(rest, " ─") {
		return false
	}
	return strings.TrimSpace(strings.TrimSuffix(rest, "─")) != ""
}

// rule is a row of `─` alone from its first column (trailing space aside).
func rule(r string) bool {
	r = strings.TrimRightFunc(r, unicode.IsSpace)
	return r != "" && strings.Trim(r, "─") == ""
}

// choiceRow is a dialog's further numbered choice under its closing rule (`  5. Chat about this`): a box has status
// rows there, a path and a mode line, never a numbered row.
func choiceRow(r string) bool {
	r = strings.TrimLeftFunc(r, func(c rune) bool { return c == ' ' || c == '\u00a0' })
	i := 0
	for i < len(r) && r[i] >= '0' && r[i] <= '9' {
		i++
	}
	return strings.HasPrefix(r[i:], ". ")
}

// blank is a row of space alone.
func blank(r string) bool { return strings.TrimSpace(r) == "" }

// width is r's length in runes, trailing space aside.
func width(r string) int { return utf8.RuneCountInString(strings.TrimRightFunc(r, unicode.IsSpace)) }
