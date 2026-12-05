package kind_test

import (
	"os"
	"path/filepath"
	"testing"

	"obor/internal/agents"
)

// dialogs are the console probes' dialog screens (docs/research/console-probes-dialogs.md), from this package's
// directory.
var dialogs = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "dialogs")

// Dialog is OpenCode's rule through the protocol as obor calls it (agents.DialogOnScreen): each of OpenCode's dialog
// samples on each terminal gives its type (it has no trust dialog), every other dialog sample (another kind's, pi's
// prose list) none; of the screen samples, OpenCode's dialog (a question) gives question, idle, working and its home
// screen none.
func TestDialog(t *testing.T) {
	k := opencode(t, t.TempDir())
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	own := map[string]string{
		"opencode-herdr-permission.txt": agents.DialogPermission,
		"opencode-hc-permission.txt":    agents.DialogPermission,
		"opencode-rex-permission.txt":   agents.DialogPermission,
		"opencode-herdr-question.txt":   agents.DialogQuestion,
		"opencode-hc-question.txt":      agents.DialogQuestion,
		"opencode-rex-question.txt":     agents.DialogQuestion,
	}
	files, err := filepath.Glob(filepath.Join(dialogs, "*.txt"))
	if err != nil || len(files) != 30 {
		t.Fatalf("precondition: %d dialog samples in %s (%v), want 30", len(files), dialogs, err)
	}
	for _, path := range files {
		name := filepath.Base(path)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := agents.DialogOnScreen(k, string(b)), own[name]; got != want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		"herdr-opencode-dialog.txt": agents.DialogQuestion, "hc-opencode-dialog.txt": agents.DialogQuestion,
		"rex-opencode-dialog.txt": agents.DialogQuestion,
		"herdr-opencode-idle.txt": "", "hc-opencode-idle.txt": "", "rex-opencode-idle.txt": "",
		"herdr-opencode-working.txt": "", "hc-opencode-working.txt": "", "rex-opencode-working.txt": "",
		"herdr-opencode-home.txt": "",
	} {
		if got := agents.DialogOnScreen(k, sample(t, name)); got != want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", name, got, want)
		}
	}
}
