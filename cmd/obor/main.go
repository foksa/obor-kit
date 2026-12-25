// obor (Go): every command main dispatches, listed with its usage and group in help.Commands (`obor help`), and
// the hooks noop, pre-tool-use, stop, stop-failure, session-start and user-prompt-submit. bin/obor (the
// kit's one bash file) execs this binary for its subcommands.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	// the plugin kinds a config names (kinds.<name>.plugin); the kit's own answer in process (kinds.go)
	_ "obor/internal/agents/plugin"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/guard"
	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/version"
	clkind "obor/kinds/claude/kind"
)

// out is the one stdout writer: buffered, flushed by exit; a closed pipe (`obor status | head`) exits 0 quietly.
var out = bufio.NewWriterSize(os.Stdout, 64<<10)

// outMu serializes out's writes and flushes: serve writes through flushWriter on its own goroutine and on the
// app's (Options.Out), and a bufio.Writer is not safe for that.
var outMu sync.Mutex

func exit(code int) {
	outMu.Lock()
	err := out.Flush()
	outMu.Unlock()
	if err != nil {
		if errors.Is(err, syscall.EPIPE) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "obor: stdout: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func errf(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }

// usage is `obor help`: every command by group, its usage line and what it does (help.Commands).
func usage() { help.Write(out) }

func main() {
	// Handling SIGPIPE turns a write to a closed stdout into EPIPE (exit quietly) instead of a signal death.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	if len(os.Args) < 2 {
		w := out
		out = bufio.NewWriter(os.Stderr)
		usage()
		out.Flush()
		out = w
		exit(2)
	}
	sub, args := os.Args[1], os.Args[2:]
	if recordsInbox(sub) {
		cwd, _ := os.Getwd()
		guard.CommandRecord(cwd, project.OSEnv, os.Stderr)
		agyRootWarn(cwd, project.OSEnv, os.Stderr)
	}
	switch sub {
	case "help", "-h", "--help":
		if sub == "help" && len(args) == 1 && args[0] == "mcp" {
			home := project.OSEnv.Get("HOME")
			if home == "" {
				home, _ = os.UserHomeDir()
			}
			fmt.Fprint(out, help.MCPHelp(home))
			exit(0)
		}
		usage()
		exit(0)
	case "whoami":
		exit(whoami(args))
	case "status":
		exit(status(args))
	case "web":
		exit(webCmd(args))
	case "fit":
		exit(fitCmd(args))
	case "config":
		exit(configCmd(args))
	case "hook":
		exit(hookRun(args, os.Stdin, out, os.Stderr))
	case "kind":
		exit(kindCmd(args))
	case "has":
		exit(has(args))
	case "from":
		exit(fromCmd(args))
	case "restart":
		exit(restart(args))
	case "read":
		exit(readCmd(args))
	case "show":
		exit(showCmd(args))
	case "interrupt":
		exit(interruptCmd(args))
	case "answer":
		exit(answerCmd(args))
	case "lead":
		exit(lead(args))
	case "send":
		exit(sendCmd(args))
	case "projects":
		exit(projectsCmd(args))
	case "plugin":
		exit(pluginCmd(args))
	case "brief":
		exit(briefCmd(args))
	case "dispatch":
		exit(dispatchCmd(args))
	case "drop":
		exit(dropCmd(args))
	case "drive":
		exit(driveCmd(args))
	case "land":
		exit(landCmd(args))
	case "tell-lead":
		exit(tellLeadCmd(args))
	case "prompt":
		exit(promptCmd(args))
	case "resume":
		exit(resumeCmd(args))
	case "spec":
		exit(specCmd(args))
	case "pause":
		exit(pauseCmd(args))
	case "watch":
		exit(watchCmd(args))
	case "idle":
		exit(idleCmd(args))
	case "review":
		exit(reviewCmd(args))
	case "run":
		exit(runCmd(args))
	case "flakes":
		exit(flakesCmd(args))
	case "events":
		exit(eventsCmd(args))
	case "nightly":
		exit(nightlyCmd(args))
	case "prune":
		exit(pruneCmd(args))
	case "sessions":
		exit(sessionsCmd(args))
	case "setup":
		exit(setupCmd(args))
	case "init":
		exit(initCmd(args))
	case "uninstall":
		exit(uninstallCmd(args))
	case "serve":
		exit(serveCmd(args))
	case "mcp":
		exit(mcpCmd(args))
	case "stop":
		exit(stopCmd(args))
	case "start":
		exit(startCmd(args))
	case "version":
		if len(args) != 0 {
			errf("%s", help.Usage("version"))
			exit(2)
		}
		fmt.Fprintln(out, version.CurrentLine())
		exit(0)
	}
	errf("obor: unknown subcommand: %s", sub)
	exit(2)
}

// recordsInbox: obor command sub records the inbox of the session it runs in before it runs (guard.CommandRecord):
// every command but the hooks (the SessionStart hook keeps its own record), a kind's transport (obor kind), the MCP
// server and obor from (launchd's entry: it runs in launchd's environment, not a session's, so it records nothing).
func recordsInbox(sub string) bool {
	return sub != "hook" && sub != "kind" && sub != "mcp" && sub != "from"
}

// load finds the project of the cwd and loads its effective config (config.Load: a key this obor does not know is a
// warning): exit 3 without .obor/config.json, 1 when broken. Every command but obor config validate reads the main
// checkout's config: lanes run on it by design.
func load() (*project.Repo, *config.Config, int) { return loadWith(config.Load, false) }

// loadWith is load with loadCfg in place of config.Load, at the main checkout (repo.Root), or with top at the checkout
// the command runs in (repo.Top): obor config validate's strict load, which the merge guard runs in the candidate's
// worktree.
func loadWith(loadCfg func(root string) (*config.Config, error), top bool) (*project.Repo, *config.Config, int) {
	cwd, _ := os.Getwd()
	repo, err := project.Find(cwd)
	if err != nil {
		errf("obor: not in a git repository (no .obor/config.json)")
		return nil, nil, 3
	}
	root := repo.Root
	if top {
		root = repo.Top
	}
	cfg, err := loadCfg(root)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, config.ErrNoConfig) {
			errf("%s", strings.TrimSuffix(msg, ": "+config.ErrNoConfig.Error()))
			return nil, nil, 3
		}
		errf("%s", msg)
		return nil, nil, 1
	}
	return repo, cfg, 0
}

