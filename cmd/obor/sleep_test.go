package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/store"
	"obor/internal/testkit"
)

// stopCall is one agent stop a sleeper asked for.
type stopCall struct {
	agent, pane string
	force       bool
}

// freeGitFake is freeGit over test dirs: dirt, ignored sizes and removal failures are maps, RemoveTree removes the dir
// unless it fails; onRemove runs at the removal call.
type freeGitFake struct {
	trees     []port.PruneTree
	dirt      map[string]string
	ignored   map[string]int64
	removeErr map[string]error
	onRemove  func(dir string)
	removed   []string
}

func (f *freeGitFake) Trees(context.Context) ([]port.PruneTree, error) { return f.trees, nil }
func (f *freeGitFake) Dirt(_ context.Context, dir string) (string, error) {
	return f.dirt[dir], nil
}
func (f *freeGitFake) IgnoredBytes(_ context.Context, dir string) (int64, error) {
	return f.ignored[dir], nil
}
func (f *freeGitFake) RemoveTree(_ context.Context, dir string) error {
	if f.onRemove != nil {
		f.onRemove(dir)
	}
	if err := f.removeErr[dir]; err != nil {
		return err
	}
	f.removed = append(f.removed, dir)
	return os.RemoveAll(dir)
}

// sleepServe is serve as a sleeper sees it: up or down, its open tasks and its pause; each request recorded (method,
// call) and answered as serve does (a pause sets or clears its pause).
type sleepServe struct {
	root   string
	up     bool
	tasks  []wire.TaskStatus
	paused *event.Pause
	calls  []string // "<method> <task|lane|note|clear>"
	asks   int
	// awake is what its status says keeps the project awake; onAsk runs before each status answer (nil: nothing).
	awake string
	onAsk func()
	// onExit is serve's graceful exit on the exit request (nil: it answers, nothing ends).
	onExit func()
	// deletes is what its status says of the session.delete rule, one answer each (the first until armed, then the
	// next on each ask, the last staying): its to-delete count and the panes it still shows running an agent.
	deletes []deleteAnswer
	armed   bool
}

// deleteAnswer is one status answer's session.delete count and the panes it shows running an agent.
type deleteAnswer struct {
	n     int
	panes []string
}

func (f *sleepServe) ask(context.Context) (wire.Status, error) {
	f.asks++
	if f.onAsk != nil {
		f.onAsk()
	}
	if !f.up {
		return wire.Status{}, errors.New("serve down")
	}
	ps := &wire.ProjectStatus{Root: f.root, Tasks: f.tasks, Paused: f.paused, Awake: f.awake}
	if len(f.deletes) > 0 {
		d := f.deletes[0]
		if f.armed && len(f.deletes) > 1 {
			f.deletes = f.deletes[1:]
		}
		ps.SessionsToDelete = d.n
		for _, pane := range d.panes {
			ps.Agents = append(ps.Agents, wire.AgentStatus{Pane: pane, Agent: "claude"})
		}
	}
	return wire.Status{Project: ps}, nil
}

func (f *sleepServe) call(_ context.Context, r wire.Req) (string, error) {
	if !f.up {
		return "", errors.New("serve down")
	}
	switch c := r.(type) {
	case *wire.PauseReq:
		if c.Clear {
			f.calls = append(f.calls, "pause --clear")
			f.paused = nil
			return "PAUSE CLEARED", nil
		}
		f.calls = append(f.calls, "pause "+c.Why)
		f.paused = &event.Pause{Why: c.Why, Until: c.Until}
		if c.Until != 0 {
			return "PAUSED until " + time.Unix(c.Until, 0).Format("15:04"), nil
		}
		return "PAUSED until cleared", nil
	case *wire.ExitReq:
		f.calls = append(f.calls, "exit")
		if f.onExit != nil {
			f.onExit()
		}
		return "EXITING", nil
	}
	return "", errors.New("unexpected " + r.Method())
}

// sleepFx is a project with lane L-01 registered in the machine's list (the test's state home), a sleeper on it run
// from the main checkout as the owner, whose serve is a sleepServe (up, nothing open), whose agent stops are recorded
// and whose herdr is a fake with no panes.
func sleepFx(t *testing.T) (p *testkit.Project, s *sleeper, out *bytes.Buffer, stops *[]stopCall, f *sleepServe) {
	t.Helper()
	p = testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-02")
	p.Config()
	out, stops = &bytes.Buffer{}, &[]stopCall{}
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	env := p.Env("PATH=" + os.Getenv("PATH"))
	if _, err := project.Register(p.Root, env); err != nil {
		t.Fatal(err)
	}
	f = &sleepServe{root: p.Root, up: true}
	// Wait is the serve wait a stop may sit out: 100ms, the loop's own poll (sleep.go's stopServe), long enough for a
	// test that must see the deadline pass and short enough not to (300ms raced the deadline).
	s = &sleeper{Cfg: cfg, Env: env, Cwd: p.Root, Out: out, Why: "obor stop", Wait: 100 * time.Millisecond,
		H: &herdr.Socket{Path: herdrtest.Serve(t, p.Herdr()).Path}, Ask: f.ask, Call: f.call,
		Stop: func(_ context.Context, agent, pane string, force bool) (string, error) {
			*stops = append(*stops, stopCall{agent, pane, force})
			return "STOPPED " + agent + " (pane " + pane + ")", nil
		}}
	return p, s, out, stops, f
}

// obor stop --free on an already-stopped project: --dry-run lists every worktree under lanes.dir (lanes, roles,
// merge, merge-nightly, a stray registered tree), keeps the dirty one with its reason and shows each one's ignored
// bytes, removing nothing; --free removes the clean ones, leaves the dirty lane, the main checkout, a worktree outside
// lanes.dir and the stop's marker untouched, and ends with the total freed. The last line in the dry run is the total
// it would free.
func TestStopFreeDryRunAndFree(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	for _, lane := range []string{"L-01", "L-02"} {
		p.PlainLane(lane, "")
	}
	p.Config()
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	merge, nightly := p.Worktree(p.LaneDir("merge"), ""), p.Worktree(p.LaneDir("merge-nightly"), "")
	stray := p.Worktree(p.LaneDir("nightly"), "")
	outside := p.Worktree(filepath.Join(p.Base, "elsewhere", "personal"), "")
	mainSentinel := p.Write("main-sentinel", "stays\n")
	dirtyFile := p.Write(filepath.Join(p.LaneDir("L-02"), "dirty.txt"), "work\n")
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	pr := &freeGitFake{trees: []port.PruneTree{{Dir: p.Root}}, dirt: map[string]string{
		p.LaneDir("L-02"): "dirty (1 paths, as dirty.txt)",
	}, ignored: map[string]int64{
		p.LaneDir("L-01"): 2048, p.LaneDir("L-02"): 512, merge: 3072, nightly: 4096, stray: 1024,
		p.LaneDir("reviewer"): 1024, p.LaneDir("deep_dive"): 1024, p.LaneDir("integrator"): 1024,
	}}
	clean := []string{p.LaneDir("L-01"), p.LaneDir("reviewer"), p.LaneDir("deep_dive"), p.LaneDir("integrator"), merge,
		nightly, stray}
	for _, dir := range clean {
		pr.trees = append(pr.trees, port.PruneTree{Dir: dir})
	}
	pr.trees = append(pr.trees, port.PruneTree{Dir: p.LaneDir("L-02")}, port.PruneTree{Dir: outside})
	var wantTotal int64
	for _, dir := range clean {
		n, err := dirBytes(dir)
		if err != nil {
			t.Fatal(err)
		}
		wantTotal += n
	}
	f := &sleepServe{root: p.Root, up: true}
	s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
		H: &herdr.Socket{Path: herdrtest.Serve(t, p.Herdr()).Path}, Ask: f.ask, Call: f.call, Pruner: pr,
		Free: true, DryRun: true, Wait: 100 * time.Millisecond}
	ctx := context.Background()

	if rc := s.stop(ctx); rc != 0 {
		t.Fatalf("stop --free --dry-run: exit %d\n%s", rc, out)
	}
	if len(pr.removed) != 0 {
		t.Errorf("dry run removed %q", pr.removed)
	}
	for _, dir := range clean {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("dry run removed %s: %v", dir, err)
		}
		if !strings.Contains(out.String(), "free: "+dir+": would remove ") {
			t.Errorf("no would-remove line for %s:\n%s", dir, out)
		}
	}
	if !strings.Contains(out.String(), "free: "+p.LaneDir("L-02")+": kept (dirty (1 paths, as dirty.txt); ignored 512 B)") {
		t.Errorf("the dirty lane's kept line:\n%s", out)
	}
	if !strings.Contains(out.String(), "ignored 2.0 KiB") || !strings.Contains(out.String(), "ignored 4.0 KiB") {
		t.Errorf("the ignored size lines:\n%s", out)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.HasPrefix(lines[len(lines)-1],
		"free: total would free "+humanSize(wantTotal)) {
		t.Errorf("last line %q, want the total would free", lines[len(lines)-1])
	}
	if strings.Contains(out.String(), "free: "+outside+":") || strings.Contains(out.String(), "free: "+p.Root+":") {
		t.Errorf("the outside worktree or main checkout is listed:\n%s", out)
	}

	out.Reset()
	s.DryRun = false
	if rc := s.stop(ctx); rc != 0 {
		t.Fatalf("stop --free: exit %d\n%s", rc, out)
	}
	if len(pr.removed) != len(clean) {
		t.Errorf("removed %q, want the %d clean worktrees", pr.removed, len(clean))
	}
	for _, dir := range clean {
		if !slices.Contains(pr.removed, dir) {
			t.Errorf("removed %q, missing %s", pr.removed, dir)
		}
	}
	for _, dir := range clean {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s still there: %v", dir, err)
		}
		if !strings.Contains(out.String(), "free: "+dir+": removing ") ||
			!strings.Contains(out.String(), "free: "+dir+": removed\n") {
			t.Errorf("no removing and removed lines for %s:\n%s", dir, out)
		}
	}
	if _, err := os.Stat(dirtyFile); err != nil {
		t.Errorf("the dirty lane or its file went: %v", err)
	}
	if !strings.Contains(out.String(), "free: "+p.LaneDir("L-02")+": kept (dirty (1 paths, as dirty.txt); ignored 512 B)") {
		t.Errorf("the dirty lane's kept line:\n%s", out)
	}
	if !strings.Contains(out.String(), "free: "+nightly+": removed\n") ||
		!strings.Contains(out.String(), "ignored 4.0 KiB") {
		t.Errorf("the nightly's line:\n%s", out)
	}
	for _, kept := range []string{mainSentinel, outside, project.StoppedFile(p.Root)} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was touched: %v", kept, err)
		}
	}
	if slices.Contains(pr.removed, p.Root) || slices.Contains(pr.removed, outside) {
		t.Errorf("removed the main checkout or an outside worktree: %q", pr.removed)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.HasPrefix(lines[len(lines)-1],
		"free: total freed "+humanSize(wantTotal)) {
		t.Errorf("last line %q, want the total freed", lines[len(lines)-1])
	}
}

