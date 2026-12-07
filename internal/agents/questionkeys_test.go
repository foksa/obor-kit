package agents_test

import (
	"os"
	"path/filepath"
	"testing"

	"obor/internal/agents"
)

// capturedRead is the kind's read of a question probe's capture (tests/conformance/testdata/question).
func capturedRead(t *testing.T, kind, name string) agents.ScreenQuestion {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question", name))
	if err != nil {
		t.Fatal(err)
	}
	k, ok := kinds.Lookup(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	q, ok := agents.QuestionOnScreen(k, string(b))
	if !ok {
		t.Fatalf("%s: the %s reader reads no question", name, kind)
	}
	return q
}

// questionFacts is kind's question facts, as its manifest gives them.
func questionFacts(t *testing.T, kind string) agents.DialogFacts {
	t.Helper()
	k, ok := kinds.Lookup(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	return k.Caps().Dialog.Question
}

var (
	colourFruits = []agents.AskedQuestion{
		{Question: "Which colour do you prefer?", Labels: []string{"Red", "Green", "Blue"}},
		{Question: "Which fruits do you like?", Labels: []string{"Apple", "Banana", "Cherry"}, Multi: true},
	}
	colourOnly   = colourFruits[:1]
	fruitsColour = []agents.AskedQuestion{colourFruits[1], colourFruits[0]}
)

// QuestionShown tells the shown question by its step where the frame numbers one (agy), else by its words; the last
// step is len(asked); a frame whose step and words disagree, or that shows no asked question, is -1. The words match
// as the screen draws them (a wrapped title's spaces, a cut title or label with its `…`); a label that is no prefix,
// an empty label, an option missing, the free row elsewhere or none, and the other Multi show no question.
func TestQuestionShown(t *testing.T) {
	agyFirst := capturedRead(t, "agy", "agy-multi-0-open.txt")
	wrongStep := agyFirst
	wrongStep.Step = 2
	colour := agents.ScreenQuestion{Steps: 2, Title: "Which colour do you prefer?", Free: 4, Cursor: 1,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Green"}, {Digit: 3, Label: "Blue"},
			{Digit: 4, Label: "Type something."}}}
	if agents.QuestionShown(colour, colourFruits) != 0 {
		t.Fatal("precondition: the colour's read is not the first question")
	}
	with := func(edit func(*agents.ScreenQuestion)) agents.ScreenQuestion {
		q := colour
		q.Rows = append([]agents.QuestionRow(nil), colour.Rows...)
		edit(&q)
		return q
	}
	for _, c := range []struct {
		name string
		seen agents.ScreenQuestion
		want int
	}{
		{"agy's step 1", agyFirst, 0},
		{"Claude's second tab by its words", capturedRead(t, "claude", "claude-keys-1-2.txt"), 1},
		{"OpenCode's Submit page", capturedRead(t, "opencode", "opencode-keys-7-tab.txt"), 2},
		{"a step whose words are another question's", wrongStep, -1},
		{"no asked question", agents.ScreenQuestion{Title: "Other?", Free: 1, Rows: []agents.QuestionRow{{Digit: 1}}}, -1},
		{"its title wrapped", with(func(q *agents.ScreenQuestion) { q.Title = "Which colour  do you\tprefer?" }), 0},
		{"its title cut", with(func(q *agents.ScreenQuestion) { q.Title = "Which colour do" }), 0},
		{"a label cut", with(func(q *agents.ScreenQuestion) { q.Rows[1].Label = "Gre…" }), 0},
		{"a label that is no prefix", with(func(q *agents.ScreenQuestion) { q.Rows[2].Label = "Purple" }), -1},
		{"an empty label", with(func(q *agents.ScreenQuestion) { q.Rows[2].Label = "" }), -1},
		{"an option missing", with(func(q *agents.ScreenQuestion) { q.Rows = q.Rows[1:] }), -1},
		{"the free row not next", with(func(q *agents.ScreenQuestion) { q.Free = 3 }), -1},
		{"no free row", with(func(q *agents.ScreenQuestion) { q.Free = 0 }), -1},
		{"a multi-select shown", with(func(q *agents.ScreenQuestion) { q.Multi = true }), -1},
	} {
		if got := agents.QuestionShown(c.seen, colourFruits); got != c.want {
			t.Errorf("%s: QuestionShown = %d, want %d", c.name, got, c.want)
		}
	}
}

// ReviewNames: Claude's review tab lists the asked texts in order (yes); the same tab against other texts, fewer or
// more asked questions, a question step, and OpenCode's Submit page, which lists none, are no.
func TestReviewNames(t *testing.T) {
	claudeReview := capturedRead(t, "claude", "claude-keys-6-enter.txt")
	other := []agents.AskedQuestion{{Question: "Which tea do you drink?"}, colourFruits[1]}
	for _, c := range []struct {
		name  string
		seen  agents.ScreenQuestion
		asked []agents.AskedQuestion
		want  bool
	}{
		{"Claude's review of its own texts", claudeReview, colourFruits, true},
		{"Claude's review of other texts", claudeReview, other, false},
		{"Claude's review of the first question alone", claudeReview, colourFruits[:1], false},
		{"Claude's question step", capturedRead(t, "claude", "claude-keys-1-2.txt"), colourFruits, false},
		{"OpenCode's Submit page", capturedRead(t, "opencode", "opencode-keys-7-tab.txt"), colourFruits, false},
	} {
		if got := agents.ReviewNames(c.seen, c.asked); got != c.want {
			t.Errorf("%s: ReviewNames = %v, want %v", c.name, got, c.want)
		}
	}
}

// SameDecision ignores the cursor, the rows' screen places and a narrow pane's cut, and sees a step, a tick, an own
// text, the box, a row's label and a tab's mark change.
func TestSameDecision(t *testing.T) {
	t.Parallel()
	was := agents.ScreenQuestion{Step: 2, Steps: 2, Title: "Which fruits do you like?", Multi: true, Free: 4, Cursor: 1,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple", Ticked: true, Row: 3}, {Digit: 2, Label: "Banana", Row: 5},
			{Digit: 3, Label: "Cherry", Row: 7}, {Digit: 4, Label: "Type something", Row: 9}},
		Tabs: []agents.QuestionTab{{Label: "Colour", Answered: true}, {Label: "Fruits"}, {Label: "Submit", Review: true}}}
	if !agents.SameDecision(was, was) {
		t.Fatal("precondition: a read is not the same decision as itself")
	}
	edit := func(fn func(*agents.ScreenQuestion)) agents.ScreenQuestion {
		q := was
		q.Rows = append([]agents.QuestionRow(nil), was.Rows...)
		q.Tabs = append([]agents.QuestionTab(nil), was.Tabs...)
		fn(&q)
		return q
	}
	for _, c := range []struct {
		name string
		edit func(*agents.ScreenQuestion)
		same bool
	}{
		{"the cursor moved", func(q *agents.ScreenQuestion) { q.Cursor = 0; q.AtSubmit = true }, true},
		{"drawn a row lower", func(q *agents.ScreenQuestion) {
			for i := range q.Rows {
				q.Rows[i].Row++
			}
		}, true},
		{"a narrow pane's cut", func(q *agents.ScreenQuestion) { q.Title = "Which fruits do…"; q.Rows[1].Label = "Ban…" },
			true},
		{"another step", func(q *agents.ScreenQuestion) { q.Step = 1 }, false},
		{"a tick toggled", func(q *agents.ScreenQuestion) { q.Rows[1].Ticked = true }, false},
		{"the free row's tick", func(q *agents.ScreenQuestion) { q.Rows[3].Ticked = true }, false},
		{"an own text typed", func(q *agents.ScreenQuestion) { q.Typed = "Kiwi"; q.Rows[3].Label = "Kiwi" }, false},
		{"the box opened", func(q *agents.ScreenQuestion) { q.Open = true }, false},
		{"a cut that is not a prefix", func(q *agents.ScreenQuestion) { q.Rows[1].Label = "Bla…" }, false},
		{"a tab marked answered", func(q *agents.ScreenQuestion) { q.Tabs[1].Answered = true }, false},
	} {
		if got := agents.SameDecision(was, edit(c.edit)); got != c.same {
			t.Errorf("%s: SameDecision = %v, want %v", c.name, got, c.same)
		}
	}
}
