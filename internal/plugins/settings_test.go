package plugins_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/config"
	"obor/internal/plugins"
	"obor/internal/project"
)

func envWith(state string) project.Env {
	return func(k string) (string, bool) {
		if k == "OBOR_STATE_HOME" {
			return state, true
		}
		return "", false
	}
}

// demoManifest is a manifest with one setting of each type for the settings tests.
func demoManifest(t *testing.T) plugins.Manifest {
	t.Helper()
	raw := `{"api":1,"name":"demo","version":"1.0.0","description":"Demo plugin",
		"run":{"command":["true"]},
		"settings":[
			{"key":"token","title":"Token","type":"secret","required":true},
			{"key":"name","title":"Name","type":"string","required":true},
			{"key":"count","title":"Count","type":"number","default":5,"min":1,"max":10},
			{"key":"on","title":"On","type":"boolean","default":true},
			{"key":"mode","title":"Mode","type":"choice","default":"fast","choices":[{"value":"fast","title":"Fast"},{"value":"slow","title":"Slow"}]}
		]}`
	m, warnings, err := plugins.ParseManifest([]byte(raw), "0.63.2")
	if err != nil || len(warnings) != 0 {
		t.Fatalf("ParseManifest = %+v, %q, %v", m, warnings, err)
	}
	return m
}

