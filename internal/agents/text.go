package agents

import (
	"regexp"
	"strings"
)

// LastLine is text's last non-blank line, trimmed ("" none): a CLI prints a notice before the line that says what
// failed, or before the list it answered.
func LastLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

// HelpOption is the text of the option flag in a --help listing: its line and the indented lines after it, up to the
// next option, joined by spaces; "" when no line starts with the flag.
func HelpOption(help, flag string) string {
	lines := strings.Split(help, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, flag+" ") && !strings.HasPrefix(t, flag+",") && t != flag {
			continue
		}
		text := t
		for _, next := range lines[i+1:] {
			n := strings.TrimSpace(next)
			if n == "" || strings.HasPrefix(n, "-") {
				break
			}
			text += " " + n
		}
		return text
	}
	return ""
}

// helpParens is a parenthesized list in an option's text: its inside.
var helpParens = regexp.MustCompile(`\(([^()]*)\)`)

// HelpValues are the values the option flag of a --help listing names (HelpOption): its parenthesized list split on
// "," or "|" (claude's `(low, medium, high)`, agy's `(low|medium|high)`), else the text after its last colon split on
// "," (pi's `Set thinking level: off, minimal, low`); nil when the option is not listed or names no list.
func HelpValues(help, flag string) []string {
	text := HelpOption(help, flag)
	list := ""
	if m := helpParens.FindAllStringSubmatch(text, -1); m != nil {
		list = m[len(m)-1][1]
	} else if i := strings.LastIndex(text, ":"); i >= 0 {
		list = text[i+1:]
	}
	var out []string
	for _, v := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == '|' }) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
