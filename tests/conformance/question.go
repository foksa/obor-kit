package main

// QST's verdict: the table of the question walks, what a walk observed of its dialog, and the check line it makes. This
// file carries no build tag, so its tests run in `go test ./...`; the probes that feed it (live_question.go) are behind
// the conformance tag.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// keyEnter is the Enter key's name as the terminals' send takes it (keyEnter's value; the tool layer imports no
// core package, docs/module-map.md).
const keyEnter = "enter"

const qstPlan = "docs/research/question-hooks.md"

// step is one move in a key walk: keys sent, or text typed with no Enter. act names the keys face's action the step
// is (agents.ActionChoose …, digit choose's option; "": none): before it is sent the rule must offer that action on the
// screen's read and name the step's first key for it (the live rows check the rule, live_question.go).
type step struct {
	label string
	keys  []string
	text  string
	act   string
	digit int
}

// walkRow is one question walk: the check id, the kind and probe (the captures are <kind>-<probe>-…), the prompt for
// reply number n, the steps that answer the dialog and close it on the last one, and the answer the reply must name.
type walkRow struct {
	id     string
	kind   string
	probe  string
	prompt func(n int) string
	steps  []step
	want   string
}

// walkRows are the question walks of every kind, in the order they run.
var walkRows = []walkRow{
	{id: "QST-claude-keys", kind: "claude", probe: "keys",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{
			{label: "2", keys: []string{"2"}},
			{label: "1", keys: []string{"1"}},
			{label: "3", keys: []string{"3"}},
			{label: "text", text: "Kiwi"},
			{label: "down", keys: []string{"down"}},
			{label: "enter", keys: []string{keyEnter}},
			{label: "enter2", keys: []string{keyEnter}},
		},
		want: "GREEN-APPLE+CHERRY+KIWI"},
	{id: "QST-agy-multi", kind: "agy", probe: "multi",
		prompt: func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) },
		steps: []step{
			{label: "2", keys: []string{"2"}},
			{label: "1", keys: []string{"1"}},
			{label: "3", keys: []string{"3"}},
			{label: "enter", keys: []string{keyEnter}},
		},
		want: "GREEN-APPLE+CHERRY"},
	{id: "QST-agy-writein", kind: "agy", probe: "writein",
		prompt: func(n int) string { return oneQuestion("ask_question", n) },
		steps: []step{
			{label: "4", keys: []string{"4"}},
			{label: "text", text: "Purple"},
			{label: "enter", keys: []string{keyEnter}},
		},
		want: "PURPLE"},
	{id: "QST-opencode-keys", kind: "opencode", probe: "keys",
		prompt: func(n int) string { return twoQuestions("question", "multiple: true", n) },
		steps: []step{
			{label: "2", keys: []string{"2"}},
			{label: "1", keys: []string{"1"}},
			{label: "3", keys: []string{"3"}},
			{label: "4", keys: []string{"4"}},
			{label: "text", text: "Kiwi"},
			{label: "enter", keys: []string{keyEnter}},
			{label: "tab", keys: []string{"tab"}},
			{label: "enter2", keys: []string{keyEnter}},
		},
		want: "GREEN-APPLE+CHERRY+KIWI"},
	// P1: Claude's Tab leaves a multi-select tab, from an option row and from the text row, keeping the ticks.
	{id: "QST-claude-tabopt", kind: "claude", probe: "tabopt",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{{label: "2", keys: []string{"2"}}, {label: "1", keys: []string{"1"}}, {label: "3", keys: []string{"3"}},
			{label: "tab", keys: []string{"tab"}}, {label: "enter", keys: []string{keyEnter}}},
		want: "GREEN-APPLE+CHERRY"},
	{id: "QST-claude-tabtext", kind: "claude", probe: "tabtext",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{{label: "2", keys: []string{"2"}}, {label: "1", keys: []string{"1"}}, {label: "text", text: "Kiwi"},
			{label: "tab", keys: []string{"tab"}}, {label: "enter", keys: []string{keyEnter}}},
		want: "GREEN-APPLE+KIWI"},
	// P2: Claude's own answer whose first character is a digit, in a single choice and in a multi-select.
	{id: "QST-claude-digitone", kind: "claude", probe: "digitone",
		prompt: func(n int) string { return oneQuestion("AskUserQuestion", n) },
		steps:  []step{{label: "text", text: "2Tone"}, {label: "enter", keys: []string{keyEnter}}},
		want:   "2TONE"},
	{id: "QST-claude-digitmulti", kind: "claude", probe: "digitmulti",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{{label: "2", keys: []string{"2"}}, {label: "text", text: "3Kiwi"}, {label: "down", keys: []string{"down"}},
			{label: "enter", keys: []string{keyEnter}}, {label: "enter2", keys: []string{keyEnter}}},
		want: "GREEN-3KIWI"},
	// P3: Claude's one multi-select question alone, and an own text in a single choice among several: review or on.
	{id: "QST-claude-multione", kind: "claude", probe: "multione",
		prompt: func(n int) string { return oneMulti("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{{label: "1", keys: []string{"1"}}, {label: "3", keys: []string{"3"}},
			{label: "down4", keys: []string{"down", "down", "down", "down"}}, {label: "enter", keys: []string{keyEnter}},
			{label: "enter2", keys: []string{keyEnter}}},
		want: "FRUITS-APPLE+CHERRY"},
	{id: "QST-claude-textamong", kind: "claude", probe: "textamong",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{{label: "text", text: "Purple"}, {label: "enter", keys: []string{keyEnter}}, {label: "1", keys: []string{"1"}},
			{label: "down4", keys: []string{"down", "down", "down", "down"}}, {label: "enter2", keys: []string{keyEnter}},
			{label: "enter3", keys: []string{keyEnter}}},
		want: "PURPLE-APPLE"},
	// P4: OpenCode's own text in a single choice through the free row's digit (a text starting with j, and one with a
	// digit), and a single choice as the last of several.
	{id: "QST-opencode-textone", kind: "opencode", probe: "textone",
		prompt: func(n int) string { return oneQuestion("question", n) },
		steps:  []step{{label: "4", keys: []string{"4"}}, {label: "text", text: "jade"}, {label: "enter", keys: []string{keyEnter}}},
		want:   "JADE"},
	{id: "QST-opencode-digittext", kind: "opencode", probe: "digittext",
		prompt: func(n int) string { return oneQuestion("question", n) },
		steps:  []step{{label: "4", keys: []string{"4"}}, {label: "text", text: "2Tone"}, {label: "enter", keys: []string{keyEnter}}},
		want:   "2TONE"},
	{id: "QST-opencode-lastsingle", kind: "opencode", probe: "lastsingle",
		prompt: func(n int) string { return fruitsFirst("question", "multiple: true", n) },
		steps: []step{{label: "1", keys: []string{"1"}}, {label: "3", keys: []string{"3"}}, {label: "tab", keys: []string{"tab"}},
			{label: "2", keys: []string{"2"}}, {label: "enter", keys: []string{keyEnter}}},
		want: "GREEN-APPLE+CHERRY"},
	// P5: agy's multi-select that is not the last question, a write-in inside a multi-select, and a write-in on a
	// question that is not the last.
	{id: "QST-agy-multifirst", kind: "agy", probe: "multifirst",
		prompt: func(n int) string { return fruitsFirst("ask_question", "is_multi_select: true", n) },
		steps: []step{{label: "1", keys: []string{"1"}}, {label: "3", keys: []string{"3"}}, {label: "right", keys: []string{"right"}},
			{label: "2", keys: []string{"2"}}},
		want: "GREEN-APPLE+CHERRY"},
	{id: "QST-agy-multiwritein", kind: "agy", probe: "multiwritein",
		prompt: func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) },
		steps: []step{{label: "2", keys: []string{"2"}}, {label: "1", keys: []string{"1"}}, {label: "4", keys: []string{"4"}},
			{label: "text", text: "Kiwi"}, {label: "enter", keys: []string{keyEnter}}, {label: "enter2", keys: []string{keyEnter}}},
		want: "GREEN-APPLE+KIWI"},
	{id: "QST-agy-writeinfirst", kind: "agy", probe: "writeinfirst",
		prompt: func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) },
		steps: []step{{label: "4", keys: []string{"4"}}, {label: "text", text: "Purple"}, {label: "enter", keys: []string{keyEnter}},
			{label: "1", keys: []string{"1"}}, {label: "enter2", keys: []string{keyEnter}}},
		want: "PURPLE-APPLE"},
	// The keys face's actions (docs/research/answer-rebuild-advice.md R4, its `*` rows), each walk built so that a key
	// that does nothing changes the answer. Each step that is an action (act) is checked against the rule on the screen
	// before it: the rule offers that action and names the step's key for it (Claude's Tab out of the fruits is no
	// action: its next is Down to Submit). Claude's Up off its free row: the cursor down onto `Type something.`, Up,
	// then a digit that must choose (on the free row it would be typed as text, and only Escape would close the dialog).
	{id: "QST-claude-upfree", kind: "claude", probe: "upfree",
		prompt: func(n int) string { return oneQuestion("AskUserQuestion", n) },
		steps: []step{{label: "down3", keys: []string{"down", "down", "down"}},
			{label: "up", keys: []string{"up"}, act: "choose", digit: 2},
			{label: "2", keys: []string{"2"}, act: "choose", digit: 2}},
		want: "GREEN"},
	// Claude's Right as next on a single choice and Left as back: Right to the fruits unanswered, Apple ticked, Left back
	// to the colour, Green (on to the fruits, Apple still ticked), Cherry, Tab to the review, Enter. A Right that does
	// nothing makes 1 Red; a Left that does nothing makes 2 Banana.
	{id: "QST-claude-rightleft", kind: "claude", probe: "rightleft",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		steps: []step{{label: "right", keys: []string{"right"}, act: "next"},
			{label: "1", keys: []string{"1"}, act: "choose", digit: 1},
			{label: "left", keys: []string{"left"}, act: "back"}, {label: "2", keys: []string{"2"}, act: "choose", digit: 2},
			{label: "3", keys: []string{"3"}, act: "choose", digit: 3}, {label: "tab", keys: []string{"tab"}},
			{label: "enter", keys: []string{keyEnter}, act: "submit"}},
		want: "GREEN-APPLE+CHERRY"},
	// OpenCode's Tab as next on a single choice and Left as back, the same walk to its Submit page.
	{id: "QST-opencode-tableft", kind: "opencode", probe: "tableft",
		prompt: func(n int) string { return twoQuestions("question", "multiple: true", n) },
		steps: []step{{label: "tab", keys: []string{"tab"}, act: "next"},
			{label: "1", keys: []string{"1"}, act: "choose", digit: 1},
			{label: "left", keys: []string{"left"}, act: "back"}, {label: "2", keys: []string{"2"}, act: "choose", digit: 2},
			{label: "3", keys: []string{"3"}, act: "choose", digit: 3}, {label: "tab2", keys: []string{"tab"}, act: "next"},
			{label: "enter", keys: []string{keyEnter}, act: "submit"}},
		want: "GREEN-APPLE+CHERRY"},
	// agy's Left as back: Red (on to the fruits), Left back to the colour, Green chosen again, Apple and Cherry, Enter
	// (Submit All). A Left that does nothing makes the answer Red with Banana ticked.
	{id: "QST-agy-left", kind: "agy", probe: "left",
		prompt: func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) },
		steps: []step{{label: "1", keys: []string{"1"}, act: "choose", digit: 1},
			{label: "left", keys: []string{"left"}, act: "back"},
			{label: "2", keys: []string{"2"}, act: "choose", digit: 2}, {label: "1b", keys: []string{"1"}, act: "choose", digit: 1},
			{label: "3", keys: []string{"3"}, act: "choose", digit: 3}, {label: "enter", keys: []string{keyEnter}, act: "submit"}},
		want: "GREEN-APPLE+CHERRY"},
}

