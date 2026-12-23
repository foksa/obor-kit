package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/kinds/claude/kind"
)

// waitCaptures is the P1 and P6 probes' captured event logs (docs/research/dialog-waits-by-hook.md).
var waitCaptures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "waits")

// waitLine is one line of a probe's log: a hook event's name and its stdin, or a sample's status, frame or key.
type waitLine struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// TestWaitEventFromCaptures maps every hook event of the P1 and P6 captures to obor hook wait's input: a question's
// PermissionRequest starts a question with its questions as text, a bash PermissionRequest starts a permission with
// its tool and command, marked a subagent's when it carries an agent_id, PostToolUse on AskUserQuestion and Interrupt
// end the wait (no id: PermissionRequest carries none), Stop and SessionStart are turn events, and PreToolUse,
// Notification and a bash PostToolUse are no wait.
func TestWaitEventFromCaptures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(waitCaptures, "claude-*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("precondition: %d capture logs in %s (%v)", len(files), waitCaptures, err)
	}
	seen := map[string]int{}
	check := func(t *testing.T, input json.RawMessage, ev, tool string) {
		t.Helper()
		var raw struct {
			Cwd       string `json:"cwd"`
			SessionID string `json:"session_id"`
			AgentID   string `json:"agent_id"`
			ToolInput struct {
				Command string `json:"command"`
			} `json:"tool_input"`
		}
		if err := json.Unmarshal(input, &raw); err != nil || raw.SessionID == "" || raw.Cwd == "" {
			t.Fatalf("precondition: %s capture lacks cwd or session_id: %s", ev, input)
		}
		got, ok := kind.WaitEvent(input)
		switch ev {
		case "PermissionRequest":
			if !ok || got.Event != "start" || got.ID != "" || got.Cwd != raw.Cwd || got.SessionID != raw.SessionID {
				t.Fatalf("%s %s: %+v, %v; want a start of %s's session with no id", ev, tool, got, ok, raw.SessionID)
			}
			if got.Subagent != (raw.AgentID != "") {
				t.Errorf("%s %s of agent_id %q: subagent %v", ev, tool, raw.AgentID, got.Subagent)
			}
			if got.Subagent {
				seen["subagent start"]++
			}
			switch tool {
			case "AskUserQuestion":
				if got.Type != "question" || got.Text != "Which colour do you prefer?" {
					t.Errorf("%s %s: type %q text %q, want question and its questions", ev, tool, got.Type, got.Text)
				}
				seen["question start"]++
			case "Bash":
				if got.Type != "permission" || raw.ToolInput.Command == "" || got.Text != "Bash: "+raw.ToolInput.Command {
					t.Errorf("%s %s: type %q text %q, want permission with tool and command", ev, tool, got.Type, got.Text)
				}
				seen["permission start"]++
			default:
				t.Errorf("%s with unexpected tool %q", ev, tool)
			}
		case "PostToolUse":
			if tool != "AskUserQuestion" {
				if ok || got != (kind.WaitInput{}) {
					t.Errorf("%s %s: %+v, %v; want no wait", ev, tool, got, ok)
				}
				seen["ignored post-tool-use"]++
				return
			}
			if !ok || got.Event != "end" || got.ID != "" || got.Type != "" || got.Text != "" || got.SessionID != raw.SessionID {
				t.Errorf("%s %s: %+v, %v; want an end of %s's session with no id, type or text", ev, tool, got, ok, raw.SessionID)
			}
			seen["question end"]++
		case "Interrupt":
			if !ok || got.Event != "end" || got.ID != "" || got.Type != "" || got.Text != "" || got.SessionID != raw.SessionID {
				t.Errorf("%s: %+v, %v; want an end of %s's session with no id, type or text", ev, got, ok, raw.SessionID)
			}
			seen["interrupt end"]++
		case "Stop", "SessionStart":
			if !ok || got.Event != "turn" || got.ID != "" || got.Type != "" || got.Text != "" || got.SessionID != raw.SessionID {
				t.Errorf("%s: %+v, %v; want a turn of %s's session", ev, got, ok, raw.SessionID)
			}
			seen["turn"]++
		case "PreToolUse", "Notification":
			if ok || got != (kind.WaitInput{}) {
				t.Errorf("%s: %+v, %v; want no wait", ev, got, ok)
			}
			seen["ignored "+ev]++
		}
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var l waitLine
			if json.Unmarshal([]byte(line), &l) != nil || l.Event == "" || len(l.Data) == 0 {
				continue
			}
			var ev struct {
				HookEventName string `json:"hook_event_name"`
				ToolName      string `json:"tool_name"`
			}
			if json.Unmarshal(l.Data, &ev) != nil || ev.HookEventName == "" {
				continue // a status, frame or key sample
			}
			t.Run(filepath.Base(file)+"/"+ev.HookEventName+"/"+ev.ToolName, func(t *testing.T) { check(t, l.Data, ev.HookEventName, ev.ToolName) })
		}
	}
	for _, name := range []string{"question start", "permission start", "subagent start", "question end", "interrupt end", "turn", "ignored PreToolUse", "ignored Notification", "ignored post-tool-use"} {
		if seen[name] == 0 {
			t.Errorf("precondition: no captured %s", name)
		}
	}
}

