package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/internal/app/wire"
	"obor/internal/help"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/testkit"
)

// oborBin is the binary under test, built once by TestMain.
var oborBin string

// afterRun are the cleanups of fixtures a test file builds once per binary (set before the tests run or under their
// own sync.Once, run by TestMain after the last test).
var afterRun []func()
var afterRunMu sync.Mutex

// afterAll adds f to afterRun, safe for a fixture a sync.Once builds while parallel tests run.
func afterAll(f func()) {
	afterRunMu.Lock()
	afterRun = append(afterRun, f)
	afterRunMu.Unlock()
}

func TestMain(m *testing.M) {
	testkit.Isolate()
	// No test in this process asks a real user manager: a linux job here meets no systemd (the no-manager
	// backend), as a host with none would. The binary the tests run is another process: on linux it asks the
	// host's user manager itself.
	service.ExecSystemctl = func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("systemctl: no user manager in cmd/obor's tests")
	}
	dir, err := os.MkdirTemp("", "obor-bin")
	if err != nil {
		panic(err)
	}
	oborBin = filepath.Join(dir, "obor")
	// -buildvcs=false: VCS stamping runs git, and the unit tier starts none.
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", oborBin, ".").CombinedOutput(); err != nil {
		panic("go build: " + err.Error() + "\n" + string(out))
	}
	code := testkit.Run(m) // removes the project template testkit.New copies
	for _, f := range afterRun {
		f()
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

func build(t *testing.T) string { return oborBin }

// waitFor polls cond for up to a minute. Detached commands and herdr over a socket are slow on a loaded machine: the
// gate's parallel packages took one past 15 s (a budget breach).
func waitFor(cond func() bool) bool {
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

// callDown is the environment of a call to a serve that is not running: every deadline is 0.2 s, so the call's
// retries end at once, not after the deadline table's 15 s.
const callDown = "OBOR_CALL_DEADLINE=0.2"

// run is the binary in dir with env added: its exit code, stdout and stderr. The command is killed after 60 s (and
// WaitDelay, in case a grandchild holds the pipes) so a hang names the command instead of costing go test's timeout.
func run(t *testing.T, dir string, env []string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, oborBin, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("obor %q hung > 60s in %s; stderr so far: %q", args, dir, stderr.String())
	}
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, stdout.String(), stderr.String()
}

func TestExitCodes(t *testing.T) {
	bin := build(t)
	for _, c := range []struct {
		args []string
		rc   int
	}{{nil, 2}, {[]string{"no-such"}, 2}, {[]string{"help"}, 0}, {[]string{"hook", "noop"}, 0}, {[]string{"hook"}, 2}} {
		err := exec.Command(bin, c.args...).Run()
		rc := 0
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		}
		if rc != c.rc {
			t.Errorf("obor %v: exit %d, want %d", c.args, rc, c.rc)
		}
	}
	// Outside a git repository: TestExitCodesOutsideARepo (main_integration_test.go: project.Find asks git there).
}

// `obor … | head` with the reader gone: the buffered writer's flush gets EPIPE → exit 0, nothing on stderr.
func TestClosedStdoutExitsZeroQuietly(t *testing.T) {
	bin := build(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	var stderr bytes.Buffer
	cmd := exec.Command(bin, "help")
	cmd.Stdout, cmd.Stderr = w, &stderr
	err = cmd.Run()
	w.Close()
	if err != nil || stderr.Len() != 0 {
		t.Errorf("closed stdout: %v, stderr %q; want exit 0 and no stderr", err, stderr.String())
	}
}

func TestVersionPrintsBuildAndPaths(t *testing.T) {
	bin := build(t)
	// a kit's own dist/obor is self-describing (no "dev build" word); a fetched release names the kit and source.
	for _, c := range []struct{ source, want string }{
		{"pinned", "obor dev (" + bin + ", kit /kit, pinned)\n"},
		{"dev build", "obor dev (" + bin + ")\n"},
	} {
		cmd := exec.Command(bin, "version")
		cmd.Env = append(os.Environ(), "OBOR_PLUGIN_ROOT=/kit", "OBOR_VERSION_SOURCE="+c.source)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("obor version (source %q): %v", c.source, err)
		}
		if string(out) != c.want {
			t.Errorf("obor version (source %q) = %q, want %q", c.source, out, c.want)
		}
	}
}

// `obor has` is the capability check hooks and the shim run before trusting a binary: 0 implemented, 1 not,
// 2 a usage error, never any output. The table calls has; the binary runs one row per exit code (main's `has` case
// passes the arguments and the code through).
func TestHas(t *testing.T) {
	for _, c := range []struct {
		args []string
		rc   int
	}{
		{[]string{"hook", "pre-tool-use"}, 0}, {[]string{"hook", "noop"}, 0}, {[]string{"hook"}, 0},
		{[]string{"hook", "stop"}, 0}, {[]string{"hook", "session-start"}, 0},
		{[]string{"hook", "user-prompt-submit"}, 0}, {[]string{"hook", "stop-failure"}, 0},
		{[]string{"hook", "wait"}, 0},
		{[]string{"dispatch"}, 0}, {[]string{"drop"}, 0}, {[]string{"sendback"}, 1},
		{[]string{"status"}, 0}, {[]string{"restart"}, 0}, {[]string{"version"}, 0}, {[]string{"config", "get"}, 0},
		{[]string{"send"}, 0}, {[]string{"brief"}, 0}, {[]string{"tell"}, 1}, {[]string{"inbox"}, 1},
		{[]string{"flakes"}, 0}, {[]string{"web", "open"}, 0},
		{[]string{"monitor"}, 1}, {[]string{"setup", "monitor"}, 1}, // obor monitor is no subcommand; the setup step is unknown too
		{[]string{"plugin"}, 0}, {[]string{"plugin", "restore"}, 1}, // plugin is this kit's machine-wide plugin commands
		{[]string{"setup", "migrate"}, 1}, // no migration step
		{[]string{"merge"}, 1},            // obor serve merges
		{[]string{"hook", "no-such"}, 1}, {[]string{"no-such"}, 1}, {[]string{"status", "x"}, 1},
		{nil, 2}, {[]string{"hook", "noop", "x"}, 2},
	} {
		if rc := has(c.args); rc != c.rc {
			t.Errorf("has %v = %d, want %d", c.args, rc, c.rc)
		}
	}
	for _, c := range []struct {
		args []string
		rc   int
	}{{[]string{"has", "hook", "noop"}, 0}, {[]string{"has", "sendback"}, 1}, {[]string{"has"}, 2}} {
		rc, stdout, stderr := run(t, t.TempDir(), nil, c.args...)
		if rc != c.rc || stdout != "" || stderr != "" {
			t.Errorf("obor %v: exit %d, stdout %q, stderr %q; want exit %d, no output", c.args, rc, stdout, stderr, c.rc)
		}
	}
}

