package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// launchdBackend is the launchd manager: one LaunchAgent per job, loaded and kept alive by launchd, its plist
// under the user's Library/LaunchAgents. Every launchctl call goes through ExecLaunchctl.
type launchdBackend struct{}

func (launchdBackend) name() string    { return "launchd" }
func (launchdBackend) available() bool { return true }
func (b launchdBackend) file(j job) string {
	return filepath.Join(j.home, "Library", "LaunchAgents", j.id+".plist")
}

// definitionEnv is the variables the installed plist holds (nil when there is no plist, it cannot be read, or it
// names none): a caller reading the project through a bare environment gives its read the environment the project's
// serve runs with.
func (b launchdBackend) definitionEnv(j job) []EnvVar {
	bts, err := os.ReadFile(b.file(j))
	if err != nil {
		return nil
	}
	env, err := plistEnv(bts)
	if err != nil {
		return nil
	}
	return env
}
func (b launchdBackend) target(j job) string { return fmt.Sprintf("gui/%d/%s", j.uid, j.id) }

// agent is what a launchd job's plist carries: its label, the program and its arguments, the working directory,
// the file its stdout and stderr go to, and the caller's PATH — with a per-shell fnm entry replaced by fnm's stable
// default alias when there is one, and dropped when there is not (stablePath) — and the caller's variables.
type agent struct {
	label string
	args  []string
	app   bool // AssociatedBundleIdentifiers carries appBundleID (the relay form with the app installed)
	dir   string
	log   string
	path  string
	env   []EnvVar
}

// plist is the job's plist: started at load, kept alive, its output in log, run in its working directory, PATH
// then the terminal's own variables (escaped, in the order the adapter names them); an entry with no name is left out.
// With app, AssociatedBundleIdentifiers carries appBundleID after ProgramArguments, so Login Items names the app.
func (a agent) plist() []byte {
	var b bytes.Buffer
	str := func(indent, v string) { fmt.Fprintf(&b, "%s<string>%s</string>\n", indent, esc(v)) }
	key := func(indent, k string) { fmt.Fprintf(&b, "%s<key>%s</key>\n", indent, k) }
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	key("\t", "Label")
	str("\t", a.label)
	key("\t", "ProgramArguments")
	b.WriteString("\t<array>\n")
	for _, arg := range a.args {
		str("\t\t", arg)
	}
	b.WriteString("\t</array>\n")
	if a.app {
		key("\t", "AssociatedBundleIdentifiers")
		b.WriteString("\t<array>\n")
		str("\t\t", appBundleID)
		b.WriteString("\t</array>\n")
	}
	key("\t", "WorkingDirectory")
	str("\t", a.dir)
	key("\t", "RunAtLoad")
	b.WriteString("\t<true/>\n")
	key("\t", "KeepAlive")
	b.WriteString("\t<true/>\n")
	key("\t", "StandardOutPath")
	str("\t", a.log)
	key("\t", "StandardErrorPath")
	str("\t", a.log)
	key("\t", "EnvironmentVariables")
	b.WriteString("\t<dict>\n")
	key("\t\t", "PATH")
	str("\t\t", a.path)
	for _, v := range a.env {
		if v.Name == "" {
			continue
		}
		key("\t\t", v.Name)
		str("\t\t", v.Value)
	}
	b.WriteString("\t</dict>\n</dict>\n</plist>\n")
	return b.Bytes()
}

// programArgs is a job's ProgramArguments for verb (serve or web), and whether it is the relay form:
// [<home>/.obor/bin/obor, from, kit, verb] when that file is executable — the signed binary at the fixed path
// hands the process to the kit's shim, which picks the kit's binary — and [<kit>/bin/obor, verb], the shim
// itself, otherwise (a checkout that never ran the installer has no such file). A plist written in the direct
// form differs from the relay form as from any other change, so the definition-current check calls the old
// form stale once the file appears and the next install rewrites it.
func programArgs(home, kit, verb string) ([]string, bool) {
	if home != "" {
		relay := filepath.Join(home, ".obor", "bin", "obor")
		if fi, err := os.Stat(relay); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return []string{relay, "from", kit, verb}, true
		}
	}
	return []string{filepath.Join(kit, "bin", "obor"), verb}, false
}

