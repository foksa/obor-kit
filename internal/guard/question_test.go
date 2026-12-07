package guard

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"obor/internal/app/wire"
	agykind "obor/kinds/agy/kind"
)

// capture is a question probe's capture (tests/conformance/testdata/question): the payload each kind's hook or plugin
// saw before the dialog drew.
func capture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question", name))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(b)
}

// throughAgy is agy's captured event through its hook transport: the event the transport gives obor hook question.
func throughAgy(t *testing.T, in []byte) []byte {
	t.Helper()
	var got []byte
	run := func(name string, event []byte) ([]byte, []byte, int, error) {
		if name == "question" {
			got = event
		}
		return nil, nil, 0, nil
	}
	agykind.Hook(in, "/p", run, func(string) bool { return true }, &bytes.Buffer{})
	if got == nil {
		t.Fatal("precondition: agy's transport ran obor hook question")
	}
	return got
}

// throughOpenCode is OpenCode's captured execute.before call as its plugin rewrites it for obor hook question
// (opencode/obor.js questionEvent, whose own test pins this rewrite on the same capture): the call's id, its session,
// each question with multiple as multiSelect.
func throughOpenCode(t *testing.T, line []byte) []byte {
	t.Helper()
	var call struct {
		ID        string `json:"id"`
		SessionID string `json:"sessionID"`
		Input     struct {
			Questions []struct {
				Header   string           `json:"header"`
				Question string           `json:"question"`
				Options  []map[string]any `json:"options"`
				Multiple bool             `json:"multiple"`
			} `json:"questions"`
		} `json:"input"`
	}
	if err := json.Unmarshal(line, &call); err != nil {
		t.Fatal(err)
	}
	var qs []any
	for _, q := range call.Input.Questions {
		qs = append(qs, map[string]any{"header": q.Header, "question": q.Question, "options": q.Options, "multiSelect": q.Multiple})
	}
	b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": call.SessionID,
		"tool_name": "AskUserQuestion", "tool_use_id": call.ID, "tool_input": map[string]any{"questions": qs}})
	return b
}

// The question hook reads one shape: Claude's AskUserQuestion event as Claude sends it, agy's and OpenCode's as their
// transports rewrite them. Each captured payload parses to its call id, its session and its questions in order (agy's
// with no header or description).
func TestParseQuestionOnTheCaptures(t *testing.T) {
	t.Parallel()
	described := func(labels ...string) []wire.QuestionOption {
		var out []wire.QuestionOption
		for _, l := range labels {
			out = append(out, wire.QuestionOption{Label: l, Description: l})
		}
		return out
	}
	plain := func(labels ...string) []wire.QuestionOption {
		var out []wire.QuestionOption
		for _, l := range labels {
			out = append(out, wire.QuestionOption{Label: l})
		}
		return out
	}
	full := []wire.QuestionItem{
		{Header: "Colour", Question: "Which colour do you prefer?", Options: described("Red", "Green", "Blue")},
		{Header: "Fruits", Question: "Which fruits do you like?", Options: described("Apple", "Banana", "Cherry"), Multi: true},
	}
	for _, c := range []struct {
		name, session string
		event         []byte
		want          wire.Question
	}{
		{"claude", "79d03fe3-c13d-4863-bfcf-5bfc449a733d", capture(t, "claude-keys-PreToolUse-0.json"),
			wire.Question{ID: "toolu_01XSzfkUDuMvWo2cE7tQvb7B", Questions: full}},
		{"agy", "744f0771-dc42-4197-8676-33592bf94249", throughAgy(t, capture(t, "agy-multi-PreToolUse-0.json")),
			wire.Question{ID: "call_14841290939815854693", Questions: []wire.QuestionItem{
				{Question: "Which colour do you prefer?", Options: plain("Red", "Green", "Blue")},
				{Question: "Which fruits do you like?", Options: plain("Apple", "Banana", "Cherry"), Multi: true}}}},
		{"opencode", "ses_db50efd02ffeIP8X7gWVB7Hu2s", throughOpenCode(t, capture(t, "opencode-keys-execute-before.jsonl")),
			wire.Question{ID: "call_c6733c86096d4e618f9abff3", Questions: full}},
	} {
		q, ev, err := parseQuestion(c.event)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if ev.SessionID != c.session || !reflect.DeepEqual(q, c.want) {
			t.Errorf("%s: session %q, question %+v; want %q, %+v", c.name, ev.SessionID, q, c.session, c.want)
		}
	}
}