// callCmd runs a command's function in this process with out captured: its exit code and what it wrote. For the rows
// of a command's argument check (usage, a refused flag), which end before the command reads its directory or
// environment. It swaps the package's one writer, so the test calling it is not parallel (a parallel test resumes
// only after the sequential ones end).
func callCmd(t *testing.T, cmd func([]string) int, args ...string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	outMu.Lock()
	prev := out
	out = bufio.NewWriter(&buf)
	outMu.Unlock()
	defer func() {
		outMu.Lock()
		out = prev
		outMu.Unlock()
	}()
	rc := cmd(args)
	outMu.Lock()
	defer outMu.Unlock()
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	return rc, buf.String()
}

// obor monitor and obor merge are unknown subcommands (obor status and obor web remain; obor serve's merge loop is the
// only merger): exit 2 and the same error every command this binary lacks gets.
func TestMonitorIsUnknown(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"monitor"}, {"monitor", "--json"}, {"merge"}} {
		rc, stdout, stderr := run(t, t.TempDir(), nil, args...)
		if rc != 2 || stdout != "" || stderr != "obor: unknown subcommand: "+args[0]+"\n" {
			t.Errorf("obor %q: exit %d, stdout %q, stderr %q; want exit 2, no stdout and the unknown subcommand there",
				args, rc, stdout, stderr)
		}
	}
}

// The PreToolUse hook's deny: exit 2 and one line "obor: <reason>" on stderr, nothing on stdout; allow: exit 0, silent.
func TestPreToolUseDenyIsOneOborLine(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	hook := func(cmd string) (int, string, string) {
		in, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": p.Root, "tool_input": map[string]string{"command": cmd}})
		c := exec.Command(oborBin, "hook", "pre-tool-use")
		c.Stdin = bytes.NewReader(in)
		var stdout, stderr bytes.Buffer
		c.Stdout, c.Stderr = &stdout, &stderr
		err := c.Run()
		rc := 0
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		}
		return rc, stdout.String(), stderr.String()
	}
	if rc, stdout, stderr := hook("git push"); rc != 2 || stdout != "" || !strings.HasPrefix(stderr, "obor: git push is blocked") ||
		strings.Count(stderr, "\n") != 1 {
		t.Errorf("deny: exit %d, %q %q", rc, stdout, stderr)
	}
	if rc, stdout, stderr := hook("git status"); rc != 0 || stdout+stderr != "" {
		t.Errorf("allow: exit %d, %q %q", rc, stdout, stderr)
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

// dispatched is the subcommands main's switch on sub dispatches (its case strings; -h and --help are help's aliases).
func dispatched(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	ast.Inspect(f, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		if id, ok := sw.Tag.(*ast.Ident); !ok || id.Name != "sub" {
			return true
		}
		for _, st := range sw.Body.List {
			for _, e := range st.(*ast.CaseClause).List {
				lit, ok := e.(*ast.BasicLit)
				if !ok {
					t.Fatalf("main.go: a case of the switch on sub is not a string literal: %T", e)
				}
				s, _ := strconv.Unquote(lit.Value)
				if !strings.HasPrefix(s, "-") {
					names = append(names, s)
				}
			}
		}
		return false
	})
	return names
}

// every subcommand main dispatches has a row in help.Commands and every row is dispatched: a removed command
// cannot stay listed, a new one cannot be missing. Each row's group is one of help.Groups and its usage names it.
func TestHelpTableMatchesDispatch(t *testing.T) {
	t.Parallel()
	got := dispatched(t)
	for _, want := range []string{"help", "whoami", "hook", "version"} {
		if !slices.Contains(got, want) {
			t.Fatalf("precondition: main.go's dispatch %v lacks %q", got, want)
		}
	}
	rows := map[string]bool{}
	for _, c := range help.Commands {
		if rows[c.Name] {
			t.Errorf("help.Commands lists %q twice", c.Name)
		}
		rows[c.Name] = true
		if !slices.Contains(got, c.Name) {
			t.Errorf("help.Commands lists %q, which main.go does not dispatch", c.Name)
		}
		if !slices.Contains(help.Groups, c.Group) {
			t.Errorf("%s: group %q is not one of %v", c.Name, c.Group, help.Groups)
		}
		if !strings.HasPrefix(c.Usage, "obor "+c.Name) || c.Desc == "" {
			t.Errorf("%s: usage %q (want it to start with obor %s), desc %q", c.Name, c.Usage, c.Name, c.Desc)
		}
	}
	for _, name := range got {
		if !rows[name] {
			t.Errorf("main.go dispatches %q, which help.Commands does not list", name)
		}
	}
}

// one usage source. Every command row and step resolves through help.Usage to a line that names it, and no
// cmd/obor file spells a usage line out: a new one would drift from the table obor help prints.
func TestUsageLinesComeFromHelp(t *testing.T) {
	t.Parallel()
	for _, c := range help.Commands {
		got := help.Usage(c.Name)
		if got != "usage: "+c.Usage || !strings.HasPrefix(got, "usage: obor "+c.Name) {
			t.Errorf("%s: help.Usage = %q, want usage: %s", c.Name, got, c.Usage)
		}
	}
	for name := range help.Steps {
		cmd, _, _ := strings.Cut(name, " ")
		if !slices.ContainsFunc(help.Commands, func(c help.Command) bool { return c.Name == cmd }) {
			t.Errorf("help.Steps names %q, whose command is not in help.Commands", name)
		}
		if got := help.Usage(name); !strings.HasPrefix(got, "usage: obor "+name) {
			t.Errorf("%s: help.Usage = %q", name, got)
		}
	}
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			files = append(files, n)
		}
	}
	if len(files) < 10 {
		t.Fatalf("precondition: %d cmd/obor files scanned, want its source files", len(files))
	}
	for _, name := range files {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if s, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(s, "usage: obor") {
				t.Errorf("%s: a usage line is typed here, not help.Usage: %q", name, s)
			}
			return true
		})
	}
}

// `obor help` (the binary) prints every group and every row, its usage line and its description, exit 0.
func TestHelpPrintsEveryGroupAndRow(t *testing.T) {
	t.Parallel()
	for _, arg := range []string{"help", "--help"} {
		rc, stdout, _ := run(t, t.TempDir(), nil, arg)
		if rc != 0 || !strings.HasPrefix(stdout, "usage: obor <subcommand>") {
			t.Fatalf("obor %s: exit %d, %q", arg, rc, stdout)
		}
		for _, g := range help.Groups {
			if !strings.Contains(stdout, "\n"+g+":\n") {
				t.Errorf("obor %s: no group %q:\n%s", arg, g, stdout)
			}
		}
		for _, c := range help.Commands {
			if !strings.Contains(stdout, c.Usage+"\n") || !strings.Contains(stdout, "  "+c.Name) ||
				!strings.Contains(stdout, c.Desc+"\n") {
				t.Errorf("obor %s: no row %s (%q, %q)", arg, c.Name, c.Usage, c.Desc)
			}
		}
	}
	// a gone command stays gone (it was in the shim's old list)
	_, stdout, _ := run(t, t.TempDir(), nil, "help")
	if strings.Contains(stdout, "  sendback ") {
		t.Error("obor help lists sendback, a removed command")
	}
}