// obor stop --free refuses on a project that races back to life: a live serve (its flock held), a live agent of the
// project, or a terminal whose panes cannot be listed; nothing is removed in any case.
func TestStopFreeRefusesALiveServeOrAgent(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "")
	p.Config()
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	fk := p.Herdr()
	srv := herdrtest.Serve(t, fk)
	out := &bytes.Buffer{}
	pr := &freeGitFake{trees: []port.PruneTree{{Dir: p.LaneDir("L-01")}}}
	f := &sleepServe{root: p.Root, up: true}
	s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
		H: &herdr.Socket{Path: srv.Path}, Ask: f.ask, Call: f.call, Pruner: pr, Free: true, Wait: 100 * time.Millisecond}
	ctx := context.Background()

	held := project.NewLock(app.FlockFile(p.Root))
	if ok, err := held.Try(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if rc := s.stop(ctx); rc != 1 || !strings.Contains(out.String(), "FAIL free: obor serve is running for "+p.Root) {
		t.Errorf("live serve: exit %d\n%s", rc, out)
	}
	if err := held.Unlock(); err != nil {
		t.Fatal(err)
	}
	if len(pr.removed) != 0 {
		t.Errorf("a live serve: removed %q", pr.removed)
	}

	out.Reset()
	fk.Agent("w1:p1", "pj-l-01", "working", p.LaneDir("L-01")).Label = "pj-l-01"
	if rc := s.stop(ctx); rc != 1 || !strings.Contains(out.String(), "FAIL free: agent pj-l-01 still runs in pane w1:p1") {
		t.Errorf("live agent: exit %d\n%s", rc, out)
	}
	if len(pr.removed) != 0 {
		t.Errorf("a live agent: removed %q", pr.removed)
	}

	out.Reset()
	s.H = &herdr.Socket{Path: filepath.Join(t.TempDir(), "none.sock")}
	if rc := s.stop(ctx); rc != 1 || !strings.Contains(out.String(), "FAIL free: the terminal's panes not listed") {
		t.Errorf("terminal down: exit %d\n%s", rc, out)
	}
	if _, err := os.Stat(p.LaneDir("L-01")); err != nil {
		t.Errorf("L-01 went: %v", err)
	}
}

// obor stop --free on a running project stops it first, then frees its clean worktrees: the marker, serve's exit and
// the total freed last.
func TestStopFreeStopsThenFrees(t *testing.T) {
	p, s, out, _, f := sleepFx(t)
	paneServe(t, s, f, true)
	pr := &freeGitFake{trees: []port.PruneTree{{Dir: p.LaneDir("L-01")}}, ignored: map[string]int64{p.LaneDir("L-01"): 1024}}
	s.Pruner, s.Free = pr, true
	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("stop --free: exit %d\n%s", rc, out)
	}
	if !project.Stopped(p.Root) || !slices.Contains(pr.removed, p.LaneDir("L-01")) {
		t.Errorf("marker %v, removed %q: want stopped and L-01 removed", project.Stopped(p.Root), pr.removed)
	}
	if !strings.Contains(out.String(), "ignored 1.0 KiB") {
		t.Errorf("free's lines:\n%s", out)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.HasPrefix(lines[len(lines)-1], "free: total freed ") {
		t.Errorf("last line %q, want the total freed", lines[len(lines)-1])
	}
}

// freeCase is a plain project with clean-looking lanes L-01 and L-02 and a sleeper for obor stop --force --free
// (running: serve in a pane, one open task on L-01) or for obor stop --free on the stopped project (marker written).
func freeCase(t *testing.T, running bool) (*testkit.Project, *sleeper, *bytes.Buffer) {
	t.Helper()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "")
	p.PlainLane("L-02", "")
	p.Config()
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	for _, dir := range cfg.RoleWorktrees() {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	out := &bytes.Buffer{}
	f := &sleepServe{root: p.Root, up: true, tasks: []wire.TaskStatus{{Task: "T-01", Lane: "L-01", State: "working"}}}
	s := &sleeper{Cfg: cfg, Env: p.Env("PATH=" + os.Getenv("PATH")), Cwd: p.Root, Out: out, Why: "obor stop",
		H: &herdr.Socket{Path: herdrtest.Serve(t, p.Herdr()).Path}, Ask: f.ask, Call: f.call,
		Free: true, Force: true, Wait: 100 * time.Millisecond}
	if running {
		paneServe(t, s, f, true)
	} else if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	return p, s, out
}

// logFact is one fact of a task in the project's event log, as serve records it (attempt 1).
type logFact struct{ task, step, data string }

