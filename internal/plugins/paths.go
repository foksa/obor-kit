package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"obor/internal/project"
)

// A plugin's two settings files in its directory: the owner's values, and the effective copy each start writes.
const (
	SettingsFile          = "settings.json"
	EffectiveSettingsFile = "settings.effective.json"
)

// A plugin's log in its directory, and the one moved aside at its size.
const (
	LogFile     = "log"
	LogPrevFile = "log.1"
)

// stateHome is project.StateHome(env), refused when it is not absolute.
func stateHome(env project.Env) (string, error) {
	home := project.StateHome(env)
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("obor: plugins path: HOME is unset and OBOR_STATE_HOME does not give an absolute path (%q)", home)
	}
	return home, nil
}

// ListPath is the plugin list ~/.obor/plugins.json.
func ListPath(env project.Env) (string, error) {
	home, err := stateHome(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "plugins.json"), nil
}

// PluginsDir is ~/.obor/plugins.
func PluginsDir(env project.Env) (string, error) {
	home, err := stateHome(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "plugins"), nil
}

// StatePath is the supervisor's state file ~/.obor/plugins/state.json.
func StatePath(env project.Env) (string, error) {
	dir, err := PluginsDir(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "state.json"), nil
}

// PluginDir is ~/.obor/plugins/<name>; name must be a valid plugin name.
func PluginDir(env project.Env, name string) (string, error) {
	dir, err := PluginsDir(env)
	if err != nil {
		return "", err
	}
	if !ValidName(name) {
		return "", fmt.Errorf("obor: plugins path: invalid plugin name %q", name)
	}
	return filepath.Join(dir, name), nil
}

// SettingsPath is ~/.obor/plugins/<name>/settings.json.
func SettingsPath(env project.Env, name string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, SettingsFile), nil
}

// EffectiveSettingsPath is ~/.obor/plugins/<name>/settings.effective.json: the owner's values and the manifest's
// defaults, written at each start. OBOR_PLUGIN_SETTINGS names it.
func EffectiveSettingsPath(env project.Env, name string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, EffectiveSettingsFile), nil
}

// SupervisorLockPath is ~/.obor/plugins/supervisor.lock: the obor web that holds it runs the plugins, and the file
// holds its pid.
func SupervisorLockPath(env project.Env) (string, error) {
	dir, err := PluginsDir(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "supervisor.lock"), nil
}

// DataDir is ~/.obor/plugins/<name>/data, the plugin's own state kept across updates.
func DataDir(env project.Env, name string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "data"), nil
}

// LogPath is ~/.obor/plugins/<name>/log.
func LogPath(env project.Env, name string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, LogFile), nil
}

// LogPrevPath is ~/.obor/plugins/<name>/log.1, the rotated log.
func LogPrevPath(env project.Env, name string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, LogPrevFile), nil
}

// CodeDir is ~/.obor/plugins/<name>/src/<commit>, a git plugin's code at its pinned commit.
func CodeDir(env project.Env, name, commit string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	if !validCommit(commit) {
		return "", fmt.Errorf("obor: plugins path: invalid commit %q", commit)
	}
	return filepath.Join(dir, "src", commit), nil
}

// EntryRoot is a listed plugin's root directory: its linked directory as recorded (with its symlinks kept), or the
// checkout at ~/.obor/plugins/<name>/src/<commit> and its recorded path inside it.
func EntryRoot(env project.Env, e Entry) (string, error) {
	if e.Linked {
		if !filepath.IsAbs(e.Source) {
			return "", fmt.Errorf("obor: plugin %s: linked source %q is not an absolute path", e.Name, e.Source)
		}
		return e.Source, nil
	}
	dir, err := CodeDir(env, e.Name, e.Commit)
	if err != nil {
		return "", err
	}
	if e.Path == "" {
		return dir, nil
	}
	if !ValidSubpath(e.Path) {
		return "", fmt.Errorf("obor: plugin %s: invalid path %q", e.Name, e.Path)
	}
	return filepath.Join(dir, filepath.FromSlash(e.Path)), nil
}

// EntryManifest is the manifest of the listed plugin e, its warnings with it. One that names another plugin is an error:
// the settings and the paths are keyed by name. oborVersion "" skips the min_obor check.
func EntryManifest(env project.Env, e Entry, oborVersion string) (Manifest, []string, error) {
	root, err := EntryRoot(env, e)
	if err != nil {
		return Manifest{}, nil, err
	}
	m, warnings, err := LoadManifest(ManifestPath(root), oborVersion)
	if err != nil {
		return Manifest{}, nil, err
	}
	if m.Name != e.Name {
		return Manifest{}, nil, otherNameError{manifest: m.Name, list: e.Name}
	}
	return m, warnings, nil
}

// ProjectCheckout names the obor project checkout the physical directory lies in, or "". A linked worktree's
// .git file leads to its common git directory, whose parent is the main checkout where the project config lives.
func ProjectCheckout(path string) string {
	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		physical = filepath.Clean(path)
	}
	if fi, err := os.Stat(physical); err == nil && !fi.IsDir() {
		physical = filepath.Dir(physical)
	}
	hasConfig := func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, ".obor", "config.json"))
		return err == nil
	}
	for cur := physical; ; {
		if hasConfig(cur) {
			return cur
		}
		marker := filepath.Join(cur, ".git")
		if fi, err := os.Stat(marker); err == nil {
			if fi.IsDir() {
				return ""
			}
			b, err := os.ReadFile(marker)
			if err != nil {
				return ""
			}
			line := strings.TrimSpace(string(b))
			if !strings.HasPrefix(line, "gitdir:") {
				return ""
			}
			gitDir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if !filepath.IsAbs(gitDir) {
				gitDir = filepath.Join(cur, gitDir)
			}
			common := gitDir
			if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
				c := strings.TrimSpace(string(b))
				if c != "" {
					if !filepath.IsAbs(c) {
						c = filepath.Join(gitDir, c)
					}
					common = c
				}
			}
			main := filepath.Dir(filepath.Clean(common))
			if hasConfig(main) {
				return main
			}
			return ""
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// RemoveFiles deletes a removed plugin's code, settings and log from ~/.obor/plugins/<name>. With keepData it leaves
// data/ (and the plugin directory holding it) and deletes everything else; without it the whole directory goes. A
// missing directory is success.
func RemoveFiles(env project.Env, name string, keepData bool) error {
	dir, err := PluginDir(env, name)
	if err != nil {
		return err
	}
	if !keepData {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("obor: cannot remove %s: %v", dir, err)
		}
		return nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("obor: cannot read %s: %v", dir, err)
	}
	for _, e := range entries {
		if e.Name() == "data" {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if err := os.RemoveAll(p); err != nil {
			return fmt.Errorf("obor: cannot remove %s: %v", p, err)
		}
	}
	return nil
}
