// Package service holds the jobs a service manager keeps running for obor: one serve job per project and one
// web job per machine, so both outlive the pane (and herdr) they were typed in. The manager stays inside the
// package behind its backend (launchd on darwin); on a platform with no service manager every mutation
// says to run obor serve yourself, and Inspect reports no manager, nothing installed, nothing loaded.
package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Elsewhere is every mutation's line on a platform with no service manager: nothing is done there.
const Elsewhere = "run `obor serve` yourself (no service manager on this platform)"

// AppBundleID is the bundle identifier of the obor app in macos/obor.app/Contents/Info.plist: a plist carrying
// it in AssociatedBundleIdentifiers names that app in Login Items.
const AppBundleID = "dev.foksa.obor.app"

// AppPath is the installed obor app: <home>/Applications/obor.app, where the installer puts it.
func AppPath(home string) string { return filepath.Join(home, "Applications", "obor.app") }

// AppInstalled is whether the obor app is installed in home: its Contents/Info.plist is a regular file.
func AppInstalled(home string) bool {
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
	UID    int      // the caller's user id (the manager's domain)
	GOOS   string   // runtime.GOOS: the backend is chosen by it
	Path   string   // the caller's PATH (a manager's own has no claude, codex, herdr or jq)
	FNMDir string   // the caller's FNM_DIR ("" : <Home>/.local/share/fnm; for the job definition's PATH)
	Env    []EnvVar // the terminal's variables as the caller has them (none: not written)
}

// Web is the machine's page job: one per machine (obor web's page covers every project). It runs obor web
// (through ~/.obor/bin/obor when it is executable, else <Kit>/bin/obor) on its default listen and logs to
// ~/.obor/web.log, a machine path.
type Web struct {
	Kit    string   // the obor kit: web through ~/.obor/bin/obor when executable, else <Kit>/bin/obor (programArgs)
	Home   string   // the user's home: the manager's files live under it, the log in <Home>/.obor
	UID    int      // the caller's user id (the manager's domain)
	GOOS   string   // runtime.GOOS: the backend is chosen by it
	Path   string   // the caller's PATH
	FNMDir string   // the caller's FNM_DIR ("" : <Home>/.local/share/fnm; for the job definition's PATH)
	Env    []EnvVar // the terminal's variables as the caller has them (none: not written)
}

func (s Service) backend() backend { return backendFor(s.GOOS) }
func (w Web) backend() backend     { return backendFor(w.GOOS) }

func (s Service) job() job {
	return job{id: s.Label(), verb: "serve", name: s.Name, root: s.Root, checkOwner: true,
		home: s.Home, uid: s.UID, def: s.agent(), log: s.LogPath(), before: s.rotateLog,
		retry: "obor serve install", fnmDir: s.FNMDir}
}

func (w Web) job() job {
	return job{id: w.Label(), verb: "web", home: w.Home, uid: w.UID, def: w.agent(), log: w.LogPath(),
		retry: "obor web open", fnmDir: w.FNMDir}
}

// Supported: the platform has a service manager (darwin's launchd).
func (s Service) Supported() bool { return s.backend().available() }

// Supported: the platform has a service manager (darwin's launchd).
func (w Web) Supported() bool { return w.backend().available() }

// Manager is the platform's service manager: "launchd" on darwin, "" where there is none.
func (s Service) Manager() string { return s.backend().name() }

// Manager is the platform's service manager: "launchd" on darwin, "" where there is none.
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

// PlistPath is the job's launchd plist path. Adapter for callers that still name plists; new callers use File,
// Installed and Inspect.
func (s Service) PlistPath() string { return launchdBackend{}.file(s.job()) }

// PlistPath is the web job's launchd plist path. Adapter, as Service.PlistPath.
func (w Web) PlistPath() string { return launchdBackend{}.file(w.job()) }

// Plist is the job's launchd plist: obor serve in the project, started at load, kept alive, its output in
// LogPath, the caller's PATH and the terminal's own variables (Env). Adapter for callers that still render
// plists; the backend writes it at install.
func (s Service) Plist() []byte { return s.agent().plist() }

// Plist is the web job's launchd plist: as Service.Plist, from the user's home.
func (w Web) Plist() []byte { return w.agent().plist() }

// PID is the job's process in the flat form: loaded says the manager knows the job, pid its running process
// (0: none now). Where the manager cannot be asked it reads as not loaded; Inspect keeps that case apart.
func (s Service) PID(ctx context.Context) (pid int, loaded bool) {
	return s.backend().pid(ctx, s.job())
}

// PID is the web job's process: as Service.PID.
func (w Web) PID(ctx context.Context) (pid int, loaded bool) {
	return w.backend().pid(ctx, w.job())
}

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

// Current: the definition on disk is the one Install would write now (a PATH difference alone is current,
// unless the installed PATH still holds a per-shell fnm entry) and the manager has the job loaded (init's
// rerun and start leave such a job alone instead of restarting its serve).
func (s Service) Current(ctx context.Context) bool { return s.Inspect(ctx).Current }

// Current: as Service.Current, for the web job.
func (w Web) Current(ctx context.Context) bool { return w.Inspect(ctx).Current }

// Install installs the job's definition and loads it, refusing another project's job and a manager that could
// not be asked first.
func (s Service) Install(ctx context.Context) (string, error) {
	if s.Supported() && s.Name == "" {
		return "", errors.New("the project has no name")
	}
	return s.backend().install(ctx, s.job())
}

// Install installs the web job's definition and loads it, refusing a manager that could not be asked first.
func (w Web) Install(ctx context.Context) (string, error) {
	return w.backend().install(ctx, w.job())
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

// Uninstall unloads the web job and removes its definition, refusing a manager that could not be asked first.
func (w Web) Uninstall(ctx context.Context) (string, error) {
	return w.backend().uninstall(ctx, w.job())
}

// UninstallLast unloads and removes the web job when no project's serve job is left: the page goes with the
// machine's last obor serve. "" (no error) when another project's job is there and the page stays.
func (w Web) UninstallLast(ctx context.Context) (string, error) {
	if !w.Supported() {
		return Elsewhere, nil
	}
	left, err := w.backend().listServes(w.Home)
	if err != nil {
		return "", err
	}
	if len(left) > 0 {
		return "", nil
	}
	return w.Uninstall(ctx)
}

// Deadline is the most a verb (Install, Uninstall, Restart) may take: each bootout and kickstart under stopTimeout,
// Install's retry included. Callers give their context at least this.
const Deadline = 3 * time.Minute
