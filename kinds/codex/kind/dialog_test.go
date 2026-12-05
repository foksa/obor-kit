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

// Dialog is Codex's rule through the protocol as obor calls it (agents.DialogOnScreen): each of Codex's dialog samples
// on each terminal gives its type, but the question held behind shift+left on herdr (codex-herdr-question.txt), which
// gives none; every other dialog sample (another kind's, pi's prose list) none; of the screen samples, Codex's dialog (a
// permission) gives permission, idle and working none.
func TestDialog(t *testing.T) {
	k := codex(t)
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	own := map[string]string{
		"codex-herdr-permission.txt": agents.DialogPermission,
		"codex-hc-permission.txt":    agents.DialogPermission,
		"codex-rex-permission.txt":   agents.DialogPermission,
		"codex-herdr-question.txt":   "", // held behind shift+left: a digit goes to the input
		"codex-hc-question.txt":      agents.DialogQuestion,
		"codex-rex-question.txt":     agents.DialogQuestion,
		"codex-herdr-trust.txt":      agents.DialogTrust,
		"codex-hc-trust.txt":         agents.DialogTrust,
		"codex-rex-trust.txt":        agents.DialogTrust,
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
		"herdr-codex-dialog.txt": agents.DialogPermission, "hc-codex-dialog.txt": agents.DialogPermission,
		"rex-codex-dialog.txt": agents.DialogPermission,
		"herdr-codex-idle.txt": "", "hc-codex-idle.txt": "", "rex-codex-idle.txt": "",
		"herdr-codex-working.txt": "", "hc-codex-working.txt": "", "rex-codex-working.txt": "",
	} {
		if got := agents.DialogOnScreen(k, screen(t, name)); got != want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", name, got, want)
		}
	}
}
