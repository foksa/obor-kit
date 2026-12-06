package agents_test

import (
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

// QuestionAgrees, the agree rule, by table: the screen shows the asked first question untouched (its title and labels
// as asked, a wrapped title's spaces and a cut label's prefix with its `…` alike, agy's step 1 of 2) is yes; the second
// question, a later step, a tick, typed text, an open box, a review step, an answered tab, no free row, another count of
// steps or options, a label that is no prefix, the other Multi, no read at all (a permission dialog) and a read that
// shows a later question's words as well are no.
func TestQuestionAgrees(t *testing.T) {
	asked := []agents.AskedQuestion{
		{Question: "Which colour do you prefer?", Labels: []string{"Red", "Green", "Blue"}},
		{Question: "Which fruits do you like?", Labels: []string{"Apple", "Banana", "Cherry"}, Multi: true},
	}
	first := agents.ScreenQuestion{Steps: 2, Title: "Which colour do you prefer?", Free: 4, Cursor: 1,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red"}, {Digit: 2, Label: "Green"}, {Digit: 3, Label: "Blue"},
			{Digit: 4, Label: "Type something."}}}
	with := func(edit func(*agents.ScreenQuestion)) agents.ScreenQuestion {
		q := first
		q.Rows = append([]agents.QuestionRow(nil), first.Rows...)
		edit(&q)
		return q
	}
	second := agents.ScreenQuestion{Steps: 2, Answered: true, Title: "Which fruits do you like?", Multi: true, Free: 4,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple"}, {Digit: 2, Label: "Banana"}, {Digit: 3, Label: "Cherry"},
			{Digit: 4, Label: "Type something"}}}
	for _, c := range []struct {
		name  string
		seen  agents.ScreenQuestion
		asked []agents.AskedQuestion
		want  bool
	}{
		{"the first question untouched", first, asked, true},
		{"its title wrapped", with(func(q *agents.ScreenQuestion) { q.Title = "Which colour  do you\tprefer?" }), asked, true},
		{"a label cut", with(func(q *agents.ScreenQuestion) { q.Rows[1].Label = "Gre…" }), asked, true},
		{"agy's step 1 of 2", with(func(q *agents.ScreenQuestion) { q.Step = 1 }), asked, true},
		{"a title cut", with(func(q *agents.ScreenQuestion) { q.Title = "Which colour do" }), asked, true},
		{"the second tab", second, asked, false},
		{"the second tab, nothing answered", with(func(q *agents.ScreenQuestion) { *q = second; q.Answered = false }), asked, false},
		{"step 2", with(func(q *agents.ScreenQuestion) { q.Step = 2 }), asked, false},
		{"a tick", with(func(q *agents.ScreenQuestion) { q.Rows[0].Ticked = true }), asked, false},
		{"typed text", with(func(q *agents.ScreenQuestion) { q.Rows[3].Label, q.Typed = "Purple", "Purple" }), asked, false},
		{"the box open", with(func(q *agents.ScreenQuestion) { q.Open = true }), asked, false},
		{"the review step", with(func(q *agents.ScreenQuestion) { q.Review = true }), asked, false},
		{"an answered tab", with(func(q *agents.ScreenQuestion) { q.Answered = true }), asked, false},
		{"no free row", with(func(q *agents.ScreenQuestion) { q.Free = 0 }), asked, false},
		{"three steps shown", with(func(q *agents.ScreenQuestion) { q.Steps = 3 }), asked, false},
		{"an option missing", with(func(q *agents.ScreenQuestion) { q.Rows = q.Rows[1:] }), asked, false},
		{"a label that is no prefix", with(func(q *agents.ScreenQuestion) { q.Rows[2].Label = "Purple" }), asked, false},
		{"an empty label", with(func(q *agents.ScreenQuestion) { q.Rows[2].Label = "" }), asked, false},
		{"the other title", with(func(q *agents.ScreenQuestion) { q.Title = "Which car?" }), asked, false},
		{"the free row not next", with(func(q *agents.ScreenQuestion) { q.Free = 3 }), asked, false},
		{"a multi-select shown", with(func(q *agents.ScreenQuestion) { q.Multi = true }), asked, false},
		{"no read (a permission dialog)", agents.ScreenQuestion{}, asked, false},
		{"no question asked", first, nil, false},
		{"a later question with the same words", with(func(q *agents.ScreenQuestion) { q.Title = "Which colour" }),
			[]agents.AskedQuestion{{Question: "Which colour do you prefer?", Labels: []string{"Red", "Green", "Blue"}},
				{Question: "Which colour is the car?", Labels: []string{"Red", "Green", "Blue"}}}, false},
	} {
		if got := agents.QuestionAgrees(c.seen, c.asked); got != c.want {
			t.Errorf("%s: QuestionAgrees = %v, want %v", c.name, got, c.want)
		}
	}
}
