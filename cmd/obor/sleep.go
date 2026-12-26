package main

// obor stop / obor start: put a project to sleep and wake it. A stopped project runs no serve and no agents,
// keeps its entry in the machine's project list (obor projects leaves it out, obor sessions prune reads it), and its
// hooks stand down (project.Stopped); its files stay.
//
// obor stop is one guarded transition: serve must answer, it is paused first so nothing new starts,
// and STOPPED is said only once serve is confirmed down. The pause is always stop's own, untimed: a pause in
// force before it is replaced and recorded in the marker; a refusal after the pause, and obor start, restore that
// pause while it has not expired, else clear. obor start fails until stop's pause is ended, and its rerun completes it.
//
// Serve starts the same stop on its own project once it had no agent for 24 hours (sleepSelf, sleeper.Idle).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"obor/internal/app"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/launch"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/service"
)

const (
	// stopPause is the why of the pause obor stop sets: obor start ends a pause in force with this why only.
	stopPause = wire.StopPause
)

// busyTask is a task in progress: a working, gating or merging lane, or a waiting dispatch (no lane).
type busyTask struct{ Task, Lane, State string }

// freeGit is the worktree side of obor stop --free: the main repo's registered worktrees, the clean check, the
// ignored bytes that go with a worktree, and its removal. GitPruner is the real one; tests fake it.
type freeGit interface {
	Trees(ctx context.Context) ([]port.PruneTree, error)
	Dirt(ctx context.Context, dir string) (string, error)
	IgnoredBytes(ctx context.Context, dir string) (int64, error)
	RemoveTree(ctx context.Context, dir string) error
}

// sleeper is one obor stop or obor start in the project of Cfg, run from Cwd; the funcs are its outside systems
// (tests fake them).
type sleeper struct {
	Cfg *config.Config
	Env project.Env
	Cwd string // the process's cwd: a lane's is a worker's (project.DetectRole)
	Out io.Writer
	H   port.PaneControl // the terminal's: the project's agent panes
	// Ask is serve's status, Call one request to serve (a pause; nil: the project's socket); Stop stops one agent
	// (nil: launch.Launcher.Stop). Pruner is the worktrees' git (nil: checks.GitPruner).
	Ask    func(ctx context.Context) (wire.Status, error)
	Call   func(ctx context.Context, r wire.Req) (string, error)
	Stop   func(ctx context.Context, agent, pane string, force bool) (string, error)
	Pruner freeGit
	Now    func() time.Time
	// Wait bounds the wait for serve to go down (stop) or to answer (start); 0: 30 s. SessionsWait bounds stop's
	// wait for serve's session deletes (awaitDeletes); 0: sessionsWait.
	Wait         time.Duration
	SessionsWait time.Duration
	Force        bool
	Free         bool
	DryRun       bool
	Why          string
	// Idle: the stop serve starts itself. It stops no agent: a live one, or open work, refuses it. It records itself in
	// project.StoppingFile before it changes anything, so a cut one is settled. Notify tells the owner once the project
	// sleeps (nil: nobody).
	Idle   bool
	Notify func(ctx context.Context, n osnotify.Note) error
}

func (s *sleeper) say(format string, a ...any) { fmt.Fprintf(s.Out, format+"\n", a...) }

// stopCmd is `obor stop ["<why>"] [--force] [--free [--dry-run]]` in a project: its steps, one line each, then
// STOPPED <name> (or FAIL, exit 1); with --free the worktrees' lines and the total freed (or would free) come last.
func stopCmd(args []string) int {
	s := &sleeper{Env: project.OSEnv, Out: out, Why: "obor stop"}
	why := ""
	for _, a := range args {
		switch {
		case a == "--force":
			s.Force = true
		case a == "--free":
			s.Free = true
		case a == "--dry-run":
			s.DryRun = true
		case strings.HasPrefix(a, "-") || why != "":
			fmt.Fprintln(out, "FAIL "+help.Usage("stop"))
			return 1
		default:
			why = a
		}
	}
	if s.DryRun && !s.Free {
		fmt.Fprintln(out, "FAIL "+help.Usage("stop"))
		return 1
	}
	if why != "" {
		s.Why = why
	}
	if !s.load() {
		return 1
	}
	t, err := terminal(s.Cfg, s.Env)
	if err != nil {
		s.say("FAIL %v", err)
		return 1
	}
	s.H = t.Control
	if s.Idle = s.Env.Get(stopIdleEnv) != ""; s.Idle && t.Panes != nil {
		desk := desktopOf(s.Env, nil)
		defer func() { _ = desk.Close() }()
		s.Notify = restartNotifier(notifyChain(desk, s.Cfg.TerminalKind(), t.Panes), s.Cfg.Root, s.Env, out)
	}
	return s.stop(context.Background())
}

