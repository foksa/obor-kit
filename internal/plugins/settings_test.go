package plugins_test

import (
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

// TestParseSettings checks a settings object against the manifest: valid values of each type, missing keys
// allowed, an unknown key, wrong types, a number out of min/max and a choice outside its choices.
func TestParseSettings(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	v, err := plugins.ParseSettings(m, []byte(`{"token":"s3cr3t","name":"Alice","count":7,"on":false,"mode":"slow"}`))
	if err != nil {
		t.Fatalf("ParseSettings: %v", err)
	}
	if v["name"] != "Alice" || v["count"] != float64(7) || v["on"] != false || v["mode"] != "slow" {
		t.Errorf("values %+v", v)
	}
	token, ok := v["token"].(plugins.Secret)
	if !ok || token.String() != "set" || token.Reveal() != "s3cr3t" {
		t.Errorf("token = %#v, want a set Secret", v["token"])
	}
	// Missing keys are allowed: defaults and required checks come later.
	empty, err := plugins.ParseSettings(m, []byte(`{}`))
	if err != nil || len(empty) != 0 {
		t.Errorf("ParseSettings({}) = %+v, %v; want empty values", empty, err)
	}
	if _, err := plugins.ParseSettings(m, []byte(`{"bogus":"x"}`)); err == nil || !strings.Contains(err.Error(), `unknown setting "bogus"`) {
		t.Errorf("unknown key error %v", err)
	}
	for _, c := range []struct {
		name, data, wantErr string
	}{
		{"secret value of a wrong type", `{"token":123}`, "expected a secret string"},
		{"string value of a wrong type", `{"name":123}`, "expected a string"},
		{"number value of a wrong type", `{"count":"5"}`, "expected a number"},
		{"boolean value of a wrong type", `{"on":"true"}`, "expected a boolean"},
		{"choice value of a wrong type", `{"mode":1}`, "expected a string"},
		{"number below min", `{"count":0}`, "below min 1"},
		{"number above max", `{"count":11}`, "above max 10"},
		{"number at min", `{"count":1}`, ""},
		{"number at max", `{"count":10}`, ""},
		{"choice not among choices", `{"mode":"medium"}`, "not one of the choices"},
		{"JSON not an object", `[]`, "must be a JSON object"},
		{"JSON null", `null`, "must be a JSON object"},
		{"bad JSON", `{"name":`, "must be a JSON object"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, err := plugins.ParseSettings(m, []byte(c.data))
			if c.wantErr == "" {
				if err != nil {
					t.Errorf("ParseSettings error %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("ParseSettings error %v, want one containing %q", err, c.wantErr)
			}
			if strings.Contains(err.Error(), "123") && !strings.Contains(c.wantErr, "min") && !strings.Contains(c.wantErr, "max") {
				t.Errorf("error %q echoes the raw secret value", err)
			}
		})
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
	if err := plugins.CheckSettings(m, full); err != nil {
		t.Errorf("CheckSettings(full) = %v, want nil", err)
	}
	if err := plugins.CheckSettings(m, empty); !errors.Is(err, plugins.ErrInvalid) || !strings.Contains(err.Error(), "missing required settings: token, name") {
		t.Errorf("CheckSettings(empty) = %v, want ErrInvalid naming token and name", err)
	}
	if err := plugins.CheckSettings(m, plugins.Values{"token": plugins.NewSecret("s"), "name": "Alice", "count": float64(99)}); err == nil || !strings.Contains(err.Error(), "above max 10") {
		t.Errorf("CheckSettings(out of range) = %v, want above max", err)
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
			if err := plugins.CheckSettings(m, c.values); (err != nil) != c.missing {
				t.Errorf("CheckSettings = %v, want an error %v", err, c.missing)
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
// the secret stored there, a revision check, an invalid save and a final symlink refused.
func TestSettingsFile(t *testing.T) {
	t.Parallel()
	m := demoManifest(t)
	state := t.TempDir()
	env := envWith(state)
	if v, rev, err := plugins.ReadSettings(env, m); err != nil || rev != plugins.AbsentRev || len(v) != 0 {
		t.Fatalf("ReadSettings(no file) = %+v, %q, %v", v, rev, err)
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
	var onDisk map[string]any
	if err := json.Unmarshal(b, &onDisk); err != nil {
		t.Fatalf("settings file %s: %v", b, err)
	}
	if len(onDisk) != 2 || onDisk["token"] != "s3cr3t" || onDisk["name"] != "Alice" {
		t.Errorf("settings file %v, want only the given values, no defaults", onDisk)
	}
	for _, key := range []string{"count", "on", "mode"} {
		if _, ok := onDisk[key]; ok {
			t.Errorf("settings file has default %q: %v", key, onDisk)
		}
	}
	loaded, readRev, err := plugins.ReadSettings(env, m)
	if err != nil || readRev != rev {
		t.Fatalf("ReadSettings = %+v, %q, %v", loaded, readRev, err)
	}
	if len(loaded) != 2 {
		t.Errorf("ReadSettings values %+v, want only token and name", loaded)
	}
	if s, ok := loaded["token"].(plugins.Secret); !ok || s.Reveal() != "s3cr3t" {
		t.Errorf("ReadSettings values %+v", loaded)
	}
	if err := plugins.CheckSettings(m, loaded); err != nil {
		t.Errorf("CheckSettings(loaded) = %v, want nil", err)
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
	// Missing required settings may be saved (the owner fills them one at a time; CheckSettings gates a start).
	rev2, err := plugins.SaveSettings(env, m, config.Rev(before), plugins.Values{"name": "Alice"})
	if err != nil {
		t.Fatalf("SaveSettings with required missing: %v", err)
	}
	partial, _, err := plugins.ReadSettings(env, m)
	if err != nil {
		t.Fatal(err)
	}
	if got := plugins.MissingRequired(m, partial); strings.Join(got, ",") != "token" || rev2 != config.Rev([]byte(mustRead(t, path))) {
		t.Errorf("partial settings: missing %v, rev %q", got, rev2)
	}

	// A final symlink is refused and its target untouched.
	linkState := t.TempDir()
	linkEnv := envWith(linkState)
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
	state := t.TempDir()
	_, err := plugins.SaveSettings(envWith(state), m, plugins.AbsentRev, plugins.Values{"token": plugins.NewSecret(raw), "bogus": 1})
	if err == nil || strings.Contains(err.Error(), raw) {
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
	if _, err := plugins.SaveSettings(env, m, plugins.AbsentRev, plugins.Values{"token": plugins.NewSecret("s"), "name": "Alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.SaveList(env, plugins.AbsentRev, plugins.List{Plugins: []plugins.Entry{
		{Name: "demo", Source: "/src/demo", Linked: true, Enabled: true},
	}}); err != nil {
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
