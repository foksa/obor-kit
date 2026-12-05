package main

import (
	"strings"
	"testing"

	"obor/internal/agents"
)

// msgVerdict finds the turn's user prompt, reply and paired tool call, and names each one it lacks.
func TestMSGVerdict(t *testing.T) {
	user := agents.Message{Role: agents.RoleUser, Text: "[obor conformance] " + msgAsk + ": read " + msgFile}
	tool := agents.Message{Role: agents.RoleTool, ID: "t1", Name: "Read", Text: msgFile}
	result := agents.Message{Role: agents.RoleResult, ID: "t1", Text: "1\t" + msgFileMark}
	reply := agents.Message{Role: agents.RoleAssistant, Text: "**MSGR21**"}
	echo := agents.Message{Role: agents.RoleAssistant, Text: "I will reply with the letters MSGR and 20+1"}
	other := agents.Message{Role: agents.RoleTool, ID: "t2", Name: "Bash", Text: "ls"}
	cases := []struct {
		name    string
		rows    []agents.Message
		missing []string
	}{
		{"all three", []agents.Message{user, other, tool, result, echo, reply}, nil},
		{"no rows", nil, []string{"no user row with MSGQ", "no assistant row with MSGR21",
			"no result row with the file's " + msgFileMark}},
		{"the reply only echoes the ask", []agents.Message{user, tool, result, echo},
			[]string{"no assistant row with MSGR21"}},
		{"the user row is not the prompt", []agents.Message{{Role: agents.RoleAssistant, Text: msgAsk}, tool, result, reply},
			[]string{"no user row with MSGQ"}},
		{"the result has no call", []agents.Message{user, other, result, reply},
			[]string{"the result (id t1) pairs with no tool row"}},
		{"a result without the file's mark", []agents.Message{user, tool, {Role: agents.RoleResult, ID: "t1", Text: "no such file"}, reply},
			[]string{"no result row with the file's " + msgFileMark}},
		{"a result without an id", []agents.Message{user, tool, {Role: agents.RoleResult, Text: msgFileMark}, reply},
			[]string{"no result row with the file's " + msgFileMark}},
	}
	for _, c := range cases {
		missing, fact := msgVerdict(c.rows)
		if strings.Join(missing, "; ") != strings.Join(c.missing, "; ") {
			t.Errorf("%s: missing %q, want %q", c.name, missing, c.missing)
		}
		if fact == "" {
			t.Errorf("%s: no fact", c.name)
		}
	}
	missing, fact := msgVerdict([]agents.Message{user, other, tool, result, echo, reply})
	if len(missing) != 0 {
		t.Fatalf("all three: missing %q", missing)
	}
	for _, want := range []string{`assistant "**MSGR21**"`, `tool "Read" "msg-probe.txt" paired by id t1`,
		"rows: user 1, assistant 2, tool 2, result 1"} {
		if !strings.Contains(fact, want) {
			t.Errorf("all three: fact %q lacks %q", fact, want)
		}
	}
}