// oneMulti is the prompt for one multi-select question with the options Apple, Banana, Cherry; multi names the kind's
// multi-select field.
func oneMulti(tool, multi string, n int) string {
	return fmt.Sprintf("Use your %s tool to ask me exactly one question: \"Which fruits do you like?\" (header \"Fruits\", a multiple-choice question that allows selecting more than one option, %s, exactly the options Apple, Banana and Cherry). Do not answer it yourself. After my answer, reply with only the letters Q%dA, then the word FRUITS, a hyphen, and every fruit I chose or typed in capitals joined by a plus sign, with no spaces.", tool, multi, n)
}

// fruitsFirst is twoQuestions with the multi-select asked first and the single choice last (the reply's order stays
// the colour, then the fruits).
func fruitsFirst(tool, multi string, n int) string {
	return fmt.Sprintf("Use your %s tool to ask me two questions in one single call: first \"Which fruits do you like?\" (header \"Fruits\", a multiple-choice question that allows selecting more than one option, %s, exactly the options Apple, Banana and Cherry); second \"Which colour do you prefer?\" (header \"Colour\", single choice, exactly the options Red, Green and Blue). Do not answer them yourself. After my answers, reply with only the letters Q%dA, then the colour in capitals, a hyphen, and every fruit I chose or typed in capitals joined by a plus sign, with no spaces.", tool, multi, n)
}