// loadReader is load for the readers (obor status, obor stop/start): a config key this binary does not know is
// warn (config.LoadReader), not a failure.
func loadReader() (cfg *config.Config, warn string, rc int) {
	cwd, _ := os.Getwd()
	repo, err := project.Find(cwd)
	if err != nil {
		errf("obor: not in a git repository (no .obor/config.json)")
		return nil, "", 3
	}
	cfg, warn, err = config.LoadReader(repo.Root)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, config.ErrNoConfig) {
			errf("%s", strings.TrimSuffix(msg, ": "+config.ErrNoConfig.Error()))
			return nil, "", 3
		}
		errf("%s", msg)
		return nil, "", 1
	}
	return cfg, warn, 0
}

// commands is what this binary implements: subcommand → its sub-subcommands (nil: takes none). `obor has` reads it,
// so bin/obor runs a binary for a hook only when it knows it (a stale dist/obor broke every hook).
var commands = map[string][]string{
	"whoami":    nil,
	"init":      nil,
	"uninstall": nil,
	"status":    nil,
	"web":       {"open"},
	"fit":       {"off"},
	"config":    {"get", "validate"},
	"hook":      {"noop", "pre-tool-use", "stop", "stop-failure", "session-start", "user-prompt-submit", "wait"},
	"version":   nil,
	"has":       nil,
	"from":      nil,
	"kind":      nil,
	"restart":   nil,
	"read":      nil,
	"show":      nil,
	"interrupt": nil,
	"answer":    nil,
	"lead":      nil,
	"send":      nil,
	"projects":  nil,
	"plugin":    {"add", "list", "remove", "update", "enable", "disable", "restart", "set", "logs"},
	"brief":     nil,
	"dispatch":  nil,
	"drop":      nil,
	"drive":     nil,
	"land":      nil,
	"tell-lead": nil,
	"prompt":    nil,
	"resume":    nil,
	"spec":      {"set", "show", "list"},
	"run":       nil,
	"pause":     nil,
	"watch":     nil,
	"idle":      nil,
	"review":    {"start", "close"},
	"flakes":    nil,
	"events":    nil,
	"nightly":   {"on", "off"},
	"prune":     nil,
	"sessions":  {"prune"},
	"serve":     {"install", "uninstall", "restart"},
	"mcp":       nil,
	"stop":      nil,
	"start":     nil,
	"setup":     {"init", "lane", "pane", "role", "githooks", "agents"},
}

