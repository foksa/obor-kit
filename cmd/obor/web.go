package main

// obor web: a page for every obor project on the machine, in its own process (never inside serve: serve is the
// one writer, and a handler there would share its restarts). It listens on localhost, or on the Mac's Tailscale address
// (owner 12-07, to test: the phone over the tailnet, no SSH tunnel; no login, so every tailnet device has full
// control; a LAN address stays refused), answers under this Mac's Tailscale DNS name (read at start and retried until
// Tailscale answers, so `tailscale serve --bg 6267` can put Tailscale's HTTPS in front), serves the read model's JSON
// (view.Build as obor status --json builds it) and one embedded HTML page. No auth; its two verbs, the Setup page's
// edits, are requests to the project's serve, taken only from the page's own origin.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/launch"
	"obor/internal/osnotify"
	"obor/internal/project"
	terminals "obor/internal/terminal"
	"obor/internal/web"
)

// webCmd is `obor web [--listen 127.0.0.1:<port> | <tailscale-ip>:<port>]`: says where it listens, then serves until
// Ctrl-C. A --listen that is neither loopback nor the Mac's Tailscale address (web.ListenAddr: a LAN address, every
// interface) is refused before anything starts. `obor web open` is webOpenCmd.
func webCmd(args []string) int {
	if len(args) > 0 && args[0] == "open" {
		return webOpenCmd(args[1:])
	}
	listen := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--listen":
			if i+1 >= len(args) {
				errf("%s", help.Usage("web"))
				return 2
			}
			i, listen = i+1, args[i+1]
		case strings.HasPrefix(a, "--listen="):
			listen = strings.TrimPrefix(a, "--listen=")
		default:
			errf("%s", help.Usage("web"))
			return 2
		}
	}
	addr, err := web.ListenAddr(listen)
	if err != nil {
		errf("obor web: %v", err)
		return 2
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// One line and a non-zero exit: the manager's throttle starts the job again once the port is free; the
		// port is not hunted.
		errf("obor web: %v%s", err, heldBy(project.OSEnv, addr))
		return 1
	}
	desk := newDesktopNotifier(false)
	defer closeDesktopNotifier(desk)
	ws := &web.Server{Events: statusEvents, Process: webProcess(project.OSEnv), Term: webTerm(project.OSEnv),
		Env: project.OSEnv, Desktop: webDesktop(desk, newAppNotifier()), Listen: ln.Addr().String()}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !tailscaleAtStart(ctx, ws, tailscaleName, flushWriter{}) {
		go tailscaleRetry(ctx, ws, tailscaleName, flushWriter{})
	}
	srv := &http.Server{Handler: ws.Handler(), ReadHeaderTimeout: 5 * time.Second}
	fmt.Fprintln(out, webBanner(ln.Addr().String()))
	out.Flush() // said before the first request, not when the process ends
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	var followed atomic.Bool
	if next := binaryWatch(project.OSEnv); next != nil {
		changed := func() bool { _, ok := next(); return ok }
		go watchBinary(ctx, changed, func() { followed.Store(true); _ = srv.Close() })
	}
	err = srv.Serve(ln)
	// the panes a Fit holds get their size back before this process ends (a crash leaves them at the held size), and
	// the projects' records of this obor web (obor fit off finds it by them) go
	if ferr := ws.ReleaseFits(); ferr != nil {
		errf("obor web: %v", ferr)
	}
	if ferr := ws.Forget(); ferr != nil {
		errf("obor web: %v", ferr)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		errf("obor web: %v", err)
		return 1
	}
	if !followed.Load() {
		return 0
	}
	// A web its manager runs leaves the new build to that manager, as serve does there: the job holds this pid, and
	// its keep-alive starts the kit's shim once this process has exited 0.
	if w := webOf(nil, project.OSEnv); launched(context.Background(), w, os.Getpid()) {
		fmt.Fprintf(out, "obor web: a new obor binary: exiting for %s to start it\n", w.Manager())
		out.Flush()
		return 0
	}
	// Any other web: the same address again, so the owner's URL stays (an unset port would change); the
	// page's streams reconnect.
	if err := selfExec(project.KitRoot(project.OSEnv), []string{"web", "--listen", ln.Addr().String()}); err != nil {
		errf("obor web: following the new obor binary: %v", err)
		return 1
	}
	return 0 // only a test's selfExec returns nil
}

