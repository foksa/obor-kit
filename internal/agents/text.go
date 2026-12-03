package agents

import "strings"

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