// bashHook is `obor hook pre-tool-use` (the binary) on a Bash call of cmd in dir: its exit code and stderr.
func bashHook(t *testing.T, dir, cmd string) (int, string) {
	t.Helper()
	in, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": dir, "tool_input": map[string]string{"command": cmd}})
	c := exec.Command(oborBin, "hook", "pre-tool-use")
	c.Dir, c.Stdin = dir, bytes.NewReader(in)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	err := c.Run()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, stderr.String()
}

// The kit's OpenCode is answered in process: with nothing cached the guard applies its manifest's rule (`opencode run`
// denied as headless, another opencode command let through). A project's own plugin kind whose manifest is not
// cached has no headless forms, so the guard denies every command of its CLI (also wrapped) naming obor setup agents;
// after obor serve's start, which caches its manifest (and none for OpenCode), the manifest's rule applies.
func TestGuardDeniesAnUncachedPluginKindUntilServeCachesIt(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "obor-kind-hermes")
	manifest := `{"version":1,"name":"hermes","status":"terminal","headless":{"subcommands":["run"]}}`
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\necho '"+manifest+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("agents.kinds.hermes.plugin", bin))
	kinds := filepath.Join(p.Root, ".obor", "state", "kinds")
	if _, err := os.Stat(kinds); !os.IsNotExist(err) {
		t.Fatalf("precondition: no manifest cached (%v)", err)
	}
	for _, cmd := range []string{"opencode run hello", "env opencode run hello"} {
		if rc, stderr := bashHook(t, p.Root, cmd); rc != 2 || !strings.Contains(stderr, "opencode run runs an agent headless") {
			t.Errorf("in process, %q: exit %d, %q; want the manifest's headless deny", cmd, rc, stderr)
		}
	}
	if rc, stderr := bashHook(t, p.Root, "opencode --version"); rc != 0 {
		t.Errorf("in process, opencode --version: exit %d, %q; want allowed", rc, stderr)
	}
	for _, cmd := range []string{"hermes run hello", "env hermes run hello", "hermes --version"} {
		if rc, stderr := bashHook(t, p.Root, cmd); rc != 2 ||
			!strings.Contains(stderr, "hermes is the CLI of plugin kind hermes, whose manifest is not cached") ||
			!strings.Contains(stderr, "run obor setup agents") {
			t.Errorf("no cache, %q: exit %d, %q; want the uncached deny", cmd, rc, stderr)
		}
	}

	srv := herdrtest.Serve(t, herdrtest.New())
	cmd, out := startServe(t, p.Root, []string{"OBOR_STATE_HOME=" + t.TempDir(), "HERDR_SOCKET_PATH=" + srv.Path})
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(out.String(), "obor serve: running") {
			break
		}
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	b, err := os.ReadFile(filepath.Join(kinds, "hermes.json"))
	if err != nil || !strings.Contains(out.String(), "obor serve: kind hermes: manifest of "+bin+" cached") {
		t.Fatalf("serve's start cached no manifest (%v):\n%s", err, out.String())
	}
	var c struct{ Command string }
	if json.Unmarshal(b, &c) != nil || c.Command != bin {
		t.Errorf("the cache describes %q, want %s", c.Command, bin)
	}
	if _, err := os.Stat(filepath.Join(kinds, "opencode.json")); !os.IsNotExist(err) {
		t.Errorf("serve cached OpenCode, a kind answered in process (%v)", err)
	}
	for _, cmd := range []string{"hermes run hello", "env hermes run hello"} {
		if rc, stderr := bashHook(t, p.Root, cmd); rc != 2 || !strings.Contains(stderr, "hermes run runs an agent headless") {
			t.Errorf("cached, %q: exit %d, %q; want the manifest's headless deny", cmd, rc, stderr)
		}
	}
	if rc, stderr := bashHook(t, p.Root, "hermes --version"); rc != 0 {
		t.Errorf("cached, hermes --version: exit %d, %q; want allowed", rc, stderr)
	}
}

// obor hook session-start sends serve one session request with the agent, its kind, the session id and its
// transcript_path, the pane, lane and task; serve down: nothing is recorded (no .sid file), the hook says so on stderr
// and still exits 0.
func TestSessionStartHookReports(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	lane := p.LaneDir("L-01")
	state := t.TempDir()
	env := []string{"OBOR_ROLE=worker", "OBOR_AGENT=pj-l-01", "OBOR_LANE=L-01", "OBOR_STATE_HOME=" + state,
		"OBOR_PANE=w1:p3"}
	// The first call goes to a serve that is not there: with a short deadline it ends at once.
	down := append(append([]string(nil), env...), callDown)
	event, _ := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "cwd": lane, "session_id": "sid-77",
		"transcript_path": "/claude/projects/x/sid-77.jsonl", "source": "startup"})

	if _, err := os.Stat(wire.SocketPath(p.Root)); err == nil {
		t.Fatal("precondition: no serve socket")
	}
	rc, _, stderr, _ := shimRun(t, lane, string(event), down, oborBin, "hook", "session-start")
	if rc != 0 {
		t.Errorf("serve down: exit %d, want 0", rc)
	}
	if !strings.Contains(stderr, "session sid-77 of pj-l-01 not recorded") {
		t.Errorf("serve down: stderr %q, want it to say the session is not recorded", stderr)
	}
	if !strings.Contains(stderr, "a restart resumes pj-l-01's last recorded session; obor restart pj-l-01 --fresh starts a new one") {
		t.Errorf("serve down: stderr %q, want what a restart does then", stderr)
	}
	if _, err := os.Stat(filepath.Join(state, "agents", "pj-l-01.sid")); err == nil {
		t.Error("serve down: a .sid file was written")
	}

	_, serve := startFakeServe(t, p.Root, wire.Status{}, "SESSION pj-l-01 sid-77", "")
	if rc, _, _, _ := shimRun(t, lane, string(event), env, oborBin, "hook", "session-start"); rc != 0 {
		t.Errorf("serve up: exit %d, want 0", rc)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 {
		t.Fatalf("serve got %d requests, want one", len(calls))
	}
	c := calls[0]
	if c.Session == nil {
		t.Fatalf("serve got %s %+v: no session", serve.sentMethods()[0], c)
	}
	s := *c.Session
	if serve.sentMethods()[0] != wire.MethodSession || c.Agent != "pj-l-01" || s.Agent != "pj-l-01" || s.Kind != "claude" ||
		s.ID != "sid-77" || s.Transcript != "/claude/projects/x/sid-77.jsonl" || s.Pane != "w1:p3" || s.Lane != "L-01" ||
		c.Root != p.Root || s.Started == 0 || s.Source != "SessionStart hook" {
		t.Errorf("serve got %s %+v (session %+v)", serve.sentMethods()[0], c, s)
	}
}

