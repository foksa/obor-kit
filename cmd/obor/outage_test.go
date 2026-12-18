package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"obor/internal/app"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/testkit"
)

// The projects an outage's note names: registered, on that terminal kind, their serve running. One on another
// terminal, one with no serve and a stopped one are not among them.
func TestServedOn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env := testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": filepath.Join(dir, "state-home")})
	for _, p := range []struct {
		name, kind       string
		serving, stopped bool
	}{
		{name: "kit", serving: true}, // no kind recorded: the default's, herdr
		{name: "axis", kind: "herdr", serving: true},
		{name: "onhc", kind: "hc", serving: true},
		{name: "noserve"},
		{name: "asleep", serving: true, stopped: true},
	} {
		root := filepath.Join(dir, p.name)
		if err := os.MkdirAll(project.StateDir(root), 0o755); err != nil {
			t.Fatal(err)
		}
		write := func(path, text string) {
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(project.ConfigFile(root), fmt.Sprintf(`{"version":2,"project":{"name":%q}}`, p.name))
		if p.kind != "" {
			write(config.KindFile(root), p.kind+"\n")
		}
		if p.stopped {
			write(project.StoppedFile(root), "{}")
		}
		if _, err := project.Register(root, env); err != nil {
			t.Fatal(err)
		}
		if p.serving {
			lock := project.NewLock(app.FlockFile(root))
			if ok, err := lock.Try(); !ok || err != nil {
				t.Fatalf("serve's lock of %s: %v, %v", p.name, ok, err)
			}
			defer lock.Unlock()
		}
	}
	if n := len(project.Listed(env)); n != 5 {
		t.Fatalf("precondition: %d projects registered, want 5", n)
	}
	if got, want := servedOn(env, "herdr"), []string{"axis", "kit"}; !slices.Equal(got, want) {
		t.Errorf("served on herdr: %q, want %q", got, want)
	}
	if got, want := servedOn(env, "hc"), []string{"onhc"}; !slices.Equal(got, want) {
		t.Errorf("served on hc: %q, want %q", got, want)
	}
}