// listed makes the list one linked plugin, name: a plugin's settings are saved only while it is in the list.
func listed(t *testing.T, env project.Env, name string) {
	t.Helper()
	if _, err := plugins.UpdateList(env, func(l *plugins.List) error {
		l.Plugins = []plugins.Entry{{Name: name, Source: "/src/" + name, Linked: true, Enabled: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// storeSettings writes file as the settings file of m's plugin and returns its path.
func storeSettings(t *testing.T, env project.Env, m plugins.Manifest, file string) string {
	t.Helper()
	path, err := plugins.SettingsPath(env, m.Name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestParseValue checks one stored value against its setting: each type takes its own form only, a secret is taken from
// its object alone and that object by no other type, and no refusal holds the value.
func TestParseValue(t *testing.T) {
	t.Parallel()
	settings := map[string]plugins.Setting{}
	for _, s := range demoManifest(t).Settings {
		settings[s.Key] = s
	}
	const object = `{"secret":"hunter2"}`
	for _, c := range []struct {
		key, raw string
		want     any
		wantErr  string
	}{
		{"name", `"Alice"`, "Alice", ""},
		{"count", `1`, float64(1), ""},
		{"count", `10`, float64(10), ""},
		{"on", `false`, false, ""},
		{"mode", `"slow"`, "slow", ""},
		{"token", `"hunter2"`, nil, "expected a secret"},
		{"token", `31337`, nil, "expected a secret"},
		{"token", `null`, nil, "expected a secret"},
		{"token", `{}`, nil, "expected a secret"},
		{"token", `{"secret":null}`, nil, "expected a secret"},
		{"token", `{"secret":31337}`, nil, "expected a secret"},
		{"token", `{"secret":"hunter2","more":1}`, nil, "expected a secret"},
		{"name", object, nil, "expected a string"},
		{"count", object, nil, "expected a number"},
		{"on", object, nil, "expected a boolean"},
		{"mode", object, nil, "expected a string"},
		{"name", `31337`, nil, "expected a string"},
		{"count", `"5"`, nil, "expected a number"},
		{"count", `0`, nil, "below min 1"},
		{"count", `11`, nil, "above max 10"},
		{"on", `"true"`, nil, "expected a boolean"},
		{"mode", `"hunter2"`, nil, "not one of the choices"},
	} {
		got, err := plugins.ParseValue(settings[c.key], json.RawMessage(c.raw))
		if c.wantErr == "" {
			if err != nil || got != c.want {
				t.Errorf("%s %s = %v, %v; want %v", c.key, c.raw, got, err, c.want)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantErr) || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "31337") {
			t.Errorf("%s %s: error %v, want one with %q and without the value", c.key, c.raw, err, c.wantErr)
		}
	}
	for text, set := range map[string]bool{"hunter2": true, "": false} {
		got, err := plugins.ParseValue(settings["token"], json.RawMessage(`{"secret":"`+text+`"}`))
		if s, ok := got.(plugins.Secret); err != nil || !ok || s.Set() != set || s.Reveal() != text {
			t.Errorf("the secret %q = %#v, %v; want it, set %v", text, got, err, set)
		}
	}
}

// TestReadStored: a value the manifest refuses and a key it does not have hide no other value, and DropStaleSettings
// takes these out of the file and names them.
func TestReadStored(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	env := envWith(t.TempDir())
	listed(t, env, m.Name)
	path := storeSettings(t, env, m, `{"version":1,"values":{"token":"bare","name":{"secret":"hunter2"},"count":{"secret":"hunter2"},
		"on":{"secret":"hunter2"},"mode":"slow","gone":{"secret":"hunter2"}}}`)
	st, err := plugins.ReadStored(env, m)
	if err != nil || st.OtherForm || len(st.Values) != 1 || st.Values["mode"] != "slow" || len(st.Refused) != 4 ||
		strings.Join(st.Unknown, ",") != "gone" || st.Rev != config.Rev([]byte(mustRead(t, path))) {
		t.Fatalf("ReadStored = %+v, %v; want mode, four refused and gone unknown", st, err)
	}
	dropped, err := plugins.DropStaleSettings(env, m)
	if err != nil || strings.Join(dropped, ",") != "count,gone,name,on,token" {
		t.Errorf("DropStaleSettings = %q, %v; want every refused and unknown key", dropped, err)
	}
	if got := mustRead(t, path); strings.Contains(got, "hunter2") || strings.Contains(got, "bare") || !strings.Contains(got, `"mode": "slow"`) {
		t.Errorf("the file after the drop: %s; want mode alone", got)
	}
}

// TestReadStoredOtherForm: of a file that is no version 1 nothing is read but that it is one, a drop leaves it as it is,
// and a save on its revision replaces it. A file that is no JSON object is an error without its text.
func TestReadStoredOtherForm(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	for name, file := range map[string]string{
		"flat":                 `{"token":"hunter2","name":"hunter2"}`,
		"empty object":         `{}`,
		"another version":      `{"version":2,"values":{"token":{"secret":"hunter2"},"name":"hunter2"}}`,
		"no version":           `{"values":{"name":"hunter2"}}`,
		"no values":            `{"version":1}`,
		"values are no object": `{"version":1,"values":["hunter2"]}`,
		"null values":          `{"version":1,"values":null}`,
		"one key more":         `{"version":1,"values":{"name":"hunter2"},"name":"hunter2"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := envWith(t.TempDir())
			listed(t, env, m.Name)
			path := storeSettings(t, env, m, file)
			st, err := plugins.ReadStored(env, m)
			if err != nil || !st.OtherForm || len(st.Values)+len(st.Refused)+len(st.Unknown) != 0 || st.Rev != config.Rev([]byte(file)) {
				t.Fatalf("ReadStored = %+v, %v; want another form, its revision and nothing else", st, err)
			}
			if dropped, err := plugins.DropStaleSettings(env, m); err != nil || len(dropped) != 0 || mustRead(t, path) != file {
				t.Errorf("DropStaleSettings = %q, %v; want none and the file as it was", dropped, err)
			}
			if _, err := plugins.SaveSettings(env, m, st.Rev, plugins.Values{"name": "Alice"}); err != nil {
				t.Fatalf("SaveSettings over it: %v", err)
			}
			if st, err := plugins.ReadStored(env, m); err != nil || st.OtherForm || st.Values["name"] != "Alice" || strings.Contains(mustRead(t, path), "hunter2") {
				t.Errorf("after the save: %+v, %v; want the new values alone", st, err)
			}
		})
	}
	for _, file := range []string{`{"token":"hunter2"`, `["hunter2"]`, `null`, ``} {
		env := envWith(t.TempDir())
		path := storeSettings(t, env, m, file)
		if _, err := plugins.ReadStored(env, m); err == nil || !strings.Contains(err.Error(), path+": settings must be a JSON object") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: error %v, want the path and no value", file, err)
		}
	}
}

// TestSaveSettingsNeedsItsPlugin: a save for a plugin that is not in the list, or is being removed, is refused and makes
// no directory.
func TestSaveSettingsNeedsItsPlugin(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	values := plugins.Values{"token": plugins.NewSecret("hunter2"), "name": "Alice"}
	for name, c := range map[string]struct {
		entry plugins.Entry
		want  string
	}{
		"not listed":    {plugins.Entry{Name: "another", Source: "/src", Linked: true}, `no plugin named "demo"`},
		"being removed": {plugins.Entry{Name: "demo", Source: "/src", Linked: true, Removing: true}, `plugin "demo" is being removed`},
	} {
		env := envWith(t.TempDir())
		if _, err := plugins.UpdateList(env, func(l *plugins.List) error { l.Plugins = []plugins.Entry{c.entry}; return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := plugins.SaveSettings(env, m, plugins.AbsentRev, values); err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
		dir, err := plugins.PluginDir(env, m.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the refused save left %s (%v)", name, dir, err)
		}
		listed(t, env, m.Name)
		if _, err := plugins.SaveSettings(env, m, plugins.AbsentRev, values); err != nil {
			t.Errorf("%s: once it is listed: %v", name, err)
		}
	}
}

// TestSettingsAgainstManifest covers required settings, defaults, min/max, choice, an unknown key and the
// typed checks.
func TestSettingsAgainstManifest(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	empty := plugins.Values{}
	if got := plugins.MissingRequired(m, empty); strings.Join(got, ",") != "token,name" {
		t.Errorf("MissingRequired(empty) = %v, want [token name]", got)
	}
	if got := plugins.MissingRequired(m, plugins.Values{"token": plugins.NewSecret("s")}); strings.Join(got, ",") != "name" {
		t.Errorf("MissingRequired without name = %v, want [name]", got)
	}
	if got := plugins.MissingRequired(m, plugins.Values{"token": plugins.NewSecret("s"), "name": ""}); strings.Join(got, ",") != "name" {
		t.Errorf("MissingRequired with empty name = %v, want [name]", got)
	}
	full := plugins.Values{"token": plugins.NewSecret("s"), "name": "Alice"}
	if got := plugins.MissingRequired(m, full); len(got) != 0 {
		t.Errorf("MissingRequired(full) = %v, want none", got)
	}
	if err := plugins.ValidateSettings(m, full); err != nil {
		t.Errorf("ValidateSettings(full) = %v, want nil", err)
	}

	// Defaults fill only missing keys, leaving the input map untouched.
	got := plugins.ApplyDefaults(m, plugins.Values{"count": float64(8)})
	if got["count"] != float64(8) || got["on"] != true || got["mode"] != "fast" {
		t.Errorf("ApplyDefaults = %+v", got)
	}
	if len(plugins.ApplyDefaults(m, empty)) != 3 {
		t.Errorf("ApplyDefaults(empty) = %+v, want three defaults", plugins.ApplyDefaults(m, empty))
	}
	if len(empty) != 0 {
		t.Errorf("ApplyDefaults mutated its input: %+v", empty)
	}

	// ValidateSettings: unknown key, wrong secret type, number bounds, choice.
	for _, c := range []struct {
		name    string
		values  plugins.Values
		wantErr string
	}{
		{"unknown key", plugins.Values{"bogus": "x"}, `unknown setting "bogus"`},
		{"secret given as a plain string", plugins.Values{"token": "s3cr3t"}, "expected a secret value"},
		{"number below min", plugins.Values{"count": float64(0)}, "below min 1"},
		{"number above max", plugins.Values{"count": float64(11)}, "above max 10"},
		{"number not finite", plugins.Values{"count": math.NaN()}, "expected a number"},
		{"choice outside choices", plugins.Values{"mode": "medium"}, "not one of the choices"},
		{"string wrong type", plugins.Values{"name": true}, "expected a string"},
		{"boolean wrong type", plugins.Values{"on": "yes"}, "expected a boolean"},
		{"secret type string given", plugins.Values{"name": plugins.NewSecret("x")}, "expected a string"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := plugins.ValidateSettings(m, c.values)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("ValidateSettings error %v, want one containing %q", err, c.wantErr)
			}
			if c.name == "secret given as a plain string" && strings.Contains(err.Error(), "s3cr3t") {
				t.Errorf("error %q echoes the secret", err)
			}
		})
	}
}

// TestMissingRequiredDefaults checks a required setting's default counts as its value, and an empty default or an empty
// value over a default as missing.
func TestMissingRequiredDefaults(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, setting string
		values        plugins.Values
		missing       bool
	}{
		{"string default", `"type":"string","default":"x"`, nil, false},
		{"empty string default", `"type":"string","default":""`, nil, true},
		{"value over an empty default", `"type":"string","default":""`, plugins.Values{"k": "x"}, false},
		{"empty value over a default", `"type":"string","default":"x"`, plugins.Values{"k": ""}, true},
		{"secret default", `"type":"secret","default":"x"`, nil, false},
		{"empty secret default", `"type":"secret","default":""`, nil, true},
		{"empty secret over a default", `"type":"secret","default":"x"`, plugins.Values{"k": plugins.NewSecret("")}, true},
		{"number default zero", `"type":"number","default":0`, nil, false},
		{"boolean default false", `"type":"boolean","default":false`, nil, false},
		{"number without a default", `"type":"number"`, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m, _, err := plugins.ParseManifest([]byte(`{"api":1,"name":"demo","version":"1","description":"Demo",
				"run":{"command":["true"]},"settings":[{"key":"k","title":"K","required":true,`+c.setting+`}]}`), "0.63.2")
			if err != nil {
				t.Fatal(err)
			}
			if got := plugins.MissingRequired(m, c.values); (len(got) == 1 && got[0] == "k") != c.missing || len(got) > 1 {
				t.Errorf("MissingRequired = %v, want missing %v", got, c.missing)
			}
		})
	}
}

// TestSecretNeverPrints checks the Secret type and Values in every format verb and in JSON for output.
func TestSecretNeverPrints(t *testing.T) {
	t.Parallel()
	const raw = "top-secret-token"
	s := plugins.NewSecret(raw)
	if !s.Set() || s.String() != "set" {
		t.Fatalf("secret = %v (set %v)", s, s.Set())
	}
	for _, verb := range []string{"%v", "%s", "%q", "%+v", "%#v", "%x", "%X", "%d", "%10s", "%p"} {
		got := fmt.Sprintf(verb, s)
		if strings.Contains(got, raw) {
			t.Errorf("Sprintf(%q, secret) = %q leaks the secret", verb, got)
		}
		if !strings.Contains(got, "set") {
			t.Errorf("Sprintf(%q, secret) = %q, want set", verb, got)
		}
	}
	empty := plugins.NewSecret("")
	if empty.Set() || empty.String() != "not set" || fmt.Sprintf("%v", empty) != "not set" {
		t.Errorf("empty secret prints %q", fmt.Sprintf("%v", empty))
	}
	if got, _ := json.Marshal(s); string(got) != `"set"` {
		t.Errorf("MarshalJSON(secret) = %s, want \"set\"", got)
	}
	if got, _ := json.Marshal(empty); string(got) != `"not set"` {
		t.Errorf("MarshalJSON(empty secret) = %s, want \"not set\"", got)
	}
	if got := fmt.Sprintf("%+v", struct{ Token plugins.Secret }{s}); strings.Contains(got, raw) || !strings.Contains(got, "set") {
		t.Errorf("secret in a struct prints %q", got)
	}

	values := plugins.Values{"token": s, "name": "Alice"}
	for _, verb := range []string{"%v", "%s", "%q", "%+v", "%#v", "%x"} {
		got := fmt.Sprintf(verb, values)
		if strings.Contains(got, raw) {
			t.Errorf("Sprintf(%q, values) = %q leaks the secret", verb, got)
		}
		if !strings.Contains(got, "set") || !strings.Contains(got, "Alice") {
			t.Errorf("Sprintf(%q, values) = %q, want set and Alice", verb, got)
		}
	}
	b, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), raw) || !strings.Contains(string(b), `"set"`) || !strings.Contains(string(b), `"Alice"`) {
		t.Errorf("MarshalJSON(values) = %s, want the secret as \"set\"", b)
	}
}

// TestSettingsFile covers reading and saving a plugin's settings: only the given values in the file and no defaults,
// the secret stored as an object, a revision check, an invalid save and a final symlink refused.
func TestSettingsFile(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	state := t.TempDir()
	env := envWith(state)
	listed(t, env, m.Name)
	if st, err := plugins.ReadStored(env, m); err != nil || st.Rev != plugins.AbsentRev || len(st.Values) != 0 || st.OtherForm {
		t.Fatalf("ReadStored(no file) = %+v, %v", st, err)
	}

	full := plugins.Values{"token": plugins.NewSecret("s3cr3t"), "name": "Alice"}
	rev, err := plugins.SaveSettings(env, m, plugins.AbsentRev, full)
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	path, err := plugins.SettingsPath(env, m.Name)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rev != config.Rev(b) {
		t.Errorf("SaveSettings rev %q, want the file's %q", rev, config.Rev(b))
	}
	var onDisk bytes.Buffer
	if err := json.Compact(&onDisk, b); err != nil {
		t.Fatalf("settings file %s: %v", b, err)
	}
	if want := `{"version":1,"values":{"name":"Alice","token":{"secret":"s3cr3t"}}}`; onDisk.String() != want {
		t.Errorf("settings file %s, want %s: only the given values, no defaults", onDisk.String(), want)
	}
	loaded, err := plugins.ReadStored(env, m)
	if err != nil || loaded.Rev != rev || len(loaded.Values) != 2 || len(loaded.Refused)+len(loaded.Unknown) != 0 {
		t.Fatalf("ReadStored = %+v, %v; want only token and name", loaded, err)
	}
	if s, ok := loaded.Values["token"].(plugins.Secret); !ok || s.Reveal() != "s3cr3t" || loaded.Values["name"] != "Alice" {
		t.Errorf("ReadStored values %+v", loaded.Values)
	}

	// Stale base conflicts, unwritten.
	_, err = plugins.SaveSettings(env, m, plugins.AbsentRev, plugins.Values{"token": plugins.NewSecret("other"), "name": "Bob"})
	if !errors.Is(err, plugins.ErrConflict) {
		t.Errorf("stale base error %v, want ErrConflict", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(b) {
		t.Errorf("a conflicted save changed the file")
	}
	// The file's own rev saves over it.
	if _, err := plugins.SaveSettings(env, m, rev, plugins.Values{"token": plugins.NewSecret("other"), "name": "Bob"}); err != nil {
		t.Fatalf("SaveSettings with the file's rev: %v", err)
	}

	// An unknown key is refused (ErrInvalid) and writes nothing.
	before, _ := os.ReadFile(path)
	if _, err := plugins.SaveSettings(env, m, config.Rev(before), plugins.Values{"bogus": "x"}); !errors.Is(err, plugins.ErrInvalid) {
		t.Errorf("unknown key save error %v, want ErrInvalid", err)
	}
	if now, _ := os.ReadFile(path); string(now) != string(before) {
		t.Errorf("an invalid save changed the file")
	}
	// Missing required settings may be saved (the owner fills them one at a time; MissingRequired gates a start).
	rev2, err := plugins.SaveSettings(env, m, config.Rev(before), plugins.Values{"name": "Alice"})
	if err != nil {
		t.Fatalf("SaveSettings with required missing: %v", err)
	}
	partial, err := plugins.ReadStored(env, m)
	if err != nil {
		t.Fatal(err)
	}
	if got := plugins.MissingRequired(m, partial.Values); strings.Join(got, ",") != "token" || rev2 != config.Rev([]byte(mustRead(t, path))) {
		t.Errorf("partial settings: missing %v, rev %q", got, rev2)
	}

	// A final symlink is refused and its target untouched.
	linkState := t.TempDir()
	linkEnv := envWith(linkState)
	listed(t, linkEnv, m.Name)
	linkPath, _ := plugins.SettingsPath(linkEnv, m.Name)
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(linkState, "target.json")
	if err := os.WriteFile(target, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, linkPath); err != nil {
		t.Fatal(err)
	}
	_, err = plugins.SaveSettings(linkEnv, m, config.Rev([]byte("{}\n")), full)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlink save error %v, want a symlink refusal", err)
	}
	if got := mustRead(t, target); got != "{}\n" {
		t.Errorf("symlink target changed to %q", got)
	}
}

// TestSettingsErrorsNeverCarryASecret checks validation and save errors do not print a secret value.
func TestSettingsErrorsNeverCarryASecret(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	const raw = "leaky-secret-value"
	if err := plugins.ValidateSettings(m, plugins.Values{"token": raw}); err == nil || strings.Contains(err.Error(), raw) {
		t.Errorf("ValidateSettings error %v leaks or misses the type refusal", err)
	}
	env := envWith(t.TempDir())
	listed(t, env, m.Name)
	_, err := plugins.SaveSettings(env, m, plugins.AbsentRev, plugins.Values{"token": plugins.NewSecret(raw), "bogus": 1})
	if !errors.Is(err, plugins.ErrInvalid) || strings.Contains(err.Error(), raw) {
		t.Errorf("SaveSettings error %v leaks the secret", err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestFileModes checks the settings, list and state files are 0600 and their directories 0700.
func TestFileModes(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	state := t.TempDir()
	env := envWith(state)
	listed(t, env, m.Name)
	if _, err := plugins.SaveSettings(env, m, plugins.AbsentRev, plugins.Values{"token": plugins.NewSecret("s"), "name": "Alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Plugins: map[string]plugins.PluginState{
		"demo": {PID: 42, PGID: 42, State: plugins.StateRunning},
	}}); err != nil {
		t.Fatal(err)
	}
	settingsPath, _ := plugins.SettingsPath(env, m.Name)
	listPath, _ := plugins.ListPath(env)
	statePath, _ := plugins.StatePath(env)
	pluginDir, _ := plugins.PluginDir(env, m.Name)
	pluginsDir, _ := plugins.PluginsDir(env)
	for _, c := range []struct {
		name string
		path string
		mode os.FileMode
	}{
		{"settings file", settingsPath, 0o600},
		{"list file", listPath, 0o600},
		{"state file", statePath, 0o600},
		{"plugin directory", pluginDir, 0o700},
		{"plugins directory", pluginsDir, 0o700},
	} {
		fi, err := os.Stat(c.path)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if fi.Mode().Perm() != c.mode {
			t.Errorf("%s mode %o, want %o", c.name, fi.Mode().Perm(), c.mode)
		}
	}
}
