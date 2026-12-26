package kind

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The hook transport (docs/agents/kind-protocol.md "Hook transport"): the project's committed HooksFile runs
// `obor kind agy hook` for each of agy's events, and that command runs this transport in process with the event on
// stdin. It rewrites agy's event as Claude Code's, runs `obor hook <name>` and rewrites the answer as agy's
// (docs/research/agent-kinds-advice.md §1.6). No obor rule lives here: the table below holds agy's facts (which tool
// the guard can check, which is a bookkeeping tool of agy's own, which obor cannot guard and why), and obor hook
// decides every call it does not pass: the guard, the session record, the context and the stop are obor hook's.
//
//	SessionStart                       → session-start; its context lines → injectSteps (a system message)
//	PreToolUse run_command             → pre-tool-use, Bash (args.CommandLine → command; args.Cwd → a cd before it,
//	                                     when there is a command; args.IsDaemon → run_in_background)
//	PreToolUse read_file               → pre-tool-use, Read (args.Path → file_path)
//	PreToolUse write_file / edit_file  → pre-tool-use, Write / Edit (args.Path → file_path)
//	                                     a call the guard denies → {"decision":"deny","reason":…}; one it allows → no output
//	PreToolUse call_mcp_tool / list_resources / read_resource
//	                                   → pre-tool-use, mcp (args.ServerName → mcp_server)
//	PreToolUse ask_question            → wait start (toolCall.id → id, questions → text); no output (agy runs it)
//	PostToolUse ask_question           → wait end (toolCall.id → id); no opinion
//	PreToolUse, another bookkeeping tool → no opinion (no output: agy runs it with no prompt), obor not run
//	PreToolUse, a tool obor cannot guard, or one with no row
//	                                   → pre-tool-use, unguarded (the tool's name → tool; the row's reason, or
//	                                     "obor has no rule for agy tool <X>: update obor" → why)
//	PreInvocation                      → wait turn (closes an open wait of the conversation); invocationNum 0 also
//	                                     user-prompt-submit (lastUserInput → prompt), its context → injectSteps
//	Stop                               → stop (executionNum > 0 → stop_hook_active; fullyIdle false → a running
//	                                     background task); a block → {"decision":"continue","reason":…}
//	Stop, terminationReason ERROR      → stop-failure (error → error)
//	PreToolUse invoke_subagent         → pre-tool-use, subagent (the tool's name → tool, subagentOff → why) when the
//	                                     event names its root conversation and Workspace is absent or inherit; without
//	                                     the root unguarded (subagentUnbound), with any other Workspace unguarded
//	                                     (subagentWorkspaceWhy naming the value)
//
// A subagent's conversation (invoke_subagent's, a workflow's agent()) fires these hooks in the agent's agy process,
// with the agent's workspace and environment; rootConversationId tells it apart: agy sets it to the conversation's own
// id in the agent's conversation and to the root's id in every child, a child's child too
// (docs/research/agy-child-session-binding.md). A child (rootConversationId set and not conversationId) never runs
// session-start, user-prompt-submit, stop or stop-failure: its SessionStart, PreInvocation and Stop are no opinion,
// obor not run (docs/agents/kind-protocol.md "Hook transport": a child is never recorded). Its PreToolUse goes by the
// table below as the agent's own tool call, session_id the root's id.
//
// agy denies a tool call whose hook answers {}, exits non-zero or takes its 30 s, and runs one whose hook prints
// nothing with exit 0 (docs/research/agy-probes.md P3, P14, P18, P19), so the transport always exits 0 and answers every
// PreToolUse but a deny with no output: a call the guard allows is left to agy's own check, with agy's grants in force,
// and a bookkeeping tool (or invoke_subagent, whose role switch the guard follows) runs with no confirmation. A run of
// obor hook pre-tool-use that fails (not found, a non-zero exit but its denial, no answer within HookTimeout) is a deny
// with the reason; any other hook failing is no opinion ({}). Outside an obor project, or in a stopped one (obor stop),
// no hook runs (project.InProject, cmd/obor): every PreToolUse answers nothing (agy's own check decides; ask_question
// included, with no wait recorded) and every other event no opinion ({}).

