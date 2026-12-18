package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"obor/internal/project"
)

// A plugin's two settings files in its directory: the owner's values, and the effective copy each start writes.
const (
	SettingsFile          = "settings.json"
	EffectiveSettingsFile = "settings.effective.json"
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
	return filepath.Join(dir, "log"), nil
}

// LogPrevPath is ~/.obor/plugins/<name>/log.1, the rotated log.
func LogPrevPath(env project.Env, name string) (string, error) {
	dir, err := PluginDir(env, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "log.1"), nil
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
	if !validSubpath(e.Path) {
		return "", fmt.Errorf("obor: plugin %s: invalid path %q", e.Name, e.Path)
	}
	return filepath.Join(dir, filepath.FromSlash(e.Path)), nil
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
