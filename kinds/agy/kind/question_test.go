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

// Question is agy's reader through the protocol as obor calls it (agents.QuestionOnScreen), over every agy capture of
// the question probe and its single-question sample (agy's question has no hc or Rex sample): the first of two questions
// open (step 1 of 2, the cursor on 1, the write-in its free row 4); the multi-select step 2 with its boxes as each key
// left them and the cursor where the keys moved it; a single question (step 1 of 1), then its write-in's box open empty
// and holding `Purple`; the box after each answer none. From the later probes: a multi-select that is not the last
// question (step 1 of 2), and a multi-select's write-in box (`enter Submit All · esc Back`) open empty and holding
// `Kiwi`; the colour again after Back, Red chosen earlier marked `✓` (ticked, its label without the mark).
func TestQuestion(t *testing.T) {
	k := agy(t, t.TempDir())
	if !k.Caps().QuestionCall {
		t.Fatal("precondition: the manifest says question_call")
	}
	colour := func(steps, cursor int, typed string, open bool) *agents.ScreenQuestion {
		return &agents.ScreenQuestion{Step: 1, Steps: steps, Title: "Which colour do you prefer?", Free: 4,
			Cursor: cursor, Typed: typed, Open: open,
			Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Green"}, {Digit: 3, Label: "Blue"},
				{Digit: 4, Label: "Write-in..."}}}
	}
	fruits := func(apple, cherry bool, cursor int) *agents.ScreenQuestion {
		return &agents.ScreenQuestion{Step: 2, Steps: 2, Title: "Which fruits do you like?", Multi: true, Free: 4,
			Cursor: cursor, Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple", Ticked: apple},
				{Digit: 2, Label: "Banana"}, {Digit: 3, Label: "Cherry", Ticked: cherry}, {Digit: 4, Label: "Write-in..."}}}
	}
	chosen := colour(2, 1, "", false) // Back on the colour after Red: `> 1. ✓ Red`
	chosen.Rows[0].Ticked = true
	fruitsWith := func(edit func(*agents.ScreenQuestion)) *agents.ScreenQuestion {
		q := fruits(true, false, 4)
		edit(q)
		return q
	}
	for path, want := range map[string]*agents.ScreenQuestion{
		filepath.Join(captures, "agy-multi-0-open.txt"):    colour(2, 1, "", false),
		filepath.Join(captures, "agy-multi-1-2.txt"):       fruits(false, false, 1),
		filepath.Join(captures, "agy-multi-2-1.txt"):       fruits(true, false, 1),
		filepath.Join(captures, "agy-multi-3-3.txt"):       fruits(true, true, 3),
		filepath.Join(captures, "agy-multi-4-enter.txt"):   nil,
		filepath.Join(captures, "agy-writein-0-open.txt"):  colour(1, 1, "", false),
		filepath.Join(captures, "agy-writein-1-4.txt"):     colour(1, 4, "", true),
		filepath.Join(captures, "agy-writein-2-text.txt"):  colour(1, 4, "Purple", true),
		filepath.Join(captures, "agy-writein-3-enter.txt"): nil,
		filepath.Join(dialogs, "agy-herdr-question.txt"):   colour(1, 1, "", false),
		filepath.Join(captures, "agy-multifirst-2-3.txt"): fruitsWith(func(q *agents.ScreenQuestion) {
			q.Step, q.Rows[2].Ticked, q.Cursor = 1, true, 3
		}),
		filepath.Join(captures, "agy-multiwritein-3-4.txt"):    fruitsWith(func(q *agents.ScreenQuestion) { q.Open = true }),
		filepath.Join(captures, "agy-multiwritein-4-text.txt"): fruitsWith(func(q *agents.ScreenQuestion) { q.Open, q.Typed = true, "Kiwi" }),
		filepath.Join(captures, "agy-left-2-left.txt"):         chosen,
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
	multi, err1 := filepath.Glob(filepath.Join(captures, "agy-multi-[0-9]*.txt"))
	writein, err2 := filepath.Glob(filepath.Join(captures, "agy-writein-[0-9]*.txt"))
	if err1 != nil || err2 != nil || len(multi)+len(writein) != 9 {
		t.Errorf("%d agy captures of the first walks in %s, want the 9 the table reads", len(multi)+len(writein), captures)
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

// Dialog on the question probe's frames the old rule did not know (the `→ Next` and `space Toggle` hints, the write-in's
// open box): each is a question with no free-text choice (agy's write-in takes no typed text until selected).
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