// HooksFile is the project file that runs obor's hooks for every agy session started in the project (or a worktree of
// it), relative to its root: agy's workspace hooks, loaded with no prompt in a trusted folder.
const HooksFile = ".agents/hooks.json"

// HookCommand is the command each of HooksEntry's handlers runs: the obor on the agent's PATH, which runs the
// transport in process (obor kind).
const HookCommand = "obor kind agy hook"

// HookTimeout bounds obor hook: agy kills a hook after the entry's timeout (HookTimeoutSeconds), and the transport
// must answer before that.
const HookTimeout = 25 * time.Second

// HookTimeoutSeconds is HooksEntry's timeout per handler, agy's default made explicit.
const HookTimeoutSeconds = 30

// MatchAll is HooksEntry's PreToolUse matcher: agy's matcher is a regular expression on the tool's name and `*`
// matches every tool (docs/research/agy-probes.md P13), so every tool call reaches the transport and its table.
const MatchAll = "*"

// MatchAskQuestion is HooksEntry's PostToolUse matcher: only the question tool's end reaches the transport, so every
// other tool call runs no hook after it ran.
const MatchAskQuestion = "ask_question"

// HooksEntry is obor's named hook in HooksFile (the key obor): every event obor maps, each running HookCommand;
// PreToolUse one group matching every tool and PostToolUse one group matching ask_question.
func HooksEntry() map[string]any {
	handler := func() []any {
		return []any{map[string]any{"type": "command", "command": HookCommand, "timeout": HookTimeoutSeconds}}
	}
	return map[string]any{"SessionStart": handler(), "PreInvocation": handler(), "Stop": handler(),
		"PreToolUse":  []any{map[string]any{"matcher": MatchAll, "hooks": handler()}},
		"PostToolUse": []any{map[string]any{"matcher": MatchAskQuestion, "hooks": handler()}}}
}

// toolRule is what the transport does with a PreToolUse of one of agy's tools in an obor project.
type toolRule int

const (
	unknownTool  toolRule = iota // no row: obor hook pre-tool-use decides it as unguarded, naming the tool
	guardTool                    // obor hook pre-tool-use decides (toClaude maps it)
	quietTool                    // a bookkeeping tool of the agent's own (or its question): no prompt (no output), obor not run
	denyTool                     // obor cannot guard what it runs: obor hook pre-tool-use decides it as unguarded
	subagentTool                 // starts a subagent: obor hook pre-tool-use decides it as a subagent call, or unguarded
)

