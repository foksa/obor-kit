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
// on each terminal gives its type (its question with its free-text choice `4. Other`), but the question held behind
// shift+left on herdr (codex-herdr-question.txt), which gives none; every other dialog sample (another kind's, pi's
// prose list) none; the hooks' review of a start whose hash Codex refuses gives trust; of the screen samples, Codex's dialog (a permission) gives permission, idle and working none.
func TestDialog(t *testing.T) {
	k := codex(t)
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	perm, trust := agents.ScreenDialog{Type: agents.DialogPermission}, agents.ScreenDialog{Type: agents.DialogTrust}
	q := func(free int) agents.ScreenDialog {
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free}
	}
	own := map[string]agents.ScreenDialog{
		"codex-herdr-permission.txt": perm,
		"codex-hc-permission.txt":    perm,
		"codex-rex-permission.txt":   perm,
		"codex-herdr-question.txt":   agents.ScreenDialog{}, // held behind shift+left: a digit goes to the input
		"codex-hc-question.txt":      q(4),
		"codex-rex-question.txt":     q(4),
		"codex-herdr-trust.txt":      trust,
		"codex-hc-trust.txt":         trust,
		"codex-rex-trust.txt":        trust,
	}
	files, err := filepath.Glob(filepath.Join(dialogs, "*.txt"))
	if err != nil || len(files) != 35 {
		t.Fatalf("precondition: %d dialog samples in %s (%v), want 35", len(files), dialogs, err)
	}
	for _, path := range files {
		name := filepath.Base(path)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := agents.DialogOnScreen(k, string(b)), own[name]; got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
	review, err := os.ReadFile(filepath.Join(waitCaptures, "codex-review-hooks-review.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := agents.DialogOnScreen(k, string(review)); got != trust {
		t.Errorf("the hooks' review: DialogOnScreen = %+v, want %+v", got, trust)
	}
	for name, want := range map[string]agents.ScreenDialog{
		"herdr-codex-dialog.txt": perm, "hc-codex-dialog.txt": perm,
		"rex-codex-dialog.txt": perm,
		"herdr-codex-idle.txt": agents.ScreenDialog{}, "hc-codex-idle.txt": agents.ScreenDialog{}, "rex-codex-idle.txt": agents.ScreenDialog{},
		"herdr-codex-working.txt": agents.ScreenDialog{}, "hc-codex-working.txt": agents.ScreenDialog{}, "rex-codex-working.txt": agents.ScreenDialog{},
	} {
		if got := agents.DialogOnScreen(k, screen(t, name)); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
}
