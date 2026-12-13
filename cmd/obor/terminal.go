package main

// terminal.go: the one place this binary builds the terminal adapter. Every other caller asks for a port.Terminal;
// what differs by terminal besides the adapter is its descriptor (internal/terminal), so a new terminal is a
// descriptor there and a build here.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/hc"
	"obor/internal/herdr"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/rex"
	"obor/internal/service"
	"obor/internal/setup"
	terminals "obor/internal/terminal"
)

// terminalKind is one terminal kind: its data (terminals.Descriptor: PaneVar the variable its terminal sets in every
// pane, Manual the manual its CLI ships for what obor does not wrap (obor whoami's terminal: line), Env the variables a
// caller's serve needs to reach it, Group what it calls a pane's group) and how this binary builds it: Build, its
// adapter for env, a function of the project's agent kinds (config.Config.Kinds), which the adapter calls at each
// use, and the caller's desktop notifier (nil off Linux: serve's, on a command its own process's); and Serve, what
// serve asks of the adapter before its first subscribe (nil: nothing). The adapter's Control is
// built by port.ControlAt with the kinds' dialog rule (dialogSeen), so every prompt on every kind passes obor's
// blocked-pane rule, an agent its terminal reads idle or done at its dialog reads blocked, and Named answers.
type terminalKind struct {
	terminals.Descriptor
	Build func(env project.Env, kinds func() agents.Kinds, desk *osnotify.DBusNotifier) port.Terminal
	Serve func(t port.Terminal) port.Terminal
}

// terminalRows are each terminal's build, by its name (terminals.All), and serve's hook where it has one.
var terminalRows = []terminalKind{{
	Descriptor: terminals.Herdr,
	Build: func(env project.Env, kinds func() agents.Kinds, desk *osnotify.DBusNotifier) port.Terminal {
		s := &herdr.Socket{Path: herdr.SocketPath(env)}
		p := herdr.Panes{S: s}
		return port.Terminal{Panes: p, Control: port.ControlAt(s, dialogSeen(kinds)), Setup: &herdr.Setup{Socket: s, Env: env},
			Note: port.NoteOf(p), Notify: notifyFor(terminals.Herdr.Name, p, desk), Stream: s, Size: s}
	},
}, {
	Descriptor: terminals.HC,
	Build: func(env project.Env, kinds func() agents.Kinds, desk *osnotify.DBusNotifier) port.Terminal {
		cl := hc.New(env)
		cl.Kinds = kinds
		p := hc.Panes{C: cl}
		return port.Terminal{Panes: p, Control: port.ControlAt(cl, dialogSeen(kinds)), Setup: cl, Check: cl.Check,
			Note: port.NoteOf(p), Notify: notifyFor(terminals.HC.Name, p, desk), Stream: cl, Size: cl}
	},
	// serve's copy holds the core: each subscribe first starts a core that is down from serve's own environment
	// scrubbed, and refuses a core whose environment holds another terminal's identity (hc.Core).
	Serve: func(t port.Terminal) port.Terminal {
		p := t.Panes.(hc.Panes)
		p.Core = &hc.Core{Environ: os.Environ()}
		t.Panes = p
		return t
	},
}, {
	Descriptor: terminals.Rex,
	Build: func(_ project.Env, kinds func() agents.Kinds, desk *osnotify.DBusNotifier) port.Terminal {
		cl := &rex.Client{Kinds: kinds}
		p := rex.Panes{C: cl}
		return port.Terminal{Panes: p, Control: port.ControlAt(cl, dialogSeen(kinds)), Setup: cl, Check: cl.Check,
			Note: p.Note, Notify: notifyFor(terminals.Rex.Name, p, desk), Stream: cl, Size: cl}
	},
}}

// notifyBackend is one way a note reaches the owner: its name, as the serve log names it, and how it shows one.
// skipDenied marks the backend a denied desktop answer ends the chain before (osascript, which would show the
// note under Script Editor instead of the obor the owner turned off).
type notifyBackend struct {
	name       string
	show       func(ctx context.Context, n osnotify.Note) error
	skipDenied bool
}

// desktopBackends are the platform's desktop notification backends, first in every terminal's chain: on Linux
// the D-Bus backend over desk (its session-bus connection lives as long as its owner does), on macOS the obor
// app backend over app; an unavailable answer is the chain's NotShown, so the terminal's own toast is next, and
// a denied app answer passes through as an osnotify.DeniedError, which runNotifyChain ends around osascript.
// Off its platform, or with no notifier for it, none.
func desktopBackends(goos string, desk *osnotify.DBusNotifier, app *osnotify.AppNotifier) []notifyBackend {
	switch goos {
	case "linux":
		if desk == nil {
			return nil
		}
		return []notifyBackend{{name: "dbus", show: func(ctx context.Context, n osnotify.Note) error {
			if err := desk.Show(ctx, n); err != nil {
				var un *osnotify.UnavailableError
				if errors.As(err, &un) {
					return &port.NotShown{Reason: err.Error()}
				}
				return err
			}
			return nil
		}}}
	case "darwin":
		if app == nil {
			return nil
		}
		return []notifyBackend{{name: "app", show: func(ctx context.Context, n osnotify.Note) error {
			if err := app.Show(ctx, n); err != nil {
				var un *osnotify.UnavailableError
				if errors.As(err, &un) {
					return &port.NotShown{Reason: err.Error()}
				}
				return err
			}
			return nil
		}}}
	}
	return nil
}

