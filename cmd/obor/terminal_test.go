package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/hc"
	"obor/internal/herdr"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/rex"
	"obor/internal/setup"
	terminals "obor/internal/terminal"
)

// fakeTerminal is the project's terminal over a fake herdr socket, as terminal builds one for herdr (a test's).
func fakeTerminal(s *herdr.Socket, env project.Env) port.Terminal {
	p := herdr.Panes{S: s}
	return port.Terminal{Panes: p, Control: s, Setup: &herdr.Setup{Socket: s, Env: env}}
}

// The selector builds hc's adapter for terminal kind "hc": its panes, control and setup over one client of the
// env's core, with the env guard as its check; serve's copy holds the core (a start of a core that is down, the
// guard at each subscribe), the other commands' only dial. herdr's has no check, and serve's copy starts a server.
func TestTerminalSelectsHC(t *testing.T) {
	t.Parallel()
	hcCfg := config.OnTerminal(terminals.HC.Name)
	env := project.Env(func(k string) (string, bool) {
		v, ok := map[string]string{"HC_SOCKET": "/tmp/hc.sock", "HERDR_SOCKET_PATH": "/tmp/herdr.sock"}[k]
		return v, ok
	})
	term, err := terminal(hcCfg, env)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := term.Panes.(hc.Panes)
	cl, cok := term.Setup.(*hc.Client) // the client its Control prompts through, behind port.Control
	if !ok || !cok || p.C != cl || cl.Path != "/tmp/hc.sock" || term.Check == nil || term.Note == nil {
		t.Fatalf("hc's terminal: panes %T, setup %T, check set %v, note set %v; want hc's over one client of /tmp/hc.sock",
			term.Panes, term.Setup, term.Check != nil, term.Note != nil)
	}
	if p.Core != nil {
		t.Errorf("the commands' terminal holds the core: only serve's starts one")
	}
	if sp := serveTerminal(hcCfg, term).Panes.(hc.Panes); sp.Core == nil || sp.C != cl {
		t.Errorf("serve's hc terminal: core %v, client %p; want the core held over the same client", sp.Core, sp.C)
	}
	h, err := terminal(nil, env)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Panes.(herdr.Panes); !ok || h.Check != nil || h.Note == nil {
		t.Errorf("the default terminal: panes %T, check set %v, note set %v; want herdr's, no check and its note",
			h.Panes, h.Check != nil, h.Note != nil)
	}
	if h.Panes.(herdr.Panes).Server != nil {
		t.Errorf("the commands' herdr terminal starts a server: only serve's does")
	}
	if sp := serveTerminal(nil, h).Panes.(herdr.Panes); (sp.Server != nil) != (runtime.GOOS == "darwin") ||
		sp.S != h.Panes.(herdr.Panes).S {
		t.Errorf("serve's herdr terminal: server %v on %s; want one on macOS alone, over the same socket", sp.Server, runtime.GOOS)
	}
}

// The selector builds Rex's adapter for terminal kind "rex": its panes, control and setup over one client of the
// rex CLI on PATH, with the CLI's PATH check as its check; serve's copy is the same terminal (no core to hold).
func TestTerminalSelectsRex(t *testing.T) {
	t.Parallel()
	rexCfg := config.OnTerminal(terminals.Rex.Name)
	term, err := terminal(rexCfg, project.Env(func(string) (string, bool) { return "", false }))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := term.Panes.(rex.Panes)
	cl, cok := term.Setup.(*rex.Client)
	if !ok || !cok || p.C != cl || cl.Bin != "" || cl.Server != "" || term.Check == nil || term.Note == nil ||
		term.Control == nil {
		t.Fatalf("Rex's terminal: panes %T, setup %T, check set %v, note set %v; want Rex's over one client of rex on PATH",
			term.Panes, term.Setup, term.Check != nil, term.Note != nil)
	}
	if sp, ok := serveTerminal(rexCfg, term).Panes.(rex.Panes); !ok || sp.C != cl {
		t.Errorf("serve's Rex terminal changed: %T", serveTerminal(rexCfg, term).Panes)
	}
}

