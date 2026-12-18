package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	path    pathLookup
	// checkout is Supervisor.Checkout
	checkout func(ctx context.Context, dir, commit string) (int, error)
}

// pathLookup is the PATH a plugin's programs are looked up on and whose it is, as a reason names it.
type pathLookup struct {
	value    string // the PATH value
	recorded bool   // obor web recorded it in state.json; false: this terminal's PATH, because none is recorded
}

// missingProgram is a program a start check did not find on the PATH it looked on, and whose PATH that was.
type missingProgram struct {
	name string
	path pathLookup
}

// reason is the state reason for a missing program: "bun is not on obor web's PATH"; when no PATH is recorded, it
// says this terminal's was used instead.
func (m missingProgram) reason() string {
	if m.path.recorded {
		return MissingProgramReason(m.name, WebPath)
	}
	return MissingProgramReason(m.name, TerminalPath) + " (" + noRecordedPath + ")"
}

// macAppPATH is the PATH macOS gives an app (internal/service systemPATH): a web job with it is not current when a
// terminal with another PATH runs obor serve install, and macOS protects those directories from links.
const macAppPATH = "/usr/bin:/bin:/usr/sbin:/sbin"

// detail is the CLI refusal for a missing program: the reason, the directories on the PATH, and what to do.
func (m missingProgram) detail(goos string) string {
	dirs := pathDirs(m.path.value)
	what := "no directories"
	if len(dirs) > 0 {
		what = "directories " + strings.Join(dirs, ", ")
	}
	head, prog := m.reason()+"; "+what+"; ", Clean(m.name)
	switch {
	case !m.path.recorded:
		return head + "put a link to " + prog + " into one of those directories"
	case goos == "darwin" && m.path.value == macAppPATH:
		return head + "run obor serve install in a project from a terminal whose PATH has " + prog +
			" (obor web's PATH is macOS's app PATH, which macOS protects)"
	default:
		return head + "obor serve install keeps a job that differs only in PATH: put a link to " + prog +
			" into one of those directories"
	}
}

// pathDirs lists the directories of a PATH value for a person, an empty entry as ".".
func pathDirs(path string) []string {
	var dirs []string
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		dirs = append(dirs, Clean(dir))
	}
	return dirs
}

// StartRefusal is why a plugin named name cannot start from dir, whose manifest is m, on the PATH value path:
// another name, the platform, or a program that is not on path. recorded says whether obor web recorded path
// (false: this terminal's PATH is used because none is recorded). "" when none of them keeps it from a start; its
// settings are not looked at.
func StartRefusal(path string, recorded bool, name, dir string, m Manifest) string {
	_, reason, missing := runnable(runtime.GOOS, name, dir, m, pathLookup{value: path, recorded: recorded})
	if missing != nil {
		return missing.detail(runtime.GOOS)
	}
	return reason
}

// runnable is the program that the manifest m in dir runs as the plugin name on path, or the reason why it cannot
// run here: another name, the platform, or a program (run.command[0] or a needs program) not on path. missing is
// set when the reason is a program not on the PATH.
func runnable(goos, name, dir string, m Manifest, path pathLookup) (program, reason string, missing *missingProgram) {
	// The settings and paths are keyed by name: a manifest with another name would read another plugin's.
	if m.Name != name {
		return "", OtherNameReason(m.Name, name), nil
	}
	if len(m.Platforms) > 0 && !slices.Contains(m.Platforms, goos) {
		return "", PlatformReason(m.Platforms, goos), nil
	}
	for _, p := range m.Needs.Programs {
		if c := lookupProgram(dir, p, path); c.program == "" {
			return "", c.reason, c.missing
		}
	}
	c := lookupProgram(dir, m.Run.Command[0], path)
	return c.program, c.reason, c.missing
}

// programCheck is what looking a program up on a PATH found: its path, or why there is none.
type programCheck struct {
	program string
	reason  string
	missing *missingProgram
}

// lookupProgram finds name on path: a name with a slash is in the plugin's directory dir (or absolute); any other
// is on path's directories. Its program is "", and reason says why, when there is none.
func lookupProgram(dir, name string, path pathLookup) programCheck {
	if strings.Contains(name, "/") {
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, name)
		}
		if fi, err := os.Stat(name); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 {
			return programCheck{reason: NoProgramReason(name)}
		}
		return programCheck{program: name}
	}
	p, err := project.LookPath(path.value, name)
	if err == nil {
		p, err = filepath.Abs(p) // an empty PATH entry is obor web's directory, not the plugin's
	}
	if err != nil {
		missing := &missingProgram{name: name, path: path}
		return programCheck{reason: missing.reason(), missing: missing}
	}
	return programCheck{program: p}
}

// check is everything that must hold before e starts: its start, or the state and reason that keep it from one. It
// reads files only.
func (h host) check(e Entry) (spec startSpec, state, reason string) {
	if !e.Enabled {
		return startSpec{}, StateDisabled, ""
	}
	dir, err := EntryRoot(h.env, e)
	if err != nil {
		return startSpec{}, StateCannotStart, Clean(err.Error())
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !filepath.IsAbs(dir) {
		return startSpec{}, StateCannotStart, NoDirectoryReason()
	}
	m, _, err := LoadManifest(ManifestPath(dir), h.version)
	if err != nil {
		return startSpec{}, StateCannotStart, ManifestReason(err)
	}
	program, reason, _ := runnable(h.goos, e.Name, dir, m, h.path)
	if reason != "" {
		return startSpec{}, StateCannotStart, reason
	}
	stored, err := ReadStored(h.env, m)
	if err != nil {
		return startSpec{}, StateNeedsSettings, Clean(err.Error())
	}
	if stored.OtherForm {
		return startSpec{}, StateNeedsSettings, SettingsFormReason()
	}
	values := stored.Values // a stored key that m does not have is left out
	var refused []string
	for _, s := range m.Settings {
		if _, ok := stored.Refused[s.Key]; ok {
			refused = append(refused, s.Key)
		}
	}
	if len(refused) > 0 {
		return startSpec{}, StateNeedsSettings, RefusedSettingsReason(settingTitles(m, refused))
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

// ManifestReason words a manifest that does not load.
func ManifestReason(err error) string {
	var api apiError
	var old minOborError
	var other otherNameError
	switch {
	case errors.As(err, &other):
		return other.Error()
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
// OBOR_NO_SELF_HOST has OBOR_BIN run the installed obor, also for a plugin whose directory is in an obor checkout, and
// PYTHONDONTWRITEBYTECODE keeps Python from writing beside a git plugin's code, which would count as changed on disk.
func (h host) environ(name string) ([]string, error) {
	home, err := stateHome(h.env)
	if err != nil {
		return nil, err
	}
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
	out = append(out, "OBOR_STATE_HOME="+home, "OBOR_BIN="+h.shim, "OBOR_PLUGIN_NAME="+name,
		"OBOR_PLUGIN_API="+strconv.Itoa(APIVersion), "OBOR_PLUGIN_DATA="+data, "OBOR_PLUGIN_SETTINGS="+settings,
		"OBOR_NO_SELF_HOST=1", "PYTHONDONTWRITEBYTECODE=1")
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
	out, err := encodeEffective(values)
	if err != nil {
		return err
	}
	if err := refuseSymlink(path); err != nil {
		return err
	}
	return writePrivate(path, out)
}
