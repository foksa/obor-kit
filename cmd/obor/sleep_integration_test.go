//go:build integration

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/config"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
	"obor/internal/testkit"
)

// fastFreeGit is the real GitPruner for worktree listing and removal, with each worktree's dirt and ignored size
// from the test (the real check and sum are internal/checks's own tests).
type fastFreeGit struct {
	checks.GitPruner
	dirt    map[string]string
	ignored map[string]int64
}

func (f fastFreeGit) Dirt(_ context.Context, dir string) (string, error) { return f.dirt[dir], nil }

func (f fastFreeGit) IgnoredBytes(_ context.Context, dir string) (int64, error) {
	return f.ignored[dir], nil
}

// A stopped project with real git worktrees: obor stop --free lists them with git and removes its clean lanes, role
// worktrees, merge, merge-nightly and a stray registered worktree under lanes.dir with git, keeps a dirty lane and a
// worktree outside lanes.dir, leaves the main checkout and the marker; obor start wakes it and serve's existing
// lane-add path adds the freed lanes back and runs lanes.setup in each. Dirt and ignored sizes are fixtures here.
func TestStopFreeRealWorktreesAndStartReaddsLanes(t *testing.T) {
	p := testkit.New(t)
	l1, l2, l3 := p.Lane("L-01", ""), p.Lane("L-02", ""), p.Lane("L-03", "")
	setupRan := filepath.Join(p.Base, "setup-ran")
	p.Config(testkit.Set("lanes.setup", "echo setup >> "+project.ShellQuote(setupRan)),
		testkit.Set("agents.roles.integrator", ""))
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	var roles []string
	for _, dir := range cfg.RoleWorktrees() {
		p.Git(p.Root, "worktree", "add", "-q", "--detach", dir, "main")
		roles = append(roles, dir)
	}
	merge, nightly := cfg.ScratchDir(), cfg.ScratchDir()+"-nightly"
	stray := filepath.Join(cfg.LanesDir(), "nightly")
	outside := filepath.Join(p.Base, "elsewhere", "personal")
	for _, dir := range []string{merge, nightly, stray, outside} {
		p.Git(p.Root, "worktree", "add", "-q", "--detach", dir, "main")
	}
	if err := os.WriteFile(filepath.Join(l3, "dirty.txt"), []byte("work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}

	fk := p.Herdr()
	fk.Workspaces = []herdr.Workspace{{ID: "w1", Label: "proj"}}
	srv := herdrtest.Serve(t, fk)
	out := &bytes.Buffer{}
	f := &sleepServe{root: p.Root, up: true}
	pr := fastFreeGit{GitPruner: checks.GitPruner{Cfg: cfg}, dirt: map[string]string{l3: "dirty (1 paths, as dirty.txt)"},
		ignored: map[string]int64{l1: 2048}}
	s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
		H: &herdr.Socket{Path: srv.Path}, Ask: f.ask, Call: f.call, Pruner: pr, Free: true, Wait: 100 * time.Millisecond}
	ctx := context.Background()
	if rc := s.stop(ctx); rc != 0 {
		t.Fatalf("stop --free: exit %d\n%s", rc, out)
	}
	for _, dir := range append([]string{l1, l2, merge, nightly, stray}, roles...) {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s still there after stop --free: %v", dir, err)
		}
	}
	if !strings.Contains(out.String(), "free: "+l1+": removed\n") ||
		!strings.Contains(out.String(), "free: "+l1+": removing ") || !strings.Contains(out.String(), "ignored 2.0 KiB") {
		t.Errorf("L-01's freed lines with its ignored size:\n%s", out)
	}
	if !strings.Contains(out.String(), "free: "+l3+": kept (dirty") {
		t.Errorf("L-03's kept line:\n%s", out)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.HasPrefix(lines[len(lines)-1], "free: total freed ") {
		t.Errorf("last line %q, want the total freed", lines[len(lines)-1])
	}
	for _, dir := range []string{l3, outside, p.Root} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("%s was touched: %v", dir, err)
		}
	}

	fakeLaunchctl(t)
	out.Reset()
	s.Free = false
	if rc := s.start(ctx); rc != 0 || project.Stopped(p.Root) {
		t.Fatalf("start after free: exit %d, stopped %v\n%s", rc, project.Stopped(p.Root), out)
	}
	env := []string{"OBOR_STATE_HOME=" + filepath.Join(p.Base, "state-home"), "HERDR_SOCKET_PATH=" + srv.Path}
	cmd, serveOut := startServe(t, p.Root, env)
	if ok := waitFor(func() bool {
		for _, dir := range []string{l1, l2} {
			if _, err := os.Stat(dir); err != nil {
				return false
			}
		}
		b, _ := os.ReadFile(setupRan)
		return strings.Count(string(b), "setup") >= 2
	}); !ok {
		t.Fatalf("lanes were not re-added and set up after start:\n%s", serveOut.String())
	}
	for _, dir := range []string{l1, l2} {
		if top := p.Git(dir, "rev-parse", "--show-toplevel"); top != dir {
			t.Errorf("re-added lane top = %q, want %q", top, dir)
		}
	}
	for _, lane := range []string{"L-01", "L-02"} {
		marker := filepath.Join(p.Root, ".obor", "state", "lanes", lane+".setup")
		if b, err := os.ReadFile(marker); err != nil || !strings.Contains(string(b), "echo setup") {
			t.Errorf("%s's setup marker = %q, %v; want lanes.setup", lane, b, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(l3, "dirty.txt")); err != nil || string(b) != "work\n" {
		t.Errorf("the kept dirty lane changed: %q, %v", b, err)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil {
		t.Errorf("serve after TERM: %v\n%s", err, serveOut.String())
	}
}

// A clean worktree of another repository at a configured lane path is not this project's registered worktree: obor
// stop --free leaves it untouched and the other repository still lists it.
func TestStopFreeLeavesForeignWorktreeAtConfiguredLanePath(t *testing.T) {
	p := testkit.New(t)
	lane := p.LaneDir("L-01")
	if err := os.MkdirAll(filepath.Dir(lane), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := testkit.NewAt(t, filepath.Join(p.Base, "foreign"))
	foreign.Git(foreign.Root, "worktree", "add", "-q", "--detach", lane, "main")
	if err := os.WriteFile(filepath.Join(lane, "README"), []byte("foreign\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.Config(testkit.Set("lanes.count", 1), testkit.Set("agents.roles.integrator", ""))
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	if lanes := cfg.Lanes(); len(lanes) != 1 || lanes[0].Dir != lane {
		t.Fatalf("precondition: configured lanes = %+v, want L-01 at %s", lanes, lane)
	}
	if list := p.Git(p.Root, "worktree", "list", "--porcelain"); strings.Contains(list, "worktree "+lane+"\n") {
		t.Fatalf("precondition: the project lists the foreign worktree %s:\n%s", lane, list)
	}
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	fk := p.Herdr()
	srv := herdrtest.Serve(t, fk)
	out := &bytes.Buffer{}
	f := &sleepServe{root: p.Root, up: true}
	s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
		H: &herdr.Socket{Path: srv.Path}, Ask: f.ask, Call: f.call, Free: true, Wait: 100 * time.Millisecond}
	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("stop --free: exit %d\n%s", rc, out)
	}
	if b, err := os.ReadFile(filepath.Join(lane, "README")); err != nil || string(b) != "foreign\n" {
		t.Errorf("the foreign worktree %s was touched: %q, %v", lane, b, err)
	}
	if list := foreign.Git(foreign.Root, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+lane+"\n") {
		t.Errorf("the foreign repository no longer lists %s:\n%s", lane, list)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.Contains(lines[len(lines)-1], "(0 worktrees)") {
		t.Errorf("last line %q, want no worktrees freed", lines[len(lines)-1])
	}
}

// Serve puts its own project to sleep: with a day without an agent on record, no agent and no open work, obor serve
// ends by itself with the marker written, the owner told once, and an undelivered line still in the log; obor lead then
// wakes the project, and the count starts again.
func TestServeSleepsAndLeadWakesIt(t *testing.T) {
	p := testkit.New(t)
	p.Config(testkit.Set("agents.roles.lead", "opus"))
	bin := filepath.Join(p.Base, "bin") // launchd knows no job of this project: the real one is never asked
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "launchctl"), []byte("#!/bin/sh\nexit 113\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	x := &leadFx{p: p, f: herdrtest.New()}
	x.f.Workspaces = []herdr.Workspace{{ID: "w1", Label: "proj"}}
	x.srv = herdrtest.Serve(t, x.f)
	// HOME: no obor app there, so the owner's note goes to the fake terminal and never to this machine's desktop.
	env := []string{"HOME=" + filepath.Join(p.Base, "home"), "OBOR_STATE_HOME=" + filepath.Join(p.Base, "state-home"),
		"HERDR_SOCKET_PATH=" + x.srv.Path, "PATH=" + bin + ":" + os.Getenv("PATH")}
	appendFacts(t, p.Root, logFact{"msg", "message", `{"to":"pj-lead","from":"obor","line":"[obor] still here"}`})
	// The terminal is the one serve last connected to: no restore holds the first pass, which would cost a 30 s tick.
	fi, err := os.Stat(x.srv.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := project.WriteAtomic(app.InstanceFile(p.Root), []byte(fi.ModTime().UTC().Format(time.RFC3339Nano)+"\n")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := project.WriteNoAgent(p.Root, project.NoAgent{Since: now.Add(-25 * time.Hour), Seen: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	log := func(serve *serveOut) string {
		b, _ := os.ReadFile(stopLog(p.Root))
		return serve.String() + "\nstop.log:\n" + string(b)
	}

	cmd, serveLog := startServe(t, p.Root, env)
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("serve ended with %v, want exit 0\n%s", err, log(serveLog))
		}
	case <-time.After(time.Minute):
		t.Fatalf("serve still runs\n%s", log(serveLog))
	}
	if !waitFor(func() bool { return project.Stopped(p.Root) }) {
		t.Fatalf("no marker after serve's end\n%s", log(serveLog))
	}
	if project.Stopping(p.Root) || project.NewLock(app.FlockFile(p.Root)).Held() {
		t.Errorf("the stopping file or serve's lock is left\n%s", log(serveLog))
	}
	if rc, stdout, _ := run(t, p.Root, env, "status"); rc != 0 || !strings.Contains(stdout, project.AsleepLine) {
		t.Errorf("obor status: exit %d, want %q in\n%s", rc, project.AsleepLine, stdout)
	}
	told := func() int { return strings.Count(x.calls(), project.AsleepLine) }
	if !waitFor(func() bool { return told() > 0 }) || told() != 1 {
		t.Errorf("the owner was told %d times, want once\n%s", told(), log(serveLog))
	}

	fakeLaunchctl(t)
	cfg, _, err := config.LoadReader(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r := leadRun{dir: p.Root, kit: p.Base, env: p.Env(env...), t: fakeTerminal(x.srv.Client(), p.Env(env...)), out: &out, tune: x.launcher,
		wake: &sleeper{Cfg: cfg, Env: p.Env(env...), Cwd: p.Root, Out: &out, Wait: 30 * time.Second}}
	lead := make(chan int, 1)
	go func() { lead <- r.run(context.Background(), nil) }()
	if !waitFor(func() bool { return !project.Stopped(p.Root) }) {
		t.Fatal("obor lead did not take the marker")
	}
	cmd, serveLog = startServe(t, p.Root, env) // launchd's part of obor start
	if rc := <-lead; rc != 0 || !strings.Contains(out.String(), "STARTED proj") || !strings.Contains(out.String(), "OK pj-lead runs") {
		t.Fatalf("obor lead: exit %d\n%s\n%s", rc, out.String(), log(serveLog))
	}
	st, err := wire.Ask(context.Background(), wire.SocketPath(p.Root))
	if err != nil || st.Project == nil {
		t.Fatalf("serve does not answer after the wake: %v\n%s", err, log(serveLog))
	}
	if st.Project.Paused != nil {
		t.Errorf("pause %q in force after the wake", st.Project.Paused.Why)
	}
	recs, err := event.ReadLog(p.Root)
	if err != nil || !slices.ContainsFunc(recs, func(r event.Record) bool { return strings.Contains(string(r.Data), "still here") }) {
		t.Errorf("the undelivered line is not in the log: %v", err)
	}
	if n, err := project.ReadNoAgent(p.Root); err != nil || !n.Since.IsZero() && n.Since.Before(now) {
		t.Errorf("the count goes on from %s, %v: want it started again", n.Since, err)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()
}
