package kind

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// obor's guard on Codex's tool calls: `obor kind codex hook guard` hands each PreToolUse to Guard, which rewrites it as
// the events `obor hook pre-tool-use` reads, by the table below, and answers a deny as Codex reads one. No obor rule
// lives here: the table holds Codex's facts (docs/research/codex-guard-by-hook.md), and the guard decides.
//
//	Bash                       → Bash (tool_input.command; a cd before it when it runs outside the session's directory)
//	apply_patch                → one Write per path its patch text names, against the event's cwd
//	view_image                 → Read (path)
//	mcp__<server>__<tool>, read_mcp_resource
//	                           → mcp (the server and its config file, ConfigFile), but for a server the project's
//	                             ConfigFile declares: a lane's start loads those alone and obor's (serversOff), so its
//	                             call is no opinion
//	collaborationspawn_agent   → subagent (its task text is encrypted: no rule reads it)
//	passTools, clock*          → no opinion, the guard not run
//	any other                  → unguarded, naming the tool
//
// write_stdin runs no hook: ttyKey (start.go) keeps every start from opening a shell that takes typed text. Codex's
// `exec` (code mode) and the `wait` for its script run none either: each call the script makes runs its own.

// guardTimeoutSeconds is the guard group's timeout; GuardTimeout bounds one run of the guard under it, so a slow guard
// is a deny that says so and not Codex's own line.
const (
	guardTimeoutSeconds = 30
	GuardTimeout        = 25 * time.Second
)

// passTools are the tools that are no opinion: the agent's questions, web search, lists, and messages to its own
// subagents. Codex names a tool of a namespace by the two with nothing between them (collaboration + send_message);
// followup_task, send_message, interrupt_agent and list_agent_models are named by that rule, not from a capture.
var passTools = map[string]bool{
	asyncTool: true, blockingTool: true,
	"webrun":                            true,
	"list_mcp_resources":                true,
	"list_mcp_resource_templates":       true,
	"list_available_plugins_to_install": true,
	"collaborationwait_agent":           true,
	"collaborationlist_agents":          true,
	"collaborationlist_agent_models":    true,
	"collaborationfollowup_task":        true,
	"collaborationsend_message":         true,
	"collaborationinterrupt_agent":      true,
}

// The tools the table maps, and the prefixes of the two families.
const (
	shellTool    = "Bash"
	patchTool    = "apply_patch"
	imageTool    = "view_image"
	spawnTool    = "collaborationspawn_agent"
	resourceTool = "read_mcp_resource"
	clockPrefix  = "clock"
	mcpPrefix    = "mcp__"
)

// subagentOff is the reason a spawn's deny gives where the role's subagents switch is off.
const subagentOff = "the role's subagents switch is off (agents.roles.<role>.subagents): this agent starts no Codex subagent"

// GuardRunner runs obor hook pre-tool-use with event on stdin: its stderr and its exit code; err when it did not start
// or did not answer within GuardTimeout.
type GuardRunner func(event []byte) (stderr []byte, code int, err error)

// toolCall is the part of Codex's PreToolUse event the guard reads.
type toolCall struct {
	Cwd       string `json:"cwd"` // the directory the command or patch runs in
	SessionID string `json:"session_id"`
	Tool      string `json:"tool_name"`
	Input     struct {
		Command string `json:"command"` // a shell command, or apply_patch's patch text
		Path    string `json:"path"`
		Server  string `json:"server"`
	} `json:"tool_input"`
}

// Guard is the answer to Codex's PreToolUse event in: nothing allows the call, a deny is Codex's JSON with obor's reason.
// dir is the hook's own directory, which is the session's whatever directory the call names: the guard reads the role and
// the project there, so a call that runs elsewhere is checked as this agent's. Outside a running obor project nothing is
// guarded. In one, an event that does not parse and a run of the guard that fails are denies: obor cannot guard what it
// cannot read.
func Guard(in []byte, dir string, run GuardRunner, inProject func(string) bool) []byte {
	var call toolCall
	err := json.Unmarshal(in, &call)
	session := dir
	if !inProject(session) {
		if session = call.Cwd; !inProject(session) {
			return nil
		}
	}
	if err != nil {
		return denyCall("obor: cannot read Codex's hook event: " + err.Error())
	}
	if call.Cwd == "" {
		call.Cwd = session
	}
	for _, e := range guardEvents(call, session) {
		event, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": call.SessionID,
			"cwd": session, "tool_name": e.tool, "tool_input": e.input})
		stderr, code, err := run(event)
		said := strings.TrimSpace(string(stderr))
		switch {
		case err != nil:
			return denyCall("obor: the hook transport denies the call: obor hook pre-tool-use: " + err.Error())
		case code == 2 && said != "":
			return denyCall(said)
		case code != 0:
			return denyCall(strings.TrimSpace(fmt.Sprintf("obor: the hook transport denies the call: obor hook pre-tool-use exited %d %s",
				code, said)))
		}
	}
	return nil
}

