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
// the guard can check, which only reads, which obor cannot guard and why), and obor hook decides every call it does
// not pass: the guard, the session record, the context and the stop are obor hook's.
//
//	SessionStart                       → session-start; its context lines → injectSteps (a system message)
//	PreToolUse run_command             → pre-tool-use, Bash (args.CommandLine → command; args.Cwd → a cd before it,
//	                                     when there is a command; args.IsDaemon → run_in_background)
//	PreToolUse write_file / edit_file  → pre-tool-use, Write / Edit (args.Path → file_path)
//	                                     a deny → {"decision":"deny","reason":…}; an allow → {"decision":"ask"}
//	PreToolUse call_mcp_tool / list_resources / read_resource
//	                                   → pre-tool-use, mcp (args.ServerName → mcp_server)
//	PreToolUse, a tool that only reads → no opinion ({"decision":"ask"}), obor not run
//	PreToolUse ask_question            → question, AskUserQuestion (toolCall.id → tool_use_id; args.questions[]:
//	                                     its string options → {label}, is_multi_select → multiSelect), under
//	                                     QuestionTimeout; the answer is ask whatever the run did (the dialog shows)
//	PreToolUse, a tool obor cannot guard, or one with no row
//	                                   → pre-tool-use, unguarded (the tool's name → tool; the row's reason, or
//	                                     "obor has no rule for agy tool <X>: update obor" → why)
//	PreInvocation, invocationNum 0     → user-prompt-submit (lastUserInput → prompt); its context → injectSteps
//	Stop                               → stop (executionNum > 0 → stop_hook_active; fullyIdle false → a running
//	                                     background task); a block → {"decision":"continue","reason":…}
//	Stop, terminationReason ERROR      → stop-failure (error → error)
//
// agy denies a tool call whose hook answers nothing, exits non-zero or takes its 30 s (docs/research/agy-probes.md
// P3), so the transport always answers, exit 0: a run of obor hook pre-tool-use that fails (not found, a non-zero exit
// but its denial, no answer within HookTimeout) is a deny with the reason; any other hook failing is no opinion ({}).
// Outside an obor project, or in a stopped one (obor stop), every event is no opinion (a tool call: ask): the project
// rule RunHook is given keeps obor's hook from running (project.InProject, cmd/obor), and obor's hook itself adds
// nothing outside a running project.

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

// MatchAll is HooksEntry's one PreToolUse matcher: agy's matcher is a regular expression on the tool's name and `*`
// matches every tool (docs/research/agy-probes.md P13), so every tool call reaches the transport and its table.
const MatchAll = "*"

// HooksEntry is obor's named hook in HooksFile (the key obor): every event obor maps, each running HookCommand;
// PreToolUse one group matching every tool.
func HooksEntry() map[string]any {
	handler := func() []any {
		return []any{map[string]any{"type": "command", "command": HookCommand, "timeout": HookTimeoutSeconds}}
	}
	return map[string]any{"SessionStart": handler(), "PreInvocation": handler(), "Stop": handler(),
		"PreToolUse": []any{map[string]any{"matcher": MatchAll, "hooks": handler()}}}
}

// toolRule is what the transport does with a PreToolUse of one of agy's tools in an obor project.
type toolRule int

const (
	unknownTool  toolRule = iota // no row: obor hook pre-tool-use decides it as unguarded, naming the tool
	guardTool                    // obor hook pre-tool-use decides (toClaude maps it)
	passTool                     // no opinion: agy's own check decides
	questionTool                 // obor hook question posts the question, then no opinion (ask) whatever it did
	denyTool                     // obor cannot guard what it runs: obor hook pre-tool-use decides it as unguarded
)

// tools is the transport's table of agy's tools (19 rows: agy 1.5.17 offers the 17 of docs/research/agy-probes.md P13
// and update_steps, its own step checklist, and a workflow agent adds finish): the ones obor's guard checks (a command,
// a write, an MCP call) go to the guard; the ones that only read, talk, define or list subagents, record the agent's own
// plan, or set a timer's prompt are no opinion; the question tool (ask_question) posts its question to obor first
// (obor hook question) and is no opinion too; a workflow script (run_workflow, swarm), whose Python runs with no hook
// at all, and a subagent (invoke_subagent), whose conversation fires these hooks with the agent's workspace and
// environment and nothing naming its parent (P13), so obor would record it as the agent's session
// (docs/agents/kind-protocol.md "Hook transport": a child is never recorded), go to the guard as unguarded with their
// reason. A tool not here goes as unguarded naming it, so an agy update that adds one shows as a named deny for obor's
// agents, never a silent bypass.
var tools = map[string]toolRule{
	"run_command": guardTool, "write_file": guardTool, "edit_file": guardTool,
	"call_mcp_tool": guardTool, "list_resources": guardTool, "read_resource": guardTool,
	"read_file": passTool, "search_web": passTool,
	"ask_question": questionTool, "manage_task": passTool, "manage_subagents": passTool, "define_subagent": passTool,
	"update_steps": passTool, "schedule": passTool, "send_message": passTool, "finish": passTool,
	"run_workflow": denyTool, "swarm": denyTool, "invoke_subagent": denyTool,
}

// denied is the reason each denyTool row gives the guard (tool_input.why).
var denied = map[string]string{"run_workflow": workflowDenied, "swarm": workflowDenied, "invoke_subagent": subagentDenied}

// workflowDenied is the reason a workflow script's deny gives.
const workflowDenied = "obor cannot guard a workflow script; run commands with run_command"