// rexEnv is the rex CLI's environment: PATH and the connection variables of Rex's terminal entry (terminals.Rex.Env)
// come from the environment it is given, the given value winning over obor's own, and the client Rex's terminal
// builds runs the CLI with this list; a given environment that names neither keeps obor's own, and a variable
// neither sets is absent.
func TestRexEnv(t *testing.T) {
	t.Setenv("PATH", "/own/bin")
	t.Setenv("XDG_RUNTIME_DIR", "/own/run")
	envOf := func(m map[string]string) project.Env {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	split := func(list []string) (map[string]string, map[string]int) {
		values, counts := map[string]string{}, map[string]int{}
		for _, kv := range list {
			name, value, _ := strings.Cut(kv, "=")
			values[name], counts[name] = value, counts[name]+1
		}
		return values, counts
	}

	given := envOf(map[string]string{"PATH": "/given/bin", "XDG_RUNTIME_DIR": "/given/run", "KEEP": "caller"})
	values, counts := split(rexEnv(given))
	for _, name := range []string{"PATH", "XDG_RUNTIME_DIR"} {
		if want := given.Get(name); values[name] != want || counts[name] != 1 {
			t.Errorf("rexEnv %s = %q (%d times), want %q once", name, values[name], counts[name], want)
		}
	}
	if values["KEEP"] != "" {
		t.Errorf("rexEnv took KEEP = %q from the given environment, want obor's own", values["KEEP"])
	}
	term, err := terminal(config.OnTerminal(terminals.Rex.Name), given)
	if err != nil {
		t.Fatal(err)
	}
	if cl, ok := term.Setup.(*rex.Client); !ok || !slices.Equal(cl.Env, rexEnv(given)) {
		t.Errorf("Rex's client environment = %v (%T), want rexEnv's %v", cl.Env, term.Setup, rexEnv(given))
	}

	// A given environment that names neither keeps obor's own.
	values, _ = split(rexEnv(envOf(map[string]string{"KEEP": "caller"})))
	if values["PATH"] != "/own/bin" || values["XDG_RUNTIME_DIR"] != "/own/run" {
		t.Errorf("rexEnv with neither named: PATH %q, XDG_RUNTIME_DIR %q; want obor's own", values["PATH"],
			values["XDG_RUNTIME_DIR"])
	}

	// Neither obor nor the given environment sets XDG_RUNTIME_DIR: the subprocess gets none, as with PATH alone.
	if err := os.Unsetenv("XDG_RUNTIME_DIR"); err != nil {
		t.Fatal(err)
	}
	values, _ = split(rexEnv(envOf(map[string]string{"PATH": "/given/bin"})))
	if _, ok := values["XDG_RUNTIME_DIR"]; ok || values["PATH"] != "/given/bin" {
		t.Errorf("rexEnv with no XDG_RUNTIME_DIR anywhere: %v; want the given PATH and no XDG_RUNTIME_DIR", values)
	}
}

// A serve launchd starts gets the terminal's own variables the caller has: hc's session names (HC_SOCKET, HC_SESSION,
// the three XDG_ dirs) on hc, herdr's socket on herdr, the CLI's server registry (XDG_RUNTIME_DIR) on Rex; never
// another kind's.
func TestTerminalEnvByKind(t *testing.T) {
	t.Parallel()
	vars := map[string]string{"HC_SOCKET": "/s", "HC_SESSION": "obor", "XDG_RUNTIME_DIR": "/r", "XDG_STATE_HOME": "/st",
		"XDG_CONFIG_HOME": "/c", "HERDR_SOCKET_PATH": "/h", "OBOR_ROLE": "lead", "HC_TERMINAL_ID": "t1"}
	env := project.Env(func(k string) (string, bool) { v, ok := vars[k]; return v, ok })
	names := func(cfg *config.Config) []string {
		var out []string
		for _, v := range terminalEnv(cfg, env) {
			out = append(out, v.Name+"="+v.Value)
		}
		return out
	}
	hcCfg := config.OnTerminal(terminals.HC.Name)
	if got, want := names(hcCfg), []string{"HC_SOCKET=/s", "HC_SESSION=obor", "XDG_RUNTIME_DIR=/r", "XDG_STATE_HOME=/st",
		"XDG_CONFIG_HOME=/c"}; !slices.Equal(got, want) {
		t.Errorf("hc's serve env %q, want %q", got, want)
	}
	if got := names(nil); !slices.Equal(got, []string{"HERDR_SOCKET_PATH=/h"}) {
		t.Errorf("herdr's serve env %q, want its socket only", got)
	}
	rexCfg := config.OnTerminal(terminals.Rex.Name)
	if got := names(rexCfg); !slices.Equal(got, []string{"XDG_RUNTIME_DIR=/r"}) {
		t.Errorf("Rex's serve env %q, want the CLI's registry dir only", got)
	}
}

// Every terminal the config accepts (terminal.All) has an adapter build: none of them is an unknown kind here.
func TestEveryTerminalBuilds(t *testing.T) {
	t.Parallel()
	for _, d := range terminals.All {
		cfg := config.OnTerminal(d.Name)
		if k, ok := kindOf(cfg); !ok || k.Name != d.Name || k.Build == nil {
			t.Errorf("%s: kindOf = %q (ok %v, build %v), want its row with a build", d.Name, k.Name, ok, k.Build != nil)
		}
	}
}

// Serve's adoption of hidden terminals exists for hc, whose setup offers the capability, and not for herdr: nothing is
// called there.
func TestAdopterOnlyWhereTheTerminalOffersIt(t *testing.T) {
	t.Parallel()
	if f := adopter(fakeTerminal(&herdr.Socket{}, nil), t.TempDir()); f != nil {
		t.Errorf("adopter for herdr is set, want nil")
	}
	cl := hc.New(project.Env(func(string) (string, bool) { return "", false }))
	if f := adopter(port.Terminal{Setup: cl}, t.TempDir()); f == nil {
		t.Errorf("adopter for hc is nil, want the capability")
	}
}

// obor init's terminal, §2 of the init flow: --terminal wins; with none, the pane the caller sits in
// (REX_BLOCK: rex, whatever else is set: a block inherits the Rex server's environment; HC_TERMINAL_ID: hc,
// HERDR_PANE_ID: herdr); hc's and herdr's both set: herdr, a FAIL when hc's core holds a pane's identity; none set: the
// one that answers, herdr when both do (with the line that says how to get hc), a FAIL when none does.
func TestDetectTerminal(t *testing.T) {
	t.Parallel()
	const bothLine = "terminal herdr (herdr and hc both run; for hc: obor init --terminal hc, or run it in a herdr-app terminal)"
	for _, c := range []struct {
		name            string
		env             map[string]string
		flag            string
		herdr, hc       bool
		leaked          []string
		kind, line, bad string
	}{
		{name: "flag hc beats herdr's pane", env: map[string]string{"HERDR_PANE_ID": "p1"}, flag: "hc", herdr: true, kind: "hc"},
		{name: "flag herdr beats hc's terminal", env: map[string]string{"HC_TERMINAL_ID": "t1"}, flag: "herdr", hc: true, kind: "herdr"},
		{name: "hc terminal only", env: map[string]string{"HC_TERMINAL_ID": "t1"}, hc: true, kind: "hc"},
		{name: "hc terminal only, herdr up too", env: map[string]string{"HC_TERMINAL_ID": "t1"}, hc: true, herdr: true, kind: "hc"},
		{name: "herdr pane only", env: map[string]string{"HERDR_PANE_ID": "p1"}, herdr: true, kind: "herdr"},
		{name: "herdr pane only, hc up too", env: map[string]string{"HERDR_PANE_ID": "p1"}, herdr: true, hc: true, kind: "herdr"},
		{name: "both set, core clean", env: map[string]string{"HC_TERMINAL_ID": "t1", "HERDR_PANE_ID": "p1"}, herdr: true,
			hc: true, kind: "herdr"},
		{name: "both set, no core", env: map[string]string{"HC_TERMINAL_ID": "t1", "HERDR_PANE_ID": "p1"}, herdr: true,
			kind: "herdr"},
		{name: "both set, core holds herdr names", env: map[string]string{"HC_TERMINAL_ID": "t1", "HERDR_PANE_ID": "p1"},
			herdr: true, hc: true, leaked: []string{"HERDR_PANE_ID"},
			bad: "FAIL terminal: HC_TERMINAL_ID and HERDR_PANE_ID are both set: " + hc.LeakLine + " (its environment holds HERDR_PANE_ID)"},
		{name: "neither, herdr only", herdr: true, kind: "herdr"},
		{name: "neither, hc only", hc: true, kind: "hc"},
		{name: "neither, both answer", herdr: true, hc: true, kind: "herdr", line: bothLine},
		{name: "neither, none answers", bad: "FAIL no terminal runs: start herdr or open herdr-app, then obor init again"},
		{name: "rex block only", env: map[string]string{"REX_BLOCK": "block:1"}, kind: "rex"},
		{name: "rex block only, herdr and hc up", env: map[string]string{"REX_BLOCK": "block:1"}, herdr: true, hc: true,
			kind: "rex"},
		{name: "rex block with an inherited herdr pane", env: map[string]string{"REX_BLOCK": "block:1", "HERDR_PANE_ID": "p1"},
			herdr: true, kind: "rex"},
		{name: "rex block with inherited herdr and hc names", env: map[string]string{"REX_BLOCK": "block:1",
			"HERDR_PANE_ID": "p1", "HC_TERMINAL_ID": "t1"}, herdr: true, hc: true, leaked: []string{"HERDR_PANE_ID"}, kind: "rex"},
		{name: "hc terminal made by a core started from a rex block", env: map[string]string{"HC_TERMINAL_ID": "t7",
			"REX_BLOCK": "block:old"}, hc: true, leaked: []string{"REX_BLOCK", "REX_SESSION"},
			bad: "FAIL terminal: HC_TERMINAL_ID and REX_BLOCK are both set: " + hc.LeakLine + " (its environment holds REX_BLOCK, REX_SESSION)"},
		{name: "hc terminal with a rex block, core clean", env: map[string]string{"HC_TERMINAL_ID": "t7",
			"REX_BLOCK": "block:1"}, hc: true, kind: "rex"},
		{name: "flag herdr beats a rex block", env: map[string]string{"REX_BLOCK": "block:1"}, flag: "herdr", kind: "herdr"},
		{name: "flag rex beats herdr's pane", env: map[string]string{"HERDR_PANE_ID": "p1"}, flag: "rex", herdr: true, kind: "rex"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env := project.Env(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok })
			p := terminalProbes{
				herdr: func(context.Context) bool { return c.herdr },
				hc:    func(context.Context) (bool, []string) { return c.hc, c.leaked },
			}
			kind, line, err := detectTerminal(context.Background(), env, c.flag, p)
			if c.bad != "" {
				if err == nil || "FAIL "+err.Error() != c.bad {
					t.Fatalf("got kind %q, error %v; want %q", kind, err, c.bad)
				}
				return
			}
			if err != nil || kind != c.kind || line != c.line {
				t.Errorf("got %q, line %q, error %v; want %q, line %q", kind, line, err, c.kind, c.line)
			}
		})
	}
}

