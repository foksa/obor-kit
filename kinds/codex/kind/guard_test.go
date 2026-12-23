package kind_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"obor/kinds/codex/kind"
)

// guardCaptures is the T-2339 probe's captured hook events (docs/research/codex-guard-by-hook.md).
var guardCaptures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "guard")

// call is one event the transport handed obor's guard.
type call struct {
	Tool  string         `json:"tool_name"`
	Cwd   string         `json:"cwd"`
	Input map[string]any `json:"tool_input"`
}

// guardWith runs the transport on Codex's event in from the session dir, the guard answering each call by answer (nil:
// every call allowed): the transport's answer and the calls the guard got.
func guardWith(t *testing.T, in, dir string, answer func(call) (string, int, error)) (string, []call) {
	t.Helper()
	var got []call
	run := func(event []byte) ([]byte, int, error) {
		var c call
		if err := json.Unmarshal(event, &c); err != nil {
			t.Fatalf("the transport sent the guard %s: %v", event, err)
		}
		got = append(got, c)
		if answer == nil {
			return nil, 0, nil
		}
		said, code, err := answer(c)
		return []byte(said), code, err
	}
	return string(kind.Guard([]byte(in), dir, run, func(d string) bool { return d == dir })), got
}

// preToolUse is Codex's PreToolUse of tool with input, run in cwd.
func preToolUse(cwd, tool string, input map[string]any) string {
	b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": "s", "cwd": cwd, "tool_name": tool,
		"tool_input": input})
	return string(b)
}

// Each row of the tool table: the events the guard decides a Codex call by, in the session's directory. A bookkeeping
// tool is no opinion; a tool with no row is unguarded, naming it.
func TestGuardTable(t *testing.T) {
	dir := lane(t, "[mcp_servers.my-tools]\ncommand = \"x\"\n")
	sub := filepath.Join(dir, "it's")
	one := func(tool string, input map[string]any) []call { return []call{{tool, dir, input}} }
	mcpEvent := func(server string) map[string]any {
		return map[string]any{"mcp_server": server, "mcp_file": kind.ConfigFile}
	}
	unguarded := func(tool string) []call {
		return one("unguarded", map[string]any{"tool": tool, "why": "obor has no rule for Codex tool " + tool + ": update obor"})
	}
	patch := "*** Begin Patch\n*** Add File: a.txt\n+*** Add File: text.txt\n*** Update File: b.txt\n*** Move to: /out/c.txt\n@@\n-x\n+y\n" +
		" *** Delete File: d.txt\n*** End Patch"
	for _, c := range []struct {
		name, cwd, tool string
		input           map[string]any
		want            []call
	}{
		{"a command", dir, "Bash", map[string]any{"command": "ls"}, one("Bash", map[string]any{"command": "ls"})},
		{"a command in another directory", sub, "Bash", map[string]any{"command": "git add ."},
			one("Bash", map[string]any{"command": "cd '" + dir + `/it'\''s' && git add .`})},
		{"no command, in another directory", sub, "Bash", nil, one("Bash", map[string]any{"command": ""})},
		{"a patch of several files", sub, "apply_patch", map[string]any{"command": patch}, []call{
			{"Write", dir, map[string]any{"file_path": sub + "/a.txt"}}, {"Write", dir, map[string]any{"file_path": sub + "/b.txt"}},
			{"Write", dir, map[string]any{"file_path": "/out/c.txt"}}, {"Write", dir, map[string]any{"file_path": sub + "/d.txt"}}}},
		{"a patch naming no file", dir, "apply_patch", map[string]any{"command": "x"}, one("Write", map[string]any{"file_path": ""})},
		{"an image", sub, "view_image", map[string]any{"path": "dot.png"}, one("Read", map[string]any{"file_path": sub + "/dot.png"})},
		{"obor's own MCP tool", dir, "mcp__obor__job_next", nil, one("mcp", mcpEvent("obor"))},
		{"a server the project's config does not declare", dir, "mcp__other__a__b", nil, one("mcp", mcpEvent("other"))},
		{"a server it declares, as a tool's name spells it", dir, "mcp__my_tools__run", nil, nil},
		{"a resource of a server it does not declare", dir, "read_mcp_resource", map[string]any{"server": "other"},
			one("mcp", mcpEvent("other"))},
		{"a resource of a server it declares, by its config name", dir, "read_mcp_resource", map[string]any{"server": "my-tools"}, nil},
		{"a resource naming no server", dir, "read_mcp_resource", nil, one("mcp", mcpEvent(""))},
		{"a subagent", dir, "collaborationspawn_agent", map[string]any{"task_name": "x", "message": "gAAAA"},
			one("subagent", map[string]any{"tool": "collaborationspawn_agent",
				"why": "the role's subagents switch is off (agents.roles.<role>.subagents): this agent starts no Codex subagent"})},
		{"web search", dir, "webrun", map[string]any{"search_query": []any{}}, nil},
		{"a background question", dir, "request_user_input_async", nil, nil},
		{"a blocking question", dir, "request_user_input", nil, nil},
		{"the time", dir, "clockcurr_time", nil, nil},
		{"a sleep", dir, "clocksleep", nil, nil},
		{"waiting for a subagent", dir, "collaborationwait_agent", nil, nil},
		{"the list of subagents", dir, "collaborationlist_agents", nil, nil},
		{"a message to a subagent", dir, "collaborationsend_message", nil, nil},
		{"the MCP resources", dir, "list_mcp_resources", nil, nil},
		{"an unknown tool", dir, "mystery_tool", nil, unguarded("mystery_tool")},
		{"a plugin install", dir, "request_plugin_install", nil, unguarded("request_plugin_install")},
		{"no tool named", dir, "", nil, one("unguarded", map[string]any{
			"why": "obor has no rule for a Codex tool call naming no tool: update obor"})},
	} {
		out, got := guardWith(t, preToolUse(c.cwd, c.tool, c.input), dir, nil)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: the guard got %+v, want %+v", c.name, got, c.want)
		}
		if out != "" {
			t.Errorf("%s: allowed, and answered %q; want nothing", c.name, out)
		}
	}
}

