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

// Dialog is Claude's rule through the protocol as obor calls it (agents.DialogOnScreen): each of Claude's dialog
// samples on each terminal gives its type (its question with its free-text choice `4. Type something.`, empty), every other dialog sample (another kind's, pi's prose list) none; of the
// screen samples, Claude's dialog (a question) gives question, idle and working none.
func TestDialog(t *testing.T) {
	k := claude(t)
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	perm, trust := agents.ScreenDialog{Type: agents.DialogPermission}, agents.ScreenDialog{Type: agents.DialogTrust}
	q := func(free int) agents.ScreenDialog {
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free}
	}
	own := map[string]agents.ScreenDialog{
		"claude-herdr-permission.txt": perm,
		"claude-hc-permission.txt":    perm,
		"claude-rex-permission.txt":   perm,
		"claude-herdr-question.txt":   q(4),
		"claude-hc-question.txt":      q(4),
		"claude-rex-question.txt":     q(4),
		"claude-herdr-trust.txt":      trust,
		"claude-hc-trust.txt":         trust,
		"claude-rex-trust.txt":        trust,
	}
	files, err := filepath.Glob(filepath.Join(dialogs, "*.txt"))
	if err != nil || len(files) != 32 {
		t.Fatalf("precondition: %d dialog samples in %s (%v), want 32", len(files), dialogs, err)
	}
	for _, path := range files {
		name := filepath.Base(path)
		if got, want := agents.DialogOnScreen(k, read(t, path)), own[name]; got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
	for name, want := range map[string]agents.ScreenDialog{
		"herdr-claude-dialog.txt": q(4), "hc-claude-dialog.txt": q(4),
		"rex-claude-dialog.txt": q(4),
		"herdr-claude-idle.txt": agents.ScreenDialog{}, "hc-claude-idle.txt": agents.ScreenDialog{}, "rex-claude-idle.txt": agents.ScreenDialog{},
		"herdr-claude-working.txt": agents.ScreenDialog{}, "hc-claude-working.txt": agents.ScreenDialog{}, "rex-claude-working.txt": agents.ScreenDialog{},
	} {
		if got := agents.DialogOnScreen(k, sample(t, name)); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
}

// The rule's edges on a question built from the sample's rows: a question with no free-text choice, a hint row that is
// not the bottom, and a permission title with another hint find none.
func TestDialogEdges(t *testing.T) {
	k := claude(t)
	question := []string{"☐ Colour", "Which colour?", "❯ 1. Red", "  2. Type something.", "",
		"Enter to select · ↑/↓ to navigate · Esc to cancel", ""}
	if got := agents.DialogOnScreen(k, strings.Join(question, "\n")); got != (agents.ScreenDialog{Type: agents.DialogQuestion, Free: 2}) {
		t.Fatalf("precondition: the built question = %+v", got)
	}
	for _, c := range []struct {
		name string
		rows []string
	}{
		{"no free-text choice", []string{"❯ 1. Red", "  2. Green", "Enter to select · ↑/↓ to navigate · Esc to cancel"}},
		{"the hint above the box", append(question[:6:6], "─────", "❯ ", "─────")},
		{"a permission title, a trust hint", []string{"Do you want to proceed?", "❯ 1. Yes", "Enter to confirm · Esc to cancel"}},
	} {
		if got := agents.DialogOnScreen(k, strings.Join(c.rows, "\n")); got != (agents.ScreenDialog{}) {
			t.Errorf("%s: DialogOnScreen = %+v, want none", c.name, got)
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

// Dialog on today's question screens (web/src/lib/testdata/questions), the session's named rule after the hint:
// the tabbed question with its free choice 3 empty, the same with typed text in the free choice 3 (found by its place,
// not its words: typed), and the review tab with no hint (a question with no free-text choice: Enter there submits the
// answers) are each a question; the same screen with the hint of a permission is a permission, and a trust dialog and a
// permission with the named rule after their hint keep their type.
func TestDialogTabbedQuestion(t *testing.T) {
	k := claude(t)
	question := func(free int, typed bool) agents.ScreenDialog {
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free, Typed: typed}
	}
	for name, want := range map[string]agents.ScreenDialog{
		"claude-question-tabs.txt":   question(3, false),
		"claude-question-typing.txt": question(3, true),
		"claude-question-last.txt":   question(0, false),
	} {
		text := read(t, filepath.Join(questions, name))
		if got := agents.DialogOnScreen(k, text); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
		// the same screen without its named rule: the bottom the old Claude draws
		rows := strings.Split(strings.TrimRight(text, "\n"), "\n")
		if got := agents.DialogOnScreen(k, strings.Join(rows[:len(rows)-1], "\n")); got != want {
			t.Errorf("%s without its named rule: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
	named := "─────────────────── obor-kit ob-lead ─"
	for name, c := range map[string]struct {
		rows []string
		want agents.ScreenDialog
	}{
		"a permission": {[]string{"Do you want to proceed?", "❯ 1. Yes", "  2. No", "",
			"Esc to cancel · Tab to amend · ctrl+x r to report unwanted prompt", named},
			agents.ScreenDialog{Type: agents.DialogPermission}},
		"a trust dialog": {[]string{"❯ No, exit", "  Yes, I trust this folder", "", "Enter to confirm · Esc to cancel", named},
			agents.ScreenDialog{Type: agents.DialogTrust}},
		"a numbered list under no hint":  {[]string{"  1. Submit answers", "  2. Chat", named}, agents.ScreenDialog{}},
		"the review's choices, not last": {[]string{"❯ 1. Submit answers", "  2. Cancel", "  3. More"}, agents.ScreenDialog{}},
		"a hint but no free choice": {[]string{"❯ 1. Red", "  2. Green", "",
			"Enter to select · Tab/Arrow keys to navigate · Esc to cancel", named}, agents.ScreenDialog{}},
	} {
		if got := agents.DialogOnScreen(k, strings.Join(c.rows, "\n")); got != c.want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, c.want)
		}
	}
}

// captures are the question probes' screens, from this package's directory.
var captures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "question")

// Dialog on the question probe's frames read whole from their tab row (questionFrame): each multi-select tab is a
// question with no free-text choice (text with Enter there is not one answer), the first tab keeps its free choice 4.
func TestDialogQuestionFrames(t *testing.T) {
	k := claude(t)
	for name, want := range map[string]agents.ScreenDialog{
		"claude-keys-0-open.txt":  {Type: agents.DialogQuestion, Free: 4},
		"claude-keys-1-2.txt":     {Type: agents.DialogQuestion},
		"claude-keys-3-3.txt":     {Type: agents.DialogQuestion},
		"claude-keys-4-text.txt":  {Type: agents.DialogQuestion},
		"claude-keys-5-down.txt":  {Type: agents.DialogQuestion},
		"claude-keys-6-enter.txt": {Type: agents.DialogQuestion},
	} {
		if got := agents.DialogOnScreen(k, read(t, filepath.Join(captures, name))); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
}
