package kind_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"obor/kinds/agy/kind"
)

// ran is one run of obor hook a fake Runner saw: the hook's name and the Claude Code event it got.
type ran struct {
	name  string
	event map[string]any
}

// fake is a Runner answering every run with out, errOut, code and err, recording each run.
func fake(runs *[]ran, out, errOut string, code int, err error) kind.Runner {
	return func(name string, event []byte) ([]byte, []byte, int, error) {
		var ev map[string]any
		if json.Unmarshal(event, &ev) != nil {
			panic("the transport sent obor hook an event that does not parse: " + string(event))
		}
		*runs = append(*runs, ran{name, ev})
		return []byte(out), []byte(errOut), code, err
	}
}

func inProject(string) bool { return true }

// hook is the transport's answer to agy's event in (in a project), as JSON (nil for no output), and the stderr it
// wrote.
func hook(t *testing.T, in string, run kind.Runner) (map[string]any, string) {
	t.Helper()
	var stderr bytes.Buffer
	b := kind.Hook([]byte(in), "/p/.agents", run, inProject, &stderr)
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, stderr.String()
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("the answer is no JSON object: %q", b)
	}
	return got, stderr.String()
}

func obj(s string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		panic(err)
	}
	return m
}

// common are the fields every agy event carries (agy-probes.md P3), and their Claude Code twins.
const common = `"conversationId": "c1", "transcriptPath": "/b/c1/transcript_full.jsonl", "cwd": "/p/wt/L-01"`

