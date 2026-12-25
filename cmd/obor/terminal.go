package main

// terminal.go: the one place this binary builds the terminal adapter. Every other caller asks for a port.Terminal;
// what differs by terminal besides the adapter is its descriptor (internal/terminal), so a new terminal is a
// descriptor there and a build here.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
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
// use; and Serve, what serve asks of the adapter before its first subscribe (nil: nothing). The adapter's Control is
// built by port.ControlAt with the kinds' dialog rule (dialogSeen), so every prompt on every kind passes obor's
// blocked-pane rule, an agent its terminal reads idle or done at its dialog reads blocked, and Named answers.
type terminalKind struct {
	terminals.Descriptor
	Build func(root string, env project.Env, kinds func() agents.Kinds) port.Terminal
	Serve func(t port.Terminal) port.Terminal
	// Click, when set, is Build for a notification click's step: a terminal that starts no server of its own for it
	// (nil: Build's does none).
	Click func(root string, env project.Env, kinds func() agents.Kinds) port.Terminal
	// Record, when set, records the host app of a start at root in env, beside the terminal kind.
	Record func(root string, env project.Env) error
}

// terminalRows are each terminal's build, by its name (terminals.All), and serve's hook where it has one.
var terminalRows = []terminalKind{{
	Descriptor: terminals.Herdr,
	Build: func(root string, env project.Env, kinds func() agents.Kinds) port.Terminal {
		s := &herdr.Socket{Path: herdr.SocketPath(env), Root: root}
		p := herdr.Panes{S: s}
		return port.Terminal{Panes: p, Control: port.ControlAt(s, dialogSeen(kinds), inputRule(kinds)), Setup: &herdr.Setup{Socket: s, Env: env},
			Note: port.NoteOf(p), Stream: s, Size: s}
	},
	// serve's copy starts a server when none runs (herdr.Server). macOS only: systemd ends every process of serve's unit
	// with it, whatever its process group, so a server started there would not outlive serve.
	Serve: func(t port.Terminal) port.Terminal {
		if runtime.GOOS != "darwin" {
			return t
		}
		p := t.Panes.(herdr.Panes)
		p.Server = &herdr.Server{Environ: os.Environ()}
		t.Panes = p
		return t
	},
	Record: herdr.RecordApp,
}, {
	Descriptor: terminals.HC,
	Build: func(_ string, env project.Env, kinds func() agents.Kinds) port.Terminal {
		cl := hc.New(env)
		cl.Kinds = kinds
		p := hc.Panes{C: cl}
		return port.Terminal{Panes: p, Control: port.ControlAt(cl, dialogSeen(kinds), inputRule(kinds)), Setup: cl, Check: cl.Check,
			Note: port.NoteOf(p), Stream: cl, Size: cl}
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
	Build:      rexBuild(false),
	Click:      rexBuild(true),
}}

// rexBuild is Rex's terminal build; noAutostart passes --autostart=false on every call of its client (rex.Client.NoAutostart):
// a call to a server that does not run fails instead of starting one. The client's environment is obor's with
// env's PATH and Rex's connection variables (rexEnv; projectEnv's serve definition when a root read has one): rex
// is the terminal CLI on PATH and reaches the caller's server.
func rexBuild(noAutostart bool) func(string, project.Env, func() agents.Kinds) port.Terminal {
	return func(_ string, env project.Env, kinds func() agents.Kinds) port.Terminal {
		cl := &rex.Client{Kinds: kinds, NoAutostart: noAutostart, Env: rexEnv(env)}
		p := rex.Panes{C: cl}
		return port.Terminal{Panes: p, Control: port.ControlAt(cl, dialogSeen(kinds), inputRule(kinds)), Setup: cl, Check: cl.Check,
			Note: p.Note, Stream: cl, Size: cl}
	}
}

// rexEnv is the rex CLI's environment: obor's own with PATH and the connection variables of Rex's terminal entry
// (terminals.Rex.Env: its server registry, XDG_RUNTIME_DIR), each from env when it names one, env's value winning
// over obor's own (nil env, or a name env does not set: obor's own). rex.Client runs the CLI with this whole list,
// so the PATH it finds rex on and the server it reaches are the caller's.
func rexEnv(env project.Env) []string {
	out := os.Environ()
	if env == nil {
		return out
	}
	for _, name := range append([]string{"PATH"}, terminals.Rex.Env...) {
		value := env.Get(name)
		if value == "" {
			continue
		}
		i := slices.IndexFunc(out, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
		if i >= 0 {
			out[i] = name + "=" + value
		} else {
			out = append(out, name+"="+value)
		}
	}
	return out
}

// notifyBackend is one way a note reaches the owner: its name, as the serve log names it, and how it shows one.
// skipDenied marks the backend a denied desktop answer ends the chain before (osascript, which would show the
// note under Script Editor instead of the obor the owner turned off).
type notifyBackend struct {
	name       string
	show       func(ctx context.Context, n osnotify.Note) error
	skipDenied bool
}

// desktopOf is the platform's desktop backend (osnotify.DesktopFor) for the home in env, the one this process's
// owner of the chain builds once and closes: serve's clicks open their target (open); a short-lived command's
// and obor web's notes offer no click (open nil), as their click listener would end with them.
func desktopOf(env project.Env, open func(ctx context.Context, t osnotify.Target) error) osnotify.Desktop {
	home, app := env.Get("HOME"), ""
	if home != "" {
		app = service.AppPath(home)
	}
	return osnotify.DesktopFor(runtime.GOOS, home, app, open)
}

// notifyChain is the one notification chain, built once per owner (serve, the detached restart) for the terminal
// named term whose panes are p. It holds only what exists: desk's backend when the platform has one, the
// terminal's own toast when the adapter has one (port.Notifier), and desk's script fallback when the platform
// has one and the terminal has no toast (a terminal's own toast answers last: its answer is final). p nil is the
// desktop path alone, for a note that cannot go through the terminal. The returned
// function names the backend that showed the note, or that gave the answer.
func notifyChain(desk osnotify.Desktop, term string, p port.Panes) func(ctx context.Context, n osnotify.Note) (string, error) {
	var backends []notifyBackend
	if desk.Name != "" {
		backends = append(backends, notifyBackend{name: desk.Name, show: desk.Show})
	}
	toast, own := p.(port.Notifier)
	if own {
		backends = append(backends, notifyBackend{name: term, show: toast.Notify})
	}
	if !own && desk.Script != nil {
		backends = append(backends, notifyBackend{name: "osascript", show: desk.Script, skipDenied: true})
	}
	return func(ctx context.Context, n osnotify.Note) (string, error) {
		return runNotifyChain(backends, ctx, n)
	}
}

// runNotifyChain posts n through backends in order: the first backend that shows it wins and is named; a backend
// that showed nothing definitely (an osnotify.UnavailableError, a port.NotShown) passes the note on; any other
// error ends the chain (a submission may have landed, so no second backend posts it) and is the answer, through
// its backend. A denied answer (osnotify.DeniedError) passes on too, but a skipDenied backend after it is not
// asked, and when nothing shows the denied answer (not a later one) is the chain's. None showing otherwise: the
// last backend's answer, as a NotShown through the backend that gave it.
func runNotifyChain(backends []notifyBackend, ctx context.Context, n osnotify.Note) (string, error) {
	var last, denied *port.NotShown
	lastName, deniedName := "", ""
	for _, b := range backends {
		if denied != nil && b.skipDenied {
			continue
		}
		err := b.show(ctx, n)
		var ns *port.NotShown
		var un *osnotify.UnavailableError
		var dn *osnotify.DeniedError
		switch {
		case err == nil:
			return b.name, nil
		case errors.As(err, &dn):
			denied, deniedName = &port.NotShown{Reason: dn.Reason}, b.name
		case errors.As(err, &un):
			last, lastName = &port.NotShown{Reason: un.Reason}, b.name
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

// inputRule is the rule of kinds (read at each use) for an agent that takes no typed input yet, as the port asks it
// before a prompt (port.ControlAt): the named kind's own (agents.NoInput).
func inputRule(kinds func() agents.Kinds) port.InputRule {
	return func(kind string, screen func() (string, error)) string { return agents.NoInput(kinds(), kind, screen) }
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
// socket. A kind obor does not know is an error naming the ones it does. The owner's notifications are not the
// terminal's: an owner of them builds its chain over the terminal's panes (notifyChain).
func terminal(cfg *config.Config, env project.Env) (port.Terminal, error) {
	kinds := cfg.Kinds() // a command's terminal lives as long as the command: the kinds of the config it ran with
	return terminalOn(cfg, env, func() agents.Kinds { return kinds })
}

// terminalOn is terminal with kinds as the adapter's kinds (serve's, which follow its last pass's config
// (kindCache)).
func terminalOn(cfg *config.Config, env project.Env, kinds func() agents.Kinds) (port.Terminal, error) {
	return buildTerminal(cfg, env, kinds, false)
}

// buildTerminal is cfg's terminal kind built for env: its Click build when click is set and the kind has one, else Build.
func buildTerminal(cfg *config.Config, env project.Env, kinds func() agents.Kinds, click bool) (port.Terminal, error) {
	k, ok := kindOf(cfg)
	if !ok {
		return port.Terminal{}, unknownTerminal(cfg)
	}
	root := ""
	if cfg != nil {
		root = cfg.Root
	}
	if click && k.Click != nil {
		return k.Click(root, env, kinds), nil
	}
	return k.Build(root, env, kinds), nil
}

// clickTerminalOn is the terminal a notification click's step focuses a pane in: terminalOn's, its Click build where the
// kind has one, so no call of the step starts a terminal server.
func clickTerminalOn(cfg *config.Config, env project.Env, kinds func() agents.Kinds) (port.Terminal, error) {
	return buildTerminal(cfg, env, kinds, true)
}

// recordHostApp records the host app of a start of cfg's project in env when its terminal kind records one (herdr:
// the bundle id from __CFBundleIdentifier, beside the terminal kind). A failure is one line, never fails the start.
func recordHostApp(cfg *config.Config, env project.Env, out io.Writer) {
	if cfg == nil {
		return
	}
	k, ok := kindOf(cfg)
	if !ok || k.Record == nil {
		return
	}
	if err := k.Record(cfg.Root, env); err != nil {
		fmt.Fprintf(out, "obor: host app not recorded: %v\n", err)
	}
}

// serveTerminal is t as serve watches it: the row's Serve hook where it has one (hc's core hold, herdr's server
// start), else t.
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
