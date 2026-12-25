package plugin

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/project"
)

// Timeouts bound each call (start, turn and the per-poll ones short; describe and install longer): a slow plugin is an
// error naming the kind and the call, never a hang.
// "context" is turn's what: context, which runs inside a lead's hook (project.ContextOf).
var Timeouts = map[string]time.Duration{
	"describe": 10 * time.Second, "install": 30 * time.Second,
	"start": 5 * time.Second, "not-ready": 2 * time.Second, "turn": 5 * time.Second, "deliver": 3 * time.Second,
	"project-warnings": 5 * time.Second, "install-check": 2 * time.Second, "context": time.Second,
	"mcp-lane": 2 * time.Second, "efforts": 10 * time.Second, "dialog": 2 * time.Second, "no-input": 2 * time.Second,
	"release-claims": 15 * time.Second, "release-orphan-claims": 15 * time.Second, "delete-session": 30 * time.Second,
}

// Log receives the failures of the calls whose agents.Kind method returns no error (not-ready aside: its failure is
// the reason a start waits): turn's and deliver's, so a broken plugin is seen, not only read as "no turn"; and a
// start's warnings, the notes of a start it made without a check it wanted.
var Log io.Writer = os.Stderr

// replyMax bounds a reply (a turn's tail is the biggest request; a reply is small).
const replyMax = 4 << 20

// run is one call: req (its fields beside version and call) as JSON on the command's stdin, call as its one argument,
// its stdout one JSON reply decoded into reply. The command runs as its own process group under the call's timeout. An
// error names the kind and the call: a timeout, a non-zero exit (with its stderr's first line), a reply that does not
// parse, names another version, or carries error. A kind answered in process (Local) gets the same request from its
// handler, no process: its error, or a panic, is the call's.
func (k *Kind) run(call string, req map[string]any, reply any) error {
	return k.runWithin(call, Timeouts[call], req, reply)
}

// runWithin is run under the timeout limit.
func (k *Kind) runWithin(call string, limit time.Duration, req map[string]any, reply any) error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("kind %s: %s: %s", k.name, call, fmt.Sprintf(format, a...))
	}
	body := map[string]any{"version": Version, "call": call}
	for key, v := range req {
		body[key] = v
	}
	in, err := json.Marshal(body)
	if err != nil {
		return fail("request: %v", err)
	}
	if k.local != nil {
		out, err := callLocal(k.local, call, in)
		if err != nil {
			return fail("%v", err)
		}
		return decode(out, reply, fail)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.command, call)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), &stdout, &stderr
	cleanup := project.Group(cmd)
	err = cmd.Run()
	cleanup()
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fail("no reply within %s", limit)
	case errors.As(err, &ee):
		why, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if why == "" {
			why = "no stderr"
		}
		return fail("exit %d: %s", ee.ExitCode(), why)
	case err != nil:
		return fail("%v", err)
	case stdout.Len() > replyMax:
		return fail("a reply over %d bytes", replyMax)
	}
	return decode(stdout.Bytes(), reply, fail)
}

// callLocal is h's reply to call's request in; a panic in h is the call's error (a binary's non-zero exit), so a broken
// handler fails its call, never the process that runs it.
func callLocal(h Handler, call string, in []byte) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	return h(call, in)
}