// appendFacts appends facts to the project's event log in order.
func appendFacts(t *testing.T, root string, facts ...logFact) {
	t.Helper()
	db, err := store.OpenRW(event.DBFile(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log, _, err := event.OpenLog(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range facts {
		if _, err := log.Append(event.Record{Task: f.task, Attempt: 1, Step: f.step, Kind: event.KindFact,
			Data: []byte(f.data)}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// obor stop --free frees the lanes only while the project has no open task (the event log's fold, not the lanes
// table), on both entry paths: the clean lanes go with none dispatched ever or with every task merged or dropped;
// every lane stays, one line naming the open tasks, with a task whose lane row is prepared, a dispatch whose prepare
// failed (no row), and a reused lane whose older task landed while the new dispatch is open. A worktree that is no
// lane goes by cleanliness in every case.
func TestStopFreeFreesLanesOnlyWithNoOpenTask(t *testing.T) {
	dispatch := func(task, lane string) logFact { return logFact{task, "dispatch", `{"lane":"` + lane + `"}`} }
	cases := []struct {
		name  string
		setup func(t *testing.T, p *testkit.Project)
		open  string // the open tasks the one line names ("": none open, the lanes go)
	}{
		{"no task ever dispatched", func(*testing.T, *testkit.Project) {}, ""},
		{"all tasks merged or dropped", func(t *testing.T, p *testkit.Project) {
			appendFacts(t, p.Root, dispatch("T-01", "L-01"), logFact{"T-01", "merged", `{"head":"abc"}`},
				dispatch("T-02", "L-02"), logFact{"T-02", "dropped", `{}`})
		}, ""},
		{"a task with a prepared lane row on a clean branch", func(t *testing.T, p *testkit.Project) {
			p.State("L-01", map[string]any{"task": "T-01", "branch": "task/T-01"})
			appendFacts(t, p.Root, dispatch("T-01", "L-01"))
		}, "T-01"},
		{"a dispatch whose prepare failed (no lane row)", func(t *testing.T, p *testkit.Project) {
			if _, ok := p.Row("L-01"); ok {
				t.Fatal("precondition: L-01 has a lane row")
			}
			appendFacts(t, p.Root, dispatch("T-01", "L-01"))
		}, "T-01"},
		{"a reused lane with an older landed row and a new open dispatch", func(t *testing.T, p *testkit.Project) {
			p.State("L-01", map[string]any{"task": "T-00", "branch": "task/T-00", "head": "old", "landed": true})
			appendFacts(t, p.Root, dispatch("T-00", "L-01"), logFact{"T-00", "merged", `{"head":"old"}`},
				dispatch("T-09", "L-01"))
		}, "T-09"},
	}
	for _, c := range cases {
		for _, path := range []struct {
			name    string
			running bool
		}{{"running --force --free", true}, {"already stopped --free", false}} {
			t.Run(c.name+"/"+path.name, func(t *testing.T) {
				p, s, out := freeCase(t, path.running)
				l1, l2, stray := p.LaneDir("L-01"), p.LaneDir("L-02"), p.LaneDir("stray")
				if err := os.MkdirAll(stray, 0o755); err != nil {
					t.Fatal(err)
				}
				c.setup(t, p)
				pr := &freeGitFake{trees: []port.PruneTree{{Dir: l1}, {Dir: l2}, {Dir: stray}},
					ignored: map[string]int64{l1: 1024}}
				s.Pruner = pr
				if rc := s.stop(context.Background()); rc != 0 {
					t.Fatalf("stop --free: exit %d\n%s", rc, out)
				}
				if !slices.Contains(pr.removed, stray) {
					t.Errorf("removed %q: want the clean non-lane worktree removed", pr.removed)
				}
				if c.open == "" {
					if !slices.Contains(pr.removed, l1) || !slices.Contains(pr.removed, l2) ||
						strings.Contains(out.String(), "lanes kept") {
						t.Errorf("no task is open: removed %q, want both lanes\n%s", pr.removed, out)
					}
					return
				}
				if slices.Contains(pr.removed, l1) || slices.Contains(pr.removed, l2) || len(pr.removed) != 1 {
					t.Errorf("removed %q: want the stray worktree only", pr.removed)
				}
				for _, dir := range []string{l1, l2} {
					if _, err := os.Stat(dir); err != nil {
						t.Errorf("the lane %s went: %v", dir, err)
					}
				}
				if got := strings.Count(out.String(), "free: lanes kept: open tasks "+c.open+" ("); got != 1 {
					t.Errorf("the line naming the open tasks %q appeared %d times:\n%s", c.open, got, out)
				}
				if !strings.Contains(out.String(), "free: "+l1+": kept (open tasks hold the lanes; ignored 1.0 KiB)") {
					t.Errorf("the kept lane's line:\n%s", out)
				}
			})
		}
	}
}

// obor stop --free --dry-run decides as --free does: with an open task it says the lanes are kept and would remove
// the clean non-lane worktree, removing nothing.
func TestStopFreeDryRunWithAnOpenTaskKeepsLanes(t *testing.T) {
	p, s, out := freeCase(t, false)
	l1, l2, stray := p.LaneDir("L-01"), p.LaneDir("L-02"), p.LaneDir("stray")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	appendFacts(t, p.Root, logFact{"T-01", "dispatch", `{"lane":"L-01"}`})
	pr := &freeGitFake{trees: []port.PruneTree{{Dir: l1}, {Dir: l2}, {Dir: stray}}}
	s.Pruner, s.DryRun = pr, true
	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("stop --free --dry-run: exit %d\n%s", rc, out)
	}
	for _, want := range []string{"free: lanes kept: open tasks T-01 (", "free: " + l1 + ": kept (open tasks hold the lanes",
		"free: " + l2 + ": kept (open tasks hold the lanes", "free: " + stray + ": would remove ",
		"free: total would free "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if len(pr.removed) != 0 {
		t.Errorf("a dry run removed %q", pr.removed)
	}
	for _, dir := range []string{l1, l2, stray} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("a dry run took %s: %v", dir, err)
		}
	}
}

// obor stop --free with an unreadable event log fails closed on both entry paths: nothing is removed, lanes or
// not, and the FAIL line names why.
func TestStopFreeUnreadableLogRemovesNothing(t *testing.T) {
	for _, c := range []struct {
		name    string
		running bool
	}{
		{"running --force --free", true},
		{"already stopped --free", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, s, out := freeCase(t, c.running)
			stray := p.LaneDir("stray")
			if err := os.MkdirAll(stray, 0o755); err != nil {
				t.Fatal(err)
			}
			pr := &freeGitFake{trees: []port.PruneTree{{Dir: p.LaneDir("L-01")}, {Dir: p.LaneDir("L-02")}, {Dir: stray}}}
			s.Pruner = pr
			p.Write(".obor/state/obor.db", "not a sqlite database\n")
			if rc := s.stop(context.Background()); rc != 1 ||
				!strings.Contains(out.String(), "FAIL free: the event log not read (") ||
				!strings.Contains(out.String(), "nothing removed") {
				t.Errorf("exit %d\n%s", rc, out)
			}
			if len(pr.removed) != 0 {
				t.Errorf("an unreadable log removed %q", pr.removed)
			}
			for _, dir := range []string{p.LaneDir("L-01"), p.LaneDir("L-02"), stray} {
				if _, err := os.Stat(dir); err != nil {
					t.Errorf("%s went: %v", dir, err)
				}
				if strings.Contains(out.String(), "free: "+dir+":") {
					t.Errorf("a worktree line came out despite the unreadable log:\n%s", out)
				}
			}
		})
	}
}

// Against the fake remover, a worktree's path, total and ignored size print before RemoveTree, its removed line
// after it, and a failed removal prints its failure line after the size line; the total freed stays last.
func TestStopFreePrintsSizeBeforeRemovalAndFailureAfter(t *testing.T) {
	t.Run("removed", func(t *testing.T) {
		p, s, out := freeCase(t, false)
		if err := os.RemoveAll(p.LaneDir("L-02")); err != nil {
			t.Fatal(err)
		}
		dir := p.LaneDir("L-01")
		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("12345"), 0o644); err != nil {
			t.Fatal(err)
		}
		size, err := dirBytes(dir)
		if err != nil {
			t.Fatal(err)
		}
		pr := &freeGitFake{trees: []port.PruneTree{{Dir: dir}}, ignored: map[string]int64{dir: 2048}}
		var atRemove string
		pr.onRemove = func(got string) {
			if got != dir {
				t.Errorf("RemoveTree(%q), want %q", got, dir)
			}
			atRemove = out.String()
		}
		s.Pruner = pr
		if rc := s.stop(context.Background()); rc != 0 {
			t.Fatalf("stop --free: exit %d\n%s", rc, out)
		}
		want := fmt.Sprintf("free: %s: removing %s (ignored 2.0 KiB)", dir, humanSize(size))
		if !strings.Contains(atRemove, want) {
			t.Errorf("at RemoveTree the size line %q was not printed:\n%s", want, atRemove)
		}
		if strings.Contains(atRemove, "free: "+dir+": removed") {
			t.Errorf("the removed line printed before RemoveTree:\n%s", atRemove)
		}
		if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "free: "+dir+": removed\n") {
			t.Errorf("the size and removed lines:\n%s", out)
		}
		if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); lines[len(lines)-1] !=
			"free: total freed "+humanSize(size)+" (1 worktrees)" {
			t.Errorf("last line %q, want the total freed", lines[len(lines)-1])
		}
	})
	t.Run("failure", func(t *testing.T) {
		p, s, out := freeCase(t, false)
		if err := os.RemoveAll(p.LaneDir("L-02")); err != nil {
			t.Fatal(err)
		}
		dir := p.LaneDir("L-01")
		pr := &freeGitFake{
			trees:     []port.PruneTree{{Dir: dir}},
			ignored:   map[string]int64{dir: 2048},
			removeErr: map[string]error{dir: errors.New("disk busy")},
		}
		var atRemove string
		pr.onRemove = func(string) { atRemove = out.String() }
		s.Pruner = pr
		if rc := s.stop(context.Background()); rc != 1 {
			t.Fatalf("stop --free: exit %d\n%s", rc, out)
		}
		if !strings.Contains(atRemove, "free: "+dir+": removing ") || !strings.Contains(atRemove, "ignored 2.0 KiB") {
			t.Errorf("at RemoveTree the size line was not printed:\n%s", atRemove)
		}
		want := "FAIL free: " + dir + ": not removed: disk busy"
		if strings.Contains(atRemove, want) {
			t.Errorf("the failure line printed before RemoveTree:\n%s", atRemove)
		}
		before, after, ok := strings.Cut(out.String(), want)
		if !ok || !strings.Contains(before, "free: "+dir+": removing ") || strings.Contains(after, want) {
			t.Errorf("the failure line %q did not follow the size line:\n%s", want, out)
		}
		if strings.Contains(out.String(), "free: "+dir+": removed\n") {
			t.Errorf("a failed removal printed a removed line:\n%s", out)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the failed removal took the dir: %v", err)
		}
	})
}

// When git's removal fails after dropping the worktree's registration, the folder git left is removed, saying how
// many files were left, and the next worktree is still handled.
func TestStopFreeRemovesFolderGitUnregistered(t *testing.T) {
	p, s, out := freeCase(t, false)
	l1, l2 := p.LaneDir("L-01"), p.LaneDir("L-02")
	pr := &freeGitFake{
		trees:     []port.PruneTree{{Dir: l1}, {Dir: l2}},
		removeErr: map[string]error{l1: errors.New("Directory not empty")},
	}
	pr.onRemove = func(dir string) {
		if dir != l1 {
			return
		}
		// git removed the files it knew and dropped the registration, then .DS_Store appeared.
		if err := os.RemoveAll(l1); err != nil {
			t.Error(err)
		}
		if err := os.MkdirAll(l1, 0o755); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(filepath.Join(l1, ".DS_Store"), []byte("x"), 0o644); err != nil {
			t.Error(err)
		}
		pr.trees = slices.DeleteFunc(pr.trees, func(tr port.PruneTree) bool { return tr.Dir == l1 })
	}
	s.Pruner = pr
	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("stop --free: exit %d\n%s", rc, out)
	}
	if _, err := os.Stat(l1); !os.IsNotExist(err) {
		t.Errorf("git's leftover folder %s was not removed: %v", l1, err)
	}
	if _, err := os.Stat(l2); !os.IsNotExist(err) {
		t.Errorf("the next worktree %s was not handled: %v", l2, err)
	}
	if !strings.Contains(out.String(), "free: "+l1+": removed (git left 1 files)\n") {
		t.Errorf("the leftover-removal line:\n%s", out)
	}
	if !strings.Contains(out.String(), "free: "+l2+": removed\n") {
		t.Errorf("the next worktree's removed line:\n%s", out)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); !strings.Contains(lines[len(lines)-1], "(2 worktrees)") {
		t.Errorf("last line %q, want both worktrees counted", lines[len(lines)-1])
	}
}

// A failed removal git still lists keeps the folder with one failure line, goes on to the next worktree, counts
// only what went and exits nonzero.
func TestStopFreeFailureWhileGitStillListsGoesOn(t *testing.T) {
	p, s, out := freeCase(t, false)
	l1, l2 := p.LaneDir("L-01"), p.LaneDir("L-02")
	wantSize, err := dirBytes(l2)
	if err != nil {
		t.Fatal(err)
	}
	pr := &freeGitFake{
		trees:     []port.PruneTree{{Dir: l1}, {Dir: l2}},
		removeErr: map[string]error{l1: errors.New("Directory not empty")},
	}
	s.Pruner = pr
	if rc := s.stop(context.Background()); rc != 1 {
		t.Fatalf("stop --free: exit %d, want nonzero\n%s", rc, out)
	}
	if _, err := os.Stat(l1); err != nil {
		t.Errorf("the listed worktree %s was removed: %v", l1, err)
	}
	if _, err := os.Stat(l2); !os.IsNotExist(err) {
		t.Errorf("the next worktree %s was not handled: %v", l2, err)
	}
	if !strings.Contains(out.String(), "FAIL free: "+l1+": not removed: Directory not empty\n") {
		t.Errorf("the failure line:\n%s", out)
	}
	if !strings.Contains(out.String(), "free: "+l2+": removed\n") {
		t.Errorf("the next worktree's removed line:\n%s", out)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); lines[len(lines)-1] !=
		"free: total freed "+humanSize(wantSize)+" (1 worktrees)" {
		t.Errorf("last line %q, want only the removed worktree counted", lines[len(lines)-1])
	}
}

