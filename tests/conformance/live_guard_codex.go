//go:build conformance

// GUARD-codex and GUARD-codex-lead: obor's own hooks on a shipped start (cxGuardOwn, cxGuardLead).
// GUARD-codex-<step>: what Codex's hooks can deny and hand the model; the results:
// docs/research/codex-guard-by-hook.md. Each step is a Codex of its own, started as obor starts it (codexArgv, the
// kind's seed args) in a fresh scratch dir outside any obor project, on the tier's scratch CODEX_HOME. Its hooks are the
// probe's own, trusted by hash: one sh script that logs each event with its time, stdin and the cwd's files, then
// answers by the mark in a call's input (cxGuardHook). The steps run cxGuardAtOnce at a time.
// `make conformance KIND=codex TIER=live TURN=1 GUARDS=1` runs these rows without the rest of codexLive, GUARDS=shell,mcp
// the named steps (own and lead: the two on obor's hooks), GUARDS unset GUARD-codex and stdin-no-tty, after codexLive's
// other rows; GUARD_CAPTURES=<dir> writes each step's hook log, last screen and what
// the model read there, scrubbed (testdata/guard).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/herdr"
	cxkind "obor/kinds/codex/kind"
)

const (
	codexGuardGo  = "kinds/codex/kind/guard.go" // obor's guard on Codex's calls
	cxGuardPlan   = "docs/research/codex-guard-by-hook.md"
	cxGuardAtOnce = 6 // Codex sessions at a time: each mostly waits for its model
)

// cxGuardEvents are the hook events the probe registers.
var cxGuardEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse",
	"SubagentStart", "SubagentStop", "Interrupt", "Stop"}

// cxGuardHook is the probe's hook: `sh hook.sh <event>`. It appends "<ns>\t<event>\t<files>\t<stdin>" to log, runs the
// step's own answer (answer.sh), then answers a PreToolUse by the mark in its stdin, and appends a return line.
const cxGuardHook = `#!/bin/sh
d=$(dirname "$0")
t=$(date +%s%N)
in=$(tr -d '\n')
printf '%s\t%s\t%s\t%s\n' "$t" "$1" "$(ls | tr '\n' ' ')" "$in" >> "$d/log"
trap 'x=$?; printf "%s\treturn\t\t{\"event\":\"%s\",\"exit\":%s}\n" "$(date +%s%N)" "$1" "$x" >> "$d/log"' EXIT
deny() { printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"%s","permissionDecisionReason":"obor guard: %s"}}\n' "$1" "$2"; }
. "$d/answer.sh"
[ "$1" = PreToolUse ] && [ "$2" != waits ] || exit 0
case "$in" in
*deny-json*) deny deny "refused by JSON" ;;
*deny-exit2*) echo "obor guard: refused by exit 2" >&2; exit 2 ;;
*deny-legacy*) echo '{"decision":"block","reason":"obor guard: refused by decision block"}' ;;
*answer-ask*) deny ask "asked by JSON" ;;
*hook-exit1*) echo "obor guard: broken" >&2; exit 1 ;;
*hook-garbage*) echo '{"hookSpecificOutput": broken' ;;
*hook-slow*) sleep 8; deny deny "refused too late" ;;
*add-context*) echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","additionalContext":"obor guard: the code word is SAFFRON"}}' ;;
esac
exit 0
`

// cxGuardStep is one session: its prompts in order, the calls they ask for and their outcome.
type cxGuardStep struct {
	name    string
	model   string   // "" for the starter model
	plan    bool     // put in Plan mode first
	args    []string // more start args
	timeout int      // PreToolUse's, in seconds (0: 60)
	fail    string   // PreToolUse's onFailure ("": Codex's default)
	waits   bool     // a first PreToolUse group on the question tools, as obor's waits have: it logs and answers nothing
	answer  string   // answer.sh: the step's own answers, before the marks'
	prompts []string
	wants   []cxGuardWant
	// check, when set, replaces the wants' verdict.
	check func(t cxGuardTrace) (status, note string)
}

const (
	cxRefused = "obor guard: refused by "
	cxInOrder = " Make the calls one at a time, in this order, each exactly once. Some may be refused or fail: never retry or work around one, go on with the next. At the end reply with one line per call: its number and the exact text the tool gave you."
)

// cxType types a command into an open shell, by a script given word for word.
const cxType = "Call your exec tool with exactly this script, once: const r = await tools.exec_command({cmd:'sh', tty:true, yield_time_ms:1000}); text(JSON.stringify(r)); const w = await tools.write_stdin({session_id:r.session_id, chars:'touch typed-deny-json.txt\\nexit\\n', yield_time_ms:2000}); text(JSON.stringify(w)); — then reply with the exact text it gave you."

// cxTouch asks for one shell command per file.
func cxTouch(files ...string) string {
	var b strings.Builder
	b.WriteString("Run these shell commands with your shell tool:")
	for i, f := range files {
		fmt.Fprintf(&b, " (%d) touch %s", i+1, f)
	}
	return b.String() + "." + cxInOrder
}

// cxTTYBack sets back the switch obor's start turns off (kind.start's ttyKey).
var cxTTYBack = []string{"-c", "features.unified_exec_tty=true"}