// obor hook stop-failure (Claude Code's StopFailure: a turn ended on an API error) appends the payload's raw
// error and error_details with a timestamp to .obor/state/stop-failure.log and sends serve one stopped request with
// the agent, its role and lane, the error and its details. Serve down or refusing: exit 0, nothing on stdout, the log
// line written all the same. Outside an obor project: nothing.
func TestStopFailureHook(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	lane := p.LaneDir("L-01")
	logPath := filepath.Join(p.Root, ".obor/state/stop-failure.log")
	env := []string{"OBOR_ROLE=worker", "OBOR_AGENT=pj-l-01"}
	down := append(append([]string(nil), env...), callDown) // the first call: no serve yet
	event, _ := json.Marshal(map[string]any{"hook_event_name": "StopFailure", "cwd": lane, "error": "rate_limit",
		"error_details": "429 Too Many Requests"})
	logLines := func() []map[string]any {
		t.Helper()
		b, _ := os.ReadFile(logPath)
		var out []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if l == "" {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("log line %q: %v", l, err)
			}
			out = append(out, m)
		}
		return out
	}

	if _, err := os.Stat(wire.SocketPath(p.Root)); err == nil {
		t.Fatal("precondition: no serve socket")
	}
	if rc, stdout, _, _ := shimRun(t, lane, string(event), down, oborBin, "hook", "stop-failure"); rc != 0 || stdout != "" {
		t.Errorf("serve down: exit %d, stdout %q; want 0, nothing", rc, stdout)
	}
	ls := logLines()
	if len(ls) != 1 || ls[0]["error"] != "rate_limit" || ls[0]["error_details"] != "429 Too Many Requests" ||
		ls[0]["agent"] != "pj-l-01" || ls[0]["at"] == nil {
		t.Fatalf("serve down: log %v, want one line with the error, its details, the agent and a time", ls)
	}

	_, serve := startFakeServe(t, p.Root, wire.Status{}, "STOPPED pj-l-01 (needs-you T-01)", "")
	if rc, stdout, _, _ := shimRun(t, lane, string(event), env, oborBin, "hook", "stop-failure"); rc != 0 || stdout != "" {
		t.Errorf("serve up: exit %d, stdout %q; want 0, nothing", rc, stdout)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 {
		t.Fatalf("serve got %d requests, want one", len(calls))
	}
	c := calls[0]
	if serve.sentMethods()[0] != wire.MethodStopped || c.Agent != "pj-l-01" || c.Role != "worker" || c.Lane != "L-01" ||
		c.Error != "rate_limit" || c.Details != "429 Too Many Requests" || c.CallID == "" || c.Root != p.Root {
		t.Errorf("serve got %s %+v", serve.sentMethods()[0], c)
	}
	if n := len(logLines()); n != 2 {
		t.Errorf("log lines %d, want 2", n)
	}

	// A refusal: still exit 0, nothing on stdout.
	startFakeServe(t, p.Root, wire.Status{}, "", "stopped: no served project")
	if rc, stdout, _, _ := shimRun(t, lane, string(event), env, oborBin, "hook", "stop-failure"); rc != 0 || stdout != "" {
		t.Errorf("serve refusing: exit %d, stdout %q; want 0, nothing", rc, stdout)
	}
	// Outside an obor project: TestStopFailureHookOutsideAProject (stopfailure_integration_test.go: project.Find asks git).
}