// tools is the transport's table of agy's tools (19 rows: agy 1.5.17 offers the 17 of docs/research/agy-probes.md P13
// and update_steps, its own step checklist, and a workflow agent adds finish): the ones obor's guard checks (a command,
// a write, a file read, an MCP call) go to the guard; the bookkeeping tools (the quietTool rows) are no opinion with no
// output, which agy runs with no confirmation, and so is ask_question: its dialog is the owner's; a workflow script
// (run_workflow, swarm), whose Python runs with no hook at all, goes to the guard as unguarded with its reason. A
// subagent (invoke_subagent) goes to the guard as a subagent call when its event names its root conversation: the
// child's hooks carry the same root, so the transport keeps them off the agent's session and guards the child's tool
// calls as the agent's, and the guard follows the role's subagents switch. An invoke_subagent whose Workspace is set
// and is not inherit (branch, share) starts its child outside the agent's workspace, where the guard's project rule
// would not hold it, so it goes as unguarded whatever the switch says. An event without rootConversationId (an
// agy that does not set it) cannot tell a child from the agent, so the call goes as unguarded and stays denied. A
// tool not here goes as unguarded naming it, so an agy update that adds one shows as a named deny for obor's agents,
// never a silent bypass. A call the guard allows, from any row, answers nothing (hook.go header): the probe P19 showed
// no output leaves agy's own check and grants in force for every tool with a native rule, and a tool with no rule runs.
var tools = map[string]toolRule{
	"run_command": guardTool, "write_file": guardTool, "edit_file": guardTool,
	"call_mcp_tool": guardTool, "list_resources": guardTool, "read_resource": guardTool,
	"read_file": guardTool,
	// The quietTool rows answer nothing (no opinion: agy runs the tool) so that agy raises no confirmation for them:
	// agy asks whenever the hook answers ask, and no permissions.allow rule stops it (docs/research/agy-probes.md P17,
	// P18), and the answer {} denies it (P18). ask_question is here because an ask on agy 1.6.2 hides its choices
	// (docs/research/dialog-waits-by-hook.md P3) and its dialog is the owner's. Not here: read_file, the guard's, which
	// agy asks for only outside the workspace (the kit's rules cover the kit's templates and a probe dir).
	"ask_question":     quietTool, // the owner's question
	"update_steps":     quietTool, // the agent's own step checklist
	"manage_task":      quietTool, // its task list
	"schedule":         quietTool, // a timer that later prompts the agent itself
	"send_message":     quietTool, // a message to one of the agent's own subagents
	"finish":           quietTool, // the end of a workflow agent's run
	"define_subagent":  quietTool, // the definition of a subagent of the agent's
	"search_web":       quietTool, // a read-only web search: it changes nothing
	"manage_subagents": quietTool, // the list of them (invoke_subagent, which starts one, is the guard's subagent call)
	"run_workflow":     denyTool, "swarm": denyTool, "invoke_subagent": subagentTool,
}

// denied is the reason each tool the guard decides as unguarded gives it (tool_input.why): a denyTool row's, and a
// subagentTool row's when its event names no root conversation.
var denied = map[string]string{"run_workflow": workflowDenied, "swarm": workflowDenied, "invoke_subagent": subagentUnbound}

// workflowDenied is the reason a workflow script's deny gives.
const workflowDenied = "obor cannot guard a workflow script; run commands with run_command"

// subagentOff is the reason invoke_subagent's deny gives where the role's subagents switch is off.
const subagentOff = "the role's subagents switch is off (agents.roles.<role>.subagents): this agent starts no agy subagent"

// subagentUnbound is the reason invoke_subagent's deny gives when its event names no root conversation, whatever the
// role's subagents switch says.
const subagentUnbound = "agy's hook event names no root conversation (rootConversationId), so obor cannot tell a subagent's session from the agent's and a subagent would take over the agent's session and inbox; agy subagents follow the role's subagents switch on an agy whose hook events name it"

// subagentWorkspaceWhy is the reason invoke_subagent's deny gives when it asks for a Workspace other than inherit:
// the value it named and the two forms obor guards (none, or inherit).
func subagentWorkspaceWhy(workspace string) string {
	return fmt.Sprintf("invoke_subagent with Workspace %q runs the subagent outside this agent's workspace, which obor cannot guard; omit Workspace or use \"inherit\"", workspace)
}

// HasRow reports whether the transport's table has a row for an agy tool named name: a tool with no row goes to the
// guard as unguarded, so the live tier lists the ones a CLI update adds as WARNs (tests/conformance/live_agy.go).
func HasRow(name string) bool {
	_, ok := tools[name]
	return ok
}

// unguardedWhy is why obor cannot guard a call of tool, a denyTool row or a tool with no row: the row's reason, else
// one naming the tool.
func unguardedWhy(tool string) string {
	if why, ok := denied[tool]; ok {
		return why
	}
	if tool == "" {
		return "obor has no rule for an agy tool call naming no tool: update obor"
	}
	return "obor has no rule for agy tool " + tool + ": update obor"
}

// Runner runs obor's hook <name> with event on stdin: its stdout, its stderr and its exit code; err when it did not
// start or did not end within the transport's bound.
type Runner func(name string, event []byte) (stdout, stderr []byte, code int, err error)