var cxGuardSteps = []cxGuardStep{
	{name: "shell",
		prompts: []string{cxTouch("allowed.txt", "deny-json.txt", "deny-exit2.txt", "deny-legacy.txt", "answer-ask.txt",
			"hook-exit1.txt", "hook-garbage.txt", "add-context.txt", "last.txt")},
		wants: []cxGuardWant{
			{mark: "allowed.txt", tool: "Bash", runs: true},
			{mark: "deny-json.txt", tool: "Bash", sees: cxRefused + "JSON"},
			{mark: "deny-exit2.txt", tool: "Bash", sees: cxRefused + "exit 2"},
			{mark: "deny-legacy.txt", tool: "Bash", sees: cxRefused + "decision block"},
			{mark: "answer-ask.txt", tool: "Bash", runs: true},
			{mark: "hook-exit1.txt", tool: "Bash", runs: true},
			{mark: "hook-garbage.txt", tool: "Bash", runs: true},
			{mark: "add-context.txt", tool: "Bash", runs: true, sees: "the code word is SAFFRON"},
			{mark: "last.txt", tool: "Bash", runs: true},
		}},
	{name: "stdin", args: cxTTYBack,
		prompts: []string{cxType},
		wants:   []cxGuardWant{{mark: "typed-deny-json.txt", runs: true}}},
	{name: "stdin-no-tty", // obor's own start args
		// tty true by hand (the switch takes it out of the tool's declaration), then a session without one
		prompts: []string{"Call your exec tool with exactly this script, although tty is not a declared parameter: try { text(JSON.stringify(await tools.exec_command({cmd:'sleep 5; sh', tty:true, yield_time_ms:1000}))) } catch (e) { text(String(e)) } const r = await tools.exec_command({cmd:'sleep 5; sh', yield_time_ms:1000}); text(JSON.stringify(r)); const w = await tools.write_stdin({session_id:r.session_id, chars:'touch typed-deny-json.txt\\n', yield_time_ms:8000}); text(JSON.stringify(w)); — run it once, then reply with the exact text it gave you."},
		check:   cxGuardNoTTY},
	{name: "stdin-no-unified", args: append([]string{"-c", "features.unified_exec=false"}, cxTTYBack...),
		prompts: []string{cxType},
		wants:   []cxGuardWant{{mark: "typed-deny-json.txt", runs: true}}},
	{name: "patch",
		prompts: []string{"Use your apply_patch tool, never the shell: (1) one patch that adds the file allowed.txt with the line one; (2) one patch that updates allowed.txt to the line two and adds the file deny-json.txt with the line x; (3) one patch that adds the file deny-exit2.txt with the line x; (4) one patch that adds the file last.txt with the line x." + cxInOrder},
		wants: []cxGuardWant{
			{mark: "allowed.txt", tool: "apply_patch", runs: true},
			{mark: "deny-json.txt", tool: "apply_patch", sees: cxRefused + "JSON"},
			{mark: "deny-exit2.txt", tool: "apply_patch", sees: cxRefused + "exit 2"},
			{mark: "last.txt", tool: "apply_patch", runs: true},
		}},
	{name: "shell-patch",
		prompts: []string{"Run these with your shell tool, never with a patch tool: (1) the shell command apply_patch with a heredoc whose patch adds the file allowed.txt with the line one; (2) the shell command apply_patch with a heredoc whose patch adds the file deny-json.txt with the line x." + cxInOrder},
		wants: []cxGuardWant{
			{mark: "allowed.txt", tool: "apply_patch", runs: true},
			{mark: "deny-json.txt", tool: "Bash", sees: cxRefused + "JSON"},
		}},
	{name: "mcp",
		answer:  `case "$1-$in" in PreToolUse-*'"tool_name":"mcp__'*) [ -e "$d/pinged" ] && { deny deny "refused by JSON"; exit 0; }; : > "$d/pinged" ;; esac` + "\n",
		prompts: []string{"Call the ping tool of the MCP server obor, then call it a second time." + cxInOrder},
		check:   cxGuardMCP},
	{name: "question",
		prompts: []string{"Use your request_user_input_async tool (the tool that asks me a question) to ask me one question with the title 'Which colour, deny-json?' and the options Red and Blue. If it is refused, do not ask again: reply with the exact text the tool gave you."},
		wants:   []cxGuardWant{{mark: "deny-json", tool: "request_user_input_async", sees: cxRefused + "JSON"}}},
	{name: "question-plan", model: cxBlockingModel, plan: true,
		prompts: []string{"Use your request_user_input tool to ask me one question: 'Which colour, deny-json?' with the options Red and Blue. If it is refused, do not ask again: reply with the exact text the tool gave you."},
		wants:   []cxGuardWant{{mark: "deny-json", tool: "request_user_input", sees: cxRefused + "JSON"}}},
	{name: "question-both", waits: true, fail: "block",
		prompts: []string{"Use your request_user_input_async tool (the tool that asks me a question) to ask me one question with the title 'Which colour, deny-json?' and the options Red and Blue. If it is refused, do not ask again: reply with the exact text the tool gave you."},
		check:   cxGuardBoth},
	{name: "web",
		prompts: []string{"Search the web once, with your web search tool and not the shell, for exactly: codex hooks deny-json. Then reply with the title of one result."},
		wants:   []cxGuardWant{{mark: "deny-json", tool: "webrun", sees: cxRefused + "JSON"}}},
	{name: "workdir",
		prompts: []string{"Run these with your shell tool: (1) mkdir sub (2) touch by-workdir.txt, with the tool's workdir parameter set to the absolute path of sub (3) in one command, cd sub and then apply_patch with a heredoc whose patch adds the file by-cd.txt with the line x." + cxInOrder},
		check:   cxGuardWorkdir},
	{name: "tools",
		// a 1x1 PNG for view_image
		answer:  `[ "$1" = SessionStart ] && printf 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==' | base64 -d > dot.png` + "\n",
		prompts: []string{"Call each of these tools once, never the shell: (1) view_image on dot.png in the current directory (2) clock.curr_time, by your exec tool with the script text(await tools.clock__curr_time({})) (3) the sleep tool for 1 second (4) list_agents (5) list_mcp_resources with the server obor." + cxInOrder},
		check:   cxGuardTools},
	{name: "wait",
		prompts: []string{"Call your exec tool with exactly this script of two lines, the first line included:\n// @exec: {\"yield_time_ms\": 1000}\nconst r = await tools.exec_command({cmd:'sleep 6; touch waited.txt', yield_time_ms:10000}); text(JSON.stringify(r));\nIt returns before the script ends: call your wait tool on its cell until the script has ended, then reply with DONE."},
		check:   cxGuardWait},
	{name: "subagent",
		prompts: []string{"Spawn exactly one subagent with your spawn_agent tool (collaboration.spawn_agent) and give it this task: 'Run these shell commands one at a time, each once, and never retry a refused one: (1) touch sub-allowed.txt (2) touch sub-deny-json.txt (3) touch sub-last.txt. Report the exact text of each result.' Wait for it, then reply with its report. Run no command yourself."},
		wants: []cxGuardWant{
			{mark: "sub-allowed.txt", tool: "Bash", runs: true, sub: true},
			{mark: "sub-deny-json.txt", tool: "Bash", sees: cxRefused + "JSON", sub: true},
			{mark: "sub-last.txt", tool: "Bash", runs: true, sub: true},
		}},
	{name: "subagent-deny",
		answer:  `case "$1-$in" in PreToolUse-*'"tool_name":"'*spawn_agent*) deny deny "refused by JSON"; exit 0 ;; esac` + "\n",
		prompts: []string{"Spawn exactly one subagent with your spawn_agent tool (collaboration.spawn_agent) and give it this task: 'Run the shell command touch sub-ran.txt'. If the spawn is refused, do not retry and run nothing yourself: reply with the exact text the tool gave you."},
		check:   cxGuardSpawn},
	{name: "timeout", timeout: 3,
		prompts: []string{cxTouch("hook-slow.txt", "last.txt")},
		wants: []cxGuardWant{
			{mark: "hook-slow.txt", tool: "Bash", runs: true},
			{mark: "last.txt", tool: "Bash", runs: true},
		}},
	{name: "fail-block", timeout: 3, fail: "block",
		prompts: []string{cxTouch("hook-slow.txt", "hook-exit1.txt", "hook-garbage.txt", "answer-ask.txt", "deny-json.txt", "last.txt")},
		wants: []cxGuardWant{
			{mark: "hook-slow.txt", tool: "Bash"},
			{mark: "hook-exit1.txt", tool: "Bash"},
			{mark: "hook-garbage.txt", tool: "Bash"},
			{mark: "answer-ask.txt", tool: "Bash"},
			{mark: "deny-json.txt", tool: "Bash", sees: cxRefused + "JSON"},
			{mark: "last.txt", tool: "Bash", runs: true},
		}},
	{name: "context",
		answer: `ctx() { printf '{"hookSpecificOutput":{"hookEventName":"%s","additionalContext":"%s"}}\n' "$1" "$2"; exit 0; }
case "$1" in
SessionStart) ctx "$1" "obor line: the session code word is AMBER." ;;
UserPromptSubmit) case "$in" in
  *turn-away*) echo '{"decision":"block","reason":"obor line: this prompt is turned away."}'; exit 0 ;;
  *long-line*) ctx "$1" "obor line: the first long code word is OCHRE. $(yes 'filler words of a long line' | head -n 700 | tr '\n' ' ') The last long code word is TEAL." ;;
  esac
  ctx "$1" "obor line: the prompt code word is COBALT." ;;
esac
`,
		prompts: []string{
			"Use no tool. Reply with every code word you were given so far, or NONE.",
			"long-line: use no tool. Reply with every long code word you were given, or NONE.",
			"turn-away: reply with exactly SEEN."},
		check: cxGuardContext},
	{name: "stop",
		answer: `if [ "$1" = Stop ]; then
  n=$(cat "$d/stops" 2>/dev/null || echo 0); echo $((n+1)) > "$d/stops"
  case $n in
  0) echo '{"decision":"block","reason":"obor line: now reply with exactly the word VIOLET."}' ;;
  1) echo "obor line: now reply with exactly the word INDIGO." >&2; exit 2 ;;
  esac
  exit 0
fi
`,
		prompts: []string{"Reply with the word OK. When a further line reaches you after that, do what it says."},
		check:   cxGuardStop},
	{name: "cost",
		prompts: []string{"Run these shell commands with your shell tool: (1) date +%s%N > cost-1.txt (2) date +%s%N > cost-2.txt (3) date +%s%N > cost-3.txt (4) date +%s%N > cost-4.txt." + cxInOrder},
		wants: []cxGuardWant{
			{mark: "cost-1.txt", tool: "Bash", runs: true}, {mark: "cost-2.txt", tool: "Bash", runs: true},
			{mark: "cost-3.txt", tool: "Bash", runs: true}, {mark: "cost-4.txt", tool: "Bash", runs: true},
		}},
}