// newDesktopNotifier is this platform's desktop notifier (nil off Linux): its
// lazy bus connection is dialled at its first post. clickable is a long-lived
// owner's (serve's), whose connection lives to hear a click: its notes offer
// the Open action. A short-lived command's notes are text only: its click
// listener ends with it (the scheduled-failure handoff is deferred:
// docs/plan/platform.md).
func newDesktopNotifier(clickable bool) *osnotify.DBusNotifier {
	if runtime.GOOS != "linux" {
		return nil
	}
	if !clickable {
		return osnotify.NewDBusNotifier(nil)
	}
	return osnotify.NewDBusNotifier(openNotificationTarget)
}

// newAppNotifier is macOS's desktop notifier (nil off macOS, or with no home to find the installed app under):
// the installed app at service.AppPath(home), its spool under home.
func newAppNotifier() *osnotify.AppNotifier {
	if runtime.GOOS != "darwin" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return &osnotify.AppNotifier{Home: home, App: service.AppPath(home), GOOS: runtime.GOOS}
}

// closeDesktopNotifier closes desk (nil: nothing).
func closeDesktopNotifier(desk *osnotify.DBusNotifier) {
	if desk != nil {
		_ = desk.Close()
	}
}

// notifyFor is the notification chain of this platform for a terminal whose panes are p: notifyChain over the
// platform's desktop backends over desk and its osascript.
func notifyFor(name string, p port.Panes, desk *osnotify.DBusNotifier) func(ctx context.Context, n osnotify.Note) (string, error) {
	return notifyChain(name, p, desktopBackends(runtime.GOOS, desk, newAppNotifier()),
		(osnotify.Notifier{GOOS: runtime.GOOS}).Show)
}

// notifyChain is the one notification chain for every terminal: the desktop backends (desktop) first, then the
// terminal's own toast (port.Toast over p; a terminal with none of its own answers NotShown there), then
// osascript (script) where the terminal has none of its own. A terminal with its own toast gets no osascript
// backend: its toast's answer is final. A desktop backend's denied answer still passes to the terminal's own
// toast, but osascript is then skipped. The returned function names the backend that showed the note.
func notifyChain(name string, p port.Panes, desktop []notifyBackend,
	script func(ctx context.Context, n osnotify.Note) error) func(ctx context.Context, n osnotify.Note) (string, error) {
	own, hasOwn := port.Toast(name, p)
	backends := make([]notifyBackend, 0, len(desktop)+2)
	backends = append(backends, desktop...)
	backends = append(backends, notifyBackend{name: name, show: own})
	if !hasOwn {
		backends = append(backends, notifyBackend{name: "osascript", skipDenied: true, show: func(ctx context.Context, n osnotify.Note) error {
			if err := script(ctx, n); err != nil {
				var ns *port.NotShown
				if errors.As(err, &ns) {
					return err
				}
				return &port.NotShown{Reason: err.Error()}
			}
			return nil
		}})
	}
	return func(ctx context.Context, n osnotify.Note) (string, error) {
		return runNotifyChain(backends, ctx, n)
	}
}

// runNotifyChain posts n through backends in order: the first backend that shows it wins and is named; a backend
// that answers NotShown showed nothing definitely and passes the note on; any other error ends the chain (a
// submission may have landed, so no second backend posts it) and is the answer, through its backend. A denied
// answer is the exception: it passes on like a NotShown, but a skipDenied backend after it is not asked, and
// when nothing shows the denied answer (not a later NotShown) is the chain's. None showing otherwise: the last
// NotShown is the answer, through the backend that gave it.
func runNotifyChain(backends []notifyBackend, ctx context.Context, n osnotify.Note) (string, error) {
	var last, denied *port.NotShown
	lastName, deniedName := "", ""
	for _, b := range backends {
		if denied != nil && b.skipDenied {
			continue
		}
		err := b.show(ctx, n)
		var ns *port.NotShown
		var dn *osnotify.DeniedError
		switch {
		case err == nil:
			return b.name, nil
		case errors.As(err, &dn):
			denied, deniedName = &port.NotShown{Reason: dn.Reason}, b.name
		case errors.As(err, &ns):
			last, lastName = ns, b.name
		default:
			return b.name, err
		}
	}
	if denied != nil {
		return deniedName, denied
	}
	if last != nil {
		return lastName, last
	}
	return "", &port.NotShown{Reason: "no notification backend"}
}

