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

	"obor/internal/config"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
	"obor/internal/testkit"
)

// A stopped project with real git worktrees: obor stop --free removes its clean lanes, role worktrees, merge,
// merge-nightly and a stray registered worktree under lanes.dir, keeps a dirty lane and a worktree outside lanes.dir,
// leaves the main checkout and the marker; obor start wakes it and serve's existing lane-add path adds the freed
// lanes back and runs lanes.setup in each.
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
	s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
		H: &herdr.Socket{Path: srv.Path}, Ask: f.ask, Call: f.call, Free: true, Wait: 100 * time.Millisecond}
	ctx := context.Background()
	if rc := s.stop(ctx); rc != 0 {
		t.Fatalf("stop --free: exit %d\n%s", rc, out)
	}
	for _, dir := range append([]string{l1, l2, merge, nightly, stray}, roles...) {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s still there after stop --free: %v", dir, err)
		}
	}
	if !strings.Contains(out.String(), "free: "+l1+": removed ") || !strings.Contains(out.String(), "ignored 2.0 KiB") {
		t.Errorf("L-01's freed line with its ignored size:\n%s", out)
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