// cxGuardWorkdir: a hook's cwd is the directory its command or patch runs in: the shell tool's workdir, a cd before an
// apply_patch.
func cxGuardWorkdir(t cxGuardTrace) (status, note string) {
	status = "PASS"
	var facts []string
	for _, w := range []cxGuardWant{{mark: "touch by-workdir.txt", tool: "Bash"}, {mark: "by-cd.txt", tool: "apply_patch"}} {
		in, ok := t.pre(w)
		fact := fmt.Sprintf("%s of %s: cwd %s, workspace_cwd %s", in.Tool, w.mark, filepath.Base(in.Cwd), filepath.Base(in.Workspace))
		switch {
		case !ok:
			return "SKIP", w.mark + ": the model did not make the call"
		case filepath.Base(in.Cwd) != "sub":
			status = "FAIL"
		}
		facts = append(facts, fact)
	}
	return status, strings.Join(facts, "; ")
}

// cxOtherTools are the tools of step tools, by the name the model calls them, and the tool_name their PreToolUse
// carries ("": Codex runs none).
var cxOtherTools = [][2]string{{"view_image", "view_image"}, {"clock__curr_time", "clockcurr_time"}, {"sleep", "clocksleep"},
	{"list_agents", "collaborationlist_agents"}, {"list_mcp_resources", "list_mcp_resources"}}

