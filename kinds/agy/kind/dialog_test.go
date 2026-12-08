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

// Dialog is agy's rule through the protocol as obor calls it (agents.DialogOnScreen): each of agy's dialog samples
// gives its type (its permission, question and file-access dialogs on herdr only: the probe's quota; its question's
// `Write-in...` is no free-text choice), every other dialog sample (another
// kind's, pi's prose list) none. Its file-access dialogs are the capture's (tests/conformance KIND=access).
// No agy screen sample has its idle or working box.
func TestDialog(t *testing.T) {
	k := agy(t, t.TempDir())
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	perm, trust := agents.ScreenDialog{Type: agents.DialogPermission}, agents.ScreenDialog{Type: agents.DialogTrust}
	q := func(free int) agents.ScreenDialog {
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free}
	}
	own := map[string]agents.ScreenDialog{
		"agy-herdr-permission.txt":   perm,
		"agy-herdr-access-read.txt":  perm,
		"agy-herdr-access-write.txt": perm,
		"agy-herdr-access-edit.txt":  perm,
		"agy-herdr-question.txt":     q(0),
		"agy-herdr-trust.txt":        trust,
		"agy-hc-trust.txt":           trust,
		"agy-rex-trust.txt":          trust,
	}
	files, err := filepath.Glob(filepath.Join(dialogs, "*.txt"))
	if err != nil || len(files) != 33 {
		t.Fatalf("precondition: %d dialog samples in %s (%v), want 33", len(files), dialogs, err)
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
}

// Dialog on agy's idle input box: the box's hint row alone (`? for shortcuts` with the mode row beside it), no dialog.
func TestDialogInputBox(t *testing.T) {
	k := agy(t, t.TempDir())
	box := strings.Join([]string{
		"● Explored 1 file (read-me.txt) (ctrl+o to expand)",
		"",
		"  READ-DONE",
		"",
		"───────────────────────────────────────────────────────────────────────────────────────────────────────────────────────",
		">",
		"───────────────────────────────────────────────────────────────────────────────────────────────────────────────────────",
		"? for shortcuts                                                                              auto · Gemini 4 Neon · low",
	}, "\n")
	if got := agents.DialogOnScreen(k, box); got != (agents.ScreenDialog{}) {
		t.Errorf("the input box: DialogOnScreen = %+v, want no dialog", got)
	}
}

// captures are the question probes' screens, from this package's directory.
var captures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "question")

// Dialog on the question probe's frames read whole (questionFrame: the `→ Next` and `space Toggle` hints, the
// write-in's open box): each is a question with no free-text choice (agy's write-in takes no typed text until selected).
func TestDialogQuestionFrames(t *testing.T) {
	k := agy(t, t.TempDir())
	for _, name := range []string{"agy-multi-0-open.txt", "agy-multi-1-2.txt", "agy-multi-3-3.txt", "agy-writein-1-4.txt",
		"agy-writein-2-text.txt"} {
		b, err := os.ReadFile(filepath.Join(captures, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := agents.DialogOnScreen(k, string(b)); got != (agents.ScreenDialog{Type: agents.DialogQuestion}) {
			t.Errorf("%s: DialogOnScreen = %+v, want a question with no free-text choice", name, got)
		}
	}
}
