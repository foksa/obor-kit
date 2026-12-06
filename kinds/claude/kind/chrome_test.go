package kind_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
)

// screens are the page's screen samples (SC-L1, Q9), from this package's directory.
var screens = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "screens")

// Chrome is Claude's rule over the screen samples' text, through the protocol as obor calls it (agents.ChromeOf): idle
// and working find the box from its top rule to the screen's end with no draft, on every terminal; the draft samples
// give the typed text, and the three-row draft's top two rows above the one-row draft's; every kind's dialog and every
// shell find none.
func TestChrome(t *testing.T) {
	k := claude(t)
	if !k.Caps().Chrome {
		t.Fatal("precondition: the manifest says chrome")
	}
	for _, c := range []struct {
		file     string
		from, to int
		draft    string
	}{
		{"herdr-claude-idle.txt", 35, 41, ""},
		{"herdr-claude-working.txt", 35, 41, ""},
		{"hc-claude-idle.txt", 115, 120, ""},
		{"hc-claude-working.txt", 115, 120, ""},
		{"rex-claude-idle.txt", 19, 24, ""},
		{"rex-claude-working.txt", 19, 24, ""},
		{"herdr-claude-draft-1.txt", 35, 41, "SCD draft one"},
		{"herdr-claude-draft-3.txt", 33, 41, "SCD draft one\nSCD row two\nSCD row three"},
	} {
		got, ok := agents.ChromeOf(k, sample(t, c.file))
		if want := (agents.Chrome{From: c.from, To: c.to, Draft: c.draft}); !ok || got != want {
			t.Errorf("%s: ChromeOf = %+v, %v; want %+v", c.file, got, ok, want)
		}
	}
	none, err := filepath.Glob(filepath.Join(screens, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, path := range none {
		name := filepath.Base(path)
		if !strings.HasSuffix(name, "-dialog.txt") && !strings.HasSuffix(name, "-shell.txt") {
			continue
		}
		checked++
		if got, ok := agents.ChromeOf(k, sample(t, name)); ok {
			t.Errorf("%s: ChromeOf = %+v, want none (a dialog or a shell)", name, got)
		}
	}
	if checked < 12 { // three terminals' shell and their Claude, Codex and OpenCode dialogs
		t.Errorf("precondition: %d dialog and shell samples in %s, want 12", checked, screens)
	}
}

// The rule's edges on rows built from a sample's box: a status row more than the two, a blank row among them, a top
// rule of another width, a row in the box that is no draft row (not indented), and a dialog's further choice row
// below the closing rule each find none; a draft's blank middle row is kept, and so is a numbered draft.
func TestChromeEdges(t *testing.T) {
	rule := strings.Repeat("─", 40)
	box := func(rows ...string) []string { return append([]string{"text above", rule}, rows...) }
	for _, c := range []struct {
		name  string
		rows  []string
		draft string
		ok    bool
	}{
		{"the box", box("❯\u00a0", rule, "  status", "  mode"), "", true},
		{"no status rows", box("❯ hi", rule), "hi", true},
		{"a blank draft row", box("❯ one", "", "  three", rule, "  status", "  mode"), "one\n\nthree", true},
		{"a draft starting with a number", box("❯ 1. Fix the bug", rule, "  status", "  mode"), "1. Fix the bug", true},
		{"a draft starting with a numbered bracket", box("❯ 1) Fix", rule, "  status", "  mode"), "1) Fix", true},
		{"a three-line numbered draft", box("❯ 1. one", "  2. two", "  3. three", rule, "  status", "  mode"),
			"1. one\n2. two\n3. three", true},
		{"three status rows", box("❯ hi", rule, "  a", "  b", "  c"), "", false},
		{"a blank status row", box("❯ hi", rule, "", "  mode"), "", false},
		{"a short top rule", []string{"x", strings.Repeat("─", 39), "❯ hi", rule, "  status"}, "", false},
		{"a row wider than the rules", box("❯ hi", rule, "  "+rule), "", false},
		{"an unindented row in the box", box("❯ hi", "not a draft row", rule, "  status"), "", false},
		{"a dialog's choice", box("❯ 1. Red", "  2. Green", rule, "  5. Chat about this",
			"Enter to select · ↑/↓ to navigate · Esc to cancel"), "", false},
		{"no prompt row", box("  hi", rule, "  status"), "", false},
	} {
		got, ok := agents.ChromeOf(claude(t), strings.Join(c.rows, "\n"))
		if ok != c.ok || ok && (got.From != 1 || got.To != len(c.rows) || got.Draft != c.draft) {
			t.Errorf("%s: ChromeOf = %+v, %v; want ok %v, rows 1..%d, draft %q", c.name, got, ok, c.ok, len(c.rows), c.draft)
		}
	}
}

// sample is the screen sample name's text.
func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(screens, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// screenSamples are today's Claude Code screens (the session's name drawn in a rule), from this package's directory;
// questions are its tabbed question's, shared with the page's tests (web/src/lib/testdata/questions).
var (
	screenSamples = filepath.Join("testdata", "screens")
	questions     = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "questions")
)

// Chrome on today's box: the named rule above the `❯` row and a plain rule below it (the status rows after) is the
// box, from the named rule to the end, no draft; a question dialog with the named rule at the screen's bottom (its tab
// row, its typing row, its review tab) is not the box.
func TestChromeNamedRule(t *testing.T) {
	k := claude(t)
	b, err := os.ReadFile(filepath.Join(screenSamples, "claude-box-working.txt"))
	if err != nil {
		t.Fatal(err)
	}
	rows := agents.ScreenRows(string(b))
	if !namedRuleAt(rows, 40) || !strings.HasPrefix(rows[41], "❯") {
		t.Fatalf("precondition: rows 40 and 41 are not the named rule and the prompt: %q, %q", rows[40], rows[41])
	}
	got, ok := agents.ChromeOf(k, string(b))
	if want := (agents.Chrome{From: 40, To: len(rows), Draft: ""}); !ok || got != want {
		t.Errorf("claude-box-working: ChromeOf = %+v, %v; want %+v", got, ok, want)
	}
	for _, name := range []string{"claude-question-tabs.txt", "claude-question-typing.txt", "claude-question-last.txt"} {
		b, err := os.ReadFile(filepath.Join(questions, name))
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := agents.ChromeOf(k, string(b)); ok {
			t.Errorf("%s: ChromeOf = %+v, want none (a dialog is not the box)", name, got)
		}
	}
}

// namedRuleAt: rows[i] ends in a label, not a rule of `─` alone.
func namedRuleAt(rows []string, i int) bool {
	r := strings.TrimSpace(rows[i])
	return strings.HasPrefix(r, "──") && strings.HasSuffix(r, " ─") && strings.Trim(r, "─") != ""
}