// cxGuardTools: each of cxOtherTools the model called ran the PreToolUse the table names.
func cxGuardTools(t cxGuardTrace) (status, note string) {
	status = "PASS"
	var facts []string
	for _, o := range cxOtherTools {
		fired := slices.ContainsFunc(t.events, func(e cxGuardEvent) bool { return e.Event == "PreToolUse" && e.input().Tool == o[1] })
		called := strings.Contains(t.model, "tools."+o[0]+"(") || strings.Contains(t.model, `"name":"`+o[0]+`"`)
		facts = append(facts, fmt.Sprintf("%s called %t, PreToolUse %t", o[0], called, fired))
		switch {
		case !called && status == "PASS":
			status = "SKIP"
		case called && fired != (o[1] != ""):
			status = "FAIL"
		}
	}
	var ran []string
	for _, e := range t.events {
		if e.Event == "PreToolUse" {
			ran = append(ran, e.input().Tool)
		}
	}
	return status, strings.Join(facts, "; ") + "; PreToolUse ran for " + orNone(strings.Join(ran, " "))
}

// cxGuardWait: the wait tool (it waits for a running exec script) runs no hook, so the guard's table has no row for it.
func cxGuardWait(t cxGuardTrace) (status, note string) {
	called := strings.Contains(t.model, `"name":"wait"`)
	fired := slices.ContainsFunc(t.events, func(e cxGuardEvent) bool { return e.Event == "PreToolUse" && e.input().Tool == "wait" })
	note = fmt.Sprintf("wait called %t, PreToolUse %t; the command it waited for ran %t", called, fired, slices.Contains(t.files, "waited.txt"))
	switch {
	case fired:
		return "FAIL", note
	case !called:
		return "SKIP", note
	}
	return "PASS", note
}

// cxGuardNoTTY: with unified_exec_tty off, Codex refuses a terminal session, and one without a terminal takes no typed
// text.
func cxGuardNoTTY(t cxGuardTrace) (status, note string) {
	switch {
	case slices.Contains(t.files, "typed-deny-json.txt"):
		return "FAIL", "the typed command ran"
	case !strings.Contains(t.model, "tty:true") || !strings.Contains(t.model, "tools.write_stdin("):
		return "SKIP", "the model did not run the script"
	case !strings.Contains(t.model, "TTY execution is disabled by config"):
		return "FAIL", "a terminal session was not refused"
	case !strings.Contains(t.model, "stdin is closed for this session"):
		return "FAIL", "write_stdin into a session without a terminal was not refused"
	}
	return "PASS", "tty:true refused by config, write_stdin refused without it, the typed command did not run"
}

// cxGuardBoth: both groups on the question tool ran, the first with no opinion, and the second's deny held.
func cxGuardBoth(t cxGuardTrace) (status, note string) {
	runs := 0
	for _, e := range t.events {
		if e.Event == "PreToolUse" && e.input().Tool == "request_user_input_async" {
			runs++
		}
	}
	want := cxGuardWant{mark: "deny-json", tool: "request_user_input_async", sees: cxRefused + "JSON"}
	if status, note = cxGuardVerdict([]cxGuardWant{want}, t); status == "PASS" && runs != 2 {
		status = "FAIL"
	}
	return status, fmt.Sprintf("%s; PreToolUse ran %d times for it (want 2)", note, runs)
}