// decode is the reply out into reply: an error (fail's) when it does not parse, names no or another version, or carries
// error.
func decode(out []byte, reply any, fail func(string, ...any) error) error {
	var env struct {
		Version *int   `json:"version"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		return fail("malformed reply: %v", err)
	}
	switch {
	case env.Version == nil:
		return fail("the reply names no version")
	case *env.Version != Version:
		return fail("reply version %d, obor speaks %d", *env.Version, Version)
	case env.Error != "":
		return fail("%s", env.Error)
	}
	if err := json.Unmarshal(out, reply); err != nil {
		return fail("malformed reply: %v", err)
	}
	return nil
}

// snapshot is env's values of the variables the manifest names (nil env: this process's).
func snapshot(m *manifest, env func(string) string) map[string]string {
	if env == nil {
		env = os.Getenv
	}
	out := map[string]string{}
	for _, v := range m.Env {
		out[v] = env(v)
	}
	return out
}

// startReply is start's reply: the argv after the binary, the start's own env, the files obor writes into the state
// dir first, whose paths replace each {file:<name>} in args and env values, and the lines the start has logged (its
// notes on what it could not check: no failure).
type startReply struct {
	Args     []string          `json:"args"`
	Env      map[string]string `json:"env"`
	Warnings []string          `json:"warnings"`
	Files    []struct {
		Name  string `json:"name"`
		Bytes string `json:"bytes"`
	} `json:"files"`
}

// startArgs is start's args as the kind reads them: in.Args, with in.RoleArgs appended for a kind whose manifest does
// not name role_args (a kind that knows no such field takes the role's flags as part of its args).
func startArgs(m *manifest, in agents.Start) []string {
	if m.RoleArgs {
		return in.Args
	}
	return append(slices.Clone(in.Args), in.RoleArgs...)
}

// start runs start with in as data (closure 1: the command reads a file itself; closure 2: the reply's files). An env
// var the reply gives a value is one of the manifest's vars; one it names empty is a var this start clears from the
// pane's shell, the manifest's vars or not.
func (k *Kind) start(in agents.Start) (startReply, error) {
	m, err := k.manifest()
	if err != nil {
		return startReply{}, err
	}
	req := map[string]any{"env": snapshot(m, in.Env), "kit": in.Kit, "args": startArgs(m, in), "role_args": in.RoleArgs,
		"settings": in.Settings, "resume": in.Resume, "prompt": in.Prompt, "name": in.Name, "effort": in.Effort,
		"strict_mcp": in.StrictMCP, "trim_user": in.TrimUser, "no_subagents": in.NoSubagents, "check": in.Check,
		"session": in.Session, "agent": in.Agent, "write_dirs": in.WriteDirs, "dir": in.Dir, "root": in.Root,
		"probe_dir": in.ProbeDir}
	var r startReply
	if err := k.run("start", req, &r); err != nil {
		return startReply{}, err
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(Log, "obor: kind %s: start: %s\n", k.name, w)
	}
	for v, val := range r.Env {
		if val != "" && !slices.Contains(m.Vars, v) {
			return startReply{}, fmt.Errorf("kind %s: start: env %s is not among the manifest's vars", k.name, v)
		}
	}
	write := in.WriteState
	if write == nil {
		write = k.writeState
	}
	paths := map[string]string{}
	for _, f := range r.Files {
		if !filepath.IsLocal(f.Name) {
			return startReply{}, fmt.Errorf("kind %s: start: file %q is no name in the state dir", k.name, f.Name)
		}
		p, err := write(f.Name, []byte(f.Bytes))
		if err != nil {
			return startReply{}, fmt.Errorf("kind %s: start: file %s: %v", k.name, f.Name, err)
		}
		paths["{file:"+f.Name+"}"] = p
	}
	sub := func(s string) string {
		for ph, p := range paths {
			s = strings.ReplaceAll(s, ph, p)
		}
		return s
	}
	for i, a := range r.Args {
		r.Args[i] = sub(a)
	}
	for v, val := range r.Env {
		r.Env[v] = sub(val)
	}
	if r.Args == nil {
		r.Args = []string{}
	}
	return r, nil
}

// writeState is a start file written as name in k's state dir (project.StateWriter's), when the caller gives no
// WriteState.
func (k *Kind) writeState(name string, data []byte) (string, error) {
	if k.stateDir == "" {
		return "", errors.New("no state dir to write it to")
	}
	path := filepath.Join(k.stateDir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, project.WriteAtomic(path, data)
}

// StartWhole is one start (agents.Whole): one start call with the complete start, its argv, env and files
// applied together.
func (k *Kind) StartWhole(in agents.Start) (agents.Launch, error) {
	r, err := k.start(in)
	if err != nil {
		return agents.Launch{}, err
	}
	return agents.Launch{Args: r.Args, Env: r.Env}, nil
}

// CheckEffort (agents.ArgsChecker) is why args cannot carry effort: a start of the args and effort alone, its reply's
// error (an effort that needs an arg the args lack: OpenCode's model id); its files are not written. check tells the
// kind this start is no launch, so a kind that reads its CLI's live data (agy's `agy models`) answers without running
// it.
func (k *Kind) CheckEffort(args []string, effort string) error {
	if _, err := k.manifest(); err != nil {
		return err
	}
	var r startReply
	return k.run("start", map[string]any{"args": args, "effort": effort, "check": true}, &r)
}

// EffortList (agents.EffortLister) runs efforts {model, args} for a manifest with efforts_call: the list the kind's CLI
// states for that start, where it came from and a warning (no list: any effort passes). A failed call is no list,
// its error the warning. ok false: the manifest names no efforts_call, its efforts stand.
func (k *Kind) EffortList(model string, args []string) (agents.EffortList, bool) {
	if m := k.cached(); m == nil || !m.EffortsCall {
		return agents.EffortList{}, false
	}
	var r struct {
		Efforts []string `json:"efforts"`
		Source  string   `json:"source"`
		Warning string   `json:"warning"`
	}
	_, err := k.manifest()
	if err == nil {
		err = k.run("efforts", map[string]any{"model": model, "args": args}, &r)
	}
	if err != nil {
		return agents.EffortList{Warning: fmt.Sprintf("could not read the efforts %s takes (%v)", k.name, err)}, true
	}
	return agents.EffortList{List: r.Efforts, Source: r.Source, Warning: r.Warning}, true
}

// ProjectWarnings (agents.ProjectChecker) runs project-warnings {dir} for a manifest with project_warnings (the kind
// reads the files itself: read is unused); a failed call is its one warning.
func (k *Kind) ProjectWarnings(dir string, _ agents.ReadFile) []string {
	if m := k.cached(); m == nil || !m.ProjectWarnings {
		return nil
	}
	if _, err := k.manifest(); err != nil {
		return []string{err.Error()}
	}
	var r struct {
		Warnings []string `json:"warnings"`
	}
	if err := k.run("project-warnings", map[string]any{"dir": dir}, &r); err != nil {
		return []string{err.Error()}
	}
	return r.Warnings
}

// releaseClaims runs one claim-release call (release-claims or release-orphan-claims) with req: a kind whose
// manifest names no claim_release runs nothing and releases nothing. The reply's released ids and warning come
// back; a failed call (or no manifest) is the warning, never an error up: a claim not released is said, not the
// stop's or serve's failure.
func (k *Kind) releaseClaims(call string, req map[string]any) (released []string, left int, warning string) {
	if m := k.cached(); m == nil || !m.ClaimRelease {
		return nil, 0, ""
	}
	if _, err := k.manifest(); err != nil {
		return nil, 0, err.Error()
	}
	var r struct {
		Released []string `json:"released"`
		Left     int      `json:"left"`
		Warning  string   `json:"warning"`
	}
	if err := k.run(call, req, &r); err != nil {
		return nil, 0, err.Error()
	}
	return r.Released, r.Left, r.Warning
}

// ReleaseClaims (agents.ClaimReleaser) runs release-claims {env, ids}: the kind clears its database's claim on
// each of ids (the sessions stay).
func (k *Kind) ReleaseClaims(env func(string) string, ids []string) (released []string, warning string) {
	m := k.cached()
	if m == nil || !m.ClaimRelease {
		return nil, ""
	}
	r, _, w := k.releaseClaims("release-claims", map[string]any{"env": snapshot(m, env), "ids": ids})
	return r, w
}

// ReleaseOrphanClaims (agents.ClaimReleaser) runs release-orphan-claims {env, recorded, keep}: the kind
// clears the claims of the recorded ids (this project's session facts for the kind) that keep (the live
// panes' agents' session ids) does not name, and counts the claimed sessions no recorded id named (left).
func (k *Kind) ReleaseOrphanClaims(env func(string) string, recorded, keep []string) (released []string, left int, warning string) {
	m := k.cached()
	if m == nil || !m.ClaimRelease {
		return nil, 0, ""
	}
	return k.releaseClaims("release-orphan-claims", map[string]any{"env": snapshot(m, env), "recorded": recorded, "keep": keep})
}

// DeleteSession (agents.SessionDeleter) runs delete-session {env, id, transcript, scratch}: the kind deletes that
// saved session of its CLI (one already gone is a success). A kind whose manifest names no session_delete runs
// nothing: its error says so (obor checks HasSessionDelete first). The reply's said line comes back; a failed call is
// the error. scratch is the session's scratch folder ("" none, or kept by obor because another session still names
// it); a kind that has none ignores it.
func (k *Kind) DeleteSession(env func(string) string, ref agents.SessionRef) (string, error) {
	m := k.cached()
	if m == nil || !m.SessionDelete {
		return "", fmt.Errorf("kind %s: no delete-session call", k.name)
	}
	var r struct {
		Said string `json:"said"`
	}
	if err := k.run("delete-session", map[string]any{"env": snapshot(m, env), "id": ref.ID,
		"transcript": ref.Transcript, "scratch": ref.Scratch}, &r); err != nil {
		return "", err
	}
	return r.Said, nil
}

// HasSessionDelete: the kind's manifest says it answers delete-session (false: no manifest read, or none).
func (k *Kind) HasSessionDelete() bool {
	m := k.cached()
	return m != nil && m.SessionDelete
}

// NotReady is the manifest's pattern's reason when it matches the screen, or not-ready's why; a failed call is the
// reason (the start waits, then says it).
func (k *Kind) NotReady(screen string) string {
	m := k.cached()
	switch {
	case m == nil || m.NotReady == nil:
		return ""
	case m.notReady != nil:
		if !m.notReady.MatchString(screen) {
			return ""
		}
		return cmp.Or(m.NotReady.Why, "not ready ("+m.NotReady.Pattern+" on the screen)")
	}
	var r struct {
		Why string `json:"why"`
	}
	if _, err := k.manifest(); err != nil {
		return err.Error()
	}
	if err := k.run("not-ready", map[string]any{"screen": screen}, &r); err != nil {
		return err.Error()
	}
	return r.Why
}

// quarantined are the manifest's install_files beside the kind's program on h's PATH (symlinks followed) that carry
// com.apple.quarantine, each with its flags, in install_files' order: on macOS alone (nil elsewhere, with no
// install_files, or no program on the PATH).
func (k *Kind) quarantined(h agents.InstallHost) []map[string]any {
	m := k.cached()
	if m == nil || len(m.InstallFiles) == 0 || h.GOOS != "darwin" || h.LookPath == nil || h.Quarantine == nil {
		return nil
	}
	bin, err := h.LookPath(agents.Programs(k)[0])
	if err != nil {
		return nil
	}
	if h.Resolve != nil {
		if r, err := h.Resolve(bin); err == nil {
			bin = r
		}
	}
	var out []map[string]any
	for _, f := range m.InstallFiles {
		p := filepath.Join(filepath.Dir(bin), f)
		if flags, ok := h.Quarantine(p); ok {
			out = append(out, map[string]any{"path": p, "flags": flags})
		}
	}
	return out
}

// installCheck runs install-check {files} for the quarantined install files (quarantined): the kind's warnings for
// obor setup mcp and its refusal of a start ("" the start may go ahead). No file quarantined: no call, nothing. A failed
// call is the one warning and the refusal (a quarantined install obor cannot have checked).
func (k *Kind) installCheck(h agents.InstallHost) (warnings []string, refusal string) {
	files := k.quarantined(h)
	if len(files) == 0 {
		return nil, ""
	}
	if _, err := k.manifest(); err != nil {
		return []string{err.Error()}, err.Error()
	}
	var r struct {
		Warnings []string `json:"warnings"`
		Refusal  string   `json:"refusal"`
	}
	if err := k.run("install-check", map[string]any{"files": files}, &r); err != nil {
		return []string{err.Error()}, err.Error()
	}
	return r.Warnings, r.Refusal
}

// InstallWarnings (agents.InstallChecker) are install-check's warnings on h's install of the kind.
func (k *Kind) InstallWarnings(h agents.InstallHost) []string {
	w, _ := k.installCheck(h)
	return w
}

// StartRefusal (agents.StartChecker) is install-check's refusal of a start on h ("" the start may go ahead).
func (k *Kind) StartRefusal(h agents.InstallHost) string {
	_, r := k.installCheck(h)
	return r
}

// installReply is install's reply: the MCP registration as data, and the hooks entry a kind's hooks need in a file of
// the project; setup checks them. A reply that asks for a user-config install (mcp.where "config", a plugin link under
// ~/) is refused: a kind registers per launch or through the project's files, and installs nothing under ~/. A where
// "project" reply names a file of the project (path relative to its root, which the request gives as root).
type installReply struct {
	MCP    registrationReply `json:"mcp"`
	Hooks  registrationReply `json:"hooks"`
	Plugin json.RawMessage   `json:"plugin"` // removed: any non-null value is refused
}

// registrationReply is one registration of install's reply.
type registrationReply struct {
	Where    string         `json:"where"`
	Path     string         `json:"path"`
	Key      []string       `json:"key"`
	Entry    map[string]any `json:"entry"`
	Unpinned map[string]any `json:"unpinned"`
}

// InstallErr runs install {kit, root, env}; the registration's Lane is the manifest's mcp_lane (closure 3 as data). A
// where "project" registration's Path is its file under root (no root: the path as the reply names it, relative to a
// project's root), refused when the reply's path leaves the project (an absolute path, ..) or names no key or entry.
// The reply's hooks are where "project" or none.
func (k *Kind) InstallErr(kit, root string, env func(string) string) (agents.Install, error) {
	m, err := k.manifest()
	if err != nil {
		return failedInstall(err), err
	}
	var r installReply
	if err := k.run("install", map[string]any{"kit": kit, "root": root, "env": snapshot(m, env)}, &r); err != nil {
		return failedInstall(err), err
	}
	var refused error
	switch {
	case r.MCP.Where == "config":
		refused = fmt.Errorf("kind %s: install: mcp.where %q: a kind registers per launch or through the project's files",
			k.name, r.MCP.Where)
	case len(r.Plugin) > 0 && string(r.Plugin) != "null":
		refused = fmt.Errorf("kind %s: install: a plugin link: a kind installs nothing under ~/", k.name)
	case !slices.Contains([]string{agents.Manifest, agents.PerStart, agents.Project}, r.MCP.Where):
		refused = fmt.Errorf("kind %s: install: mcp.where %q is none of %s, %s, %s", k.name, r.MCP.Where,
			agents.Manifest, agents.PerStart, agents.Project)
	case r.Hooks.Where != "" && r.Hooks.Where != agents.Project:
		refused = fmt.Errorf("kind %s: install: hooks.where %q: a kind's hooks entry is a file of the project (%s)",
			k.name, r.Hooks.Where, agents.Project)
	}
	mcpPath, hooksPath := r.MCP.Path, r.Hooks.Path
	if refused == nil && r.MCP.Where == agents.Project {
		mcpPath, refused = k.projectPath("mcp", r.MCP, root)
	}
	if refused == nil && r.Hooks.Where == agents.Project {
		hooksPath, refused = k.projectPath("hooks", r.Hooks, root)
	}
	if refused != nil {
		return failedInstall(refused), refused
	}
	in := agents.Install{MCP: agents.MCPRegistration{Where: r.MCP.Where, Path: mcpPath,
		Key: r.MCP.Key, Entry: r.MCP.Entry, Unpinned: r.MCP.Unpinned, Lane: k.lane(m.MCPLane, kit)}}
	if r.Hooks.Where == agents.Project {
		in.Hooks = agents.MCPRegistration{Where: agents.Project, Path: hooksPath, Key: r.Hooks.Key, Entry: r.Hooks.Entry}
	}
	return in, nil
}

// lane is the registration's Lane (closure 3 as data): the manifest's mcp_lane, {kit} in its how the kit, or with call
// mcp-lane {kit, args} per call (the kind reads a file an arg names itself); a failed call is its how, not registered.
func (k *Kind) lane(l MCPLane, kit string) func([]string, agents.ReadFile) (string, bool, bool) {
	if !l.Call {
		how := strings.ReplaceAll(l.How, "{kit}", kit)
		return func([]string, agents.ReadFile) (string, bool, bool) { return how, l.Registered, l.Static }
	}
	return func(args []string, _ agents.ReadFile) (string, bool, bool) {
		var r struct {
			How        string `json:"how"`
			Registered bool   `json:"registered"`
			Static     bool   `json:"static"`
		}
		if _, err := k.manifest(); err != nil {
			return err.Error(), false, false
		}
		if err := k.run("mcp-lane", map[string]any{"kit": kit, "args": args}, &r); err != nil {
			return err.Error(), false, false
		}
		return r.How, r.Registered, r.Static
	}
}

// projectPath is the file of the project a where "project" registration r (install's field) names: under root, or
// as named with no root; refused when its path leaves the project or it names no key or entry.
func (k *Kind) projectPath(field string, r registrationReply, root string) (string, error) {
	switch {
	case !filepath.IsLocal(r.Path):
		return "", fmt.Errorf("kind %s: install: %s.path %q is no file of the project (a path relative to its root)",
			k.name, field, r.Path)
	case len(r.Key) == 0 || r.Entry == nil:
		return "", fmt.Errorf("kind %s: install: %s.where %q names no key or entry", k.name, field, r.Where)
	case root != "":
		return filepath.Join(root, r.Path), nil
	}
	return r.Path, nil
}

// failedInstall is an install that failed with err: nothing registered, Lane saying why.
func failedInstall(err error) agents.Install {
	return agents.Install{MCP: agents.MCPRegistration{Where: agents.PerStart,
		Lane: func([]string, agents.ReadFile) (string, bool, bool) { return err.Error(), false, false }}}
}

// Install is InstallErr's registration with no project root (failedInstall when it fails; agents.InstallOf gives
// the error and takes the root).
func (k *Kind) Install(kit string, env func(string) string) agents.Install {
	in, _ := k.InstallErr(kit, "", env)
	return in
}

// turn runs turn with what (last, session, reset or context) and its fields, under turn's timeout (what
// context: the context timeout); a failure goes to Log.
func (k *Kind) turn(what string, req map[string]any, reply any) bool {
	if _, err := k.manifest(); err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return false
	}
	req["what"] = what
	limit := Timeouts["turn"]
	if what == "context" {
		limit = Timeouts["context"]
	}
	if err := k.runWithin("turn", limit, req, reply); err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return false
	}
	return true
}

// parseTime is an RFC 3339 time ("" or unparsable: zero).
func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// LastTurn runs turn {what: last, tail}.
func (k *Kind) LastTurn(tail []byte) (agents.Turn, bool) {
	var r struct {
		OK   bool `json:"ok"`
		Turn struct {
			ID      string `json:"id"`
			Error   string `json:"error"`
			Details string `json:"details"`
			Ended   bool   `json:"ended"`
			Reset   string `json:"reset"`
		} `json:"turn"`
	}
	if !k.turn("last", map[string]any{"tail": string(tail)}, &r) || !r.OK {
		return agents.Turn{}, false
	}
	t := r.Turn
	return agents.Turn{ID: t.ID, Error: t.Error, Details: t.Details, Ended: t.Ended, Reset: parseTime(t.Reset)}, true
}

// Session runs turn {what: session, first}.
func (k *Kind) Session(first []byte) (agents.Session, bool) {
	var r struct {
		OK      bool `json:"ok"`
		Session struct {
			ID      string `json:"id"`
			Cwd     string `json:"cwd"`
			Started string `json:"started"`
		} `json:"session"`
	}
	if !k.turn("session", map[string]any{"first": string(first)}, &r) || !r.OK {
		return agents.Session{}, false
	}
	return agents.Session{ID: r.Session.ID, Cwd: r.Session.Cwd, Started: parseTime(r.Session.Started)}, true
}

// Context runs turn {what: context, tail}.
func (k *Kind) Context(tail []byte) (agents.Context, bool) {
	var r struct {
		OK      bool `json:"ok"`
		Context struct {
			Tokens int    `json:"tokens"`
			At     string `json:"at"`
			TTL    string `json:"ttl"`
		} `json:"context"`
	}
	if !k.turn("context", map[string]any{"tail": string(tail)}, &r) || !r.OK {
		return agents.Context{}, false
	}
	c := r.Context
	return agents.Context{Tokens: c.Tokens, At: parseTime(c.At), TTL: c.TTL}, true
}

// Dialog runs dialog {rows}: the reply's type, free-text choice and typed as the kind gives them
// (agents.DialogOnScreen keeps only a dialog type, and a free-text choice only on a question), ok its ok. A failed call
// is no type, its error to Log.
func (k *Kind) Dialog(rows []string) (agents.ScreenDialog, bool) {
	var r struct {
		OK     bool   `json:"ok"`
		Dialog string `json:"dialog"`
		Free   int    `json:"free"`
		Typed  bool   `json:"typed"`
	}
	if _, err := k.manifest(); err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return agents.ScreenDialog{}, false
	}
	if err := k.run("dialog", map[string]any{"rows": rows}, &r); err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return agents.ScreenDialog{}, false
	}
	if !r.OK {
		return agents.ScreenDialog{}, false
	}
	return agents.ScreenDialog{Type: r.Dialog, Free: r.Free, Typed: r.Typed}, true
}

// NoInput runs no-input {rows}: the reply's why. A failed call is none, its error to Log.
func (k *Kind) NoInput(rows []string) string {
	var r struct {
		Why string `json:"why"`
	}
	_, err := k.manifest()
	if err == nil {
		err = k.run("no-input", map[string]any{"rows": rows}, &r)
	}
	if err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return ""
	}
	return r.Why
}

// Reset runs turn {what: reset, error, details, at}.
func (k *Kind) Reset(errText, details string, at time.Time) (time.Time, bool) {
	var r struct {
		Limited bool   `json:"limited"`
		Reset   string `json:"reset"`
	}
	req := map[string]any{"error": errText, "details": details, "at": at.Format(time.RFC3339)}
	if !k.turn("reset", req, &r) {
		return time.Time{}, false
	}
	return parseTime(r.Reset), r.Limited
}

// Deliver is a typed line for a manifest with typed, else deliver {text, record}; a failure keeps the line queued, the
// failed call's error its Refused (a kind's own send that was refused answers with the reply's error, and a deliver that
// is ok false with the reply's why).
func (k *Kind) Deliver(text string, record []byte) (agents.Delivery, bool) {
	if m := k.cached(); m != nil && m.Typed {
		return agents.Delivery{Typed: true}, true
	}
	if _, err := k.manifest(); err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return agents.Delivery{Refused: err.Error()}, false
	}
	var r struct {
		OK       bool   `json:"ok"`
		Why      string `json:"why"` // ok false: why the record is no inbox
		Delivery struct {
			Typed  bool     `json:"typed"`
			Socket string   `json:"socket"`
			Lines  []string `json:"lines"`
			Sent   bool     `json:"sent"`
		} `json:"delivery"`
	}
	if err := k.run("deliver", map[string]any{"text": text, "record": string(record)}, &r); err != nil {
		fmt.Fprintf(Log, "obor: %v\n", err)
		return agents.Delivery{Refused: err.Error()}, false
	}
	d := agents.Delivery{Typed: r.Delivery.Typed, Socket: r.Delivery.Socket, Lines: r.Delivery.Lines, Sent: r.Delivery.Sent}
	if !r.OK {
		d.Refused = r.Why
	}
	return d, r.OK
}
