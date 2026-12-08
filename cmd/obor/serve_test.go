package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/checks"
	"obor/internal/config"
	"obor/internal/hc"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
	"obor/internal/store"
	terminals "obor/internal/terminal"
	"obor/internal/testkit"
)

// startServe starts obor serve (the binary) in dir with env; its output is the buffer.
func startServe(t *testing.T, dir string, env []string) (*exec.Cmd, *serveOut) {
	t.Helper()
	var out serveOut
	cmd := exec.Command(oborBin, "serve")
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = dir, &out, &out, append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd, &out
}

// serveOut is a serve's output: exec's copies write it while the test reads it, so both take its mutex.
type serveOut struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *serveOut) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *serveOut) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestServeReportsHerdrProtocolMismatch(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	f := herdrtest.New()
	srv := herdrtest.Serve(t, f)
	srv.Protocol(herdr.Protocol - 1)
	cmd, out := startServe(t, p.Root, []string{"OBOR_STATE_HOME=" + t.TempDir(), "HERDR_SOCKET_PATH=" + srv.Path})
	want := "herdr fake speaks protocol " + strconv.Itoa(herdr.Protocol-1) +
		", obor speaks " + strconv.Itoa(herdr.Protocol) + ": update obor or herdr so they match"
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), want) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(out.String(), want) {
		t.Fatalf("serve did not print the mismatched snapshot before dispatch:\n%s", out.String())
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

// a project whose serve socket path is over the unix limit fails at serve start, naming the path and the
// limit; nothing is left behind.
func TestServeSocketPathTooLong(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	deep := filepath.Join(p.Base, strings.Repeat("d", 60))
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	long := filepath.Join(deep, "proj")
	if err := os.Rename(p.Root, long); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(long, ".obor", "state", "serve.sock")
	if len(sock) <= project.MaxSocketPath {
		t.Fatalf("precondition: %s is %d bytes, not over %d", sock, len(sock), project.MaxSocketPath)
	}
	rc, _, stderr := run(t, long, nil, "serve")
	if rc != 1 || !strings.Contains(stderr, "FAIL obor serve: ") || !strings.Contains(stderr, sock) ||
		!strings.Contains(stderr, strconv.Itoa(project.MaxSocketPath)) {
		t.Errorf("obor serve with a long socket path: exit %d, %q; want 1 naming %s and %d", rc, stderr, sock, project.MaxSocketPath)
	}
	if _, err := os.Stat(filepath.Join(long, ".obor", "state", "serve.flock")); err == nil {
		t.Error("serve.flock left by the refused start")
	}
}

// `obor serve dump` prints the event log of the project around cwd as JSONL, read-only (no serve runs); without a
// database it fails, printing nothing.
func TestServeDump(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	var out bytes.Buffer
	if code := serveDump(&out, p.Root); code != 1 || out.Len() != 0 {
		t.Fatalf("dump without a database = %d, %q; want 1 and nothing", code, out.String())
	}
	db, err := store.OpenRW(event.DBFile(p.Root))
	if err != nil {
		t.Fatal(err)
	}
	log, _, err := event.OpenLog(db)
	if err == nil {
		_, err = log.Append(event.Record{Task: "T-1", Attempt: 1, Step: "submitted", Kind: event.KindFact,
			Data: []byte(`{"lane":"L-01"}`)}, time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC))
	}
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"seq":1,"ts":"2026-10-27T09:00:00Z","task":"T-1","attempt":1,"step":"submitted","kind":"fact","data":{"lane":"L-01"}}` + "\n"
	for _, cwd := range []string{p.Root, filepath.Join(p.Root, ".obor")} {
		out.Reset()
		if code := serveDump(&out, cwd); code != 0 || out.String() != want {
			t.Errorf("dump in %s = %d, %q; want 0, %q", cwd, code, out.String(), want)
		}
	}
}

// A herdr on a newer protocol than obor's is served, not refused: serve's log names the adapter's note once, and
// obor status --json carries the same note (obor setup show prints it; status' text does not). The note follows the
// terminal serve is connected to: herdr coming up after serve, and herdr restarted on another protocol, change it; a
// restart as the same one does not log again.
func TestServeAcceptsNewerHerdrProtocol(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	f := herdrtest.New()
	srv := herdrtest.Serve(t, f)
	srv.Die()
	env := []string{"OBOR_STATE_HOME=" + t.TempDir(), "HERDR_SOCKET_PATH=" + srv.Path}
	cmd, out := startServe(t, p.Root, env)
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	note := func(n int) string {
		return "herdr fake, protocol " + strconv.Itoa(n) + " (newer than obor's " + strconv.Itoa(herdr.Protocol) + ")"
	}
	waitNote := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			rc, stdout, _ := run(t, p.Root, env, "status")
			rcj, js, _ := run(t, p.Root, env, "status", "--json")
			if rc == 0 && rcj == 0 && !strings.Contains(stdout, want) && strings.Contains(js, `"terminal_note": "`+want+`"`) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("obor status never carried %q in JSON alone: exit %d %q; json %q; serve output:\n%s",
					want, rc, stdout, js, out.String())
			}
		}
	}
	line := func(n int) string { return "terminal: " + note(n) + "\n" }

	// Serve started with herdr down; herdr comes up newer.
	srv.Protocol(herdr.Protocol + 1)
	srv.Revive(t)
	waitNote(note(herdr.Protocol + 1))
	if n := strings.Count(out.String(), line(herdr.Protocol+1)); n != 1 {
		t.Errorf("serve's log names the newer herdr %d times, want once:\n%s", n, out.String())
	}
	if strings.Contains(out.String(), "update obor or herdr") {
		t.Errorf("serve refused a newer protocol:\n%s", out.String())
	}
	// The same version again: no second line.
	srv.DropConns()
	if !waitFor(func() bool { return strings.Count(out.String(), "terminal: connected") >= 2 }) {
		t.Fatalf("serve never connected again:\n%s", out.String())
	}
	if n := strings.Count(out.String(), line(herdr.Protocol+1)); n != 1 {
		t.Errorf("a reconnect to the same herdr logged it %d times in all, want 1:\n%s", n, out.String())
	}
	// Another protocol: the note changes, one more line.
	srv.Protocol(herdr.Protocol + 2)
	srv.DropConns()
	waitNote(note(herdr.Protocol + 2))
	if n := strings.Count(out.String(), line(herdr.Protocol+2)); n != 1 {
		t.Errorf("serve's log names the upgraded herdr %d times, want once:\n%s", n, out.String())
	}
}

// serve's merge loop gets the workflow merge.workflow selects (scratch-ff, the default) and the dispatch's spec
// reader and kit; a kind serve has no implementation of fails the loop's construction.
func TestMergeLoopWorkflowWiring(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	for _, kind := range []string{"", "scratch-ff"} {
		if kind != "" {
			p.Config(testkit.Set("merge.workflow", kind))
		}
		l, err := mergeLoop(p.Env(), port.Terminal{}, &serveEnd{stop: func() {}}, &kindCache{}, noApp)(p.Root)
		if err != nil {
			t.Fatalf("kind %q: %v", kind, err)
		}
		wf, ok := l.Workflow.(checks.ScratchFF)
		if !ok || wf.Review == nil || l.Specs == nil || l.Kit == "" {
			t.Errorf("kind %q: Workflow %T, Specs %v, Kit %q; want scratch-ff with its review git", kind, l.Workflow, l.Specs, l.Kit)
		}
		if want, err := config.Load(p.Root); err != nil || l.Cfg == nil || !reflect.DeepEqual(l.Cfg.Data, want.Data) {
			t.Errorf("kind %q: Cfg %v (load of the project: %v); want the config the adapters were built from", kind, l.Cfg, err)
		}
	}
	p.Config(testkit.Set("merge.workflow", "x"))
	if _, err := mergeLoop(p.Env(), port.Terminal{}, &serveEnd{stop: func() {}}, &kindCache{}, noApp)(p.Root); err == nil ||
		!strings.Contains(err.Error(), "serve knows scratch-ff") {
		t.Errorf("kind x: %v; want refused naming the known kinds", err)
	}
}

// A project that chose its terminal by project.terminal and has no terminal kind recorded (one upgraded from a release
// that read the key): serve's start records the key's kind and runs that terminal; the next start records nothing.
func TestServeStartRecordsTheConfigsTerminalKey(t *testing.T) {
	t.Parallel()
	p := servedProject(t, testkit.Set("project.terminal", "rex"))
	if _, err := os.Stat(config.KindFile(p.Root)); !os.IsNotExist(err) {
		t.Fatalf("precondition: no terminal-kind (%v)", err)
	}
	var out bytes.Buffer
	cfg, err := serveConfig(p.Root, &out)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(config.KindFile(p.Root)); err != nil || string(b) != "rex\n" {
		t.Errorf("terminal-kind %q (%v), want rex recorded", b, err)
	}
	if want := "terminal: rex recorded from project.terminal\n"; out.String() != want {
		t.Errorf("serve's start said %q, want %q", out.String(), want)
	}
	if k, ok := kindOf(cfg); !ok || k.Name != terminals.Rex.Name || !cfg.KindRecorded() {
		t.Errorf("serve runs %q (recorded %v), want rex as recorded", k.Name, cfg.KindRecorded())
	}
	out.Reset()
	if cfg, err := serveConfig(p.Root, &out); err != nil || out.Len() != 0 || cfg.TerminalKind() != terminals.Rex.Name {
		t.Errorf("the next start: %v, said %q, kind %q; want rex, nothing recorded", err, out.String(), cfg.TerminalKind())
	}
}

// hc's adapter on serve reads its kinds through serve's cache: a pass of the merge loop points them at the config it
// loaded, so a plugin kind the config holds that the terminal was built before counts from that pass on.
func TestServeTerminalKindsFollowTheLastPass(t *testing.T) {
	t.Parallel()
	p := servedProject(t)
	kinds := &kindCache{}
	hcCfg := config.OnTerminal(terminals.HC.Name)
	term, err := terminalOn(hcCfg, p.Env(), kinds.now)
	if err != nil {
		t.Fatal(err)
	}
	cl := term.Setup.(*hc.Client)
	if _, ok := cl.Kinds().Lookup("opencode"); ok {
		t.Fatal("precondition: the terminal's kinds hold opencode before any pass")
	}
	if _, err := mergeLoop(p.Env(), port.Terminal{}, &serveEnd{stop: func() {}}, kinds, noApp)(p.Root); err != nil {
		t.Fatal(err)
	}
	if _, ok := cl.Kinds().Lookup("opencode"); !ok {
		t.Errorf("the terminal's kinds %v after a pass, want the config's, opencode among them", cl.Kinds().Names())
	}
}

// The version watch covers the kinds of every model the config knows, not only the models its levels and roles name:
// dispatch, a spec's Model: line and drive --model start any known model, so a CLI reached only that way gets its
// baseline and its change line too. herdr is unaffected: serve reads its version from the terminal's own snapshot.
func TestWatchKindsAreEveryKnownModelsKind(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(
		testkit.Set("agents.difficulty.hard", []any{"opus:high"}),
		testkit.Set("agents.difficulty.medium", []any{"sonnet"}),
		testkit.Set("agents.difficulty.simple", []any{"haiku"}),
		testkit.Set("agents.roles.lead.model", "fable"),
		testkit.Set("agents.kinds.hermes.plugin", "obor-kind-hermes"),
		testkit.Set("agents.models.hermes", map[string]any{"kind": "hermes", "id": "h-1"}),
	)
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range cfg.UsedModels() { // precondition: the levels and roles reach claude models only
		if m, ok := cfg.Model(name); !ok || m.Kind != "claude" {
			t.Fatalf("precondition: used model %s resolves to %+v, not a claude model", name, m)
		}
	}
	want := []string{"claude", "codex", "hermes", "opencode"}
	if got := watchKinds(cfg); !slices.Equal(got, want) {
		t.Errorf("watchKinds: %v; want %v, the kinds of every known model", got, want)
	}
}