// guardEvent is one event of the guard's: its tool_name and tool_input.
type guardEvent struct {
	tool  string
	input map[string]any
}

// guardEvents are the events the guard decides call by, all of which must allow it (none: no opinion); session is the
// directory the agent runs in.
func guardEvents(call toolCall, session string) []guardEvent {
	one := func(tool string, input map[string]any) []guardEvent { return []guardEvent{{tool, input}} }
	switch tool := call.Tool; {
	case tool == shellTool:
		command := call.Input.Command
		if strings.TrimSpace(command) != "" && call.Cwd != session { // an empty one stays empty: the guard denies it
			command = "cd " + shellQuote(call.Cwd) + " && " + command
		}
		return one("Bash", map[string]any{"command": command})
	case tool == patchTool:
		var out []guardEvent
		for _, p := range patchPaths(call.Input.Command) {
			out = append(out, guardEvent{"Write", map[string]any{"file_path": against(call.Cwd, p)}})
		}
		if len(out) == 0 { // the guard denies a write that names no file
			return one("Write", map[string]any{"file_path": ""})
		}
		return out
	case tool == imageTool:
		return one("Read", map[string]any{"file_path": against(call.Cwd, call.Input.Path)})
	case tool == resourceTool:
		return mcpEvents(call.Input.Server, session)
	case strings.HasPrefix(tool, mcpPrefix):
		server, _, _ := strings.Cut(strings.TrimPrefix(tool, mcpPrefix), "__")
		return mcpEvents(server, session)
	case tool == spawnTool:
		return one("subagent", map[string]any{"tool": tool, "why": subagentOff})
	case passTools[tool], strings.HasPrefix(tool, clockPrefix):
		return nil
	case tool == "":
		return one("unguarded", map[string]any{"why": "obor has no rule for a Codex tool call naming no tool: update obor"})
	default:
		return one("unguarded", map[string]any{"tool": tool, "why": "obor has no rule for Codex tool " + tool + ": update obor"})
	}
}

// mcpEvents is the event of a call to server's tools or resources; none for a server the ConfigFile of dir declares.
func mcpEvents(server, dir string) []guardEvent {
	_, declared, _ := projectKeys(dir)
	for name := range declared {
		if server != "" && toolWord(name) == toolWord(server) {
			return nil
		}
	}
	return []guardEvent{{"mcp", map[string]any{"mcp_server": server, "mcp_file": ConfigFile}}}
}

// notToolWord is every character that may differ between a server's name in the config and in a tool's name.
var notToolWord = regexp.MustCompile(`[^A-Za-z0-9]`)

// toolWord is a server's name as the two spellings compare.
func toolWord(name string) string { return notToolWord.ReplaceAllString(name, "_") }

// patchHeaders open the lines of a patch text that name a file.
var patchHeaders = []string{"*** Add File: ", "*** Update File: ", "*** Delete File: ", "*** Move to: "}

// patchPaths are the paths patch names, in order. A line with blanks before its header counts: Codex trims it.
func patchPaths(patch string) []string {
	var out []string
	for _, line := range strings.Split(patch, "\n") {
		line = strings.TrimSpace(line)
		for _, h := range patchHeaders {
			if p, ok := strings.CutPrefix(line, h); ok {
				out = append(out, strings.TrimSpace(p))
			}
		}
	}
	return out
}

// against is path p as it reads in dir; "" stays "": the guard denies a write that names no file.
func against(dir, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(dir, p)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// denyCall is Codex's PreToolUse answer that refuses the call: the model reads reason.
func denyCall(reason string) []byte {
	return append(plainJSON(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse",
		"permissionDecision": "deny", "permissionDecisionReason": reason}}), '\n')
}