// a worker's UserPromptSubmit and Stop hooks each tell serve its next turn began or ended (one turn request
// with the agent, its role and lane), which ends a stop in force; the hooks' own output is unchanged (the Stop hook
// still blocks with no task_done). Each says its phase: the Stop hook's is the turn's end, UserPromptSubmit's its
// start. A Stop event's running background work reaches serve as the request's running: Claude's background_tasks,
// and agy's fullyIdle false through its hook transport (obor kind agy hook). SessionStart and the hooks of a lead with a live inbox send none; serve down: exit 0 all the same. Whose turn
// is told (a role agent's, never the lead's): guard's TestTurnAndStopFailureResolveTheLaneAgent.
func TestTurnHooks(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	lane := p.LaneDir("L-01")
	// No inbox in the environment: its hooks register none (TestHooksRegisterTheInbox).
	worker := []string{"OBOR_ROLE=worker", "OBOR_AGENT=pj-l-01"}
	down := append(append([]string(nil), worker...), callDown) // the first turn: no serve yet
	event := func(name, cwd string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": name, "cwd": cwd, "prompt": "[obor job T-01/1/work] go"})
		return string(b)
	}

	if rc, stdout, _, _ := shimRun(t, lane, event("UserPromptSubmit", lane), down, oborBin, "hook", "user-prompt-submit"); rc != 0 ||
		stdout != "" {
		t.Errorf("serve down: exit %d, stdout %q; want 0, nothing", rc, stdout)
	}

	_, serve := startFakeServe(t, p.Root, wire.Status{}, "TURN pj-l-01 (no stop)", "")
	if rc, stdout, _, _ := shimRun(t, lane, event("UserPromptSubmit", lane), worker, oborBin, "hook", "user-prompt-submit"); rc != 0 ||
		stdout != "" {
		t.Errorf("user-prompt-submit: exit %d, stdout %q; want 0, nothing", rc, stdout)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 || serve.sentMethods()[0] != wire.MethodTurn || calls[0].Agent != "pj-l-01" || calls[0].Role != "worker" ||
		calls[0].Lane != "L-01" || calls[0].Root != p.Root || calls[0].Ended {
		t.Fatalf("after user-prompt-submit serve got %v %+v, want one turn request", serve.sentMethods(), calls)
	}

	p.Dispatched("L-01") // a task without task_done: the Stop hook blocks, and tells serve all the same
	stop, _ := json.Marshal(map[string]any{"hook_event_name": "Stop", "cwd": lane,
		"background_tasks": []any{map[string]any{"status": "completed"}, map[string]any{"status": "running"}}})
	rc, stdout, _, _ := shimRun(t, lane, string(stop), worker, oborBin, "hook", "stop")
	if rc != 0 || !strings.Contains(stdout, `"decision":"block"`) {
		t.Errorf("stop: exit %d, stdout %q; want the block verdict", rc, stdout)
	}
	if calls, _ = serve.requests(); len(calls) != 2 || serve.sentMethods()[1] != wire.MethodTurn || calls[1].Agent != "pj-l-01" ||
		!calls[1].Ended || !calls[1].Running {
		t.Fatalf("after stop serve got %v %+v, want a second turn request, its end, its work running", serve.sentMethods(), calls)
	}

	// agy's Stop in a stop loop (allowed), not fully idle: its transport's background_tasks reach serve as running.
	agyStop, _ := json.Marshal(map[string]any{"hookEventName": "Stop", "conversationId": "c1", "cwd": lane,
		"terminationReason": "NO_TOOL_CALL", "executionNum": 1, "fullyIdle": false})
	if rc, stdout, stderr, _ := shimRun(t, lane, string(agyStop), worker, oborBin, "kind", "agy", "hook"); rc != 0 || stdout != "{}" {
		t.Errorf("agy's stop: exit %d, stdout %q, stderr %q; want 0, no opinion", rc, stdout, stderr)
	}
	if calls, _ = serve.requests(); len(calls) != 3 || serve.sentMethods()[2] != wire.MethodTurn || calls[2].Agent != "pj-l-01" ||
		!calls[2].Ended || !calls[2].Running {
		t.Fatalf("after agy's stop serve got %v %+v, want a third turn request, its end, its work running", serve.sentMethods(), calls)
	}

	shimRun(t, lane, event("SessionStart", lane), worker, oborBin, "hook", "session-start")
	sock := filepath.Join(t.TempDir(), "s.sock") // the lead's live inbox (its existence is the check): no lead_lines
	if err := os.WriteFile(sock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := project.WriteInbox(p.Cfg(), "lead", project.Inbox{Socket: sock}); err != nil {
		t.Fatal(err)
	}
	lead := []string{"OBOR_ROLE=lead", "OBOR_AGENT=pj-lead"}
	shimRun(t, p.Root, event("UserPromptSubmit", p.Root), lead, oborBin, "hook", "user-prompt-submit")
	shimRun(t, p.Root, event("Stop", p.Root), lead, oborBin, "hook", "stop")
	if calls, _ = serve.requests(); len(calls) != 3 {
		t.Fatalf("session-start and the lead's hooks sent %v, want none", serve.sentMethods()[3:])
	}
}

// obor hook wait posts its event to serve as one wait request; each turn hook posts its session's turn event last, any
// role's (the lead's too); an event with no session posts none. It prints nothing and exits 0 with serve down, refusing,
// and silent, which it leaves within the call's deadline.
func TestWaitHook(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	lane := p.LaneDir("L-01")
	worker := []string{"OBOR_ROLE=worker"}
	hook := func(name, cwd string, env []string, fields map[string]any) time.Duration {
		t.Helper()
		fields["cwd"] = cwd
		b, _ := json.Marshal(fields)
		rc, stdout, stderr, took := shimRun(t, cwd, string(b), env, oborBin, "hook", name)
		if rc != 0 || name == "wait" && stdout+stderr != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want 0, nothing", name, rc, stdout, stderr)
		}
		return took
	}
	start := func() map[string]any {
		return map[string]any{"session_id": "s1", "event": "start", "id": "q1", "type": "question", "text": "Which colour?"}
	}
	if _, err := os.Stat(wire.SocketPath(p.Root)); err == nil {
		t.Fatal("precondition: no serve socket")
	}
	hook("wait", lane, worker, start())

	_, serve := startFakeServe(t, p.Root, wire.Status{}, "", "")
	hook("wait", lane, worker, start())
	waits := serve.sentWaits()
	if len(waits) != 1 {
		t.Fatalf("serve got %d wait requests, want one", len(waits))
	}
	if w := waits[0]; w.Root != p.Root || w.Agent != "pj-l-01" || w.Role != "worker" || w.CallID == "" || w.Event != wire.WaitStart ||
		w.Session != "s1" || w.ID != "q1" || w.Type != "question" || w.Text != "Which colour?" {
		t.Errorf("serve got %+v, want the event as it came, from pj-l-01", w)
	}
	// A Claude Code hook event (a subagent's PermissionRequest for AskUserQuestion) is mapped by the kind to the wait input.
	hook("wait", lane, worker, map[string]any{"session_id": "s1", "hook_event_name": "PermissionRequest", "agent_id": "a1",
		"tool_name": "AskUserQuestion", "tool_input": map[string]any{"questions": []any{map[string]any{"question": "Which colour?"}}}})
	if waits := serve.sentWaits(); len(waits) != 2 || waits[1].Agent != "pj-l-01" || waits[1].Event != wire.WaitStart ||
		waits[1].Session != "s1" || waits[1].ID != "" || waits[1].Type != "question" || waits[1].Text != "Which colour?" ||
		!waits[1].Subagent || waits[0].Subagent {
		t.Errorf("serve got %+v, want the PermissionRequest mapped to a question start, a subagent's", waits)
	}
	// Codex's own events come through its kind's hook, which posts each wait they give and prints nothing.
	codex := func(fields map[string]any) []wire.WaitReq {
		t.Helper()
		before := len(serve.sentWaits())
		fields["cwd"], fields["session_id"] = lane, "c1"
		b, _ := json.Marshal(fields)
		if rc, stdout, stderr, _ := shimRun(t, lane, string(b), worker, oborBin, "kind", "codex", "hook"); rc != 0 || stdout+stderr != "" {
			t.Errorf("codex %v: exit %d, stdout %q, stderr %q; want 0, nothing", fields, rc, stdout, stderr)
		}
		return serve.sentWaits()[before:]
	}
	ask := map[string]any{"tool_name": "request_user_input_async", "tool_use_id": "call_1", "tool_input": map[string]any{
		"questions": []any{map[string]any{"title": "Which colour?", "options": []any{"Red"}}}}, "hook_event_name": "PreToolUse"}
	if got := codex(ask); len(got) != 1 || got[0].Agent != "pj-l-01" || got[0].Event != wire.WaitStart || got[0].Session != "c1" ||
		got[0].ID != "call_1" || got[0].Type != "question" || got[0].Text != "Which colour?" || !got[0].Background {
		t.Errorf("Codex's background question posted %+v, want its start", got)
	}
	if ask["hook_event_name"] = "PostToolUse"; len(codex(ask)) != 0 {
		t.Error("the background question's PostToolUse posted a wait, want none")
	}
	hook("stop", lane, worker, map[string]any{}) // no session: nothing to name
	lead := []string{"OBOR_ROLE=lead"}
	for _, c := range []struct {
		hook, cwd, agent string
		env              []string
	}{
		{"user-prompt-submit", lane, "pj-l-01", worker}, {"stop", lane, "pj-l-01", worker},
		{"stop-failure", lane, "pj-l-01", worker}, {"session-start", lane, "pj-l-01", worker},
		{"user-prompt-submit", p.Root, "pj-lead", lead}, {"stop", p.Root, "pj-lead", lead},
	} {
		before := len(serve.sentWaits())
		hook(c.hook, c.cwd, c.env, map[string]any{"session_id": "s1", "prompt": "[obor job T-01/1/work] go", "error": "rate_limit"})
		got := serve.sentWaits()[before:]
		if len(got) != 1 || got[0].Event != wire.WaitTurn || got[0].Session != "s1" || got[0].Agent != c.agent {
			t.Errorf("%s of %s posted %+v, want its session's one turn event", c.hook, c.agent, got)
		}
	}
	if n := len(serve.sentWaits()); n != 9 {
		t.Errorf("%d wait requests, want 9: none from the stop with no session", n)
	}
	serve.stop()

	startFakeServe(t, p.Root, wire.Status{}, "", "wait: refused")
	hook("wait", lane, worker, start())

	sock := wire.SocketPath(p.Root)
	_ = os.Remove(sock)
	silent, err := net.Listen("unix", sock) // takes the dial, never answers
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	if took := hook("wait", lane, worker, start()); took > 3*time.Second {
		t.Errorf("a silent serve held the hook %v, want its 500 ms deadline", took)
	}
}

// Every prompt and stop hook, SessionStart and StopFailure, registers its session's inbox first (one inbox request
// before anything else it asks serve; hookRun's call ahead of each hook's branch): the agent, its role, the event's
// session and the record from the hook's environment, Claude's messaging socket or a plugin kind's variable (OpenCode's;
// which record each kind reads: guard's TestSessionRecordsTheInbox and TestSessionRecordsAPluginKindsInbox). One row per
// hook: a lead's prompt that is no owner's (an obor line, testdata/prompt-inbox-line.json), a worker's stop its pending
// task_done blocks, a lead's session start, a worker's stop failure (its stopped request after it). Only
// SessionStart's says began.
func TestHooksRegisterTheInbox(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	lane := p.LaneDir("L-01")
	p.Dispatched("L-01") // a task without task_done: the worker's stop blocks
	_, serve := startFakeServe(t, p.Root, wire.Status{}, "", "")
	prompt := func(file, cwd string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", "internal", "guard", "testdata", file))
		var ev map[string]any
		if err != nil || json.Unmarshal(b, &ev) != nil || ev["hook_event_name"] != "UserPromptSubmit" {
			t.Fatalf("precondition: %s is a captured UserPromptSubmit event: %v", file, err)
		}
		ev["cwd"], ev["session_id"] = cwd, "sid-1"
		b, _ = json.Marshal(ev)
		return string(b)
	}
	event := func(name, cwd string, more map[string]any) string {
		ev := map[string]any{"hook_event_name": name, "cwd": cwd, "session_id": "sid-1"}
		for k, v := range more {
			ev[k] = v
		}
		b, _ := json.Marshal(ev)
		return string(b)
	}
	lead := []string{"OBOR_ROLE=lead", "OBOR_AGENT=pj-lead"}
	worker := []string{"OBOR_ROLE=worker", "OBOR_AGENT=pj-l-01"}
	failed := map[string]any{"error": "rate_limit", "error_details": "429 Too Many Requests"}
	rows := []struct {
		name, hook, cwd, input string
		env                    []string
		agent, role            string
	}{
		{"a lead's non-owner prompt", "user-prompt-submit", p.Root, prompt("prompt-inbox-line.json", p.Root), lead, "pj-lead", "lead"},
		{"a worker's blocked stop", "stop", lane, event("Stop", lane, nil), worker, "pj-l-01", "worker"},
		{"a lead's session start", "session-start", p.Root, event("SessionStart", p.Root, nil), lead, "pj-lead", "lead"},
		{"a worker's stop failure", "stop-failure", lane, event("StopFailure", lane, failed), worker, "pj-l-01", "worker"},
	}
	dir, err := os.MkdirTemp("", "reg") // short: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	for _, kind := range []struct{ name, env string }{
		{"claude", "CLAUDE_CODE_MESSAGING_SOCKET=" + sock},
		{"opencode", "OBOR_OPENCODE_INBOX=" + sock},
	} {
		for _, r := range rows {
			_, before := serve.requests()
			env := append(append([]string{"OBOR_STATE_HOME=" + t.TempDir()}, r.env...), kind.env)
			if rc, _, stderr, _ := shimRun(t, r.cwd, r.input, env, oborBin, "hook", r.hook); rc != 0 {
				t.Fatalf("%s, %s: exit %d, %s", kind.name, r.name, rc, stderr)
			}
			calls, _ := serve.requests()
			m := serve.sentMethods()
			if len(calls) == before || m[before] != wire.MethodInbox {
				t.Errorf("%s, %s: serve got %v; want the inbox registration first", kind.name, r.name, m[before:])
				continue
			}
			c := calls[before]
			if c.Agent != r.agent || c.Role != r.role || c.Root != p.Root || c.CallID == "" || c.SID != "sid-1" ||
				c.Record == nil || c.Record.Socket != sock || c.Began != (r.hook == "session-start") {
				t.Errorf("%s, %s: inbox request %+v (record %+v); want %s's (role %s), session sid-1, socket %s, began only "+
					"at its session start", kind.name, r.name, c, c.Record, r.agent, r.role, sock)
			}
			// A stop failure's own request still follows its registration (its branch: stopFailure).
			if r.hook == "stop-failure" && (len(m) != before+2 || m[before+1] != wire.MethodStopped ||
				calls[before+1].Error != "rate_limit") {
				t.Errorf("%s, %s: serve got %v; want the registration, then one stopped request", kind.name, r.name, m[before:])
			}
		}
	}
}