// A PermissionRequest's text: a question with several questions joins their text; a permission names its tool and
// command, else whichever there is; an unreadable or unknown event is no wait.
func TestWaitEventTexts(t *testing.T) {
	for _, c := range []struct {
		name, input string
		want        kind.WaitInput
		ok          bool
	}{
		{"several questions", `{"hook_event_name":"PermissionRequest","cwd":"/p","session_id":"s","tool_name":"AskUserQuestion",` +
			`"tool_input":{"questions":[{"question":"Which colour?"},{"question":"Which shape?"}]}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", Type: "question", Text: "Which colour?; Which shape?"}, true},
		{"a command with no description", `{"hook_event_name":"PermissionRequest","cwd":"/p","session_id":"s","tool_name":"Bash",` +
			`"tool_input":{"command":"ls -la"}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", Type: "permission", Text: "Bash: ls -la"}, true},
		{"a subagent's, its session the parent's", `{"hook_event_name":"PermissionRequest","cwd":"/p","session_id":"s",` +
			`"agent_id":"a6fd","agent_type":"general-purpose","tool_name":"Bash","tool_input":{"command":"touch a"}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", Type: "permission", Text: "Bash: touch a", Subagent: true}, true},
		{"a subagent's PostToolUse", `{"hook_event_name":"PostToolUse","cwd":"/p","session_id":"s","agent_id":"a6fd",` +
			`"tool_name":"Bash","tool_input":{"command":"touch a"}}`, kind.WaitInput{}, false},
		{"a tool with no command", `{"hook_event_name":"PermissionRequest","cwd":"/p","session_id":"s","tool_name":"Edit",` +
			`"tool_input":{"file_path":"a.go"}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", Type: "permission", Text: "Edit"}, true},
		{"plan approval's PermissionRequest", `{"hook_event_name":"PermissionRequest","cwd":"/p","session_id":"s",` +
			`"tool_name":"ExitPlanMode","tool_input":{"plan":"1. Do it.","planFilePath":"/p/plan.md"}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", Type: "permission", Text: "ExitPlanMode"}, true},
		{"plan approval's PostToolUse", `{"hook_event_name":"PostToolUse","cwd":"/p","session_id":"s",` +
			`"tool_name":"ExitPlanMode","tool_use_id":"toolu_1","tool_input":{}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "end"}, true},
		{"an MCP Elicitation", `{"hook_event_name":"Elicitation","cwd":"/p","session_id":"s","mcp_server_name":"probe",` +
			`"message":"Which colour do you prefer?","mode":"form","requested_schema":{"type":"object"}}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", Type: "question", Text: "Which colour do you prefer?"}, true},
		{"an MCP Elicitation with an id", `{"hook_event_name":"Elicitation","cwd":"/p","session_id":"s",` +
			`"message":"Sign in","mode":"url","elicitation_id":"e-1"}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "start", ID: "e-1", Type: "question", Text: "Sign in"}, true},
		{"its ElicitationResult", `{"hook_event_name":"ElicitationResult","cwd":"/p","session_id":"s",` +
			`"mcp_server_name":"probe","mode":"form","action":"cancel"}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "end"}, true},
		{"ElicitationResult with an id", `{"hook_event_name":"ElicitationResult","cwd":"/p","session_id":"s",` +
			`"elicitation_id":"e-1","action":"accept"}`,
			kind.WaitInput{Cwd: "/p", SessionID: "s", Event: "end", ID: "e-1"}, true},
		{"an unknown event", `{"hook_event_name":"Notification","cwd":"/p","session_id":"s"}`, kind.WaitInput{}, false},
		{"not JSON", `{`, kind.WaitInput{}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := kind.WaitEvent([]byte(c.input))
			if ok != c.ok || got != c.want {
				t.Errorf("WaitEvent = %+v, %v; want %+v, %v", got, ok, c.want, c.ok)
			}
		})
	}
}