// A new project gets the detected kind as init's --terminal (the one given replaced, the other arguments kept); a
// project with a config gets the --terminal given, else the caller's terminal, else the kind serve runs, with no line;
// detection does not run for it.
func TestInitTerminalKind(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envOf := func(m map[string]string) project.Env {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	probed := 0
	p := terminalProbes{
		herdr: func(context.Context) bool { probed++; return true },
		hc:    func(context.Context) (bool, []string) { probed++; return false, nil },
	}
	run := func(env map[string]string, cfg *config.Config, args ...string) (string, string, []string, error) {
		return initTerminalKind(context.Background(), envOf(env), root, cfg, args, p)
	}
	hcEnv := map[string]string{"HC_TERMINAL_ID": "t1"}

	kind, line, rest, err := run(hcEnv, nil, "--name", "foo", "--terminal", "herdr", "--prefix", "f")
	if want := []string{"--name", "foo", "--prefix", "f", "--terminal", "herdr"}; err != nil || kind != "herdr" || line != "" ||
		!slices.Equal(rest, want) {
		t.Errorf("a new project, --terminal herdr: kind %q, line %q, args %q, error %v; want herdr, %q", kind, line, rest, err, want)
	}
	if kind, _, rest, err = run(hcEnv, nil); err != nil || kind != "hc" || !slices.Equal(rest, []string{"--terminal", "hc"}) {
		t.Errorf("a new project in hc: kind %q, args %q, error %v", kind, rest, err)
	}
	if _, _, _, err = run(hcEnv, nil, "--terminal", "zellij"); err == nil || err.Error() != setup.InitUsage {
		t.Errorf("a terminal obor does not know: error %v, want the usage", err)
	}
	if probed != 0 {
		t.Fatalf("precondition: the probes ran %d times for rows that need none", probed)
	}

	if err := os.MkdirAll(filepath.Join(root, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".obor", "config.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	hcCfg := config.OnTerminal(terminals.HC.Name)
	rexCfg := config.OnTerminal(terminals.Rex.Name)
	for _, c := range []struct {
		name, line string
		env        map[string]string
		cfg        *config.Config
		args       []string
		kind       string
	}{
		{"on hc, in hc", "", hcEnv, hcCfg, nil, "hc"},
		{"on hc, in herdr", "", map[string]string{"HERDR_PANE_ID": "p1"}, hcCfg, nil, "herdr"},
		{"on hc, --terminal herdr", "", hcEnv, hcCfg, []string{"--terminal", "herdr"}, "herdr"},
		{"on hc, in no terminal", "", nil, hcCfg, nil, "hc"},
		{"no terminal kind (herdr), in hc", "", hcEnv, &config.Config{}, nil, "hc"},
		{"on rex, in a Rex block that inherited a herdr pane", "",
			map[string]string{"REX_BLOCK": "block:1", "HERDR_PANE_ID": "p1"}, rexCfg, nil, "rex"},
		{"on hc, in a Rex block", "", map[string]string{"REX_BLOCK": "block:1"}, hcCfg, nil, "rex"},
	} {
		kind, line, rest, err := run(c.env, c.cfg, c.args...)
		if err != nil || kind != c.kind || line != c.line || !slices.Equal(rest, []string{"--terminal", c.kind}) {
			t.Errorf("%s: kind %q, line %q, args %q, error %v; want %q, line %q", c.name, kind, line, rest, err, c.kind, c.line)
		}
	}
	if probed != 0 {
		t.Errorf("detection ran (%d probes) for a project with a config", probed)
	}
}

// chainBarePanes are Panes with no toast of their own.
type chainBarePanes struct{}

func (chainBarePanes) Subscribe(context.Context) (*port.Stream, error) { return nil, nil }
func (chainBarePanes) Snapshot(context.Context) (port.Snapshot, error) { return port.Snapshot{}, nil }

// chainOwnPanes are Panes with a toast of their own answering err, recording each call by name.
type chainOwnPanes struct {
	name  string
	err   error
	calls *[]string
}

func (p chainOwnPanes) Subscribe(context.Context) (*port.Stream, error) { return nil, nil }
func (p chainOwnPanes) Snapshot(context.Context) (port.Snapshot, error) { return port.Snapshot{}, nil }
func (p chainOwnPanes) Notify(context.Context, osnotify.Note) error {
	*p.calls = append(*p.calls, p.name)
	return p.err
}

// chainDesktop is a desktop backend as osnotify.DesktopFor shapes it for goos, its show and script fallback
// answering deskErr and scriptErr and recording each call by name: D-Bus on linux, the obor app with osascript
// on darwin, none elsewhere.
func chainDesktop(goos string, deskErr, scriptErr error, calls *[]string) osnotify.Desktop {
	d := osnotify.Desktop{
		Show:  func(context.Context, osnotify.Note) error { return &osnotify.UnavailableError{Reason: "none"} },
		State: func() osnotify.DesktopState { return osnotify.DesktopState{} },
		Close: func() error { return nil },
	}
	switch goos {
	case "linux":
		d.Name = "dbus"
	case "darwin":
		d.Name = "app"
		d.Script = func(context.Context, osnotify.Note) error {
			*calls = append(*calls, "osascript")
			return scriptErr
		}
	}
	if name := d.Name; name != "" {
		d.Show = func(context.Context, osnotify.Note) error {
			*calls = append(*calls, name)
			return deskErr
		}
	}
	return d
}

// TestNotifyChain is the one table of the assembled notification chain, per platform and terminal: each
// backend's answer (shown, unavailable, denied, not shown, error) decides which backend showed the note, the
// backend the chain names for the serve log, and which backends were asked at all. The chain holds only what
// exists: the platform's desktop backend, the terminal's own toast (herdr), the script fallback (macOS, a
// terminal with no toast). A backend that showed nothing passes the note on; any other error ends the chain; a
// denied app skips osascript; herdr's own answer is final.
func TestNotifyChain(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	busy := &port.NotShown{Reason: "busy"}
	noBus := &osnotify.UnavailableError{Reason: "no session bus"}
	noApp := &osnotify.UnavailableError{Reason: "no installed obor.app can take notifications"}
	denied := &osnotify.DeniedError{Reason: "notifications are off for obor in System Settings"}
	all := []string{terminals.Herdr.Name, terminals.HC.Name, terminals.Rex.Name}
	bare := []string{terminals.HC.Name, terminals.Rex.Name}
	herdrOnly := []string{terminals.Herdr.Name}
	for _, c := range []struct {
		name      string
		goos      string
		terms     []string
		deskErr   error
		ownErr    error
		scriptErr error
		backend   string // the backend the chain names (the serve log's "through")
		wantErr   string // "" when shown; else a substring of the answer
		notShown  bool   // wantErr is a NotShown's reason, not a plain error
		calls     []string
	}{
		{name: "linux: dbus shows", goos: "linux", terms: all, backend: "dbus", calls: []string{"dbus"}},
		{name: "linux with herdr, no bus: herdr's toast shows", goos: "linux", terms: herdrOnly, deskErr: noBus,
			backend: "herdr", calls: []string{"dbus", "herdr"}},
		{name: "linux with no toast and no bus: the answer is D-Bus's reason", goos: "linux", terms: bare,
			deskErr: noBus, backend: "dbus", wantErr: "no session bus", notShown: true, calls: []string{"dbus"}},
		{name: "linux with herdr: herdr's error is final", goos: "linux", terms: herdrOnly, deskErr: noBus,
			ownErr: boom, backend: "herdr", wantErr: "boom", calls: []string{"dbus", "herdr"}},
		{name: "macOS: the app shows", goos: "darwin", terms: all, backend: "app", calls: []string{"app"}},
		{name: "macOS with herdr, no app: herdr's not shown is final", goos: "darwin", terms: herdrOnly,
			deskErr: noApp, ownErr: busy, backend: "herdr", wantErr: "busy", notShown: true,
			calls: []string{"app", "herdr"}},
		{name: "macOS with herdr, a denied app: herdr's toast shows", goos: "darwin", terms: herdrOnly,
			deskErr: denied, backend: "herdr", calls: []string{"app", "herdr"}},
		{name: "macOS with no toast, no app: osascript shows", goos: "darwin", terms: bare, deskErr: noApp,
			backend: "osascript", calls: []string{"app", "osascript"}},
		{name: "macOS with no toast, a denied app: osascript is skipped", goos: "darwin", terms: bare,
			deskErr: denied, backend: "app", wantErr: "notifications are off for obor in System Settings",
			notShown: true, calls: []string{"app"}},
		{name: "macOS with no toast: osascript's failure is the answer", goos: "darwin", terms: bare,
			deskErr: noApp, scriptErr: &osnotify.UnavailableError{Reason: "osascript: no route to the desktop"},
			backend: "osascript", wantErr: "osascript: no route to the desktop", notShown: true,
			calls: []string{"app", "osascript"}},
		{name: "a desktop error ends the chain", goos: "darwin", terms: all, deskErr: boom,
			backend: "app", wantErr: "boom", calls: []string{"app"}},
		{name: "the desktop path alone: the app shows", goos: "darwin", terms: []string{""}, backend: "app",
			calls: []string{"app"}},
		{name: "the desktop path alone, no app: osascript shows", goos: "darwin", terms: []string{""}, deskErr: noApp,
			backend: "osascript", calls: []string{"app", "osascript"}},
		{name: "no desktop backend: herdr's toast shows", goos: "plan9", terms: herdrOnly,
			backend: "herdr", calls: []string{"herdr"}},
		{name: "no desktop backend and no toast: nothing to show through", goos: "plan9", terms: bare,
			backend: "", wantErr: "no notification backend", notShown: true, calls: []string{}},
	} {
		for _, term := range c.terms {
			t.Run(c.name+"/"+term, func(t *testing.T) {
				t.Parallel()
				calls := []string{}
				var p port.Panes
				if term == terminals.Herdr.Name {
					p = chainOwnPanes{name: term, err: c.ownErr, calls: &calls}
				} else if term != "" { // "": no panes, the desktop path alone
					p = chainBarePanes{}
				}
				desk := chainDesktop(c.goos, c.deskErr, c.scriptErr, &calls)
				backend, err := notifyChain(desk, term, p)(context.Background(), osnotify.Note{Title: "t", Body: "b"})
				if backend != c.backend {
					t.Errorf("chain backend = %q, want %q (the logged backend)", backend, c.backend)
				}
				switch {
				case c.wantErr == "" && err != nil:
					t.Errorf("chain error = %v, want shown", err)
				case c.wantErr != "" && err == nil:
					t.Errorf("chain shown, want the answer %q", c.wantErr)
				case c.notShown:
					var ns *port.NotShown
					if !errors.As(err, &ns) || !strings.Contains(ns.Reason, c.wantErr) {
						t.Errorf("chain error = %v, want a NotShown with reason containing %q", err, c.wantErr)
					}
				case c.wantErr != "":
					var ns *port.NotShown
					if errors.As(err, &ns) || !strings.Contains(err.Error(), c.wantErr) {
						t.Errorf("chain error = %v, want a plain error containing %q", err, c.wantErr)
					}
				}
				if !slices.Equal(calls, c.calls) {
					t.Errorf("backends asked = %q, want %q", calls, c.calls)
				}
			})
		}
	}
}
