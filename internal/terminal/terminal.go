// Package terminal describes each terminal obor drives panes through (herdr, hc on herdr-app, Rex) as data: the names
// it sets in a pane's environment, the variables that pick its server, its manual and the CLIs that drive it. The
// adapters (internal/herdr, internal/hc, internal/rex) implement the terminal; every table outside them that differs
// by terminal (config's kinds, project's pane variables and identity names, the guard's CLI rules and banner, the
// usage lines, testkit's isolation, cmd/obor's terminal rows) reads All. It imports no obor package.
package terminal

import (
	"strings"
	"time"
)

// Descriptor is one terminal's data.
type Descriptor struct {
	Name    string // the kind's name (config.TerminalKind)
	PaneVar string // the variable the terminal sets in each pane it runs (project.PaneOf's fallback)
	// Identity are the environment names saying a process runs in this terminal; a name that ends in "_" is a prefix.
	// A server started from another terminal's pane hands them to the panes it makes, so every other terminal's
	// adapter drops them (project.ForeignIdentity), and tests unset them all (testkit.Isolate).
	Identity []string
	// Inherits: its panes inherit the server's whole environment, another terminal's pane variable with it, so its
	// PaneVar set decides the caller's terminal whatever else is set (Rex: docs/research/rex-probes.md R4).
	Inherits bool
	Env      []string // the variables that pick the caller's server: a serve launchd starts carries the ones set
	Socket   string   // the variable that points a client at the server's socket ("": none, the CLI finds its server)
	Manual   string   // the command printing its CLI's manual (obor whoami)
	Group    string   // its word for a pane's group
	CLIs     []CLI    // the commands that drive it: the guard's rules
	// PromptMax is the longest text, in bytes, one typed prompt is known to reach an agent whole through this terminal
	// (the live conformance rows OP-L3 and hc-probes P2 measured it): serve refuses a longer owner prompt, never cuts
	// one. 0: no limit known, none refused.
	PromptMax int
	// SendBound is how long one typed prompt may take through this terminal before its send is past its bound: hc holds
	// a send up to its 60 s draft wait and bounds it at 70 s; herdr and Rex bound each request at 10 s (their clients'
	// default). OwnerPromptDeadline and OwnerPromptTimeout derive from the longest SendBound.
	SendBound time.Duration
	// EnterOnly: it types text only with Enter after it (hc's terminal.send), so an answer whose text must go in
	// without Enter (a Claude multi-select's own text, agents.DialogFacts.MultiTextBare) cannot be sent through it.
	EnterOnly bool
	// Fit is the Terminal view's Fit toggle's line: how this terminal holds one pane at the page's size, and what else
	// that moves while Fit is on.
	Fit string
}

// CLI is one command that drives a terminal. Outside the lead the guard allows only its reads (Read): every other
// command line is denied, so a command a release adds is denied until it is listed here.
type CLI struct {
	Program   string
	ValueOpts []string // the options that take the next word: the command words are the other words
	// Reads are the commands that only read, each with the subcommands that do (nil: any words after it; "": the
	// command alone; "call": a method of Calls). A key that starts with "-" is an option that reads on its own, with no
	// command (--skill, --version).
	Reads  map[string][]string
	Calls  []string // the methods of a call subcommand that only read
	Object string   // what its writes make, end, type into or change: the denial names it
}

// The terminals' send bounds: how long one typed prompt may take through each, as its adapter bounds it. hc holds a
// send up to its 60 s draft wait and bounds it at 70 s; herdr and Rex bound each request at 10 s (their clients'
// default). The owner prompt's caller deadline and serve's operation bound derive from the longest.
const (
	HerdrSendBound = 10 * time.Second
	HCSendBound    = 70 * time.Second
	RexSendBound   = 10 * time.Second
)

// Herdr is herdr (internal/herdr), over its socket. Its CLI's reads: herdr --skill and --help.
var Herdr = Descriptor{
	Name:      "herdr",
	PaneVar:   "HERDR_PANE_ID",
	Identity:  []string{"HERDR_"}, // its pane, its socket with it
	Env:       []string{"HERDR_SOCKET_PATH"},
	Socket:    "HERDR_SOCKET_PATH",
	Manual:    "herdr --skill",
	Group:     "workspace",
	PromptMax: 16384,
	SendBound: HerdrSendBound,
	Fit:       "herdr sizes this pane alone: its window keeps the layout and draws the pane at this size inside its box.",
	CLIs: []CLI{{
		Program:   "herdr",
		ValueOpts: []string{"--session", "--machine", "--remote", "--remote-keybindings"},
		Reads: map[string][]string{
			"pane":        {"list", "get", "read", "layout", "process-info"},
			"agent":       {"list", "get", "wait", "explain"},
			"api":         {"schema"},
			"integration": {"status"},
			"--skill":     nil,
		},
		Object: "panes, tabs, workspaces or agents",
	}},
}

