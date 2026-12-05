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

// Dialog is agy's rule through the protocol as obor calls it (agents.DialogOnScreen): each of agy's dialog samples
// gives its type (its permission and question on herdr only: the probe's quota), every other dialog sample (another
// kind's, pi's prose list) none. No agy screen sample has its idle or working box.
func TestDialog(t *testing.T) {
	k := agy(t, t.TempDir())
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	own := map[string]string{
		"agy-herdr-permission.txt": agents.DialogPermission,
		"agy-herdr-question.txt":   agents.DialogQuestion,
		"agy-herdr-trust.txt":      agents.DialogTrust,
		"agy-hc-trust.txt":         agents.DialogTrust,
		"agy-rex-trust.txt":        agents.DialogTrust,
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
}
