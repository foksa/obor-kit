package kind

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// rule is a row of `─` alone from its first column (trailing space aside).
func rule(r string) bool {
	r = strings.TrimRightFunc(r, unicode.IsSpace)
	return r != "" && strings.Trim(r, "─") == ""
}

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