func claude(event string, extra map[string]any) map[string]any {
	m := map[string]any{"hook_event_name": event, "session_id": "c1", "transcript_path": "/b/c1/transcript_full.jsonl",
		"cwd": "/p/wt/L-01", "agent_kind": "agy"}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// Each of agy's events in, as the Claude Code event obor hook <name> reads, and obor hook's answer out as agy's:
// session-start's lines and user-prompt-submit's context injected as a system message, a deny with obor's line, an
// allow as no output (never ask or allow: agy's own check still decides, with its grants in force), stop's block as a
// continue, stop-failure's nothing as no opinion; the conversation id is the session id, the transcript path and cwd
// pass through, agent_kind names agy. A PreInvocation closes its conversation's open wait with obor hook wait before
// the event's own hook runs.
func TestHookMapping(t *testing.T) {
	inject := func(text string) map[string]any {
		return map[string]any{"injectSteps": []any{map[string]any{"systemMessage": map[string]any{"systemMessage": text}}}}
	}
	turnWait := map[string]any{"cwd": "/p/wt/L-01", "session_id": "c1", "event": "turn"}
	for _, c := range []struct {
		name, in      string
		out, errOut   string
		code          int
		hook          string
		event, answer map[string]any
	}{
		{"session start", `{"hookEventName": "SessionStart", ` + common + `, "lastUserInput": "hi"}`,
			"obor: role worker, lane L-01\nRead the role text.\n", "", 0,
			"session-start", claude("SessionStart", nil), inject("obor: role worker, lane L-01\nRead the role text.")},
		{"session start, no lines", `{"hookEventName": "SessionStart", ` + common + `}`, "", "", 0,
			"session-start", claude("SessionStart", nil), map[string]any{}},
		{"a command, allowed", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"CommandLine": "go test ./...", "WaitMsBeforeAsync": 5000}}}`,
			"", "", 0,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "go test ./..."}}),
			nil},
		{"a command in another dir, denied", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"CommandLine": "git commit -m x", "Cwd": "/p/it's"}}}`,
			"", "obor: git writes are denied in a lane\n", 2,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": `cd '/p/it'\''s' && git commit -m x`}}),
			map[string]any{"decision": "deny", "reason": "obor: git writes are denied in a lane"}},
		{"a daemon command", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"CommandLine": "npm run dev", "IsDaemon": true}}}`,
			"", "", 0,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "npm run dev", "run_in_background": true}}),
			nil},
		{"a command line missing, in another dir", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"Cwd": "/p/wt/L-01"}}}`,
			"", "", 0,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": ""}}),
			nil},
		{"a command line empty, in another dir", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"CommandLine": "", "Cwd": "/p/wt/L-01"}}}`,
			"", "", 0,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": ""}}),
			nil},
		{"a write", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "write_file", "args": {"Path": "/p/wt/L-01/a.go", "Content": "x"}}}`,
			"", "", 0,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": "/p/wt/L-01/a.go"}}),
			nil},
		{"a read, denied", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "read_file", "args": {"Path": "a.json"}}}`,
			"", "obor: a plugin's settings file\n", 2,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Read", "tool_input": map[string]any{"file_path": "/p/wt/L-01/a.json"}}),
			map[string]any{"decision": "deny", "reason": "obor: a plugin's settings file"}},
		{"an MCP tool call, allowed", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "call_mcp_tool", "args": {"Arguments": {"text": "hi"}, "ServerName": "obor", "ToolName": "job_next"}}}`,
			"", "", 0,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "mcp", "tool_input": map[string]any{"mcp_server": "obor"}}),
			nil},
		{"a resource listing, denied", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "list_resources", "args": {"ServerName": "probe-b"}}}`,
			"", "obor: MCP server probe-b — obor lanes use the project's MCP servers only (.agents/mcp_config.json; owner 11-22)\n", 2,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "mcp", "tool_input": map[string]any{"mcp_server": "probe-b"}}),
			map[string]any{"decision": "deny", "reason": "obor: MCP server probe-b — obor lanes use the project's MCP servers only (.agents/mcp_config.json; owner 11-22)"}},
		{"an edit, relative path", `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "edit_file", "args": {"Path": "docs/design.md", "Target": "a", "Replacement": "b"}}}`,
			"", "obor: docs/design.md is protected\n", 2,
			"pre-tool-use", claude("PreToolUse", map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "/p/wt/L-01/docs/design.md"}}),
			map[string]any{"decision": "deny", "reason": "obor: docs/design.md is protected"}},
		{"a turn's first model call", `{"hookEventName": "PreInvocation", ` + common + `, "invocationNum": 0, "lastUserInput": "[obor job T-1/1/work] go"}`,
			`{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"lead lines: L-01 is done"}}`, "", 0,
			"user-prompt-submit", claude("UserPromptSubmit", map[string]any{"prompt": "[obor job T-1/1/work] go"}), inject("lead lines: L-01 is done")},
		{"a turn's first model call, no context", `{"hookEventName": "PreInvocation", ` + common + `, "invocationNum": 0, "lastUserInput": "x"}`,
			"", "", 0,
			"user-prompt-submit", claude("UserPromptSubmit", map[string]any{"prompt": "x"}), map[string]any{}},
		{"a stop, blocked", `{"hookEventName": "Stop", ` + common + `, "terminationReason": "NO_TOOL_CALL", "executionNum": 0, "fullyIdle": true}`,
			`{"decision":"block","reason":"call task_done first"}`, "", 0,
			"stop", claude("Stop", map[string]any{"stop_hook_active": false, "background_tasks": []any{}}),
			map[string]any{"decision": "continue", "reason": "call task_done first"}},
		{"a stop in a stop loop, a background run", `{"hookEventName": "Stop", ` + common + `, "terminationReason": "NO_TOOL_CALL", "executionNum": 1, "fullyIdle": false}`,
			"", "", 0,
			"stop", claude("Stop", map[string]any{"stop_hook_active": true, "background_tasks": []any{map[string]any{"status": "running"}}}),
			map[string]any{}},
		{"a stop on an error", `{"hookEventName": "Stop", ` + common + `, "terminationReason": "ERROR", "error": "RESOURCE_EXHAUSTED: quota"}`,
			"", "", 0,
			"stop-failure", claude("StopFailure", map[string]any{"error": "RESOURCE_EXHAUSTED: quota"}), map[string]any{}},
	} {
		var runs []ran
		got, _ := hook(t, c.in, fake(&runs, c.out, c.errOut, c.code, nil))
		var want []ran
		if strings.Contains(c.in, `"hookEventName": "PreInvocation"`) {
			want = append(want, ran{"wait", turnWait})
		}
		want = append(want, ran{c.hook, c.event})
		if !reflect.DeepEqual(runs, want) {
			t.Errorf("%s: obor hook ran %+v, want %+v", c.name, runs, want)
		}
		if !reflect.DeepEqual(got, c.answer) {
			t.Errorf("%s: the answer = %v, want %v", c.name, got, c.answer)
		}
	}
}

// A subagent's events (rootConversationId set and not its conversationId) against its agent's (rootConversationId
// its own id): the agent's lifecycle runs obor hook as before (its PreInvocation also closes its wait), a child's
// SessionStart, PreInvocation and Stop (an error's too) are no opinion with obor not run, so a child never records a
// session, ends a turn or replaces the agent's inbox; a child's PreToolUse goes to the guard as the agent's tool call,
// session_id the root's id; a PostToolUse of a tool other than ask_question runs nothing for either.
func TestHookChildEvents(t *testing.T) {
	const root = `"conversationId": "c1", "rootConversationId": "c1", "transcriptPath": "/b/c1/t.jsonl", "cwd": "/p/wt/L-01"`
	const child = `"conversationId": "k1", "rootConversationId": "c1", "transcriptPath": "/b/k1/t.jsonl", "cwd": "/p/wt/L-01"`
	const tool = `, "toolCall": {"name": "run_command", "args": {"CommandLine": "ls"}}`
	for _, c := range []struct {
		name, in, hook, session string // hook "": obor not run, no opinion
		wait                    bool   // the agent's PreInvocation closes its wait first
	}{
		{"agent SessionStart", `{"hookEventName": "SessionStart", ` + root + `}`, "session-start", "c1", false},
		{"child SessionStart", `{"hookEventName": "SessionStart", ` + child + `}`, "", "", false},
		{"agent PreInvocation", `{"hookEventName": "PreInvocation", ` + root + `, "invocationNum": 0, "lastUserInput": "x"}`, "user-prompt-submit", "c1", true},
		{"child PreInvocation", `{"hookEventName": "PreInvocation", ` + child + `, "invocationNum": 0, "lastUserInput": "x"}`, "", "", false},
		{"agent Stop", `{"hookEventName": "Stop", ` + root + `, "terminationReason": "NO_TOOL_CALL"}`, "stop", "c1", false},
		{"child Stop", `{"hookEventName": "Stop", ` + child + `, "terminationReason": "NO_TOOL_CALL"}`, "", "", false},
		{"child Stop on an error", `{"hookEventName": "Stop", ` + child + `, "terminationReason": "ERROR", "error": "x"}`, "", "", false},
		{"agent PreToolUse", `{"hookEventName": "PreToolUse", ` + root + tool + `}`, "pre-tool-use", "c1", false},
		{"child PreToolUse", `{"hookEventName": "PreToolUse", ` + child + tool + `}`, "pre-tool-use", "c1", false},
		{"agent PostToolUse", `{"hookEventName": "PostToolUse", ` + root + tool + `}`, "", "", false},
		{"child PostToolUse", `{"hookEventName": "PostToolUse", ` + child + tool + `}`, "", "", false},
	} {
		var runs []ran
		got, _ := hook(t, c.in, fake(&runs, `{"decision":"block","reason":"r"}`, "obor: denied\n", 2, nil))
		if c.hook == "" {
			if len(runs) != 0 || !reflect.DeepEqual(got, map[string]any{}) {
				t.Errorf("%s: ran %+v, answered %v; want no run and no opinion", c.name, runs, got)
			}
			continue
		}
		if c.wait {
			if len(runs) == 0 || runs[0].name != "wait" || !reflect.DeepEqual(runs[0].event,
				map[string]any{"cwd": "/p/wt/L-01", "session_id": "c1", "event": "turn"}) {
				t.Errorf("%s: ran %+v, want obor hook wait turn first", c.name, runs)
				continue
			}
			runs = runs[1:]
		}
		if len(runs) != 1 || runs[0].name != c.hook || runs[0].event["session_id"] != c.session {
			t.Errorf("%s: ran %+v, want one run of %s with session_id %s", c.name, runs, c.hook, c.session)
		}
	}
}

// invoke_subagent whose event names its root conversation goes to the guard as a subagent call, the reason for a
// deny where the role's subagents switch is off in tool_input.why: the guard's allow is no output, its deny comes back.
// A child's own invoke_subagent (a grandchild) goes as the agent's, session_id the root's. Without rootConversationId
// it goes as unguarded with the reason naming the missing field, whatever the guard would say of a subagent call; a
// Workspace other than inherit goes as unguarded with the reason naming the value, whatever the switch says.
func TestHookInvokeSubagent(t *testing.T) {
	const off = "the role's subagents switch is off (agents.roles.<role>.subagents): this agent starts no agy subagent"
	const unbound = "agy's hook event names no root conversation (rootConversationId), so obor cannot tell a subagent's session from the agent's and a subagent would take over the agent's session and inbox; agy subagents follow the role's subagents switch on an agy whose hook events name it"
	const branch = "invoke_subagent with Workspace \"branch\" runs the subagent outside this agent's workspace, which obor cannot guard; omit Workspace or use \"inherit\""
	call := func(ids, args string) string {
		return `{"hookEventName": "PreToolUse", ` + ids + `, "cwd": "/p/wt/L-01", "toolCall": {"name": "invoke_subagent", "args": ` + args + `}}`
	}
	for _, c := range []struct {
		name, ids, args, tool, why, session string
		code                                int
		want                                map[string]any
	}{
		{"bound, switch on", `"conversationId": "c1", "rootConversationId": "c1"`, `{}`, "subagent", off, "c1", 0,
			nil},
		{"bound, switch off", `"conversationId": "c1", "rootConversationId": "c1"`, `{}`, "subagent", off, "c1", 2,
			map[string]any{"decision": "deny", "reason": "obor: " + off}},
		{"a child's, switch on", `"conversationId": "k1", "rootConversationId": "c1"`, `{}`, "subagent", off, "c1", 0,
			nil},
		{"unbound", `"conversationId": "c1"`, `{}`, "unguarded", unbound, "c1", 2,
			map[string]any{"decision": "deny", "reason": "obor: " + unbound}},
		{"bound, Workspace branch", `"conversationId": "c1", "rootConversationId": "c1"`, `{"Workspace": "branch"}`, "unguarded", branch, "c1", 2,
			map[string]any{"decision": "deny", "reason": "obor: " + branch}},
	} {
		var runs []ran
		errOut := ""
		if c.code == 2 {
			errOut = "obor: " + c.why + "\n"
		}
		got, _ := hook(t, call(c.ids, c.args), fake(&runs, "", errOut, c.code, nil))
		if len(runs) != 1 || runs[0].name != "pre-tool-use" {
			t.Fatalf("%s: ran %+v, want one run of pre-tool-use", c.name, runs)
		}
		ev := runs[0].event
		if ev["tool_name"] != c.tool || ev["session_id"] != c.session ||
			!reflect.DeepEqual(ev["tool_input"], map[string]any{"tool": "invoke_subagent", "why": c.why}) {
			t.Errorf("%s: the guard got %v, want tool_name %s, session_id %s, tool invoke_subagent, why %q", c.name, ev,
				c.tool, c.session, c.why)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: the answer = %v, want %v", c.name, got, c.want)
		}
	}
}

// Events obor has no hook for answer at once with obor not run: a PostToolUse of a tool other than ask_question and
// agy's PostInvocation; a later model call of a turn closes its conversation's open wait and nothing else.
func TestHookNoRun(t *testing.T) {
	for in, want := range map[string]map[string]any{
		`{"hookEventName": "PostToolUse", ` + common + `, "toolCall": {"name": "run_command"}}`: {},
		`{"hookEventName": "PostInvocation", ` + common + `}`:                                   {},
	} {
		var runs []ran
		got, _ := hook(t, in, fake(&runs, "", "", 0, nil))
		if len(runs) != 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ran %+v, answered %v; want no run and %v", in, runs, got, want)
		}
	}
	var runs []ran
	in := `{"hookEventName": "PreInvocation", ` + common + `, "invocationNum": 2}`
	got, _ := hook(t, in, fake(&runs, "", "", 0, nil))
	want := []ran{{"wait", map[string]any{"cwd": "/p/wt/L-01", "session_id": "c1", "event": "turn"}}}
	if !reflect.DeepEqual(runs, want) || !reflect.DeepEqual(got, map[string]any{}) {
		t.Errorf("a later model call of a turn: ran %+v, answered %v; want only wait turn and no opinion", runs, got)
	}
}

// The transport always answers: obor hook pre-tool-use not found, exiting non-zero but its denial, or slow is a deny
// naming what failed (its stderr's first line with it); any other hook failing is no opinion, said on stderr. A
// PreToolUse event that does not parse is a deny.
func TestHookFailures(t *testing.T) {
	tool := `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"CommandLine": "ls"}}}`
	stop := `{"hookEventName": "Stop", ` + common + `, "terminationReason": "NO_TOOL_CALL"}`
	for name, c := range map[string]struct {
		errOut string
		code   int
		err    error
		reason string
	}{
		"obor missing": {"", 0, errors.New(`exec: "/kit/dist/obor": no such file or directory`), `exec: "/kit/dist/obor": no such file or directory`},
		"non-zero":     {"panic: boom\ngoroutine 1\n", 1, nil, "exited 1: panic: boom"},
		"slow":         {"", -1, errors.New("no answer within 25s"), "no answer within 25s"},
	} {
		var runs []ran
		got, _ := hook(t, tool, fake(&runs, "", c.errOut, c.code, c.err))
		want := map[string]any{"decision": "deny",
			"reason": "obor: the hook transport denies the call: obor hook pre-tool-use " + c.reason}
		if len(runs) != 1 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: pre-tool-use ran %d times, answered %v; want %v", name, len(runs), got, want)
		}
		runs = nil
		got, stderr := hook(t, stop, fake(&runs, `{"decision":"block","reason":"x"}`, c.errOut, c.code, c.err))
		if len(runs) != 1 || !reflect.DeepEqual(got, map[string]any{}) ||
			!strings.Contains(stderr, "obor-kind-agy: obor hook stop: "+c.reason) {
			t.Errorf("%s: stop ran %d times, answered %v, stderr %q; want no opinion and the failure on stderr", name,
				len(runs), got, stderr)
		}
	}
	var runs []ran
	got, _ := hook(t, `{"hookEventName": "PreToolUse", "toolCall": `, fake(&runs, "", "", 0, nil))
	if len(runs) != 0 || got["decision"] != "deny" || !strings.HasPrefix(got["reason"].(string), "obor: cannot read agy's hook event: ") {
		t.Errorf("an event that does not parse: ran %d, answered %v; want a deny", len(runs), got)
	}
}

// Outside an obor project, or in a stopped one (inProject false), obor is not run: a PreToolUse (a workflow, a tool
// the table does not know, ask_question and an event that does not parse too) answers nothing (no output: agy's own
// check decides, with its grants in force), any other event no opinion.
func TestHookOutsideProject(t *testing.T) {
	var asked []string
	in := func(dir string) bool { asked = append(asked, dir); return false }
	for ev, want := range map[string]map[string]any{
		`{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_command", "args": {"CommandLine": "ls"}}}`: nil,
		`{"hookEventName": "SessionStart", ` + common + `}`:                                                                   {},
		`{"hookEventName": "Stop", ` + common + `}`:                                                                           {},
		`not json`: nil,
		`{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_workflow", "args": {"Script": "x"}}}`:                                                                                                             nil,
		`{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "browser_click"}}`:                                                                                                                                     nil,
		`{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "ask_question", "args": {"questions": [{"question": "Which colour do you prefer?", "options": ["Red", "Green", "Blue"], "is_multi_select": false}]}}}`: nil,
	} {
		var runs []ran
		var got map[string]any
		raw := kind.Hook([]byte(ev), "/p/.agents", fake(&runs, "", "", 2, nil), in, &bytes.Buffer{})
		if len(bytes.TrimSpace(raw)) > 0 {
			_ = json.Unmarshal(raw, &got)
		}
		if len(runs) != 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ran %d, answered %v; want no run and %v", ev, len(runs), got, want)
		}
	}
	slices.Sort(asked)
	if want := []string{"/p/.agents", "/p/wt/L-01", "/p/wt/L-01", "/p/wt/L-01", "/p/wt/L-01", "/p/wt/L-01", "/p/wt/L-01"}; !slices.Equal(asked, want) {
		t.Errorf("the project rule asked of %q, want %q: the event's cwd, the hook's dir for the event with none", asked, want)
	}
}

