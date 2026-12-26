package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// systemdBackend is systemd's user manager: one unit per job in dir, the user unit directory the manager reads
// (systemdReachable). Every systemctl call goes through ExecSystemctl, as systemctl --user, under a timeout.
type systemdBackend struct {
	dir string
}

func (systemdBackend) name() string    { return "systemd" }
func (systemdBackend) available() bool { return true }

// unitName is the job's unit: obor-serve-<escaped name>.service for a serve job, obor-web.service for web.
func unitName(j job) (string, error) {
	if j.verb == "web" {
		return systemdWebUnit, nil
	}
	return systemdServeUnitName(j.name)
}

// file is the job's unit file ("" when the project's name makes no unit name: the verbs then name why).
func (b systemdBackend) file(j job) string {
	unit, err := unitName(j)
	if err != nil {
		return ""
	}
	return filepath.Join(b.dir, unit)
}

// definitionEnv is the variables the installed unit holds (nil when there is no unit, it cannot be read, or it
// names none): the same read as launchd's definitionEnv.
func (b systemdBackend) definitionEnv(j job) []EnvVar {
	bts, err := os.ReadFile(b.file(j))
	if err != nil {
		return nil
	}
	return unitEnvVars(bts)
}

// ExecSystemctl runs systemctl (from PATH) with args under ctx: its stdout, and an error carrying its stderr. The
// systemd backend's every call goes through it, --user first, so a test answers for the user manager in process
// and records the calls. A test replaces it (and puts it back).
var ExecSystemctl = runSystemctl

func runSystemctl(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "systemctl", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if said := strings.TrimSpace(stderr.String()); said != "" {
			err = fmt.Errorf("%w: %s", err, said)
		}
	}
	return out, err
}