// startCmd is `obor start` in a project: its steps, then STARTED <name> (or FAIL, exit 1).
func startCmd(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(out, "FAIL "+help.Usage("start"))
		return 1
	}
	s := &sleeper{Env: project.OSEnv, Out: out}
	if !s.load() {
		return 1
	}
	return s.start(context.Background())
}

// load reads the project's config as the readers do (an unknown key is a warning: stop must work on a config newer
// than this binary) and the process's cwd.
func (s *sleeper) load() bool {
	cfg, warn, rc := loadReader()
	if rc != 0 {
		fmt.Fprintln(s.Out, "FAIL not in an obor project (no loadable .obor/config.json)")
		return false
	}
	if warn != "" {
		s.say("%s", warn)
	}
	s.Cfg = cfg
	s.Cwd, _ = os.Getwd()
	return true
}

func (s *sleeper) name() string { return s.Cfg.ProjectName() }

// stop is obor stop's one transition, in order: (0) not from a worker (OBOR_ROLE worker or a lane's cwd); (1) serve
// answers for the project (else: start serve first); (2) serve paused by stop's own untimed pause, so nothing new is
// dispatched (a pause in force already is replaced, and recorded); (3) the tasks in progress, asked of serve: refused,
// or with --force kept open (the agents stop; the tasks continue at obor start) — never the lane whose agent runs in
// the caller's own pane (project.PaneOf); (4) herdr's panes listed (an error refuses) and every agent obor
// started in the project stopped but the caller's own; (5) a wait, bounded, while serve's session.delete rule still
// has sessions to delete (those stops made disposable among them: awaitDeletes); (6) serve ended (its service
// job uninstalled; one in a pane or run by hand asked to exit over its socket) and confirmed down (its socket and lock
// gone); (7) the marker written, with the replaced pause (the project's entry in the machine's list stays). A refusal after (2) restores the replaced pause while it has not expired, else clears stop's. A stopped
// project's stop says so and does nothing.
// With Idle, (4) and the moment before (6) are nobody's fresh read in place of the agents' stops, and (7) renames the
// stopping file, written before (2), to the marker.
func (s *sleeper) stop(ctx context.Context) int {
	root := s.Cfg.Root
	repo, _ := project.Find(s.Cwd)
	if r := project.DetectRole(repo, s.Cfg, s.Env); r.Role == "worker" {
		where := "OBOR_ROLE=worker"
		if r.Lane != "" {
			where = "lane " + r.Lane
		}
		fmt.Fprintf(s.Out, "FAIL obor stop is the owner's or the lead's, not a worker's (%s): run it in %s\n", where, root)
		return 1
	}
	if project.Stopped(root) {
		s.say("STOPPED %s (already: %s; obor start wakes it)", s.name(), project.StoppedFile(root))
		if s.Free {
			return s.free(ctx)
		}
		return 0
	}
	ps, err := s.status(ctx)
	if err != nil {
		fmt.Fprintf(s.Out, "FAIL obor serve does not answer for %s (%v): start serve first (obor serve, or obor serve "+
			"install), then obor stop\n", root, err)
		return 1
	}
	c := caller(s.Env, s.Cwd, s.Cfg)
	m := project.StopMarker{Why: s.Why} // the pause stop replaces: a refusal and obor start restore it
	if ps.Paused != nil && ps.Paused.Why != stopPause {
		m.PauseWhy, m.PauseUntil = ps.Paused.Why, ps.Paused.Until
		s.say("pause: %q in force (until %s): replaced by obor stop's, restored by obor start while it holds",
			m.PauseWhy, untilLine(m.PauseUntil))
	}
	if s.Idle {
		m.At = s.now()
		if err := project.BeginStopping(root, m); err != nil {
			fmt.Fprintf(s.Out, "FAIL the stopping file: %v\n", err)
			return 1
		}
	}
	p := &wire.PauseReq{Envelope: c, Why: stopPause}
	p.CallID = wire.NewCallID()
	reply, err := s.call(ctx, p)
	if err != nil { // Idle: serve undoes what the stopping file says
		fmt.Fprintf(s.Out, "FAIL pause: %v\n", err)
		return 1
	}
	s.say("pause: %s", reply)
	refuse := func(format string, a ...any) int {
		fmt.Fprintf(s.Out, "FAIL "+format+"\n", a...)
		if err := s.endStopPause(ctx, c, m); err != nil {
			s.say("pause: obor stop's not ended (%v): obor pause --clear", err)
		} else if s.Idle {
			if err := project.DropStopping(root); err != nil {
				s.say("stopping file: %v", err)
			}
		}
		return 1
	}

	if ps, err = s.status(ctx); err != nil { // paused now: no dispatch starts after this answer
		return refuse("obor serve stopped answering (%v)", err)
	}
	busy := openTasks(ps)
	if len(busy) > 0 && !s.Force {
		return refuse("tasks in progress: %s: finish or drop them, or obor stop --force (stops the agents; the tasks "+
			"stay open and continue at obor start)", busyList(busy))
	}
	switch own, err := s.ownLane(ctx, busy); {
	case err != nil:
		return refuse("%v", err)
	case own != "":
		pane, _ := project.PaneOf(s.Cfg, s.Env) // ownLane found the lane by it
		return refuse("lane %s's agent runs in this pane (%s): obor stop would stop its own caller: run it from the "+
			"owner's or the lead's pane", own, pane)
	}

	var stopped []string
	if s.Idle {
		err = s.nobody(ctx)
	} else {
		stopped, err = s.stopAgents(ctx)
	}
	if err != nil {
		return refuse("%v", err)
	}
	s.awaitDeletes(ctx, stopped)
	if s.Idle { // again: the wait may have taken minutes
		if err := s.nobody(ctx); err != nil {
			return refuse("%v", err)
		}
	}
	if err := s.stopServe(ctx, c); err != nil {
		return refuse("%v", err)
	}

	if s.Idle {
		err = project.FinishStopping(root)
	} else {
		m.At = s.now()
		err = project.WriteStopMarker(root, m)
	}
	if err != nil {
		fmt.Fprintf(s.Out, "FAIL the marker: %v\n", err)
		return 1
	}
	s.say("marker: %s written", project.StoppedFile(root))
	if s.Notify != nil {
		if err := s.Notify(ctx, asleepNote(s.name())); err != nil {
			s.say("notification: %v", err)
		}
	}
	if s.Free {
		s.say("STOPPED %s (obor start wakes it)", s.name())
		return s.free(ctx)
	}
	s.say("STOPPED %s (files stay; obor start wakes it)", s.name())
	return 0
}

