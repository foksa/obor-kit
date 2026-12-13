package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// systemdMaxUnitName is the longest unit name systemd accepts, in bytes, suffix included.
const systemdMaxUnitName = 255

// systemdWebUnit is the web job's unit name: one per user.
const systemdWebUnit = "obor-web.service"

// SystemdUnitDir is the user unit directory: <xdgConfigHome>/systemd/user when xdgConfigHome is given, else
// <home>/.config/systemd/user. The base must be absolute.
func SystemdUnitDir(home, xdgConfigHome string) (string, error) {
	base := xdgConfigHome
	if base == "" {
		if home == "" {
			return "", errors.New("the systemd user unit directory needs a home directory or XDG_CONFIG_HOME")
		}
		base = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("the systemd user unit directory's base %q is not absolute", base)
	}
	return filepath.Join(base, "systemd", "user"), nil
}

// SystemdFile is the project's serve unit file: obor-serve-<escaped name>.service in the user unit directory
// under xdgConfigHome (the caller's XDG_CONFIG_HOME, "" for ~/.config). The escaping is injective (a slash
// becomes a dash, a dash is escaped), so two names cannot land on one file; a name that would exceed
// systemd's unit name limit is refused.
func (s Service) SystemdFile(xdgConfigHome string) (string, error) {
	unit, err := systemdServeUnitName(s.Name)
	if err != nil {
		return "", err
	}
	dir, err := SystemdUnitDir(s.Home, xdgConfigHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, unit), nil
}

// SystemdFile is the web job's unit file: obor-web.service in the user unit directory under xdgConfigHome.
func (w Web) SystemdFile(xdgConfigHome string) (string, error) {
	dir, err := SystemdUnitDir(w.Home, xdgConfigHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, systemdWebUnit), nil
}

// systemdServeUnitName is the serve unit name for a project name, escaping each byte systemd's unit names
// cannot carry as a \xNN escape: letters, digits, ":", "_" and "." (not first) stand as they are, a slash
// becomes a dash (systemd's path separator), everything else — a dash included — is escaped.
func systemdServeUnitName(name string) (string, error) {
	if name == "" {
		return "", errors.New("the project has no name")
	}
	if strings.ContainsAny(name, "\n\r") {
		return "", fmt.Errorf("the project name %q holds a newline: rename it (obor setup rename)", name)
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '/':
			b.WriteByte('-')
		case '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' ||
			c == ':' || c == '_' || c == '.' && i > 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "\\x%02x", c)
		}
	}
	unit := "obor-serve-" + b.String() + ".service"
	if len(unit) > systemdMaxUnitName {
		return "", fmt.Errorf("the systemd unit name for %q is %d bytes, over systemd's %d-byte limit: rename the project shorter",
			name, len(unit), systemdMaxUnitName)
	}
	return unit, nil
}

// unitDef is one systemd unit's content in neutral terms: the shim and verb it runs, its working directory,
// its log, and the job environment (PATH then the terminal's own variables, as a launchd job carries them).
type unitDef struct {
	description string
	prog        string
	verb        string
	dir         string
	log         string
	path        string
	env         []EnvVar
}

// Unit is the serve job's systemd unit: the kit's shim run with serve in the project, kept alive
// (Restart=always, with a restart delay), its output appended to LogPath, enabled by WantedBy=default.target.
// The PATH is the job's (pathForPlist's, the launchd job's rules). A relative kit or project root, a newline
// in any value, a variable name that is no variable name, PATH among the terminal variables, or a session
// bus or display variable is refused.
func (s Service) Unit() ([]byte, error) {
	if !filepath.IsAbs(s.Kit) {
		return nil, fmt.Errorf("the kit path %q is not absolute", s.Kit)
	}
	if !filepath.IsAbs(s.Root) {
		return nil, fmt.Errorf("the project root %q is not absolute", s.Root)
	}
	return unitDef{description: "obor serve", prog: filepath.Join(s.Kit, "bin", "obor"), verb: "serve",
		dir: s.Root, log: s.LogPath(), path: pathForPlist(s.Path, s.FNMDir, s.Home), env: s.Env}.bytes()
}

// Unit is the web job's systemd unit: as Service.Unit, running web from the user's home, its output in LogPath.
func (w Web) Unit() ([]byte, error) {
	if !filepath.IsAbs(w.Kit) {
		return nil, fmt.Errorf("the kit path %q is not absolute", w.Kit)
	}
	if !filepath.IsAbs(w.Home) {
		return nil, fmt.Errorf("the home directory %q is not absolute", w.Home)
	}
	return unitDef{description: "obor web", prog: filepath.Join(w.Kit, "bin", "obor"), verb: "web",
		dir: w.Home, log: w.LogPath(), path: pathForPlist(w.Path, w.FNMDir, w.Home), env: w.Env}.bytes()
}