// A serve that never answers the inbox registration (a stale socket's listener, a serve stuck on it) gets one
// bounded attempt (the deadline bound is wire's TestRegisterIsBounded, with a fake clock), the hook goes on, and
// the session request after it gets its own deadline: answered 2 s after it was sent, past the registration's
// bound, it is recorded (no "not recorded" line).
func TestInboxRegistrationIsBounded(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	lane := p.LaneDir("L-01")
	sock := wire.SocketPath(p.Root)
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var methods []string
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				b, _ := r.ReadBytes('\n')
				var req struct {
					Method string `json:"method"`
				}
				_ = json.Unmarshal(b, &req)
				mu.Lock()
				methods = append(methods, req.Method)
				mu.Unlock()
				if req.Method == wire.MethodInbox {
					_, _ = io.Copy(io.Discard, r) // silent: never answers, holds the connection until the caller drops it
					return
				}
				time.Sleep(2 * time.Second) // past the registration's bound, inside the session's own deadline
				_, _ = c.Write([]byte(`{"reply":"SESSION pj-l-01 sid-9"}` + "\n"))
			}()
		}
	}()
	dir, err := os.MkdirTemp("", "reg") // short: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	env := []string{"OBOR_ROLE=worker", "OBOR_AGENT=pj-l-01", "OBOR_LANE=L-01", "OBOR_STATE_HOME=" + t.TempDir(),
		"CLAUDE_CODE_MESSAGING_SOCKET=" + filepath.Join(dir, "s.sock")}
	event, _ := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "cwd": lane, "session_id": "sid-9",
		"transcript_path": "/claude/projects/x/sid-9.jsonl", "source": "startup"})

	rc, _, stderr, took := shimRun(t, lane, string(event), env, oborBin, "hook", "session-start")
	if rc != 0 {
		t.Fatalf("exit %d, %s", rc, stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(methods) != 3 || methods[0] != wire.MethodInbox || methods[1] != wire.MethodSession || methods[2] != wire.MethodWait {
		t.Fatalf("serve got %v; want the inbox registration, the session, then its turn event", methods)
	}
	if strings.Contains(stderr, "not recorded") {
		t.Errorf("stderr %q: the session request, answered in 2 s, was cut short; want its own deadline", stderr)
	}
	if took > 9*time.Second {
		t.Errorf("the hook took %v; want it under its 10 s timeout with margin", took)
	}
}

// hookKindManifest is the describe reply of the plugin kind hookk: no inbox, its hooks act on the answers.
const hookKindManifest = `{"version":1,"name":"hookk","status":"hooks","caps":{"hooks":"plugin","hook_answers":true}}`

// A lead's UserPromptSubmit and Stop hooks, its kind (a project plugin kind, its manifest cached) with no inbox and
// acting on the hooks' answers, each ask serve for its lines (one lead_lines request, the lead's agent and role) and
// hand what serve answers: as the prompt's context, as the stop's block. Serve down: exit 0, nothing. An OpenCode
// lead's with no inbox recorded (its kind has one, and hook_answers) ask the same, with nothing left to hand, its
// prompt hook first telling serve the owner typed the prompt (typed_prompts; the hookk kind has none).
func TestLeadLinesHooks(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "obor-kind-hookk")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\necho '"+hookKindManifest+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := servedProject(t, testkit.Set("agents.kinds.hookk", map[string]any{"plugin": bin}),
		testkit.Set("agents.models.hooky", map[string]any{"kind": "hookk", "id": "hooky"}),
		testkit.Set("agents.roles.lead", "hooky"))
	if _, err := plugin.Cache("hookk", bin, filepath.Join(p.Root, ".obor", "state")); err != nil {
		t.Fatalf("precondition: the kind's manifest cached: %v", err)
	}
	lead := []string{"OBOR_ROLE=lead", "OBOR_AGENT=pj-lead"}
	event := func(name string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": name, "cwd": p.Root, "prompt": "what next?"})
		return string(b)
	}
	if rc, stdout, _, _ := shimRun(t, p.Root, event("UserPromptSubmit"), append(lead, callDown), oborBin, "hook",
		"user-prompt-submit"); rc != 0 || stdout != "" {
		t.Errorf("serve down: exit %d, stdout %q; want 0, nothing", rc, stdout)
	}
	_, serve := startFakeServe(t, p.Root, wire.Status{}, "[obor other] hello", "")
	rc, stdout, _, _ := shimRun(t, p.Root, event("UserPromptSubmit"), lead, oborBin, "hook", "user-prompt-submit")
	if rc != 0 || !strings.Contains(stdout, `"additionalContext":"obor (lead): lines for you`) ||
		!strings.Contains(stdout, `[obor other] hello`) {
		t.Errorf("user-prompt-submit: exit %d, stdout %q; want the lines as context", rc, stdout)
	}
	rc, stdout, _, _ = shimRun(t, p.Root, event("Stop"), lead, oborBin, "hook", "stop")
	if rc != 0 || !strings.Contains(stdout, `"decision":"block"`) || !strings.Contains(stdout, `[obor other] hello`) {
		t.Errorf("stop: exit %d, stdout %q; want the block with the lines", rc, stdout)
	}
	calls, _ := serve.requests()
	if m := serve.sentMethods(); len(calls) != 2 || m[0] != wire.MethodLeadLines || m[1] != wire.MethodLeadLines {
		t.Fatalf("serve got %v, want two lead_lines requests", m)
	}
	for _, c := range calls {
		if c.Agent != "pj-lead" || c.Role != "lead" || c.Root != p.Root || c.CallID == "" {
			t.Errorf("request %+v, want the lead's with a call id", c)
		}
		until := time.UnixMilli(c.UntilMS)
		if now := time.Now(); c.UntilMS == 0 || until.Before(now) || until.After(now.Add(5*time.Second)) {
			t.Errorf("request %+v: until_ms %d, want the instant its call ends, ahead of now", c, c.UntilMS)
		}
	}
	p.Config(testkit.Set("agents.roles.integrator", ""), testkit.Set("agents.roles.lead", "deepseek"))
	// OpenCode, a kit kind, is answered in process: no manifest cached. Serve's answer that the prompt ended the
	// owner-wait reaches the lead as a line of the prompt's context (guard.OwnerTyped's reply, through ownerTyped).
	const why = "the owner decides the release date"
	serve.replyWith(wire.MethodOwnerTyped, wire.OwnerTypedEnded+why)
	rc, stdout, stderr, _ := shimRun(t, p.Root, event("UserPromptSubmit"), lead, oborBin, "hook", "user-prompt-submit")
	if rc != 0 || !strings.Contains(stdout, "this prompt ended your wait on the owner ("+why+")") ||
		!strings.Contains(stdout, "put the wait back: obor idle --owner") {
		t.Errorf("an OpenCode lead's prompt: exit %d, stdout %q, stderr %q; want the ended line with the why", rc, stdout, stderr)
	}
	shimRun(t, p.Root, event("Stop"), lead, oborBin, "hook", "stop")
	if m := serve.sentMethods(); len(m) != 5 || m[2] != wire.MethodOwnerTyped || m[3] != wire.MethodLeadLines ||
		m[4] != wire.MethodLeadLines {
		t.Errorf("an OpenCode lead's hooks sent %v, want owner_typed (its prompt was typed) and two lead_lines requests", m[2:])
	}
}