// subagentDenied is the reason invoke_subagent's deny gives.
const subagentDenied = "obor agents run no agy subagents: their sessions cannot be told from the agent's"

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
	TranscriptPath string `json:"transcriptPath"`
	Cwd            string `json:"cwd"`
	LastUserInput  string `json:"lastUserInput"`
	InvocationNum  int    `json:"invocationNum"`
	ToolCall       struct {
		Name string `json:"name"`
		Args struct {
			CommandLine string `json:"CommandLine"`
			Cwd         string `json:"Cwd"`
			IsDaemon    bool   `json:"IsDaemon"`
			Path        string `json:"Path"`
			ServerName  string `json:"ServerName"`
		} `json:"args"`
	} `json:"toolCall"`
	ExecutionNum      int    `json:"executionNum"`
	FullyIdle         *bool  `json:"fullyIdle"`
	TerminationReason string `json:"terminationReason"`
	Error             string `json:"error"`
}

var (
	noOpinion = map[string]any{}
	ask       = map[string]any{"decision": "ask"}
)

// Hook is agy's answer to its hook event in (the table above), as JSON, obor hook run through run when the event is in
// a project (inProject of the event's cwd, else of dir, the hook's own working directory). In a project an event that
// does not parse is a deny: obor cannot guard what it cannot read.
func Hook(in []byte, dir string, run Runner, inProject func(string) bool, stderr io.Writer) []byte {
	var ev agyEvent
	perr := json.Unmarshal(in, &ev)
	where := ev.Cwd
	if where == "" {
		where = dir
	}
	if !inProject(where) {
		if perr != nil || ev.Event == "PreToolUse" {
			return answer(ask)
		}
		return answer(noOpinion)
	}
	if perr != nil {
		return answer(deny("obor: cannot read agy's hook event: " + perr.Error()))
	}
	if ev.Event == "PreToolUse" && tools[ev.ToolCall.Name] == passTool {
		return answer(ask)
	}
	if ev.Event == "PreToolUse" && tools[ev.ToolCall.Name] == questionTool {
		if claude, ok := questionEvent(in, ev); ok {
			runBounded(run, "question", claude, QuestionTimeout)
		}
		return answer(ask)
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
		return answer(toolAnswer(errOut, code, err))
	}
	if err != nil || code != 0 {
		fmt.Fprintf(stderr, "obor-kind-agy: obor hook %s: %s\n", name, failure(errOut, code, err))
		return answer(noOpinion)
	}
	return answer(fromClaude(name, out))
}

// QuestionTimeout bounds obor hook question in the transport: the dialog waits for the hook's answer, and the hook's
// one post to serve takes 1 s at most (cmd/obor), so a run past this is abandoned and the answer is ask all the same.
var QuestionTimeout = 2 * time.Second

// questionEvent is ask_question's event in as the Claude Code event obor hook question reads (Claude's
// AskUserQuestion: toolCall.id → tool_use_id; args.questions[] each with its text, its string options as {label} and
// is_multi_select as multiSelect), ev its parse. ok false: a subagent's conversation (rootConversationId names
// another), or args whose questions do not parse (an agy update: the question is not posted, the dialog shows).
func questionEvent(in []byte, ev agyEvent) (event []byte, ok bool) {
	var call struct {
		Root     string `json:"rootConversationId"`
		ToolCall struct {
			ID   string `json:"id"`
			Args struct {
				Questions []struct {
					Question string   `json:"question"`
					Options  []string `json:"options"`
					Multi    bool     `json:"is_multi_select"`
				} `json:"questions"`
			} `json:"args"`
		} `json:"toolCall"`
	}
	if json.Unmarshal(in, &call) != nil || call.Root != "" && call.Root != ev.ConversationID {
		return nil, false
	}
	questions := []any{}
	for _, q := range call.ToolCall.Args.Questions {
		options := []any{}
		for _, o := range q.Options {
			options = append(options, map[string]any{"label": o})
		}
		questions = append(questions, map[string]any{"question": q.Question, "options": options, "multiSelect": q.Multi})
	}
	claude := map[string]any{"hook_event_name": "PreToolUse", "session_id": ev.ConversationID,
		"transcript_path": ev.TranscriptPath, "cwd": ev.Cwd, "agent_kind": Name, "tool_name": "AskUserQuestion",
		"tool_use_id": call.ToolCall.ID, "tool_input": map[string]any{"questions": questions}}
	event, _ = json.Marshal(claude)
	return event, true
}

// runBounded runs obor hook name on event through run, waiting at most d: a run still going after it is left behind
// (the transport's process ends with its answer). Its outcome is not read: the caller answers the same either way.
func runBounded(run Runner, name string, event []byte, d time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _, _ = run(name, event)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

// toClaude is ev as the Claude Code event obor hook name reads, agent_kind naming this kind (session-start records the
// session as agy's); name "" when obor has no hook for it.
func toClaude(ev agyEvent) (name string, claude map[string]any) {
	claude = map[string]any{"session_id": ev.ConversationID, "transcript_path": ev.TranscriptPath, "cwd": ev.Cwd,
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
		case "write_file", "edit_file":
			file := args.Path
			if file != "" && !filepath.IsAbs(file) && ev.Cwd != "" {
				file = filepath.Join(ev.Cwd, file)
			}
			claude["tool_name"] = map[string]string{"write_file": "Write", "edit_file": "Edit"}[tool]
			claude["tool_input"] = map[string]any{"file_path": file}
		case "call_mcp_tool", "list_resources", "read_resource":
			claude["tool_name"] = "mcp"
			claude["tool_input"] = map[string]any{"mcp_server": args.ServerName}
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

// toolAnswer is agy's PreToolUse answer to obor hook pre-tool-use's run: exit 0 allows, which is no opinion (ask:
// agy's own permission check decides); exit 2 denies with obor's line; anything else denies with what failed.
func toolAnswer(errOut []byte, code int, err error) map[string]any {
	switch {
	case err == nil && code == 0:
		return ask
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
