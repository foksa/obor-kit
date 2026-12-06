package kind_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"obor/internal/agents"
)

// captures are the question probe's screens (tests/conformance/live_question.go), from this package's directory.
var captures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "question")

// Question is OpenCode's reader through the protocol as obor calls it (agents.QuestionOnScreen), over every OpenCode
// capture of the question probe and the single-question samples on hc and Rex: the first question open (no step or
// cursor in text, the free row empty); the multi-select with its boxes as each key left them; the free row's box open
// and empty, then holding `Kiwi`, then closed with `Kiwi` ticked; the Submit page a review with no rows; the chat after
// the answer none; hc's and Rex's single question (hc's path on the gutter's last row aside). Several questions
// name their tabs, the last one the Submit page (Review); a single question has none. From the later probes: a
// single question's own-answer box (`enter submit  esc close`) open empty and holding `jade`, the Submit page after a
// single choice that is the last of several, and a single choice's own-answer box among several (`⇆ tab  enter confirm
// esc close`) open empty.
func TestQuestion(t *testing.T) {
	k := opencode(t, t.TempDir())
	if !k.Caps().QuestionCall {
		t.Fatal("precondition: the manifest says question_call")
	}
	single := agents.ScreenQuestion{Title: "Which colour do you prefer?", Free: 4,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Green"}, {Digit: 3, Label: "Blue"},
			{Digit: 4, Label: "Type your own answer"}}}
	tabs := []agents.QuestionTab{{Label: "Colour"}, {Label: "Fruits"}, {Label: "Submit", Review: true}}
	first := single
	first.Tabs = tabs
	fruits := func(apple, cherry bool, own string, ticked, open bool) *agents.ScreenQuestion {
		label := own
		if own == "" {
			label = "Type your own answer"
		}
		return &agents.ScreenQuestion{Title: "Which fruits do you like?", Multi: true, Free: 4, Typed: own, Open: open,
			Tabs: tabs,
			Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple", Ticked: apple}, {Digit: 2, Label: "Banana"},
				{Digit: 3, Label: "Cherry", Ticked: cherry}, {Digit: 4, Label: label, Ticked: ticked}}}
	}
	singleWith := func(base agents.ScreenQuestion, edit func(*agents.ScreenQuestion)) *agents.ScreenQuestion {
		q := base
		q.Rows = append([]agents.QuestionRow(nil), single.Rows...)
		edit(&q)
		return &q
	}
	for path, want := range map[string]*agents.ScreenQuestion{
		filepath.Join(captures, "opencode-keys-0-open.txt"):   &first,
		filepath.Join(captures, "opencode-keys-1-2.txt"):      fruits(false, false, "", false, false),
		filepath.Join(captures, "opencode-keys-2-1.txt"):      fruits(true, false, "", false, false),
		filepath.Join(captures, "opencode-keys-3-3.txt"):      fruits(true, true, "", false, false),
		filepath.Join(captures, "opencode-keys-4-4.txt"):      fruits(true, true, "", true, true),
		filepath.Join(captures, "opencode-keys-5-text.txt"):   fruits(true, true, "Kiwi", true, true),
		filepath.Join(captures, "opencode-keys-6-enter.txt"):  fruits(true, true, "Kiwi", true, false),
		filepath.Join(captures, "opencode-keys-7-tab.txt"):    {Review: true, Tabs: tabs},
		filepath.Join(captures, "opencode-keys-8-enter2.txt"): nil,
		filepath.Join(dialogs, "opencode-hc-question.txt"):    &single,
		filepath.Join(dialogs, "opencode-rex-question.txt"):   &single,
		filepath.Join(captures, "opencode-textone-1-4.txt"):   singleWith(single, func(q *agents.ScreenQuestion) { q.Open = true }),
		filepath.Join(captures, "opencode-textone-2-text.txt"): singleWith(single, func(q *agents.ScreenQuestion) {
			q.Open, q.Typed, q.Rows[3].Label = true, "jade", "jade"
		}),
		filepath.Join(captures, "opencode-lastsingle-4-2.txt"): {Review: true, Tabs: []agents.QuestionTab{{Label: "Fruits"}, {Label: "Colour"},
			{Label: "Submit", Review: true}}},
		filepath.Join(captures, "opencode-carry-1-4.txt"): singleWith(first, func(q *agents.ScreenQuestion) { q.Open = true }),
	} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := agents.QuestionOnScreen(k, string(b))
		switch name := filepath.Base(path); {
		case want == nil && ok:
			t.Errorf("%s: QuestionOnScreen = %+v, want none", name, got)
		case want != nil && (!ok || !reflect.DeepEqual(unplaced(got), *want)):
			t.Errorf("%s: QuestionOnScreen = %+v (ok %v),\nwant %+v", name, got, ok, *want)
		}
	}
	files, err := filepath.Glob(filepath.Join(captures, "opencode-keys-*.txt"))
	if err != nil || len(files) != 9 {
		t.Errorf("%d OpenCode captures of the first walk in %s (%v), want the 9 the table reads", len(files), captures, err)
	}
}

// unplaced is q without its rows' screen rows (QuestionRow.Row; agents' TestQuestionRowsPlaced checks them on every
// capture).
func unplaced(q agents.ScreenQuestion) agents.ScreenQuestion {
	for _, rows := range [][]agents.QuestionRow{q.Rows, q.Exits} {
		for i := range rows {
			rows[i].Row = 0
		}
	}
	return q
}

// Dialog on the question probe's frames the old rule did not know (the `⇆ tab` hints): the first of several questions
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
