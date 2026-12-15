package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/testkit"
)

// Serve's focus of a click's agent (serveFocus) over a fake terminal: the pane PaneOf finds for the agent is the one
// focused, and the app the terminal names is the answer ("": none to raise); an agent with no pane and a pane the
// terminal cannot focus are errors that name the agent or the pane, and nothing is focused for the first.
func TestServeFocus(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(func(c map[string]any) { c["lanes"].(map[string]any)["count"] = 1 })
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	lane := p.LaneDir("L-01")
	if cfg.AgentName("lead", "") != "pj-lead" || cfg.LaneAgent("L-01") != "pj-l-01" {
		t.Fatalf("precondition: the lead %q and L-01's agent %q, want pj-lead and pj-l-01", cfg.AgentName("lead", ""),
			cfg.LaneAgent("L-01"))
	}
	for _, c := range []struct {
		name    string
		agent   string
		app     string
		focus   error
		bundle  string
		focused string // the pane Focus got ("": none)
		err     string // part of the error ("": none)
	}{
		{name: "a lane's agent: its pane, the app named", agent: "pj-l-01", app: "dev.herdr.app", bundle: "dev.herdr.app",
			focused: "w1:p3"},
		{name: "the lead: its pane", agent: "pj-lead", app: "com.superlogical.rex", bundle: "com.superlogical.rex",
			focused: "w1:p2"},
		{name: "a terminal that names no app: focused, nothing to raise", agent: "pj-l-01", focused: "w1:p3"},
		{name: "an agent with no pane: an error naming it, nothing focused", agent: "pj-ghost",
			err: "the pane of pj-ghost: "},
		{name: "a pane the terminal cannot focus: an error naming the pane", agent: "pj-l-01", focus: errors.New("pane w1:p3 not found"),
			focused: "w1:p3", err: "focus w1:p3: pane w1:p3 not found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			term := testkit.NewTerm()
			term.Put(port.Pane{ID: "w1:p2", Label: "pj-lead", Agent: "claude", Cwd: p.Root})
			term.Put(port.Pane{ID: "w1:p3", Label: "pj-l-01", Agent: "claude", Cwd: lane})
			term.SetFocusApp(c.app)
			term.Before(func(call testkit.Call) error {
				if call.Op == testkit.OpFocus {
					return c.focus
				}
				return nil
			})
			bundle, err := serveFocus(context.Background(), cfg, term.Control(), c.agent)
			switch {
			case c.err == "" && err != nil:
				t.Errorf("serveFocus: %v, want none", err)
			case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
				t.Errorf("serveFocus error %v, want one with %q", err, c.err)
			}
			if bundle != c.bundle {
				t.Errorf("bundle %q, want %q", bundle, c.bundle)
			}
			var focused string
			for _, call := range term.Calls(testkit.OpFocus) {
				if focused != "" {
					t.Errorf("Focus was called twice (%s, %s)", focused, call.Pane)
				}
				focused = call.Pane
			}
			if focused != c.focused {
				t.Errorf("Focus got pane %q, want %q", focused, c.focused)
			}
		})
	}
}

// A Rex project's click never starts a Rex server: the terminal built for it (clickFocuser, over clickTerminalOn) passes
// --autostart=false on the pane list that comes first (and Focus on every call after it, rex's own test), while the terminal every other command
// builds (terminalOn) passes none. A stub rex CLI that answers "no server" and logs its arguments stands for the Rex
// the click must not start; the lookup's failure is the click's error.
func TestClickTerminalStartsNoRexServer(t *testing.T) {
	p := testkit.NewPlain(t)
	p.Config()
	p.Write(config.KindFile(p.Root), "rex\n")
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TerminalKind() != "rex" {
		t.Fatalf("precondition: the project's terminal is %q, want rex", cfg.TerminalKind())
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\n" +
		"echo 'Error: no Rex server is running, and autostart is disabled' >&2\nexit 4\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	calls := func() []string {
		b, err := os.ReadFile(log)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	kinds := cfg.Kinds
	// The click's focus as serve's merge loop holds it (clickFocuser): its pane list carries the flag.
	if _, err := clickFocuser(cfg, nil, kinds)(context.Background(), "pj-lead"); err == nil {
		t.Fatal("the click's focus with no Rex server answered no error")
	}
	got := calls()
	if len(got) == 0 {
		t.Fatal("the click's lookup ran no rex call: the test asserts nothing")
	}
	for _, call := range got {
		if !strings.HasPrefix(call, "--autostart=false ") {
			t.Errorf("the click ran `rex %s`: it may start a Rex server", call)
		}
	}
	// The normal terminal is as it was: no flag, so a command that wants Rex up still starts it.
	normal, err := terminalOn(cfg, nil, kinds)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = normal.Control.Panes(context.Background())
	got = calls()
	if len(got) == 0 {
		t.Fatal("the normal terminal's pane list ran no rex call: the test asserts nothing")
	}
	for _, call := range got {
		if strings.Contains(call, "--autostart=false") {
			t.Errorf("the normal terminal ran `rex %s`: its control is not the click's", call)
		}
	}
}
