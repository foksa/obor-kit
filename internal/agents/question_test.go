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

// ScreenQuestion carries no Answered of its own: a tab's mark (QuestionTab.Answered) is the frame's word on an answer,
// and no reader or caller reads a dialog-wide one.
func TestScreenQuestionHasNoAnswered(t *testing.T) {
	tab := reflect.TypeOf(agents.QuestionTab{})
	if _, ok := tab.FieldByName("Answered"); !ok {
		t.Fatal("precondition: QuestionTab has its Answered (the lookup works)")
	}
	if f, ok := reflect.TypeOf(agents.ScreenQuestion{}).FieldByName("Answered"); ok {
		t.Errorf("ScreenQuestion has a field Answered (%s); want none", f.Type)
	}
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