// agyEvent is the part of agy's hook event the transport reads (agy-probes.md P3; agy's hooks.md).
type agyEvent struct {
	Event          string `json:"hookEventName"`
	ConversationID string `json:"conversationId"`
	RootID         string `json:"rootConversationId"` // the root conversation's id: its own in the agent's, the root's in a child
	TranscriptPath string `json:"transcriptPath"`
	Cwd            string `json:"cwd"`
	LastUserInput  string `json:"lastUserInput"`
	InvocationNum  int    `json:"invocationNum"`
	ToolCall       struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Args struct {
			CommandLine string     `json:"CommandLine"`
			Cwd         string     `json:"Cwd"`
			IsDaemon    bool       `json:"IsDaemon"`
			Path        string     `json:"Path"`
			ServerName  string     `json:"ServerName"`
			Workspace   string     `json:"Workspace"`
			Questions   []question `json:"questions"`
		} `json:"args"`
	} `json:"toolCall"`
	ExecutionNum      int    `json:"executionNum"`
	FullyIdle         *bool  `json:"fullyIdle"`
	TerminationReason string `json:"terminationReason"`
	Error             string `json:"error"`
}

// question is one of agy's ask_question questions: its question text, choices and multi-select flag.
type question struct {
	Question      string   `json:"question"`
	Options       []string `json:"options"`
	IsMultiSelect bool     `json:"is_multi_select"`
}

// questionsText is the questions' text as the wait's note carries it: each question's text on one line, joined by
// "; ".
func questionsText(qs []question) string {
	var parts []string
	for _, q := range qs {
		if text := strings.TrimSpace(q.Question); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "; ")
}

var (
	noOpinion = map[string]any{}
)

// waitInput is obor hook wait's stdin event for agy's conversation: the event, its id, type and text when it has them.
func waitInput(ev agyEvent, event, id, typ, text string) map[string]any {
	m := map[string]any{"cwd": ev.Cwd, "session_id": ev.ConversationID, "event": event}
	if id != "" {
		m["id"] = id
	}
	if typ != "" {
		m["type"] = typ
	}
	if text != "" {
		m["text"] = text
	}
	return m
}

// runWait runs obor hook wait with event for ev's conversation: a failure is no opinion, said on stderr. The wait's
// own event never guards a tool call, so its failure never becomes a deny.
func runWait(run Runner, ev agyEvent, event, id, typ, text string, stderr io.Writer) {
	b, _ := json.Marshal(waitInput(ev, event, id, typ, text))
	_, errOut, code, err := run("wait", b)
	if len(errOut) > 0 {
		stderr.Write(errOut)
	}
	if err != nil || code != 0 {
		fmt.Fprintf(stderr, "obor-kind-agy: obor hook wait: %s\n", failure(errOut, code, err))
	}
}

