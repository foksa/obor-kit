package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"obor/internal/app"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/selfexec"
	"obor/internal/service"
)

// serviceOf is the project's serve job: labelled by its config name (else its root's base, as serve names it),
// running the kit's serve through ~/.obor/bin/obor when it is executable (else the kit's bin/obor directly), with
// the caller's PATH and the terminal's variables.
func serviceOf(cfg *config.Config, env project.Env) service.Service {
	name := cfg.ProjectName()
	return service.Service{Name: name, Root: cfg.Root, Kit: project.KitRoot(env), Home: env.Get("HOME"),
		GOOS: runtime.GOOS, Path: env.Get("PATH"), FNMDir: env.Get("FNM_DIR"), XDG: env.Get("XDG_CONFIG_HOME"),
		Env: terminalEnv(cfg, env)}
}

// webOf is the machine's obor web job: one per user, labelled obor.web, running the kit's web through
// ~/.obor/bin/obor when it is executable (else the kit's bin/obor directly) from the user's home with the
// caller's PATH and the terminal's variables.
func webOf(cfg *config.Config, env project.Env) service.Web {
	return service.Web{Kit: project.KitRoot(env), Home: env.Get("HOME"), GOOS: runtime.GOOS,
		Path: env.Get("PATH"), FNMDir: env.Get("FNM_DIR"), XDG: env.Get("XDG_CONFIG_HOME"), Env: terminalEnv(cfg, env)}
}

// jobState is a service job this binary asks about: serve's Service and the machine's Web both report a State.
type jobState interface {
	Inspect(ctx context.Context) service.State
}

// launched is whether a's manager has its job loaded with pid: the process is that job's own run. A manager
// that could not be asked has not launched it (as far as this read can tell).
func launched(ctx context.Context, a jobState, pid int) bool {
	st := a.Inspect(ctx)
	return !st.CouldNotAsk && st.Loaded && st.PID == pid
}

// couldNotAsk is a caller mutation's refusal when the job's State says the manager could not be asked: the
// read proves nothing, so nothing is installed, stopped or uninstalled on it.
func couldNotAsk(manager, label string, err error) error {
	return fmt.Errorf("could not ask %s about %s: %w", manager, label, err)
}

// otherOwner is the refusal when st's installed definition names another root than root: the job is another
// project's, and no caller stops or overwrites it. "" owner (no definition, or an unread one its Err names)
// is the backend verbs' check to make.
func otherOwner(st service.State, root, name string) error {
	if st.Owner != "" && filepath.Clean(st.Owner) != filepath.Clean(root) {
		return fmt.Errorf("%s runs obor serve for %s, not %s: two projects named %q (rename one: config name)",
			st.File, st.Owner, root, name)
	}
	return nil
}

// installUnloadedWeb installs the machine's obor web job when its manager does not have it loaded (no
// definition, or one left unloaded), with Install's line. A loaded job is left alone whatever its definition
// holds (""): a serve start or a click on the obor app never replaces a page that runs on another
// environment's PATH and variables. A manager that could not be asked refuses the install.
func installUnloadedWeb(ctx context.Context, w service.Web) (string, error) {
	st := w.Inspect(ctx)
	switch {
	case st.CouldNotAsk:
		return "", couldNotAsk(w.Manager(), w.Label(), st.Err)
	case st.Loaded:
		return "", nil
	}
	return w.Install(ctx)
}

// webAtServeStart is installUnloadedWeb when serve runs under its manager (the manager's job holds pid). One
// line says what happened; a failure never ends serve.
func webAtServeStart(ctx context.Context, s service.Service, w service.Web, pid int, log io.Writer) {
	if !s.Supported() || !w.Supported() {
		return
	}
	if !launched(ctx, s, pid) {
		return
	}
	line, err := installUnloadedWeb(ctx, w)
	if err != nil {
		fmt.Fprintf(log, "obor serve: obor.web not installed (%v)\n", err)
		return
	}
	if line != "" {
		fmt.Fprintf(log, "obor serve: %s\n", line)
	}
}

