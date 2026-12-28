package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/internal/config"
	"obor/internal/guard"
	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/service"
	agykind "obor/kinds/agy/kind"
	clkind "obor/kinds/claude/kind"
	cxkind "obor/kinds/codex/kind"
	ockind "obor/kinds/opencode/kind"
	pikind "obor/kinds/pi/kind"
)

// kitKinds are the kit's kinds by name: handle answers the kind protocol in process (plugin.Local), and the shared
// kind binary (plugin.Main) answers `obor kind <name>` with it (config.KitKinds names their binaries).
var kitKinds = map[string]plugin.Handler{
	agykind.Name: agykind.Handle,
	clkind.Name:  clkind.Handle,
	cxkind.Name:  cxkind.Handle,
	ockind.Name:  ockind.Handle,
	pikind.Name:  pikind.Handle,
}

// kitListers are the kit kinds' session listings, by name: obor sessions prune and the probes' teardown read each
// kind's store through its own.
var kitListers = map[string]agents.SessionLister{
	agykind.Name: agykind.ListSessions,
	clkind.Name:  clkind.ListSessions,
	cxkind.Name:  cxkind.ListSessions,
	ockind.Name:  ockind.ListSessions,
	pikind.Name:  pikind.ListSessions,
}

// init links each kit kind: plugin.Local under its binary's name, the command a config resolves it to
// (config.KindCommand), so obor answers it in process. A handler already there stays: this package's test binary
// has testkit's (its init runs first), agy's with a fixed model list.
func init() {
	for name, handle := range kitKinds {
		if cmd := config.KitKinds[name]; plugin.Local[cmd] == nil {
			plugin.Local[cmd] = handle
		}
	}
}

// kindCmd is `obor kind <name> [args…]`: kit kind name's binary (plugin.Main) in process with args. agy's hook
// transport is answered by agyHook instead, Codex's by codexHook and codexGuard: one obor start per hook after the
// shim, no second obor. An unknown name: exit 2.
func kindCmd(args []string) int {
	if len(args) == 0 {
		errf("%s", help.Usage("kind"))
		return 2
	}
	handle, ok := kitKinds[args[0]]
	if !ok {
		errf("obor kind: %q is no kit kind (%s)", args[0], strings.Join(slices.Sorted(maps.Keys(kitKinds)), ", "))
		return 2
	}
	if args[0] == agykind.Name && len(args) == 2 && args[1] == "hook" {
		return agyHook(os.Stdin, os.Stdout, os.Stderr)
	}
	if args[0] == cxkind.Name && len(args) >= 2 && args[1] == "hook" {
		switch {
		case len(args) == 2:
			return codexHook(os.Stdin, os.Stdout, os.Stderr)
		case len(args) == 3 && args[2] == cxkind.GuardArg:
			return codexGuard(os.Stdin, os.Stdout)
		}
	}
	return plugin.Main(args[0], handle, args[1:], os.Stdin, os.Stdout, os.Stderr)
}

// agyRootWarn is the once-per-session warning for an agy command environment without the root conversation
// variable (agykind.MissingRootWarn; the variable is in a command's environment, never a hook's, so the check
// rides guard.CommandRecord's point in main): one line appended to the project's serve.log (a short-lived command
// process's append: serve's own lines keep their file), on stderr when that file takes no append (a sandboxed
// session writes only its workspace). The session already warned of is the marker file's content beside the
// agent's inbox files (in the state root, whose unknown names the sweep leaves), so a later command of the same
// session warns not again. The environment decides first: nothing is looked up unless it is an agy command's
// without the variable (agykind.WithoutRootConversation), so a command of another kind never finds the project
// for this. Nothing outside a project, without a derivable agent, or running as another kind.
func agyRootWarn(cwd string, env project.Env, stderr io.Writer) {
	if !agykind.WithoutRootConversation(env.Get) {
		return
	}
	repo, err := project.Find(cwd)
	if err != nil {
		return
	}
	cfg, _, err := config.LoadHook(repo.Root)
	if err != nil {
		return
	}
	role := project.DetectRole(repo, cfg, env)
	agent, slot := project.SelfAgent(cfg, role), project.InboxSlot(cfg, role)
	if role.Role == "" || agent == "" || strings.Contains(agent, "/") || strings.HasPrefix(agent, ".") || slot == "" {
		return
	}
	kind := agents.Default
	if info, ok := cfg.AgentLookup(agent, cwd); ok {
		kind = project.RunningKind(cfg, info)
	}
	if kind != agykind.Name {
		return
	}
	markers := rootWarnFiles(cfg, slot)
	seen := func(_, session string) bool {
		for _, f := range markers {
			if b, err := os.ReadFile(f); err == nil && strings.TrimSpace(string(b)) == session {
				return true
			}
		}
		return false
	}
	line := agykind.MissingRootWarn(env.Get, agent, seen)
	if line == "" {
		return
	}
	if err := appendServeLog(cfg, line); err != nil {
		fmt.Fprintln(stderr, line)
	}
	for _, f := range markers {
		if os.MkdirAll(filepath.Dir(f), 0o755) == nil &&
			os.WriteFile(f, []byte(env.Get(agykind.VarOwnConversation)+"\n"), 0o600) == nil {
			break
		}
	}
}