// A question with custom false (OpenCode's custom answers off, as its plugin passes it) allows no own answer; custom
// true or absent allows one.
func TestParseQuestionNoOwn(t *testing.T) {
	t.Parallel()
	q := func(text string, custom any) map[string]any {
		m := map[string]any{"question": text, "options": []any{map[string]any{"label": "a"}}}
		if custom != nil {
			m["custom"] = custom
		}
		return m
	}
	b, _ := json.Marshal(map[string]any{"session_id": "s1", "tool_use_id": "call_1",
		"tool_input": map[string]any{"questions": []any{q("off", false), q("on", true), q("absent", nil)}}})
	got, _, err := parseQuestion(b)
	if err != nil || len(got.Questions) != 3 {
		t.Fatalf("parse: %+v, %v; want three questions", got, err)
	}
	if no := []bool{got.Questions[0].NoOwn, got.Questions[1].NoOwn, got.Questions[2].NoOwn}; !reflect.DeepEqual(no,
		[]bool{true, false, false}) {
		t.Errorf("NoOwn %v; want custom false only: [true false false]", no)
	}
}

// A question set over a cap is not posted, nor one with no call id, no question, a question or an option with no
// text, two questions equal in text and options, or a subagent's call; the error names why. At the caps it is posted.
func TestParseQuestionCaps(t *testing.T) {
	t.Parallel()
	options := func(n int) []any {
		var out []any
		for i := range n {
			out = append(out, map[string]any{"label": "option " + string(rune('A'+i))})
		}
		return out
	}
	question := func(text string, opts []any) map[string]any {
		return map[string]any{"header": "H", "question": text, "options": opts}
	}
	questions := func(n int) []any {
		var out []any
		for i := range n {
			out = append(out, question("question "+string(rune('A'+i)), options(2)))
		}
		return out
	}
	event := func(edit func(m map[string]any), qs ...any) []byte {
		m := map[string]any{"session_id": "s1", "tool_use_id": "toolu_1", "tool_input": map[string]any{"questions": qs}}
		if edit != nil {
			edit(m)
		}
		b, _ := json.Marshal(m)
		return b
	}
	long := func(n int) string { return strings.Repeat("x", n) }
	for _, c := range []struct {
		name  string
		event []byte
		why   string // "": posted
	}{
		{"eight questions of eight options", event(nil, append(questions(7), question("last", options(8)))...), ""},
		{"nine questions", event(nil, questions(9)...), "9 questions, over 8"},
		{"nine options", event(nil, question("q", options(9))), "question 1 has 9 options, over 8"},
		{"a text over its cap", event(nil, question(long(2001), options(2))), "question 1's text is over 2000 bytes"},
		{"a text at its cap", event(nil, question(long(2000), options(2))), ""},
		{"a header over its cap", event(nil, map[string]any{"header": long(121), "question": "q", "options": options(2)}),
			"question 1's header is over 120 bytes"},
		{"a label over its cap", event(nil, question("q", []any{map[string]any{"label": long(301)}})),
			"question 1's option 1's label is over 300 bytes"},
		{"a description over its cap", event(nil, question("q", []any{map[string]any{"label": "a", "description": long(1001)}})),
			"question 1's option 1's description is over 1000 bytes"},
		{"a call id over its cap", event(func(m map[string]any) { m["tool_use_id"] = long(257) }, questions(1)...),
			"a call id over 256 bytes"},
		{"two questions equal in text and options", event(nil, question("q", options(2)), question("q", options(2))),
			"questions 1 and 2 are equal in text and options"},
		{"two questions equal in text, not in options", event(nil, question("q", options(2)), question("q", options(3))), ""},
		{"a question with no text", event(nil, question("", options(2))), "question 1 has no text"},
		{"an option with no label", event(nil, question("q", []any{map[string]any{"label": ""}})), "question 1's option 1 has no label"},
		{"a question with no option", event(nil, question("q", nil)), "question 1 has no option"},
		{"no question", event(nil), "no question"},
		{"no call id", event(func(m map[string]any) { delete(m, "tool_use_id") }, questions(1)...), "no call id"},
		{"a subagent's call", event(func(m map[string]any) { m["agent_id"] = "a1" }, questions(1)...), "a subagent's question"},
		{"an unreadable event", []byte("{"), "unreadable event: unexpected end of JSON input"},
	} {
		_, _, err := parseQuestion(c.event)
		switch {
		case c.why == "" && err != nil:
			t.Errorf("%s: %v; want it posted", c.name, err)
		case c.why != "" && (err == nil || err.Error() != c.why):
			t.Errorf("%s: %v; want %q", c.name, err, c.why)
		}
	}
}
