// Package service holds the jobs a service manager keeps running for obor: one serve job per project and one
// web job per machine, so both outlive the pane (and herdr) they were typed in. The manager stays inside the
// package behind its backend (launchd on darwin, systemd's user manager on linux when one answers); on a platform
// with no service manager every mutation says to run obor serve yourself, and Inspect reports no manager, nothing
// installed, nothing loaded.
package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Elsewhere is every mutation's line on a platform with no service manager: nothing is done there.
const Elsewhere = "run `obor serve` yourself (no service manager on this platform)"

// appBundleID is the bundle identifier of the obor app in macos/obor.app/Contents/Info.plist: a plist carrying
// it in AssociatedBundleIdentifiers names that app in Login Items.
const appBundleID = "dev.foksa.obor.app"

// AppPath is the installed obor app: <home>/Applications/obor.app, where the installer puts it.
func AppPath(home string) string { return filepath.Join(home, "Applications", "obor.app") }

// appInstalled is whether the obor app is installed in home: its Contents/Info.plist is a regular file.
func appInstalled(home string) bool {
	if home == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(AppPath(home), "Contents", "Info.plist"))
	return err == nil && fi.Mode().IsRegular()
}

// EnvVar is one variable of the caller's environment a serve job must have: the terminal's own, as its adapter
// names them.
type EnvVar struct {
	Name, Value string
}

// Service is one project's job: obor serve for the project, kept alive by the platform's service manager.
type Service struct {
	Name   string   // the project's config name: the job is named for it
	Root   string   // the project's main checkout: the job's working directory
	Kit    string   // the obor kit: serve through ~/.obor/bin/obor when executable, else <Kit>/bin/obor (programArgs)
	Home   string   // the user's home: the manager's files live under it
	UID    int      // the caller's user id (the manager's domain; 0: the process's own, resolved by the backend)
	GOOS   string   // runtime.GOOS: the backend is chosen by it
	Path   string   // the caller's PATH (a manager's own has no claude, codex, herdr or jq)
	FNMDir string   // the caller's FNM_DIR ("" : <Home>/.local/share/fnm; for the job definition's PATH)
	XDG    string   // the caller's XDG_CONFIG_HOME ("": <Home>/.config; systemd's user unit directory is under it)
	Env    []EnvVar // the terminal's variables as the caller has them (none: not written)
}

// Web is the machine's page job: one per machine (obor web's page covers every project). It runs obor web
// (through ~/.obor/bin/obor when it is executable, else <Kit>/bin/obor) on its default listen and logs to
// ~/.obor/web.log, a machine path.
type Web struct {
	Kit    string   // the obor kit: web through ~/.obor/bin/obor when executable, else <Kit>/bin/obor (programArgs)
	Home   string   // the user's home: the manager's files live under it, the log in <Home>/.obor
	UID    int      // the caller's user id (the manager's domain; 0: the process's own, resolved by the backend)
	GOOS   string   // runtime.GOOS: the backend is chosen by it
	Path   string   // the caller's PATH
	FNMDir string   // the caller's FNM_DIR ("" : <Home>/.local/share/fnm; for the job definition's PATH)
	XDG    string   // the caller's XDG_CONFIG_HOME ("": <Home>/.config; systemd's user unit directory is under it)
	Env    []EnvVar // the terminal's variables as the caller has them (none: not written)
}

func (s Service) backend() backend { return backendFor(s.GOOS, s.Home, s.XDG) }
func (w Web) backend() backend     { return backendFor(w.GOOS, w.Home, w.XDG) }

// selfUID is uid, or the process's own user id when uid is 0: callers need not name their uid; the backend
// that needs the manager's domain resolves it here.
func selfUID(uid int) int {
	if uid != 0 {
		return uid
	}
	return os.Getuid()
}

// stablePath is path with each per-shell fnm entry (…/fnm_multishells/<id>/…) replaced by fnm's stable default
// alias when that directory exists, and dropped when it does not: the per-shell directory is gone with its shell,
// the alias is fnm's standing one. A replacement already on the PATH is not written again. Other entries are kept
// as they are, present or not. Both backends write a job with it.
func stablePath(path, fnmDir, home string) string {
	alias := fnmDefaultBin(fnmDir, home)
	sep := string(os.PathListSeparator)
	var out []string
	seen, replaced := map[string]bool{}, map[string]bool{}
	for _, entry := range strings.Split(path, sep) {
		if isFnmMultishell(entry) {
			if alias == "" || seen[alias] {
				continue
			}
			out, seen[alias], replaced[alias] = append(out, alias), true, true
			continue
		}
		if replaced[entry] {
			continue
		}
		out, seen[entry] = append(out, entry), true
	}
	return strings.Join(out, sep)
}

