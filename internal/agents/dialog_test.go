package agents_test

import (
	"errors"
	"slices"
	"testing"

	"obor/internal/agents"
)

// dialogKind is a kind whose Dialog answers dialog, ok as given, noting the rows it was asked with.
type dialogKind struct {
	agents.Kind
	call   bool
	dialog string
	ok     bool
	asked  []string
}

func (k *dialogKind) Caps() agents.Caps { return agents.Caps{DialogCall: k.call} }
func (k *dialogKind) Dialog(rows []string) (string, bool) {
	k.asked = rows
	return k.dialog, k.ok
}

// DialogOnScreen asks the kind with the screen's rows as the page counts them and keeps a dialog type; a kind without
// Caps.DialogCall is never asked, and a kind that finds none or answers another word gives none.
func TestDialogOnScreen(t *testing.T) {
	const text = "Do you want to proceed?\r\n❯ 1. Yes\nEsc to cancel\n"
	rows := []string{"Do you want to proceed?", "❯ 1. Yes", "Esc to cancel", ""}
	for _, c := range []struct {
		name, dialog string
		call, ok     bool
		want         string
	}{
		{"a permission", agents.DialogPermission, true, true, agents.DialogPermission},
		{"a kind without the call", agents.DialogPermission, false, true, ""},
		{"no dialog found", "", true, false, ""},
		{"another word", "menu", true, true, ""},
	} {
		k := &dialogKind{call: c.call, dialog: c.dialog, ok: c.ok}
		if got := agents.DialogOnScreen(k, text); got != c.want {
			t.Errorf("%s: DialogOnScreen = %q, want %q", c.name, got, c.want)
		}
		if asked := c.call && !slices.Equal(k.asked, rows); asked || !c.call && k.asked != nil {
			t.Errorf("%s: asked with %q, want %q (nil without the call)", c.name, k.asked, rows)
		}
	}
	if got := agents.DialogOnScreen(nil, text); got != "" {
		t.Errorf("no kind: DialogOnScreen = %q, want none", got)
	}
}

// DialogType: a note that names a type wins and reads no screen; a note that names none reads the screen once and takes
// the kind's type there; a failed read, no reader, no kind or a kind without the call is no type (a kind without the
// call reads no screen).
func TestDialogType(t *testing.T) {
	question := &dialogKind{call: true, dialog: agents.DialogQuestion, ok: true}
	for _, c := range []struct {
		name, note string
		k          agents.Kind
		screenErr  error
		noReader   bool
		want       string
		reads      int
	}{
		{"a note's type", "permission: approve Bash: ls", question, nil, false, agents.DialogPermission, 0},
		{"no note: the screen's", "", question, nil, false, agents.DialogQuestion, 1},
		{"a note that names none: the screen's", "Input needs response", question, nil, false, agents.DialogQuestion, 1},
		{"a failed read", "", question, errors.New("gone"), false, "", 1},
		{"no reader", "", question, nil, true, "", 0},
		{"no kind", "", nil, nil, false, "", 0},
		{"a kind without the call", "", &dialogKind{dialog: agents.DialogQuestion, ok: true}, nil, false, "", 0},
	} {
		reads := 0
		screen := func() (string, error) { reads++; return "the screen", c.screenErr }
		if c.noReader {
			screen = nil
		}
		if got := agents.DialogType(c.k, c.note, screen); got != c.want || reads != c.reads {
			t.Errorf("%s: DialogType = %q with %d screen reads, want %q with %d", c.name, got, reads, c.want, c.reads)
		}
	}
}

// BottomRows are the last n non-blank rows, trimmed, the bottom last.
func TestBottomRows(t *testing.T) {
	rows := []string{"top", "  a  ", "", "\tb", "   ", ""}
	if got, want := agents.BottomRows(rows, 2), []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("BottomRows(2) = %q, want %q", got, want)
	}
	if got, want := agents.BottomRows(rows, 9), []string{"top", "a", "b"}; !slices.Equal(got, want) {
		t.Errorf("BottomRows(9) = %q, want %q", got, want)
	}
}

// DialogOf names the dialog type of a blocked pane's note by its first word (hc's and Rex's notes); a note that names
// no type, and herdr's empty one, name none.
func TestDialogOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ note, want string }{
		{"permission: approve Bash: touch perm-1.txt", agents.DialogPermission},
		{"question: answer: Which colour do you prefer? (Red · Green · Blue)", agents.DialogQuestion},
		{"question: Input needs response", agents.DialogQuestion},
		{"permission", agents.DialogPermission},
		{"permission: trust this folder", agents.DialogPermission},
		{"Trust: this folder", agents.DialogTrust},
		{"", ""},
		{"error: quota", ""},
		{"questions about it", ""},
	} {
		if got := agents.DialogOf(c.note); got != c.want {
			t.Errorf("DialogOf(%q) = %q, want %q", c.note, got, c.want)
		}
	}
}

// The answer's text rule per kind × dialog type, the probe's table (docs/research/console-probes-dialogs.md): a text
// reaches a question's free-text choice on Claude, Codex (once opened) and OpenCode; never agy's (Enter picks the
// selected choice), never a permission or trust dialog of any kind, and pi has no dialogs. Digits answer every
// numbered permission and question dialog, never a trust dialog or OpenCode's one-row permission.
func TestDialogFactsPerKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind                              string
		permDigits, questDigits, questTxt bool
	}{
		{"claude", true, true, true},
		{"codex", true, true, true},
		{"opencode", false, true, true},
		{"agy", true, true, false},
		{"pi", false, false, false},
	} {
		k, ok := kinds.Lookup(c.kind)
		if !ok {
			t.Fatalf("precondition: no kind %s", c.kind)
		}
		d := k.Caps().Dialog
		text := func(note string) bool { return d.Of(agents.DialogOf(note)).Text }
		if got := text("question: answer: Which colour?"); got != c.questTxt {
			t.Errorf("%s question: text %v, want %v", c.kind, got, c.questTxt)
		}
		for _, note := range []string{"permission: approve Bash: ls", "permission: trust this folder", "trust", ""} {
			if text(note) {
				t.Errorf("%s at note %q takes a text, want none (Enter there approves, or no type is named)", c.kind, note)
			}
		}
		if d.Permission.Digits != c.permDigits || d.Question.Digits != c.questDigits || d.Trust.Digits {
			t.Errorf("%s digits: permission %v, question %v, trust %v; want %v, %v, false", c.kind, d.Permission.Digits,
				d.Question.Digits, d.Trust.Digits, c.permDigits, c.questDigits)
		}
	}
}
