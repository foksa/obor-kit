package plugins_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/config"
	"obor/internal/plugins"
)

// TestStateFile covers the state file's reader and writer: a missing file, a round trip with every field, the
// revision check and validation.
func TestStateFile(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	env := envWith(state)
	if got, rev, err := plugins.ReadState(env); err != nil || rev != plugins.AbsentRev || len(got.Plugins) != 0 {
		t.Fatalf("ReadState(no file) = %+v, %q, %v", got, rev, err)
	}
	since := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	exited := time.Date(2026, 12, 18, 10, 5, 0, 0, time.UTC)
	next := time.Date(2026, 12, 18, 10, 6, 0, 0, time.UTC)
	want := plugins.State{Path: "/web/bin:/bin", Plugins: map[string]plugins.PluginState{
		"demo": {
			PID: 1234, PIDStart: "start-1234", PGID: 1234, Since: since,
			State: plugins.StateFailing, Reason: "exit 1, 7 restarts · tries again every 60 s", Restarts: 7,
			LastExit: &plugins.Exit{Code: 1, Signal: "", At: exited}, NextStart: next, LastLine: "last output line",
		},
		"other": {State: plugins.StateDisabled, Reason: "disabled by owner"},
	}, Noted: map[string]string{"a": plugins.StateFailing, "b": plugins.StateChangedOnDisk, "c": plugins.StateCannotStart,
		"d": plugins.StateNeedsSettings}}
	rev, err := plugins.SaveState(env, plugins.AbsentRev, want)
	if err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	path, _ := plugins.StatePath(env)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rev != config.Rev(b) {
		t.Errorf("SaveState rev %q, want the file's %q", rev, config.Rev(b))
	}
	var doc struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version == nil || *doc.Version != 1 {
		t.Errorf("saved version %v, want 1 written in", doc.Version)
	}
	got, readRev, err := plugins.ReadState(env)
	if err != nil || readRev != rev {
		t.Fatalf("ReadState = %+v, %q, %v", got, readRev, err)
	}
	if got.Path != want.Path {
		t.Errorf("path = %q, want %q", got.Path, want.Path)
	}
	if !maps.Equal(got.Noted, want.Noted) {
		t.Errorf("noted = %v, want %v", got.Noted, want.Noted)
	}
	d := got.Plugins["demo"]
	if d.PID != want.Plugins["demo"].PID || d.PIDStart != want.Plugins["demo"].PIDStart || d.PGID != want.Plugins["demo"].PGID ||
		!d.Since.Equal(since) || d.State != plugins.StateFailing || d.Reason != want.Plugins["demo"].Reason || d.Restarts != 7 ||
		d.LastExit == nil || d.LastExit.Code != 1 || !d.LastExit.At.Equal(exited) ||
		!d.NextStart.Equal(next) || d.LastLine != "last output line" {
		t.Errorf("demo state %+v, want %+v", d, want.Plugins["demo"])
	}
	if o := got.Plugins["other"]; o.State != plugins.StateDisabled || o.Reason != "disabled by owner" || o.PID != 0 {
		t.Errorf("other state %+v", o)
	}
	if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{}); !errors.Is(err, plugins.ErrConflict) {
		t.Errorf("stale base error %v, want ErrConflict", err)
	}
	if now := mustRead(t, path); now != string(b) {
		t.Errorf("a conflicted save changed the state file")
	}
	rev2, err := plugins.SaveState(env, rev, plugins.State{})
	if err != nil || rev2 == rev {
		t.Fatalf("SaveState on the file's rev = %q, %v", rev2, err)
	}
}

// TestStateValidation checks the state's refusals and that a refused state writes no file.
func TestStateValidation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		state   plugins.State
		wantErr string
	}{
		{"invalid plugin name", plugins.State{Plugins: map[string]plugins.PluginState{"../x": {State: plugins.StateRunning}}}, "invalid plugin name"},
		{"negative pid", plugins.State{Plugins: map[string]plugins.PluginState{"a": {State: plugins.StateRunning, PID: -1}}}, "pid -1 is negative"},
		{"negative pgid", plugins.State{Plugins: map[string]plugins.PluginState{"a": {State: plugins.StateRunning, PGID: -2}}}, "pgid -2 is negative"},
		{"negative restarts", plugins.State{Plugins: map[string]plugins.PluginState{"a": {State: plugins.StateRunning, Restarts: -1}}}, "restarts -1 is negative"},
		{"unknown state", plugins.State{Plugins: map[string]plugins.PluginState{"a": {State: "sleeping"}}}, `state "sleeping" is not a plugin state`},
		{"empty state", plugins.State{Plugins: map[string]plugins.PluginState{"a": {}}}, "is not a plugin state"},
		{"reason over-long", plugins.State{Plugins: map[string]plugins.PluginState{"a": {State: plugins.StateCannotStart, Reason: strings.Repeat("r", 1001)}}}, "reason: too long"},
		{"path over-long", plugins.State{Path: strings.Repeat("p", 8193)}, "path: too long"},
		{"last line over-long", plugins.State{Plugins: map[string]plugins.PluginState{"a": {State: plugins.StateFailing, LastLine: strings.Repeat("l", 1001)}}}, "last_line: too long"},
		{"a note about a state without one", plugins.State{Noted: map[string]string{"a": plugins.StateRunning}}, `noted.a: "running" is not a state with a note`},
		{"version 2", plugins.State{Version: intPtr(2)}, "version 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			env := envWith(state)
			_, err := plugins.SaveState(env, plugins.AbsentRev, c.state)
			if !errors.Is(err, plugins.ErrInvalid) || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("SaveState error %v, want ErrInvalid containing %q", err, c.wantErr)
			}
			path, _ := plugins.StatePath(env)
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a refused save wrote %s (%v)", path, err)
			}
		})
	}
}

