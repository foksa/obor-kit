package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/launch"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
	"obor/internal/setup"
	"obor/internal/store"
)

// restart is `obor restart` (internal/launch): progress lines, then the result line last, RESTARTED / STOPPED,
// SCHEDULED (the caller's own pane: a detached run does it once the agent is idle) or FAIL (exit 1).
// A first prompt, a model and an effort are serve's (a brief, a dispatch), never a flag here; the flags restart
// does not take are unknown, so they get the usage. --handoff is the lead's handoff restart: it implies --fresh and
// sets launch.Request.Handoff, which a scheduled run carries in its argv (Args).
func restart(args []string) int {
	usage := func() int { fmt.Fprintln(out, "FAIL "+help.Usage("restart")); return 1 }
	// --stop is restart's own flag, not a Request field: take it out, then let launch.ParseRequest own every flag
	// that maps to one (its write side is Request.Args, so the two cannot drift).
	stopIt, rest := false, make([]string, 0, len(args))
	for _, a := range args {
		if a == "--stop" {
			stopIt = true
		} else {
			rest = append(rest, a)
		}
	}
	req, perr := launch.ParseRequest(rest)
	if perr != nil {
		return usage()
	}
	req.Fresh = req.Fresh || req.Handoff // the handoff form is a fresh session
	switch {
	case req.Agent == "":
		return usage()
	case stopIt && req.Handoff:
		fmt.Fprintln(out, "FAIL --stop takes no --handoff")
		return 1
	case stopIt && req.Fresh:
		fmt.Fprintln(out, "FAIL --stop takes no --fresh")
		return 1
	}

	cwd, _ := os.Getwd()
	repo, ferr := project.Find(cwd)
	if ferr != nil {
		errf("obor: not in a git repository (no .obor/config.json)")
		return 3
	}
	cfg, lerr := config.Load(repo.Root)
	switch {
	case errors.Is(lerr, config.ErrNoConfig): // no .obor/config.json: there is no config to look the agent up in
		errf("%s", strings.TrimSuffix(lerr.Error(), ": "+config.ErrNoConfig.Error()))
		return 3
	case lerr != nil:
		fmt.Fprintf(out, "FAIL the config does not load: %v (obor config validate)\n", lerr)
		return 1
	}
	// --handoff is the lead's alone: only the lead's role has the handoff form of its first prompt. A role agent's
	// restart asks for a new session with --fresh and gets its plain prompt.
	if req.Handoff {
		if info, ok := cfg.AgentLookup(req.Agent, ""); !ok || info.Role != "lead" {
			fmt.Fprintln(out, "FAIL --handoff is the lead's handoff restart: "+req.Agent+" is not the lead")
			return 1
		}
	}
	t, err := terminal(cfg, project.OSEnv)
	if err != nil {
		fmt.Fprintln(out, "FAIL "+err.Error())
		return 1
	}
	// A role agent on no lane with no pane gets one, as obor setup role <role> --start places it; the lead's own
	// starts and the lanes keep their paths.
	if !stopIt {
		if info, ok := cfg.AgentLookup(req.Agent, ""); ok && info.Role != "" && info.Role != "lead" && info.Lane == "" {
			req.Place = roleAgentPlacer(cfg, repo.Root, project.OSEnv, t.Setup, out, req.Agent, info.Role)
		}
	}
	l := &launch.Launcher{Env: project.OSEnv, H: t.Control, Out: out, Cfg: cfg}
	if t.Panes != nil {
		// A scheduled run's failure reaches the owner, as serve's notifications do, decided by the
		// machine settings read cold here (restartNotifier), through this command's own chain: a
		// short-lived command's desktop backend, whose notes offer no click.
		desk := desktopOf(project.OSEnv, nil)
		defer func() { _ = desk.Close() }()
		l.Notify = restartNotifier(notifyChain(desk, cfg.TerminalKind(), t.Panes), repo.Root, project.OSEnv, out)
	}
	l.Job = func(ctx context.Context, role, lane string) (string, error) {
		return serveAgentJob(ctx, cfg, req.Agent, role, lane)
	}
	ctx := context.Background()
	var line string
	if stopIt {
		line, err = l.Stop(ctx, req.Agent, req.Pane, req.Force)
	} else {
		line, err = l.Restart(ctx, req)
	}
	return launchResult(out, line, err)
}