// systemctl runs systemctl --user args under timeout; its error names the call.
func systemctl(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := ExecSystemctl(ctx, append([]string{"--user"}, args...)...)
	if err != nil {
		return out, fmt.Errorf("systemctl --user %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// reachable holds the unit directories a user manager answered for: a probe that answered is not asked again in
// this process; one that did not is asked again at the next call.
var reachable struct {
	sync.Mutex
	dirs map[string]bool
}

// systemdReachable is the user unit directory under home (xdgConfigHome: the caller's XDG_CONFIG_HOME) and whether
// a user manager answers (systemctl --user show -p UnitPath) with that directory on its UnitPath: a manager that
// reads other directories (another HOME, another XDG_CONFIG_HOME) would never load a unit obor writes there.
func systemdReachable(home, xdgConfigHome string) (string, bool) {
	dir, err := systemdUnitDir(home, xdgConfigHome)
	if err != nil {
		return "", false
	}
	reachable.Lock()
	defer reachable.Unlock()
	if reachable.dirs[dir] {
		return dir, true
	}
	out, err := systemctl(context.Background(), callTimeout, "show", "-p", "UnitPath")
	if err != nil {
		return "", false
	}
	value, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "UnitPath=")
	if !ok {
		return "", false
	}
	for _, p := range strings.Fields(value) {
		if filepath.Clean(p) == dir {
			if reachable.dirs == nil {
				reachable.dirs = map[string]bool{}
			}
			reachable.dirs[dir] = true
			return dir, true
		}
	}
	return "", false
}

// systemdQueryProps are the properties inspect asks for: the state table's (systemdShowProps), the drop-ins that
// apply and whether the manager holds an older definition than the file.
var systemdQueryProps = append(append([]string{}, systemdShowProps...), "DropInPaths", "NeedDaemonReload")

// supervisedStates are the ActiveState values of a unit the manager keeps running (activating includes the wait
// before an automatic restart): such a unit is State.Loaded; inactive and failed ones need starting.
var supervisedStates = map[string]bool{"active": true, "activating": true, "reloading": true, "deactivating": true}

// unitState is the job's State with what the driver alone reads: whether the manager has the unit loaded at all
// (active or not), its ActiveState, whether the manager's definition is older than the file, whether a restart
// onto the reloaded definition is still pending, and the file's bytes.
type unitState struct {
	State
	known   bool   // LoadState=loaded: the manager has a definition of the unit, running or not
	active  string // ActiveState
	stale   bool   // NeedDaemonReload=yes: the manager holds a definition older than the file
	pending bool   // a restart onto the reloaded definition is pending (pendingRestartPath is there)
	disk    []byte // the unit file's content (nil: no file)
}

// pendingRestartPath is the marker beside a unit file recording that a running unit still runs the definition
// from before a daemon-reload. An install or restart writes it before that reload and removes it only after
// the restart onto the reloaded definition succeeds, or a fresh start runs that definition, so a failed
// enable or restart between reload and restart leaves inspection reporting the unit not current and the
// next install restarting it. NeedDaemonReload cannot carry this: the reload before the failed step already
// cleared it. The marker is obor's own record to write and remove, needing no clock: systemctl show's start
// timestamps read to the second, too coarse to order against the file's modification time.
func pendingRestartPath(file string) string { return file + ".restart-pending" }

// pendingRestart is whether the pending-restart marker is beside file.
func pendingRestart(file string) bool {
	_, err := os.Stat(pendingRestartPath(file))
	return err == nil
}

// markPendingRestart writes the pending-restart marker beside file.
func markPendingRestart(file string) error {
	return os.WriteFile(pendingRestartPath(file), nil, 0o644)
}

// clearPendingRestart removes the pending-restart marker beside file.
func clearPendingRestart(file string) error {
	if err := os.Remove(pendingRestartPath(file)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// supervised is whether the manager keeps the unit running (State.Loaded).
func (u unitState) supervised() bool { return u.known && supervisedStates[u.active] }

func (b systemdBackend) inspect(ctx context.Context, j job) State { return b.inspectUnit(ctx, j).State }

// inspectUnit reads the job's unit file and asks the manager about the unit once. The state table
// (parseSystemdShow) maps the answer; on it: Installed is the file there, Loaded the manager keeping the unit
// running (a loaded inactive unit needs starting), Owner the WorkingDirectory the file names, Current the file
// equal to the one an install writes now (its PATH aside, as launchd's: definitionCurrent) on a running unit the
// manager loaded from it with no restart onto a reloaded definition pending. Err names a unit file at obor's path
// that obor did not write, a unit the manager loaded with another working directory than the file's, and a
// drop-in that overrides the unit: none is obor's to change.
// A failed query is CouldNotAsk.
func (b systemdBackend) inspectUnit(ctx context.Context, j job) unitState {
	unit, err := unitName(j)
	if err != nil {
		return unitState{State: State{CouldNotAsk: true, Err: err}}
	}
	file := filepath.Join(b.dir, unit)
	disk, rerr := os.ReadFile(file)
	present := rerr == nil
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return unitState{State: State{File: file, Installed: true, CouldNotAsk: true, Err: rerr}}
	}
	equal := false
	if want, err := b.unit(j); err == nil && present {
		equal = definitionCurrentUnit(disk, want, j)
	}
	args := []string{"show"}
	for _, p := range systemdQueryProps {
		args = append(args, "-p", p)
	}
	out, err := systemctl(ctx, callTimeout, append(args, unit)...)
	if err != nil {
		return unitState{State: State{File: file, Installed: present, CouldNotAsk: true,
			Err: fmt.Errorf("could not ask systemd about %s: %w", unit, err)}, disk: disk}
	}
	u := unitState{State: parseSystemdShow(out, file, equal), disk: disk}
	u.Installed = present
	if u.CouldNotAsk {
		return u
	}
	props := showProps(out)
	u.known, u.active, u.stale = u.Loaded, props["ActiveState"], props["NeedDaemonReload"] == "yes"
	u.pending = pendingRestart(file)
	u.Loaded = u.supervised()
	u.Current = u.Current && u.Loaded && !u.stale && !u.pending
	if present && u.Err == nil {
		root, err := unitRoot(disk)
		switch {
		case !bytes.HasPrefix(disk, []byte(unitMarker)):
			u.Err = fmt.Errorf("%s is a unit file obor did not write: move it away, then %s", file, j.retry)
		case err != nil:
			u.Err = fmt.Errorf("%s: %w", file, err)
		case u.known && !u.stale && filepath.Clean(u.Owner) != filepath.Clean(root):
			u.Err = fmt.Errorf("systemd runs %s in %s, not in %s its file names: an override changes it (systemctl --user cat %s)",
				unit, u.Owner, root, unit)
		default:
			u.Owner = root
		}
	}
	if u.Err == nil {
		if d := overridingDropIn(props["DropInPaths"], unit); d != "" {
			u.Err = fmt.Errorf("%s overrides %s: obor does not change a unit someone else overrides (move it away, then %s)",
				d, unit, j.retry)
		}
	}
	if u.Err != nil {
		u.Current = false
	}
	return u
}

// overridingDropIn is the first drop-in in paths (DropInPaths, space-separated) made for this unit: one in
// <unit>.d or in a dash-prefix's directory (obor-.service.d, obor-serve-.service.d), "" when there is none.
// A type-wide drop-in (service.d, which distributions ship for every service) is the system's and stays.
func overridingDropIn(paths, unit string) string {
	for _, p := range strings.Fields(paths) {
		dir, ok := strings.CutSuffix(filepath.Base(filepath.Dir(p)), ".d")
		if !ok {
			continue
		}
		if dir == unit {
			return p
		}
		if prefix, ok := strings.CutSuffix(dir, "-.service"); ok && strings.HasPrefix(unit, prefix+"-") {
			return p
		}
	}
	return ""
}

// unitRoot is the WorkingDirectory a unit file obor wrote names (its %% unescaped).
func unitRoot(b []byte) (string, error) {
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "WorkingDirectory="); ok {
			return strings.ReplaceAll(v, "%%", "%"), nil
		}
	}
	return "", errors.New("the unit file names no WorkingDirectory")
}

// unitEnvLine parses one Environment= line as bytes writes it: one quoted, C-escaped NAME=VALUE assignment (the
// unescaped name and value), ok false for any other line.
func unitEnvLine(line string) (EnvVar, bool) {
	v, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), `Environment="`)
	if !ok || len(v) < 2 || !strings.HasSuffix(v, `"`) {
		return EnvVar{}, false
	}
	name, value, ok := strings.Cut(unquoteUnitEnv(v[:len(v)-1]), "=")
	if !ok || name == "" {
		return EnvVar{}, false
	}
	return EnvVar{Name: name, Value: value}, true
}