// webBanner is obor web's startup line for the address it listens on: a Tailscale address says that every tailnet
// device has full control (there is no login).
func webBanner(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil && web.Tailnet(host) {
		return fmt.Sprintf("obor web: http://%s/ (Tailscale; no login: every tailnet device has full control)", addr)
	}
	return fmt.Sprintf("obor web: http://%s/ (localhost; Ctrl-C ends it)", addr)
}

// webProcess is obor web's process info of a project's panes: its own terminal's (webTerminal). A project whose
// terminal obor cannot build reads none, as obor status shows none.
func webProcess(env project.Env) func(root string) func(context.Context, string) (port.ProcessInfo, error) {
	return func(root string) func(context.Context, string) (port.ProcessInfo, error) {
		t, err := webTerminal(env, root)
		if err != nil {
			return nil
		}
		return t.Control.ProcessInfo
	}
}

// webTerminal is the terminal of the project at root (config.TerminalKind), its config read at each call so a changed
// terminal counts.
func webTerminal(env project.Env, root string) (port.Terminal, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return port.Terminal{}, err
	}
	return terminal(cfg, env)
}

// webTerm is obor web's terminal view of an agent: its pane's raw stream (launch.Attach over the terminal's Stream), the
// terminal's control to type into it, its Fit (the terminal's Size, its descriptor's line, and the stream opened again
// at a held size where it draws at a size of its own) and its scroll of the pane, with where the pane's view is, where
// the terminal has them, through the project's terminal as its config names it now.
func webTerm(env project.Env) func(ctx context.Context, root, agent string) (web.TermPane, error) {
	return func(ctx context.Context, root, agent string) (web.TermPane, error) {
		cfg, err := config.Load(root)
		if err != nil {
			return web.TermPane{}, err
		}
		t, err := terminal(cfg, env)
		if err != nil {
			return web.TermPane{}, err
		}
		if t.Stream == nil {
			return web.TermPane{}, fmt.Errorf("terminal %s has no stream of a pane", cfg.TerminalKind())
		}
		l := &launch.Launcher{Cfg: cfg, H: t.Control, Out: io.Discard}
		pane, st, err := l.Attach(ctx, agent, t.Stream)
		if err != nil {
			return web.TermPane{}, err
		}
		tp := web.TermPane{Pane: pane, Stream: st, Control: t.Control, Size: t.Size}
		if d, ok := terminals.Of(cfg.TerminalKind()); ok {
			tp.Fit = d.Fit
		}
		if ss, ok := t.Stream.(port.SizedStreamer); ok {
			tp.AttachAt = func(ctx context.Context, cols, rows int) (*port.PaneStream, error) {
				return ss.AttachAt(ctx, pane, cols, rows)
			}
		}
		// the adapter whose stream it is scrolls the pane: a scroll of its own scrollback is viewing, and so is the
		// wheel it hands a program that takes the mouse; PageUp/PageDown are input (rule, the page's answer)
		if sc, ok := t.Stream.(port.PaneScroller); ok {
			tp.Scroll = func(ctx context.Context, lines int, rule port.ScrollRule) (int, error) {
				return sc.Scroll(ctx, pane, lines, rule)
			}
		}
		// and hands the pane's program the mouse, where it asked for it, as the wheel goes
		if m, ok := t.Stream.(port.PaneMouser); ok {
			tp.Mouse = func(ctx context.Context, evs []port.MouseEvent) (port.MouseMode, error) {
				return m.Mouse(ctx, pane, evs)
			}
		}
		if w, ok := t.Stream.(port.ScrollWatcher); ok {
			tp.WatchScroll = func(ctx context.Context) (<-chan int, error) { return w.WatchScroll(ctx, pane) }
		}
		return tp, nil
	}
}

// webDesktop is obor web's desktop backend for the Settings page's test note: the platform's
// desktop backends (desktopBackends over desk, obor web's own non-clicking D-Bus notifier whose lazy
// connection lives to this process's end, and its obor app notifier) with no terminal behind them,
// so a test note proves this machine's desktop backend only. Info waits passively: on macOS the
// app's capability and last reported authorization (internal/web reads its age), on Linux D-Bus's
// name only (its capability is known only when a note posts).
func webDesktop(desk *osnotify.DBusNotifier, app *osnotify.AppNotifier) web.DesktopNotifier {
	return desktopBackend{backends: desktopBackends(runtime.GOOS, desk, app), app: app}
}

