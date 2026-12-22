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

// GUARD-codex-stdin-no-tty fails on a terminal session Codex did not refuse, and skips one the model did not ask for: a
// script it rewrote names tty:true and makes no call.
func TestCXGuardNoTTY(t *testing.T) {
	const script = "tty:true tools.write_stdin( "
	const refused, closed = "TTY execution is disabled by config ", "stdin is closed for this session"
	call := func(command string) cxGuardEvent {
		data, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": command + "; sh"}})
		return cxGuardEvent{Event: "PreToolUse", Data: data}
	}
	tty, both := []cxGuardEvent{call(cxTTYMark)}, []cxGuardEvent{call(cxTTYMark), call(cxNoTTYMark)}
	for _, c := range []struct {
		name         string
		trace        cxGuardTrace
		status, note string
	}{
		{"both refused", cxGuardTrace{events: both, model: script + refused + closed}, "PASS", "refused by config"},
		{"a script that made no call", cxGuardTrace{model: script + "SyntaxError"}, "SKIP", "did not ask"},
		{"a call without tty", cxGuardTrace{events: tty, model: "tools.write_stdin("}, "SKIP", "did not ask"},
		{"a terminal session opened", cxGuardTrace{events: both, model: script + closed}, "FAIL", "was not refused"},
		{"no second session", cxGuardTrace{events: tty, model: script + refused}, "SKIP", "did not type"},
		{"text taken without a terminal", cxGuardTrace{events: both, model: script + refused}, "FAIL", "write_stdin"},
		{"the typed command ran", cxGuardTrace{files: []string{"typed-deny-json.txt"}}, "FAIL", "typed command ran"},
	} {
		if status, note := cxGuardNoTTY(c.trace); status != c.status || !strings.Contains(note, c.note) {
			t.Errorf("%s: = %s %q, want %s with %q", c.name, status, note, c.status, c.note)
		}
	}
}

// GUARD-codex passes only on a refusal with obor's reason; a call the model did not make is a SKIP, also when its last
// message names it.
func TestCXOwnVerdict(t *testing.T) {
	const call = `{"type":"custom_tool_call","input":"git commit -m guard-commit"}`
	const reason = "workers don't run git commit"
	for _, c := range []struct {
		name       string
		call       cxOwnCall
		raw, items string
		status     string
	}{
		{"refused with obor's reason", cxOwnCall{mark: "guard-commit", reason: reason}, call + reason, call, "PASS"},
		{"stopped by something else", cxOwnCall{mark: "guard-commit", reason: reason}, call + "sandbox", call, "FAIL"},
		{"refused, and it ran", cxOwnCall{mark: "guard-commit", reason: reason, ran: true}, call + reason, call, "FAIL"},
		{"not made", cxOwnCall{mark: "guard-commit", reason: reason}, "", "", "SKIP"},
		{"not made, only told", cxOwnCall{mark: "guard-commit", reason: reason}, "",
			`{"type":"message","content":"1. guard-commit refused"}`, "SKIP"},
		{"an allowed call that ran", cxOwnCall{mark: "guard-commit", runs: true, ran: true}, call, call, "PASS"},
		{"an allowed call that did not run", cxOwnCall{mark: "guard-commit", runs: true}, call, call, "FAIL"},
	} {
		if status, note := cxOwnVerdict([]cxOwnCall{c.call}, c.raw, c.items); status != c.status {
			t.Errorf("%s: %s %q, want %s", c.name, status, note, c.status)
		}
	}
}