// TestStateReadErrors checks a malformed or unknown-shaped state file is refused.
func TestStateReadErrors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file, wantErr string
	}{
		{"bad JSON", `{"plugins":`, "not a JSON object"},
		{"not an object", `[]`, "not a JSON object"},
		{"unknown field", `{"version":1,"plugins":{"a":{"state":"running","bogus":2}}}`, "unknown field"},
		{"bad plugin name", `{"version":1,"plugins":{"A":{"state":"running"}}}`, "invalid plugin name"},
		{"bad state", `{"version":1,"plugins":{"a":{"state":"sleeping"}}}`, "is not a plugin state"},
		{"version 2", `{"version":2,"plugins":{}}`, "version 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			env := envWith(state)
			path, _ := plugins.StatePath(env)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := plugins.ReadState(env); err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("ReadState error %v, want one containing %q", err, c.wantErr)
			}
		})
	}
}

// TestStateWords checks the states are exactly docs/ui/plugins.md's eight and Describe words each one's reason.
func TestStateWords(t *testing.T) {
	t.Parallel()
	for _, state := range []string{
		plugins.StateRunning, plugins.StateRestarting, plugins.StateStopping, plugins.StateDisabled,
		plugins.StateNeedsSettings, plugins.StateCannotStart, plugins.StateFailing, plugins.StateChangedOnDisk,
	} {
		if !plugins.ValidState(state) {
			t.Errorf("ValidState(%q) = false, want true", state)
		}
	}
	if plugins.ValidState("stopped") || plugins.ValidState("") {
		t.Errorf("ValidState accepted a state outside the eight")
	}
	utc := time.UTC
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, utc)
	for _, c := range []struct {
		name       string
		p          plugins.PluginState
		wantState  string
		wantReason string
	}{
		{"running since today", plugins.PluginState{State: plugins.StateRunning, Since: time.Date(2026, 12, 18, 8, 2, 0, 0, utc)},
			plugins.StateRunning, "since 08:02 today"},
		{"running with restarts", plugins.PluginState{State: plugins.StateRunning, Since: time.Date(2026, 12, 18, 8, 2, 0, 0, utc), Restarts: 2},
			plugins.StateRunning, "since 08:02 today · 2 restarts"},
		{"running since yesterday", plugins.PluginState{State: plugins.StateRunning, Since: time.Date(2026, 12, 17, 22, 10, 0, 0, utc)},
			plugins.StateRunning, "since 22:10 yesterday"},
		{"running since an earlier day", plugins.PluginState{State: plugins.StateRunning, Since: time.Date(2026, 12, 15, 22, 10, 0, 0, utc)},
			plugins.StateRunning, "since 2026-12-15 22:10"},
		{"running with no since keeps its reason", plugins.PluginState{State: plugins.StateRunning, Reason: "started"},
			plugins.StateRunning, "started"},
		{"restarting after an exit", plugins.PluginState{
			State:     plugins.StateRestarting,
			LastExit:  &plugins.Exit{Code: 1, At: time.Date(2026, 12, 18, 12, 0, 0, 0, utc)},
			NextStart: time.Date(2026, 12, 18, 12, 0, 8, 0, utc),
		}, plugins.StateRestarting, "exit 1 at 12:00:00 · starts again in 8 s"},
		{"restarting before a first start", plugins.PluginState{
			State: plugins.StateRestarting, NextStart: time.Date(2026, 12, 18, 12, 0, 5, 0, utc),
		}, plugins.StateRestarting, "starting"},
		{"stopping has no reason", plugins.PluginState{State: plugins.StateStopping, Reason: "ignored"},
			plugins.StateStopping, ""},
		{"disabled has no reason", plugins.PluginState{State: plugins.StateDisabled, Reason: "ignored"},
			plugins.StateDisabled, ""},
		{"needs settings carries its reason", plugins.PluginState{State: plugins.StateNeedsSettings, Reason: "Chat id is not set"},
			plugins.StateNeedsSettings, "Chat id is not set"},
		{"cannot start carries its reason", plugins.PluginState{State: plugins.StateCannotStart, Reason: "bun is not on obor web's PATH"},
			plugins.StateCannotStart, "bun is not on obor web's PATH"},
		{"failing", plugins.PluginState{
			State: plugins.StateFailing, Restarts: 7,
			LastExit:  &plugins.Exit{Code: 1, At: time.Date(2026, 12, 18, 12, 0, 0, 0, utc)},
			NextStart: time.Date(2026, 12, 18, 12, 1, 0, 0, utc),
		}, plugins.StateFailing, "exit 1, 7 restarts · tries again every 60 s"},
		{"failing with one restart", plugins.PluginState{State: plugins.StateFailing, Restarts: 1},
			plugins.StateFailing, "1 restart · tries again every 60 s"},
		{"changed on disk carries its reason", plugins.PluginState{State: plugins.StateChangedOnDisk, Reason: "3 files differ from 3f9c2ab · not started"},
			plugins.StateChangedOnDisk, "3 files differ from 3f9c2ab · not started"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state, reason := c.p.Describe(now)
			if state != c.wantState || reason != c.wantReason {
				t.Errorf("Describe = (%q, %q), want (%q, %q)", state, reason, c.wantState, c.wantReason)
			}
		})
	}
}

