package agents_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"obor/internal/agents"
)

// questionKind is a kind whose Question answers q, ok as given.
type questionKind struct {
	agents.Kind
	call bool
	q    agents.ScreenQuestion
	ok   bool
}

func (k *questionKind) Caps() agents.Caps { return agents.Caps{QuestionCall: k.call} }
func (k *questionKind) Question([]string) (agents.ScreenQuestion, bool) {
	return k.q, k.ok
}

// QuestionOnScreen keeps the kind's read when it is one a dialog can show; a kind without Caps.QuestionCall is never
// asked, and a read with a row numbered past 9, a free row no row has, a free digit past 9 or a step past the steps is
// none.
func TestQuestionOnScreen(t *testing.T) {
	read := agents.ScreenQuestion{Step: 1, Steps: 2, Title: "Which?", Free: 2,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Type something."}}}
	with := func(edit func(*agents.ScreenQuestion)) agents.ScreenQuestion {
		q := read
		q.Rows = append([]agents.QuestionRow(nil), read.Rows...)
		edit(&q)
		return q
	}
	if got, ok := agents.QuestionOnScreen(&questionKind{call: true, q: read, ok: true}, "x"); !ok || !reflect.DeepEqual(got, read) {
		t.Fatalf("a read a dialog can show: %+v (ok %v), want it kept", got, ok)
	}
	for name, k := range map[string]*questionKind{
		"no question_call":    {q: read, ok: true},
		"the kind finds none": {call: true, q: read},
		"a row past 9": {call: true, ok: true, q: with(func(q *agents.ScreenQuestion) {
			q.Rows = append(q.Rows, agents.QuestionRow{Digit: 10, Label: "More"})
		})},
		"a free row no row has": {call: true, ok: true, q: with(func(q *agents.ScreenQuestion) { q.Free = 3 })},
		"a free digit past 9":   {call: true, ok: true, q: with(func(q *agents.ScreenQuestion) { q.Free = 12 })},
		"a step past the steps": {call: true, ok: true, q: with(func(q *agents.ScreenQuestion) { q.Step = 3 })},
	} {
		if got, ok := agents.QuestionOnScreen(k, "x"); ok {
			t.Errorf("%s: QuestionOnScreen = %+v, want none", name, got)
		}
	}
	if _, ok := agents.QuestionOnScreen(nil, "x"); ok {
		t.Error("a nil kind: a read, want none")
	}
}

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

// colourFruits are the probes' two questions as the question match compares them.
var colourFruits = []agents.AskedQuestion{
	{Question: "Which colour do you prefer?", Labels: []string{"Red", "Green", "Blue"}},
	{Question: "Which fruits do you like?", Labels: []string{"Apple", "Banana", "Cherry"}, Multi: true},
}

// QuestionShown tells the shown question by its step where the frame numbers one (agy), else by its words; the last
// step is len(asked); a frame whose step and words disagree, or that shows no asked question, is -1. The words match
// as the screen draws them (a wrapped title's spaces, a cut title or label with its `…`); a label that is no prefix,
// an empty label, an option missing, the free row elsewhere or none, and the other Multi show no question.
func TestQuestionShown(t *testing.T) {
	agyFirst := capturedRead(t, "agy", "agy-multi-0-open.txt")
	wrongStep := agyFirst
	wrongStep.Step = 2
	colour := agents.ScreenQuestion{Steps: 2, Title: "Which colour do you prefer?", Free: 4,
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
