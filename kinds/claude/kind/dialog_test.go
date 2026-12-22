package kind_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
)

// dialogs are the console probes' dialog screens (docs/research/console-probes-dialogs.md), from this package's
// directory.
var dialogs = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "dialogs")

// captures are the question probes' screens, from this package's directory.
var captures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "question")

// asked is a question dialog with its free-text choice's digit (0: none), empty or typed.
func asked(free int, typed bool) agents.ScreenDialog {
	return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free, Typed: typed}
}

// named is the session's named rule, which Claude draws after a dialog's hint.
const named = "─────────────────── obor-kit ob-lead ─"

// Dialog is Claude's rule through the protocol as obor calls it (agents.DialogOnScreen): each of Claude's dialog
// samples on each terminal gives its type (its question with its free-text choice `4. Type something else`, empty), with
// the session's named rule after the hint and without, and agents.TrustDialog finds the trust ones alone; every other
// dialog sample (another kind's, pi's prose list) and Claude's idle and working screens give none.
func TestDialog(t *testing.T) {
	k := claude(t)
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	perm, trust := agents.ScreenDialog{Type: agents.DialogPermission}, agents.ScreenDialog{Type: agents.DialogTrust}
	own := map[string]agents.ScreenDialog{
		"claude-herdr-permission.txt":        perm,
		"claude-herdr-permission-narrow.txt": perm,
		"claude-hc-permission.txt":           perm,
		"claude-rex-permission.txt":          perm,
		"claude-herdr-question.txt":          asked(4, false),
		"claude-hc-question.txt":             asked(4, false),
		"claude-rex-question.txt":            asked(4, false),
		"claude-herdr-trust.txt":             trust,
		"claude-herdr-trust-worktree.txt":    trust,
		"claude-hc-trust.txt":                trust,
		"claude-rex-trust.txt":               trust,
	}
	files, err := filepath.Glob(filepath.Join(dialogs, "*.txt"))
	if err != nil || len(files) != 35 {
		t.Fatalf("precondition: %d dialog samples in %s (%v), want 35", len(files), dialogs, err)
	}
	for _, path := range files {
		name, text := filepath.Base(path), read(t, path)
		want, isOwn := own[name]
		if got := agents.DialogOnScreen(k, text); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
		if !isOwn {
			continue
		}
		if got := agents.DialogOnScreen(k, text+named+"\n"); got != want {
			t.Errorf("%s with the named rule: DialogOnScreen = %+v, want %+v", name, got, want)
		}
		if got := agents.TrustDialog(text); got != (want == trust) {
			t.Errorf("%s: agents.TrustDialog = %t, want %t", name, got, want == trust)
		}
	}
	for _, name := range []string{"herdr-claude-idle.txt", "hc-claude-idle.txt", "rex-claude-idle.txt",
		"herdr-claude-working.txt", "hc-claude-working.txt", "rex-claude-working.txt"} {
		if got := agents.DialogOnScreen(k, sample(t, name)); got != (agents.ScreenDialog{}) {
			t.Errorf("%s: DialogOnScreen = %+v, want none", name, got)
		}
	}
}

// Dialog on every captured form of the question: a single choice, its free-text choice selected and typed (its text and
// the hint wrapped); a several-question dialog's tabs, an answered one among them; a multi-select and the last tab,
// which give no free-text choice; and a pane too short for the choices, whose free-text choice is counted from the
// hidden ones.
func TestDialogQuestionForms(t *testing.T) {
	k := claude(t)
	for path, want := range map[string]agents.ScreenDialog{
		filepath.Join(questions, "claude-question-tabs.txt"):   asked(4, false),
		filepath.Join(questions, "claude-question-long.txt"):   asked(3, false),
		filepath.Join(questions, "claude-question-typing.txt"): asked(3, true),
		filepath.Join(questions, "claude-question-last.txt"):   asked(0, false),
		filepath.Join(captures, "claude-single-0-4.txt"):       asked(4, false),
		filepath.Join(captures, "claude-single-1-text.txt"):    asked(4, true),
		filepath.Join(captures, "claude-multi-0-open.txt"):     asked(0, false),
		filepath.Join(captures, "claude-multi-1-text.txt"):     asked(0, false),
		filepath.Join(captures, "claude-multi-2-down.txt"):     asked(0, false),
		filepath.Join(captures, "claude-keys-0-open.txt"):      asked(4, false),
		filepath.Join(captures, "claude-keys-1-2.txt"):         asked(0, false),
		filepath.Join(captures, "claude-keys-2-1.txt"):         asked(0, false),
		filepath.Join(captures, "claude-keys-3-left.txt"):      asked(4, false),
		filepath.Join(captures, "claude-keys-4-text.txt"):      asked(0, false),
		filepath.Join(captures, "claude-keys-5-down.txt"):      asked(0, false),
		filepath.Join(captures, "claude-keys-6-enter.txt"):     asked(0, false),
		filepath.Join(captures, "claude-keys-7-enter2.txt"):    {}, // answered: the input box
		filepath.Join(captures, "claude-short-0-open.txt"):     asked(4, false),
		filepath.Join(captures, "claude-short-1-text.txt"):     asked(4, true),
		filepath.Join(captures, "claude-short-2-multi.txt"):    asked(0, false),
	} {
		if got := agents.DialogOnScreen(k, read(t, path)); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", filepath.Base(path), got, want)
		}
	}
}

// The rule's edges on rows built from the captures: a question whose text reads like a permission's or like a choice, a
// description that starts with a number, and a question taller than the rows read (no title) are questions; another
// menu with the question's hint, a hint that is not the bottom, and a permission's title with no hint are none.
func TestDialogEdges(t *testing.T) {
	k := claude(t)
	const hint = "  ↑/↓ to navigate · enter to select · esc to cancel"
	border := strings.Repeat("─", 40)
	choices := []string{"  ❯ 1. Red", "       2. in the list", "    2. Type something else", "", hint}
	typed := []string{"    1. Red", "  ❯ 2. Teal", "", "  enter to submit · ctrl+g to edit in Vim · esc to cancel"}
	from := func(head []string, rows ...string) []string { return append(head[:len(head):len(head)], rows...) }
	for _, c := range []struct {
		name string
		rows []string
		want agents.ScreenDialog
	}{
		{"a question", from([]string{border, "  Ask · Colour", "", "  Which colour?"}, choices...), asked(2, false)},
		{"its text like a permission's", from([]string{border, "  Ask · Run", "", "  Do you want to proceed?"}, choices...),
			asked(2, false)},
		{"its text like a choice", from([]string{border, "  Ask · Step", "", "  1. Which colour?"}, choices...), asked(2, false)},
		{"no title in the rows", choices, asked(2, false)},
		{"no title in the rows, typed", typed, asked(2, true)},
		{"no title and no free-text choice", []string{"  ❯ 1. Red", "    2. Green", "", hint}, agents.ScreenDialog{}},
		{"another menu", from([]string{border, "  Select a model", ""}, choices...), agents.ScreenDialog{}},
		{"the hint above the box", from(choices, border, "❯ ", border), agents.ScreenDialog{}},
		{"a permission's title, no hint", []string{" Do you want to proceed?", " ❯ 1. Yes", "   2. No"}, agents.ScreenDialog{}},
	} {
		if got := agents.DialogOnScreen(k, strings.Join(c.rows, "\n")); got != c.want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// read is the file at path's text.
func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
