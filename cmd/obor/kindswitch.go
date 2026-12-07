package main

// kindswitch.go: a project runs in the terminal obor is called from. obor lead and obor init typed in another terminal
// than the one serve runs move the project there, unless an agent of the project is live in the old one.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/app"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/service"
)

// movesTo is the terminal kind the caller of obor lead moves the project to: the caller's (callerTerminal) when it is
// another than the kind serve runs (cfg.TerminalKind); "": the project stays (the caller sits in no terminal, or in
// serve's).
func movesTo(env project.Env, cfg *config.Config) string {
	if to := callerTerminal(env); to != "" && to != cfg.TerminalKind() {
		return to
	}
	return ""
}

// kindSwitch moves a project to another terminal kind: refused, nothing changed, while an agent of the project
// (projectAgent: the lead, a lane's worker, a role agent) is live in the terminal serve runs; else, with serve down,
// the kind recorded (app.SwitchKind, which drops the old terminal's records) and serve started again on it. live and
// serve are its outside systems (nil: liveAgents and serveAround; tests fake them).
type kindSwitch struct {
	env project.Env
	out io.Writer
	// live is the project's agents live in cfg's terminal; serve runs apply with the project's serve down and starts
	// serve again after.
	live  func(ctx context.Context, cfg *config.Config) ([]port.Pane, error)
	serve func(ctx context.Context, cfg *config.Config, apply func() error) error
}

// run moves cfg's project to kind to and returns its config as reloaded on it.
func (m kindSwitch) run(ctx context.Context, cfg *config.Config, to string) (*config.Config, error) {
	from, name := cfg.TerminalKind(), cfg.ProjectName()
	live := m.live
	if live == nil {
		live = func(ctx context.Context, cfg *config.Config) ([]port.Pane, error) { return liveAgents(ctx, cfg, m.env) }
	}
	agents, err := live(ctx, cfg)
	if err != nil {
		return nil, project.Failf("%s runs in %s, whose panes were not read (%v): no proof that none of its agents runs "+
			"there; run obor lead here again once %s answers", name, from, err, from)
	}
	if len(agents) > 0 {
		return nil, project.Fail(liveRefusal(name, from, agents))
	}
	serve := m.serve
	if serve == nil {
		serve = func(ctx context.Context, cfg *config.Config, apply func() error) error {
			return serveAround(ctx, cfg, m.env, m.out, apply)
		}
	}
	apply := func() error {
		line, err := app.SwitchKind(cfg.Root, to)
		if line != "" {
			fmt.Fprintln(m.out, line)
		}
		return err
	}
	if err := serve(ctx, cfg, apply); err != nil {
		return nil, project.Failf("%s not moved from %s to %s: %v", name, from, to, err)
	}
	next, err := config.Load(cfg.Root)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(m.out, "terminal: %s runs in %s (it ran in %s)\n", name, to, from)
	return next, nil
}

// liveRefusal is the refusal of a move while agents of the project named name are live in terminal from: each agent at
// its pane, and the two ways on.
func liveRefusal(name, from string, agents []port.Pane) string {
	at := make([]string, 0, len(agents))
	for _, a := range agents {
		at = append(at, a.Label+" at "+a.ID)
	}
	use, stop := "it", fmt.Sprintf("`obor restart %s --stop`", agents[0].Label)
	if len(agents) > 1 {
		use, stop = "them", "`obor restart <agent> --stop` for each"
	}
	return fmt.Sprintf("%s runs in %s: %s. Use %s there, or %s and run obor lead here again", name, from,
		strings.Join(at, ", "), use, stop)
}

// liveAgents is the agents of cfg's project live in its terminal (projectAgent); a terminal that is not running has
// none.
func liveAgents(ctx context.Context, cfg *config.Config, env project.Env) ([]port.Pane, error) {
	t, err := terminal(cfg, env)
	if err != nil {
		return nil, err
	}
	panes, err := t.Control.Panes(ctx)
	if port.NotRunning(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []port.Pane
	for _, p := range panes {
		if projectAgent(cfg, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// serveAround runs apply with cfg's serve down and starts serve again after, so it connects to the kind apply
// records: launchd's agent (loaded, or only installed) is uninstalled (its serve ends), apply runs, and the agent is
// installed again from the config reloaded (the new kind's variables) and its answer waited for. A serve launchd does
// not run (in a pane, or run by hand) is refused before anything: it would watch the old terminal until restarted by
// hand. No serve and no agent: apply alone (the next serve reads the kind).
func serveAround(ctx context.Context, cfg *config.Config, env project.Env, out io.Writer, apply func() error) error {
	root := cfg.Root
	svc := serviceOf(cfg, env)
	ctx, cancel := context.WithTimeout(ctx, service.Deadline)
	defer cancel()
	launchd, lpid := false, 0
	if svc.Supported() {
		pid, loaded := svc.PID(ctx)
		_, statErr := os.Stat(svc.PlistPath())
		launchd, lpid = loaded || statErr == nil, pid
	}
	if pid := servePID(root); answers(wire.SocketPath(root)) && (!launchd || pid != lpid) {
		return fmt.Errorf("serve runs outside launchd (pid %d): stop it, then run obor lead here again", pid)
	}
	if !launchd {
		return apply()
	}
	line, err := svc.Uninstall(ctx)
	if err != nil {
		return fmt.Errorf("obor serve uninstall: %v", err)
	}
	fmt.Fprintf(out, "serve: %s\n", line)
	lock := project.NewLock(app.FlockFile(root))
	for deadline := time.Now().Add(30 * time.Second); lock.Held(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("serve still holds %s after its uninstall", filepath.Base(lock.Path))
		}
	}
	if err := apply(); err != nil { // the old kind stays: its agent goes back
		if line, ierr := svc.Install(ctx); ierr == nil {
			fmt.Fprintf(out, "serve: %s\n", line)
		}
		return err
	}
	next, err := config.Load(root)
	if err != nil {
		return err
	}
	if line, err = serviceOf(next, env).Install(ctx); err != nil {
		return fmt.Errorf("obor serve install: %v (obor serve install starts it)", err)
	}
	fmt.Fprintf(out, "serve: %s\n", line)
	d := serveWait(env)
	if dl, ok := ctx.Deadline(); ok {
		d = min(d, time.Until(dl))
	}
	if err := waitServe(ctx, root, d); err != nil {
		return fmt.Errorf("serve did not answer in %s after its install (obor status)", d.Round(time.Millisecond))
	}
	fmt.Fprintln(out, "serve ready")
	return nil
}
