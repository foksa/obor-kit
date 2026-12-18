package plugins

import (
	"fmt"
	"path/filepath"

	"obor/internal/project"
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
	return filepath.Join(dir, "settings.json"), nil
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