// nobody is Idle's fresh read, under stop's pause: an error names what keeps the project awake, a read that failed, or
// that another start took this stop over (its stopping file is gone).
func (s *sleeper) nobody(ctx context.Context) error {
	ps, err := s.status(ctx)
	if err != nil {
		return fmt.Errorf("obor serve stopped answering (%v)", err)
	}
	if ps.Awake != "" {
		return fmt.Errorf("not idle: %s", ps.Awake)
	}
	panes, err := s.H.Panes(ctx)
	if err != nil {
		return fmt.Errorf("the terminal's panes not listed (%v): its agents may still run", err)
	}
	live, err := livePanes(ctx, s.Cfg, s.H, panes)
	if err != nil {
		return err
	}
	if len(live) > 0 {
		return fmt.Errorf("not idle: agent %s in pane %s", live[0].Label, live[0].ID)
	}
	if !project.Stopping(s.Cfg.Root) {
		return errors.New("a serve start or obor start took this stop over")
	}
	s.say("agents: none running, no work open")
	return nil
}

// asleepNote is the owner's note that serve put project to sleep.
func asleepNote(name string) osnotify.Note {
	return osnotify.Note{
		Key:    name + "/asleep",
		Group:  name,
		Kind:   osnotify.KindNeedsYou,
		Title:  "obor: " + name,
		Body:   project.AsleepLine,
		Target: osnotify.Target{Kind: osnotify.TargetProject, Project: name},
	}
}

// stopIdleEnv marks the stop serve starts itself (sleeper.Idle).
const stopIdleEnv = "OBOR_STOP_IDLE"

// stopLog is where that stop's lines go, the last one's only.
func stopLog(root string) string { return filepath.Join(project.StateDir(root), "stop.log") }

// sleepSelf is serve's stop of its own project (app.Options.Sleep): obor stop in a process of its own session, outside
// serve's service job, so it lives on to confirm serve down and write the marker. Its output goes to stopLog. It returns
// why the stop stopped nothing, or ctx's error once serve ends.
func sleepSelf(ctx context.Context, root string, env project.Env) error {
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{exe, "stop", project.NoAgentWhy}
	if svc := serviceOf(cfg, env); svc.Supported() && launched(ctx, svc, os.Getpid()) {
		args = svc.Outside(args)
	}
	f, err := os.Create(stopLog(root))
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = root, f, f
	cmd.Env = append(os.Environ(), stopIdleEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err = <-done:
	}
	if err == nil {
		return nil
	}
	b, _ := os.ReadFile(stopLog(root))
	for _, line := range strings.Split(string(b), "\n") {
		if why, ok := strings.CutPrefix(line, "FAIL "); ok {
			return errors.New(why)
		}
	}
	return fmt.Errorf("obor stop: %v (%s)", err, stopLog(root))
}

