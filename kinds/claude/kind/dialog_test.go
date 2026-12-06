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
// samples on each terminal gives its type, every other dialog sample (another kind's, pi's prose list) none; of the
// screen samples, Claude's dialog (a question) gives question, idle and working none.
func TestDialog(t *testing.T) {
	k := claude(t)
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	own := map[string]string{
		"claude-herdr-permission.txt": agents.DialogPermission,
		"claude-hc-permission.txt":    agents.DialogPermission,
		"claude-rex-permission.txt":   agents.DialogPermission,
		"claude-herdr-question.txt":   agents.DialogQuestion,
		"claude-hc-question.txt":      agents.DialogQuestion,
		"claude-rex-question.txt":     agents.DialogQuestion,
		"claude-herdr-trust.txt":      agents.DialogTrust,
		"claude-hc-trust.txt":         agents.DialogTrust,
		"claude-rex-trust.txt":        agents.DialogTrust,
	}
	files, err := filepath.Glob(filepath.Join(dialogs, "*.txt"))
	if err != nil || len(files) != 30 {
		t.Fatalf("precondition: %d dialog samples in %s (%v), want 30", len(files), dialogs, err)
	}
	for _, path := range files {
		name := filepath.Base(path)
		if got, want := agents.DialogOnScreen(k, read(t, path)), own[name]; got != want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		"herdr-claude-dialog.txt": agents.DialogQuestion, "hc-claude-dialog.txt": agents.DialogQuestion,
		"rex-claude-dialog.txt": agents.DialogQuestion,
		"herdr-claude-idle.txt": "", "hc-claude-idle.txt": "", "rex-claude-idle.txt": "",
		"herdr-claude-working.txt": "", "hc-claude-working.txt": "", "rex-claude-working.txt": "",
	} {
		if got := agents.DialogOnScreen(k, sample(t, name)); got != want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", name, got, want)
		}
	}
}

// The rule's edges on a question built from the sample's rows: a question with no free-text choice, a hint row that is
// not the bottom, and a permission title with another hint find none.
func TestDialogEdges(t *testing.T) {
	k := claude(t)
	question := []string{"☐ Colour", "Which colour?", "❯ 1. Red", "  2. Type something.", "",
		"Enter to select · ↑/↓ to navigate · Esc to cancel", ""}
	if got := agents.DialogOnScreen(k, strings.Join(question, "\n")); got != agents.DialogQuestion {
		t.Fatalf("precondition: the built question = %q", got)
	}
	for _, c := range []struct {
		name string
		rows []string
	}{
		{"no free-text choice", []string{"❯ 1. Red", "  2. Green", "Enter to select · ↑/↓ to navigate · Esc to cancel"}},
		{"the hint above the box", append(question[:6:6], "─────", "❯ ", "─────")},
		{"a permission title, a trust hint", []string{"Do you want to proceed?", "❯ 1. Yes", "Enter to confirm · Esc to cancel"}},
	} {
		if got := agents.DialogOnScreen(k, strings.Join(c.rows, "\n")); got != "" {
			t.Errorf("%s: DialogOnScreen = %q, want none", c.name, got)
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

// Dialog on today's question screens (kinds/claude/kind/testdata/screens), the session's named rule after the hint:
// the tabbed question with its free choice empty, the same with typed text in the free choice (found by its place, not
// its words), and the review tab with no hint are each a question; the same screen with the hint of a permission is a
// permission, and a trust dialog and a permission with the named rule after their hint keep their type.
func TestDialogTabbedQuestion(t *testing.T) {
	k := claude(t)
	for _, name := range []string{"claude-question-tabs.txt", "claude-question-typing.txt", "claude-question-last.txt"} {
		text := read(t, filepath.Join(screenSamples, name))
		if got := agents.DialogOnScreen(k, text); got != agents.DialogQuestion {
			t.Errorf("%s: DialogOnScreen = %q, want question", name, got)
		}
		// the same screen without its named rule: the bottom the old Claude draws
		rows := strings.Split(strings.TrimRight(text, "\n"), "\n")
		if got := agents.DialogOnScreen(k, strings.Join(rows[:len(rows)-1], "\n")); got != agents.DialogQuestion {
			t.Errorf("%s without its named rule: DialogOnScreen = %q, want question", name, got)
		}
	}
	named := "─────────────────── obor-kit ob-lead ─"
	for name, c := range map[string]struct {
		rows []string
		want string
	}{
		"a permission": {[]string{"Do you want to proceed?", "❯ 1. Yes", "  2. No", "",
			"Esc to cancel · Tab to amend · ctrl+x r to report unwanted prompt", named}, agents.DialogPermission},
		"a trust dialog": {[]string{"❯ No, exit", "  Yes, I trust this folder", "", "Enter to confirm · Esc to cancel", named},
			agents.DialogTrust},
		"a numbered list under no hint":  {[]string{"  1. Submit answers", "  2. Chat", named}, ""},
		"the review's choices, not last": {[]string{"❯ 1. Submit answers", "  2. Cancel", "  3. More"}, ""},
		"a hint but no free choice": {[]string{"❯ 1. Red", "  2. Green", "",
			"Enter to select · Tab/Arrow keys to navigate · Esc to cancel", named}, ""},
	} {
		if got := agents.DialogOnScreen(k, strings.Join(c.rows, "\n")); got != c.want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", name, got, c.want)
		}
	}
}