// HC is herdr-core (internal/hc): hc's core, laid out in the herdr-app window. Its CLIs' reads: `hc --help` and
// `herdr-app --help`.
var HC = Descriptor{
	Name:      "hc",
	PaneVar:   "HC_TERMINAL_ID",
	Identity:  []string{"HC_TERMINAL_"}, // the terminal a caller inside hc runs in, its socket with it
	Env:       []string{"HC_SOCKET", "HC_SESSION", "XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME"},
	Socket:    "HC_SOCKET",
	Manual:    "hc --skill; window: herdr-app --skill",
	Group:     "space",
	PromptMax: 16000,
	SendBound: HCSendBound,
	EnterOnly: true,
	Fit:       "hc sizes the terminal for every viewer: the herdr-app window shows it at this size too.",
	CLIs: []CLI{{
		Program: "hc",
		Reads: map[string][]string{"ls": nil, "get": nil, "read": nil, "wait": nil, "schema": nil, "events": nil,
			"--skill": nil, "--version": nil, "-V": nil, "--licenses": nil},
		Object: "terminals or the core",
	}, {
		Program: "herdr-app",
		Reads:   map[string][]string{"ls": nil, "status": nil, "commands": nil, "--skill": nil, "--version": nil},
		Object:  "the window's spaces, tabs and terminals",
	}},
}

// Rex is Rex (internal/rex), through its CLI. Its CLI's reads: `rex --help`, Rex 0.1.0-preview.21.
var Rex = Descriptor{
	Name:      "rex",
	PaneVar:   "REX_BLOCK",
	Identity:  []string{"REX_BLOCK", "REX_SESSION"}, // its block, the session the block belongs to
	Inherits:  true,
	Env:       []string{"XDG_RUNTIME_DIR"}, // moves the CLI's server registry (docs/research/rex-probes.md R10)
	Manual:    "rex skill show",
	Group:     "session",
	SendBound: RexSendBound,
	Fit:       "Rex gives the block to this view: the Rex window shows it at this size too.",
	CLIs: []CLI{{
		Program: "rex",
		ValueOpts: []string{"-S", "--server", "-C", "--client", "--color", "--timeout", "-s", "--session", "-b",
			"--block", "-w", "--window"},
		Reads: map[string][]string{
			"ls": nil, "list": nil, "capture": nil, "events": nil, "wait": nil, "actions": nil, "keymap": nil,
			"whoami": nil, "version": nil, "help": nil, "completion": nil,
			"session": {"ls", "list", "inspect"}, "window": {"ls", "list", "inspect"}, "client": {"ls", "list", "inspect"},
			"block":  {"ls", "list", "inspect", "types", "capture", "stream", "call"},
			"api":    {"ls", "list", "describe", "call"},
			"server": {"status", "logs"}, "config": {"check"}, "hosts": {"list", "check"}, "home": {""},
			"terminfo": {"status", "show"}, "skill": {"status", "show"}, "forward": {"ls", "list"}, "fwd": {"ls", "list"},
		},
		// the server's version and status, the sessions, blocks and views, a target's resolution, the method list,
		// and a terminal block's process, program status and text, by the block method's name or its API name
		Calls: []string{"server.version", "server.status", "session.list", "session.list_blocks", "session.view",
			"target.resolve", "help.all", "process", "program_status", "format", "com.superlogical.terminal.process",
			"com.superlogical.terminal.program_status", "com.superlogical.terminal.format"},
		Object: "sessions, windows, blocks or the server",
	}},
}

// All are the terminals obor has an adapter for. Herdr is the default; hc and Rex are experimental: their live tiers
// do not gate.
var All = []Descriptor{Herdr, HC, Rex}

// Default is the terminal of a project with no terminal kind recorded (config.KindFile) and no project.terminal naming
// one (config.TerminalKind).
var Default = Herdr

// ownerPromptMargins are how far the caller's and serve's owner-prompt bounds sit above the longest terminal
// SendBound: the caller's by ten seconds, serve's by five, so a send the terminal still holds is not cut before its
// own bound, and a caller that gives up first is past serve's too.
const (
	ownerPromptCallerMargin = 10 * time.Second
	ownerPromptServeMargin  = 5 * time.Second
)

// OwnerPromptDeadline is the deadline an owner prompt's caller gives it (obor prompt, the web): above
// OwnerPromptTimeout and so above every terminal's SendBound.
func OwnerPromptDeadline() time.Duration { return maxSendBound() + ownerPromptCallerMargin }

// OwnerPromptTimeout is the operation bound serve gives an owner prompt: above every terminal's SendBound, so serve
// does not cut a send the terminal still holds, and under OwnerPromptDeadline, so the caller reports the first timeout.
func OwnerPromptTimeout() time.Duration { return maxSendBound() + ownerPromptServeMargin }

// maxSendBound is the longest SendBound of All.
func maxSendBound() time.Duration {
	var out time.Duration
	for _, d := range All {
		out = max(out, d.SendBound)
	}
	return out
}

// Of is the terminal named name; ok is false for a name obor does not know.
func Of(name string) (Descriptor, bool) {
	for _, d := range All {
		if d.Name == name {
			return d, true
		}
	}
	return Descriptor{}, false
}

// Names are All's names, in its order.
func Names() []string {
	var out []string
	for _, d := range All {
		out = append(out, d.Name)
	}
	return out
}

// Spelling is the terminal names as a usage line writes them: herdr|hc|rex.
func Spelling() string { return strings.Join(Names(), "|") }

// Programs are every terminal's CLI programs, in All's order.
func Programs() []string {
	var out []string
	for _, d := range All {
		for _, c := range d.CLIs {
			out = append(out, c.Program)
		}
	}
	return out
}

// CLIOf is the CLI whose program is name; ok is false for a program that drives no terminal.
func CLIOf(name string) (CLI, bool) {
	for _, d := range All {
		for _, c := range d.CLIs {
			if c.Program == name {
				return c, true
			}
		}
	}
	return CLI{}, false
}
