package kind_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/kinds/opencode/kind"
)

// NoInput is OpenCode's rule through the protocol as obor asks it (agents.NoInput), over the screens captured live from
// OpenCode 2.6.7 on herdr (testdata/input, the size in a name the client's; a prompt typed at each yes- screen arrived):
// a no- screen gives its reason, a yes- screen none, and none on the page's samples of the three terminals either. What
// a draft or a conversation quotes above a ready box is not read as the screen's own.
func TestNoInput(t *testing.T) {
	k := opencode(t, t.TempDir())
	if !k.Caps().NoInputCall {
		t.Fatal("precondition: the manifest says no_input_call")
	}
	const drawn, model, news = "it has not drawn its screen", "its input box names no loaded model",
		"its \"What's new\" dialog is open: Enter closes it"
	why := func(text string) string { return k.NoInput(agents.ScreenRows(text)) }
	want := map[string]string{
		"no-start-line.txt": drawn, "no-start-line-46x14.txt": drawn,
		"no-home-loading.txt": model, "no-home-loading-40x10.txt": model, "no-home-provider.txt": model,
		"no-resumed-loading.txt": model, "no-resumed-unavailable.txt": model,
		"no-highlights.txt": news, "no-highlights-60x20.txt": news, "no-highlights-150x110.txt": news,
	}
	files, err := filepath.Glob(filepath.Join("testdata", "input", "*.txt"))
	if err != nil || len(files) != 21 {
		t.Fatalf("precondition: %d screens (%v), want 21", len(files), err)
	}
	text := map[string]string{}
	for _, path := range files {
		name := filepath.Base(path)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text[name] = string(b)
		if refused := want[name] != ""; refused != strings.HasPrefix(name, "no-") {
			t.Fatalf("precondition: %s has the reason %q", name, want[name])
		}
		if got := why(text[name]); got != want[name] {
			t.Errorf("%s: %q, want %q", name, got, want[name])
		}
	}
	for _, term := range []string{"herdr", "hc", "rex"} {
		for _, state := range []string{"idle", "working", "dialog"} {
			if got := why(sample(t, term+"-opencode-"+state+".txt")); got != "" {
				t.Errorf("%s %s: %q, want none", term, state, got)
			}
		}
	}
	ready := text["yes-session-46x14.txt"]
	for name, c := range map[string]struct{ screen, want string }{
		"blank":                                {"\n\n  \n", drawn},
		"a shell that ran something else":      {"user@host proj % ls\n", ""},
		"a conversation quoting the dialog":    {text["no-highlights-60x20.txt"] + ready, ""},
		"a conversation quoting a loading box": {text["no-resumed-unavailable.txt"] + ready, ""},
		"a conversation quoting the start":     {"  opencode --standalone\n" + ready, ""},
	} {
		if got := why(c.screen); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if !strings.Contains(text["no-start-line.txt"], kind.FixedArgs[0]) {
		t.Errorf("the start's line on the screen has no %s: the rule reads it there", kind.FixedArgs[0])
	}
}