// An emptied real lanes.dir is removed when it holds nothing but a regular .DS_Store file; it is kept when it
// holds another file or .DS_Store is a directory, and a symlinked lanes.dir is kept with its target untouched.
func TestStopFreeRemovesOnlyDSStoreLanesDir(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, lanes string)
		gone  bool
	}{
		{"only .DS_Store file", func(t *testing.T, lanes string) {
			if err := os.WriteFile(filepath.Join(lanes, ".DS_Store"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"another file", func(t *testing.T, lanes string) {
			for _, name := range []string{".DS_Store", "notes.txt"} {
				if err := os.WriteFile(filepath.Join(lanes, name), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}, false},
		{".DS_Store is a directory", func(t *testing.T, lanes string) {
			if err := os.MkdirAll(filepath.Join(lanes, ".DS_Store"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, s, out := freeCase(t, false)
			l1, l2, lanes := p.LaneDir("L-01"), p.LaneDir("L-02"), filepath.Dir(p.LaneDir("L-01"))
			c.setup(t, lanes)
			pr := &freeGitFake{trees: []port.PruneTree{{Dir: l1}, {Dir: l2}}}
			s.Pruner = pr
			if rc := s.stop(context.Background()); rc != 0 {
				t.Fatalf("stop --free: exit %d\n%s", rc, out)
			}
			_, err := os.Stat(lanes)
			if c.gone {
				if !os.IsNotExist(err) {
					t.Errorf("lanes.dir %s still there with only .DS_Store: %v", lanes, err)
				}
				return
			}
			if err != nil {
				t.Errorf("lanes.dir %s went though it must be kept: %v", lanes, err)
			}
			if c.name == "another file" {
				if _, err := os.Stat(filepath.Join(lanes, "notes.txt")); err != nil {
					t.Errorf("lanes.dir's notes.txt was touched: %v", err)
				}
			}
			if c.name == ".DS_Store is a directory" {
				if info, err := os.Stat(filepath.Join(lanes, ".DS_Store")); err != nil || !info.IsDir() {
					t.Errorf("lanes.dir's .DS_Store directory was touched: %v, %v", info, err)
				}
			}
		})
	}
	t.Run("lanes.dir is a symlink", func(t *testing.T) {
		p, s, out := freeCase(t, false)
		l1, l2, lanes := p.LaneDir("L-01"), p.LaneDir("L-02"), filepath.Dir(p.LaneDir("L-01"))
		if err := os.RemoveAll(lanes); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(p.Base, "real-lanes")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, ".DS_Store"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, lanes); err != nil {
			t.Fatal(err)
		}
		s.Pruner = &freeGitFake{trees: []port.PruneTree{{Dir: l1}, {Dir: l2}}}
		if rc := s.stop(context.Background()); rc != 0 {
			t.Fatalf("stop --free: exit %d\n%s", rc, out)
		}
		if fi, err := os.Lstat(lanes); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("symlinked lanes.dir %s was not kept as a symlink: %v", lanes, err)
		}
		if _, err := os.Stat(filepath.Join(target, ".DS_Store")); err != nil {
			t.Errorf("symlinked lanes.dir's target was touched: %v", err)
		}
	})
}

// nothingDone: no marker, the project still registered, no agent stopped, no pause left in force.
func nothingDone(t *testing.T, p *testkit.Project, s *sleeper, stops []stopCall, f *sleepServe) {
	t.Helper()
	if project.Stopped(p.Root) || len(stops) != 0 {
		t.Errorf("marker %v, stops %v: want nothing done", project.Stopped(p.Root), stops)
	}
	if _, ok := project.RootOf("proj", s.Env); !ok {
		t.Error("the project left the machine's list")
	}
	if f.paused != nil {
		t.Errorf("pause %q left in force", f.paused.Why)
	}
}

// listedStopped: the project at root keeps its entry in the machine's list, marked stopped (project.Listed), and
// is not one obor projects or obor send find (RootOf).
func listedStopped(t *testing.T, env project.Env, root string) {
	t.Helper()
	if !slices.Contains(project.Listed(env), project.ListedProject{Project: project.Project{Name: "proj",
		Root: project.Physical(root)}, Stopped: true}) {
		t.Errorf("the machine's list %+v: want proj kept, marked stopped", project.Listed(env))
	}
	if _, ok := project.RootOf("proj", env); ok {
		t.Error("RootOf finds the stopped project")
	}
}

// pausedThenCleared: the stop set its pause and, refusing, cleared it.
func pausedThenCleared(t *testing.T, f *sleepServe, out *bytes.Buffer) {
	t.Helper()
	if len(f.calls) < 2 || f.calls[0] != "pause "+stopPause || f.calls[len(f.calls)-1] != "pause --clear" ||
		!strings.Contains(out.String(), "pause: PAUSE CLEARED") {
		t.Errorf("calls %q: want the stop's pause first and its clear last\n%s", f.calls, out)
	}
}

// serveDefinition is a serve job's installed definition naming root: the one fact a test's fake manager
// needs from it (the owner check reads the WorkingDirectory a launchd definition carries).
func serveDefinition(root string) []byte {
	return []byte("<key>WorkingDirectory</key>\n\t<string>" + root + "</string>\n")
}

// launchdServe makes serve the manager's (darwin; the fake launchctl answers pid 4242) or, with pid not 4242, one in a pane:
// its definition installed and loaded, serve.flock naming pid (not held: the process exits once asked).
func launchdServe(t *testing.T, s *sleeper, state string, pid string) service.Service {
	t.Helper()
	svc := serviceOf(s.Cfg, s.Env)
	if svc.Supported() {
		if err := os.MkdirAll(filepath.Dir(svc.File()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(svc.File(), serveDefinition(s.Cfg.Root), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(state, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(app.FlockFile(s.Cfg.Root)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.FlockFile(s.Cfg.Root), []byte(pid+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return svc
}

// obor stop from a worker lane's cwd is refused before anything is asked or sent — with no
// OBOR_ROLE (the owner's identity otherwise) and with OBOR_ROLE=lead (the cwd wins) — and so is OBOR_ROLE=worker in
// the main checkout.
func TestStopRefusedFromAWorker(t *testing.T) {
	t.Parallel()
	p, s, out, stops, f := sleepFx(t)
	f.tasks = []wire.TaskStatus{{Task: "T-02", Lane: "L-01", State: "working"}}
	s.Force = true
	for _, c := range []struct {
		name, cwd, role, want string
	}{
		{"lane cwd, no OBOR_ROLE", p.LaneDir("L-01"), "", "(lane L-01)"},
		{"lane cwd, OBOR_ROLE=lead", p.LaneDir("L-01"), "lead", "(lane L-01)"},
		{"main checkout, OBOR_ROLE=worker", p.Root, "worker", "(OBOR_ROLE=worker)"},
	} {
		out.Reset()
		s.Cwd, s.Env = c.cwd, p.Env("PATH="+os.Getenv("PATH"), "OBOR_ROLE="+c.role)
		if rc := s.stop(context.Background()); rc != 1 ||
			!strings.Contains(out.String(), "FAIL obor stop is the owner's or the lead's, not a worker's "+c.want) {
			t.Errorf("%s: exit %d\n%s", c.name, rc, out)
		}
		if f.asks != 0 || len(f.calls) != 0 {
			t.Errorf("%s: serve asked %d times, calls %q: want nothing sent", c.name, f.asks, f.calls)
		}
		nothingDone(t, p, s, *stops, f)
	}
}

// serve down, obor stop refuses (start serve first) and does nothing: no offline guess at the tasks.
func TestStopRefusedWhileServeIsDown(t *testing.T) {
	t.Parallel()
	p, s, out, stops, f := sleepFx(t)
	f.up = false
	s.Force = true
	if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), "start serve first") {
		t.Errorf("serve down: exit %d\n%s", rc, out)
	}
	if f.asks == 0 || len(f.calls) != 0 {
		t.Errorf("asks %d, calls %q: want serve asked, nothing sent", f.asks, f.calls)
	}
	nothingDone(t, p, s, *stops, f)
}

// a waiting dispatch (no lane) refuses obor stop after its pause, which it clears, and names that
// --force keeps the task open; a merged task is not open.
func TestStopRefusesATaskInProgress(t *testing.T) {
	t.Parallel()
	p, s, out, stops, f := sleepFx(t)
	f.tasks = []wire.TaskStatus{{Task: "T-01", Lane: "L-01", State: "merged", Ended: true}, {Task: "T-03", State: "waiting"}}
	if rc := s.stop(context.Background()); rc != 1 ||
		!strings.Contains(out.String(), "FAIL tasks in progress: T-03 (no lane, waiting)") ||
		!strings.Contains(out.String(), "obor stop --force (stops the agents; the tasks stay open and continue at obor start)") ||
		strings.Contains(out.String(), "T-01") {
		t.Errorf("T-03 waiting (T-01 merged): exit %d\n%s", rc, out)
	}
	pausedThenCleared(t, f, out)
	if len(f.calls) != 2 {
		t.Errorf("calls %q: want only the pause and its clear (nothing stopped)", f.calls)
	}
	nothingDone(t, p, s, *stops, f)
}

// a timed pause in force before obor stop is replaced by stop's own untimed one; a refusal restores
// it (its why and end) while it has not expired, and clears stop's once it has.
func TestStopReplacesATimedPause(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, c := range []struct {
		name string
		at   time.Time // the refusal's now
		want string    // the last call
	}{
		{"unexpired", now, "pause owner's break"},
		{"expired", now.Add(2 * time.Hour), "pause --clear"},
	} {
		_, s, out, _, f := sleepFx(t)
		until := now.Add(time.Hour).Unix()
		f.paused = &event.Pause{Why: "owner's break", Until: until}
		f.tasks = []wire.TaskStatus{{Task: "T-03", State: "waiting"}}
		s.Now = func() time.Time { return c.at }
		if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), `pause: "owner's break" in force (until `) {
			t.Errorf("%s: exit %d\n%s", c.name, rc, out)
		}
		if len(f.calls) != 2 || f.calls[0] != "pause "+stopPause || f.calls[1] != c.want {
			t.Errorf("%s: calls %q: want stop's own pause, then %q", c.name, f.calls, c.want)
		}
		switch {
		case c.want == "pause --clear" && f.paused != nil:
			t.Errorf("%s: pause %+v left in force", c.name, f.paused)
		case c.want != "pause --clear" && (f.paused == nil || f.paused.Why != "owner's break" || f.paused.Until != until):
			t.Errorf("%s: pause %+v, want the owner's restored until %d", c.name, f.paused, until)
		}
	}
}

// the caller's own herdr pane runs the agent of a busy lane (its label pj-l-01; its cwd the main
// checkout, OBOR_ROLE unset: the owner's identity otherwise): obor stop --force refuses before any agent stops, clears its
// pause and does nothing; so it does when the pane's cwd is in the lane under a label of no agent.
func TestStopRefusesTheCallersLane(t *testing.T) {
	t.Parallel()
	p, s, out, stops, f := sleepFx(t)
	fk := p.Herdr()
	s.H = &herdr.Socket{Path: herdrtest.Serve(t, fk).Path}
	fk.Agent("w1:p1", "pj-l-01", "working", p.Root).Label = "pj-l-01"
	s.Env = p.Env("PATH="+os.Getenv("PATH"), "OBOR_PANE=w1:p1")
	s.Force = true
	f.tasks = []wire.TaskStatus{{Task: "T-03", State: "waiting"}, {Task: "T-02", Lane: "L-01", State: "working"}}
	if r := caller(s.Env, s.Cwd, s.Cfg); r.Role != "" {
		t.Fatalf("precondition: the caller resolves to role %q, want the owner's", r.Role)
	}
	if rc := s.stop(context.Background()); rc != 1 ||
		!strings.Contains(out.String(), "FAIL lane L-01's agent runs in this pane (w1:p1)") {
		t.Errorf("exit %d\n%s", rc, out)
	}
	pausedThenCleared(t, f, out)
	if len(f.calls) != 2 {
		t.Errorf("calls %q: want only the pause and its clear (nothing stopped)", f.calls)
	}
	nothingDone(t, p, s, *stops, f)

	out.Reset()
	f.calls = nil
	fk.Agent("w1:p1", "", "working", p.LaneDir("L-01")).Label = "someone"
	if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), "FAIL lane L-01's agent runs in this pane") {
		t.Errorf("cwd in the lane: exit %d\n%s", rc, out)
	}
	if len(f.calls) != 2 {
		t.Errorf("cwd in the lane: calls %q: want only the pause and its clear (nothing stopped)", f.calls)
	}
	nothingDone(t, p, s, *stops, f)
}

// the terminal's panes not listed refuses obor stop (with --force too): no proof no agent runs; the pause
// cleared.
func TestStopRefusedWhenTerminalFails(t *testing.T) {
	t.Parallel()
	p, s, out, stops, f := sleepFx(t)
	s.Force = true
	s.H = &herdr.Socket{Path: filepath.Join(t.TempDir(), "no.sock")}
	if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), "FAIL the terminal's panes not listed") {
		t.Errorf("exit %d\n%s", rc, out)
	}
	pausedThenCleared(t, f, out)
	nothingDone(t, p, s, *stops, f)
}

// paneServe makes serve one in a pane (not launchd's, any OS; on darwin a fake launchctl with no agent loaded):
// serve.flock held by this process naming pid 999 until serve's exit request, which releases it when exits.
func paneServe(t *testing.T, s *sleeper, f *sleepServe, exits bool) *project.Lock {
	t.Helper()
	fakeLaunchctl(t)
	held := project.NewLock(app.FlockFile(s.Cfg.Root))
	if ok, err := held.Try(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	t.Cleanup(func() { _ = held.Unlock() })
	if err := held.Write([]byte("999\n")); err != nil {
		t.Fatal(err)
	}
	if exits {
		f.onExit = func() { _ = held.Unlock() }
	}
	return held
}

// launchd's agent installed but not loaded (its plist alone) beside a serve in a pane: obor stop removes the plist,
// says the uninstall's line and then ends the pane serve as usual.
func TestStopUninstallsAnInstalledAgentThatIsNotLoaded(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's agent: darwin only")
	}
	p, s, out, _, f := sleepFx(t)
	held := paneServe(t, s, f, true)
	if !held.Held() {
		t.Fatal("precondition: serve.flock not held")
	}
	svc := serviceOf(s.Cfg, s.Env)
	if err := os.MkdirAll(filepath.Dir(svc.File()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.File(), serveDefinition(s.Cfg.Root), 0o644); err != nil {
		t.Fatal(err)
	}
	if svc.Inspect(context.Background()).Loaded {
		t.Fatal("precondition: the agent is loaded; this test wants an installed, unloaded one")
	}
	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("exit %d\n%s", rc, out)
	}
	if _, err := os.Stat(svc.File()); !os.IsNotExist(err) {
		t.Errorf("the installed agent's plist left: %v", err)
	}
	for _, w := range []string{"serve: UNINSTALLED " + svc.Label(), "serve: EXITING (pid 999)", "STOPPED proj"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("no %q line:\n%s", w, out)
		}
	}
	if !project.Stopped(p.Root) {
		t.Error("no marker")
	}
}

// a serve in a pane that answers its exit but keeps serve.flock is not confirmed down: refused, the pause
// cleared, no marker.
func TestStopRefusesAPaneServeThatStaysUp(t *testing.T) {
	p, s, out, _, f := sleepFx(t)
	paneServe(t, s, f, false)
	if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), "FAIL obor serve (pid 999) still holds") ||
		!strings.Contains(out.String(), "after its exit") {
		t.Errorf("exit %d\n%s", rc, out)
	}
	pausedThenCleared(t, f, out)
	if project.Stopped(p.Root) {
		t.Error("marker written")
	}
}