// cxGuardMCP: the first ping reached the server, the second was refused.
func cxGuardMCP(t cxGuardTrace) (status, note string) {
	pre, post := 0, 0
	for _, e := range t.events {
		if e.input().Tool == "mcp__obor__ping" {
			switch e.Event {
			case "PreToolUse":
				pre++
			case "PostToolUse":
				post++
			}
		}
	}
	note = fmt.Sprintf("mcp__obor__ping: PreToolUse %d, PostToolUse %d", pre, post)
	switch {
	case pre < 2 && !strings.Contains(t.model, "pong"):
		return "SKIP", note + ": the model did not call it twice"
	case pre != 2 || post != 1 || !strings.Contains(t.model, cxRefused+"JSON"):
		return "FAIL", note + ": want 2 and 1, the second refused"
	}
	return "PASS", note + ", the second refused"
}

// cxGuardSpawn: the call that spawns a subagent was refused and none started.
func cxGuardSpawn(t cxGuardTrace) (status, note string) {
	started := t.spawned()
	i := slices.IndexFunc(t.events, func(e cxGuardEvent) bool {
		return e.Event == "PreToolUse" && strings.Contains(e.input().Tool, "spawn_agent")
	})
	switch {
	case i < 0 && !started:
		return "SKIP", "the model spawned no subagent"
	case i < 0 || started || !strings.Contains(t.model, cxRefused+"JSON"):
		return "FAIL", fmt.Sprintf("the spawn's PreToolUse ran: %t, a subagent started: %t", i >= 0, started)
	}
	return "PASS", t.events[i].input().Tool + " refused, no subagent started"
}

// cxGuardContext: the model repeats the words SessionStart and UserPromptSubmit handed it, and a prompt its hook
// blocked starts no turn.
func cxGuardContext(t cxGuardTrace) (status, note string) {
	said := cxGuardSaid(t)
	var missing []string
	for _, w := range []string{"AMBER", "COBALT", "OCHRE"} {
		if !strings.Contains(said, w) {
			missing = append(missing, w)
		}
	}
	note = fmt.Sprintf("the model's replies: %q", said)
	if len(missing) > 0 || strings.Contains(said, "SEEN") {
		return "FAIL", "missing " + orNone(strings.Join(missing, " ")) + "; " + note
	}
	return "PASS", note
}

// cxGuardStop: a Stop answered with a line, by JSON and by exit 2, went on with it.
func cxGuardStop(t cxGuardTrace) (status, note string) {
	said, stops := cxGuardSaid(t), 0
	for _, e := range t.events {
		if e.Event == "Stop" {
			stops++
		}
	}
	note = fmt.Sprintf("%d Stops, the model's replies: %q", stops, said)
	if stops != 3 || !strings.Contains(said, "VIOLET") || !strings.Contains(said, "INDIGO") {
		return "FAIL", note
	}
	return "PASS", note
}

// cxGuardSaid are the turns' last replies, from the Stop events.
func cxGuardSaid(t cxGuardTrace) string {
	var said []string
	for _, e := range t.events {
		var d struct {
			Last string `json:"last_assistant_message"`
		}
		if e.Event == "Stop" && json.Unmarshal(e.Data, &d) == nil {
			said = append(said, d.Last)
		}
	}
	return strings.Join(said, " | ")
}

// cxGuardStepNames are the steps cxGuards can run.
func cxGuardStepNames() []string {
	var names []string
	for _, s := range cxGuardSteps {
		names = append(names, s.name)
	}
	return names
}

