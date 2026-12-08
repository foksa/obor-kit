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
// samples on each terminal gives its type (it has no trust dialog; its question with its free-text choice `4. Type your
// own answer`), every other dialog sample (another kind's, pi's
// prose list) none; of the screen samples, OpenCode's dialog (a question) gives question, idle, working and its home
// screen none.
func TestDialog(t *testing.T) {
	k := opencode(t, t.TempDir())
	if !k.Caps().DialogCall {
		t.Fatal("precondition: the manifest says dialog_call")
	}
	perm := agents.ScreenDialog{Type: agents.DialogPermission}
	q := func(free int) agents.ScreenDialog {
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free}
	}
	own := map[string]agents.ScreenDialog{
		"opencode-herdr-permission.txt": perm,
		"opencode-hc-permission.txt":    perm,
		"opencode-rex-permission.txt":   perm,
		"opencode-herdr-question.txt":   q(4),
		"opencode-hc-question.txt":      q(4),
		"opencode-rex-question.txt":     q(4),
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
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
	for name, want := range map[string]agents.ScreenDialog{
		"herdr-opencode-dialog.txt": q(4), "hc-opencode-dialog.txt": q(4),
		"rex-opencode-dialog.txt": q(4),
		"herdr-opencode-idle.txt": agents.ScreenDialog{}, "hc-opencode-idle.txt": agents.ScreenDialog{}, "rex-opencode-idle.txt": agents.ScreenDialog{},
		"herdr-opencode-working.txt": agents.ScreenDialog{}, "hc-opencode-working.txt": agents.ScreenDialog{}, "rex-opencode-working.txt": agents.ScreenDialog{},
		"herdr-opencode-home.txt": agents.ScreenDialog{},
	} {
		if got := agents.DialogOnScreen(k, sample(t, name)); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
}

// captures are the question probes' screens, from this package's directory.
var captures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "question")

// Dialog on the question probe's frames read whole (questionFrame: the `⇆ tab` hints): the first of several questions
// is a question with its free choice 4, as a single question is; a multi-select, the free row's open box and the Submit
// page are questions with no free-text choice (text with Enter there is not one answer).
func TestDialogQuestionFrames(t *testing.T) {
	k := opencode(t, t.TempDir())
	for name, want := range map[string]agents.ScreenDialog{
		"opencode-keys-0-open.txt":  {Type: agents.DialogQuestion, Free: 4},
		"opencode-keys-1-2.txt":     {Type: agents.DialogQuestion},
		"opencode-keys-4-4.txt":     {Type: agents.DialogQuestion},
		"opencode-keys-6-enter.txt": {Type: agents.DialogQuestion},
		"opencode-keys-7-tab.txt":   {Type: agents.DialogQuestion},
	} {
		b, err := os.ReadFile(filepath.Join(captures, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := agents.DialogOnScreen(k, string(b)); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
}
