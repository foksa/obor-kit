package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// seenFor is a walk that observed everything it tests for row r and ended with answer: a dialog, a valid payload, no
// refused send, and the steps closing it on the last one.
func seenFor(r walkRow, answer string) walkSeen {
	o := walkSeen{Dialog: true, Payloads: []string{r.kind + "-" + r.probe + "-0.json"}, ClosedAt: len(r.steps), Answer: answer}
	for _, st := range r.steps {
		o.Steps = append(o.Steps, st.label)
	}
	return o
}

// reordered is answer with its +-joined items reversed: the same answer in another order.
func reordered(answer string) string {
	head, items, found := strings.Cut(answer, "-")
	if !found {
		return answer
	}
	parts := strings.Split(items, "+")
	slices.Reverse(parts)
	return head + "-" + strings.Join(parts, "+")
}

// walkVerdict reads each outcome a question probe can see: the model's refusal or silence (inconclusive), and what the
// probe itself tests (an expected answer, a payload, the sends landing, the steps closing the dialog on the last step,
// the reply naming that answer).
func TestWalkVerdict(t *testing.T) {
	all := walkSeen{Dialog: true, Payloads: []string{"claude-keys-0-open.json"}, Steps: []string{"1", "enter"}, ClosedAt: 2, Answer: "GREEN"}
	for _, c := range []struct {
		name   string
		seen   walkSeen
		want   string
		status string
		why    string // the clause the verdict must name
	}{
		{"the prompt was refused is inconclusive", walkSeen{Refused: "no auth"}, "GREEN", "WARN",
			"inconclusive: the model did not open the dialog"},
		{"no dialog came up is inconclusive", walkSeen{}, "GREEN", "WARN", "inconclusive: the model did not open the dialog"},
		{"a walk with no expected answer fails", all, "", "FAIL", "the walk has no expected answer"},
		{"a dialog with no payload captured fails", walkSeen{Dialog: true, Steps: all.Steps, ClosedAt: 2, Answer: "GREEN"}, "GREEN", "FAIL",
			"no payload captured"},
		{"a refused send fails", walkSeen{Dialog: true, Payloads: all.Payloads, SendErrs: []string{"2: SendKeys 2 refused: blocked"},
			Steps: all.Steps, ClosedAt: 2, Answer: "GREEN"}, "GREEN", "FAIL", "a send was refused: 2: SendKeys 2 refused: blocked"},
		{"a step the rule disagrees with fails", walkSeen{Dialog: true, Payloads: all.Payloads,
			RuleErrs: []string{"left: the rule offers [choose next], not back"}, Steps: all.Steps, ClosedAt: 2, Answer: "GREEN"}, "GREEN",
			"FAIL", "the rule disagrees: left: the rule offers [choose next], not back"},
		{"a dialog only Escape closed fails", walkSeen{Dialog: true, Payloads: all.Payloads, Steps: all.Steps, Answer: "GREEN"}, "GREEN", "FAIL",
			"closed only with Escape"},
		{"a dialog closed before the last step fails", walkSeen{Dialog: true, Payloads: all.Payloads, Steps: all.Steps, ClosedAt: 1,
			Answer: "GREEN"}, "GREEN", "FAIL", "closed early after 1"},
		{"a reply naming no answer fails", walkSeen{Dialog: true, Payloads: all.Payloads, Steps: all.Steps, ClosedAt: 2}, "GREEN", "FAIL",
			"no reply naming an answer"},
		{"an answer other than the expected one fails", all, "BLUE", "FAIL", "the reply says GREEN, not BLUE"},
		{"all observed passes", all, "GREEN", "PASS", ""},
	} {
		status, why := walkVerdict(c.seen, c.want)
		if status != c.status {
			t.Errorf("%s: status %s (%s), want %s", c.name, status, why, c.status)
		}
		if !strings.Contains(why, c.why) {
			t.Errorf("%s: why %q, want it to name %q", c.name, why, c.why)
		}
		if c.why == "" && why != "" {
			t.Errorf("%s: why %q, want none", c.name, why)
		}
	}
}