// dialogSeen is the dialog rule of kinds (read at each use) as the port's screen correction reads it (port.AtDialog):
// the named kind's own rule on the screen (agents.DialogShown).
func dialogSeen(kinds func() agents.Kinds) port.DialogSeen {
	return func(kind, screen string) bool { return agents.DialogShown(kinds(), kind, screen) }
}

// kindOf is the row of cfg's terminal kind (nil cfg: the default's); ok is false for a kind obor does not know.
func kindOf(cfg *config.Config) (terminalKind, bool) {
	name := cfg.TerminalKind()
	for _, k := range terminalRows {
		if k.Name == name {
			return k, true
		}
	}
	return terminalKind{}, false
}

// unknownTerminal is the error a kind obor has no adapter for gets: the kinds it knows.
func unknownTerminal(cfg *config.Config) error {
	return fmt.Errorf("terminal.kind %q: obor knows %s", cfg.TerminalKind(), strings.Join(terminals.Names(), ", "))
}

// terminal is the project's terminal: one value for its panes and events, launch's pane operations with the wakes
// serve types, and setup's placements. cfg names the kind (config.TerminalKind; nil: the default terminal), env finds its
// socket. A kind obor does not know is an error naming the ones it does. Its desktop notifier is its own over a
// bus dialled at the first post and left to the process's end: a command's life is short, so its notes offer no
// click.
func terminal(cfg *config.Config, env project.Env) (port.Terminal, error) {
	kinds := cfg.Kinds() // a command's terminal lives as long as the command: the kinds of the config it ran with
	return terminalOn(cfg, env, func() agents.Kinds { return kinds }, newDesktopNotifier(false))
}

// terminalOn is terminal with kinds as the adapter's kinds (serve's, which follow its last pass's config
// (kindCache)) over desk, serve's own desktop notifier: serve owns it, closes it at its end and before its
// binary follow's exec.
func terminalOn(cfg *config.Config, env project.Env, kinds func() agents.Kinds, desk *osnotify.DBusNotifier) (port.Terminal, error) {
	k, ok := kindOf(cfg)
	if !ok {
		return port.Terminal{}, unknownTerminal(cfg)
	}
	return k.Build(env, kinds, desk), nil
}

// serveTerminal is t as serve watches it: the row's Serve hook where it has one (hc's core hold), else t.
func serveTerminal(cfg *config.Config, t port.Terminal) port.Terminal {
	k, ok := kindOf(cfg)
	if !ok || k.Serve == nil {
		return t
	}
	return k.Serve(t)
}

// terminalEnv is the terminal's environment for a managed serve: the adapter's own variables, read from the
// caller's env (the job definition carries the ones set). A kind obor does not know has none.
func terminalEnv(cfg *config.Config, env project.Env) []service.EnvVar {
	k, _ := kindOf(cfg)
	var out []service.EnvVar
	for _, name := range k.Env {
		if v := env.Get(name); v != "" {
			out = append(out, service.EnvVar{Name: name, Value: v})
		}
	}
	return out
}

// adopter is serve's adoption of the project's hidden terminals over term: nil when its setup has no such capability
// (herdr). The project's config is read at each call, so a merged change counts.
func adopter(term port.Terminal, root string) func(ctx context.Context) (int, error) {
	ad, ok := term.Setup.(port.Adopter)
	if !ok {
		return nil
	}
	return func(ctx context.Context) (int, error) {
		cfg, err := config.Load(root)
		if err != nil {
			return 0, err
		}
		return ad.Adopt(ctx, setup.PlaceProjectOf(cfg, root))
	}
}

// terminalProbes are what detectTerminal asks of the machine: whether herdr answers, and whether hc's core does
// (answers) with the identity names of other terminals its environment holds (leaked: a core started from a pane).
// Both only dial; nothing starts a core.
type terminalProbes struct {
	herdr func(ctx context.Context) bool
	hc    func(ctx context.Context) (answers bool, leaked []string)
}

// realProbes are the probes over the terminals terminal builds for env.
func realProbes(env project.Env) terminalProbes {
	return terminalProbes{
		herdr: func(ctx context.Context) bool {
			t, err := terminal(nil, env)
			if err != nil {
				return false
			}
			_, err = t.Setup.Agents(ctx)
			return err == nil
		},
		hc: func(ctx context.Context) (bool, []string) {
			coreEnv, err := hc.New(env).CoreEnv(ctx)
			return !port.NotRunning(err), hc.Leaked(coreEnv)
		},
	}
}