// A deny is Codex's JSON with the guard's own line, the first of a patch's files that is refused deciding the call. A run
// of the guard that fails, and an event that does not parse, are denies naming what failed. Outside a running project
// nothing runs; a call that names a directory outside the project is guarded by the session's.
func TestGuardAnswers(t *testing.T) {
	reason := func(out string) string {
		var a struct {
			Out struct {
				Event    string `json:"hookEventName"`
				Decision string `json:"permissionDecision"`
				Reason   string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if json.Unmarshal([]byte(out), &a) != nil || a.Out.Event != "PreToolUse" || a.Out.Decision != "deny" {
			return "no deny: " + out
		}
		return a.Out.Reason
	}
	const dir = "/p"
	ls := preToolUse(dir, "Bash", map[string]any{"command": "ls"})
	for _, c := range []struct {
		name, in string
		said     string
		code     int
		err      error
		want     string
	}{
		{"a denial", ls, "obor: workers <don't> do that\n", 2, nil, "obor: workers <don't> do that"},
		{"a denial with no line", ls, "", 2, nil, "obor: the hook transport denies the call: obor hook pre-tool-use exited 2"},
		{"another exit", ls, "boom", 1, nil, "obor: the hook transport denies the call: obor hook pre-tool-use exited 1 boom"},
		{"no answer", ls, "", -1, errors.New("no answer within 25s"),
			"obor: the hook transport denies the call: obor hook pre-tool-use: no answer within 25s"},
		{"an event that does not parse", "{", "", 0, nil, "obor: cannot read Codex's hook event: unexpected end of JSON input"},
	} {
		out, _ := guardWith(t, c.in, dir, func(call) (string, int, error) { return c.said, c.code, c.err })
		if got := reason(out); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	two := preToolUse(dir, "apply_patch", map[string]any{"command": "*** Add File: a\n+x\n*** Add File: b\n+x\n*** Add File: c\n+x"})
	out, got := guardWith(t, two, dir, func(c call) (string, int, error) {
		if c.Input["file_path"] == "/p/b" {
			return "obor: b is protected", 2, nil
		}
		return "", 0, nil
	})
	if reason(out) != "obor: b is protected" || len(got) != 2 {
		t.Errorf("a patch whose second file is refused: %q after %d files, want its deny after 2", out, len(got))
	}
	if _, got := guardWith(t, preToolUse("/tmp", "Bash", map[string]any{"command": "ls"}), dir, nil); len(got) != 1 || got[0].Cwd != dir ||
		got[0].Input["command"] != "cd '/tmp' && ls" {
		t.Errorf("a command outside the project: the guard got %+v, want it from the session's directory", got)
	}
	ran := false
	run := func([]byte) ([]byte, int, error) { ran = true; return nil, 2, nil }
	if out := kind.Guard([]byte(ls), dir, run, func(string) bool { return false }); len(out) != 0 || ran {
		t.Errorf("outside a running project: answered %q, the guard ran %t; want neither", out, ran)
	}
}

// Every PreToolUse Codex sent in the probe has a row in the table: none reaches the guard as an unknown tool.
func TestGuardKnowsTheCapturedTools(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(guardCaptures, "codex-*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	tools, handed := map[string]bool{}, 0
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			var l struct {
				Event string
				Data  json.RawMessage
			}
			var ev call
			if json.Unmarshal([]byte(line), &l) != nil || l.Event != "PreToolUse" || json.Unmarshal(l.Data, &ev) != nil {
				continue
			}
			tools[ev.Tool] = true
			_, got := guardWith(t, string(l.Data), ev.Cwd, nil)
			handed += len(got)
			for _, c := range got {
				if c.Tool == "unguarded" || c.Tool == "Write" && c.Input["file_path"] == "" {
					t.Errorf("%s: %s reached the guard as %+v", filepath.Base(file), ev.Tool, c)
				}
			}
		}
	}
	if len(tools) < 10 || handed < 20 {
		t.Fatalf("precondition: the captures hold %d tools (%v) and %d events reached the guard, want the probe's", len(tools), tools, handed)
	}
}
