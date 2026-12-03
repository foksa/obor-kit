package agents_test

import (
	"testing"

	"obor/internal/agents"
)

// LastLine is text's last non-blank line, trimmed; no line: none.
func TestLastLine(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"a notice before the failure line", "Fetching models...\nError: no network\n\n", "Error: no network"},
		{"a line's trailing spaces", "one\n  two  \n\n", "two"},
		{"no text", "", ""},
		{"no non-blank line", "\n \n\t\n", ""},
	} {
		if got := agents.LastLine(c.text); got != c.want {
			t.Errorf("%s: LastLine(%q) = %q, want %q", c.name, c.text, got, c.want)
		}
	}
}