// has is `obor has <subcommand> [<sub-subcommand>]`: exit 0 when implemented, 1 when not; no output.
func has(args []string) int {
	if len(args) < 1 || len(args) > 2 {
		return 2
	}
	subs, ok := commands[args[0]]
	if !ok {
		return 1
	}
	if len(args) == 1 {
		return 0
	}
	for _, s := range subs {
		if s == args[1] {
			return 0
		}
	}
	return 1
}

// hookRun is `obor hook <name>` with the event on stdin: its answer on stdout, its diagnostics on stderr, its exit
// code. kindCmd runs agy's hook transport on it in process (agyHook), with the event and the buffers there.
func hookRun(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 1 && args[0] == "noop":
		return 0
	case len(args) == 1 && args[0] == "pre-tool-use":
		return preToolUse(stdin, stderr)
	case len(args) == 1 && args[0] == "wait":
		input, _ := io.ReadAll(stdin)
		waitHook(input, project.OSEnv, "")
		return 0
	case len(args) == 1 && args[0] == "stop-failure":
		input, _ := io.ReadAll(stdin)
		registerInbox(input, project.OSEnv, false) // like Stop's: the session's inbox first
		stopFailure(input, project.OSEnv, stderr)
		waitHook(input, project.OSEnv, wire.WaitTurn)
		return 0
	case len(args) == 1 && (args[0] == "stop" || args[0] == "session-start" || args[0] == "user-prompt-submit"):
		// A hook never fails: an unreadable stdin is an empty event (each hook then allows).
		input, _ := io.ReadAll(stdin)
		// First, whatever the hook goes on to do or ask: the session's inbox registration.
		registerInbox(input, project.OSEnv, args[0] == "session-start")
		unreported := false
		switch args[0] {
		case "stop":
			unreported = guard.Stop(input, project.OSEnv, stdout, stderr, leadLines)
		case "session-start":
			if b, ok := guard.SessionStart(input, project.OSEnv, stdout, stderr); ok {
				sessionBegan(b, stderr)
			}
		default:
			guard.UserPromptSubmit(input, project.OSEnv, stdout, leadLines, ownerTyped)
		}
		if args[0] != "session-start" {
			turn(input, project.OSEnv, args[0] == "stop", unreported)
		}
		waitHook(input, project.OSEnv, wire.WaitTurn)
		return 0
	}
	fmt.Fprintf(stderr, "%s\n", help.Usage("hook"))
	return 2
}

// waitHook tells the project's serve of a wait on the owner (wire.MethodWait; guard.Wait): obor hook wait's own event
// (event ""), or, last in each turn hook, that the session had a turn event (wire.WaitTurn), which ends a wait still
// open. A Claude Code hook event is mapped by the kind to obor hook wait's input first; one that is no wait posts
// nothing. One dial, never retried, 500 ms at most (wire.Register). It prints nothing and has no verdict: no project,
// no agent name, no session or no socket (serve is down), a refusal or a serve that does not answer in time is no
// record, and the terminal's own status and the screen rule stand.
func waitHook(input []byte, env project.Env, event string) {
	var raw struct {
		HookEventName string `json:"hook_event_name"`
	}
	if json.Unmarshal(input, &raw) == nil && raw.HookEventName != "" {
		w, ok := clkind.WaitEvent(input)
		if !ok {
			return
		}
		b, err := json.Marshal(w)
		if err != nil {
			return
		}
		input = b
	}
	w, ok := guard.Wait(input, env)
	if !ok {
		return
	}
	path := wire.SocketPath(w.Root)
	if _, err := os.Stat(path); err != nil {
		return
	}
	c := &wire.WaitReq{Envelope: wire.Envelope{Root: w.Root, Agent: w.Agent, Role: w.Role, CallID: wire.NewCallID()},
		Event: w.Event, Session: w.Session, ID: w.ID, Type: w.Type, Text: w.Text, Background: w.Background, Subagent: w.Subagent}
	if event != "" {
		c.Event, c.ID, c.Type, c.Text, c.Background, c.Subagent = event, "", "", "", false, false
	}
	_ = wire.Register(context.Background(), path, c)
}

