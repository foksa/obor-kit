package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/mcp"
	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/setup"
)

// setupCmd is `obor setup <lane|pane|role|githooks|agents|mcp> …` (internal/setup): progress lines, then OK …
// or FAIL … (exit 1).
func setupCmd(args []string) int {
	cwd, _ := os.Getwd()
	kit := project.KitRoot(project.OSEnv)
	var cfg *config.Config // the project's, when obor setup runs in one (obor init: its terminal, below)
	root := ""
	if repo, err := project.Find(cwd); err == nil {
		root = repo.Root
		cfg, _, _ = config.LoadReader(root)
	}
	if len(args) > 0 && args[0] == "obor-init" {
		// obor init decides its terminal first (the --terminal given, else the caller's, else serve's for a project set
		// up before and the one that answers for a new one)
		kind, line, rest, err := initTerminalKind(context.Background(), project.OSEnv, root, cfg, args[1:],
			realProbes(project.OSEnv))
		if err != nil {
			fmt.Fprintf(out, "FAIL %s\n", err)
			return 1
		}
		if line != "" {
			fmt.Fprintln(out, line)
		}
		// a project set up before, typed in another terminal than serve's: it moves there before init's steps
		if cfg != nil && kind != cfg.TerminalKind() {
			m := kindSwitch{env: project.OSEnv, out: out}
			if _, err := m.run(context.Background(), cfg, kind); err != nil {
				fmt.Fprintf(out, "FAIL %s\n", err)
				return 1
			}
		}
		args = append([]string{"obor-init"}, rest...)
		cfg = config.OnTerminal(kind)
	}
	t, err := terminal(cfg, project.OSEnv)
	if err != nil {
		errf("FAIL obor setup: %v", err)
		return 1
	}
	s := &setup.Setup{Kit: kit, Dir: cwd, Env: project.OSEnv, T: t.Setup, Check: t.Check, Note: t.Note, Out: out, McpCheck: mcp.Check,
		Launcher: launcherFor(project.OSEnv, kit, t.Control, out, nil), Serve: serveInstaller(project.OSEnv),
		Installed: serveInstalled(project.OSEnv), Down: teardownOf(project.OSEnv, cwd, t.Control)}
	return s.Run(context.Background(), args)
}

// initCmd is `obor init` (setup.InitUsage): the project set up with no questions
// (internal/setup/oborinit.go), its summary, OK or FAIL; when that succeeds the lead starts (obor lead's start: a lead
// already running is OK, nothing touched, so a rerun of init stays a safe repair; after --terminal, in that terminal,
// with no move to the caller's).
func initCmd(args []string) int {
	return initFlow{
		init: func(a []string) int { return setupCmd(append([]string{"obor-init"}, a...)) },
		lead: func(ctx context.Context, on string) int {
			cwd, _ := os.Getwd()
			// initRun fails: init has just written the config, so obor lead must not run init again
			r := leadRun{dir: cwd, kit: project.KitRoot(project.OSEnv), env: project.OSEnv, out: out, on: on,
				initRun: func(context.Context) int { fmt.Fprintln(out, "FAIL obor init wrote no config"); return 1 }}
			return r.run(ctx, nil)
		},
	}.run(context.Background(), args)
}

// initFlow is obor init then the lead: init's steps (init), and only when they end 0 the lead start (lead), given the
// terminal init's --terminal named ("": none). Tests fake both.
type initFlow struct {
	init func(args []string) int
	lead func(ctx context.Context, on string) int
}

func (f initFlow) run(ctx context.Context, args []string) int {
	if rc := f.init(args); rc != 0 {
		return rc
	}
	return f.lead(ctx, terminalFlag(args))
}

// terminalFlag is the terminal args' --terminal names, the last one given as initTerminalKind reads them ("": none).
func terminalFlag(args []string) string {
	on := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--terminal" {
			on = args[i+1]
			i++
		}
	}
	return on
}

// serveInstalled is setup's Installed: the definition file of cfg's serve job (service State) when it is
// installed, loaded or not. A manager that could not be asked is an error: rename refuses on it.
func serveInstalled(env project.Env) func(context.Context, *config.Config) (string, bool, error) {
	return func(ctx context.Context, cfg *config.Config) (string, bool, error) {
		s := serviceOf(cfg, env)
		st := s.Inspect(ctx)
		if st.CouldNotAsk {
			return st.File, false, couldNotAsk(s.Manager(), s.Label(), st.Err)
		}
		return st.File, st.Installed, nil
	}
}

// serveInstaller is obor init's last step: `obor serve install` for the project (service), already when its
// current definition is loaded, and the machine's obor.web job with it; on a host with no service manager it
// explains the manual steps instead.
func serveInstaller(env project.Env) func(context.Context, *config.Config) (string, string, error) {
	return func(ctx context.Context, cfg *config.Config) (string, string, error) {
		return serveInstallStep(ctx, serviceOf(cfg, env), webOf(cfg, env))
	}
}

// serveInstallStep is serveInstaller's step for the serve and web jobs it is given: skipped with the manual
// steps where there is no service manager, already when the serve job is current, else installed (and the web
// job with it, refreshed only here). A manager that could not be asked refuses before anything is installed.
func serveInstallStep(ctx context.Context, s service.Service, w service.Web) (string, string, error) {
	if !s.Supported() {
		return "skipped", "run `obor serve` yourself, and `obor web` yourself (no service manager on this platform)", nil
	}
	ctx, cancel := context.WithTimeout(ctx, service.Deadline)
	defer cancel()
	st := s.Inspect(ctx)
	if st.CouldNotAsk {
		return "done", "", couldNotAsk(s.Manager(), s.Label(), st.Err)
	}
	state, line := "done", ""
	if st.Current {
		state, line = "already", s.Label()+" installed and loaded ("+st.File+")"
	} else {
		l, err := s.Install(ctx)
		if err != nil {
			return state, l, err
		}
		line = l
	}
	if wl, err := installWeb(ctx, w); err != nil {
		return state, line, err
	} else if wl != "" {
		line += " with " + w.Label()
	}
	return state, line, nil
}

// launcherFor is how obor setup starts an agent (setup does not import launch): a launch.Launcher for the config it
// loaded; tune (nil: none) adjusts it.
func launcherFor(env project.Env, kit string, h port.PaneControl, w io.Writer, tune func(*launch.Launcher)) func(*config.Config) port.Launcher {
	return func(cfg *config.Config) port.Launcher {
		l := &launch.Launcher{Cfg: cfg, Env: env, Kit: kit, H: h, Out: w}
		if tune != nil {
			tune(l)
		}
		return l
	}
}