// rootWarnFiles are slot's agy-root-warn marker files: one in the state root beside each place its inbox record
// may be (the main checkout's, then its session worktree's).
func rootWarnFiles(cfg *config.Config, slot string) []string {
	name := "agy-no-root-" + strings.ReplaceAll(slot, "/", ".")
	seen := map[string]bool{}
	var out []string
	for _, inbox := range project.InboxFiles(cfg, slot) {
		f := filepath.Join(filepath.Dir(inbox), "..", name)
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// appendServeLog appends line to the project's serve.log (service.ServeLog).
func appendServeLog(cfg *config.Config, line string) error {
	log := service.ServeLog(cfg.Root)
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, line)
	return err
}

// agyHook answers `obor kind agy hook` (agy's .agents/hooks.json runs it): agy's event on stdin, agy's answer on
// stdout, exit 0. obor's hook runs in process (hookRun), and the project rule is the guard's (project.InProject), so a
// repository nested in an obor project is its own.
func agyHook(stdin io.Reader, stdout, stderr io.Writer) int {
	run := func(name string, event []byte) ([]byte, []byte, int, error) {
		return inProcessHook([]string{name}, event, agykind.HookTimeout)
	}
	return agykind.RunHook(stdin, stdout, stderr, run, project.InProject)
}

// codexHook answers `obor kind codex hook` (the -c hooks of every Codex start run it): each wait the event on stdin gives
// (cxkind.WaitEvents) goes to serve as obor hook wait's. The SessionStart of an agent of the project is answered with its
// role's agents.ShowLine alone (no guard.SessionStart, nothing recorded or sent). A lead's own UserPromptSubmit and Stop are
// answered as obor hook user-prompt-submit and stop answer them, in the JSON Codex reads as Claude Code does: the lines
// waiting for the lead. Every other event and role prints nothing. It exits 0 whatever happens: Codex goes on as with no
// hook.
func codexHook(stdin io.Reader, stdout, stderr io.Writer) int {
	input, _ := io.ReadAll(stdin)
	for _, w := range cxkind.WaitEvents(input) {
		if b, err := json.Marshal(w); err == nil {
			waitHook(b, project.OSEnv, "")
		}
	}
	var ev struct {
		Name  string `json:"hook_event_name"`
		Cwd   string `json:"cwd"`
		Agent string `json:"agent_id"` // a subagent's event: the lines are the main agent's own
	}
	if json.Unmarshal(input, &ev) != nil || ev.Agent != "" {
		return 0
	}
	agent, role := agentAt(ev.Cwd, project.OSEnv)
	switch {
	case ev.Name == "SessionStart" && agent != "":
		_, _ = stdout.Write(cxkind.SessionContext(agents.ShowLine(role)))
	case ev.Name == "UserPromptSubmit" && role == "lead":
		guard.UserPromptSubmit(input, project.OSEnv, stdout, leadLines, nil)
	case ev.Name == "Stop" && role == "lead":
		guard.Stop(input, project.OSEnv, stdout, stderr, leadLines)
	}
	return 0
}

// agentAt is the agent name and the role of the session with env in cwd (project.SelfAgent, project.DetectRole): "" and
// "" outside a running obor project or with a config that does not load, agent "" for a session that is no agent of it.
func agentAt(cwd string, env project.Env) (agent, role string) {
	repo := project.Running(cwd)
	if repo == nil {
		return "", ""
	}
	cfg, _, err := config.LoadHook(repo.Root)
	if err != nil {
		return "", ""
	}
	r := project.DetectRole(repo, cfg, env)
	return project.SelfAgent(cfg, r), r.Role
}

// codexGuard answers `obor kind codex hook guard`, the guard group of every Codex start: Codex's PreToolUse event on
// stdin, a deny on stdout, nothing to allow (cxkind.Guard), obor's hook in process. An event it cannot read exits 1: the
// group's onFailure refuses the call.
func codexGuard(stdin io.Reader, stdout io.Writer) int {
	input, err := io.ReadAll(stdin)
	if err != nil {
		return 1
	}
	dir, _ := os.Getwd()
	run := func(event []byte) ([]byte, int, error) {
		_, errOut, code, err := inProcessHook([]string{"pre-tool-use"}, event, cxkind.GuardTimeout)
		return errOut, code, err
	}
	if _, err := stdout.Write(cxkind.Guard(input, dir, run, project.InProject)); err != nil {
		return 1
	}
	return 0
}

// inProcessHook is `obor hook args…` with event on stdin: its stdout, its stderr and its exit code; err when it did
// not answer within timeout, the transport's deny naming it as a run that failed. A panic is that failed run too (a
// process would exit non-zero), never the transport's own.
func inProcessHook(args []string, event []byte, timeout time.Duration) (out, errOut []byte, code int, err error) {
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		code := 0
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(&stderr, "panic: %v\n", r)
				code = 2
			}
			done <- code
		}()
		code = hookRun(args, bytes.NewReader(event), &stdout, &stderr)
	}()
	select {
	case code = <-done:
		return stdout.Bytes(), stderr.Bytes(), code, nil
	case <-time.After(timeout):
		return nil, nil, -1, fmt.Errorf("no answer within %s", timeout)
	}
}
