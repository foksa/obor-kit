package plugins_test

import (
	"os"
	"path/filepath"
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

// TestEntryRootAndRemoveFiles checks where a listed plugin's root is and what remove deletes, with and without
// --keep-data.
func TestEntryRootAndRemoveFiles(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	env := envWith(state)
	commit := strings.Repeat("ab", 20)
	if got, err := plugins.EntryRoot(env, plugins.Entry{Name: "linked", Source: "/link", Linked: true}); err != nil || got != "/link" {
		t.Errorf("EntryRoot(linked) = %q, %v; want /link", got, err)
	}
	if got, err := plugins.EntryRoot(env, plugins.Entry{Name: "git", Source: "o/r", Commit: commit, Path: "sub/dir"}); err != nil ||
		got != filepath.Join(state, "plugins/git/src/"+commit+"/sub/dir") {
		t.Errorf("EntryRoot(git with path) = %q, %v", got, err)
	}
	if _, err := plugins.EntryRoot(env, plugins.Entry{Name: "git", Source: "o/r", Commit: commit, Path: "../x"}); err == nil {
		t.Error("EntryRoot accepted an escaping path")
	}
	if _, err := plugins.EntryRoot(env, plugins.Entry{Name: "linked", Source: "rel", Linked: true}); err == nil {
		t.Error("EntryRoot accepted a relative linked source")
	}

	dir := filepath.Join(state, "plugins/demo")
	for _, rel := range []string{"src/" + commit + "/obor-plugin.json", "settings.json", "effective.json", "log", "data/state.json"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := plugins.RemoveFiles(env, "demo", true); err != nil {
		t.Fatalf("RemoveFiles(keepData): %v", err)
	}
	for _, rel := range []string{"data/state.json"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("keep-data removed %s: %v", rel, err)
		}
	}
	for _, rel := range []string{"src", "settings.json", "effective.json", "log"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Errorf("keep-data left %s (%v)", rel, err)
		}
	}
	if err := plugins.RemoveFiles(env, "demo", false); err != nil {
		t.Fatalf("RemoveFiles: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("remove without keep-data left %s (%v)", dir, err)
	}
	if err := plugins.RemoveFiles(env, "demo", false); err != nil {
		t.Errorf("removing a missing plugin dir: %v", err)
	}
	if got, err := plugins.SupervisorLockPath(env); err != nil || got != filepath.Join(state, "plugins/supervisor.lock") {
		t.Errorf("SupervisorLockPath = %q, %v", got, err)
	}
}
