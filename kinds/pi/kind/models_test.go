package kind

import (
	"slices"
	"strings"
	"testing"
)

// parseModels reads pi's table: one line per model, its provider and model id first, then the row's columns. The header
// line, a notice, a blank line and a line without token counts are no model.
func TestParseModels(t *testing.T) {
	out := "pi: using the saved model catalog\n" +
		"provider      model                       context  max-out  thinking  images\n" +
		"anthropic     claude-sonnet-5-5           1M       128K     yes       yes\n" +
		"\n" +
		"  openai-codex  gpt-6.1-sol  500K  128K  yes  yes\r\n" +
		"onlyaword\n"
	got := parseModels([]byte(out))
	want := []model{{id: "anthropic/claude-sonnet-5-5"}, {id: "openai-codex/gpt-6.1-sol"}}
	if !slices.Equal(got, want) {
		t.Errorf("parseModels = %+v, want %+v", got, want)
	}
	if got := parseModels([]byte("provider  model\n")); len(got) != 0 {
		t.Errorf("parseModels of the header alone = %+v, want none", got)
	}
	for _, noList := range []string{
		"No models available. Log in with `pi auth login` for a provider, then use /model to select a model.",
		"No models matching \"zzz\"",
		"No model selected.\n\nThen use /model to select a model.",
	} {
		if got := parseModels([]byte(noList)); len(got) != 0 {
			t.Errorf("parseModels(%q) = %+v, want none", noList, got)
		}
	}
}

// idLine puts the ids on one line and cuts a long list after idsMax bytes at an id's end with an ellipsis.
func TestIdLine(t *testing.T) {
	if got := idLine([]model{{id: "a/b"}, {id: "c/d"}}); got != "a/b, c/d" {
		t.Errorf("idLine = %q, want %q", got, "a/b, c/d")
	}
	long := make([]model, 100)
	for i := range long {
		long[i] = model{id: "anthropic/claude-sonnet-5-5"}
	}
	got := idLine(long)
	cut := strings.TrimSuffix(got, ", …")
	if cut == got || len(cut) > idsMax || strings.Contains(got, "\n") {
		t.Fatalf("a long list's line = %q, want it cut at an id's end with an ellipsis", got)
	}
	if last := cut[strings.LastIndex(cut, ", ")+2:]; last != "anthropic/claude-sonnet-5-5" {
		t.Errorf("a long list's line ends mid-id: %q", got)
	}
}