// agent is j's launchd definition, built when the backend is asked: the job's program in its working directory
// (programArgs), its output in j.log, the caller's PATH (stablePath) and variables; app when the program is the
// relay form and the obor app is installed.
func (launchdBackend) agent(j job) agent {
	args, relay := programArgs(j.home, j.kit, j.verb)
	return agent{label: j.id, args: args, app: relay && appInstalled(j.home), dir: j.dir,
		log: j.log, path: stablePath(j.path, j.fnmDir, j.home), env: j.env}
}

func esc(v string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(v))
	return b.String()
}

var workDir = regexp.MustCompile(`<key>WorkingDirectory</key>\s*<string>([^<]*)</string>`)

// installedRoot is the WorkingDirectory of the plist at path ("" with no plist; an error when it has none).
func installedRoot(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	m := workDir.FindSubmatch(b)
	if m == nil {
		return "", fmt.Errorf("%s names no WorkingDirectory", path)
	}
	var v struct {
		S string `xml:",chardata"`
	}
	if err := xml.Unmarshal([]byte("<s>"+string(m[1])+"</s>"), &v); err != nil {
		return "", err
	}
	return v.S, nil
}

// plistPATH is a plist's PATH entry: its key and its value, on their own lines as plist writes them.
var plistPATH = regexp.MustCompile(`(?ms)^[ \t]*<key>PATH</key>\n[ \t]*<string>.*?</string>\n`)

// withoutPATH is b with its PATH entry left out: the definition-current comparison, where a PATH difference
// alone does not stale the plist (each shell's PATH differs, the agent it names does not); the check adds the
// per-shell check below.
func withoutPATH(b []byte) []byte { return plistPATH.ReplaceAll(b, nil) }

// plistEnv is the EnvironmentVariables dict of a plist's text: its variables in order, XML-unescaped; none when
// the plist names no EnvironmentVariables.
func plistEnv(b []byte) ([]EnvVar, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "key" {
			continue
		}
		var name string
		if err := d.DecodeElement(&name, &se); err != nil {
			return nil, err
		}
		if name != "EnvironmentVariables" {
			continue
		}
		for {
			tok, err := d.Token()
			if errors.Is(err, io.EOF) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			if se, ok := tok.(xml.StartElement); ok {
				if se.Name.Local != "dict" {
					return nil, nil
				}
				return plistEnvDict(d)
			}
		}
	}
}

// plistEnvDict reads the key/string pairs of an EnvironmentVariables dict until its closing tag.
func plistEnvDict(d *xml.Decoder) ([]EnvVar, error) {
	var out []EnvVar
	var name string
	named := false
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "key":
				if err := d.DecodeElement(&name, &t); err != nil {
					return nil, err
				}
				named = true
			case "string":
				if !named {
					if err := d.Skip(); err != nil {
						return nil, err
					}
					continue
				}
				var value string
				if err := d.DecodeElement(&value, &t); err != nil {
					return nil, err
				}
				out = append(out, EnvVar{Name: name, Value: value})
				named = false
			default:
				if err := d.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				return out, nil
			}
		}
	}
}

// pathValue is b's PATH entry, unescaped; "" when b has no PATH entry.
func pathValue(b []byte) (string, error) {
	env, err := plistEnv(b)
	if err != nil {
		return "", err
	}
	for _, v := range env {
		if v.Name == "PATH" {
			return v.Value, nil
		}
	}
	return "", nil
}

// systemPATH is the PATH macOS gives an app: a plist written by a click on the obor app has it, and a terminal's CLI
// (herdr, rex), which obor web runs for the Terminal view, is not on it.
const systemPATH = "/usr/bin:/bin:/usr/sbin:/sbin"

// definitionCurrent: the plist on disk is the one an install would write, its PATH value left out, and the
// installed PATH is one stablePath would leave unchanged. So a PATH difference alone is current, and a PATH
// still holding a per-shell fnm entry (…/fnm_multishells/<id>/bin) is not: the next install writes the stable
// alias (or drops the entry) once. Nor is systemPATH when the caller has another PATH: the next install writes
// the caller's. Loaded is State.Current's other half, read by inspect.
func (b launchdBackend) definitionCurrent(j job) bool {
	file := b.file(j)
	want := b.agent(j)
	installed, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(withoutPATH(installed), withoutPATH(want.plist())) {
		return false
	}
	value, err := pathValue(installed)
	if err != nil || stablePath(value, j.fnmDir, j.home) != value {
		return false
	}
	if value == systemPATH && want.path != systemPATH {
		return false
	}
	return true
}

