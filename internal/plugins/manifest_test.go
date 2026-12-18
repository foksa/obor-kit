package plugins_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/plugins"
)

// baseManifest is a valid obor-plugin.json with every manifest key and every setting type, as values to mutate.
func baseManifest() map[string]any {
	return map[string]any{
		"api":         1,
		"name":        "demo-plugin",
		"version":     "1.0.0",
		"description": "An agent's wait on the owner, as a chat message",
		"min_obor":    "0.60.0",
		"platforms":   []any{"darwin", "linux"},
		"run":         map[string]any{"command": []any{"bun", "run", "main.ts"}},
		"needs": map[string]any{
			"programs": []any{"bun"},
			"network":  []any{"api.example.org"},
			"obor":     []any{"events --all"},
		},
		"settings": []any{
			map[string]any{"key": "bot_token", "title": "Bot token", "type": "secret", "required": true, "description": "From @BotFather", "default": "initial-token"},
			map[string]any{"key": "chat_id", "title": "Chat id", "type": "string", "required": true},
			map[string]any{"key": "web_url", "title": "web url", "type": "string", "required": true, "default": "http://localhost"},
			map[string]any{"key": "push_after_min", "title": "Minutes a wait stands before its push", "type": "number", "default": 5, "min": 1, "max": 60},
			map[string]any{"key": "notify", "title": "Notify", "type": "boolean", "default": true},
			map[string]any{"key": "mode", "title": "Mode", "type": "choice", "default": "a", "choices": []any{
				map[string]any{"value": "a", "title": "A"},
				map[string]any{"value": "b", "title": "B"},
			}},
		},
	}
}

