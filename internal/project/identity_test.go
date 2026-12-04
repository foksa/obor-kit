package project

import (
	"slices"
	"testing"

	"obor/internal/terminal"
)

// The one list of identity names, per terminal kind: a server of a kind keeps its own terminal's identity names and
// must not carry any other's; obor's and a Claude session's are no kind's own; a name that is no identity (hc's
// HC_SESSION, HC_SOCKET, the XDG_ dirs) is no server's to drop, and a kind obor does not know owns none.
func TestForeignIdentity(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		label, name, kind string
		foreign           bool
	}{
		{"obor's identity is foreign to herdr", "OBOR_ROLE", terminal.Default.Name, true},
		{"obor's identity is foreign to hc", "OBOR_PANE", terminal.HC.Name, true},
		{"obor's identity is foreign to Rex", "OBOR_ROLE", terminal.Rex.Name, true},
		{"herdr keeps its pane", "HERDR_PANE_ID", terminal.Default.Name, false},
		{"herdr keeps its socket", "HERDR_SOCKET_PATH", terminal.Default.Name, false},
		{"herdr's pane is foreign to hc", "HERDR_PANE_ID", terminal.HC.Name, true},
		{"herdr's pane is foreign to Rex", "HERDR_PANE_ID", terminal.Rex.Name, true},
		{"hc keeps its terminal", "HC_TERMINAL_ID", terminal.HC.Name, false},
		{"hc keeps its terminal's socket", "HC_TERMINAL_SOCKET", terminal.HC.Name, false},
		{"hc's terminal is foreign to herdr", "HC_TERMINAL_ID", terminal.Default.Name, true},
		{"hc's terminal is foreign to Rex", "HC_TERMINAL_ID", terminal.Rex.Name, true},
		{"Rex keeps its block", "REX_BLOCK", terminal.Rex.Name, false},
		{"Rex keeps its session", "REX_SESSION", terminal.Rex.Name, false},
		{"Rex's block is foreign to herdr", "REX_BLOCK", terminal.Default.Name, true},
		{"Rex's block is foreign to hc", "REX_BLOCK", terminal.HC.Name, true},
		{"Rex's session is foreign to hc", "REX_SESSION", terminal.HC.Name, true},
		{"a Claude session's marker is foreign to herdr", "CLAUDECODE", terminal.Default.Name, true},
		{"a Claude session's marker is foreign to hc", "CLAUDECODE", terminal.HC.Name, true},
		{"a Claude session's marker is foreign to Rex", "CLAUDE_CODE_SESSION_ID", terminal.Rex.Name, true},
		{"hc's session names pick the core", "HC_SESSION", terminal.HC.Name, false},
		{"hc's socket picks the core", "HC_SOCKET", terminal.HC.Name, false},
		{"the XDG dirs pick the core", "XDG_RUNTIME_DIR", terminal.HC.Name, false},
		{"a name that is no identity", "PATH", terminal.Rex.Name, false},
		{"a kind obor does not know owns none", "HERDR_PANE_ID", "zellij", true},
	} {
		t.Run(c.label, func(t *testing.T) {
			t.Parallel()
			if got := ForeignIdentity(c.kind, c.name); got != c.foreign {
				t.Errorf("ForeignIdentity(%q, %q) = %v, want %v", c.kind, c.name, got, c.foreign)
			}
		})
	}
}

// Every terminal keeps its own pane variable and no other terminal's: a terminal whose identity names miss its pane
// variable fails here. PaneVars (the names a process that is no agent's drops) hold it, and OBOR_PANE.
func TestEveryTerminalKindKeepsItsPaneVariable(t *testing.T) {
	t.Parallel()
	if !slices.Contains(PaneVars, "OBOR_PANE") {
		t.Errorf("PaneVars %q lacks OBOR_PANE", PaneVars)
	}
	for _, d := range terminal.All {
		pv := d.PaneVar
		if pv == "" {
			t.Errorf("terminal kind %s has no pane variable", d.Name)
			continue
		}
		if !slices.Contains(PaneVars, pv) {
			t.Errorf("PaneVars %q lacks %s's %s", PaneVars, d.Name, pv)
		}
		if ForeignIdentity(d.Name, pv) {
			t.Errorf("%s: its own pane variable %s is foreign", d.Name, pv)
		}
		for _, other := range terminal.All {
			if other.Name != d.Name && !ForeignIdentity(other.Name, pv) {
				t.Errorf("%s: %s's pane variable %s is not foreign", other.Name, d.Name, pv)
			}
		}
	}
}
