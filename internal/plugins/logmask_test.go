package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"obor/internal/project"
)

// v1 is a settings file that holds values, a JSON object.
func v1(values string) string { return `{"version":1,"values":` + values + `}` }

// logEntry is a linked plugin demo with a secret token, a secret key and a plain note, its settings file as given ("" for
// no file).
func logEntry(t *testing.T, settings string) (project.Env, Entry) {
	t.Helper()
	home := t.TempDir()
	env := project.Env(func(k string) (string, bool) { return home, k == "OBOR_STATE_HOME" })
	src := filepath.Join(home, "src")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(src, ManifestFile), `{"api":1,"name":"demo","version":"1","description":"d","run":{"command":["sh"]},"settings":[
		{"key":"token","title":"Token","type":"secret"},{"key":"key","title":"Key","type":"secret"},
		{"key":"note","title":"Note","type":"string"}]}`)
	if err := os.MkdirAll(filepath.Join(home, "plugins", "demo"), 0o700); err != nil {
		t.Fatal(err)
	}
	if settings != "" {
		write(filepath.Join(home, "plugins", "demo", SettingsFile), settings)
	}
	return env, Entry{Name: "demo", Source: src, Linked: true, Enabled: true}
}

// TestShown: the list's word counts where the supervisor has not acted on it yet, else what it recorded.
func TestShown(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, "")
	off := e
	off.Enabled = false
	removing := e
	removing.Removing = true
	gone := e
	gone.Source = filepath.Join(e.Source, "gone")
	bad := fmt.Errorf("obor: x: %w", otherNameError{manifest: "other", list: "demo"})
	running := PluginState{State: StateRunning, PID: 7}
	for _, c := range []struct {
		name     string
		entry    Entry
		recorded *PluginState
		err      error
		want     PluginState
	}{
		{"recorded", e, &running, nil, running},
		{"recorded, its manifest broken since", e, &running, bad, running},
		{"new", e, nil, nil, PluginState{State: StateRestarting}},
		{"switched on just now", e, &PluginState{State: StateDisabled}, nil, PluginState{State: StateRestarting}},
		{"switched off just now", off, &running, nil, PluginState{State: StateStopping}},
		{"being removed", removing, &running, nil, PluginState{State: StateStopping}},
		{"off", off, &PluginState{State: StateFailing}, nil, PluginState{State: StateDisabled}},
		{"new, another name", e, nil, bad, PluginState{State: StateCannotStart, Reason: OtherNameReason("other", "demo")}},
		{"new, no directory", gone, nil, bad, PluginState{State: StateCannotStart, Reason: NoDirectoryReason()}},
	} {
		s := State{Plugins: map[string]PluginState{}}
		if c.recorded != nil {
			s.Plugins["demo"] = *c.recorded
		}
		if got := s.Shown(env, c.entry, c.err); got.State != c.want.State || got.Reason != c.want.Reason || got.PID != c.want.PID {
			t.Errorf("%s: Shown = %+v, want %+v", c.name, got, c.want)
		}
	}
}