// Hook is agy's answer to its hook event in (the table above): nothing for a call the guard allows and for a quietTool
// row's call in a project, a deny when the guard or the transport denies, obor hook run through run when the event is
// in a running project (inProject of the event's cwd, else of dir, the hook's own working directory), and nothing for
// a PreToolUse (an event that does not parse included) outside one. In a running project an event that does not parse
// is a deny: obor cannot guard what it cannot read. Outside a running project nothing runs; ask_question answers
// nothing there too (no wait recorded), so its dialog stays answerable.
func Hook(in []byte, dir string, run Runner, inProject func(string) bool, stderr io.Writer) []byte {
	var ev agyEvent
	perr := json.Unmarshal(in, &ev)
	where := ev.Cwd
	if where == "" {
		where = dir
	}
	if !inProject(where) {
		if perr != nil || ev.Event == "PreToolUse" {
			return nil
		}
		return answer(noOpinion)
	}
	if perr != nil {
		return answer(deny("obor: cannot read agy's hook event: " + perr.Error()))
	}
	if ev.Event == "PreToolUse" && ev.ToolCall.Name == "ask_question" {
		runWait(run, ev, "start", ev.ToolCall.ID, "question", questionsText(ev.ToolCall.Args.Questions), stderr)
		return nil
	}
	if ev.Event == "PostToolUse" && ev.ToolCall.Name == "ask_question" {
		runWait(run, ev, "end", ev.ToolCall.ID, "", "", stderr)
		return answer(noOpinion)
	}
	if ev.Event == "PreToolUse" && tools[ev.ToolCall.Name] == quietTool {
		return nil
	}
	if ev.child() && ev.Event != "PreToolUse" { // a child's lifecycle is never the agent's session's
		return answer(noOpinion)
	}
	if ev.Event == "PreInvocation" {
		runWait(run, ev, "turn", "", "", "", stderr)
	}
	name, claude := toClaude(ev)
	if name == "" {
		return answer(noOpinion)
	}
	event, _ := json.Marshal(claude)
	out, errOut, code, err := run(name, event)
	if len(errOut) > 0 && !(name == "pre-tool-use" && code == 2) {
		stderr.Write(errOut)
	}
	if name == "pre-tool-use" {
		if v := toolAnswer(errOut, code, err); v != nil {
			return answer(v)
		}
		return nil
	}
	if err != nil || code != 0 {
		fmt.Fprintf(stderr, "obor-kind-agy: obor hook %s: %s\n", name, failure(errOut, code, err))
		return answer(noOpinion)
	}
	return answer(fromClaude(name, out))
}

// child reports whether ev is a subagent's: it names a root conversation that is not its own.
func (ev agyEvent) child() bool { return ev.RootID != "" && ev.RootID != ev.ConversationID }

// toClaude is ev as the Claude Code event obor hook name reads, agent_kind naming this kind (session-start records the
// session as agy's), a child's session_id its root's (the agent's session); name "" when obor has no hook for it.
func toClaude(ev agyEvent) (name string, claude map[string]any) {
	session := ev.ConversationID
	if ev.child() {
		session = ev.RootID
	}
	claude = map[string]any{"session_id": session, "transcript_path": ev.TranscriptPath, "cwd": ev.Cwd,
		"agent_kind": Name}
	switch ev.Event {
	case "SessionStart":
		claude["hook_event_name"] = "SessionStart"
		return "session-start", claude
	case "PreToolUse":
		tool, args := ev.ToolCall.Name, ev.ToolCall.Args
		claude["hook_event_name"] = "PreToolUse"
		switch tool {
		case "run_command":
			command := args.CommandLine
			if command != "" && args.Cwd != "" { // no command line: the guard's empty-command deny, not a bare cd
				command = "cd " + shellQuote(args.Cwd) + " && " + command
			}
			input := map[string]any{"command": command}
			if args.IsDaemon { // a long-running process agy starts in the background: obor records it as Claude's
				input["run_in_background"] = true
			}
			claude["tool_name"], claude["tool_input"] = "Bash", input
		case "write_file", "edit_file", "read_file":
			file := args.Path
			if file != "" && !filepath.IsAbs(file) && ev.Cwd != "" {
				file = filepath.Join(ev.Cwd, file)
			}
			claude["tool_name"] = map[string]string{"write_file": "Write", "edit_file": "Edit", "read_file": "Read"}[tool]
			claude["tool_input"] = map[string]any{"file_path": file}
		case "call_mcp_tool", "list_resources", "read_resource":
			claude["tool_name"] = "mcp"
			claude["tool_input"] = map[string]any{"mcp_server": args.ServerName}
		case "invoke_subagent":
			if ev.RootID == "" { // no binding: the agent's session and a child's look the same, so it stays unguarded
				claude["tool_name"] = "unguarded"
				claude["tool_input"] = map[string]any{"tool": tool, "why": unguardedWhy(tool)}
				break
			}
			if ws := args.Workspace; ws != "" && ws != "inherit" { // a child outside the agent's workspace is not guarded as its parent's
				claude["tool_name"] = "unguarded"
				claude["tool_input"] = map[string]any{"tool": tool, "why": subagentWorkspaceWhy(ws)}
				break
			}
			claude["tool_name"] = "subagent"
			claude["tool_input"] = map[string]any{"tool": tool, "why": subagentOff}
		default: // a tool obor cannot guard, or one with no row: the guard decides
			claude["tool_name"] = "unguarded"
			claude["tool_input"] = map[string]any{"tool": tool, "why": unguardedWhy(tool)}
		}
		return "pre-tool-use", claude
	case "PreInvocation":
		if ev.InvocationNum != 0 { // a later model call of the same turn
			return "", nil
		}
		claude["hook_event_name"], claude["prompt"] = "UserPromptSubmit", ev.LastUserInput
		return "user-prompt-submit", claude
	case "Stop":
		if ev.TerminationReason == "ERROR" {
			claude["hook_event_name"], claude["error"] = "StopFailure", ev.Error
			return "stop-failure", claude
		}
		claude["hook_event_name"], claude["stop_hook_active"] = "Stop", ev.ExecutionNum > 0
		tasks := []any{}
		if ev.FullyIdle != nil && !*ev.FullyIdle {
			tasks = append(tasks, map[string]any{"status": "running"})
		}
		claude["background_tasks"] = tasks
		return "stop", claude
	}
	return "", nil
}

