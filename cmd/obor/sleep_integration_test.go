//go:build integration

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"obor/internal/app/port"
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
	if err := os.WriteFile(filepath.Join(l1, ".task-done.md"), []byte(strings.Repeat("i", 2048)), 0o644); err != nil {
		t.Fatal(err)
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

// With an open task (a lane on task/T-01, its dispatch in the log) every lane stays on both entry paths, clean or
// not, with one line naming the task, while a clean stray worktree is removed.
func TestStopFreeKeepsEveryLaneWithAnOpenTaskOnBothEntryPaths(t *testing.T) {
	for _, c := range []struct {
		name    string
		running bool
	}{
		{"running --force --free", true},
		{"already stopped --free", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := testkit.NewPlain(t)
			held, unheld := p.PlainLane("L-01", "task/T-01"), p.PlainLane("L-02", "")
			p.Config(testkit.Set("agents.roles.integrator", ""))
			p.Dispatched("L-01")
			if row, ok := p.Row("L-01"); !ok || row.Task != "T-01" {
				t.Fatalf("precondition: lane L-01 row %+v, want T-01", row)
			}
			cfg, warn, err := config.LoadReader(p.Root)
			if err != nil || warn != "" {
				t.Fatal(err, warn)
			}
			stray := filepath.Join(cfg.LanesDir(), "stray")
			if err := os.MkdirAll(stray, 0o755); err != nil {
				t.Fatal(err)
			}
			fk := p.Herdr()
			srv := herdrtest.Serve(t, fk)
			out := &bytes.Buffer{}
			pr := &freeGitFake{trees: []port.PruneTree{{Dir: held}, {Dir: unheld}, {Dir: stray}}}
			f := &sleepServe{root: p.Root, up: true, tasks: []wire.TaskStatus{{Task: "T-01", Lane: "L-01", State: "working"}}}
			s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
				H: &herdr.Socket{Path: srv.Path}, Ask: f.ask, Call: f.call, Pruner: pr, Free: true, Force: true,
				Wait: 100 * time.Millisecond}
			if c.running {
				paneServe(t, s, f, true)
			} else if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
				t.Fatal(err)
			}
			if rc := s.stop(context.Background()); rc != 0 {
				t.Fatalf("stop --free: exit %d\n%s", rc, out)
			}
			for _, dir := range []string{held, unheld} {
				if _, err := os.Stat(dir); err != nil {
					t.Errorf("the lane %s went: %v", dir, err)
				}
			}
			if _, err := os.Stat(stray); !os.IsNotExist(err) {
				t.Errorf("the clean stray worktree was not removed: %v", err)
			}
			if !strings.Contains(out.String(), "free: lanes kept: open tasks T-01 (") ||
				!strings.Contains(out.String(), "free: "+unheld+": kept (open tasks hold the lanes; ignored ") {
				t.Errorf("the line naming T-01 and the kept lanes:\n%s", out)
			}
			if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.HasPrefix(lines[len(lines)-1],
				"free: total freed ") || !strings.Contains(lines[len(lines)-1], "(1 worktrees)") {
				t.Errorf("last line %q, want the total freed for one worktree", lines[len(lines)-1])
			}
		})
	}
}