// inspect reads the job's file and asks launchd about its label once. A print that fails for any reason other
// than launchd not knowing the label is CouldNotAsk: the job's loaded, pid and current values then say nothing.
func (b launchdBackend) inspect(ctx context.Context, j job) State {
	st := State{File: b.file(j)}
	if _, err := os.Stat(st.File); err == nil {
		st.Installed = true
	}
	root, rerr := installedRoot(st.File)
	if rerr == nil {
		st.Owner = root
	} else {
		st.Err = rerr
	}
	pid, loaded, uerr := runPIDState(ctx, b.target(j))
	if uerr != nil {
		st.CouldNotAsk = true
		st.Err = uerr
		return st
	}
	st.PID, st.Loaded = pid, loaded
	st.Current = loaded && b.definitionCurrent(j)
	return st
}

// readPID asks launchd about the job's label once, refusing as could-not-ask when launchd cannot be asked.
func (b launchdBackend) readPID(ctx context.Context, j job) (pid int, loaded bool, err error) {
	pid, loaded, err = runPIDState(ctx, b.target(j))
	if err != nil {
		return 0, false, fmt.Errorf("could not ask launchd about %s: %w", j.id, err)
	}
	return pid, loaded, nil
}

// owner is the check a serve mutation runs before it touches launchd: the label's plist, when there is one,
// must name this root — another project's plist of the same label is not this one's to boot out, kickstart or
// overwrite — and a label launchd has loaded with no plist is one whose owner cannot be told. So nothing is
// done to another project's agent, nor to one nobody can claim, nor on a manager that could not be asked.
// pid and loaded are launchd's state of the label.
func (b launchdBackend) owner(ctx context.Context, j job) (pid int, loaded bool, err error) {
	file := b.file(j)
	root, err := installedRoot(file)
	if err != nil {
		return 0, false, err
	}
	if root != "" && filepath.Clean(root) != filepath.Clean(j.root) {
		return 0, false, fmt.Errorf("%s runs obor serve for %s, not %s: two projects named %q (rename one: config name)",
			file, root, j.root, j.name)
	}
	pid, loaded, err = b.readPID(ctx, j)
	if err != nil {
		return 0, false, err
	}
	if root == "" && loaded {
		return 0, false, fmt.Errorf("%s is loaded in launchd with no plist: cannot tell whose it is (launchctl bootout gui/%d/%s by hand)",
			j.id, j.uid, j.id)
	}
	return pid, loaded, nil
}

// mutationState is a mutation's opening read: a serve job's owner check, the web job's plain read.
func (b launchdBackend) mutationState(ctx context.Context, j job) (loaded bool, err error) {
	if j.checkOwner {
		_, loaded, err = b.owner(ctx, j)
		return loaded, err
	}
	_, loaded, err = b.readPID(ctx, j)
	return loaded, err
}

func (b launchdBackend) install(ctx context.Context, j job) (string, error) {
	loaded, err := b.mutationState(ctx, j)
	if err != nil {
		return "", err
	}
	return b.installJob(ctx, j, loaded)
}