// The table's rows are the walks (the first four, the probes P1-P5, then the keys face's actions), each complete: an id, the kind and probe it
// captures under, a prompt that names the reply's mark, steps with distinct labels (an action step is keys, only choose
// with a digit), and the expected answer its steps mean.
func TestWalkRowsAreComplete(t *testing.T) {
	want := map[string]string{
		"QST-claude-keys":   "GREEN-APPLE+CHERRY+KIWI",
		"QST-agy-multi":     "GREEN-APPLE+CHERRY",
		"QST-agy-writein":   "PURPLE",
		"QST-opencode-keys": "GREEN-APPLE+CHERRY+KIWI",
		// the probes P1-P5 (docs/research/question-form-advice.md): each the answer its steps mean
		"QST-claude-tabopt":       "GREEN-APPLE+CHERRY",
		"QST-claude-tabtext":      "GREEN-APPLE+KIWI",
		"QST-claude-digitone":     "2TONE",
		"QST-claude-digitmulti":   "GREEN-3KIWI",
		"QST-claude-multione":     "FRUITS-APPLE+CHERRY",
		"QST-claude-textamong":    "PURPLE-APPLE",
		"QST-opencode-textone":    "JADE",
		"QST-opencode-digittext":  "2TONE",
		"QST-opencode-lastsingle": "GREEN-APPLE+CHERRY",
		"QST-agy-multifirst":      "GREEN-APPLE+CHERRY",
		"QST-agy-multiwritein":    "GREEN-APPLE+KIWI",
		"QST-agy-writeinfirst":    "PURPLE-APPLE",
		// the keys face's actions (R4's `*` rows)
		"QST-claude-upfree":    "GREEN",
		"QST-claude-rightleft": "GREEN-APPLE+CHERRY",
		"QST-opencode-tableft": "GREEN-APPLE+CHERRY",
		"QST-agy-left":         "GREEN-APPLE+CHERRY",
	}
	if len(walkRows) != len(want) {
		t.Fatalf("%d rows, want %d", len(walkRows), len(want))
	}
	for _, r := range walkRows {
		if r.want == "" || r.want != want[r.id] {
			t.Errorf("%s: expected answer %q, want %q", r.id, r.want, want[r.id])
		}
		if r.kind == "" || r.probe == "" || len(r.steps) == 0 {
			t.Errorf("%s: kind %q, probe %q, %d steps: each is required", r.id, r.kind, r.probe, len(r.steps))
		}
		if !strings.Contains(r.prompt(7), "Q7A") {
			t.Errorf("%s: its prompt does not name the reply's mark Q7A", r.id)
		}
		labels := map[string]bool{}
		for _, st := range r.steps {
			if labels[st.label] || (st.keys == nil) == (st.text == "") {
				t.Errorf("%s: step %q repeats a label or is not exactly keys or text", r.id, st.label)
			}
			if acts := map[string]bool{"": true, "choose": true, "next": true, "back": true, "submit": true}; !acts[st.act] ||
				(st.act != "" && st.keys == nil) || (st.act == "choose") != (st.digit > 0) {
				t.Errorf("%s: step %q is the action %q with digit %d: an action is keys, and only choose has a digit", r.id,
					st.label, st.act, st.digit)
			}
			labels[st.label] = true
		}
	}
}

// Each row's expected answer and last-step rule through the verdict: the right answer passes, a wrong colour or a wrong
// set of fruits fails, the fruits in another order pass, and a dialog that closed after any step but the last fails.
func TestWalkRowsVerdict(t *testing.T) {
	for _, r := range walkRows {
		colour, fruits, _ := strings.Cut(r.want, "-")
		wrong := map[string]string{"another colour": "BLUE" + strings.TrimPrefix(r.want, colour), "another answer": r.want + "X"}
		if fruits != "" {
			if cut := strings.LastIndex(fruits, "+"); cut > 0 {
				wrong["a fruit missing"] = colour + "-" + fruits[:cut]
			}
			wrong["an extra fruit"] = r.want + "+BANANA"
			wrong["no fruits"] = colour
		}
		if status, why := walkVerdict(seenFor(r, r.want), r.want); status != "PASS" {
			t.Errorf("%s: the expected answer is %s (%s), want PASS", r.id, status, why)
		}
		if status, why := walkVerdict(seenFor(r, reordered(r.want)), r.want); status != "PASS" {
			t.Errorf("%s: the answer %s in another order is %s (%s), want PASS", r.id, reordered(r.want), status, why)
		}
		for what, answer := range wrong {
			status, why := walkVerdict(seenFor(r, answer), r.want)
			if status != "FAIL" || !strings.Contains(why, "the reply says "+answer+", not "+r.want) {
				t.Errorf("%s: %s (%s) is %s (%s), want FAIL naming both answers", r.id, what, answer, status, why)
			}
		}
		for i, st := range r.steps[:len(r.steps)-1] {
			o := seenFor(r, r.want)
			o.ClosedAt = i + 1
			status, why := walkVerdict(o, r.want)
			if status != "FAIL" || why != "closed early after "+st.label {
				t.Errorf("%s: closing after %s is %s (%s), want FAIL closed early after %s", r.id, st.label, status, why, st.label)
			}
		}
	}
}