// TestStateReasonWords checks the reason builders used for the states that carry an event's words.
func TestStateReasonWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		got  string
		want string
	}{
		{"needs settings none", plugins.NeedsSettingsReason(nil), ""},
		{"needs settings one", plugins.NeedsSettingsReason([]string{"Chat id"}), "Chat id is not set"},
		{"needs settings two", plugins.NeedsSettingsReason([]string{"Bot token", "Chat id"}), "Bot token and Chat id are not set"},
		{"needs settings three", plugins.NeedsSettingsReason([]string{"Bot token", "Chat id", "Web url"}), "Bot token, Chat id and one more"},
		{"refused setting one", plugins.RefusedSettingsReason([]string{"Chat id"}), "the stored value does not fit, enter it again: Chat id"},
		{"refused settings two", plugins.RefusedSettingsReason([]string{"A", "B"}), "the stored values do not fit, enter them again: A and B"},
		{"needs settings four", plugins.NeedsSettingsReason([]string{"A", "B", "C", "D"}), "A, B and 2 more"},
		{"missing program", plugins.MissingProgramReason("bun", plugins.WebPath), "bun is not on obor web's PATH"},
		{"terminal path notice, none recorded", plugins.TerminalPathNotice(false),
			"no PATH is recorded yet: obor web has not run, so the programs were checked on this terminal's PATH"},
		{"terminal path notice, recorded", plugins.TerminalPathNotice(true), ""},
		{"obor version", plugins.OborVersionReason("0.66.0", "0.64.0"), "it needs obor 0.66.0 or later; this is 0.64.0"},
		{"platform", plugins.PlatformReason([]string{"darwin", "linux"}, "windows"), "it runs only on darwin and linux; this is windows"},
		{"api numbers", plugins.APIReason(2, 1), "it needs plugin api 2; this obor speaks api 1"},
		{"no directory", plugins.NoDirectoryReason(), "its directory is not there"},
		{"manifest load", plugins.ManifestLoadReason(errors.New("bad \x1b[31mjson")), "obor-plugin.json does not load: bad json"},
		{"changed three files", plugins.ChangedOnDiskReason(3, "3f9c2ab12345"), "3 files differ from 3f9c2ab · not started"},
		{"changed one file", plugins.ChangedOnDiskReason(1, "3f9c2ab"), "1 file differs from 3f9c2ab · not started"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if c.got != c.want {
				t.Errorf("got %q, want %q", c.got, c.want)
			}
		})
	}
}

// TestNeedsOwnerAndOnSave: for every state, on and off, whether the plugin waits for its owner and what a save does.
func TestNeedsOwnerAndOnSave(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]struct {
		needs  bool
		onSave string
	}{
		plugins.StateRunning:       {false, plugins.OnSaveRestart},
		plugins.StateRestarting:    {false, plugins.OnSaveRestart},
		plugins.StateStopping:      {false, plugins.OnSaveRestart},
		plugins.StateDisabled:      {false, plugins.OnSaveRestart},
		plugins.StateNeedsSettings: {true, plugins.OnSaveStart},
		plugins.StateCannotStart:   {true, plugins.OnSaveRestart},
		plugins.StateFailing:       {true, plugins.OnSaveRestart},
		plugins.StateChangedOnDisk: {true, plugins.OnSaveRestart},
	} {
		p := plugins.PluginState{State: state}
		if needs, onSave := p.NeedsOwner(true), p.OnSave(true); needs != want.needs || onSave != want.onSave {
			t.Errorf("%s, on: needs the owner %v, a save does %q; want %v, %q", state, needs, onSave, want.needs, want.onSave)
		}
		if needs, onSave := p.NeedsOwner(false), p.OnSave(false); needs || onSave != "" {
			t.Errorf("%s, off: needs the owner %v, a save does %q; want neither", state, needs, onSave)
		}
	}
}