// The probe's captured events (docs/research/dialog-waits-by-hook.md P3, testdata/waits) mapped to obor hook wait's
// input: ask_question's PreToolUse starts a question wait (the questions as text), its PostToolUse ends that id (after
// Skip too), and every PreInvocation closes the conversation's open wait with a turn event; run_command's tool events
// map to no wait.
func TestHookWaitFromProbeEvents(t *testing.T) {
	files := []string{"agy-a-events.jsonl", "agy-b-events.jsonl", "agy-a-ask-events.jsonl", "agy-a-default-events.jsonl",
		"agy-c-events.jsonl"}
	for _, file := range files {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "waits", file))
		if err != nil {
			t.Fatal(err)
		}
		startID := ""
		events := 0
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			events++
			var p struct {
				Event         string `json:"hookEventName"`
				Cwd           string `json:"cwd"`
				Conversation  string `json:"conversationId"`
				InvocationNum int    `json:"invocationNum"`
				ToolCall      struct {
					ID   string `json:"id"`
					Name string `json:"name"`
					Args struct {
						Questions []struct {
							Question string `json:"question"`
						} `json:"questions"`
					} `json:"args"`
				} `json:"toolCall"`
			}
			if err := json.Unmarshal([]byte(line), &p); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			var runs []ran
			raw := kind.Hook([]byte(line), "/p/.agents", fake(&runs, "", "", 0, nil), inProject, &bytes.Buffer{})
			var waits []ran
			for _, r := range runs {
				if r.name == "wait" {
					waits = append(waits, r)
				}
			}
			base := map[string]any{"cwd": p.Cwd, "session_id": p.Conversation}
			switch {
			case p.Event == "PreToolUse" && p.ToolCall.Name == "ask_question":
				text := ""
				for _, q := range p.ToolCall.Args.Questions {
					if text != "" {
						text += "; "
					}
					text += q.Question
				}
				want := map[string]any{"cwd": p.Cwd, "session_id": p.Conversation, "event": "start", "id": p.ToolCall.ID,
					"type": "question", "text": text}
				if len(waits) != 1 || !reflect.DeepEqual(waits[0].event, want) || len(raw) != 0 {
					t.Errorf("%s PreToolUse ask_question: waits %+v, answer %q; want start %v and no output", file, waits, raw, want)
				}
				if p.ToolCall.ID == "" || text == "" {
					t.Fatalf("precondition: %s's ask_question carries its id and question: %s", file, line)
				}
				startID = p.ToolCall.ID
			case p.Event == "PostToolUse" && p.ToolCall.Name == "ask_question":
				if startID == "" {
					t.Fatalf("precondition: %s's PostToolUse ask_question follows a start", file)
				}
				want := map[string]any{"cwd": p.Cwd, "session_id": p.Conversation, "event": "end", "id": startID}
				if len(waits) != 1 || !reflect.DeepEqual(waits[0].event, want) {
					t.Errorf("%s PostToolUse ask_question: waits %+v; want end %v", file, waits, want)
				}
			case p.Event == "PreInvocation":
				want := map[string]any{"cwd": p.Cwd, "session_id": p.Conversation, "event": "turn"}
				if len(waits) != 1 || !reflect.DeepEqual(waits[0].event, want) {
					t.Errorf("%s PreInvocation %d: waits %+v; want turn %v", file, p.InvocationNum, waits, want)
				}
				hasPrompt := false
				for _, r := range runs {
					if r.name == "user-prompt-submit" {
						hasPrompt = true
					}
				}
				if hasPrompt != (p.InvocationNum == 0) {
					t.Errorf("%s PreInvocation %d: ran %+v; want user-prompt-submit only at invocation 0", file, p.InvocationNum, runs)
				}
			case len(waits) != 0:
				t.Errorf("%s %s %s: waits %+v; want no wait for this event (base %v)", file, p.Event, p.ToolCall.Name, waits, base)
			}
		}
		if events == 0 {
			t.Fatalf("precondition: %s has captured events", file)
		}
	}
}

