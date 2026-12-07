package kind_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"obor/internal/agents"
)

// captures are the question probe's screens (tests/conformance/live_question.go), from this package's directory.
var captures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "question")

// Question is Claude's reader through the protocol as obor calls it (agents.QuestionOnScreen), over every Claude capture
// of the question probe and the single-question samples on hc and Rex: the first question open (two tabs, none
// answered, the free row empty, the cursor on 1); the multi-select tab with its boxes as each key left them (the colour
// tab answered), the free row holding the typed `Kiwi` ticked with the cursor on it, then the cursor on `Submit`; the
// review tab with its two choices; back on the colour once answered, its chosen row marked `✔` (read ticked, its label
// without the mark) and Ki still in its free row; the idle box after the answer none; hc's and Rex's single question
// one tab; a tabbed question whose title wraps under a `│` gutter (its rows joined), empty and then holding typed text
// in its free row 3 (found by its place over the chat row); and on an 80-column Rex the multi-select whose hint wraps
// onto a row of its own (`cancel`), holding `Kiwi` and then empty with the cursor on the free row; the multi-select asked
// first, its cursor on the `Next` row that leaves it (read as on `Submit`: AtSubmit, no numbered row). Each read names its
// tabs (each question's marked, answered once chosen or a box ticked, the review tab `✔ Submit` last; a single question
// one tab and no review) and its exit, the chat row under the choices; the review has none.
func TestQuestion(t *testing.T) {
	k := claude(t)
	if !k.Caps().QuestionCall {
		t.Fatal("precondition: the manifest says question_call")
	}
	two := func(colour, fruits bool) []agents.QuestionTab {
		return []agents.QuestionTab{{Label: "Colour", Answered: colour, Marked: true}, {Label: "Fruits", Answered: fruits, Marked: true},
			{Label: "Submit", Review: true}}
	}
	chat := []agents.QuestionRow{{Digit: 5, Label: "Chat about this"}}
	colour := agents.ScreenQuestion{Steps: 2, Title: "Which colour do you prefer?", Free: 4, Cursor: 1, Tabs: two(false, false), Exits: chat,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Green"}, {Digit: 3, Label: "Blue"},
			{Digit: 4, Label: "Type something."}}}
	fruits := func(apple, cherry bool, own string, cursor int, submit bool) agents.ScreenQuestion {
		free := agents.QuestionRow{Digit: 4, Label: "Type something"}
		if own != "" {
			free = agents.QuestionRow{Digit: 4, Label: own, Ticked: true}
		}
		return agents.ScreenQuestion{Steps: 2, Answered: true, Title: "Which fruits do you like?", Multi: true, Free: 4,
			Typed: own, Cursor: cursor, AtSubmit: submit, Tabs: two(true, apple || cherry || own != ""),
			Exits: chat,
			Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple", Ticked: apple}, {Digit: 2, Label: "Banana"},
				{Digit: 3, Label: "Cherry", Ticked: cherry}, free}}
	}
	single := agents.ScreenQuestion{Steps: 1, Title: "Which colour do you prefer?", Free: 4, Cursor: 1,
		Tabs: []agents.QuestionTab{{Label: "Colour", Marked: true}}, Exits: chat,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Green"}, {Digit: 3, Label: "Blue"},
			{Digit: 4, Label: "Type something."}}}
	tabs := func(cursor int, own string) *agents.ScreenQuestion {
		free := agents.QuestionRow{Digit: 3, Label: "Type something."}
		if own != "" {
			free.Label = own
		}
		return &agents.ScreenQuestion{Steps: 2, Free: 3, Typed: own, Cursor: cursor,
			Exits: []agents.QuestionRow{{Digit: 4, Label: "Chat about this"}},
			Tabs:  []agents.QuestionTab{{Label: "Defaults", Marked: true}, {Label: "Release", Marked: true}, {Label: "Submit", Review: true}},
			Title: "Apart from (3), which is being fixed (the input box isn't hidden), keep the other 7 trial defaults as " +
				"owner decisions? (1) the page answers a blocked integrator, (2) `obor restart` is the CLI version of " +
				"Start, (4) the dark terminal and the link sheet, (5) the row model with one scroller, (6) the 1 s poll, " +
				"(7) your web prompt typed into the pane, (8) two-tap Interrupt and a hidden top bar on the phone.",
			Rows: []agents.QuestionRow{{Digit: 1, Label: "Keep the 7 (Recommended)"}, {Digit: 2, Label: "Drop some"}, free}}
	}
	// back on the colour answered Green: its chosen row drawn `❯ 2. Green ✔` (ticked, the label as asked), Ki still typed
	answered := agents.ScreenQuestion{Steps: 2, Answered: true, Title: "Which colour do you prefer?", Free: 4, Typed: "Ki",
		Cursor: 2, Tabs: two(true, true), Exits: chat, Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"},
			{Digit: 2, Label: "Green", Ticked: true}, {Digit: 3, Label: "Blue"}, {Digit: 4, Label: "Ki"}}}
	// the fruits asked first, Apple and Cherry ticked, the cursor on its `Next` row (live QST-claude-actnext)
	fruitsFirst := agents.ScreenQuestion{Steps: 2, Answered: true, Title: "Which fruits do you like?", Multi: true, Free: 4,
		AtSubmit: true, Exits: chat, Tabs: []agents.QuestionTab{{Label: "Fruits", Answered: true, Marked: true},
			{Label: "Colour", Marked: true}, {Label: "Submit", Review: true}},
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple", Ticked: true}, {Digit: 2, Label: "Banana"},
			{Digit: 3, Label: "Cherry", Ticked: true}, {Digit: 4, Label: "Type something"}}}
	for path, want := range map[string]*agents.ScreenQuestion{
		filepath.Join(captures, "claude-keys-0-open.txt"):         &colour,
		filepath.Join(captures, "claude-actnext-6-next-down.txt"): &fruitsFirst,
		filepath.Join(captures, "claude-keys-1-2.txt"):            ptr(fruits(false, false, "", 1, false)),
		filepath.Join(captures, "claude-keys-2-1.txt"):            ptr(fruits(true, false, "", 1, false)),
		filepath.Join(captures, "claude-keys-3-3.txt"):            ptr(fruits(true, true, "", 1, false)),
		filepath.Join(captures, "claude-keys-4-text.txt"):         ptr(fruits(true, true, "Kiwi", 4, false)),
		filepath.Join(captures, "claude-keys-5-down.txt"):         ptr(fruits(true, true, "Kiwi", 0, true)),
		filepath.Join(captures, "claude-keys-6-enter.txt"): {Steps: 2, Answered: true, Review: true, Reviewed: []string{"Which colour do you prefer?", "Which fruits do you like?"}, Title: "Review your answers", Cursor: 1, Rows: []agents.QuestionRow{{Digit: 1, Label: "Submit answers"}, {Digit: 2, Label: "Cancel"}},
			Tabs: two(true, true)},
		filepath.Join(captures, "claude-keys-7-enter2.txt"):       nil,
		filepath.Join(captures, "claude-uptext-7-back-left.txt"):  &answered,
		filepath.Join(captures, "claude-rule-rex-4-text4.txt"):    ptr(fruits(true, true, "Kiwi", 4, false)),
		filepath.Join(captures, "claude-ruletext-rex-6-down.txt"): ptr(fruits(true, true, "", 4, false)),
		filepath.Join(dialogs, "claude-hc-question.txt"):          &single,
		filepath.Join(dialogs, "claude-rex-question.txt"):         &single,
		filepath.Join(questions, "claude-question-tabs.txt"):      tabs(1, ""),
		filepath.Join(questions, "claude-question-typing.txt"):    tabs(3, "Keep them for now, not"),
	} {
		got, ok := agents.QuestionOnScreen(k, read(t, path))
		switch name := filepath.Base(path); {
		case want == nil && ok:
			t.Errorf("%s: QuestionOnScreen = %+v, want none", name, got)
		case want != nil && (!ok || !reflect.DeepEqual(unplaced(got), *want)):
			t.Errorf("%s: QuestionOnScreen = %+v (ok %v),\nwant %+v", name, got, ok, *want)
		}
	}
	files, err := filepath.Glob(filepath.Join(captures, "claude-keys-*.txt"))
	if err != nil || len(files) != 8 {
		t.Errorf("%d Claude captures of the first walk in %s (%v), want the 8 the table reads", len(files), captures, err)
	}
}

// Dialog on the question probe's frames the old rule did not know: each multi-select tab is a question with no
// free-text choice (text with Enter there is not one answer), the first tab keeps its free choice 4.
func TestDialogQuestionFrames(t *testing.T) {
	k := claude(t)
	for name, want := range map[string]agents.ScreenDialog{
		"claude-keys-0-open.txt":  {Type: agents.DialogQuestion, Free: 4},
		"claude-keys-1-2.txt":     {Type: agents.DialogQuestion},
		"claude-keys-3-3.txt":     {Type: agents.DialogQuestion},
		"claude-keys-4-text.txt":  {Type: agents.DialogQuestion},
		"claude-keys-5-down.txt":  {Type: agents.DialogQuestion},
		"claude-keys-6-enter.txt": {Type: agents.DialogQuestion},
	} {
		if got := agents.DialogOnScreen(k, read(t, filepath.Join(captures, name))); got != want {
			t.Errorf("%s: DialogOnScreen = %+v, want %+v", name, got, want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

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