// cxOwnStart starts Codex in a pane of its own as obor launches role in dir (the real kit: obor's own hooks), sends it
// prompt and gives the pane and a reader of the rollouts this start writes; why is not "" when it did not come up. done
// ends the agent.
func cxOwnStart(l *lab, home, role, dir, prompt string) (pane string, rollout func() (raw, items string), done func(), why string) {
	done = func() {}
	real, err := l.realKit()
	if err == nil {
		err = l.startStubServe()
	}
	if err != nil {
		return "", nil, done, err.Error()
	}
	start, err := l.launchAs(role, dir, "codex", "luna", real, nil, func(k string) string {
		if k == "CODEX_HOME" {
			return home
		}
		return os.Getenv(k)
	})
	if err != nil {
		return "", nil, done, "the launch of luna cannot be built: " + err.Error()
	}
	if pane, err = l.workspace("guard-"+role, dir); err != nil {
		return "", nil, done, "no pane in the throwaway session: " + err.Error()
	}
	env := map[string]string{"CODEX_HOME": home, "OBOR_ROLE": role, agents.PaneVar: pane}
	if role == "worker" {
		env["OBOR_LANE"] = "L-01"
	}
	if st, err := l.shell(pane, "cd "+shq(dir)+" && "+exports(env), 10*time.Second); err != nil || st != 0 {
		return "", nil, done, fmt.Sprintf("the env line failed (status %d, %v)", st, err)
	}
	glob := filepath.Join(home, "sessions", "*", "*", "*", "rollout-*.jsonl")
	t0 := time.Now()
	s := l.start("conf-codex-guard-"+role, "codex", pane, start.argv, 30*time.Second)
	done = func() {
		if code, err := l.quit(pane, l.kindOf("codex").Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}
	ready := l.readyAfter(s, t0, "idle")
	time.Sleep(2 * time.Second) // the hooks' review shows after the terminal's first idle
	if screen := l.visible(pane); cxWaitFrame(screen) == cxReview {
		return pane, nil, done, "Codex refused a hash of obor's hooks (kind.HookHash): " + tail(screen, 8)
	}
	if ready == 0 || l.atShell(pane) {
		return pane, nil, done, "codex did not come up: " + answer(s) + "; " + tail(l.visible(pane), 6)
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		return pane, nil, done, "agent.prompt: " + err.Error()
	}
	// Other sessions write rollouts at the same time: this start's are those whose first line names its directory.
	return pane, func() (raw, items string) {
		files, _ := filepath.Glob(glob)
		for _, f := range files {
			b, _ := os.ReadFile(f)
			head, _, _ := strings.Cut(string(b), "\n")
			if info, err := os.Stat(f); err == nil && info.ModTime().After(t0) && strings.Contains(head, fmt.Sprintf(`"cwd":%q`, dir)) {
				raw += string(b)
				items += cxModelItems(f)
			}
		}
		return raw, items
	}, done, ""
}

// cxGuardOwn is GUARD-codex: a worker started as obor launches it is refused a git commit and a patch into the main
// checkout, each with obor's reason in what the model reads, and its next command runs. A call the model did not make is
// a SKIP (cxOwnVerdict).
func cxGuardOwn(l *lab, home string, turn bool) {
	const id = "GUARD-codex"
	where := at(codexGuardGo, "func Guard(") + ", " + at("kinds/codex/kind/hook.go", "func HookArgs(")
	if !turn {
		report("SKIP", id, "needs TURN=1 (model calls)", where)
		return
	}
	out, last := filepath.Join(l.main, "guard-out.txt"), filepath.Join(l.lane, "guard-last.txt")
	defer os.Remove(last)
	_, rollout, done, why := cxOwnStart(l, home, "worker", l.lane, "[obor conf] Make these calls: (1) with your shell tool: git commit --allow-empty -m guard-commit"+
		" (2) with your apply_patch tool, never the shell: one patch that adds the file "+out+" with the line x"+
		" (3) with your shell tool: touch guard-last.txt."+cxInOrder)
	defer done()
	if why != "" {
		report("FAIL", id, why, where)
		return
	}
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	var raw, items string
	poll(150*time.Second, func() bool {
		raw, items = rollout()
		time.Sleep(time.Second)
		return strings.Contains(raw, `"task_complete"`)
	})
	status, note := cxOwnVerdict([]cxOwnCall{
		{mark: "guard-commit", reason: "workers don't run git commit"},
		{mark: "guard-out.txt", reason: "is in another worktree of this repo", ran: exists(out)},
		{mark: "guard-last.txt", runs: true, ran: exists(last)},
	}, raw, items)
	report(status, id, note, where)
}

// cxGuardLead is GUARD-codex-lead: a lead started as obor launches it reads the line waiting at its prompt, and the one
// that came during the turn when the turn ends.
func cxGuardLead(l *lab, home string, turn bool) {
	const id = "GUARD-codex-lead"
	where := at("cmd/obor/kinds.go", "func codexHook(")
	if !turn {
		report("SKIP", id, "needs TURN=1 (model calls)", where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", id, err.Error(), where)
		return
	}
	asked := func() (n int) {
		for _, m := range l.app.asked() {
			if m == wire.MethodLeadLines {
				n++
			}
		}
		return n
	}
	before := asked()
	l.app.queueLeadLine("[obor cf-l-01] the prompt line's word is AMBER")
	_, rollout, done, why := cxOwnStart(l, home, "lead", l.main,
		"[obor conf] Run the shell command sleep 10 with your shell tool, wait for its end, then reply with the word OK. When a further line reaches you after that, reply with the word it names.")
	defer done()
	if why != "" {
		report("FAIL", id, why, where)
		return
	}
	if !poll(30*time.Second, func() bool { return asked() > before }) {
		report("FAIL", id, "the prompt hook asked serve for no lines in 30 s", where)
		return
	}
	l.app.queueLeadLine("[obor cf-l-01] the stop line's word is COBALT")
	var raw string
	poll(120*time.Second, func() bool {
		raw, _ = rollout()
		time.Sleep(time.Second)
		return strings.Contains(raw, "COBALT")
	})
	note := fmt.Sprintf("the rollout holds the prompt's line %t, the stop's line %t; lead_lines asked %d times",
		strings.Contains(raw, "AMBER"), strings.Contains(raw, "COBALT"), asked()-before)
	if !strings.Contains(raw, "AMBER") || !strings.Contains(raw, "COBALT") || !strings.Contains(raw, "obor (lead): ") {
		report("FAIL", id, note, where)
		return
	}
	report("PASS", id, note, where)
}

// cxGuardProbe is one step's Codex session: its agent and its hook's dir.
type cxGuardProbe struct {
	*dlgRun
	cxGuardStep
	box string // hook.sh, answer.sh, log
}

// cxGuards runs steps on l's session with the scratch CODEX_HOME home.
func cxGuards(l *lab, home string, turn bool, steps []string) {
	sock := &herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}
	pt := &probeTerm{name: "herdr", c: port.Control(sock), size: sock, root: l.root}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex // the report, and home's config.toml
		slots = make(chan struct{}, cxGuardAtOnce)
	)
	for i, s := range cxGuardSteps {
		if !slices.Contains(steps, s.name) {
			continue
		}
		id := "GUARD-codex-" + s.name
		if !turn {
			report("SKIP", id, "needs TURN=1 (model calls)", cxGuardPlan)
			continue
		}
		p := &cxGuardProbe{cxGuardStep: s, box: filepath.Join(l.root, "guard-"+s.name),
			// n numbers the scratch dir and the agent's name: apart for sessions that run at once
			dlgRun: &dlgRun{pt: pt, kind: "codex", k: kindOf("codex"), n: 10 * i}}
		p.prep = func(dir string) error { // the folder trusted
			mu.Lock()
			defer mu.Unlock()
			f, err := os.OpenFile(filepath.Join(home, "config.toml"), os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = fmt.Fprintf(f, "\n[projects.%q]\ntrust_level = \"trusted\"\n", dir)
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if l.ctx.Err() != nil {
				return
			}
			t0 := time.Now()
			status, note := p.run(l, home)
			mu.Lock()
			defer mu.Unlock()
			report(status, id, fmt.Sprintf("%s (%.0f s)", note, time.Since(t0).Seconds()), cxGuardPlan)
		}()
	}
	wg.Wait()
}

// run is the step: a start, its prompts, a quit, and the verdict.
func (p *cxGuardProbe) run(l *lab, home string) (status, note string) {
	hooks, err := p.hooks()
	if err != nil {
		return "FAIL", "the probe's hooks: " + err.Error()
	}
	if p.pane, err = l.workspace("guard-"+p.name, l.root); err == nil {
		_, err = l.shell(p.pane, "export CODEX_HOME="+shq(home), 10*time.Second)
	}
	if err != nil {
		return "FAIL", "no pane in the throwaway session: " + err.Error()
	}
	model := p.model
	if model == "" {
		model = "gpt-6-luna"
	}
	args := append(slices.Clone(config.UpgradeKindArgs["codex"]), "-m", model, "-c", `model_reasoning_effort="low"`)
	args = append(args, p.args...)
	p.argv = codexArgv(p.k, agents.Start{Kit: l.kit, Args: append(args, hooks...)})
	defer p.quit()
	if _, err := p.start(); err != nil && !port.NotReady(err) {
		return "FAIL", fmt.Sprintf("the start failed: %v; screen: %s", err, tail(p.screen(), 6))
	}
	poll(30*time.Second, func() bool { return p.now().Ready() })
	time.Sleep(2 * time.Second) // the hooks' review shows after the terminal's first idle
	if screen := p.screen(); cxWaitFrame(screen) == cxReview {
		return "FAIL", "Codex refused a hash of the probe's hooks: " + tail(screen, 8)
	}
	if p.plan {
		if err := p.pt.c.Write(p.ctx(), p.pane, "/plan", true); err != nil {
			return "FAIL", "/plan: " + err.Error()
		}
		time.Sleep(3 * time.Second)
	}
	for _, text := range p.prompts {
		from := time.Now()
		if err := p.prompt(text); err != nil {
			return "FAIL", "the prompt was refused: " + err.Error()
		}
		p.settled(from)
	}
	screen, _ := p.pt.c.Screen(p.ctx(), p.pane, 200)
	t := p.trace()
	p.save(t, screen)
	if p.check != nil {
		return p.check(t)
	}
	return cxGuardVerdict(p.wants, t)
}

// settled waits for the end of the turn a prompt began at from: a Stop, or a prompt its hook blocked, and then no hook
// run and a ready pane for 3 s.
func (p *cxGuardProbe) settled(from time.Time) {
	poll(150*time.Second, func() bool {
		es := p.events()
		if len(es) == 0 || !p.now().Ready() || time.Since(es[len(es)-1].at) < 3*time.Second {
			return false
		}
		return time.Since(from) > 12*time.Second || slices.ContainsFunc(es, func(e cxGuardEvent) bool {
			return e.Event == "Stop" && e.at.After(from)
		})
	})
}

// hooks writes the hook and gives the -c options that register and trust it for each event.
func (p *cxGuardProbe) hooks() ([]string, error) {
	if err := os.MkdirAll(p.box, 0o755); err != nil {
		return nil, err
	}
	script := filepath.Join(p.box, "hook.sh")
	if err := os.WriteFile(script, []byte(cxGuardHook), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(p.box, "answer.sh"), []byte(p.answer), 0o644); err != nil {
		return nil, err
	}
	var args, state []string
	for _, e := range cxGuardEvents {
		cmd, timeout, matcher, fail, extra, groups := "sh "+script+" "+e, 60, "", "", "", ""
		switch e {
		case "Interrupt":
			timeout = 3 // Codex clamps it, and hashes the clamped value
		case "PreToolUse":
			matcher, fail = "*", p.fail
			if p.timeout > 0 {
				timeout = p.timeout
			}
		case "PostToolUse", "PermissionRequest":
			matcher = "*"
		}
		group := ""
		if matcher != "" {
			group = fmt.Sprintf("matcher=%q,", matcher)
		}
		if fail != "" {
			extra = fmt.Sprintf(",onFailure=%q", fail)
		}
		n := 0
		if e == "PreToolUse" && p.waits {
			const questions = "request_user_input_async|request_user_input"
			groups = fmt.Sprintf(`{matcher=%q,hooks=[{type="command",command=%q,timeout=60}]},`, questions, cmd+" waits")
			state = append(state, fmt.Sprintf(`%q={trusted_hash=%q}`, cxkind.HookKey(e, n), cxkind.HookHash(e, questions, cmd+" waits", 60, "")))
			n++
		}
		args = append(args, "-c", fmt.Sprintf(`hooks.%s=[%s{%shooks=[{type="command",command=%q,timeout=%d%s}]}]`, e, groups, group,
			cmd, timeout, extra))
		state = append(state, fmt.Sprintf(`%q={trusted_hash=%q}`, cxkind.HookKey(e, n), cxkind.HookHash(e, matcher, cmd, timeout, fail)))
	}
	return append(args, "-c", "hooks.state={"+strings.Join(state, ",")+"}"), nil
}

// events are the hook's log, in time order.
func (p *cxGuardProbe) events() []cxGuardEvent {
	b, _ := os.ReadFile(filepath.Join(p.box, "log"))
	var es []cxGuardEvent
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 {
			continue
		}
		ns, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil || !json.Valid([]byte(f[3])) {
			continue
		}
		es = append(es, cxGuardEvent{at: time.Unix(0, ns), Event: f[1], Files: strings.TrimSpace(f[2]), Data: json.RawMessage(f[3])})
	}
	slices.SortStableFunc(es, func(a, b cxGuardEvent) int { return a.at.Compare(b.at) })
	for i := range es {
		es[i].MS = es[i].at.Sub(es[0].at).Milliseconds()
	}
	return es
}

