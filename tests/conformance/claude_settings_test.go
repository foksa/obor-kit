package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/testkit"
)

// settingsOf is args' one --settings object, parsed.
func claudeSettingsOf(t *testing.T, args []string) map[string]any {
	t.Helper()
	var values []string
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], "--settings="); ok {
			values = append(values, v)
			continue
		}
		if args[i] == "--settings" {
			if i+1 >= len(args) {
				t.Fatalf("argv %q: --settings names no value", args)
			}
			i++
			values = append(values, args[i])
		}
	}
	if len(values) != 1 {
		t.Fatalf("argv %q names %d --settings flags, want one", args, len(values))
	}
	m, err := agents.JSONObject([]byte(values[0]))
	if err != nil {
		t.Fatalf("argv %q: --settings %q: %v", args, values[0], err)
	}
	return m
}

// wantQuiet fails unless m sets the two phone keys false.
func wantQuiet(t *testing.T, m map[string]any) {
	t.Helper()
	for _, k := range []string{"agentPushNotifEnabled", "remoteControlAtStartup"} {
		if v, ok := m[k].(bool); !ok || v {
			t.Errorf("settings %v: %s = %v, want false", m, k, m[k])
		}
	}
}

// A Claude start the tier builds sets Remote Control and push notifications false: the quiet keys are added to a
// start with no settings, laid over settings a row passes inline or in a file (other keys kept), and a start whose
// one --settings already sets both false is left as it is (a file stays a file).
func TestClaudeStartSetsPhoneKeysFalse(t *testing.T) {
	t.Run("no settings: adds one --settings with the two keys false", func(t *testing.T) {
		args := claudeArgs([]string{"--model", "haiku"})
		if !slices.Contains(args, "--model") || !slices.Contains(args, "haiku") {
			t.Fatalf("argv %q dropped the row's flags", args)
		}
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if len(m) != 2 {
			t.Errorf("settings %v, want only the two quiet keys", m)
		}
	})

	t.Run("a prompt at the end stays behind the settings flag", func(t *testing.T) {
		args := claudeArgs([]string{"--model", "haiku", "go"})
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if args[0] != "--settings" || args[len(args)-1] != "go" {
			t.Errorf("argv %q: want --settings first and the prompt last", args)
		}
	})

	t.Run("inline settings: the row's keys stay, the phone keys are false", func(t *testing.T) {
		const row = `{"agentPushNotifEnabled":true,"remoteControlAtStartup":true,"env":{"OBOR_CONF_X":"1"},"hooks":{"Stop":[{"hooks":[]}]}}`
		args := claudeArgs([]string{"--model", "haiku", "--settings", row, "--session-id", "sid"})
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if m["env"] == nil || m["hooks"] == nil {
			t.Errorf("settings %v dropped the row's keys", m)
		}
		if !slices.Contains(args, "--session-id") || !slices.Contains(args, "sid") {
			t.Errorf("argv %q dropped the row's flags", args)
		}
	})

	t.Run("settings file: its keys are merged and the file flag replaced", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(path, []byte(`{"hooks":{"SessionStart":[{"hooks":[]}]},"theme":"dark"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		args := claudeArgs([]string{"--model", "haiku", "--settings", path})
		if slices.Contains(args, path) {
			t.Errorf("argv %q still names the settings file, with no phone keys merged", args)
		}
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if m["hooks"] == nil || m["theme"] != "dark" {
			t.Errorf("settings %v dropped the file's keys", m)
		}
	})

	t.Run("settings already quiet: argv is left as it is", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(path, []byte(`{"agentPushNotifEnabled":false,"remoteControlAtStartup":false,"hooks":{}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		in := []string{"--model", "haiku", "--settings", path}
		if got := claudeArgs(in); !slices.Equal(got, in) {
			t.Errorf("argv %q, want the quiet start left as %q", got, in)
		}
	})

	t.Run("--settings=value spelling", func(t *testing.T) {
		args := claudeArgs([]string{"--model", "haiku", "--settings=" + `{"agentPushNotifEnabled":true,"other":1}`})
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if m["other"] == nil {
			t.Errorf("settings %v dropped the row's key", m)
		}
	})

	t.Run("several --settings flags collapse to one", func(t *testing.T) {
		args := claudeArgs([]string{"--settings", `{"a":1}`, "--settings", `{"b":2}`})
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if m["a"] == nil || m["b"] == nil {
			t.Errorf("settings %v dropped an earlier flag's key", m)
		}
	})

	t.Run("plugin-dir start gets one too", func(t *testing.T) {
		args := claudeArgs([]string{"--model", "haiku", "--plugin-dir", "/kit/plugin"})
		m := claudeSettingsOf(t, args)
		wantQuiet(t, m)
		if !slices.Contains(args, "/kit/plugin") {
			t.Errorf("argv %q dropped --plugin-dir", args)
		}
	})
}

// obor's own Claude launches carry the two phone keys false: a worker's trimmed start gets them from the Claude
// kind's nonLead (over the user's true), and a lead's untrimmed start gets them from the args claudeArgs builds.
func TestOborClaudeLaunchesCarryPhoneKeysFalse(t *testing.T) {
	k, ok := testkit.Kinds().Lookup("claude")
	if !ok {
		t.Fatal("no claude kind")
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"),
		[]byte(`{"agentPushNotifEnabled":true,"remoteControlAtStartup":true,"env":{"A":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(name string) string {
		if name == "HOME" {
			return home
		}
		return ""
	}

	t.Run("worker launch: nonLead turns the user's phone keys off in the settings file", func(t *testing.T) {
		var written map[string]string
		write := func(name string, data []byte) (string, error) {
			if written == nil {
				written = map[string]string{}
			}
			written[name] = string(data)
			return filepath.Join(t.TempDir(), filepath.Base(name)), nil
		}
		m := config.Model{Kind: "claude", Args: []string{"--model", "haiku"}}
		l, err := m.LaunchOf(k, "worker", agents.Start{Agent: "live", Dir: t.TempDir(), Env: env, WriteState: write})
		if err != nil {
			t.Fatal(err)
		}
		if len(written) != 1 {
			t.Fatalf("the worker launch wrote %d settings files, want one (argv %q)", len(written), l.Args)
		}
		for name, body := range written {
			m, err := agents.JSONObject([]byte(body))
			if err != nil {
				t.Fatalf("settings file %s: %v", name, err)
			}
			wantQuiet(t, m)
		}
	})

	t.Run("lead launch with claudeArgs's args: its inline settings carry the quiet keys", func(t *testing.T) {
		args := append([]string{"--model", "haiku"}, claudeArgs(nil)...)
		m := config.Model{Kind: "claude", Args: args}
		l, err := m.LaunchOf(k, "lead", agents.Start{Agent: "live", Dir: t.TempDir(), Env: env})
		if err != nil {
			t.Fatal(err)
		}
		wantQuiet(t, claudeSettingsOf(t, l.Args))
	})
}