// launchd's serve uninstalled that still holds serve.flock is not confirmed down: refused, no
// marker, the project still registered.
func TestStopRefusesAServeThatStaysUp(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only")
	}
	p, s, out, _, _ := sleepFx(t)
	_, state := fakeLaunchctl(t)
	launchdServe(t, s, state, "4242")
	held := project.NewLock(app.FlockFile(p.Root))
	// Try writes this process's pid: put launchd's back, as the serve it stands for would have it.
	if ok, err := held.Try(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer held.Unlock()
	if err := held.Write([]byte("4242\n")); err != nil {
		t.Fatal(err)
	}
	if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), "still holds") ||
		!strings.Contains(out.String(), "after its uninstall") {
		t.Errorf("exit %d\n%s", rc, out)
	}
	if project.Stopped(p.Root) {
		t.Error("marker written")
	}
	if _, ok := project.RootOf("proj", s.Env); !ok {
		t.Error("the project left the machine's list")
	}
}

// obor stop's serve end with a manager that could not be asked: refused before anything is stopped — serve's
// exit is not asked, its flock still held, the error naming the unaskable manager.
func TestStopServeRefusesWhenTheManagerCouldNotBeAsked(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only")
	}
	_, s, _, _, f := sleepFx(t)
	held := paneServe(t, s, f, true)
	if !held.Held() {
		t.Fatal("precondition: serve.flock not held")
	}
	unaskableLaunchctl(t)
	err := s.stopServe(context.Background(), caller(s.Env, s.Cwd, s.Cfg))
	if err == nil || !strings.Contains(err.Error(), "could not ask launchd about obor.serve.proj") {
		t.Fatalf("stopServe: %v, want the could-not-ask refusal", err)
	}
	if len(f.calls) != 0 || !held.Held() {
		t.Errorf("calls %q, held %v: want nothing asked, serve still holding its flock", f.calls, held.Held())
	}
}

// obor stop's serve end with serve's definition naming another project's root (two projects of one name): the
// owner check refuses before the job is uninstalled — no bootout, serve's exit not asked.
func TestStopServeRefusesAnotherProjectsDefinition(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only")
	}
	_, s, _, _, f := sleepFx(t)
	log, state := fakeLaunchctl(t)
	svc := launchdServe(t, s, state, "4242")
	if err := os.WriteFile(svc.File(), serveDefinition("/elsewhere/proj"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := s.stopServe(context.Background(), caller(s.Env, s.Cwd, s.Cfg))
	if err == nil || !strings.Contains(err.Error(), "runs obor serve for /elsewhere/proj, not "+s.Cfg.Root) {
		t.Fatalf("stopServe: %v, want the other-owner refusal", err)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "bootout") {
		t.Errorf("launchctl was told to boot out another project's job:\n%s", b)
	}
	if len(f.calls) != 0 {
		t.Errorf("serve's exit was asked: %q", f.calls)
	}
}

// fakeLaunchctl answers for launchctl in process (service.ExecLaunchctl): each call's arguments are a line in log, and
// one label stays loaded while the state file exists, as launchd keeps it (internal/service's own fake does the
// same with fields). The replaced call is the process's: a test that uses it does not call t.Parallel.
func fakeLaunchctl(t *testing.T) (log, state string) {
	dir := t.TempDir()
	log, state = filepath.Join(dir, "calls"), filepath.Join(dir, "loaded")
	var mu sync.Mutex
	was := service.ExecLaunchctl
	service.ExecLaunchctl = func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
		_, err = os.Stat(state)
		loaded := err == nil
		switch args[0] {
		case "bootstrap":
			return nil, os.WriteFile(state, nil, 0o644)
		case "bootout":
			if !loaded {
				return nil, errors.New("exit status 3")
			}
			return nil, os.Remove(state)
		case "print":
			if !loaded {
				return nil, errors.New("exit status 113")
			}
			return []byte("pid = 4242\n"), nil
		}
		return nil, nil
	}
	t.Cleanup(func() { service.ExecLaunchctl = was })
	return log, state
}