// unitEnvName is a variable name a unit's Environment line can carry.
var unitEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// bakedUnitEnv are the session variables a unit never carries: the user manager's own session provides the
// bus and the display; a baked address points at a bus a later login no longer has.
var bakedUnitEnv = map[string]bool{
	"DBUS_SESSION_BUS_ADDRESS": true,
	"DISPLAY":                  true,
	"WAYLAND_DISPLAY":          true,
}

// unitMarker is the first line of every unit obor writes: a unit file at obor's path without it is not obor's to
// rewrite or remove.
const unitMarker = "# Written by obor: its install rewrites this file and its uninstall removes it.\n"

// bytes is the unit text: unitMarker, then [Unit] Description, [Service] Type=exec with the job's program, working directory,
// environment (PATH, then the terminal's variables in their order, an entry with no name left out), restart
// with its delay, and stdout and stderr appended to the same log file, and [Install]
// WantedBy. Each directive carries its own escaping, because systemd reads them differently: ExecStart is a
// quoted, C-escaped, $-expanding command line; Environment is quoted and C-escaped (%% for specifiers, a $
// is a literal dollar there); WorkingDirectory and the append: paths are the rest of their line, unquoted,
// with only %% escaped. A value holding a newline is refused. No KillMode is set: systemd's default
// (control-group) ends every process left in the unit's group when serve exits, so a serve crash leaves no gate
// running.
func (u unitDef) bytes() ([]byte, error) {
	quoted := func(what, v string) (string, error) {
		if strings.ContainsAny(v, "\n\r") {
			return "", fmt.Errorf("%s holds a newline: %q", what, v)
		}
		return quoteUnit(v), nil
	}
	envQuoted := func(what, v string) (string, error) {
		if strings.ContainsAny(v, "\n\r") {
			return "", fmt.Errorf("%s holds a newline: %q", what, v)
		}
		return quoteUnitEnv(v), nil
	}
	prog, err := quoted("the program path", u.prog)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(u.dir, "-") || strings.HasPrefix(u.dir, "~") {
		return nil, fmt.Errorf("the working directory %q begins with '-' or '~', which systemd reads specially", u.dir)
	}
	dir, err := unitPathValue("the working directory", u.dir)
	if err != nil {
		return nil, err
	}
	log, err := unitPathValue("the log path", u.log)
	if err != nil {
		return nil, err
	}
	path, err := envQuoted("PATH", "PATH="+u.path)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString(unitMarker)
	fmt.Fprintf(&b, "[Unit]\nDescription=%s\n\n", u.description)
	fmt.Fprintf(&b, "[Service]\nType=exec\nExecStart=%s %s\nWorkingDirectory=%s\n", prog, u.verb, dir)
	fmt.Fprintf(&b, "Environment=%s\n", path)
	for _, v := range u.env {
		if v.Name == "" {
			continue
		}
		if !unitEnvName.MatchString(v.Name) {
			return nil, fmt.Errorf("the environment name %q is not a valid variable name", v.Name)
		}
		if v.Name == "PATH" {
			return nil, errors.New("the terminal variables hold PATH, which the unit writes from the job's PATH")
		}
		if bakedUnitEnv[v.Name] {
			return nil, fmt.Errorf("%s comes from the user manager's session, never baked into a unit", v.Name)
		}
		assign, err := envQuoted("the value of "+v.Name, v.Name+"="+v.Value)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "Environment=%s\n", assign)
	}
	fmt.Fprintf(&b, "Restart=always\nRestartSec=2\n")
	fmt.Fprintf(&b, "StandardOutput=append:%s\nStandardError=append:%s\n", log, log)
	b.WriteString("\n[Install]\nWantedBy=default.target\n")
	return []byte(b.String()), nil
}

// unitEscaper escapes a value for a quoted, $-expanding directive (ExecStart): a backslash or quote is
// escaped, a % doubled (a specifier), a $ doubled (a variable).
var unitEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)

// quoteUnit is v as a quoted ExecStart value.
func quoteUnit(v string) string { return `"` + unitEscaper.Replace(v) + `"` }

