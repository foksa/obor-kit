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