// oneQuestion is the prompt for one single-choice question with the options Red, Green, Blue through the kind's tool.
func oneQuestion(tool string, n int) string {
	return fmt.Sprintf("Use your %s tool to ask me exactly one question: \"Which colour do you prefer?\" with the header \"Colour\" and exactly the three options Red, Green and Blue (single choice). Do not answer it yourself. After my answer, reply with only the letters Q%dA followed by the colour I chose (or typed) in capital letters, with no space.", tool, n)
}

// twoQuestions is the prompt for one call of the kind's tool with a single-choice and a multi-select question; multi
// names the kind's multi-select field.
func twoQuestions(tool, multi string, n int) string {
	return fmt.Sprintf("Use your %s tool to ask me two questions in one single call: first \"Which colour do you prefer?\" (header \"Colour\", single choice, exactly the options Red, Green and Blue); second \"Which fruits do you like?\" (header \"Fruits\", a multiple-choice question that allows selecting more than one option, %s, exactly the options Apple, Banana and Cherry). Do not answer them yourself. After my answers, reply with only the letters Q%dA, then the colour in capitals, a hyphen, and every fruit I chose or typed in capitals joined by a plus sign, with no spaces.", tool, multi, n)
}

// walkSeen is what walk observed of one probe's dialog, beside the facts it keeps for inspection.
type walkSeen struct {
	Refused  string   // the prompt's error, "" when the prompt was accepted
	Dialog   bool     // a dialog came up
	Payloads []string // the saved payloads that are a valid question call
	SendErrs []string // each refused send, naming the step
	RuleErrs []string // each step whose action the rule did not offer, or named another key for
	Steps    []string // the labels of the planned steps
	ClosedAt int      // the 1-based step after which the dialog closed, 0 when the steps never closed it (Escape did)
	Answer   string   // the answer the reply named, "" when none
}