// missingAppLine is the one line `obor serve install` prints when the obor app is not installed in s's home:
// the job definitions then carry no AssociatedBundleIdentifiers, so Login Items names no app. "" when the app
// is there or the host is no darwin (launchd's plists alone name an app).
func missingAppLine(s service.Service) string {
	if s.GOOS != "darwin" || service.AppInstalled(s.Home) {
		return ""
	}
	return fmt.Sprintf("warning: no obor.app at %s: the plists name no app in Login Items: run the installer (install.sh) again, then run obor serve install again",
		service.AppPath(s.Home))
}

// installWeb is the explicit install's web line — `obor serve install` and `obor init`: the machine's web job is
// installed or refreshed when it is missing or stale, with its line when it did; "" when it is current or the host has
// no service manager. Only an explicit install refreshes a loaded job (installUnloadedWeb leaves one alone); a
// manager that could not be asked refuses the refresh.
func installWeb(ctx context.Context, w service.Web) (string, error) {
	if !w.Supported() {
		return "", nil
	}
	st := w.Inspect(ctx)
	switch {
	case st.CouldNotAsk:
		return "", couldNotAsk(w.Manager(), w.Label(), st.Err)
	case st.Current:
		return "", nil
	}
	return w.Install(ctx)
}

// serveService is `obor serve install|uninstall|restart` for the project around cwd: its line, or FAIL. Install
// says so when a serve already runs in a pane (the manager's waits on the flock until that one is stopped).
func serveService(verb, cwd string, env project.Env) int {
	repo, err := project.Find(cwd)
	if err != nil || !configured(repo.Root) {
		errf("FAIL obor serve %s: %s is not in an obor project (no .obor/config.json): run it in the project", verb, cwd)
		return 1
	}
	cfg, err := config.Load(repo.Root)
	if err != nil {
		errf("FAIL obor serve %s: %v", verb, err)
		return 1
	}
	s := serviceOf(cfg, env)
	ctx, cancel := context.WithTimeout(context.Background(), service.Deadline)
	defer cancel()
	pane := 0
	if verb == "install" && s.Supported() {
		ask, stop := context.WithTimeout(ctx, 2*time.Second)
		_, err := wire.Ask(ask, wire.SocketPath(cfg.Root))
		stop()
		if pid := servePID(cfg.Root); err == nil && pid != 0 {
			if st := s.Inspect(ctx); !st.CouldNotAsk && st.PID != pid {
				pane = pid
			}
		}
	}
	var line string
	switch verb {
	case "install":
		line, err = s.Install(ctx)
	case "uninstall":
		line, err = s.Uninstall(ctx)
	default:
		line, err = s.Restart(ctx)
	}
	if err != nil {
		errf("FAIL obor serve %s: %v", verb, err)
		return 1
	}
	// The machine's page job: install brings it (and refreshes a stale definition), uninstall takes it with the
	// machine's last serve agent. A current agent is left alone, so a reinstall does not restart the page.
	web := webOf(cfg, env)
	webLine := ""
	switch verb {
	case "install":
		webLine, err = installWeb(ctx, web)
	case "uninstall":
		if web.Supported() {
			webLine, err = web.UninstallLast(ctx)
		}
	}
	if err != nil {
		errf("FAIL obor serve %s: obor.web: %v", verb, err)
		return 1
	}
	// The manager's restart returns when it has started the new serve; that one replays its log before it binds its
	// socket, so a caller that asks it at once finds no serve. Wait for its answer. A serve in a pane
	// is not waited for: install's managed one waits on the pane's flock, nothing new answers yet.
	ready := false
	if s.Supported() && pane == 0 && (verb == "install" || verb == "restart") {
		d := serveWait(env)
		if dl, ok := ctx.Deadline(); ok {
			d = min(d, time.Until(dl)) // service.Deadline is the whole verb's
		}
		if err := waitServe(ctx, cfg.Root, d); err != nil {
			errf("FAIL obor serve %s: %s restarted it but serve did not answer in %s (obor status; its log: %s)",
				verb, s.Manager(), d.Round(time.Millisecond), s.LogPath())
			return 1
		}
		ready = true
	}
	fmt.Fprintln(out, line)
	if webLine != "" {
		fmt.Fprintln(out, webLine)
	}
	if verb == "install" {
		if appLine := missingAppLine(s); appLine != "" {
			fmt.Fprintln(out, appLine)
		}
	}
	if ready {
		fmt.Fprintln(out, "serve ready")
	}
	if pane != 0 {
		fmt.Fprintf(out, "obor serve runs in a pane (pid %d): stop it there; %s's serve takes over once it is gone\n", pane, s.Manager())
	}
	return 0
}