// fnmDefaultBin is fnmDir's (else home's .local/share/fnm) aliases/default/bin when it is a directory, else "".
func fnmDefaultBin(fnmDir, home string) string {
	dir := fnmDir
	if dir == "" {
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".local", "share", "fnm")
	}
	alias := filepath.Join(dir, "aliases", "default", "bin")
	if fi, err := os.Stat(alias); err != nil || !fi.IsDir() {
		return ""
	}
	return alias
}

// isFnmMultishell is entry's carrying a fnm_multishells/<id> component pair.
func isFnmMultishell(entry string) bool {
	parts := strings.Split(entry, "/")
	for i, p := range parts {
		if p == "fnm_multishells" && i+1 < len(parts) && parts[i+1] != "" {
			return true
		}
	}
	return false
}

func (s Service) job() job {
	return job{id: s.Label(), verb: "serve", name: s.Name, root: s.Root, checkOwner: true,
		kit: s.Kit, dir: s.Root, path: s.Path, env: s.Env,
		home: s.Home, uid: selfUID(s.UID), log: s.LogPath(), before: s.rotateLog,
		retry: "obor serve install", fnmDir: s.FNMDir}
}

func (w Web) job() job {
	return job{id: w.Label(), verb: "web", kit: w.Kit, dir: w.Home, path: w.Path, env: w.Env,
		home: w.Home, uid: selfUID(w.UID),
		log: w.LogPath(), retry: "obor web open", fnmDir: w.FNMDir}
}

// MissingAppLine is the backend's missing-app warning for the serve job: the line `obor serve install` prints
// when the obor app is not installed in the caller's home and the backend's definitions name an app (launchd's
// plists, in Login Items). "" when the app is there or the backend names no app.
func (s Service) MissingAppLine() string { return s.backend().missingAppLine(s.job()) }

// Outside is the command line that runs args so that they live on when the job ends; the job's process that starts it
// gives it a session of its own.
func (s Service) Outside(args []string) []string { return s.backend().outside(args) }

// Supported: the platform has a service manager (darwin's launchd, linux's systemd user manager when it answers).
func (s Service) Supported() bool { return s.backend().available() }

// Supported: the platform has a service manager (darwin's launchd, linux's systemd user manager when it answers).
func (w Web) Supported() bool { return w.backend().available() }

// Manager is the platform's service manager: "launchd" on darwin, "systemd" on linux, "" where there is none.
func (s Service) Manager() string { return s.backend().name() }

// Manager is the platform's service manager: "launchd" on darwin, "systemd" on linux, "" where there is none.
func (w Web) Manager() string { return w.backend().name() }

// File is the job's installed definition file ("" where the platform has no service manager).
func (s Service) File() string { return s.backend().file(s.job()) }

// File is the job's installed definition file ("" where the platform has no service manager).
func (w Web) File() string { return w.backend().file(w.job()) }

// installedAt is whether file is there ("" never is).
func installedAt(file string) bool {
	if file == "" {
		return false
	}
	_, err := os.Stat(file)
	return err == nil
}

// Installed is whether the job's definition file is there.
func (s Service) Installed() bool { return installedAt(s.File()) }

// DefinitionEnv is the variables the project's installed serve definition holds (the plist's EnvironmentVariables
// on launchd, the unit's Environment lines on systemd), in their order: nil when there is no definition or it names
// none. A read from a bare environment lays them over its own.
func (s Service) DefinitionEnv() []EnvVar { return s.backend().definitionEnv(s.job()) }

// Installed is whether the job's definition file is there.
func (w Web) Installed() bool { return installedAt(w.File()) }

// Inspect is the job as its manager reports it (State): installed path, current definition, loaded, pid and
// owner — with CouldNotAsk kept apart from not installed when the manager cannot be asked.
func (s Service) Inspect(ctx context.Context) State { return s.backend().inspect(ctx, s.job()) }

// Inspect is the job as its manager reports it (State): as Service.Inspect.
func (w Web) Inspect(ctx context.Context) State { return w.backend().inspect(ctx, w.job()) }

// Label is the job's manager name.
func (s Service) Label() string { return "obor.serve." + s.Name }

// Label is the web job's manager name: one per machine.
func (w Web) Label() string { return "obor.web" }

// ServeLog is the project's serve log (its stdout and stderr): .obor/state/logs/serve.log, by the check logs.
func ServeLog(root string) string {
	return filepath.Join(root, ".obor", "state", "logs", "serve.log")
}

