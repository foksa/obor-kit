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

// Chrome is pi's rule over the screen samples' text, through the protocol as obor calls it (agents.ChromeOf): idle
// and working find the box from its top rule to the screen's end with no draft, on every terminal; the draft samples
// give the typed text, and the three-row draft's top two rows above the one-row draft's; every kind's dialog and every
// shell find none.
func TestChrome(t *testing.T) {
	k := pi(t, t.TempDir())
	if !k.Caps().Chrome {
		t.Fatal("precondition: the manifest says chrome")
	}
	for _, c := range []struct {
		file     string
		from, to int
		draft    string
	}{
		{"herdr-pi-idle.txt", 35, 41, ""},
		{"herdr-pi-working.txt", 35, 41, ""},
		{"hc-pi-idle.txt", 115, 120, ""},
		{"hc-pi-working.txt", 115, 120, ""},
		{"rex-pi-idle.txt", 19, 24, ""},
		{"rex-pi-working.txt", 19, 24, ""},
		{"herdr-pi-draft-1.txt", 35, 41, "SCD draft one"},
		{"herdr-pi-draft-3.txt", 33, 41, "SCD draft one\nSCD row two\nSCD row three"},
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

// The rule's edges on rows built from a sample's box: a working label in the top rule still finds the box, and a
// draft's rows are the draft; a bottom rule with more or fewer than the two status rows after it, a blank status row,
// a top rule of another width, or two rules with no input row between them each find none.
func TestChromeEdges(t *testing.T) {
	rule := strings.Repeat("─", 40)
	working := "── ⠦ Working " + strings.Repeat("─", 27)
	box := func(rows ...string) []string { return append([]string{"text above", rule}, rows...) }
	for _, c := range []struct {
		name  string
		rows  []string
		draft string
		ok    bool
	}{
		{"the box", box("", rule, "  cwd", "  tokens"), "", true},
		{"a working top rule", []string{"text above", working, "", rule, "  cwd", "  tokens"}, "", true},
		{"a one-row draft", box("SCD one", rule, "  cwd", "  tokens"), "SCD one", true},
		{"a three-row draft", box("one", "two", "three", rule, "  cwd", "  tokens"), "one\ntwo\nthree", true},
		{"three status rows", box("", rule, "  cwd", "  tokens", "  more"), "", false},
		{"one status row", box("", rule, "  cwd"), "", false},
		{"a blank status row", box("", rule, "", "  tokens"), "", false},
		{"a short top rule", []string{"text above", strings.Repeat("─", 39), "", rule, "  cwd", "  tokens"}, "", false},
		{"no input row", []string{"text above", rule, rule, "  cwd", "  tokens"}, "", false},
		{"one rule", []string{"text above", rule, "  cwd", "  tokens"}, "", false},
		{"a shell", []string{"$ printf 'SC42\\n'", "SC42", "djordje@host L-01 %"}, "", false},
	} {
		got, ok := agents.ChromeOf(pi(t, t.TempDir()), strings.Join(c.rows, "\n"))
		if ok != c.ok || ok && (got.From != 1 || got.To != len(c.rows) || got.Draft != c.draft) || !ok && got != (agents.Chrome{}) {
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