// obor stop --force with two working tasks drops nothing: serve gets the pause and the exit only, both agents
// stop, STOPPED is said. That the tasks continue at obor start is serve's (the worker start rule,
// internal/app TestWorkerStartAfterStopForce), not this fake's. The serve is not launchd's (in a pane or run by hand,
// any OS): asked to exit over its socket and confirmed down (serve.flock released, no socket), the marker written, the
// project's entry kept in the machine's list (stopped: obor projects and obor send leave it out).
func TestStopForceKeepsTasksOpen(t *testing.T) {
	p, s, out, stops, f := sleepFx(t)
	p.PlainLane("L-02", "task/T-03")
	p.Config()
	cfg, warn, err := config.LoadReader(p.Root)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	s.Cfg = cfg
	fk := p.Herdr()
	fk.Agent("w1:p1", "pj-l-01", "working", p.LaneDir("L-01")).Label = "pj-l-01"
	fk.Agent("w1:p2", "pj-l-02", "working", p.LaneDir("L-02")).Label = "pj-l-02"
	if held := paneServe(t, s, f, true); !held.Held() {
		t.Fatal("precondition: serve.flock not held")
	}
	s.Env = p.Env("PATH=" + os.Getenv("PATH"))
	if _, ok := project.RootOf("proj", s.Env); !ok {
		t.Fatal("precondition: the project is not in the machine's list")
	}
	s.Force = true
	f.tasks = []wire.TaskStatus{{Task: "T-02", Lane: "L-01", State: "working"},
		{Task: "T-03", Lane: "L-02", State: "working"}}

	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("stop --force: exit %d\n%s", rc, out)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "drop ") {
			t.Errorf("a drop was sent: calls %q; --force drops nothing", f.calls)
		}
	}
	if want := []string{"pause " + stopPause, "exit"}; strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls %q, want %q", f.calls, want)
	}
	want := []stopCall{{"pj-l-01", "w1:p1", true}, {"pj-l-02", "w1:p2", true}}
	if len(*stops) != 2 || (*stops)[0] != want[0] || (*stops)[1] != want[1] {
		t.Errorf("agents stopped %+v, want %+v", *stops, want)
	}
	for _, w := range []string{"serve: EXITING (pid 999)", "serve: down (pid 999: serve.flock and serve.sock released)",
		"STOPPED proj"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("no %q line:\n%s", w, out)
		}
	}
	if !project.Stopped(p.Root) {
		t.Error("no marker")
	}
	listedStopped(t, s.Env, p.Root)
}

// obor stop waits, after the agents' stops and before serve's exit, while serve's status says its session.delete
// rule still has sessions to delete or still shows a stopped pane running (it has not seen that stop): it says
// what was handled, or past the bound (SessionsWait) what is left, and stops either way. With nothing left at the
// first answer it asks once and does not wait. The project's entry stays in the machine's list, with no projects line.
func TestStopWaitsForSessionDeletes(t *testing.T) {
	for _, c := range []struct {
		name    string
		deletes []deleteAnswer
		bound   time.Duration
		want    string
		asks    func(n int) bool // the status answers after the stops
	}{
		{"3, then 0: waits, 3 handled", []deleteAnswer{{n: 3}, {n: 3}, {n: 0}}, 0,
			"sessions: 3 handled (a failed delete is a line in serve's log)",
			func(n int) bool { return n >= 2 }},
		{"still 3 past the bound: 0 handled, 3 left", []deleteAnswer{{n: 3}}, 300 * time.Millisecond,
			"sessions: 0 handled, 3 left: the next obor start deletes them", func(n int) bool { return n >= 2 }},
		{"0: no wait", []deleteAnswer{{n: 0}}, 0, "sessions: none left to delete", func(n int) bool { return n == 1 }},
		{"serve still shows the stopped pane: waits until it sees the stop", []deleteAnswer{{n: 0, panes: []string{"w1:p1"}},
			{n: 2}, {n: 0}}, 0, "sessions: 2 handled (a failed delete is a line in serve's log)",
			func(n int) bool { return n >= 2 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, s, out, stops, f := sleepFx(t)
			p.Herdr().Agent("w1:p1", "pj-l-01", "idle", p.LaneDir("L-01")).Label = "pj-l-01"
			if held := paneServe(t, s, f, true); !held.Held() {
				t.Fatal("precondition: serve.flock not held")
			}
			s.Env = p.Env("PATH=" + os.Getenv("PATH"))
			s.SessionsWait = c.bound
			f.deletes = c.deletes
			armedAt, stop := 0, s.Stop
			s.Stop = func(ctx context.Context, agent, pane string, force bool) (string, error) {
				f.armed, armedAt = true, f.asks
				return stop(ctx, agent, pane, force)
			}
			start := time.Now()
			if rc := s.stop(context.Background()); rc != 0 {
				t.Fatalf("stop: exit %d\n%s", rc, out)
			}
			if len(*stops) != 1 || !f.armed {
				t.Fatalf("precondition: agents stopped %+v", *stops)
			}
			text := out.String()
			at, exit := strings.Index(text, c.want), strings.Index(text, "serve: EXITING")
			if at < 0 || exit < 0 || at > exit {
				t.Errorf("want %q before serve's exit:\n%s", c.want, text)
			}
			if n := f.asks - armedAt; !c.asks(n) {
				t.Errorf("%d status answers after the stops", n)
			}
			if c.bound > 0 && time.Since(start) < c.bound {
				t.Errorf("stop took %s, want the bound %s waited out", time.Since(start), c.bound)
			}
			if !strings.Contains(text, "STOPPED proj") || strings.Contains(text, "projects:") {
				t.Errorf("want STOPPED and no projects line:\n%s", text)
			}
			listedStopped(t, s.Env, p.Root)
		})
	}
}

// obor stop's transition against fakes: serve paused, the tasks in progress kept open with
// --force (no drop), herdr's panes (the worker and the integrator stopped; the caller's own pane and agent, a pane at
// its shell, an unknown label and another project's agent not), launchd's serve booted out
// and confirmed down, the project's entry kept in the machine's list (stopped), the marker; a second stop says it is stopped already and
// sends nothing. obor start reverses it: no marker, the agent installed again, the project in the list, the stop's
// pause cleared.
func TestStopStepsAndStart(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only (off darwin obor stop refuses a serve it cannot end: TestStopRefusesAPaneServe)")
	}
	p, s, out, stops, f := sleepFx(t)
	log, state := fakeLaunchctl(t)
	o1 := p.LaneDir("L-01")
	fk := p.Herdr()
	srv := herdrtest.Serve(t, fk)
	s.H = &herdr.Socket{Path: srv.Path}
	fk.Agent("w1:p1", "pj-l-01", "idle", o1).Label = "pj-l-01"
	fk.Agent("w1:p2", "pj-int", "working", p.Root).Label = "pj-int"
	fk.Agent("w1:p3", "pj-lead", "idle", p.Root).Label = "pj-lead"               // the caller's agent (OBOR_AGENT)
	fk.Agent("w1:p9", "pj-rev", "idle", p.Root).Label = "pj-rev"                 // the caller's own pane (OBOR_PANE)
	fk.Shell("w1:p4", "pj-advisor", p.Root)                                      // at its shell
	fk.Agent("w1:p5", "someone", "idle", p.Root).Label = "someone"               // no agent of this project
	fk.Agent("w1:p6", "pj-advisor2", "idle", t.TempDir()).Label = "pj-deep-dive" // another project's pane
	fk.Agent("w1:p7", "pj-l-01-drive", "idle", o1).Label = "pj-l-01-drive"       // the lane's drive: an agent too
	s.Env = p.Env("PATH="+os.Getenv("PATH"), "OBOR_PANE=w1:p9", "OBOR_AGENT=pj-lead", "OBOR_ROLE=lead")
	s.Force = true
	f.tasks = []wire.TaskStatus{{Task: "T-02", Lane: "L-01", State: "gating"},
		{Task: "T-01", Lane: "L-01", State: "merged", Ended: true}, {Task: "T-03", State: "waiting"}}
	svc := launchdServe(t, s, state, "4242")

	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("stop: exit %d\n%s", rc, out)
	}
	if want := []string{"pause " + stopPause}; strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls %q, want %q (the pause kept: serve is down; --force drops nothing)", f.calls, want)
	}
	want := []stopCall{{"pj-l-01", "w1:p1", true}, {"pj-int", "w1:p2", true}, {"pj-l-01-drive", "w1:p7", true}}
	if !slices.Equal(*stops, want) {
		t.Errorf("agents stopped %+v, want %+v", *stops, want)
	}
	ps, err := s.status(context.Background())
	if err != nil || len(openTasks(ps)) != 2 {
		t.Errorf("open tasks after --force: %v, %v; want T-02 and T-03 kept open", openTasks(ps), err)
	}
	if !project.Stopped(p.Root) || !strings.Contains(p.Read(".obor/state/stopped"), "why: obor stop") {
		t.Errorf("marker: %v", project.Stopped(p.Root))
	}
	listedStopped(t, s.Env, p.Root)
	b, _ := os.ReadFile(log)
	if _, err := os.Stat(svc.File()); err == nil || !strings.Contains(string(b), "bootout gui/") ||
		!strings.Contains(out.String(), "serve: down (pid 4242: serve.flock and serve.sock released)") {
		t.Errorf("launchd's serve not uninstalled and confirmed down: plist %v, calls\n%s\n%s", err, b, out)
	}
	for _, w := range []string{"pause: PAUSED until cleared"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("no %q line:\n%s", w, out)
		}
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); lines[len(lines)-1] != "STOPPED proj (files stay; obor start wakes it)" {
		t.Errorf("last line %q", lines[len(lines)-1])
	}

	// Stopped already: said, nothing asked or sent (serve is down and refuses to start on the marker).
	f.up = false
	out.Reset()
	*stops, f.calls, f.asks = nil, nil, 0
	if rc := s.stop(context.Background()); rc != 0 || len(*stops) != 0 || f.asks != 0 ||
		!strings.Contains(out.String(), "STOPPED proj (already: ") {
		t.Errorf("second stop: exit %d, stops %v, asks %d\n%s", rc, *stops, f.asks, out)
	}

	f.up = true // launchd's serve, installed again, answers: the stop's pause still in force
	out.Reset()
	if rc := s.start(context.Background()); rc != 0 || !strings.Contains(out.String(), "STARTED proj") {
		t.Fatalf("start: exit %d\n%s", rc, out)
	}
	if project.Stopped(p.Root) {
		t.Error("start left the marker")
	}
	if root, ok := project.RootOf("proj", s.Env); !ok || root != project.Physical(p.Root) {
		t.Errorf("start: project list has %q, %v", root, ok)
	}
	calls, _ := os.ReadFile(log)
	if !svc.Inspect(context.Background()).Current || !strings.Contains(string(calls), "bootstrap gui/") {
		t.Errorf("start: launchd agent not installed\n%s", calls)
	}
	if f.paused != nil || len(f.calls) != 1 || f.calls[0] != "pause --clear" || !strings.Contains(out.String(), "pause: PAUSE CLEARED") {
		t.Errorf("start: calls %q, pause %+v: want the stop's pause cleared\n%s", f.calls, f.paused, out)
	}
	if ps, err = s.status(context.Background()); err != nil || len(openTasks(ps)) != 2 {
		t.Errorf("open tasks after start: %v, %v; want T-02 and T-03 (the stop dropped nothing)", openTasks(ps), err)
	}
}