// free is obor stop --free: after the project is stopped, remove every clean registered worktree of this repo under
// lanes.dir (a configured path that is not this project's registered worktree is left alone), keeping
// dirty ones with their reason and printing the ignored bytes that go with each removal and the total freed (or
// would free, with DryRun: nothing removed). The lanes (lanes.count's L-*) are freed only while the project has no
// open task (app.OpenTasks: dispatched, waiting or in the merge loop, from the event log): with one, every lane is
// kept and one line names the open tasks; the other worktrees go by the cleanliness rule alone. An unreadable
// event log removes nothing (it is read before anything is removed). Each removed worktree's path, total and
// ignored size print before its removal, its success or failure on its own line afterward. A live serve or an agent
// still running for the project refuses it: stop's own steps ended both, so seeing one here is a race. Branches,
// config and the store are never touched.
func (s *sleeper) free(ctx context.Context) int {
	root := s.Cfg.Root
	fail := func(format string, a ...any) int {
		fmt.Fprintf(s.Out, "FAIL free: "+format+"\n", a...)
		return 1
	}
	if project.NewLock(app.FlockFile(root)).Held() || answers(wire.SocketPath(root)) {
		return fail("obor serve is running for %s: obor stop first", root)
	}
	if s.H == nil {
		return fail("the terminal's panes not listed: no terminal")
	}
	panes, err := s.H.Panes(ctx)
	if err != nil {
		return fail("the terminal's panes not listed (%v): cannot tell whether an agent still runs", err)
	}
	ownPane, _ := project.PaneOf(s.Cfg, s.Env)
	repo, _ := project.Find(s.Cwd)
	ownAgent := project.Self(repo, s.Cfg, s.Env)
	for _, p := range panes {
		if !projectAgent(s.Cfg, p) || p.ID == ownPane || ownAgent != "" && p.Label == ownAgent {
			continue
		}
		return fail("agent %s still runs in pane %s: obor stop it first", p.Label, p.ID)
	}
	g := s.Pruner
	if g == nil {
		g = checks.GitPruner{Cfg: s.Cfg}
	}
	cands, listed, err := s.freeCandidates(ctx, g)
	if err != nil {
		return fail("%v", err)
	}
	open, err := app.OpenTasks(root)
	if err != nil {
		return fail("the event log not read (%v): cannot tell which tasks are open; nothing removed", err)
	}
	if len(open) > 0 {
		s.say("free: lanes kept: open tasks %s (lanes are freed when no task is open)", strings.Join(open, ", "))
	}
	lanes := map[string]bool{}
	for _, l := range s.Cfg.Lanes() {
		lanes[project.Physical(l.Dir)] = true
	}
	var freed int64
	removed, failed := 0, false
	failOne := func(format string, a ...any) {
		fmt.Fprintf(s.Out, "FAIL free: "+format+"\n", a...)
		failed = true
	}
	for _, dir := range cands {
		if fi, err := os.Stat(dir); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			failOne("%s: %v", dir, err)
			continue
		} else if !fi.IsDir() {
			continue
		}
		dirt, err := g.Dirt(ctx, dir)
		if err != nil {
			failOne("%s: %v", dir, err)
			continue
		}
		ignored, err := g.IgnoredBytes(ctx, dir)
		if err != nil {
			failOne("%s: ignored files not measured: %v", dir, err)
			continue
		}
		if len(open) > 0 && lanes[project.Physical(dir)] {
			s.say("free: %s: kept (open tasks hold the lanes; ignored %s)", dir, humanSize(ignored))
			continue
		}
		if dirt != "" {
			s.say("free: %s: kept (%s; ignored %s)", dir, dirt, humanSize(ignored))
			continue
		}
		size, err := dirBytes(dir)
		if err != nil {
			failOne("%s: size not measured: %v", dir, err)
			continue
		}
		if s.DryRun {
			s.say("free: %s: would remove %s (ignored %s)", dir, humanSize(size), humanSize(ignored))
		} else {
			s.say("free: %s: removing %s (ignored %s)", dir, humanSize(size), humanSize(ignored))
			line, gone := removeTree(ctx, g, dir, listed[project.Physical(dir)])
			if !gone {
				failOne("%s: %s", dir, line)
				continue
			}
			s.say("free: %s: %s", dir, line)
		}
		freed += size
		removed++
	}
	if !s.DryRun {
		if gone, err := removeEmptyLanesDir(s.Cfg.LanesDir()); err != nil {
			failOne("%s: %v", s.Cfg.LanesDir(), err)
		} else if gone {
			s.say("free: %s: removed (only .DS_Store was left)", s.Cfg.LanesDir())
		}
	}
	if s.DryRun {
		s.say("free: total would free %s (%d worktrees)", humanSize(freed), removed)
	} else {
		s.say("free: total freed %s (%d worktrees)", humanSize(freed), removed)
	}
	if failed {
		return 1
	}
	return 0
}

