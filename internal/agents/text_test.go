package agents_test

import (
	"slices"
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

// HelpText is a successful --help run's stdout and stderr as one listing: stdout first, stderr on its own line after
// (agy 1.5.23 prints its listing on stderr), each empty stream left out.
func TestHelpText(t *testing.T) {
	for _, c := range []struct {
		name           string
		stdout, stderr string
		want           string
	}{
		{"stdout alone", "one\ntwo\n", "", "one\ntwo\n"},
		{"stderr alone", "", "one\ntwo\n", "one\ntwo\n"},
		{"both, stdout's line ended", "one\n", "two\n", "one\ntwo\n"},
		{"both, stdout's line open", "one", "two\n", "one\ntwo\n"},
		{"neither", "", "", ""},
	} {
		if got := string(agents.HelpText([]byte(c.stdout), []byte(c.stderr))); got != c.want {
			t.Errorf("%s: HelpText(%q, %q) = %q, want %q", c.name, c.stdout, c.stderr, got, c.want)
		}
	}
}

// HelpValues reads the values an option's help line lists, as each CLI prints them: a parenthesized list split on ","
// (claude, its line wrapped onto the next) or "|" (agy), else the text after the colon (pi); an option not listed, or
// one that names no list, has none.
func TestHelpValues(t *testing.T) {
	claude := "  --effort <level>                      Effort level for the current session\n" +
		"                                        (low, medium, high, xhigh, max)\n  --fallback-model <model>  Enable fallback\n"
	agy := "  --effort                        Reasoning effort for the current CLI session (low|medium|high|xhigh|max)\n" +
		"  -i                              Short alias for --prompt-interactive\n"
	pi := "  --thinking <level>             Set thinking level: off, minimal, low, medium, high, xhigh, max\n" +
		"  --extension, -e <path>         Load an extension file\n"
	for _, c := range []struct {
		name, help, flag string
		want             []string
	}{
		{"claude's wrapped, comma list", claude, "--effort", []string{"low", "medium", "high", "xhigh", "max"}},
		{"agy's bar list", agy, "--effort", []string{"low", "medium", "high", "xhigh", "max"}},
		{"pi's list after a colon", pi, "--thinking", []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}},
		{"an option not listed", pi, "--effort", nil},
		{"an option that names no list", "  --verbose   Print more\n", "--verbose", nil},
	} {
		if got := agents.HelpValues(c.help, c.flag); !slices.Equal(got, c.want) {
			t.Errorf("%s: HelpValues(%s) = %q, want %q", c.name, c.flag, got, c.want)
		}
	}
	if got := agents.HelpOption(claude, "--effort"); got != "--effort <level>                      Effort level for the current session (low, medium, high, xhigh, max)" {
		t.Errorf("HelpOption joins a wrapped line up to the next option: %q", got)
	}
}