// HooksEntry is obor's named hook as the probes' fixture spells one: SessionStart, PreInvocation and Stop flat, each
// running obor kind agy hook with agy's 30 s timeout; PreToolUse one group, its matcher * (every tool, agy-probes.md
// P13), and PostToolUse one group matching ask_question.
func TestHooksEntry(t *testing.T) {
	h := map[string]any{"type": "command", "command": "obor kind agy hook", "timeout": 30}
	want := map[string]any{"SessionStart": []any{h}, "PreInvocation": []any{h}, "Stop": []any{h},
		"PreToolUse":  []any{map[string]any{"matcher": "*", "hooks": []any{h}}},
		"PostToolUse": []any{map[string]any{"matcher": "ask_question", "hooks": []any{h}}}}
	b, _ := json.Marshal(kind.HooksEntry())
	if got := obj(string(b)); !reflect.DeepEqual(got, obj(mustJSON(want))) {
		t.Errorf("HooksEntry = %v, want %v", got, want)
	}
	if kind.HookTimeout.Seconds() >= kind.HookTimeoutSeconds {
		t.Errorf("HookTimeout %s is not under agy's %ds: agy would kill the transport before it answers", kind.HookTimeout, kind.HookTimeoutSeconds)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// obor-kit's committed .agents/hooks.json holds obor's named hook as HooksEntry writes it: its PreToolUse one
// match-all group, not a list of tools, and its PostToolUse one group matching ask_question.
func TestCommittedHooksFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", kind.HooksFile))
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatalf("%s: %v", kind.HooksFile, err)
	}
	if file["obor"] == nil {
		t.Fatalf("precondition: %s has obor's named hook: %s", kind.HooksFile, b)
	}
	if want := obj(mustJSON(kind.HooksEntry())); !reflect.DeepEqual(file["obor"], want) {
		t.Errorf("%s's obor = %v, want HooksEntry %v", kind.HooksFile, file["obor"], want)
	}
	groups, _ := file["obor"].(map[string]any)["PreToolUse"].([]any)
	if len(groups) != 1 || groups[0].(map[string]any)["matcher"] != "*" {
		t.Errorf("%s's PreToolUse = %v, want one group matching every tool", kind.HooksFile, groups)
	}
	posts, _ := file["obor"].(map[string]any)["PostToolUse"].([]any)
	if len(posts) != 1 || posts[0].(map[string]any)["matcher"] != "ask_question" {
		t.Errorf("%s's PostToolUse = %v, want one group matching ask_question", kind.HooksFile, posts)
	}
}