// unitEnvVars is a unit's Environment lines in order, unescaped.
func unitEnvVars(b []byte) []EnvVar {
	var out []EnvVar
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := unitEnvLine(line); ok {
			out = append(out, v)
		}
	}
	return out
}

// unitPATH splits a unit's text into the text without its PATH line and that line's value, unescaped ("" with
// no PATH line).
func unitPATH(b []byte) (rest, path string) {
	var kept []string
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if v, ok := unitEnvLine(line); ok && v.Name == "PATH" && path == "" {
			path = v.Value
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, ""), path
}

// unquoteUnitEnv undoes quoteUnitEnv's escaping inside the quotes: \\ and \" stand for \ and ", %% for %.
func unquoteUnitEnv(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '\\' && i+1 < len(v):
			i++
			b.WriteByte(v[i])
		case v[i] == '%' && i+1 < len(v) && v[i+1] == '%':
			i++
			b.WriteByte('%')
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// definitionCurrentUnit: the unit file installed is the one an install would write, its PATH line left out, and
// the installed PATH is one stablePath would leave unchanged: a PATH difference alone is current (each shell's
// PATH differs), a PATH still holding a per-shell fnm entry is not (launchd's definitionCurrent).
func definitionCurrentUnit(installed, want []byte, j job) bool {
	rest, path := unitPATH(installed)
	wantRest, _ := unitPATH(want)
	return rest == wantRest && stablePath(path, j.fnmDir, j.home) == path
}

// mutationState is a mutation's opening read: a manager that could not be asked, a unit obor cannot claim (Err)
// and, for a serve job, a unit file naming another project's root refuse it, nothing done.
func (b systemdBackend) mutationState(ctx context.Context, j job) (unitState, error) {
	u := b.inspectUnit(ctx, j)
	if u.CouldNotAsk || u.Err != nil {
		return u, u.Err
	}
	if j.checkOwner && u.Owner != "" && filepath.Clean(u.Owner) != filepath.Clean(j.root) {
		return u, fmt.Errorf("%s runs obor serve for %s, not %s: two projects named %q (rename one: config name)",
			u.File, u.Owner, j.root, j.name)
	}
	return u, nil
}

// install writes the unit file (atomically, when it differs), reloads the manager, enables and starts the unit,
// and restarts a running one whose definition changed (or that runs a definition older than its file, or whose
// restart onto a reloaded definition is pending). A running one needing that restart is marked before the reload
// and unmarked only after the restart succeeds, so a failed step leaves inspection reporting it not current and
// the rerun restarting it. A unit that failed is reset first, so a start limit it hit does not refuse the rerun.
// Each step's failure is a FAIL naming what is done and the retry; every step is one a rerun repeats or skips.
// It ends with the unit running from obor's file, or a FAIL naming the state it found.
func (b systemdBackend) install(ctx context.Context, j job) (string, error) {
	u, err := b.mutationState(ctx, j)
	if err != nil {
		return "", err
	}
	want, err := b.unit(j)
	if err != nil {
		return "", err
	}
	file, unit := u.File, filepath.Base(u.File)
	for _, dir := range []string{b.dir, filepath.Dir(j.log)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if j.before != nil {
		if err := j.before(); err != nil {
			return "", err
		}
	}
	changed := !bytes.Equal(u.disk, want)
	if changed {
		if err := writeFileAtomic(file, want); err != nil {
			return "", err
		}
	}
	if u.supervised() && (changed || u.stale) {
		if err := markPendingRestart(file); err != nil {
			return "", fmt.Errorf("%v: %s is written, but its pending restart is not recorded: %s again", err, file, j.retry)
		}
	}
	if _, err := systemctl(ctx, callTimeout, "daemon-reload"); err != nil {
		return "", fmt.Errorf("%v: %s is written, systemd has not read it: %s again", err, file, j.retry)
	}
	if u.known && u.active == "failed" {
		if _, err := systemctl(ctx, callTimeout, "reset-failed", unit); err != nil {
			return "", fmt.Errorf("%v: %s again", err, j.retry)
		}
	}
	if _, err := systemctl(ctx, stopTimeout, "enable", "--now", unit); err != nil {
		return "", fmt.Errorf("%v: %s did not start: %s again (log %s)", err, unit, j.retry, j.log)
	}
	if u.supervised() && (changed || u.stale || u.pending) {
		if _, err := systemctl(ctx, stopTimeout, "restart", unit); err != nil {
			return "", fmt.Errorf("%v: %s still runs its old definition: %s again (log %s)", err, unit, j.retry, j.log)
		}
		if err := clearPendingRestart(file); err != nil {
			return "", fmt.Errorf("%v: %s restarted onto its new definition, but its pending restart is not cleared: %s again (log %s)", err, unit, j.retry, j.log)
		}
	} else if !u.supervised() {
		// The enable above started the unit on the definition now loaded (a fresh start, or one a failed
		// attempt left stopped), so a pending-restart marker from that attempt is cleared.
		if err := clearPendingRestart(file); err != nil {
			return "", fmt.Errorf("%v: %s started on its new definition, but its pending restart is not cleared: %s again (log %s)", err, unit, j.retry, j.log)
		}
	}
	after := b.inspectUnit(ctx, j)
	switch {
	case after.CouldNotAsk || after.Err != nil:
		return "", fmt.Errorf("%v: after the install: %s again", after.Err, j.retry)
	case !after.Loaded:
		return "", fmt.Errorf("systemctl --user enable --now %s returned, but %s is %s in systemd: %s again (log %s)",
			unit, unit, after.active, j.retry, j.log)
	}
	return fmt.Sprintf("INSTALLED %s (%s; log %s)", j.id, file, j.log), nil
}

// writeFileAtomic writes data to path through a temporary file in its directory and a rename, so systemd never
// reads half a unit. The temporary file's name starts with a dot: no unit name.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// restart restarts the unit (systemctl restart; a definition older than its file is reloaded first, marked
// pending before that reload as in install): a new binary takes over, and a successful restart clears the
// pending-restart marker. A restart that returns an error is read once more: a new pid running is RESTARTED
// with a warning line, anything else a FAIL naming the state. Another project's unit, a unit obor cannot claim,
// a manager that could not be asked: FAIL, nothing done.
func (b systemdBackend) restart(ctx context.Context, j job) (string, error) {
	u, err := b.mutationState(ctx, j)
	if err != nil {
		return "", err
	}
	if !u.Installed || !u.known {
		return "", fmt.Errorf("%s is not installed (%s)", j.id, j.retry)
	}
	unit := filepath.Base(u.File)
	if j.before != nil {
		if err := j.before(); err != nil {
			return "", err
		}
	}
	if u.supervised() && (u.stale || u.pending) {
		if err := markPendingRestart(u.File); err != nil {
			return "", fmt.Errorf("%v: %s not restarted: its pending restart is not recorded", err, unit)
		}
	}
	if u.stale {
		if _, err := systemctl(ctx, callTimeout, "daemon-reload"); err != nil {
			return "", fmt.Errorf("%v: %s not restarted", err, unit)
		}
	}
	_, err = systemctl(ctx, stopTimeout, "restart", unit)
	if err == nil {
		if err := clearPendingRestart(u.File); err != nil {
			return "", fmt.Errorf("%v: %s restarted, but its pending restart is not cleared: obor %s restart again", err, unit, j.verb)
		}
		return "RESTARTED " + j.id, nil
	}
	// The caller's deadline may be what ended systemctl: the read gets its own.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	after := b.inspectUnit(rctx, j)
	switch {
	case !after.CouldNotAsk && after.Loaded && after.PID != 0 && after.PID != u.PID:
		if cerr := clearPendingRestart(u.File); cerr != nil {
			return fmt.Sprintf("RESTARTED %s (pid %d)\nwarning: %v: %s restarted all the same (pid %d before); %v: its pending restart is not cleared: obor %s restart again",
				j.id, after.PID, err, j.verb, u.PID, cerr, j.verb), nil
		}
		return fmt.Sprintf("RESTARTED %s (pid %d)\nwarning: %v: %s restarted all the same (pid %d before)",
			j.id, after.PID, err, j.verb, u.PID), nil
	case after.CouldNotAsk:
		return "", fmt.Errorf("%v; then %v", err, after.Err)
	case !after.Loaded:
		return "", fmt.Errorf("%v: %s is %s in systemd (log %s): obor %s restart again", err, unit, after.active, j.log, j.verb)
	}
	return "", fmt.Errorf("%v: %s still runs pid %d, not restarted: obor %s restart again", err, unit, after.PID, j.verb)
}

// uninstall disables and stops the unit (systemctl disable --now), removes its file and marker and reloads the
// manager. A unit whose file is already gone (an uninstall that stopped before its reload) is stopped and its enablement
// link removed instead, so the rerun finishes. Another project's unit, a unit obor cannot claim, a manager that
// could not be asked: FAIL, nothing done.
func (b systemdBackend) uninstall(ctx context.Context, j job) (string, error) {
	u, err := b.mutationState(ctx, j)
	if err != nil {
		return "", err
	}
	if !u.Installed && !u.known {
		_ = clearPendingRestart(u.File) // a marker an earlier uninstall left beside the gone unit
		return j.id + " is not installed", nil
	}
	file, unit := u.File, filepath.Base(u.File)
	again := "run the uninstall again"
	switch {
	case u.Installed:
		if _, err := systemctl(ctx, stopTimeout, "disable", "--now", unit); err != nil {
			return "", fmt.Errorf("%v: nothing removed: %s", err, again)
		}
	case u.supervised():
		if _, err := systemctl(ctx, stopTimeout, "stop", unit); err != nil {
			return "", fmt.Errorf("%v: %s", err, again)
		}
	}
	if !u.Installed {
		link := filepath.Join(b.dir, "default.target.wants", unit)
		if fi, err := os.Lstat(link); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(link); err != nil {
				return "", err
			}
		}
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, err := systemctl(ctx, callTimeout, "daemon-reload"); err != nil {
		return "", fmt.Errorf("%v: %s is stopped and removed, systemd has not forgotten it: %s", err, unit, again)
	}
	if err := clearPendingRestart(file); err != nil {
		return "", fmt.Errorf("%v: %s is stopped and removed, but its pending-restart marker is left: %s", err, unit, again)
	}
	return "UNINSTALLED " + j.id, nil
}

// listServes is the project units installed in the user unit directory: obor-serve-*.service.
func (b systemdBackend) listServes(job) ([]string, error) {
	return filepath.Glob(filepath.Join(b.dir, "obor-serve-*.service"))
}

// outside: systemd ends every process in the unit's control group, whatever its session, so args run in a scope of
// their own.
func (systemdBackend) outside(args []string) []string {
	return append([]string{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--"}, args...)
}

// missingAppLine: systemd units name no app, so there is no warning.
func (systemdBackend) missingAppLine(job) string { return "" }

// lockWeb takes the machine's web lock (<home>/.obor/web.lock) for one web verb: every project installs and
// removes the same unit, and the verb's opening read must still hold when it acts. It waits up to Deadline (and
// ctx) for another project's verb to finish.
func (b systemdBackend) lockWeb(ctx context.Context, j job) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, Deadline)
	defer cancel()
	return lockFile(ctx, filepath.Join(j.home, ".obor", "web.lock"))
}