// installJob writes the plist and loads it (bootstrap; one loaded before, as loaded says, is booted out first,
// so a reinstall takes the new plist). A bootstrap launchd refuses — the label it still knows, or half knows
// while the old one is torn down ("Bootstrap failed: 5: Input/output error" left the label gone) — is booted
// out and bootstrapped once more; an install that ends with the label not loaded is a FAIL naming the label's
// state and the next step.
func (b launchdBackend) installJob(ctx context.Context, j job, loaded bool) (string, error) {
	file := b.file(j)
	for _, dir := range []string{filepath.Dir(file), filepath.Dir(j.log)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if j.before != nil {
		if err := j.before(); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(file, b.agent(j).plist(), 0o644); err != nil {
		return "", err
	}
	if loaded {
		if err := b.bootout(ctx, j); err != nil {
			return "", err
		}
	}
	domain := fmt.Sprintf("gui/%d", j.uid)
	_, err := launchctl(ctx, callTimeout, "bootstrap", domain, file)
	if err != nil {
		_ = b.bootout(ctx, j) // not loaded at all: its error is the expected one
		if _, again := launchctl(ctx, callTimeout, "bootstrap", domain, file); again != nil {
			err = fmt.Errorf("%v; after a bootout, again: %v", err, again)
		} else {
			err = nil
		}
	}
	pid, loaded := runPID(ctx, true, b.target(j))
	switch {
	case err != nil && loaded:
		return "", fmt.Errorf("%v: %s is loaded (pid %d), maybe from the plist before this one: %s again", err, j.id, pid, j.retry)
	case err != nil:
		return "", fmt.Errorf("%v: %s is not loaded in launchd: %s again (launchctl print %s shows launchd's view)", err, j.id, j.retry, b.target(j))
	case !loaded:
		return "", fmt.Errorf("launchctl bootstrap %s %s returned, but %s is not loaded in launchd: %s again (log %s)",
			domain, file, j.id, j.retry, j.log)
	}
	return fmt.Sprintf("INSTALLED %s (%s; log %s)", j.id, file, j.log), nil
}

// bootout unloads the label (launchd stops its process first: up to its ExitTimeOut) and waits, up to settle,
// until launchd no longer knows it, so a bootstrap after it does not meet the label half torn down.
func (b launchdBackend) bootout(ctx context.Context, j job) error {
	_, err := launchctl(ctx, stopTimeout, "bootout", b.target(j))
	poll(ctx, func() (int, bool) { return runPID(ctx, true, b.target(j)) }, func(_ int, loaded bool) bool { return !loaded })
	return err
}

func (b launchdBackend) uninstall(ctx context.Context, j job) (string, error) {
	loaded, err := b.mutationState(ctx, j)
	if err != nil {
		return "", err
	}
	file := b.file(j)
	_, statErr := os.Stat(file)
	if !loaded && errors.Is(statErr, os.ErrNotExist) {
		return j.id + " is not installed", nil
	}
	if loaded {
		if err := b.bootout(ctx, j); err != nil {
			return "", err
		}
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return "UNINSTALLED " + j.id, nil
}

// restart kills the job's process and starts it again (kickstart -k): a new binary takes over. kickstart -k waits
// for the old process to exit (launchd's ExitTimeOut), so it runs under stopTimeout. A kickstart error is not the
// last word: launchd may have restarted the job all the same, so its pid is read (up to settle) — a new one is
// RESTARTED with a warning line, anything else a FAIL naming the state it left. Another project's label (owner):
// FAIL, nothing done; a manager that could not be asked: FAIL, nothing done.
func (b launchdBackend) restart(ctx context.Context, j job) (string, error) {
	old, loaded, err := b.owner(ctx, j)
	if err != nil {
		return "", err
	}
	if !loaded {
		return "", fmt.Errorf("%s is not installed (%s)", j.id, j.retry)
	}
	if j.before != nil {
		if err := j.before(); err != nil {
			return "", err
		}
	}
	_, err = launchctl(ctx, stopTimeout, "kickstart", "-k", b.target(j))
	if err == nil {
		return "RESTARTED " + j.id, nil
	}
	// The caller's deadline may be what ended launchctl: the read gets its own.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settle+callTimeout)
	defer cancel()
	restarted := func(pid int, loaded bool) bool { return loaded && pid != 0 && pid != old }
	pid, loaded := poll(rctx, func() (int, bool) { return runPID(rctx, true, b.target(j)) }, restarted)
	switch {
	case restarted(pid, loaded):
		return fmt.Sprintf("RESTARTED %s (pid %d)\nwarning: %v: serve restarted all the same (pid %d before)",
			j.id, pid, err, old), nil
	case !loaded:
		return "", fmt.Errorf("%v: %s is no longer loaded in launchd: %s", err, j.id, j.retry)
	case pid == 0:
		return "", fmt.Errorf("%v: %s is loaded but no serve runs (log %s): obor %s restart again", err, j.id, j.log, j.verb)
	}
	return "", fmt.Errorf("%v: %s still runs the old serve (pid %d), not restarted: obor %s restart again", err, j.id, pid, j.verb)
}

// listServes is the project launch agents installed for j's home: <home>/Library/LaunchAgents/obor.serve.*.plist.
func (launchdBackend) listServes(j job) ([]string, error) {
	return filepath.Glob(filepath.Join(j.home, "Library", "LaunchAgents", "obor.serve.*.plist"))
}

// lockWeb takes no lock: launchd's web verbs keep their own order (bootout, then bootstrap).
func (launchdBackend) lockWeb(context.Context, job) (func(), error) { return func() {}, nil }

// outside: launchd ends the job's process group only, so a session of its own is enough.
func (launchdBackend) outside(args []string) []string { return args }

// missingAppLine is the one line `obor serve install` prints when the obor app is not installed in j's home:
// the plists then carry no AssociatedBundleIdentifiers, so Login Items names no app.
func (launchdBackend) missingAppLine(j job) string {
	if appInstalled(j.home) {
		return ""
	}
	return fmt.Sprintf("warning: no obor.app at %s: the plists name no app in Login Items: run the installer (install.sh) again, then run obor serve install again",
		AppPath(j.home))
}

// poll reads a label's pid (pidFn) until done says so or settle has passed, every pollEvery: the last read.
func poll(ctx context.Context, pidFn func() (int, bool), done func(pid int, loaded bool) bool) (int, bool) {
	until := time.Now().Add(settle)
	for {
		pid, loaded := pidFn()
		if done(pid, loaded) || !time.Now().Before(until) {
			return pid, loaded
		}
		select {
		case <-ctx.Done():
			return pid, loaded
		case <-time.After(pollEvery):
		}
	}
}

var pidLine = regexp.MustCompile(`(?m)^\s*pid = (\d+)\s*$`)

// runPID is a label's PID in the flat form: launchctl print's pid while loaded (0: loaded, no process now); not
// loaded when launchd does not know the label, cannot be asked, or the host has no launchd (supported false).
func runPID(ctx context.Context, supported bool, target string) (pid int, loaded bool) {
	if !supported {
		return 0, false
	}
	pid, loaded, _ = runPIDState(ctx, target)
	return pid, loaded
}

// runPIDState is runPID with the third answer kept apart: a print that fails for any reason other than launchd
// not knowing the label (exit 113, "Could not find service") returns that failure instead of folding it into
// not loaded.
func runPIDState(ctx context.Context, target string) (pid int, loaded bool, err error) {
	out, err := launchctl(ctx, callTimeout, "print", target)
	if err != nil {
		if isNotLoaded(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if m := pidLine.FindStringSubmatch(out); m != nil {
		pid, _ = strconv.Atoi(m[1])
	}
	return pid, true, nil
}

// isNotLoaded is launchctl print's answer for a label launchd does not know.
func isNotLoaded(err error) bool {
	s := err.Error()
	return strings.Contains(s, "exit status 113") || strings.Contains(s, "Could not find service")
}

// The launchctl timeouts (a test that kills a kickstart lowers stopTimeout). callTimeout is for the calls launchd
// answers at once (print, bootstrap); stopTimeout for the ones that wait for the job to exit (kickstart -k, bootout:
// launchd's ExitTimeOut, 20s by default, before it SIGKILLs the job). settle is how long a verb reads launchd's
// state after a call that changes it, every pollEvery.
var (
	callTimeout = 10 * time.Second
	stopTimeout = 45 * time.Second
	settle      = 5 * time.Second
	pollEvery   = 250 * time.Millisecond
)

// ExecLaunchctl runs launchctl (from PATH) under ctx: its combined output. The launchd backend's every launchctl
// call goes through it, so a test answers for launchd in process and records the calls. A test replaces it (and
// puts it back).
var ExecLaunchctl = func(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
}

// launchctl runs launchctl (from PATH) under timeout; its error carries its output.
func launchctl(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := ExecLaunchctl(ctx, args...)
	if err != nil {
		msg := fmt.Sprintf("launchctl %s: %v", strings.Join(args, " "), err)
		if said := strings.TrimSpace(string(out)); said != "" {
			msg += ": " + said
		}
		return string(out), errors.New(msg)
	}
	return string(out), nil
}