// desktopBackend is webDesktop's DesktopNotifier over the platform's desktop backends.
type desktopBackend struct {
	backends []notifyBackend
	app      *osnotify.AppNotifier
}

// Show submits n through the desktop backends and names the one that took it (runNotifyChain's
// answer: a backend that showed nothing definite passes the note on, none showing is the last
// backend's NotShown).
func (d desktopBackend) Show(ctx context.Context, n osnotify.Note) (string, error) {
	return runNotifyChain(d.backends, ctx, n)
}

// Info is the passive desktop state GET /api/settings reports.
func (d desktopBackend) Info() web.NotifyInfo {
	switch runtime.GOOS {
	case "darwin":
		info := web.NotifyInfo{Backend: "app"}
		if d.app != nil {
			capable := d.app.Capable()
			info.Capable = &capable
			if auth, updated, ok := d.app.Authorization(); ok {
				info.Authorization, info.AuthorizationUpdated = auth, updated
			}
		}
		return info
	case "linux":
		return web.NotifyInfo{Backend: "dbus"}
	}
	return web.NotifyInfo{}
}

// webFollowEvery is how often obor web asks whether a new obor binary is there; a test shortens it.
var webFollowEvery = 30 * time.Second

// tailscaleEvery and tailscaleMax are how obor web waits to read its Tailscale name again after a failed read at
// start: the first wait, and the cap each further wait doubles to. A test shortens them.
var (
	tailscaleEvery = 15 * time.Second
	tailscaleMax   = 5 * time.Minute
)

// tailscaleAtStart reads this Mac's Tailscale DNS name once (web.TailscaleName writes no config) and says it, or why
// there is none; false means webCmd retries in the background.
func tailscaleAtStart(ctx context.Context, ws *web.Server, lookup func(context.Context) (string, error), w io.Writer) bool {
	name, err := lookup(ctx)
	if err != nil {
		errf("obor web: no Tailscale name: %v", err)
		return false
	}
	setTailscale(ws, name, w)
	return true
}

// tailscaleRetry reads this Mac's Tailscale DNS name until Tailscale answers, after a failed read at start: first
// after tailscaleEvery, doubling to tailscaleMax, until ctx ends. The success line is said once, by the read that
// answers; a failed retry says nothing.
func tailscaleRetry(ctx context.Context, ws *web.Server, lookup func(context.Context) (string, error), w io.Writer) {
	for wait := tailscaleEvery; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if name, err := lookup(ctx); err == nil {
			setTailscale(ws, name, w)
			return
		}
		if wait *= 2; wait > tailscaleMax {
			wait = tailscaleMax
		}
	}
}

// setTailscale sets the name obor web answers under and says its one line.
func setTailscale(ws *web.Server, name string, w io.Writer) {
	ws.SetTailscale(name)
	fmt.Fprintf(w, "obor web: https://%s/ (Tailscale serve; the certificate is Tailscale's)\n", name)
}

// tailscaleName is this Mac's Tailscale DNS name, read at the start and retried until Tailscale answers
// (web.TailscaleName writes no config): a test stubs it, so no test runs the tailscale CLI.
var tailscaleName = web.TailscaleName

// heldBy is a refused bind's hint at the port's holder, when it is known: on the default listen, the machine's
// obor.web job when its manager runs it as another process. "" when the holder cannot be told — the manager
// could not be asked included.
func heldBy(env project.Env, addr string) string {
	if addr != web.DefaultListen {
		return ""
	}
	w := webOf(nil, env)
	if !w.Supported() {
		return ""
	}
	st := w.Inspect(context.Background())
	if st.CouldNotAsk || !st.Loaded || st.PID == 0 || st.PID == os.Getpid() {
		return ""
	}
	return fmt.Sprintf(" (obor.web runs as pid %d)", st.PID)
}

// watchBinary calls follow once changed says a new obor binary is there, asking every webFollowEvery until ctx ends.
func watchBinary(ctx context.Context, changed func() bool, follow func()) {
	t := time.NewTicker(webFollowEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if changed() {
				follow()
				return
			}
		}
	}
}