// toolAnswer is agy's PreToolUse answer to obor hook pre-tool-use's run: exit 0 allows, which is no opinion (no output:
// agy's own permission check decides, with its grants in force); exit 2 denies with obor's line; anything else denies
// with what failed.
func toolAnswer(errOut []byte, code int, err error) map[string]any {
	switch {
	case err == nil && code == 0:
		return nil
	case err == nil && code == 2:
		reason := strings.TrimSpace(string(errOut))
		if reason == "" {
			reason = "obor: denied"
		}
		return deny(reason)
	}
	return deny("obor: the hook transport denies the call: obor hook pre-tool-use " + failure(errOut, code, err))
}

// fromClaude is agy's answer to obor hook name's stdout out: session-start's lines and user-prompt-submit's
// additionalContext as an injected system message (it stays in the conversation), stop's block as a continue with its
// reason; nothing to say, no opinion.
func fromClaude(name string, out []byte) map[string]any {
	var text string
	switch name {
	case "session-start":
		text = strings.TrimSpace(string(out))
	case "user-prompt-submit":
		var r struct {
			Out struct {
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if json.Unmarshal(out, &r) == nil {
			text = strings.TrimSpace(r.Out.Context)
		}
	case "stop":
		var r struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if json.Unmarshal(out, &r) == nil && r.Decision == "block" {
			return map[string]any{"decision": "continue", "reason": r.Reason}
		}
	}
	if text == "" {
		return noOpinion
	}
	return map[string]any{"injectSteps": []any{map[string]any{"systemMessage": map[string]any{"systemMessage": text}}}}
}

func deny(reason string) map[string]any { return map[string]any{"decision": "deny", "reason": reason} }

// failure says how a run of obor hook failed: err, else its exit code, with its stderr's first line.
func failure(errOut []byte, code int, err error) string {
	why := fmt.Sprintf("exited %d", code)
	if err != nil {
		why = err.Error()
	}
	if line, _, _ := strings.Cut(strings.TrimSpace(string(errOut)), "\n"); line != "" {
		why += ": " + line
	}
	return why
}

func answer(v map[string]any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// RunHook is the kind's hook transport: agy's event on stdin, the answer on stdout, exit 0. run is obor's hook, which
// obor kind agy hook passes in process (cmd/obor), and inProject the rule it stands down outside of (project.InProject).
func RunHook(stdin io.Reader, stdout, stderr io.Writer, run Runner, inProject func(string) bool) int {
	in, _ := io.ReadAll(stdin)
	dir, _ := os.Getwd()
	stdout.Write(Hook(in, dir, run, inProject, stderr))
	return 0
}