// unitEnvEscaper escapes a value for an Environment directive: quoted and C-escaped like quoteUnit, but a $
// is a literal dollar there, so it is not doubled.
var unitEnvEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`)

// quoteUnitEnv is v as a quoted Environment value.
func quoteUnitEnv(v string) string { return `"` + unitEnvEscaper.Replace(v) + `"` }

// unitPathValue is v as a WorkingDirectory or append: path value: the rest of its line, unquoted — spaces
// and backslashes stand literal, only a % is doubled (a specifier). A leading or trailing space is refused
// (systemd strips it, changing the path), as is a trailing backslash (systemd joins the next line onto it)
// and any newline.
func unitPathValue(what, v string) (string, error) {
	if strings.ContainsAny(v, "\n\r") {
		return "", fmt.Errorf("%s holds a newline: %q", what, v)
	}
	if v != strings.Trim(v, " \t") {
		return "", fmt.Errorf("%s %q has a leading or trailing space", what, v)
	}
	if strings.HasSuffix(v, `\`) {
		return "", fmt.Errorf("%s %q ends in a backslash", what, v)
	}
	return strings.ReplaceAll(v, "%", "%%"), nil
}

// systemdShowProps are the properties a unit's state is read from (systemctl --user show -p …).
var systemdShowProps = []string{
	"FragmentPath", "WorkingDirectory", "LoadState", "UnitFileState", "ActiveState", "SubState", "MainPID",
}

// systemdActiveStates are ActiveState's values: an answer outside them is not an answer.
var systemdActiveStates = map[string]bool{
	"active": true, "reloading": true, "inactive": true, "failed": true, "activating": true, "deactivating": true,
}

// ParseSystemdShow maps one `systemctl --user show` answer for the serve unit to State: file is the unit
// file obor writes, current whether the definition on disk is the one an install would write now (the
// caller's read).
func (s Service) ParseSystemdShow(out []byte, file string, current bool) State {
	return parseSystemdShow(out, file, current)
}

// ParseSystemdShow maps one `systemctl --user show` answer for the web unit to State, as Service.ParseSystemdShow.
func (w Web) ParseSystemdShow(out []byte, file string, current bool) State {
	return parseSystemdShow(out, file, current)
}

// showProps is a systemctl show answer's Key=value lines as a map.
func showProps(out []byte) map[string]string {
	props := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "="); ok {
			props[k] = v
		}
	}
	return props
}

// parseSystemdShow is ParseSystemdShow's mapping: Loaded is LoadState=loaded, PID the MainPID, Owner the
// WorkingDirectory, Installed whether the loaded fragment is file, and Current current with those. An answer
// that cannot be read — missing properties, a MainPID that is no number, a LoadState other than loaded or
// not-found, an unknown ActiveState — is CouldNotAsk with Err naming it. A loaded unit whose fragment is no
// file obor wrote (a foreign file, or a transient unit with no file) carries Err naming that and is never
// Current: it is not obor's to mutate.
func parseSystemdShow(out []byte, file string, current bool) State {
	st := State{File: file}
	couldNotAsk := func(err error) State {
		st.CouldNotAsk = true
		st.Err = err
		return st
	}
	props := showProps(out)
	for _, k := range systemdShowProps {
		if _, ok := props[k]; !ok {
			return couldNotAsk(fmt.Errorf("could not ask systemd about %s: show output has no %s", file, k))
		}
	}
	pid, err := strconv.Atoi(props["MainPID"])
	if err != nil || pid < 0 {
		return couldNotAsk(fmt.Errorf("could not ask systemd about %s: MainPID %q is not a pid", file, props["MainPID"]))
	}
	switch props["LoadState"] {
	case "not-found":
		if pid != 0 {
			return couldNotAsk(fmt.Errorf("could not ask systemd about %s: LoadState=not-found with MainPID %d", file, pid))
		}
		return st
	case "loaded":
	default:
		return couldNotAsk(fmt.Errorf("could not ask systemd about %s: LoadState=%s", file, props["LoadState"]))
	}
	if !systemdActiveStates[props["ActiveState"]] {
		return couldNotAsk(fmt.Errorf("could not ask systemd about %s: ActiveState=%s", file, props["ActiveState"]))
	}
	st.Loaded = true
	st.PID = pid
	st.Owner = props["WorkingDirectory"]
	frag := props["FragmentPath"]
	switch {
	case frag == "":
		st.Err = fmt.Errorf("%s is loaded in systemd with no unit file: cannot tell whose it is", file)
	case filepath.Clean(frag) != filepath.Clean(file):
		st.Err = fmt.Errorf("the unit for %s is loaded from %s, a file obor did not write", file, frag)
	default:
		st.Installed = true
		st.Current = current
	}
	return st
}