// removeTree removes dir with git. When git fails after dropping the worktree's registration, git leaves the
// folder behind: remove it only when dir was in the worktree list at the start and git no longer lists it, saying
// how many files git left; if git still lists it, or it was not in the start list, keep it and report the failure.
func removeTree(ctx context.Context, g freeGit, dir string, wasListed bool) (line string, gone bool) {
	err := g.RemoveTree(ctx, dir)
	if err == nil {
		return "removed", true
	}
	trees, lerr := g.Trees(ctx)
	if lerr != nil {
		return fmt.Sprintf("not removed: %v (and git worktrees not listed: %v)", err, lerr), false
	}
	for _, t := range trees {
		if project.Physical(t.Dir) == project.Physical(dir) {
			return fmt.Sprintf("not removed: %v", err), false
		}
	}
	if !wasListed {
		return fmt.Sprintf("not removed: %v", err), false
	}
	if _, serr := os.Stat(dir); os.IsNotExist(serr) {
		return "removed", true
	} else if serr != nil {
		return fmt.Sprintf("not removed: %v; its folder: %v", err, serr), false
	}
	n, cerr := countFiles(dir)
	if cerr != nil {
		return fmt.Sprintf("not removed: %v; files left not counted: %v", err, cerr), false
	}
	if rerr := os.RemoveAll(dir); rerr != nil {
		return fmt.Sprintf("not removed: %v; git's leftovers not removed: %v", err, rerr), false
	}
	return fmt.Sprintf("removed (git left %d files)", n), true
}

// countFiles is the number of non-directory entries under dir.
func countFiles(dir string) (int, error) {
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	return n, err
}