func manifestJSON(t *testing.T, m map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// settingsOf returns the settings list of m for mutations.
func settingsOf(m map[string]any) []any { return m["settings"].([]any) }

func settingAt(m map[string]any, i int) map[string]any {
	return settingsOf(m)[i].(map[string]any)
}

// TestParseManifest is the manifest table: every key valid, missing and of a wrong type; hostile names and over-long
// strings; out-of-bounds counts and sizes; api and min_obor refusals naming both numbers. TestManifestStrings has the
// escape sequences, per string position.
func TestParseManifest(t *testing.T) {
	t.Parallel()
	repeat := func(s string, n int) string { return strings.Repeat(s, n) }
	for _, c := range []struct {
		name      string
		raw       string
		version   string
		mut       func(map[string]any)
		wantErr   string
		wantWarns []string
		check     func(t *testing.T, m plugins.Manifest)
	}{
		{name: "the full manifest parses",
			check: func(t *testing.T, m plugins.Manifest) {
				if m.API != 1 || m.Name != "demo-plugin" || m.Version != "1.0.0" ||
					m.Description != "An agent's wait on the owner, as a chat message" || m.MinObor != "0.60.0" {
					t.Errorf("manifest = %+v", m)
				}
				if strings.Join(m.Platforms, ",") != "darwin,linux" {
					t.Errorf("platforms %v", m.Platforms)
				}
				if strings.Join(m.Run.Command, " ") != "bun run main.ts" {
					t.Errorf("run.command %v", m.Run.Command)
				}
				if len(m.Needs.Programs) != 1 || m.Needs.Programs[0] != "bun" ||
					len(m.Needs.Network) != 1 || m.Needs.Network[0] != "api.example.org" ||
					len(m.Needs.Obor) != 1 || m.Needs.Obor[0] != "events --all" {
					t.Errorf("needs %+v", m.Needs)
				}
				if len(m.Settings) != 6 {
					t.Fatalf("settings %d, want 6", len(m.Settings))
				}
				secret := m.Settings[0]
				if secret.Key != "bot_token" || secret.Type != plugins.TypeSecret || !secret.Required || secret.Description != "From @BotFather" {
					t.Errorf("secret setting %+v", secret)
				}
				num := m.Settings[3]
				if got, ok := num.Default.(float64); !ok || got != 5 || num.Min == nil || *num.Min != 1 || num.Max == nil || *num.Max != 60 {
					t.Errorf("number setting %+v", num)
				}
				if num.Title != "Minutes a wait stands before its push" {
					t.Errorf("number title %q", num.Title)
				}
				boolean := m.Settings[4]
				if got, ok := boolean.Default.(bool); !ok || !got {
					t.Errorf("boolean setting %+v", boolean)
				}
				choice := m.Settings[5]
				if choice.Type != plugins.TypeChoice || len(choice.Choices) != 2 || choice.Choices[0] != (plugins.Choice{Value: "a", Title: "A"}) || choice.Default != "a" {
					t.Errorf("choice setting %+v", choice)
				}
			}},
		{name: "a minimal manifest: optional keys absent",
			mut: func(m map[string]any) {
				for _, k := range []string{"min_obor", "platforms", "needs", "settings"} {
					delete(m, k)
				}
			},
			check: func(t *testing.T, m plugins.Manifest) {
				if m.MinObor != "" || m.Platforms != nil || len(m.Needs.Programs) != 0 || m.Settings != nil {
					t.Errorf("optional fields %+v", m)
				}
			}},
		{name: "min_obor equal to this obor is valid", mut: func(m map[string]any) { m["min_obor"] = "0.63.2" }},
		{name: "min_obor with a suffix is valid", mut: func(m map[string]any) { m["min_obor"] = "0.63.2-rc1" }},
		{name: "min_obor of the next release on a dev build is valid", version: "v0.63.2-dev+abc1234",
			mut: func(m map[string]any) { m["min_obor"] = "0.64.0" }},
		{name: "min_obor of the next release on a dirty dev build is valid", version: "v0.63.2-dev+abc1234-dirty",
			mut: func(m map[string]any) { m["min_obor"] = "0.64.0" }},
		{name: "min_obor equal to a release build is valid", version: "0.64.0",
			mut: func(m map[string]any) { m["min_obor"] = "0.64.0" }},
		{name: "platforms darwin only is valid", mut: func(m map[string]any) { m["platforms"] = []any{"darwin"} }},
		{name: "settings and needs absent are valid", mut: func(m map[string]any) {
			delete(m, "settings")
			delete(m, "needs")
		}},
		{name: "settings empty list is valid", mut: func(m map[string]any) { m["settings"] = []any{} }},
		{name: "needs empty lists are valid", mut: func(m map[string]any) {
			m["needs"] = map[string]any{"programs": []any{}, "network": []any{}, "obor": []any{}}
		}},

		// Missing keys.
		{name: "api missing", mut: func(m map[string]any) { delete(m, "api") }, wantErr: "api is required"},
		{name: "name missing", mut: func(m map[string]any) { delete(m, "name") }, wantErr: "name is required"},
		{name: "version missing", mut: func(m map[string]any) { delete(m, "version") }, wantErr: "version is required"},
		{name: "description missing", mut: func(m map[string]any) { delete(m, "description") }, wantErr: "description is required"},
		{name: "run missing", mut: func(m map[string]any) { delete(m, "run") }, wantErr: "run is required"},
		{name: "run.command missing", mut: func(m map[string]any) { m["run"] = map[string]any{} }, wantErr: "run.command: required"},
		{name: "setting key missing", mut: func(m map[string]any) { delete(settingAt(m, 0), "key") }, wantErr: "key: required"},
		{name: "setting title missing", mut: func(m map[string]any) { delete(settingAt(m, 0), "title") }, wantErr: "title: required"},
		{name: "setting type missing", mut: func(m map[string]any) { delete(settingAt(m, 0), "type") }, wantErr: "type: required"},
		{name: "choice setting without choices", mut: func(m map[string]any) { delete(settingAt(m, 5), "choices") }, wantErr: "requires choices"},

		// Wrong types.
		{name: "api of a wrong type", mut: func(m map[string]any) { m["api"] = "1" }, wantErr: "api: expected a number"},
		{name: "api fractional", mut: func(m map[string]any) { m["api"] = 1.5 }, wantErr: "api: expected a whole number"},
		{name: "name of a wrong type", mut: func(m map[string]any) { m["name"] = 7 }, wantErr: "name: expected a string"},
		{name: "version of a wrong type", mut: func(m map[string]any) { m["version"] = true }, wantErr: "version: expected a string"},
		{name: "description of a wrong type", mut: func(m map[string]any) { m["description"] = []any{"x"} }, wantErr: "description: expected a string"},
		{name: "min_obor of a wrong type", mut: func(m map[string]any) { m["min_obor"] = 1 }, wantErr: "min_obor: expected a string"},
		{name: "min_obor malformed", mut: func(m map[string]any) { m["min_obor"] = "next" }, wantErr: "min_obor: not a dotted version"},
		{name: "platforms of a wrong type", mut: func(m map[string]any) { m["platforms"] = "darwin" }, wantErr: "platforms: expected a list of strings"},
		{name: "run of a wrong type", mut: func(m map[string]any) { m["run"] = "bun run main.ts" }, wantErr: "run: expected an object"},
		{name: "run.command of a wrong type", mut: func(m map[string]any) { m["run"] = map[string]any{"command": "bun"} }, wantErr: "run.command: expected a list of strings"},
		{name: "run.command item of a wrong type", mut: func(m map[string]any) { m["run"] = map[string]any{"command": []any{"bun", 2}} }, wantErr: "run.command[1]: expected a string"},
		{name: "run.command item null", mut: func(m map[string]any) { m["run"] = map[string]any{"command": []any{"bun", nil}} }, wantErr: "run.command[1]: expected a string"},
		{name: "needs of a wrong type", mut: func(m map[string]any) { m["needs"] = []any{"bun"} }, wantErr: "needs: expected an object"},
		{name: "needs.programs of a wrong type", mut: func(m map[string]any) {
			m["needs"].(map[string]any)["programs"] = "bun"
		}, wantErr: "needs.programs: expected a list of strings"},
		{name: "settings of a wrong type", mut: func(m map[string]any) { m["settings"] = map[string]any{} }, wantErr: "settings: expected a list"},
		{name: "setting of a wrong type", mut: func(m map[string]any) { settingsOf(m)[0] = "x" }, wantErr: "settings[0]: expected an object"},
		{name: "setting required of a wrong type", mut: func(m map[string]any) { settingAt(m, 0)["required"] = "yes" }, wantErr: "required: expected a boolean"},
		{name: "setting min of a wrong type", mut: func(m map[string]any) { settingAt(m, 3)["min"] = "1" }, wantErr: "min: expected a number"},
		{name: "setting max of a wrong type", mut: func(m map[string]any) { settingAt(m, 3)["max"] = true }, wantErr: "max: expected a number"},
		{name: "setting default of a wrong type", mut: func(m map[string]any) { settingAt(m, 3)["default"] = "five" }, wantErr: "default: expected a number"},
		{name: "setting type unknown", mut: func(m map[string]any) { settingAt(m, 0)["type"] = "color" }, wantErr: "settings[0].type: not one of string, secret, number, boolean, choice"},
		{name: "setting choices of a wrong type", mut: func(m map[string]any) { settingAt(m, 5)["choices"] = "a" }, wantErr: "choices: expected a list"},
		{name: "choice of a wrong type", mut: func(m map[string]any) {
			settingAt(m, 5)["choices"] = []any{map[string]any{"value": 1, "title": "A"}}
		}, wantErr: "choices[0].value: expected a string"},
		{name: "choice title missing", mut: func(m map[string]any) {
			settingAt(m, 5)["choices"] = []any{map[string]any{"value": "a"}}
		}, wantErr: "choices[0].title: required"},
		{name: "choices on a string setting", mut: func(m map[string]any) {
			settingAt(m, 1)["choices"] = []any{map[string]any{"value": "a", "title": "A"}}
		}, wantErr: "only a choice setting takes choices"},
		{name: "min on a string setting", mut: func(m map[string]any) { settingAt(m, 1)["min"] = 1 }, wantErr: "only a number setting takes min"},
		{name: "max on a boolean setting", mut: func(m map[string]any) { settingAt(m, 4)["max"] = 1 }, wantErr: "only a number setting takes max"},

		// API and min_obor refusals name both numbers.
		{name: "unknown api names both numbers", mut: func(m map[string]any) { m["api"] = 2 },
			wantErr: "api 2 is not supported (this obor speaks api 1)"},
		{name: "api zero names both numbers", mut: func(m map[string]any) { m["api"] = 0 },
			wantErr: "api 0 is not supported (this obor speaks api 1)"},
		{name: "min_obor of the next release on a release build is refused", version: "v0.63.2",
			mut:     func(m map[string]any) { m["min_obor"] = "0.64.0" },
			wantErr: "min_obor 0.64.0 is newer than this obor v0.63.2"},
		{name: "too new min_obor names both numbers", mut: func(m map[string]any) { m["min_obor"] = "0.99.0" },
			wantErr: "min_obor 0.99.0 is newer than this obor 0.63.2"},
		{name: "too new min_obor against a stamped version", version: "v0.63.2-dev+21242f62",
			mut:     func(m map[string]any) { m["min_obor"] = "0.99.0" },
			wantErr: "min_obor 0.99.0 is newer than this obor v0.63.2-dev+21242f62"},
		{name: "unknown api is refused before a changed shape",
			mut: func(m map[string]any) {
				m["api"] = 2
				for i := range 65 {
					m["new"+repeat("x", i)] = 1
				}
				m["run"] = []any{"x"}
			},
			wantErr: "api 2 is not supported (this obor speaks api 1)"},
		{name: "too new min_obor is refused before a changed shape",
			version: "0.64.0",
			mut: func(m map[string]any) {
				m["min_obor"] = "9.0.0"
				m["settings"] = []any{map[string]any{"key": "k", "title": "t", "type": "list"}}
			},
			wantErr: "min_obor 9.0.0 is newer than this obor 0.64.0"},

		// Hostile names.
		{name: "name with a parent path", mut: func(m map[string]any) { m["name"] = "../evil" }, wantErr: "name is invalid: must match [a-z0-9][a-z0-9-]*"},
		{name: "name with a slash", mut: func(m map[string]any) { m["name"] = "a/b" }, wantErr: "is invalid"},
		{name: "name with uppercase", mut: func(m map[string]any) { m["name"] = "Evil" }, wantErr: "is invalid"},
		{name: "name with a space", mut: func(m map[string]any) { m["name"] = "evil name" }, wantErr: "is invalid"},
		{name: "name empty", mut: func(m map[string]any) { m["name"] = "" }, wantErr: "is invalid"},
		{name: "name over-long", mut: func(m map[string]any) { m["name"] = repeat("a", 65) }, wantErr: "name: too long"},

		// Unknown keys are warnings and the known keys apply.
		{name: "unknown keys warn and known keys apply",
			mut: func(m map[string]any) {
				m["bogus"] = 1
				m["run"].(map[string]any)["bogus"] = true
				m["needs"].(map[string]any)["bogus"] = []any{}
				settingAt(m, 0)["bogus"] = "x"
				choices := settingAt(m, 5)["choices"].([]any)
				choices[0].(map[string]any)["bogus"] = "y"
			},
			wantWarns: []string{
				`unknown key "bogus" ignored`,
				`unknown key "needs.bogus" ignored`,
				`unknown key "run.bogus" ignored`,
				`unknown key "settings[0].bogus" ignored`,
				`unknown key "settings[5].choices[0].bogus" ignored`,
			},
			check: func(t *testing.T, m plugins.Manifest) {
				if m.Name != "demo-plugin" || len(m.Settings) != 6 {
					t.Errorf("known keys did not apply: %+v", m)
				}
			}},

		// Out-of-bounds counts and lengths.
		{name: "version over-long", mut: func(m map[string]any) { m["version"] = repeat("1", 65) }, wantErr: "version: too long"},
		{name: "description over-long", mut: func(m map[string]any) { m["description"] = repeat("a", 513) }, wantErr: "description: too long"},
		{name: "platform count over bound", mut: func(m map[string]any) {
			m["platforms"] = []any{"darwin", "linux", "darwin", "linux", "darwin", "linux", "darwin", "linux", "darwin"}
		}, wantErr: "platforms: too many items"},
		{name: "platform unknown", mut: func(m map[string]any) { m["platforms"] = []any{"windows"} }, wantErr: "platforms[0]: not one of darwin, linux"},
		{name: "platform duplicate", mut: func(m map[string]any) { m["platforms"] = []any{"darwin", "darwin"} }, wantErr: "platforms[1]: duplicate platform"},
		{name: "platforms empty", mut: func(m map[string]any) { m["platforms"] = []any{} }, wantErr: "platforms: expected a non-empty list"},
		{name: "run.command empty", mut: func(m map[string]any) { m["run"] = map[string]any{"command": []any{}} }, wantErr: "run.command: expected a non-empty argv"},
		{name: "run.command empty argument", mut: func(m map[string]any) { m["run"] = map[string]any{"command": []any{"bun", ""}} }, wantErr: "run.command[1]: expected a non-empty string"},
		{name: "run.command too many arguments", mut: func(m map[string]any) {
			args := make([]any, 65)
			for i := range args {
				args[i] = "a"
			}
			m["run"] = map[string]any{"command": args}
		}, wantErr: "run.command: too many items"},
		{name: "run.command argument over-long", mut: func(m map[string]any) {
			m["run"] = map[string]any{"command": []any{"bun", repeat("a", 1025)}}
		}, wantErr: "run.command[1]: too long"},
		{name: "need item over-long", mut: func(m map[string]any) {
			m["needs"].(map[string]any)["programs"] = []any{repeat("b", 257)}
		}, wantErr: "needs.programs[0]: too long"},
		{name: "need list too long", mut: func(m map[string]any) {
			list := make([]any, 65)
			for i := range list {
				list[i] = "bun"
			}
			m["needs"].(map[string]any)["programs"] = list
		}, wantErr: "needs.programs: too many items"},
		{name: "need item empty", mut: func(m map[string]any) {
			m["needs"].(map[string]any)["programs"] = []any{""}
		}, wantErr: "needs.programs[0]: expected a non-empty string"},
		{name: "too many settings", mut: func(m map[string]any) {
			list := make([]any, 65)
			for i := range list {
				list[i] = map[string]any{
					"key":   "k" + string(rune('a'+i%26)) + repeat("z", i/26),
					"title": "T",
					"type":  "string",
				}
			}
			m["settings"] = list
		}, wantErr: "settings: too many settings (65, limit 64)"},
		{name: "too many choices", mut: func(m map[string]any) {
			cs := make([]any, 65)
			for i := range cs {
				cs[i] = map[string]any{"value": "v" + repeat("x", i), "title": "T"}
			}
			settingAt(m, 5)["choices"] = cs
		}, wantErr: "choices: too many choices"},
		{name: "duplicate setting key", mut: func(m map[string]any) {
			settingAt(m, 1)["key"] = "bot_token"
		}, wantErr: "settings[1].key: duplicate key"},
		{name: "duplicate choice value", mut: func(m map[string]any) {
			settingAt(m, 5)["choices"] = []any{
				map[string]any{"value": "a", "title": "A"},
				map[string]any{"value": "a", "title": "B"},
			}
		}, wantErr: "settings[5].choices[1].value: duplicate value"},
		{name: "setting key over-long", mut: func(m map[string]any) { settingAt(m, 0)["key"] = repeat("k", 65) }, wantErr: "settings[0].key: too long"},
		{name: "setting key with hostile characters", mut: func(m map[string]any) { settingAt(m, 0)["key"] = "a b" }, wantErr: "key: expected a key matching"},
		{name: "setting title over-long", mut: func(m map[string]any) { settingAt(m, 0)["title"] = repeat("t", 201) }, wantErr: "title: too long"},
		{name: "setting title empty after cleaning", mut: func(m map[string]any) { settingAt(m, 0)["title"] = "\x1b[31m" }, wantErr: "title: required"},
		{name: "setting description over-long", mut: func(m map[string]any) { settingAt(m, 0)["description"] = repeat("d", 1001) }, wantErr: "description: too long"},
		{name: "min greater than max", mut: func(m map[string]any) {
			settingAt(m, 3)["min"] = 5
			settingAt(m, 3)["max"] = 1
		}, wantErr: "min 5 is greater than max 1"},
		{name: "number default below min", mut: func(m map[string]any) { settingAt(m, 3)["min"] = 10 }, wantErr: "default: below min 10"},
		{name: "number default above max", mut: func(m map[string]any) { settingAt(m, 3)["max"] = 1 }, wantErr: "default: above max 1"},
		{name: "choice default not among choices", mut: func(m map[string]any) { settingAt(m, 5)["default"] = "c" }, wantErr: "default: not one of the choices"},
		{name: "invalid JSON", raw: `{"api":1,`, wantErr: "not valid JSON"},
		{name: "JSON not an object", raw: `[]`, wantErr: "manifest: expected an object"},
		{name: "manifest over the size bound", raw: `{"api":1,"bogus":"` + repeat("x", 70000) + `"}`, wantErr: "manifest is too large"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			raw := c.raw
			if raw == "" {
				m := baseManifest()
				if c.mut != nil {
					c.mut(m)
				}
				raw = string(manifestJSON(t, m))
			}
			version := c.version
			if version == "" {
				version = "0.63.2"
			}
			got, warns, err := plugins.ParseManifest([]byte(raw), version)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("ParseManifest error = %v, want one containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseManifest: %v", err)
			}
			if len(warns) != len(c.wantWarns) {
				t.Fatalf("warnings %q, want %q", warns, c.wantWarns)
			}
			for i := range warns {
				if warns[i] != c.wantWarns[i] {
					t.Errorf("warning %d %q, want %q", i, warns[i], c.wantWarns[i])
				}
			}
			if c.check != nil {
				c.check(t, got)
			}
		})
	}
}