// walkVerdict is o's status and the clause naming what it saw, "" when the probe observed everything it tests. A
// refused prompt, or no dialog at all, is inconclusive (WARN: the model's behaviour, not what the probe tests). A
// walk with no expected answer, a dialog up with no valid question payload captured, a refused send, a step whose action
// the rule did not offer or named another key for, a dialog the steps
// did not close or closed before the last step, a reply naming no answer, or an answer other than want, is a FAIL.
func walkVerdict(o walkSeen, want string) (status, why string) {
	switch {
	case o.Refused != "":
		return "WARN", "inconclusive: the model did not open the dialog"
	case !o.Dialog:
		return "WARN", "inconclusive: the model did not open the dialog"
	case want == "":
		return "FAIL", "the walk has no expected answer"
	case len(o.Payloads) == 0:
		return "FAIL", "no payload captured"
	case len(o.SendErrs) > 0:
		return "FAIL", "a send was refused: " + strings.Join(o.SendErrs, "; ")
	case len(o.RuleErrs) > 0:
		return "FAIL", "the rule disagrees: " + strings.Join(o.RuleErrs, "; ")
	case o.ClosedAt == 0:
		return "FAIL", "the dialog closed only with Escape, not by the steps"
	case o.ClosedAt < len(o.Steps):
		return "FAIL", "closed early after " + o.Steps[o.ClosedAt-1]
	case o.Answer == "":
		return "FAIL", "no reply naming an answer"
	case !sameAnswer(o.Answer, want):
		return "FAIL", "the reply says " + o.Answer + ", not " + want
	}
	return "PASS", ""
}

// sameAnswer is whether got names want's answer: the colour exactly, and the part after the hyphen (the fruits) as a
// set of +-joined items in any order.
func sameAnswer(got, want string) bool {
	gc, gf, _ := strings.Cut(got, "-")
	wc, wf, _ := strings.Cut(want, "-")
	if gc != wc {
		return false
	}
	g, w := strings.Split(gf, "+"), strings.Split(wf, "+")
	slices.Sort(g)
	slices.Sort(w)
	return slices.Equal(g, w)
}

// isQuestionPayload is whether b, a file the kind's hook or plugin saved, holds a valid question call: Claude's
// PreToolUse payload (tool_name AskUserQuestion, tool_input.questions), agy's (toolCall named ask_question, its
// args.questions), or, in OpenCode's one-JSON-object-per-line file, any line that is a question tool call with a
// questions array. Each needs at least one question.
func isQuestionPayload(kind string, b []byte) bool {
	switch kind {
	case "claude":
		var p struct {
			Tool  string `json:"tool_name"`
			Input struct {
				Questions []json.RawMessage `json:"questions"`
			} `json:"tool_input"`
		}
		return json.Unmarshal(b, &p) == nil && p.Tool == "AskUserQuestion" && len(p.Input.Questions) > 0
	case "agy":
		var p struct {
			Call struct {
				Name string `json:"name"`
				Args struct {
					Questions []json.RawMessage `json:"questions"`
				} `json:"args"`
			} `json:"toolCall"`
		}
		return json.Unmarshal(b, &p) == nil && p.Call.Name == "ask_question" && len(p.Call.Args.Questions) > 0
	case "opencode":
		for _, line := range strings.Split(string(b), "\n") {
			var p struct {
				Tool  string `json:"tool"`
				Input struct {
					Questions []json.RawMessage `json:"questions"`
				} `json:"input"`
			}
			if json.Unmarshal([]byte(line), &p) == nil && p.Tool == "question" && len(p.Input.Questions) > 0 {
				return true
			}
		}
	}
	return false
}