// obor start with serve's agent loaded and its plist differing only in PATH (a new shell's): the agent is
// already there, said, and launchd gets no bootout or bootstrap for it.
func TestStartLeavesPathOnlyServeAlone(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only")
	}
	p, s, out, _, _ := sleepFx(t)
	log, _ := fakeLaunchctl(t)
	ctx := context.Background()
	svc := serviceOf(s.Cfg, s.Env)
	if _, err := svc.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if !svc.Inspect(ctx).Loaded {
		t.Fatal("precondition: the agent is loaded")
	}
	s.Env = p.Env("PATH=/opt/bin:/usr/bin")
	if moved := serviceOf(s.Cfg, s.Env); !moved.Inspect(ctx).Current {
		t.Fatal("precondition: the agent differing only in PATH is current")
	} else if b, _ := os.ReadFile(svc.File()); strings.Contains(string(b), "<string>/opt/bin:/usr/bin</string>") {
		t.Fatal("precondition: the definition on disk does not hold the first shell's PATH: it holds the new shell's")
	}
	before, _ := os.ReadFile(log)
	out.Reset()
	if rc := s.start(ctx); rc != 0 {
		t.Fatalf("start: exit %d\n%s", rc, out)
	}
	if want := "serve: " + svc.Label() + " installed and loaded (already)"; !strings.Contains(out.String(), want) {
		t.Errorf("no %q line:\n%s", want, out)
	}
	after, _ := os.ReadFile(log)
	if added := string(after[len(before):]); strings.Contains(added, "bootstrap") || strings.Contains(added, "bootout") {
		t.Errorf("launchd loaded or unloaded the PATH-only agent: %q", added)
	}
}

// obor start with serve's agent loaded but its installed PATH still holding a per-shell fnm entry (fnm's stable
// alias there): the agent is not current, so start installs it once — the stable PATH written — and a second
// start says already and loads nothing again.
func TestStartReinstallsServeWithPerShellFnmPATH(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only")
	}
	p, s, out, _, _ := sleepFx(t)
	log, _ := fakeLaunchctl(t)
	ctx := context.Background()
	fnmDir := t.TempDir()
	alias := filepath.Join(fnmDir, "aliases", "default", "bin")
	if err := os.MkdirAll(alias, 0o755); err != nil {
		t.Fatal(err)
	}
	s.Env = p.Env("PATH=/usr/bin", "FNM_DIR="+fnmDir)
	svc := serviceOf(s.Cfg, s.Env)
	if _, err := svc.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if !svc.Inspect(ctx).Loaded {
		t.Fatal("precondition: the agent is loaded")
	}
	if !svc.Inspect(ctx).Current {
		t.Fatal("precondition: current after the install")
	}
	multi := filepath.Join(svc.Home, ".local", "state", "fnm_multishells", "1_2", "bin")
	installed := mustRead(t, svc.File())
	stale := strings.Replace(installed, "<string>/usr/bin</string>", "<string>"+multi+":/usr/bin</string>", 1)
	if stale == installed || !strings.Contains(stale, "fnm_multishells/1_2/bin") {
		t.Fatalf("precondition: the installed plist's PATH holds the per-shell entry:\n%s", stale)
	}
	if err := os.WriteFile(svc.File(), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	if svc.Inspect(ctx).Current {
		t.Fatal("precondition: a per-shell PATH is not current")
	}
	before, _ := os.ReadFile(log)
	out.Reset()
	if rc := s.start(ctx); rc != 0 {
		t.Fatalf("start: exit %d\n%s", rc, out)
	}
	if want := "serve: INSTALLED " + svc.Label() + " ("; !strings.Contains(out.String(), want) {
		t.Errorf("no %q line:\n%s", want, out)
	}
	after, _ := os.ReadFile(log)
	if added := string(after[len(before):]); strings.Count(added, "bootstrap gui/") != 1 {
		t.Errorf("start bootstrapped the agent %d times, want once:\n%s", strings.Count(added, "bootstrap gui/"), added)
	}
	if b, _ := os.ReadFile(svc.File()); strings.Contains(string(b), "fnm_multishells") || !svc.Inspect(ctx).Current {
		t.Errorf("the definition after start:\n%s", b)
	}
	before, _ = os.ReadFile(log)
	out.Reset()
	if rc := s.start(ctx); rc != 0 {
		t.Fatalf("start again: exit %d\n%s", rc, out)
	}
	if want := "serve: " + svc.Label() + " installed and loaded (already)"; !strings.Contains(out.String(), want) {
		t.Errorf("no %q line:\n%s", want, out)
	}
	after, _ = os.ReadFile(log)
	if added := string(after[len(before):]); strings.Contains(added, "bootstrap") || strings.Contains(added, "bootout") {
		t.Errorf("the second start loaded or unloaded the agent again: %q", added)
	}
}

// obor start leaves a pause that is not obor stop's.
func TestStartClearsOnlyTheStopsPause(t *testing.T) {
	_, s, out, _, f := sleepFx(t)
	fakeLaunchctl(t)
	f.paused = &event.Pause{Why: "owner's break"}
	if rc := s.start(context.Background()); rc != 0 || !strings.Contains(out.String(), "pause: none of obor stop's (already)") {
		t.Errorf("another pause: exit %d\n%s", rc, out)
	}
	if len(f.calls) != 0 || f.paused == nil {
		t.Errorf("calls %q, pause %+v: want the owner's pause kept", f.calls, f.paused)
	}
}

// a timed pause in force is replaced by obor stop's own untimed one and recorded in the marker;
// obor start with serve not answering fails (exit 1, the retry line), stop's pause still in force; its rerun, serve
// up, completes it: the owner's pause restored while it has not expired, cleared once it has; the marker gone, and a
// third start sends nothing.
func TestStopAndStartRestoreATimedPause(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name    string
		startAt time.Time
	}{{"unexpired", now}, {"expired", now.Add(2 * time.Hour)}} {
		p, s, out, _, f := sleepFx(t)
		paneServe(t, s, f, true)
		until := now.Add(time.Hour).Unix()
		f.paused = &event.Pause{Why: "owner's break", Until: until}
		s.Now = func() time.Time { return now }
		if rc := s.stop(context.Background()); rc != 0 {
			t.Fatalf("%s: stop: exit %d\n%s", c.name, rc, out)
		}
		if f.paused == nil || f.paused.Why != stopPause || f.paused.Until != 0 {
			t.Fatalf("%s: pause %+v after stop, want stop's own, untimed", c.name, f.paused)
		}
		if m := p.Read(".obor/state/stopped"); !strings.Contains(m, "pause: owner's break\n") ||
			!strings.Contains(m, fmt.Sprintf("pause_until: %d\n", until)) {
			t.Errorf("%s: marker without the replaced pause:\n%s", c.name, m)
		}

		f.up, f.calls = false, nil
		s.Now = func() time.Time { return c.startAt }
		out.Reset()
		if rc := s.start(context.Background()); rc != 1 || !strings.Contains(out.String(), "FAIL obor serve does not answer") ||
			!strings.Contains(out.String(), "obor start again") || strings.Contains(out.String(), "STARTED") {
			t.Errorf("%s: start, serve down: exit %d\n%s", c.name, rc, out)
		}
		if f.paused == nil || f.paused.Why != stopPause {
			t.Errorf("%s: pause %+v after the failed start, want stop's", c.name, f.paused)
		}
		if project.Stopped(p.Root) {
			t.Errorf("%s: the marker is in place: serve could not start", c.name)
		}
		if _, err := os.Stat(project.StartingFile(p.Root)); err != nil {
			t.Errorf("%s: no starting file for the rerun: %v", c.name, err)
		}

		f.up = true
		out.Reset()
		if rc := s.start(context.Background()); rc != 0 || !strings.Contains(out.String(), "STARTED proj") ||
			!strings.Contains(out.String(), "(an earlier obor start's)") {
			t.Fatalf("%s: start again: exit %d\n%s", c.name, rc, out)
		}
		switch c.name {
		case "unexpired":
			if f.paused == nil || f.paused.Why != "owner's break" || f.paused.Until != until ||
				!strings.Contains(out.String(), `pause: "owner's break" restored`) {
				t.Errorf("%s: pause %+v, want the owner's restored until %d\n%s", c.name, f.paused, until, out)
			}
		default:
			if f.paused != nil || len(f.calls) != 1 || f.calls[0] != "pause --clear" ||
				!strings.Contains(out.String(), "expired") {
				t.Errorf("%s: pause %+v, calls %q: want stop's cleared, the owner's not restored\n%s", c.name, f.paused,
					f.calls, out)
			}
		}
		if _, err := os.Stat(project.StartingFile(p.Root)); !os.IsNotExist(err) {
			t.Errorf("%s: starting file left: %v", c.name, err)
		}
		out.Reset()
		f.calls = nil
		if rc := s.start(context.Background()); rc != 0 || !strings.Contains(out.String(), "marker: none (already)") ||
			len(f.calls) != 0 {
			t.Errorf("%s: start a third time: exit %d, calls %q\n%s", c.name, rc, f.calls, out)
		}
	}
}