// TestClean removes control characters, ANSI escape sequences and bidirectional overrides.
func TestClean(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, in, want string
	}{
		{"plain text", "hello world", "hello world"},
		{"C0, DEL and C1 controls", "a\n\tb\r\x00c\x7f\u0085d", "abcd"},
		{"CSI colors", "\x1b[31mred\x1b[0m", "red"},
		{"OSC title", "\x1b]0;evil title\x07safe", "safe"},
		{"OSC terminated by ST", "\x1b]2;title\x1b\\after", "after"},
		{"DCS", "\x1bPq#0;1\x1b\\ok", "ok"},
		{"C1 CSI", "\u009b31mred", "red"},
		{"unterminated CSI keeps the text after its introducer", "ok \x1b[12;3", "ok 12;3"},
		{"unterminated C1 CSI keeps the text after its introducer", "ok \u009b12;3", "ok 12;3"},
		{"unterminated OSC keeps the text after its introducer", "ok \x1b]title;evil", "ok title;evil"},
		{"U+009C ends a string", "\x1b]0;title\u009cvisible", "visible"},
		{"bidi overrides and marks", "\u202eabc\u202c\u2066def\u2069\u200f\u061c", "abcdef"},
		{"line and paragraph separators", "a\u2028b\u2029c", "abc"},
		{"two-byte escape", "\x1bMtext", "text"},
		{"lone escape", "abc\x1b", "abc"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := plugins.Clean(c.in); got != c.want {
				t.Errorf("Clean(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestRunCommandLine quotes each argument and cleans it first, keeping the argv itself untouched.
func TestRunCommandLine(t *testing.T) {
	t.Parallel()
	r := plugins.Run{Command: []string{"bun", "run", "a b", "it's", "x\x1b[31m", "\u202e"}}
	if got, want := r.CommandLine(), `bun run 'a b' 'it'\''s' x ''`; got != want {
		t.Errorf("CommandLine = %q, want %q", got, want)
	}
	if r.Command[4] != "x\x1b[31m" {
		t.Errorf("CommandLine changed the argv: %q", r.Command[4])
	}
}

// TestValidName checks the plugin name rule.
func TestValidName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"a": true, "demo-plugin": true, "0": true, "a-b-c": true,
		"": false, "A": false, "a/b": false, "a_b": false, "../x": false, "-demo": false, "--all": false, "a-": true,
		strings.Repeat("a", 64): true, strings.Repeat("a", 65): false,
	} {
		if got := plugins.ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestLoadManifest reads a manifest from its file, wraps errors with the path and enforces the size bound.
func TestLoadManifest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := plugins.ManifestPath(dir)
	if err := os.WriteFile(path, manifestJSON(t, baseManifest()), 0o644); err != nil {
		t.Fatal(err)
	}
	m, warnings, err := plugins.LoadManifest(path, "0.63.2")
	if err != nil || len(warnings) != 0 || m.Name != "demo-plugin" {
		t.Fatalf("LoadManifest = %+v, %q, %v", m, warnings, err)
	}
	if _, _, err := plugins.LoadManifest(filepath.Join(dir, "absent.json"), "0.63.2"); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("missing manifest error %v, want cannot read", err)
	}
	big := plugins.ManifestPath(filepath.Join(dir, "big"))
	if err := os.MkdirAll(filepath.Dir(big), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(big, []byte(`{"bogus":"`+strings.Repeat("x", 70000)+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := plugins.LoadManifest(big, "0.63.2"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("large manifest error %v, want too large", err)
	}
}