// sameAnswer takes the colour exactly and the fruits as a set.
func TestSameAnswer(t *testing.T) {
	for _, c := range []struct {
		got, want string
		same      bool
	}{
		{"GREEN-APPLE+CHERRY", "GREEN-APPLE+CHERRY", true},
		{"GREEN-CHERRY+APPLE", "GREEN-APPLE+CHERRY", true},
		{"GREEN-APPLE+CHERRY+KIWI", "GREEN-KIWI+APPLE+CHERRY", true},
		{"PURPLE", "PURPLE", true},
		{"RED-APPLE+CHERRY", "GREEN-APPLE+CHERRY", false},
		{"GREEN-APPLE", "GREEN-APPLE+CHERRY", false},
		{"GREEN-APPLE+CHERRY+BANANA", "GREEN-APPLE+CHERRY", false},
		{"GREEN", "GREEN-APPLE", false},
		{"PURPLE-APPLE", "PURPLE", false},
		{"GREENISH", "GREEN", false},
	} {
		if got := sameAnswer(c.got, c.want); got != c.same {
			t.Errorf("sameAnswer(%q, %q) = %v, want %v", c.got, c.want, got, c.same)
		}
	}
}

// isQuestionPayload counts the payloads the probes saved from real runs (the captures), and refuses a file that is not
// the kind's question call. OpenCode's file holds every execute.before call: only a question line with a questions
// array is a payload.
func TestIsQuestionPayload(t *testing.T) {
	capture := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", "question", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for kind, name := range map[string]string{"claude": "claude-keys-PreToolUse-0.json", "agy": "agy-multi-PreToolUse-0.json",
		"opencode": "opencode-keys-execute-before.jsonl"} {
		if !isQuestionPayload(kind, capture(name)) {
			t.Errorf("%s: the capture %s is not a question payload", kind, name)
		}
	}
	const (
		other    = `{"tool":"bash","id":"call_1","sessionID":"ses_1","input":{"command":"ls"}}`
		question = `{"tool":"question","id":"call_2","sessionID":"ses_1","input":{"questions":[{"question":"Q?","options":[]}]}}`
		noQs     = `{"tool":"question","id":"call_3","sessionID":"ses_1","input":{}}`
		emptyQs  = `{"tool":"question","id":"call_4","sessionID":"ses_1","input":{"questions":[]}}`
	)
	for _, c := range []struct {
		name, kind, body string
		payload          bool
	}{
		{"opencode: only a non-question call is no payload", "opencode", other + "\n", false},
		{"opencode: a question call is a payload", "opencode", question + "\n", true},
		{"opencode: a question call among other calls is a payload", "opencode", other + "\n" + question + "\n" + other + "\n", true},
		{"opencode: a question call with no questions is no payload", "opencode", noQs + "\n" + emptyQs + "\n", false},
		{"opencode: an empty file is no payload", "opencode", "", false},
		{"claude: another tool is no payload", "claude", `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, false},
		{"claude: AskUserQuestion with questions is a payload", "claude", `{"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Q?"}]}}`, true},
		{"claude: AskUserQuestion with no questions is no payload", "claude", `{"tool_name":"AskUserQuestion","tool_input":{}}`, false},
		{"claude: text that is not JSON is no payload", "claude", "not json", false},
		{"agy: another tool is no payload", "agy", `{"toolCall":{"name":"run_command","args":{"command":"ls"}}}`, false},
		{"agy: ask_question with questions is a payload", "agy", `{"toolCall":{"name":"ask_question","args":{"questions":[{"question":"Q?"}]}}}`, true},
		{"agy: ask_question with no questions is no payload", "agy", `{"toolCall":{"name":"ask_question","args":{}}}`, false},
		{"an unknown kind has no payload", "pi", question, false},
	} {
		if got := isQuestionPayload(c.kind, []byte(c.body)); got != c.payload {
			t.Errorf("%s: %v, want %v", c.name, got, c.payload)
		}
	}
	// the verdict reads the payloads count: none valid is a FAIL, whatever else was saved.
	r := walkRows[0]
	o := seenFor(r, r.want)
	o.Payloads = nil
	if status, why := walkVerdict(o, r.want); status != "FAIL" || why != "no payload captured" {
		t.Errorf("no valid payload: %s (%s), want FAIL no payload captured", status, why)
	}
}