// detectTerminal is the terminal a new project gets (obor init; the caller decides it once, before any write, only
// when the project has no config): flag (--terminal) when set; else the one the caller sits in (callerTerminal:
// REX_BLOCK: rex, HC_TERMINAL_ID: hc, HERDR_PANE_ID: herdr); HC_TERMINAL_ID with REX_BLOCK: rex, unless hc's core holds
// REX_BLOCK (an hc terminal made by a core started from a Rex block: a FAIL); hc's and herdr's both set: herdr, unless
// hc's core holds a pane's identity (a FAIL); none set: the one of herdr and hc that answers, herdr when both do (line
// says how to get hc), neither answering is a FAIL. Rex is never probed: a rex call from outside a block reaches the
// default server.
func detectTerminal(ctx context.Context, env project.Env, flag string, p terminalProbes) (kind, line string, err error) {
	if flag != "" {
		return flag, "", nil
	}
	// An hc terminal inherits its core's environment: a core started from a Rex block gave it that block's REX_BLOCK,
	// which callerTerminal would take for Rex. The block itself, whose own REX_BLOCK Rex set, has a clean core: only the
	// core's names decide that the caller sits in an hc terminal.
	if env.Get(terminals.HC.PaneVar) != "" && env.Get(terminals.Rex.PaneVar) != "" {
		if _, leaked := p.hc(ctx); slices.Contains(leaked, terminals.Rex.PaneVar) {
			return "", "", project.Failf("terminal: %s and %s are both set: %s (its environment holds %s)",
				terminals.HC.PaneVar, terminals.Rex.PaneVar, hc.LeakLine, strings.Join(leaked, ", "))
		}
	}
	if k := callerTerminal(env); k != "" {
		return k, "", nil
	}
	if env.Get(terminals.HC.PaneVar) != "" { // both set: HC_TERMINAL_ID was inherited by herdr's server unless the core
		// was started from a herdr pane
		if _, leaked := p.hc(ctx); len(leaked) > 0 {
			return "", "", project.Failf("terminal: %s and %s are both set: %s (its environment holds %s)",
				terminals.HC.PaneVar, terminals.Herdr.PaneVar, hc.LeakLine, strings.Join(leaked, ", "))
		}
		return terminals.Default.Name, "", nil
	}
	herdrUp := p.herdr(ctx)
	hcUp, _ := p.hc(ctx)
	switch {
	case herdrUp && hcUp:
		return terminals.Default.Name, "terminal herdr (herdr and hc both run; for hc: obor init --terminal hc, " +
			"or run it in a herdr-app terminal)", nil
	case herdrUp:
		return terminals.Default.Name, "", nil
	case hcUp:
		return terminals.HC.Name, "", nil
	}
	return "", "", project.Fail("no terminal runs: start herdr or open herdr-app, then obor init again")
}

// initTerminalKind is the terminal obor init runs on, with init's arguments carrying it as --terminal (the --terminal
// given, if any, replaced): for a project with a .obor/config.json at root (cfg: its load, nil when it does not load)
// the --terminal given, else the caller's (callerTerminal), else the kind serve runs (cfg.TerminalKind), a kind
// other than serve's being a switch init makes first (kindSwitch); with no config, detectTerminal decides, before
// anything is written.
func initTerminalKind(ctx context.Context, env project.Env, root string, cfg *config.Config, args []string,
	p terminalProbes) (kind, line string, rest []string, err error) {
	flag := ""
	for i := 0; i < len(args); i++ {
		if args[i] != "--terminal" {
			rest = append(rest, args[i])
			continue
		}
		if i+1 == len(args) || !slices.Contains(terminals.Names(), args[i+1]) {
			return "", "", nil, project.Fail(setup.InitUsage)
		}
		flag = args[i+1]
		i++
	}
	if root != "" {
		if _, serr := os.Stat(filepath.Join(root, ".obor", "config.json")); serr == nil {
			kind = cmp.Or(flag, callerTerminal(env), cfg.TerminalKind())
			return kind, "", append(rest, "--terminal", kind), nil
		}
	}
	if kind, line, err = detectTerminal(ctx, env, flag, p); err != nil {
		return "", "", nil, err
	}
	return kind, line, append(rest, "--terminal", kind), nil
}

// callerTerminal is the terminal the caller's pane belongs to by its environment: the pane variable of a terminal
// whose panes inherit its server's whole environment (terminals.Descriptor.Inherits: Rex, docs/research/rex-probes.md
// R4) decides whatever else is set; else the one kind whose variable is set ("": none, or more than one).
func callerTerminal(env project.Env) string {
	for _, d := range terminals.All {
		if d.Inherits && env.Get(d.PaneVar) != "" {
			return d.Name
		}
	}
	in := ""
	for _, d := range terminals.All {
		if env.Get(d.PaneVar) == "" {
			continue
		}
		if in != "" {
			return ""
		}
		in = d.Name
	}
	return in
}
