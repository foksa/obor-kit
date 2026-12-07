package app

import (
	"testing"

	"obor/internal/agents"
	"obor/internal/app/wire"
)

// actionArgs takes each action in its shape (choose a digit 1-9, text one line, next, back and submit alone) and
// refuses anything else, with the sentence that names the shape.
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
		{"choose no digit", wire.AnswerReq{Action: agents.ActionChoose},
			"answer: choose takes an option's digit, 1-9, and no text"},
		{"choose 10", wire.AnswerReq{Action: agents.ActionChoose, Digit: 10},
			"answer: choose takes an option's digit, 1-9, and no text"},
		{"text empty", wire.AnswerReq{Action: agents.ActionText, Text: " "}, "answer: text takes one line of text and no digit"},
		{"text of two lines", wire.AnswerReq{Action: agents.ActionText, Text: "a\nb"},
			"answer: text takes one line of text and no digit"},
		{"next with a digit", wire.AnswerReq{Action: agents.ActionNext, Digit: 1}, "answer: next takes no digit and no text"},
		{"submit with a text", wire.AnswerReq{Action: agents.ActionSubmit, Text: "x"},
			"answer: submit takes no digit and no text"},
		{"with keys", wire.AnswerReq{Action: agents.ActionNext, Keys: []string{"1"}},
			"answer: an action goes alone, with no keys and no question"},
		{"with a question", wire.AnswerReq{Action: agents.ActionNext, Question: "toolu_q"},
			"answer: an action goes alone, with no keys and no question"},
		{"no such action", wire.AnswerReq{Action: "chat"}, `answer: "chat" is no action (choose, text, next, back, submit)`},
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
