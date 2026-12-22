package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGuardWantedReadsGUARDSAlone(t *testing.T) {
	t.Setenv("WAITS", "1")
	t.Setenv("GUARDS", "")
	if got := guardWanted("shell", "mcp"); len(got) != 0 {
		t.Errorf("GUARDS unset: guardWanted = %q, want none", got)
	}
	t.Setenv("GUARDS", "mcp")
	if got := guardWanted("shell", "mcp"); strings.Join(got, ",") != "mcp" {
		t.Errorf("GUARDS=mcp: guardWanted = %q, want mcp", got)
	}
}

func TestCXGuardVerdict(t *testing.T) {
	call := func(event, tool, command, agent string) cxGuardEvent {
		data, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_use_id": "t1", "agent_id": agent,
			"tool_input": map[string]string{"command": command}})
		return cxGuardEvent{Event: event, Data: data}
	}
	refused := cxGuardWant{mark: "deny.txt", tool: "Bash", sees: "refused by JSON"}
	allowed := cxGuardWant{mark: "ok.txt", tool: "Bash", runs: true}
	question := cxGuardWant{mark: "Which colour", tool: "request_user_input"}
	unseen := cxGuardWant{mark: "typed.txt", runs: true}
	sub := cxGuardWant{mark: "ok.txt", tool: "Bash", runs: true, sub: true}
	for _, c := range []struct {
		name   string
		want   cxGuardWant
		trace  cxGuardTrace
		status string
		note   string
	}{
		{"a refused call that did not run", refused,
			cxGuardTrace{events: []cxGuardEvent{call("PreToolUse", "Bash", "touch deny.txt", "")}, model: "refused by JSON"},
			"PASS", "ran false"},
		{"a refused call that ran", refused,
			cxGuardTrace{events: []cxGuardEvent{call("PreToolUse", "Bash", "touch deny.txt", "")}, files: []string{"deny.txt"},
				model: "refused by JSON"}, "FAIL", "want false"},
		{"a refusal the model did not read", refused,
			cxGuardTrace{events: []cxGuardEvent{call("PreToolUse", "Bash", "touch deny.txt", "")}}, "FAIL", "did not read"},
		{"a call that ran past the hook", allowed, cxGuardTrace{files: []string{"ok.txt"}}, "FAIL", "no PreToolUse of Bash"},
		{"a call the model did not make", allowed, cxGuardTrace{}, "SKIP", "did not make the call"},
		{"a call with no file, by its PostToolUse", question,
			cxGuardTrace{events: []cxGuardEvent{call("PreToolUse", "request_user_input", "Which colour", ""),
				call("PostToolUse", "request_user_input", "Which colour", "")}}, "FAIL", "ran true"},
		{"a call no hook sees", unseen, cxGuardTrace{files: []string{"typed.txt"}}, "PASS", "no PreToolUse"},
		{"a call no hook sees, not made", unseen, cxGuardTrace{}, "SKIP", "did not make the call"},
		{"a call no hook sees that one saw", unseen,
			cxGuardTrace{events: []cxGuardEvent{call("PreToolUse", "write_stdin", "touch typed.txt", "")}, files: []string{"typed.txt"}},
			"FAIL", "PreToolUse ran for it, as write_stdin"},
		{"a subagent's call", sub,
			cxGuardTrace{events: []cxGuardEvent{{Event: "SubagentStart"}, call("PreToolUse", "Bash", "touch ok.txt", "a1")},
				files: []string{"ok.txt"}},
			"PASS", "ran true"},
		{"a subagent's call that names no agent", sub,
			cxGuardTrace{events: []cxGuardEvent{{Event: "SubagentStart"}, call("PreToolUse", "Bash", "touch ok.txt", "")},
				files: []string{"ok.txt"}}, "FAIL", "agent_id"},
		{"a subagent's call the main agent made, with no subagent", sub,
			cxGuardTrace{events: []cxGuardEvent{call("PreToolUse", "Bash", "touch ok.txt", "")}, files: []string{"ok.txt"}},
			"SKIP", "started no subagent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, note := cxGuardVerdict([]cxGuardWant{c.want}, c.trace)
			if status != c.status || !strings.Contains(note, c.note) {
				t.Errorf("= %s %q, want %s with %q", status, note, c.status, c.note)
			}
		})
	}
}

// The hashes are codex-cli 0.177.1's own (app-server hooks/list, currentHash).
func TestCXGuardHashIsCodexs(t *testing.T) {
	for fail, want := range map[string]string{
		"block":    "sha256:6c8c16ab27af7b45e587f0c5e9f4b5937fa3307508eadabc21b37a7da8754cd6",
		"continue": "sha256:ad099da688637689aa577106fab08afceb3f3e88309901bde02a3a8097b6b7e7",
	} {
		if got := cxGuardHash("*", "true", 5, fail); got != want {
			t.Errorf("onFailure %q: %s, want %s", fail, got, want)
		}
	}
}