// Every PreToolUse in a project goes by the transport's table: with the guard answering deny (exit 2), run_command,
// write_file, edit_file, read_file and the three MCP tools get its deny back; ask_question reports a wait start and
// answers nothing; the bookkeeping tools (the agent's plan, tasks, timers, messages to its subagents, the end of a
// workflow, the definition and list of subagents, a web search) are no opinion with no output at all (agy runs them
// with no prompt), obor not run; run_workflow and swarm (a workflow script), invoke_subagent whose event names no root
// conversation (a subagent whose session cannot be told from the agent's) and a tool the table does not know (or no
// name, or no toolCall at all) run it as unguarded, the tool's name and the transport's reason in tool_input, and the
// guard's deny comes back. With the guard answering allow (exit 0), every row answers nothing (no output: agy's own
// check decides, with its grants in force); a quietTool row runs nothing either way.
func TestHookToolTable(t *testing.T) {
	const workflow = "obor cannot guard a workflow script; run commands with run_command"
	const subagent = "agy's hook event names no root conversation (rootConversationId), so obor cannot tell a subagent's session from the agent's and a subagent would take over the agent's session and inbox; agy subagents follow the role's subagents switch on an agy whose hook events name it"
	guarded := map[string]any{"decision": "deny", "reason": "obor: denied by the guard"}
	var quiet map[string]any // no output: not even {}, which agy reads as a deny
	unknown := func(name string) string { return "obor has no rule for agy tool " + name + ": update obor" }
	for _, c := range []struct {
		tool, why string // why: an unguarded tool's reason ("": a tool the guard checks or one that only reads)
		runs      int
		want      map[string]any
	}{
		{"run_command", "", 1, guarded}, {"write_file", "", 1, guarded}, {"edit_file", "", 1, guarded},
		{"call_mcp_tool", "", 1, guarded}, {"list_resources", "", 1, guarded}, {"read_resource", "", 1, guarded},
		{"read_file", "", 1, guarded}, {"search_web", "", 0, quiet},
		{"ask_question", "", 1, quiet}, {"manage_task", "", 0, quiet}, {"manage_subagents", "", 0, quiet},
		{"define_subagent", "", 0, quiet}, {"update_steps", "", 0, quiet},
		{"schedule", "", 0, quiet}, {"send_message", "", 0, quiet}, {"finish", "", 0, quiet},
		{"invoke_subagent", subagent, 1, guarded},
		{"run_workflow", workflow, 1, guarded},
		{"swarm", workflow, 1, guarded},
		{"browser_click", unknown("browser_click"), 1, guarded},
		{"Run_Command", unknown("Run_Command"), 1, guarded},
		{"", "obor has no rule for an agy tool call naming no tool: update obor", 1, guarded},
	} {
		in := `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": ` + mustJSON(c.tool) +
			`, "args": {"CommandLine": "ls", "Path": "/p/wt/L-01/a", "Script": "import os", "ServerName": "probe-a"}}}`
		wantHook := "pre-tool-use"
		if c.tool == "ask_question" {
			wantHook = "wait"
		}
		// The guard denies (exit 2): its deny comes back; a quietTool row runs nothing.
		var runs []ran
		var stderr bytes.Buffer
		raw := kind.Hook([]byte(in), "/p/.agents", fake(&runs, "", "obor: denied by the guard\n", 2, nil), inProject, &stderr)
		var got map[string]any
		if len(raw) > 0 && json.Unmarshal(raw, &got) != nil {
			t.Fatalf("%q: the answer is no JSON object: %q", c.tool, raw)
		}
		if len(runs) != c.runs || (c.runs == 1 && runs[0].name != wantHook) {
			t.Fatalf("%q: obor hook ran %+v, want %d run(s) of %s", c.tool, runs, c.runs, wantHook)
		}
		if c.why != "" {
			if ev := runs[0].event; ev["tool_name"] != "unguarded" ||
				!reflect.DeepEqual(ev["tool_input"], map[string]any{"tool": c.tool, "why": c.why}) {
				t.Errorf("%q: the guard got %v, want tool_name unguarded with tool %q and why %q", c.tool, ev, c.tool, c.why)
			}
		} else if c.runs == 1 && runs[0].event["tool_name"] == "unguarded" {
			t.Errorf("%q: sent as unguarded, want the guard's own tool", c.tool)
		}
		if !reflect.DeepEqual(got, c.want) || (c.want == nil && len(raw) > 0) {
			want := fmt.Sprint(c.want)
			if c.want == nil {
				want = "no output"
			}
			t.Errorf("%q: the answer = %q, want %s", c.tool, raw, want)
		}
		// The guard allows (exit 0): every row answers nothing (no output: agy's own check decides).
		var allowed []ran
		raw = kind.Hook([]byte(in), "/p/.agents", fake(&allowed, "", "", 0, nil), inProject, &stderr)
		if len(allowed) != c.runs || (c.runs == 1 && allowed[0].name != wantHook) {
			t.Fatalf("%q allowed: obor hook ran %+v, want %d run(s) of %s", c.tool, allowed, c.runs, wantHook)
		}
		if len(raw) != 0 {
			t.Errorf("%q allowed by the guard: answer %q, want no output", c.tool, raw)
		}
	}
	// The guard's no opinion on an unguarded call (the owner's own session) comes back as no output, never ask or allow.
	var runs []ran
	in := `{"hookEventName": "PreToolUse", ` + common + `, "toolCall": {"name": "run_workflow"}}`
	if got, _ := hook(t, in, fake(&runs, "", "", 0, nil)); len(runs) != 1 || got != nil {
		t.Errorf("run_workflow, the guard allowing: ran %d, answered %v; want one run and no output", len(runs), got)
	}
	// No tool event at all (agy sends PreToolUse with no toolCall): unguarded, naming no tool.
	runs = nil
	if got, _ := hook(t, `{"hookEventName": "PreToolUse", `+common+`}`, fake(&runs, "", "obor: denied\n", 2, nil)); len(runs) != 1 ||
		runs[0].event["tool_name"] != "unguarded" || !reflect.DeepEqual(got, map[string]any{"decision": "deny", "reason": "obor: denied"}) {
		t.Errorf("a PreToolUse with no toolCall: ran %+v, answered %v; want one unguarded run and its deny", runs, got)
	}
}