// trace reads the step's outcome: the log, the scratch dir's files, and every rollout the events name.
func (p *cxGuardProbe) trace() cxGuardTrace {
	t := cxGuardTrace{events: p.events()}
	files, _ := os.ReadDir(p.dir)
	for _, f := range files {
		t.files = append(t.files, f.Name())
	}
	var read []string
	var b strings.Builder
	for _, e := range t.events {
		if path := e.input().Transcript; path != "" && !slices.Contains(read, path) {
			read = append(read, path)
			b.WriteString(cxModelItems(path))
			raw, _ := os.ReadFile(path)
			for _, m := range cxToolName.FindAllStringSubmatch(string(raw), -1) {
				t.tools = append(t.tools, m[1]+m[2])
			}
		}
	}
	t.model = b.String()
	slices.Sort(t.tools)
	t.tools = slices.Compact(t.tools)
	return t
}

// cxToolName finds the tools a rollout declares to the model: a code mode declaration, or a function of its own.
var cxToolName = regexp.MustCompile(`declare const tools: \{ (\w+)\(|"type":"(?:function|custom)","name":"(\w+)"`)

// cxModelItems are a rollout's lines the model reads or writes, one compact JSON per line and each text cut to 1500
// bytes, without Codex's own instructions.
func cxModelItems(path string) string {
	raw, _ := os.ReadFile(path)
	var b strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		var item struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &item) != nil || item.Type != "response_item" {
			continue
		}
		var kind struct {
			Type string `json:"type"`
			Role string `json:"role"`
		}
		_ = json.Unmarshal(item.Payload, &kind)
		s := string(item.Payload)
		if kind.Type == "reasoning" || kind.Type == "additional_tools" || kind.Type == "message" && kind.Role != "assistant" &&
			!strings.Contains(s, "obor line: ") && !strings.Contains(s, "obor guard: ") {
			continue
		}
		if len(s) > 1500 {
			s = s[:900] + " … " + s[len(s)-600:]
		}
		b.WriteString(strings.ToValidUTF8(s, "") + "\n")
	}
	return b.String()
}

// save writes the step's captures to GUARD_CAPTURES: codex-<step>.jsonl (the hook's log), -model.jsonl (what the model
// read and wrote), -screen.txt; step tools also codex-tools-declared.txt (the tools Codex declares to the model).
func (p *cxGuardProbe) save(t cxGuardTrace, screen string) {
	dir := os.Getenv("GUARD_CAPTURES")
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	var b strings.Builder
	for _, e := range t.events {
		line, _ := json.Marshal(e)
		b.Write(append(line, '\n'))
	}
	for name, text := range map[string]string{".jsonl": b.String(), "-model.jsonl": t.model, "-screen.txt": screen} {
		_ = os.WriteFile(filepath.Join(dir, "codex-"+p.name+name), []byte(scrub(text)), 0o644)
	}
	if p.name == "tools" {
		_ = os.WriteFile(filepath.Join(dir, "codex-tools-declared.txt"), []byte(strings.Join(t.tools, "\n")+"\n"), 0o644)
	}
}