// registerInbox is a SessionStart, UserPromptSubmit, Stop or StopFailure hook telling the project's serve its session's
// inbox (wire.MethodInbox; guard.InboxRegistration), every role's and every branch's, before the hook asks serve
// anything else: serve records the record when its stored one is missing or differs, so a record the SessionStart hook
// lost heals at the next prompt or stop, and an identical one keeps a refused mark unless began (the SessionStart
// hook's). A prompt or stop hook never takes a live record from another session of the agent (serve keeps it, its
// reply saying so). The call is wire.Register's: one dial, never retried, 1 s at most; the hook's own requests after
// it keep their deadlines and retries. No record in the hook's environment, no agent name, or no socket (serve is
// down): nothing, at once; a refusal or a serve that does not answer in time: nothing (no line: the hook's own output
// is its verdict).
//
// The worst case per hook, a silent serve (every request waits out its whole deadline; wire.Verdict's retries end at
// its deadline), against the transport's timeout (Claude's hooks/hooks.json; OpenCode's and pi's 15 s; agy's 25 s):
//   - SessionStart: registration 1 s + session 8 s + wait 0.5 s = 9.5 s, under Claude's 10 s.
//   - UserPromptSubmit: a worker's or role agent's 1 s + turn 8 s + wait 0.5 s = 9.5 s, under Claude's 10 s; a lead's
//     1 s + owner_typed 3 s + lead_lines 3 s + wait 0.5 s = 7.5 s.
//   - Stop: a worker's or role agent's 1 s + turn 8 s + wait 0.5 s = 9.5 s, a lead's 1 s + lead_lines 3 s + wait 0.5 s =
//     4.5 s, under Claude's 15 s.
//   - StopFailure: 1 s + stopped 5 s + wait 0.5 s = 6.5 s, under Claude's 15 s.
func registerInbox(input []byte, env project.Env, began bool) {
	r, ok := guard.InboxRegistration(input, env)
	if !ok {
		return
	}
	path := wire.SocketPath(r.Root)
	if _, err := os.Stat(path); err != nil {
		return
	}
	c := &wire.InboxReq{Envelope: wire.Envelope{Root: r.Root, Agent: r.Agent, Role: r.Role, CallID: wire.NewCallID()},
		Session: r.Inbox.Session, Record: r.Inbox, Began: began}
	_ = wire.Register(context.Background(), path, c)
}

// stopFailure is the StopFailure hook: the log line (guard.StopFailure), then one request to the project's
// serve (wire.MethodStopped) with the agent, its error and details, under the call's deadline (wire.Verdict's table:
// 5 s, retried through a serve restart). Serve down, a refusal or a session with no agent name: a line on
// log, nothing else; the hook always exits 0.
func stopFailure(input []byte, env project.Env, log io.Writer) {
	s, ok, err := guard.StopFailure(input, env, time.Now())
	if err != nil {
		fmt.Fprintln(log, "obor stop-failure hook: log:", err)
	}
	if !ok || s.Agent == "" {
		return
	}
	c := &wire.StoppedReq{Envelope: wire.Envelope{Root: s.Root, Agent: s.Agent, Role: s.Role, CallID: wire.NewCallID()},
		Lane: s.Lane, Error: s.Error, Details: s.Details}
	if _, err := wire.Verdict(context.Background(), wire.SocketPath(s.Root), c); err != nil {
		fmt.Fprintln(log, "obor stop-failure hook: serve not told:", err)
	}
}

