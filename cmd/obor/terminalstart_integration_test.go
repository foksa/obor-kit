//go:build integration

package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/config"
	terminals "obor/internal/terminal"
)

// Serve's subscribe with no terminal running starts the project's own terminal alone: a project in hc or Rex never runs
// herdr, one in herdr does (on macOS, where a server outlives serve's job). The other commands' terminal starts nothing.
func TestServeStartsOnlyItsTerminal(t *testing.T) {
	home, err := os.MkdirTemp("", "h") // short: a unix socket's path is bounded
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"herdr", "hc", "rex"} {
		script := "#!/bin/sh\n: > \"$HOME/ran-" + name + "\"\nexit 4\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HERDR_SOCKET_PATH", "")
	ran := func() []string {
		var out []string
		for _, name := range []string{"herdr", "hc", "rex"} {
			if os.Remove(filepath.Join(home, "ran-"+name)) == nil {
				out = append(out, name)
			}
		}
		return out
	}
	env := func(k string) (string, bool) { return os.LookupEnv(k) }
	for _, d := range terminals.All {
		cfg := config.OnTerminal(d.Name)
		term, err := terminalOn(cfg, env, func() agents.Kinds { return cfg.Kinds() })
		if err != nil {
			t.Fatal(err)
		}
		if d.Name == terminals.Herdr.Name {
			if _, err := term.Panes.Subscribe(context.Background()); !port.NotRunning(err) {
				t.Errorf("precondition: herdr does not run: %v", err)
			}
			if got := ran(); got != nil {
				t.Errorf("a command's subscribe ran %q, want nothing", got)
			}
		}
		if _, err := serveTerminal(cfg, term).Panes.Subscribe(context.Background()); err == nil {
			t.Fatalf("%s: subscribed with no terminal", d.Name)
		}
		want := []string{d.Name}
		if d.Name == terminals.Herdr.Name && runtime.GOOS != "darwin" {
			want = nil
		}
		if got := ran(); !slices.Equal(got, want) {
			t.Errorf("serve of a project in %s ran %q, want %q", d.Name, got, want)
		}
	}
}