// removeEmptyLanesDir removes dir when Lstat says it is a real directory (a symlink is kept, its target untouched)
// holding nothing but a regular .DS_Store file (and reports whether it did).
func removeEmptyLanesDir(dir string) (bool, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !fi.IsDir() {
		return false, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Name() != ".DS_Store" {
			return false, nil
		}
		info, err := e.Info()
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() {
			return false, nil
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return false, err
	}
	return true, nil
}

// freeCandidates is the worktrees obor stop --free considers: this project's registered worktrees (Trees, read
// once at the start) under lanes.dir, never the main checkout, never a path outside lanes.dir. It also returns
// the start list by physical path (what removeTree's leftover fallback checks). A configured lane, role or merge
// path that is not registered as this project's worktree is not a candidate.
func (s *sleeper) freeCandidates(ctx context.Context, g freeGit) ([]string, map[string]bool, error) {
	trees, err := g.Trees(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("git worktrees not listed: %v", err)
	}
	lanes, main := project.Physical(s.Cfg.LanesDir()), project.Physical(s.Cfg.Root)
	listed := map[string]bool{}
	for _, t := range trees {
		if t.Dir != "" {
			listed[project.Physical(t.Dir)] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range trees {
		if t.Dir == "" {
			continue
		}
		p := project.Physical(t.Dir)
		if p == main || !underDir(p, lanes) || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, t.Dir)
	}
	slices.Sort(out)
	return out, listed, nil
}

// underDir reports whether dir is strictly inside base (both absolute). Symlinks are resolved where they exist.
func underDir(dir, base string) bool {
	p, b := project.Physical(dir), project.Physical(base)
	rel, err := filepath.Rel(b, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// dirBytes is the apparent size of the regular files in dir, like du: symlinks count as links, never their targets.
func dirBytes(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

// humanSize is n bytes in B, KiB, MiB or GiB, one decimal place above bytes.
func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// start is obor start's steps: the marker moved aside (serve may start now; a rerun finds it there), serve's
// service job installed, the project registered, and obor stop's pause ended once serve answers — the pause it replaced
// restored while that has not expired, else cleared (a pause with another why stays) — then the marker removed.
// Serve not answering, or the pause not ended, fails with a retry line: obor start again completes it. Agents start
// on first use.
func (s *sleeper) start(ctx context.Context) int {
	root := s.Cfg.Root
	from := project.StoppedFile(root)
	if !project.Stopped(root) {
		from = project.StoppingFile(root) // a stop of serve's own that did not end
	}
	m, moved, pending, err := project.BeginStart(root)
	switch {
	case err != nil:
		fmt.Fprintf(s.Out, "FAIL the marker: %v\n", err)
		return 1
	case moved:
		s.say("marker: %s moved to %s", filepath.Base(from), project.StartingFile(root))
	case pending:
		s.say("marker: %s (an earlier obor start's)", project.StartingFile(root))
	default:
		s.say("marker: none (already)")
	}
	svc := serviceOf(s.Cfg, s.Env)
	sctx, cancel := context.WithTimeout(ctx, service.Deadline)
	defer cancel()
	if svc.Supported() {
		st := svc.Inspect(sctx)
		switch {
		case st.CouldNotAsk:
			fmt.Fprintf(s.Out, "FAIL obor serve install: %v (obor start again)\n", couldNotAsk(svc.Manager(), svc.Label(), st.Err))
			return 1
		case st.Current:
			s.say("serve: %s installed and loaded (already)", svc.Label())
		default:
			line, err := svc.Install(sctx)
			if err != nil {
				fmt.Fprintf(s.Out, "FAIL obor serve install: %v (obor start again)\n", err)
				return 1
			}
			s.say("serve: %s", line)
		}
	} else {
		s.say("serve: %s", service.Elsewhere)
	}
	switch changed, err := project.Register(root, s.Env); {
	case err != nil:
		fmt.Fprintf(s.Out, "FAIL the project list: %v (obor start again)\n", err)
		return 1
	case changed:
		s.say("projects: %s added to %s", s.name(), project.ProjectsFile(s.Env))
	default:
		s.say("projects: %s in %s (already)", s.name(), project.ProjectsFile(s.Env))
	}
	if !s.startPause(ctx, m) {
		return 1
	}
	if err := project.EndStart(root); err != nil {
		fmt.Fprintf(s.Out, "FAIL the marker: %v (obor start again)\n", err)
		return 1
	}
	s.say("STARTED %s (agents start on first use)", s.name())
	return 0
}

// startPause ends obor stop's pause once serve answers (within Wait): m's pause restored while it holds, else
// cleared; a pause in force with another why is not stop's and stays. false: serve did not answer, or refused (FAIL
// said, with the retry).
func (s *sleeper) startPause(ctx context.Context, m project.StopMarker) bool {
	var ps *wire.ProjectStatus
	var err error
	for deadline := time.Now().Add(s.wait()); ; time.Sleep(200 * time.Millisecond) {
		if ps, err = s.status(ctx); err == nil || time.Now().After(deadline) {
			break
		}
	}
	switch {
	case err != nil:
		fmt.Fprintf(s.Out, "FAIL obor serve does not answer for %s (%v): obor stop's pause holds; once serve runs "+
			"(obor serve, or obor serve install), obor start again\n", s.Cfg.Root, err)
		return false
	case ps.Paused == nil || ps.Paused.Why != stopPause:
		s.say("pause: none of obor stop's (already)")
		return true
	}
	if err := s.endStopPause(ctx, caller(s.Env, s.Cwd, s.Cfg), m); err != nil {
		fmt.Fprintf(s.Out, "FAIL pause: obor stop's not ended (%v): obor start again\n", err)
		return false
	}
	return true
}

// endStopPause ends obor stop's pause in force: the pause m records restored (its why and end) while it has not
// expired, else the pause cleared.
func (s *sleeper) endStopPause(ctx context.Context, id wire.Envelope, m project.StopMarker) error {
	c := wire.EndStopPause(id, m, s.now())
	reply, err := s.call(ctx, c)
	if err != nil {
		return err
	}
	if !c.Clear {
		s.say("pause: %q restored: %s", m.PauseWhy, reply)
		return nil
	}
	if m.PauseWhy != "" {
		s.say("pause: %q expired (until %s): not restored", m.PauseWhy, untilLine(m.PauseUntil))
	}
	s.say("pause: %s", reply)
	return nil
}

// untilLine is a pause's end as local time, or "cleared".
func untilLine(until int64) string {
	if until == 0 {
		return "cleared"
	}
	return time.Unix(until, 0).Format("2006-01-02 15:04")
}

// ownLane is the lane among busy whose agent runs in the caller's own pane (project.PaneOf): its label is that
// lane's agent or its cwd in that lane. "": none, or no pane of the caller's. An error: herdr's panes not listed, so
// the caller's pane is not known.
func (s *sleeper) ownLane(ctx context.Context, busy []busyTask) (string, error) {
	own, _ := project.PaneOf(s.Cfg, s.Env) // none: the caller runs in no pane, so no lane's agent is its own
	lanes := map[string]bool{}
	for _, b := range busy {
		if b.Lane != "" {
			lanes[b.Lane] = true
		}
	}
	if own == "" || len(lanes) == 0 {
		return "", nil
	}
	panes, err := s.H.Panes(ctx)
	if err != nil {
		return "", fmt.Errorf("the terminal's panes not listed (%v): the caller's pane %s is not known; obor stop again "+
			"once the terminal answers", err, own)
	}
	for _, p := range panes {
		if p.ID != own {
			continue
		}
		if info, ok := s.Cfg.AgentLookup(p.Label, ""); p.Label != "" && ok && lanes[info.Lane] {
			return info.Lane, nil
		}
		for _, l := range s.Cfg.Lanes() {
			if lanes[l.Name] && p.Cwd != "" && project.LabelOurs(s.Cfg, p.Label, p.Cwd, l.Dir) {
				return l.Name, nil
			}
		}
	}
	return "", nil
}

// status is serve's status of this project (2 s): an error when serve does not answer, or answers for another root
// or before its project is loaded.
func (s *sleeper) status(ctx context.Context) (*wire.ProjectStatus, error) {
	actx, cancel := context.WithTimeout(ctx, 2*time.Second)
	ss, err := s.ask(actx)
	cancel()
	switch p := ss.Project; {
	case err != nil:
		return nil, err
	case p == nil:
		return nil, fmt.Errorf("serve has not loaded the project yet")
	case filepath.Clean(p.Root) != filepath.Clean(s.Cfg.Root):
		return nil, fmt.Errorf("the socket's serve serves %s", p.Root)
	default:
		return p, nil
	}
}

// openTasks is serve's open tasks: every task it still has in its merge loop (working, gating, merging, waiting …),
// which is every task that does not say it ended: an answer that names no ended field keeps its tasks open.
func openTasks(p *wire.ProjectStatus) (out []busyTask) {
	for _, t := range p.Tasks {
		if !t.Ended {
			out = append(out, busyTask{Task: t.Task, Lane: t.Lane, State: t.State})
		}
	}
	return out
}

func busyList(bs []busyTask) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		where := b.Lane
		if where == "" {
			where = "no lane"
		}
		parts = append(parts, fmt.Sprintf("%s (%s, %s)", b.Task, where, b.State))
	}
	return strings.Join(parts, ", ")
}

// stopAgents stops every agent of the project that runs in a labelled pane (a lane's worker, a role agent, an agents
// entry), except the caller's own pane and agent: each pane stays labelled, at its shell (launch.Launcher.Stop, with
// --force a working one too); it returns the panes it stopped. An error: herdr's panes not listed (no proof that no
// agent runs), or an agent that did not stop.
func (s *sleeper) stopAgents(ctx context.Context) ([]string, error) {
	panes, err := s.H.Panes(ctx)
	if err != nil {
		return nil, fmt.Errorf("the terminal's panes not listed (%v): its agents may still run; obor stop again once "+
			"the terminal answers", err)
	}
	repo, _ := project.Find(s.Cwd)
	ownPane, _ := project.PaneOf(s.Cfg, s.Env)   // none: no pane of the caller's to spare
	ownAgent := project.Self(repo, s.Cfg, s.Env) // derived
	var stopped []string
	for _, p := range panes {
		if p.ID == ownPane || ownAgent != "" && p.Label == ownAgent || !projectAgent(s.Cfg, p) {
			continue
		}
		line, err := s.stopOne(ctx, p.Label, p.ID)
		if err != nil {
			if ev := launch.Evidence(err); ev != "" {
				s.say("%s", ev)
			}
			return nil, fmt.Errorf("agent %s (pane %s): %v", p.Label, p.ID, err)
		}
		s.say("agents: %s", line)
		stopped = append(stopped, p.ID)
	}
	if len(stopped) == 0 {
		s.say("agents: none running (already)")
	}
	return stopped, nil
}

// sessionsWait bounds obor stop's wait for serve's session.delete rule (awaitDeletes).
const sessionsWait = 2 * time.Minute

// awaitDeletes is obor stop's wait, after the agents' stops and before serve goes down, while serve's session.delete
// rule still has sessions to delete (its status' SessionsToDelete: the sessions those stops made disposable among
// them, as the rule alone decides) or serve still shows one of the stopped panes running an agent (it has not seen
// that stop yet, so its count does not hold the session yet). The rule runs under stop's pause (a pause gates
// dispatches, never the rule pass). The count reported is what left the rule's list, success or failure: a failed
// delete leaves the count too, and serve logs it. Bounded by sessionsWait (SessionsWait in tests); it never refuses
// the stop: what is left, the next obor start's serve deletes.
func (s *sleeper) awaitDeletes(ctx context.Context, stopped []string) {
	bound := s.SessionsWait
	if bound <= 0 {
		bound = sessionsWait
	}
	deadline, handled, last := time.Now().Add(bound), 0, -1
	for {
		ps, err := s.status(ctx)
		if err != nil {
			s.say("sessions: serve does not answer (%v): the next obor start deletes what is left", err)
			return
		}
		left, running := ps.SessionsToDelete, runningIn(ps, stopped)
		if last > left {
			handled += last - left // a count that fell between two answers: the rule handled that many
		}
		last = left
		switch {
		case left == 0 && running == "" && handled == 0:
			s.say("sessions: none left to delete")
			return
		case left == 0 && running == "":
			s.say("sessions: %d handled (a failed delete is a line in serve's log)", handled)
			return
		case time.Now().After(deadline) || ctx.Err() != nil:
			done := fmt.Sprintf("%d handled, ", handled)
			if running != "" {
				s.say("sessions: %sserve still shows an agent in pane %s after %s: the next obor start deletes "+
					"what is left", done, running, bound)
				return
			}
			s.say("sessions: %s%d left: the next obor start deletes them", done, left)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// runningIn is the first of panes that serve's status shows running an agent ("": none).
func runningIn(ps *wire.ProjectStatus, panes []string) string {
	for _, a := range ps.Agents {
		if slices.Contains(panes, a.Pane) {
			return a.Pane
		}
	}
	return ""
}

// projectAgent: p runs an agent of cfg's project in a pane labelled with its name (a lane's worker, a role agent, an
// agents entry), the pane's cwd the project's or the agent's own.
func projectAgent(cfg *config.Config, p port.Pane) bool {
	return p.Agent != "" && project.AgentPane(cfg, p.Label, p.Cwd)
}

// stopServe ends the project's running serve and confirms it down. Where a service manager keeps it, its State
// is read first: a manager that could not be asked, or a definition naming another project's root, refuses
// before anything is stopped. The job is uninstalled first, loaded or only installed (loaded it ends the
// manager's serve, and no managed serve takes over the lock; a definition it left behind goes); a serve that
// is not the manager's (in a pane, or run by hand, on any OS) is then asked to exit over its socket
// (wire.MethodExit: its graceful exit). Down is serve.flock released and serve.sock not answering, within Wait.
func (s *sleeper) stopServe(ctx context.Context, id wire.Envelope) error {
	root := s.Cfg.Root
	svc := serviceOf(s.Cfg, s.Env)
	sctx, cancel := context.WithTimeout(ctx, service.Deadline)
	defer cancel()
	pid, managed, how := servePID(root), false, "its exit"
	if svc.Supported() {
		st := svc.Inspect(sctx)
		if st.CouldNotAsk {
			return couldNotAsk(svc.Manager(), svc.Label(), st.Err)
		}
		if err := otherOwner(st, root, s.Cfg.ProjectName()); err != nil {
			return err
		}
		managed = st.Loaded && pid != 0 && st.PID == pid
		if st.Loaded || st.Installed { // the manager's own job, or one only installed: it goes too
			line, err := svc.Uninstall(sctx)
			if err != nil {
				return fmt.Errorf("obor serve uninstall: %v", err)
			}
			s.say("serve: %s", line)
			if st.Loaded {
				how = "its uninstall"
			}
		}
	}
	if !managed {
		c := &wire.ExitReq{Envelope: id, Why: "obor stop: " + s.Why}
		c.CallID = wire.NewCallID()
		reply, err := s.call(ctx, c)
		if err != nil {
			return fmt.Errorf("obor serve (pid %d) not ended: its exit: %v", pid, err)
		}
		s.say("serve: %s (pid %d)", reply, pid)
		how = "its exit"
	}
	lock, sock := project.NewLock(app.FlockFile(root)), wire.SocketPath(root)
	for deadline := time.Now().Add(s.wait()); lock.Held() || answers(sock); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("obor serve (pid %d) still holds %s or %s %s after %s", pid, lock.Path, sock,
				s.wait(), how)
		}
	}
	s.say("serve: down (pid %d: %s and %s released)", pid, filepath.Base(lock.Path), filepath.Base(sock))
	return nil
}

// answers: something accepts connections on the unix socket at path.
func answers(path string) bool {
	conn, err := net.DialTimeout("unix", path, 200*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func (s *sleeper) stopOne(ctx context.Context, agent, pane string) (string, error) {
	if s.Stop != nil {
		return s.Stop(ctx, agent, pane, s.Force)
	}
	l := &launch.Launcher{Cfg: s.Cfg, Env: s.Env, H: s.H, Out: io.Discard}
	return l.Stop(ctx, agent, pane, s.Force)
}

func (s *sleeper) ask(ctx context.Context) (wire.Status, error) {
	if s.Ask != nil {
		return s.Ask(ctx)
	}
	return wire.Ask(ctx, wire.SocketPath(s.Cfg.Root))
}

func (s *sleeper) call(ctx context.Context, r wire.Req) (string, error) {
	if s.Call != nil {
		return s.Call(ctx, r)
	}
	return wire.Verdict(ctx, wire.SocketPath(s.Cfg.Root), r)
}

func (s *sleeper) wait() time.Duration {
	if s.Wait > 0 {
		return s.Wait
	}
	return 30 * time.Second
}

func (s *sleeper) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}