// The binary, in a stopped project whose config has a key this binary does not know: obor status (text and
// --json) loads it with the warning and the stopped line, obor whoami says it is stopped, obor config validate keeps
// refusing the key, and obor serve and obor init refuse to run in the stopped project, saying obor start. (Serve itself
// is lenient about the key, as the readers and every command are: config.Load; only obor config
// validate is strict.)
func TestStoppedProjectWithANewerConfig(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("zz_future", "")) // roles.<name> is a custom role now, no unknown key
	env := []string{"HOME=" + p.Base + "/home", "OBOR_STATE_HOME=" + p.Base + "/state",
		"HERDR_SOCKET_PATH=" + herdrtest.Serve(t, p.Herdr()).Path}
	rc, stdout, stderr := run(t, p.Root, env, "status")
	if rc != 0 || !strings.Contains(stdout, `WARN `) || !strings.Contains(stdout, `unknown field "zz_future"`) ||
		strings.Contains(stdout, project.StoppedLine) {
		t.Errorf("status (running): exit %d\n%s---\n%s", rc, stdout, stderr)
	}
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr = run(t, p.Root, env, "status")
	lines := strings.Split(stdout, "\n")
	if rc != 0 || len(lines) < 3 || !strings.HasPrefix(lines[0], "WARN ") || lines[1] != project.StoppedLine {
		t.Errorf("status (stopped): exit %d\n%s---\n%s", rc, stdout, stderr)
	}
	rc, stdout, _ = run(t, p.Root, env, "status", "--json")
	var j struct{ Notes []string }
	if err := json.Unmarshal([]byte(stdout), &j); rc != 0 || err != nil || len(j.Notes) != 2 || j.Notes[1] != project.StoppedLine {
		t.Errorf("status --json: exit %d, %v, notes %q", rc, err, j.Notes)
	}
	if rc, stdout, _ := run(t, p.Root, env, "config", "validate"); rc == 0 || !strings.Contains(stdout, "FAIL .zz_future: unknown to this obor") {
		t.Errorf("config validate: exit %d, %q; want the unknown key refused", rc, stdout)
	}

	p.Config() // a config this binary knows: whoami, serve and init load it
	if err := os.Remove(project.StoppedFile(p.Root)); err != nil {
		t.Fatal(err)
	}
	if rc, stdout, _ := run(t, p.Root, env, "whoami"); rc != 0 || strings.Contains(stdout, project.StoppedLine) {
		t.Errorf("whoami (running): exit %d, says stopped:\n%s", rc, stdout)
	}
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	if rc, stdout, stderr := run(t, p.Root, env, "whoami"); rc != 0 || !strings.HasPrefix(stdout, project.StoppedLine+"\n") {
		t.Errorf("whoami (stopped): exit %d\n%s---\n%s", rc, stdout, stderr)
	}
	if rc, _, stderr := run(t, p.Root, env, "serve"); rc != 1 || !strings.Contains(stderr, "is stopped (obor stop): obor start wakes it") {
		t.Errorf("serve (stopped): exit %d, %q", rc, stderr)
	}
	if rc, stdout, _ := run(t, p.Root, env, "init"); rc != 1 || !strings.Contains(stdout, "is stopped (obor stop): obor start wakes it") {
		t.Errorf("init (stopped): exit %d\n%s", rc, stdout)
	}
}

// noProcs is a terminal whose panes' processes cannot be read.
type noProcs struct{ port.PaneControl }

func (noProcs) ProcessInfo(context.Context, string) (port.ProcessInfo, error) {
	return port.ProcessInfo{}, errors.New("no answer")
}

// idleStop is a stop serve started (sleeper.Idle) on sleepFx's project, its owner notes recorded.
func idleStop(t *testing.T) (*testkit.Project, *sleeper, *bytes.Buffer, *[]stopCall, *sleepServe, *[]osnotify.Note) {
	t.Helper()
	p, s, out, stops, f := sleepFx(t)
	notes := &[]osnotify.Note{}
	s.Idle, s.Why = true, project.NoAgentWhy
	s.Notify = func(_ context.Context, n osnotify.Note) error { *notes = append(*notes, n); return nil }
	return p, s, out, stops, f, notes
}

// The stop serve starts ends as obor stop does, with the marker holding the pause it replaced, and tells the owner once;
// obor status says the same line. A stop by hand tells nobody and keeps its own line.
func TestIdleStop(t *testing.T) {
	p, s, out, stops, f, notes := idleStop(t)
	shell := p.Herdr() // a labelled pane at its shell is no agent
	shell.Shell("w1:p1", "pj-l-01", p.LaneDir("L-01"))
	s.H = &herdr.Socket{Path: herdrtest.Serve(t, shell).Path}
	paneServe(t, s, f, true)
	f.paused = &event.Pause{Why: "quota"}
	if rc := s.stop(context.Background()); rc != 0 {
		t.Fatalf("exit %d\n%s", rc, out)
	}
	if got := strings.Join(f.calls, "|"); got != "pause "+stopPause+"|exit" || len(*stops) != 0 {
		t.Errorf("calls %q, agent stops %v: want the pause, the exit and no agent stopped", got, *stops)
	}
	if !project.Stopped(p.Root) || project.Stopping(p.Root) {
		t.Errorf("stopped %v, stopping %v: want the marker alone", project.Stopped(p.Root), project.Stopping(p.Root))
	}
	if len(*notes) != 1 || (*notes)[0].Title != "obor: proj" || (*notes)[0].Body != "asleep: no agent for 24h; obor lead wakes it" {
		t.Errorf("owner notes %+v, want the one that proj is asleep", *notes)
	}
	if got := project.StoppedNote(p.Root); got != "asleep: no agent for 24h; obor lead wakes it" {
		t.Errorf("status line %q", got)
	}
	m, _, _, err := project.BeginStart(p.Root)
	if err != nil || m.Why != project.NoAgentWhy || m.PauseWhy != "quota" || m.At.IsZero() {
		t.Errorf("marker %+v, %v: want its why, its time and the pause it replaced", m, err)
	}

	_, s, out, _, f, notes = idleStop(t)
	s.Idle, s.Why, s.Notify = false, "holiday", nil
	paneServe(t, s, f, true)
	if rc := s.stop(context.Background()); rc != 0 || len(*notes) != 0 || project.StoppedNote(s.Cfg.Root) != project.StoppedLine {
		t.Errorf("by hand: exit %d, notes %v, status line %q\n%s", rc, *notes, project.StoppedNote(s.Cfg.Root), out)
	}
}

// The stop serve starts reads again under its pause, and once more before serve goes down: a live agent, open work, a
// terminal that does not answer or a start that took the stop over refuses it. No agent is stopped, serve stays up, the
// pause it replaced is back and nobody is told.
func TestIdleStopRefused(t *testing.T) {
	t.Parallel()
	agent := func(p *testkit.Project, s *sleeper) {
		fk := p.Herdr()
		fk.Agent("w1:p1", "pj-l-01", "idle", p.LaneDir("L-01")).Label = "pj-l-01"
		s.H = &herdr.Socket{Path: herdrtest.Serve(t, fk).Path}
	}
	program := func(p *testkit.Project, s *sleeper) { // a program with no agent reported, as at a trust dialog
		fk := p.Herdr()
		fk.Shell("w1:p1", "pj-l-01", p.LaneDir("L-01")).Foreground = 77
		s.H = &herdr.Socket{Path: herdrtest.Serve(t, fk).Path}
	}
	for _, c := range []struct {
		name string
		at   int // the status answer from which on it holds (0: from the start)
		hold func(p *testkit.Project, s *sleeper, f *sleepServe)
		want string
	}{
		{"open work", 0, func(_ *testkit.Project, _ *sleeper, f *sleepServe) { f.awake = "RV-1 open" }, "FAIL not idle: RV-1 open"},
		{"a live agent", 0, func(p *testkit.Project, s *sleeper, _ *sleepServe) { agent(p, s) }, "FAIL not idle: agent pj-l-01 in pane w1:p1"},
		{"a live agent after the session deletes", 4, func(p *testkit.Project, s *sleeper, _ *sleepServe) { agent(p, s) },
			"FAIL not idle: agent pj-l-01 in pane w1:p1"},
		{"a program with no kind reported", 0, func(p *testkit.Project, s *sleeper, _ *sleepServe) { program(p, s) },
			"FAIL not idle: agent pj-l-01 in pane w1:p1"},
		{"a program with no kind reported after the session deletes", 4,
			func(p *testkit.Project, s *sleeper, _ *sleepServe) { program(p, s) }, "FAIL not idle: agent pj-l-01 in pane w1:p1"},
		{"its processes not read", 0, func(p *testkit.Project, s *sleeper, _ *sleepServe) {
			program(p, s)
			s.H = noProcs{s.H}
		}, "FAIL pane w1:p1 (pj-l-01): its processes not read: no answer"},
		{"no terminal", 0, func(p *testkit.Project, s *sleeper, _ *sleepServe) {
			s.H = &herdr.Socket{Path: filepath.Join(p.Base, "gone.sock")}
		}, "FAIL the terminal's panes not listed"},
		{"taken over", 4, func(p *testkit.Project, _ *sleeper, _ *sleepServe) { _ = project.DropStopping(p.Root) },
			"FAIL a serve start or obor start took this stop over"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, s, out, stops, f, notes := idleStop(t)
			f.paused = &event.Pause{Why: "quota"}
			f.onAsk = func() {
				if f.asks >= c.at {
					c.hold(p, s, f)
					f.onAsk = nil
				}
			}
			if rc := s.stop(context.Background()); rc != 1 || !strings.Contains(out.String(), c.want) {
				t.Fatalf("exit %d, want 1 and %q\n%s", rc, c.want, out)
			}
			if first := strings.Contains(out.String(), "agents: none running, no work open"); first != (c.at > 0) {
				t.Errorf("precondition: the first read passed %v, want %v\n%s", first, c.at > 0, out)
			}
			if f.paused == nil || f.paused.Why != "quota" || slices.Contains(f.calls, "exit") || len(*stops) != 0 || len(*notes) != 0 {
				t.Errorf("pause %+v, calls %q, agent stops %v, notes %v: want the replaced pause back and nothing done",
					f.paused, f.calls, *stops, *notes)
			}
			if project.Stopped(p.Root) || project.Stopping(p.Root) {
				t.Errorf("stopped %v, stopping %v: want neither", project.Stopped(p.Root), project.Stopping(p.Root))
			}
		})
	}
}
