package agents_test

import (
	"errors"
	"slices"
	"testing"

	"obor/internal/agents"
)

// dialogKind is a kind whose Dialog answers d, ok as given, noting the rows it was asked with.
type dialogKind struct {
	agents.Kind
	call  bool
	d     agents.ScreenDialog
	ok    bool
	asked []string
}

func (k *dialogKind) Caps() agents.Caps { return agents.Caps{DialogCall: k.call} }
func (k *dialogKind) Dialog(rows []string) (agents.ScreenDialog, bool) {
	k.asked = rows
	return k.d, k.ok
}

// DialogOnScreen asks the kind with the screen's rows as the page counts them and keeps a dialog type, and a free-text
// choice only on a question as a digit 1-9; a kind without Caps.DialogCall is never asked, and a kind that finds none or
// answers another word gives none.
func TestDialogOnScreen(t *testing.T) {
	const text = "Do you want to proceed?\r\n❯ 1. Yes\nEsc to cancel\n"
	rows := []string{"Do you want to proceed?", "❯ 1. Yes", "Esc to cancel", ""}
	q := func(free int, typed bool) agents.ScreenDialog {
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: free, Typed: typed}
	}
	for _, c := range []struct {
		name     string
		d        agents.ScreenDialog
		call, ok bool
		want     agents.ScreenDialog
	}{
		{"a permission", agents.ScreenDialog{Type: agents.DialogPermission}, true, true, agents.ScreenDialog{Type: agents.DialogPermission}},
		{"a question's typed free choice", q(3, true), true, true, q(3, true)},
		{"a question without one", q(0, false), true, true, q(0, false)},
		{"a free choice past 9", q(12, true), true, true, q(0, false)},
		{"a permission's free choice", agents.ScreenDialog{Type: agents.DialogPermission, Free: 2, Typed: true}, true, true,
			agents.ScreenDialog{Type: agents.DialogPermission}},
		{"a kind without the call", agents.ScreenDialog{Type: agents.DialogPermission}, false, true, agents.ScreenDialog{}},
		{"no dialog found", agents.ScreenDialog{}, true, false, agents.ScreenDialog{}},
		{"another word", agents.ScreenDialog{Type: "menu", Free: 1}, true, true, agents.ScreenDialog{}},
	} {
		k := &dialogKind{call: c.call, d: c.d, ok: c.ok}
		if got := agents.DialogOnScreen(k, text); got != c.want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", c.name, got, c.want)
		}
		if asked := c.call && !slices.Equal(k.asked, rows); asked || !c.call && k.asked != nil {
			t.Errorf("%s: asked with %q, want %q (nil without the call)", c.name, k.asked, rows)
		}
	}
	if got := agents.DialogOnScreen(nil, text); got != (agents.ScreenDialog{}) {
		t.Errorf("no kind: DialogOnScreen = %+v, want none", got)
	}
}

// DialogAt: a note that names a type wins, and the screen is read once also under it for the free-text choice (kept
// only on a question); a note that names none reads the screen once and takes the kind's dialog there; a failed read,
// no reader, no kind or a kind without the call is the note's type alone with no free-text choice (a kind without the
// call reads no screen).
func TestDialogAt(t *testing.T) {
	typed := agents.ScreenDialog{Type: agents.DialogQuestion, Free: 3, Typed: true}
	question := &dialogKind{call: true, d: typed, ok: true}
	review := &dialogKind{call: true, d: agents.ScreenDialog{Type: agents.DialogQuestion}, ok: true}
	for _, c := range []struct {
		name, note string
		k          agents.Kind
		screenErr  error
		noReader   bool
		want       agents.ScreenDialog
		reads      int
	}{
		{"a question note: the screen's free choice", "question: answer: Which colour?", question, nil, false, typed, 1},
		{"a question note, a screen without a free choice", "question: Input needs response", review, nil, false,
			agents.ScreenDialog{Type: agents.DialogQuestion}, 1},
		{"a permission note: no free choice", "permission: approve Bash: ls", question, nil, false,
			agents.ScreenDialog{Type: agents.DialogPermission}, 1},
		{"no note: the screen's", "", question, nil, false, typed, 1},
		{"a note that names none: the screen's", "Input needs response", question, nil, false, typed, 1},
		{"a failed read", "", question, errors.New("gone"), false, agents.ScreenDialog{}, 1},
		{"a question note, a failed read", "question: x", question, errors.New("gone"), false,
			agents.ScreenDialog{Type: agents.DialogQuestion}, 1},
		{"no reader", "question: x", question, nil, true, agents.ScreenDialog{Type: agents.DialogQuestion}, 0},
		{"no kind", "", nil, nil, false, agents.ScreenDialog{}, 0},
		{"a kind without the call", "", &dialogKind{d: typed, ok: true}, nil, false, agents.ScreenDialog{}, 0},
	} {
		reads := 0
		screen := func() (string, error) { reads++; return "the screen", c.screenErr }
		if c.noReader {
			screen = nil
		}
		if got := agents.DialogAt(c.k, c.note, screen); got != c.want || reads != c.reads {
			t.Errorf("%s: DialogAt = %+v with %d screen reads, want %+v with %d", c.name, got, reads, c.want, c.reads)
		}
	}
}

// FreeChoice finds a question's free-text choice by its label, Claude's, OpenCode's and Codex's, with any selection
// mark; another label, a row that is no numbered choice, or a number past 9 is none.
func TestFreeChoice(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		rows []string
		want int
	}{
		{"Claude's", []string{"❯ 1. Red", "2. Green", "  3. Type something."}, 3},
		{"OpenCode's", []string{"1. Red", "4. Type your own answer"}, 4},
		{"Codex's, selected", []string{"1. Red", "› 4. Other"}, 4},
		{"agy's write-in", []string{"> 1. Red", "4. Write-in..."}, 0},
		{"a typed text", []string{"1. Red", "❯ 3. Keep them for now"}, 0},
		{"a label in prose", []string{"Other", "Type something."}, 0},
		{"a number past 9", []string{"12. Other"}, 0},
	} {
		if got := agents.FreeChoice(c.rows); got != c.want {
			t.Errorf("%s: FreeChoice = %d, want %d", c.name, got, c.want)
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
// numbered permission and question dialog, never a trust dialog or OpenCode's one-row permission. A question's text
// goes only after its free-text choice's key on Claude, OpenCode and agy (keyed); Codex takes it alone.
func TestDialogFactsPerKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind                                     string
		permDigits, questDigits, questTxt, keyed bool
	}{
		{"claude", true, true, true, true},
		{"codex", true, true, true, false},
		{"opencode", false, true, true, true},
		{"agy", true, true, false, true},
		{"pi", false, false, false, false},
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
		if d.Question.Keyed != c.keyed || d.Permission.Keyed || d.Trust.Keyed {
			t.Errorf("%s keyed: question %v, permission %v, trust %v; want %v, false, false", c.kind, d.Question.Keyed,
				d.Permission.Keyed, d.Trust.Keyed, c.keyed)
		}
	}
}
