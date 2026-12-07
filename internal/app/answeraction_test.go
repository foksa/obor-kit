package app

import (
	"testing"

	"obor/internal/agents"
	"obor/internal/app/wire"
)

// actionArgs takes each action in its shape (choose a digit 1-9, text one line, go a step 1 or more, next, back and
// submit alone; only go a step) and refuses anything else, with the sentence that names the shape.
func TestActionArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		req  wire.AnswerReq
		want string // "": taken
	}{
		{"choose", wire.AnswerReq{Action: agents.ActionChoose, Digit: 3}, ""},
		{"text", wire.AnswerReq{Action: agents.ActionText, Text: "Kiwi pie"}, ""},
		{"next", wire.AnswerReq{Action: agents.ActionNext}, ""},
		{"back", wire.AnswerReq{Action: agents.ActionBack}, ""},
		{"submit", wire.AnswerReq{Action: agents.ActionSubmit}, ""},
		{"go", wire.AnswerReq{Action: agents.ActionGo, Step: 2}, ""},
		{"go no step", wire.AnswerReq{Action: agents.ActionGo},
			"answer: go takes a step, 1 or more, and no digit and no text"},
		{"go with a digit", wire.AnswerReq{Action: agents.ActionGo, Step: 2, Digit: 1},
			"answer: go takes a step, 1 or more, and no digit and no text"},
		{"back with a step", wire.AnswerReq{Action: agents.ActionBack, Step: 1},
			"answer: back takes no digit, no text and no step"},
		{"choose no digit", wire.AnswerReq{Action: agents.ActionChoose},
			"answer: choose takes an option's digit, 1-9, and no text and no step"},
		{"choose 10", wire.AnswerReq{Action: agents.ActionChoose, Digit: 10},
			"answer: choose takes an option's digit, 1-9, and no text and no step"},
		{"text empty", wire.AnswerReq{Action: agents.ActionText, Text: " "}, "answer: text takes one line of text, no digit and no step"},
		{"text of two lines", wire.AnswerReq{Action: agents.ActionText, Text: "a\nb"},
			"answer: text takes one line of text, no digit and no step"},
		{"next with a digit", wire.AnswerReq{Action: agents.ActionNext, Digit: 1}, "answer: next takes no digit, no text and no step"},
		{"submit with a text", wire.AnswerReq{Action: agents.ActionSubmit, Text: "x"},
			"answer: submit takes no digit, no text and no step"},
		{"with keys", wire.AnswerReq{Action: agents.ActionNext, Keys: []string{"1"}},
			"answer: an action goes alone, with no keys and no question"},
		{"with a question", wire.AnswerReq{Action: agents.ActionNext, Question: "toolu_q"},
			"answer: an action goes alone, with no keys and no question"},
		{"no such action", wire.AnswerReq{Action: "chat"}, `answer: "chat" is no action (choose, text, next, back, submit, go)`},
	} {
		err := actionArgs(c.req)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused %v, want taken", c.name, err)
		case c.want != "" && (err == nil || err.Error() != c.want):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
