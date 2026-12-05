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

// Chrome is OpenCode's rule over the screen samples' text, through the protocol as obor calls it (agents.ChromeOf):
// idle and working find the box from its top `┃` row to the screen's end with no draft, on every terminal; the home
// screen's box gives none for its placeholder; the draft samples give the typed text, the three-row draft's box grown
// above the one-row draft's; every kind's dialog and every shell find none.
func TestChrome(t *testing.T) {
	k := opencode(t, t.TempDir())
	if !k.Caps().Chrome {
		t.Fatal("precondition: the manifest says chrome")
	}
	for _, c := range []struct {
		file     string
		from, to int
		draft    string
	}{
		{"herdr-opencode-idle.txt", 33, 40, ""},
		{"herdr-opencode-working.txt", 33, 40, ""},
		{"herdr-opencode-home.txt", 20, 40, ""},
		{"hc-opencode-idle.txt", 113, 119, ""},
		{"hc-opencode-working.txt", 113, 119, ""},
		{"rex-opencode-idle.txt", 17, 24, ""},
		{"rex-opencode-working.txt", 17, 24, ""},
		{"herdr-opencode-draft-1.txt", 33, 40, "SCD draft one"},
		{"herdr-opencode-draft-3.txt", 31, 40, "SCD draft one\nSCD row two\nSCD row three"},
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

// sample is the screen sample name's text.
func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(screens, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