// serveWaitDefault is how long install and restart wait for the new serve's answer: a big project's replay is long.
// It stays inside service.Deadline. OBOR_SERVE_READY_WAIT, in seconds (fractions allowed: 0.3), shortens it for tests.
const serveWaitDefault = 60 * time.Second

// The wait's timing: one ask's bound (a socket that accepts but never answers is tried again) and the pause between
// asks.
const (
	serveAsk  = 2 * time.Second
	servePoll = 250 * time.Millisecond
)

// serveWait is serveWaitDefault, or OBOR_SERVE_READY_WAIT seconds when that is set to a positive number.
func serveWait(env project.Env) time.Duration {
	if s := env.Get("OBOR_SERVE_READY_WAIT"); s != "" {
		if secs, err := strconv.ParseFloat(s, 64); err == nil && secs > 0 {
			return time.Duration(secs * float64(time.Second))
		}
	}
	return serveWaitDefault
}

// waitServe asks the app socket of root's project until serve answers, every servePoll, nil then. d (and ctx) end the
// wait; the last ask's error is the error.
func waitServe(ctx context.Context, root string, d time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	for {
		ask, stop := context.WithTimeout(ctx, serveAsk)
		_, err := wire.Ask(ask, wire.SocketPath(root))
		stop()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(servePoll):
		}
	}
}

// servePID is the pid serve wrote into root's serve.flock (0: none). Read it only while serve answers: the file
// outlives a serve that crashed, and taking the lock to test it would race a serve starting.
func servePID(root string) int {
	pid, _ := strconv.Atoi(project.NewLock(app.FlockFile(root)).Holder())
	return pid
}

// serveRestarter is serve's self-restart (app.Loop.Restart) on a new obor binary. It ends serve the way a
// signal does — end.stop cancels the daemon's context, running gates end their process groups, serve returns — and
// then: a managed serve exits 0 and its manager's keep-alive starts the job's program again — ~/.obor/bin/obor,
// which execs the kit's shim (`obor from <kit> serve`), which runs the kit binary (a definition written before
// that file existed starts the shim directly) — the pid survives these execs, so launched and this restarter
// still match the job; any other serve (in a pane, on a host with no service manager, the job not installed)
// execs the kit's shim itself, same pid, same pane (serve, after its end). Not the manager's restart of itself:
// that signal is not known to be a TERM (a SIGKILL would orphan a gate's process groups), while a graceful exit
// is the path the manager restarts anyway. A kit without its shim is an error, nothing ended: restart it by hand.
func serveRestarter(cfg *config.Config, env project.Env, end *serveEnd) func(context.Context) error {
	return func(ctx context.Context) error {
		if s := serviceOf(cfg, env); s.Supported() && launched(ctx, s, os.Getpid()) {
			end.stop()
			return nil
		}
		shim := selfexec.Shim(project.KitRoot(env))
		if fi, err := os.Stat(shim); err != nil || fi.Mode()&0o111 == 0 {
			return fmt.Errorf("no kit shim %s to exec: restart serve by hand", shim)
		}
		end.exec.Store(true)
		end.stop()
		return nil
	}
}
