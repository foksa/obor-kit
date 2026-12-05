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

// Chrome is Codex's rule over the screen samples' text, through the protocol as obor calls it (agents.ChromeOf): idle
// and working find the input row to the screen's end with no draft, on every terminal; the draft samples give the
// typed text and a taller area, and every kind's dialog and every shell find none.
func TestChrome(t *testing.T) {
	k := codex(t)
	if !k.Caps().Chrome {
		t.Fatal("precondition: the manifest says chrome")
	}
	for _, c := range []struct {
		file     string
		from, to int
		draft    string
	}{
		{"herdr-codex-idle.txt", 35, 41, ""},
		{"herdr-codex-working.txt", 35, 41, ""},
		{"hc-codex-idle.txt", 116, 120, ""},
		{"hc-codex-working.txt", 116, 120, ""},
		{"rex-codex-idle.txt", 19, 24, ""},
		{"rex-codex-working.txt", 19, 24, ""},
		{"herdr-codex-draft-1.txt", 35, 41, "SCD draft one"},
		{"herdr-codex-draft-3.txt", 33, 41, "SCD draft one\nSCD row two\nSCD row three"},
	} {
		got, ok := agents.ChromeOf(k, screen(t, c.file))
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
		if got, ok := agents.ChromeOf(k, screen(t, name)); ok {
			t.Errorf("%s: ChromeOf = %+v, want none (a dialog or a shell)", name, got)
		}
	}
	if checked < 12 { // three terminals' shell and their Claude, Codex and OpenCode dialogs
		t.Errorf("precondition: %d dialog and shell samples in %s, want 12", checked, screens)
	}
}

// The rule's edges on rows built from a sample's box: the placeholder's row is an empty draft and a typed row is the
// draft; the rows below it to the next blank row are the draft's further rows; a numbered `› n.` row as the last input
// row finds none (a dialog's choice), and so does a screen with no `›` row.
func TestChromeEdges(t *testing.T) {
	for _, c := range []struct {
		name string
		rows []string
		want agents.Chrome
		ok   bool
	}{
		{"the placeholder", []string{"text above", "› Ask Codex to do anything", "", "  status", "  hint"},
			agents.Chrome{From: 1, To: 5}, true},
		{"a one-row draft", []string{"text above", "› hi", "", "  status"}, agents.Chrome{From: 1, To: 4, Draft: "hi"}, true},
		{"a three-row draft", []string{"text above", "› one", "  two", "  three", "", "  status"},
			agents.Chrome{From: 1, To: 6, Draft: "one\ntwo\nthree"}, true},
		{"a numbered choice", []string{"text above", "› earlier message", "", "› 1. Yes, proceed (y)", "  2. No", "",
			"  Press enter to confirm or esc to cancel"}, agents.Chrome{}, false},
		{"no input row", []string{"text above", "  status", "  hint"}, agents.Chrome{}, false},
	} {
		got, ok := agents.ChromeOf(codex(t), strings.Join(c.rows, "\n"))
		if ok != c.ok || ok && got != c.want || !ok && got != (agents.Chrome{}) {
			t.Errorf("%s: ChromeOf = %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// screen is the screen sample name's text.
func screen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(screens, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