// LogPath is where the job's serve writes (stdout and stderr): .obor/state/logs/serve.log, by the check logs.
func (s Service) LogPath() string { return ServeLog(s.Root) }

// LogPath is where the job's web writes (stdout and stderr): ~/.obor/web.log, a machine path, not a project's.
func (w Web) LogPath() string { return filepath.Join(w.Home, ".obor", "web.log") }

// MaxLog is the size over which a serve.log is moved aside: Install and Restart rename it, serve's own start copies
// it and truncates it in place.
const MaxLog = 5 << 20

// logOver is path's size over MaxLog (a missing log is not).
func logOver(path string) (bool, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return fi.Size() > MaxLog, nil
}

// rotateLog moves serve.log to serve.log.1 (replacing an old one) when it is over MaxLog. Install and Restart run
// outside serve and the manager's next spawn opens the new path, so they rename; serve's own start cannot
// (RotateServeLog). Missing or small: nothing.
func (s Service) rotateLog() error {
	log := s.LogPath()
	over, err := logOver(log)
	if err != nil || !over {
		return err
	}
	return os.Rename(log, log+".1")
}

// RotateServeLog is the rotation serve itself does at its start, re-execs included: a serve.log over MaxLog
// is copied to serve.log.1 (replacing an old one) and truncated in place. The manager keeps the fd it opened
// for serve — with O_APPEND — across a serve's respawn, and the re-exec keeps the same process's fds, so a
// rename here would leave the manager writing the moved file while a fresh serve.log stayed empty; truncating
// keeps that fd on the same, now empty, file, and its next write lands at offset 0. Missing or small: nothing.
func RotateServeLog(root string) error {
	log := ServeLog(root)
	over, err := logOver(log)
	if err != nil || !over {
		return err
	}
	src, err := os.Open(log)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(log + ".1")
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Truncate(log, 0)
}

// Install installs the job's definition and loads it, refusing another project's job and a manager that could
// not be asked first.
func (s Service) Install(ctx context.Context) (string, error) {
	if s.Supported() && s.Name == "" {
		return "", errors.New("the project has no name")
	}
	return s.backend().install(ctx, s.job())
}

// Install installs the web job's definition and loads it, refusing a manager that could not be asked first.
// Every project installs the same web job: its manager's web lock (lockWeb) holds the projects off each other.
func (w Web) Install(ctx context.Context) (string, error) {
	b, j := w.backend(), w.job()
	unlock, err := b.lockWeb(ctx, j)
	if err != nil {
		return "", err
	}
	defer unlock()
	return b.install(ctx, j)
}

// Restart restarts the job's process: a new binary takes over. Another project's job and a manager that could
// not be asked: FAIL, nothing done.
func (s Service) Restart(ctx context.Context) (string, error) {
	return s.backend().restart(ctx, s.job())
}

// Uninstall unloads the job (the manager stops its process first) and removes its definition. Another project's
// job and a manager that could not be asked: FAIL, nothing done.
func (s Service) Uninstall(ctx context.Context) (string, error) {
	return s.backend().uninstall(ctx, s.job())
}

// Uninstall unloads the web job and removes its definition, refusing a manager that could not be asked first,
// under the web lock as Install.
func (w Web) Uninstall(ctx context.Context) (string, error) {
	b, j := w.backend(), w.job()
	unlock, err := b.lockWeb(ctx, j)
	if err != nil {
		return "", err
	}
	defer unlock()
	return b.uninstall(ctx, j)
}

// UninstallLast unloads and removes the web job when no project's serve job is left: the page goes with the
// machine's last obor serve. "" (no error) when another project's job is there and the page stays. The serve
// jobs left are read under the web lock, so a project installing its serve and then web meanwhile is seen.
func (w Web) UninstallLast(ctx context.Context) (string, error) {
	b, j := w.backend(), w.job()
	if !b.available() {
		return Elsewhere, nil
	}
	unlock, err := b.lockWeb(ctx, j)
	if err != nil {
		return "", err
	}
	defer unlock()
	left, err := b.listServes(j)
	if err != nil {
		return "", err
	}
	if len(left) > 0 {
		return "", nil
	}
	return b.uninstall(ctx, j)
}

// Deadline is the most a verb (Install, Uninstall, Restart) may take: each bootout and kickstart (each systemctl
// call that waits for a job to stop or start) under stopTimeout, Install's retry included. Callers give their
// context at least this.
const Deadline = 3 * time.Minute