// Codex's hooks through their commands. `obor kind codex hook` hands a Codex lead the lines serve answers with, at its
// prompt as context and at its turn's end as a block, and a subagent's or a worker's event none (a worker's prompt and
// stop ask serve nothing). It answers an agent's SessionStart with its role's show line alone and asks serve nothing; a
// session that is no agent of the project, or outside one, gets nothing. `obor kind codex hook guard` answers a worker's
// git commit and a patch into the main checkout with obor's reason as Codex's deny, exit 0, and an allowed command with
// nothing.
func TestCodexHooks(t *testing.T) {
	t.Parallel()
	p := servedProject(t, testkit.Set("agents.roles.lead", "terra"))
	lane := p.LaneDir("L-01")
	lead, worker := []string{"OBOR_ROLE=lead"}, []string{"OBOR_ROLE=worker"}
	_, serve := startFakeServe(t, p.Root, wire.Status{}, "[obor other] hello", "")
	run := func(cwd string, env []string, fields map[string]any, args ...string) string {
		t.Helper()
		fields["cwd"], fields["session_id"] = cwd, "c1"
		b, _ := json.Marshal(fields)
		rc, stdout, stderr, _ := shimRun(t, cwd, string(b), env, oborBin, append([]string{"kind", "codex", "hook"}, args...)...)
		if rc != 0 || stderr != "" {
			t.Errorf("codex hook %v %v: exit %d, stderr %q; want 0, none", args, fields, rc, stderr)
		}
		return stdout
	}
	for _, c := range []struct {
		name, cwd string
		env       []string
		want      string // the context the answer adds ("": no answer)
	}{
		{"a worker", lane, worker, agents.ShowLine("worker")},
		{"a lead", p.Root, lead, agents.ShowLine("lead")},
		{"a custom role", p.Root, []string{"OBOR_ROLE=researcher"}, agents.ShowLine("researcher")},
		{"no agent of the project", p.Root, nil, ""},
		{"outside a project", t.TempDir(), lead, ""},
	} {
		out := run(c.cwd, c.env, map[string]any{"hook_event_name": "SessionStart", "source": "resume"})
		var ans struct {
			Out struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if c.want == "" && out == "" {
			continue
		}
		if err := json.Unmarshal([]byte(out), &ans); err != nil || c.want == "" || ans.Out.Event != "SessionStart" || ans.Out.Context != c.want {
			t.Errorf("SessionStart of %s: %q (%v), want the context %q", c.name, out, err, c.want)
		}
	}
	if m := serve.sentMethods(); len(m) != 0 {
		t.Errorf("SessionStart sent serve %v, want nothing", m)
	}
	prompt := func() map[string]any {
		return map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "what next?"}
	}
	stop := func() map[string]any { return map[string]any{"hook_event_name": "Stop", "stop_hook_active": false} }
	if out := run(p.Root, lead, prompt()); !strings.Contains(out, `"additionalContext":"obor (lead): lines for you`) ||
		!strings.Contains(out, "[obor other] hello") {
		t.Errorf("a Codex lead's prompt: %q, want the lines as context", out)
	}
	if out := run(p.Root, lead, stop()); !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "[obor other] hello") {
		t.Errorf("a Codex lead's stop: %q, want the block with the lines", out)
	}
	asked := func() (n int) {
		for _, m := range serve.sentMethods() {
			if m == wire.MethodLeadLines {
				n++
			}
		}
		return n
	}
	if n := asked(); n != 2 {
		t.Fatalf("serve got %d lead_lines requests, want 2", n)
	}
	sub := prompt()
	sub["agent_id"] = "a1"
	if out := run(p.Root, lead, sub) + run(lane, worker, prompt()) + run(lane, worker, stop()); out != "" || asked() != 2 {
		t.Errorf("a subagent's and a worker's events: %q, %d lead_lines requests; want nothing, 2", out, asked())
	}

	tool := func(name, command string) map[string]any {
		return map[string]any{"hook_event_name": "PreToolUse", "tool_name": name, "tool_input": map[string]any{"command": command}}
	}
	for _, c := range []struct{ name, tool, command, want string }{
		{"a git commit", "Bash", "git commit -m x", "git commit"},
		{"a patch into the main checkout", "apply_patch",
			"*** Begin Patch\n*** Add File: " + filepath.Join(p.Root, "x.txt") + "\n+x\n*** End Patch", "is in another worktree of this repo"},
	} {
		out := run(lane, worker, tool(c.tool, c.command), "guard")
		if !strings.Contains(out, `"permissionDecision":"deny","permissionDecisionReason":"obor: `) || !strings.Contains(out, c.want) {
			t.Errorf("%s: %q, want Codex's deny with obor's reason naming %q", c.name, out, c.want)
		}
	}
	if out := run(lane, worker, tool("Bash", "ls"), "guard"); out != "" {
		t.Errorf("an allowed command: %q, want nothing", out)
	}
}