// roleAgentPlacer is `obor restart <role agent>`'s Launch.Place for a role agent with no pane: a pane placed as
// obor setup role <role> --start places it (setup's PlaceAgent), with a failed placement naming the command that
// places one by hand. nil without a terminal setup.
func roleAgentPlacer(cfg *config.Config, root string, env project.Env, ts port.TerminalSetup, out io.Writer, agent, role string) *port.Placer {
	if ts == nil {
		return nil
	}
	return &port.Placer{Place: func(ctx context.Context, vars []string) (string, error) {
		rc, _ := cfg.Role(role)
		if rc.Type == "" {
			return "", fmt.Errorf("roles.%s is not set (a model ref, e.g. <model>[:<effort>]): a new pane for %s needs it; "+
				"obor setup role %s", role, agent, role)
		}
		s := &setup.Setup{Dir: root, Env: env, T: ts, Out: out}
		pane, err := s.PlaceAgent(ctx, agent, vars)
		if err != nil {
			return "", fmt.Errorf("%w; obor setup role %s", err, role)
		}
		return pane, nil
	}}
}

// restartNotifier is the detached run's notifier: it decides each note by the machine settings read
// cold for it, keyed by project.NameAt(root) and nothing else. A failed read is logged as serve logs
// it and the defaults decide; with no project name at root the note is not shown and the log line
// names the root. It only ever sends restart_failed notes, so the lead check passes false.
// A note the settings drop or hold is not shown and is no error: the run's failure line is what the
// log, and the pane's owner, already have.
func restartNotifier(notify func(ctx context.Context, n osnotify.Note) (string, error), root string, env project.Env, log io.Writer) func(ctx context.Context, n osnotify.Note) error {
	return func(ctx context.Context, n osnotify.Note) error {
		s, _, err := settings.Load(env)
		if err != nil {
			fmt.Fprintf(log, "settings: %v; notifications follow the defaults\n", err)
			s = settings.Settings{}
		}
		name, ok := project.NameAt(root)
		if !ok {
			fmt.Fprintf(log, "notification %q: not shown: no project name at %s\n", n.Title, root)
			return nil
		}
		if outcome, reason := settings.Decide(s, name, n.Kind, time.Now(), false); outcome != settings.OutcomeShown {
			fmt.Fprintf(log, "notification %q: not shown: %s\n", n.Title, reason)
			return nil
		}
		_, err = notify(ctx, n)
		return err
	}
}

// launchResult prints a launch's result (obor restart): the evidence of a give-up, then the result line
// or FAIL (1).
func launchResult(w io.Writer, line string, err error) int {
	var fail project.Fail
	if ev := launch.Evidence(err); ev != "" {
		fmt.Fprintln(w, ev)
	}
	switch {
	case errors.As(err, &fail):
		fmt.Fprintln(w, "FAIL "+string(fail))
		return 1
	case err != nil:
		fmt.Fprintf(w, "FAIL %v\n", err)
		return 1
	}
	fmt.Fprintln(w, line)
	return 0
}

// serveAgentJob is the job agent's (role's; a lane's worker on lane, the integrator's lane is "") restart carries as its
// wake ("": none): serve's answer, by the rule its job_next hands jobs out (the agent's oldest open job, never a
// held one). serve not answering within a few seconds (no socket, an error, a timeout) refuses the restart where serve
// may hold a job: for the integrator always (no lane row says otherwise), for a lane whose row holds a task.
func serveAgentJob(ctx context.Context, cfg *config.Config, agent, role, lane string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return resolveAgentJob(cfg.Root, agent, role, lane, func(c wire.RestartJobReq) (string, error) {
		return wire.Verdict(ctx, wire.SocketPath(cfg.Root), &c)
	})
}

// resolveAgentJob is serveAgentJob over ask (serve's restart_job).
func resolveAgentJob(root, agent, role, lane string, ask func(wire.RestartJobReq) (string, error)) (string, error) {
	job, err := ask(wire.RestartJobReq{Envelope: wire.Envelope{Root: root, Agent: agent, Role: role}, Lane: lane})
	if err == nil {
		return job, nil
	}
	if role == "integrator" {
		return "", project.Failf("restart %s: obor serve is not running; it may hold an open job for %s: start serve, "+
			"then restart", agent, agent)
	}
	row, ok, rerr := store.ReadLaneAt(root, lane)
	if rerr != nil { // no proof the lane holds nothing: it may hold a task whose job serve would give
		return "", fmt.Errorf("%s: its state row cannot be read (%v), so obor serve may hold a job for it: start obor "+
			"serve, then retry", lane, rerr)
	}
	if !ok || row.Task == "" {
		return "", nil // no task on the lane: the plain restart
	}
	return "", fmt.Errorf("%s holds %s and obor serve cannot tell its job (%v): start obor serve (obor serve restart "+
		"for the installed service, obor serve in a pane; obor status --facts checks it), then retry", lane, row.Task, err)
}
