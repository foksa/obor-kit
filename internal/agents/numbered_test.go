package agents_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"obor/internal/agents"
)

// numbered is a NumberedRead's choices as a table row names them: labels, second lines and the cursor's digit.
type numbered struct {
	labels  []string
	seconds []string
	cursor  int
}

// The numbered reader over every dialog the probe saved (testdata/dialogs: the screen's last 30 rows as text,
// docs/research/console-probes-dialogs.md): each one's choices in order with their second lines, and the digit the
// cursor glyph marks (Claude's ❯, Codex's ›, agy's >; OpenCode marks its highlight in colour alone, so none); a dialog
// with no numbered choice (Claude's, agy's trust; OpenCode's permission row) reads none.
func TestNumberedReadOnTheDialogs(t *testing.T) {
	claudeQ := func(word string, cap bool) *numbered {
		var seconds []string
		for _, c := range []string{"red", "green", "blue"} {
			if cap {
				c = strings.ToUpper(c[:1]) + c[1:]
			}
			seconds = append(seconds, word+" "+c)
		}
		return &numbered{labels: []string{"Red", "Green", "Blue", "Type something.", "Chat about this"},
			seconds: append(seconds, "", ""), cursor: 1}
	}
	claudeP := func(two, twoSecond string) *numbered {
		return &numbered{labels: []string{"Yes", two, "Yes, and switch to auto mode · auto mode handles these prompts for you", "No"},
			seconds: []string{"", twoSecond, "", ""}, cursor: 1}
	}
	codexP := func(wrapped bool) *numbered {
		two, second := "Yes, and don't ask again for commands that start with `touch perm-1.txt` (p)", ""
		if wrapped {
			two, second = "Yes, and don't ask again for commands that start with `touch perm-1.txt`", "(p)"
		}
		return &numbered{labels: []string{"Yes, proceed (y)", two, "No, and tell Codex what to do differently (esc)"},
			seconds: []string{"", second, ""}, cursor: 1}
	}
	codexQ := &numbered{labels: []string{"Red", "Green", "Blue", "Other"}, seconds: []string{"", "", "", ""}, cursor: 1}
	codexT := &numbered{labels: []string{"Trust and continue", "Back to Agent Command Center"}, seconds: []string{"", ""}, cursor: 1}
	opencodeQ := func(seconds ...string) *numbered {
		return &numbered{labels: []string{"Red", "Green", "Blue", "Type your own answer"}, seconds: append(seconds, "")}
	}
	dialogs := map[string]*numbered{
		"claude-herdr-question.txt": claudeQ("Choose", true),
		"claude-hc-question.txt":    claudeQ("Choose", false),
		"claude-rex-question.txt":   claudeQ("Choose", false),
		"claude-herdr-permission.txt": claudeP("Yes, and always allow access to",
			"/tmp/obc-dlg-1675516341/w/claude-3 from this project"),
		"claude-hc-permission.txt": claudeP("Yes, and always allow access to /private/tmp/obd-619655915/w/claude-3 from this project", ""),
		"claude-rex-permission.txt": claudeP("Yes, and always allow access to /private/tmp/obdr-2687581892/w/claude-3",
			"from this project"),
		"claude-herdr-trust.txt":     nil,
		"claude-hc-trust.txt":        nil,
		"claude-rex-trust.txt":       nil,
		"codex-herdr-permission.txt": codexP(false),
		"codex-hc-permission.txt":    codexP(false),
		"codex-rex-permission.txt":   codexP(true),
		"codex-herdr-question.txt":   nil, // held behind ⇧←: a bulleted list, no choices on screen
		"codex-hc-question.txt":      codexQ,
		"codex-rex-question.txt":     codexQ,
		"codex-herdr-trust.txt":      codexT,
		"codex-hc-trust.txt":         codexT,
		"codex-rex-trust.txt":        codexT,
		"opencode-herdr-question.txt": opencodeQ("Prefer the colour red", "Prefer the colour green",
			"Prefer the colour blue"),
		"opencode-hc-question.txt":      opencodeQ("Prefer red", "Prefer green", "Prefer blue"),
		"opencode-rex-question.txt":     opencodeQ("The colour red.", "The colour green.", "The colour blue."),
		"opencode-herdr-permission.txt": nil, // one row: Allow once  Always allow  Reject
		"opencode-hc-permission.txt":    nil,
		"opencode-rex-permission.txt":   nil,
		"agy-herdr-permission.txt": {labels: []string{"Yes, run command",
			"Yes, and always allow in this conversation for commands that start with 'touch'",
			"Yes, and always allow for commands that start with 'touch' (Persist to settings.json)", "No, cancel"},
			seconds: []string{"", "", "", ""}, cursor: 1},
		"agy-herdr-question.txt": {labels: []string{"Red", "Green", "Blue", "Write-in..."},
			seconds: []string{"", "", "", ""}, cursor: 1},
		"agy-herdr-trust.txt": nil,
		"agy-hc-trust.txt":    nil,
		"agy-rex-trust.txt":   nil,
		// no dialog: pi's numbered list in prose reads as choices; a row reads choices only while the agent is blocked
		"pi-hc-no-dialog-prose-list.txt": {labels: []string{"read - Read file contents", "bash - Execute bash commands",
			"edit - Edit files", "write - Write files"}, seconds: []string{"", "", "", ""}},
	}
	files, err := filepath.Glob(filepath.Join("testdata", "dialogs", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(dialogs) {
		t.Fatalf("precondition: %d samples, %d rows: every sample has a row", len(files), len(dialogs))
	}
	for _, path := range files {
		name := filepath.Base(path)
		want, listed := dialogs[name]
		if !listed {
			t.Errorf("%s: no row", name)
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rows := agents.ScreenRows(string(b))
		if len(rows) <= 5 {
			t.Fatalf("precondition: %s has %d rows", name, len(rows))
		}
		got, ok := agents.NumberedRead(rows)
		if want == nil {
			if ok {
				t.Errorf("%s: read %+v, want none", name, got)
			}
			continue
		}
		if !ok {
			t.Errorf("%s: read none, want %+v", name, *want)
			continue
		}
		var digits []int
		var labels, seconds []string
		for _, c := range got.Choices {
			digits, labels, seconds = append(digits, c.Digit), append(labels, c.Label), append(seconds, c.Second)
		}
		wantDigits := make([]int, len(want.labels))
		for i := range wantDigits {
			wantDigits[i] = i + 1
		}
		if !reflect.DeepEqual(digits, wantDigits) || !reflect.DeepEqual(labels, want.labels) ||
			!reflect.DeepEqual(seconds, want.seconds) || got.Cursor != want.cursor {
			t.Errorf("%s: read digits %v labels %q seconds %q cursor %d, want %v %q %q %d", name, digits, labels, seconds,
				got.Cursor, wantDigits, want.labels, want.seconds, want.cursor)
		}
		if len(got.Actions) != 0 || got.Steps != nil || got.Step != 0 {
			t.Errorf("%s: read %+v takes actions or names steps, want choices alone", name, got)
		}
	}
}

// The numbered reader's run rule on rows built by hand: the cases no sample has.
func TestNumberedReadRules(t *testing.T) {
	labels := func(rows ...string) []string {
		r, ok := agents.NumberedRead(rows)
		if !ok {
			return nil
		}
		var out []string
		for _, c := range r.Choices {
			out = append(out, c.Label+"|"+c.Second)
		}
		return out
	}
	for _, c := range []struct {
		name string
		rows []string
		want []string
	}{
		{"the last run of choices is the dialog: an earlier numbered list is not",
			[]string{"1. old", "2. list", "prose", "", "Pick one", "1. A", "2. B"}, []string{"A|", "B|"}},
		{"a number out of order ends the run; a rule between two choices does not",
			[]string{"1. A", "────", "2. B", "4. D", "3. C"}, []string{"A|", "B|"}},
		{"a row indented no deeper than the digit is no second line, and ends the run",
			[]string{"  1. A", "     a", "  b", "  2. B"}, []string{"A|a"}},
		{"a second line after a rule is none: it ends the run",
			[]string{"  1. A", "  ────", "     a", "  2. B"}, []string{"A|"}},
		{"OpenCode's gutter is blanked, so its rows read at the screen's columns",
			[]string{"┃ 1. A", "┃    a", "┃ 2. B"}, []string{"A|a", "B|"}},
		{"no numbered row: none", []string{"> Yes, I trust this folder", "  No, exit"}, nil},
		{"no rows: none", nil, nil},
	} {
		if got := labels(c.rows...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		name string
		rows []string
		want int
	}{
		{"one glyph marks its choice", []string{"  1. A", "› 2. B", "  3. C"}, 2},
		{"two glyphs mark none", []string{"❯ 1. A", "❯ 2. B", "  3. C"}, 0},
		{"no glyph marks none", []string{"1. A", "2. B"}, 0},
	} {
		if r, ok := agents.NumberedRead(c.rows); !ok || r.Cursor != c.want {
			t.Errorf("%s: cursor %d (read %v), want %d", c.name, r.Cursor, ok, c.want)
		}
	}
}