// SessionStart of a triage session records its session (serve gets pj-triage's) and its project inbox (slot
// triage), so a brief to pj-triage is posted to the session, not typed.
func TestTriageSessionStartRecordsItsInbox(t *testing.T) {
	t.Parallel()
	p := triageProject(t)
	dir, err := os.MkdirTemp("", "tri") // short: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		b, _ := io.ReadAll(c)
		c.Close()
		got <- string(b)
	}()
	if _, ok := inboxed(p.Root)("pj-triage"); ok {
		t.Fatal("precondition: no inbox record of pj-triage")
	}

	_, serve := startFakeServe(t, p.Root, wire.Status{}, "SESSION pj-triage sid-t1", "")
	env := []string{"OBOR_ROLE=triage", "OBOR_STATE_HOME=" + t.TempDir(), "OBOR_PANE=w1:p9",
		"CLAUDE_CODE_MESSAGING_SOCKET=" + sock, "CLAUDE_CODE_MESSAGING_TOKEN=tok-t"}
	event, _ := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "cwd": p.Root, "session_id": "sid-t1",
		"source": "startup"})
	rc, stdout, stderr, _ := shimRun(t, p.Root, string(event), env, oborBin, "hook", "session-start")
	if rc != 0 {
		t.Fatalf("session-start: exit %d, %s", rc, stderr)
	}
	if !strings.Contains(stdout, "obor: role triage,") {
		t.Errorf("session-start output names no triage role:\n%s", stdout)
	}
	calls, _ := serve.requests()
	// Its inbox registration first (TestHooksRegisterTheInbox), then the session.
	if m := serve.sentMethods(); len(calls) != 2 || m[0] != wire.MethodInbox || m[1] != wire.MethodSession ||
		calls[1].Agent != "pj-triage" || calls[1].Session == nil || calls[1].Session.ID != "sid-t1" ||
		calls[1].Root != p.Root {
		t.Fatalf("serve got %v %+v; want the inbox registration, then pj-triage's session sid-t1", m, calls)
	}
	if s, ok := inboxed(p.Root)("pj-triage"); !ok || s != "sid-t1" {
		t.Fatalf("inboxed(pj-triage) = %q, %v; want the session's record", s, ok)
	}

	const line = "[obor pj-lead] bug B-03: retest"
	if began, err := (poster{p.Root, testkit.Kinds()}).Post(context.Background(), agents.Default, "pj-triage", line); !began || err != nil {
		t.Fatalf("brief to pj-triage: began %v, %v; want posted to its inbox", began, err)
	}
	select {
	case b := <-got:
		if !strings.Contains(b, `"token":"tok-t"`) || !strings.Contains(b, "bug B-03: retest") {
			t.Errorf("the triage session read %q", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the triage session read nothing")
	}
	if _, err := project.ReadInbox(p.Cfg(), "triage"); err != nil {
		t.Errorf("inbox slot triage: %v", err)
	}
}

// the stop-failure hook of a triage session names the triage agent and its role to serve.
func TestTriageStopFailureNamesIt(t *testing.T) {
	t.Parallel()
	p := triageProject(t)
	_, serve := startFakeServe(t, p.Root, wire.Status{}, "STOPPED pj-triage", "")
	event, _ := json.Marshal(map[string]any{"hook_event_name": "StopFailure", "cwd": p.Root, "error": "rate_limit"})
	if rc, stdout, _, _ := shimRun(t, p.Root, string(event), []string{"OBOR_ROLE=triage"}, oborBin, "hook",
		"stop-failure"); rc != 0 || stdout != "" {
		t.Errorf("exit %d, stdout %q; want 0, nothing", rc, stdout)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 || serve.sentMethods()[0] != wire.MethodStopped || calls[0].Agent != "pj-triage" ||
		calls[0].Role != "triage" || calls[0].Error != "rate_limit" {
		t.Errorf("serve got %v %+v; want one stopped request of pj-triage (role triage)", serve.sentMethods(), calls)
	}
}
