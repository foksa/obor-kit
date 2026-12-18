package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"obor/internal/project"
)

// startSpec is one start of a plugin: what runs, where, and with which environment.
type startSpec struct {
	program string   // the resolved path of command[0]
	command []string // the manifest's argv
	dir     string
	env     []string
	values  Values // the effective settings: the owner's, then the manifest's defaults
}

// host is what a plugin is checked against and started with.
type host struct {
	env     project.Env
	goos    string
	version string // this obor's
	shim    string // OBOR_BIN
	webURL  string // OBOR_WEB_URL, "" for none
}

// codeDir is the directory e's code is in: a linked plugin's own, else its pinned checkout.
func (h host) codeDir(e Entry) (string, error) {
	if e.Linked {
		return e.Source, nil
	}
	return CodeDir(h.env, e.Name, e.Commit)
}

// check is everything that must hold before e starts: its start, or the state and reason that keep it from one. It
// reads files only.
func (h host) check(e Entry) (spec startSpec, state, reason string) {
	if !e.Enabled {
		return startSpec{}, StateDisabled, ""
	}
	dir, err := h.codeDir(e)
	if err != nil {
		return startSpec{}, StateCannotStart, Clean(err.Error())
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !filepath.IsAbs(dir) {
		return startSpec{}, StateCannotStart, NoDirectoryReason()
	}
	m, _, err := LoadManifest(ManifestPath(dir), h.version)
	if err != nil {
		return startSpec{}, StateCannotStart, manifestReason(err)
	}
	// The settings and paths are keyed by name: a manifest with another name would read another plugin's.
	if m.Name != e.Name {
		return startSpec{}, StateCannotStart, OtherNameReason(m.Name, e.Name)
	}
	if len(m.Platforms) > 0 && !slices.Contains(m.Platforms, h.goos) {
		return startSpec{}, StateCannotStart, PlatformReason(m.Platforms, h.goos)
	}
	for _, p := range m.Needs.Programs {
		if _, reason := h.program(dir, p); reason != "" {
			return startSpec{}, StateCannotStart, reason
		}
	}
	program, reason := h.program(dir, m.Run.Command[0])
	if reason != "" {
		return startSpec{}, StateCannotStart, reason
	}
	values, _, err := ReadSettings(h.env, m)
	if err != nil {
		return startSpec{}, StateNeedsSettings, Clean(err.Error())
	}
	if missing := MissingRequired(m, values); len(missing) > 0 {
		return startSpec{}, StateNeedsSettings, NeedsSettingsReason(settingTitles(m, missing))
	}
	env, err := h.environ(e.Name)
	if err != nil {
		return startSpec{}, StateCannotStart, Clean(err.Error())
	}
	return startSpec{program: program, command: m.Run.Command, dir: dir, env: env,
		values: ApplyDefaults(m, values)}, "", ""
}

// manifestReason words a manifest that does not load.
func manifestReason(err error) string {
	var api apiError
	var old minOborError
	switch {
	case errors.As(err, &api):
		return APIReason(api.need, APIVersion)
	case errors.As(err, &old):
		return OborVersionReason(old.need, strings.TrimPrefix(old.have, "v"))
	}
	if inner := errors.Unwrap(err); inner != nil { // without the path: the reason names the file
		err = inner
	}
	return ManifestLoadReason(err)
}

// program is the path that name runs: a name with a slash is in the plugin's directory dir (or absolute), any other is
// on obor web's PATH. reason says why there is none.
func (h host) program(dir, name string) (path, reason string) {
	if strings.Contains(name, "/") {
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, name)
		}
		if fi, err := os.Stat(name); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 {
			return "", NoProgramReason(name)
		}
		return name, ""
	}
	p, err := project.LookPath(h.env.Get("PATH"), name)
	if err != nil {
		return "", MissingProgramReason(name)
	}
	if p, err = filepath.Abs(p); err != nil { // an empty PATH entry is obor web's directory, not the plugin's
		return "", MissingProgramReason(name)
	}
	return p, ""
}

// settingTitles is the titles of m's settings keys, a key for a setting with no title.
func settingTitles(m Manifest, keys []string) []string {
	decl := settingsByKey(m)
	out := make([]string, len(keys))
	for i, k := range keys {
		if out[i] = decl[k].Title; out[i] == "" {
			out[i] = k
		}
	}
	return out
}

// inherited are the variables a plugin gets with obor web's own value, when obor web has one: PATH, HOME, TMPDIR and
// the locale.
var inherited = []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "LC_COLLATE", "LC_CTYPE", "LC_MESSAGES",
	"LC_MONETARY", "LC_NUMERIC", "LC_TIME"}

// environ is a plugin's whole environment. It is built from this list, so nothing else of obor web's reaches a plugin.
func (h host) environ(name string) ([]string, error) {
	data, err := DataDir(h.env, name)
	if err != nil {
		return nil, err
	}
	settings, err := EffectiveSettingsPath(h.env, name)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range inherited {
		if v, ok := h.env(k); ok {
			out = append(out, k+"="+v)
		}
	}
	out = append(out, "OBOR_BIN="+h.shim, "OBOR_PLUGIN_NAME="+name, "OBOR_PLUGIN_API="+strconv.Itoa(APIVersion),
		"OBOR_PLUGIN_DATA="+data, "OBOR_PLUGIN_SETTINGS="+settings)
	if h.webURL != "" {
		out = append(out, "OBOR_WEB_URL="+h.webURL)
	}
	return out, nil
}

// prepare makes what a start of name needs on disk: its data directory and its effective settings file.
func (h host) prepare(name string, values Values) error {
	data, err := DataDir(h.env, name)
	if err != nil {
		return err
	}
	if err := ensurePrivateDir(data); err != nil {
		return err
	}
	path, err := EffectiveSettingsPath(h.env, name)
	if err != nil {
		return err
	}
	out, err := encodeSettingsFile(values)
	if err != nil {
		return err
	}
	if err := refuseSymlink(path); err != nil {
		return err
	}
	return writePrivate(path, out)
}
