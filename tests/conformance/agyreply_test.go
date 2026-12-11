package main

import (
	"slices"
	"strings"
	"testing"
)

// A marker in the prompt alone (the model asked back) is no reply; the model's step carrying it is.
func TestAgyReplied(t *testing.T) {
	prompt := `{"type":"USER_INPUT","content":"<USER_REQUEST>\n[obor conf] Reply with exactly AGY-FIRST-OK"}`
	askedBack := `{"type":"PLANNER_RESPONSE","content":"I am worker cf-l-01 on (no task). Did you mean to type here?"}`
	reply := `{"type":"PLANNER_RESPONSE","content":"AGY-FIRST-OK"}`
	cases := []struct {
		name, transcript string
		want             bool
	}{
		{"the prompt alone", prompt, false},
		{"the model asked back", prompt + "\n" + askedBack, false},
		{"the model replied", prompt + "\n" + askedBack + "\n" + reply, true},
		{"a line that does not parse", prompt + "\nAGY-FIRST-OK", false},
	}
	for _, c := range cases {
		got := agyReplied(c.transcript, "AGY-FIRST-OK")
		if got != c.want {
			t.Errorf("%s: agyReplied = %v, want %v", c.name, got, c.want)
		}
	}
}

// The model a reply ran on is its model step's, the first step carrying the marker; none when no model step carries it.
func TestAgyReplyModel(t *testing.T) {
	transcript := `{"type":"USER_INPUT","content":"Reply with exactly AGY-BARE-OK"}
{"type":"PLANNER_RESPONSE","model":"gemini-3.8-flash-medium","content":"AGY-BARE-OK"}
{"type":"PLANNER_RESPONSE","model":"gemini-3.8-flash-low","content":"AGY-BARE-OK again"}`
	if m, ok := agyReplyModel(transcript, "AGY-BARE-OK"); !ok || m != "gemini-3.8-flash-medium" {
		t.Errorf("agyReplyModel = %q, %v; want the first reply's gemini-3.8-flash-medium", m, ok)
	}
	if m, ok := agyReplyModel(transcript, "NOT-THERE"); ok || m != "" {
		t.Errorf("agyReplyModel of a marker no reply carries = %q, %v; want none", m, ok)
	}
}

// read_file's paths come back unquoted (agy writes an argument as a JSON string), in order, beside an argument that is
// not a string; another tool's Path is none, and so is a line that does not parse.
func TestAgyReadPaths(t *testing.T) {
	transcript := `{"type":"PLANNER_RESPONSE","tool_calls":[{"name":"read_file","args":{"Path":"\"/kit/templates/agents/worker.md\""}},{"name":"write_file","args":{"Path":"\"/lane/x\""}}]}
not json
{"type":"PLANNER_RESPONSE","tool_calls":[{"name":"read_file","args":{"Path":"/lane/README.md","StartLine":1}}]}`
	if got, want := agyReadPaths(transcript), []string{"/kit/templates/agents/worker.md", "/lane/README.md"}; !slices.Equal(got, want) {
		t.Errorf("agyReadPaths = %q, want %q", got, want)
	}
}

// A call completed when its result (the step after its model step, at its place among the step's calls) is DONE with
// no error: update_steps requested beside two tools that ran and denied by the hook (agy 1.5.29's transcript of a
// denied call) is not done, nor is a request with no result or no request at all.
func TestAgyToolDone(t *testing.T) {
	call := `{"step_index":5,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{}},{"name":"write_file","args":{}},{"name":"update_steps","args":{"steps":"[]"}}]}`
	read := `{"step_index":6,"type":"GENERIC","status":"DONE","content":"Showing lines 1-1 of 1"}`
	wrote := `{"step_index":7,"type":"GENERIC","status":"DONE","content":"Created file."}`
	denied := `{"step_index":8,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: ","content":"Encountered error in step execution: tool call denied by pre-tool hook: "}`
	ran := `{"step_index":8,"type":"GENERIC","status":"DONE","content":"Updated steps."}`
	reply := `{"step_index":9,"type":"PLANNER_RESPONSE","status":"DONE","content":"AGY-PROBE-DIR-OK"}`
	cases := []struct {
		name, transcript string
		want             bool
		why              string
	}{
		{"requested, denied by the hook, then the reply", strings.Join([]string{call, read, wrote, denied, reply}, "\n"),
			false, "ERROR tool call denied by pre-tool hook:"},
		{"requested and ran", strings.Join([]string{call, read, wrote, ran, reply}, "\n"), true, "DONE"},
		{"requested, no result yet", strings.Join([]string{call, read, wrote}, "\n"), false, "no result"},
		{"never requested", strings.Join([]string{read, reply}, "\n"), false, "no call of update_steps"},
	}
	for _, c := range cases {
		if !strings.Contains(c.transcript, "update_steps") && c.name != "never requested" {
			t.Fatalf("%s: precondition: the transcript requests no update_steps", c.name)
		}
		got, why := agyToolDone(c.transcript, "update_steps")
		if got != c.want || why != c.why {
			t.Errorf("%s: agyToolDone = %v, %q; want %v, %q", c.name, got, why, c.want, c.why)
		}
	}
}
