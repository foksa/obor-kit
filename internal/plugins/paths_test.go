package plugins_test

import (
	"strings"
	"testing"

	"obor/internal/plugins"
)

// TestPaths checks every path under StateHome and the refusals of an invalid plugin name, commit or state home.
func TestPaths(t *testing.T) {
	t.Parallel()
	env := envWith("/state")
	commit := strings.Repeat("ab", 20)
	for _, c := range []struct {
		name string
		got  func() (string, error)
		want string
	}{
		{"list", func() (string, error) { return plugins.ListPath(env) }, "/state/plugins.json"},
		{"plugins dir", func() (string, error) { return plugins.PluginsDir(env) }, "/state/plugins"},
		{"state", func() (string, error) { return plugins.StatePath(env) }, "/state/plugins/state.json"},
		{"plugin dir", func() (string, error) { return plugins.PluginDir(env, "demo") }, "/state/plugins/demo"},
		{"settings", func() (string, error) { return plugins.SettingsPath(env, "demo") }, "/state/plugins/demo/settings.json"},
		{"data", func() (string, error) { return plugins.DataDir(env, "demo") }, "/state/plugins/demo/data"},
		{"log", func() (string, error) { return plugins.LogPath(env, "demo") }, "/state/plugins/demo/log"},
		{"rotated log", func() (string, error) { return plugins.LogPrevPath(env, "demo") }, "/state/plugins/demo/log.1"},
		{"code dir", func() (string, error) { return plugins.CodeDir(env, "demo", commit) }, "/state/plugins/demo/src/" + commit},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := c.got()
			if err != nil || got != c.want {
				t.Errorf("path = %q, %v; want %q", got, err, c.want)
			}
		})
	}
	for _, name := range []string{"", "../evil", "a/b", "Demo", "a.b"} {
		if got, err := plugins.PluginDir(env, name); err == nil || !strings.Contains(err.Error(), "invalid plugin name") {
			t.Errorf("PluginDir(%q) = %q, %v; want an invalid-name error", name, got, err)
		}
	}
	for _, commit := range []string{"", "../evil", strings.Repeat("A", 40), "abc1234"} {
		if got, err := plugins.CodeDir(env, "demo", commit); err == nil || !strings.Contains(err.Error(), "invalid commit") {
			t.Errorf("CodeDir(%q) = %q, %v; want an invalid-commit error", commit, got, err)
		}
	}
	noHome := func(string) (string, bool) { return "", false }
	if _, err := plugins.ListPath(noHome); err == nil || !strings.Contains(err.Error(), "HOME") {
		t.Errorf("ListPath with no HOME error %v, want one naming HOME", err)
	}
	if got, want := plugins.ManifestPath("/plugins/demo"), "/plugins/demo/obor-plugin.json"; got != want {
		t.Errorf("ManifestPath = %q, want %q", got, want)
	}
}