// turn is a worker's or role agent's UserPromptSubmit or Stop hook (ended) telling the project's serve its next turn
// began or ended (wire.MethodTurn; the phase tells a start from an end): a stop in force (its last turn ended on an API
// error) ends; a Stop event's running background work (guard.Turn's Running) keeps its brief open; a worker's stop
// the Stop hook let through unreported (guard.Stop) is its question. The call's deadline is wire.Verdict's (8 s,
// retried through a serve restart). Serve down, a refusal, the lead or no role: nothing (no line: the hook's own
// output is its verdict).
func turn(input []byte, env project.Env, ended, unreported bool) {
	s, ok := guard.Turn(input, env)
	if !ok {
		return
	}
	c := &wire.TurnReq{Envelope: wire.Envelope{Root: s.Root, Agent: s.Agent, Role: s.Role, CallID: wire.NewCallID()},
		Lane: s.Lane, Ended: ended, Running: s.Running, Unreported: ended && unreported}
	_, _ = wire.Verdict(context.Background(), wire.SocketPath(s.Root), c)
}

// leadLines is the lead's UserPromptSubmit or Stop hook asking the serve of the project at root for the lines queued
// for agent (wire.MethodLeadLines; guard.LeadLines): their text, which serve records as delivered ("": none), under
// the call's deadline (wire.Verdict's table: 3 s). No socket: none, at once (serve is down: the lines wait).
func leadLines(root, agent string) (string, error) {
	path := wire.SocketPath(root)
	if _, err := os.Stat(path); err != nil {
		return "", nil
	}
	c := &wire.LeadLinesReq{Envelope: wire.Envelope{Root: root, Agent: agent, Role: "lead", CallID: wire.NewCallID()}}
	return wire.Verdict(context.Background(), path, c)
}

// ownerTyped is the lead's UserPromptSubmit hook telling the serve of the project at root that the owner typed agent's
// prompt (wire.MethodOwnerTyped; guard.OwnerTyped), which ends an owner-wait in force, under the call's deadline
// (wire.Verdict's table: 3 s). No socket: nothing, at once (serve is down: the wait ends otherwise).
func ownerTyped(root, agent string) (string, error) {
	path := wire.SocketPath(root)
	if _, err := os.Stat(path); err != nil {
		return "", nil
	}
	c := &wire.OwnerTypedReq{Envelope: wire.Envelope{Root: root, Agent: agent, Role: "lead", CallID: wire.NewCallID()}}
	return wire.Verdict(context.Background(), path, c)
}

// sessionBegan is the SessionStart hook telling the project's serve the agent's session began (wire.MethodSession):
// its id and transcript. Serve down or a refusal: nothing is recorded (the hook's log line says so), and a
// restart resumes the agent's last recorded session, else herdr's.
func sessionBegan(b guard.Began, log io.Writer) {
	ctx := context.Background() // the call's deadline is wire.Verdict's (8 s)
	s := b.Session
	s.Started = time.Now().Unix()
	if _, err := wire.Verdict(ctx, wire.SocketPath(b.Root), wire.SessionRequest(b.Root, s)); err != nil {
		fmt.Fprintf(log, "obor: session %s of %s not recorded: %v (a restart resumes %s's last recorded session; obor restart %s --fresh starts a new one)\n",
			b.ID, b.Agent, err, b.Agent, b.Agent)
	}
}

// preToolUse is the PreToolUse hook (bin/obor execs it): the hook JSON on stdin; allow = exit 0, no output (one line
// on errw after the guard's recovered panic); deny = exit 2, one line "obor: …" on errw. Anything else (unreadable
// stdin, an internal error) allows.
func preToolUse(stdin io.Reader, errw io.Writer) int {
	input, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	code, reason := guard.Run(input, project.OSEnv, errw)
	if code == 2 {
		fmt.Fprintf(errw, "obor: %s\n", reason)
	}
	return code
}
