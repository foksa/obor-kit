package service

import "context"

// State is one job as its service manager reports it: the installed definition file, whether that definition is
// the one an install would write now, whether the manager has the job loaded and the process it runs, and the
// root the installed definition names. A failed manager query is CouldNotAsk, with Err naming why: Loaded, PID
// and Current then say nothing, and every mutation refuses. Err also names an unread installed definition
// (Owner then "").
type State struct {
	File        string // the installed definition's file ("" when the platform has no service manager)
	Installed   bool   // File is there
	Current     bool   // the definition on disk is the one Install would write now, and the job is loaded
	Loaded      bool   // the manager has the job loaded (active)
	PID         int    // the job's running process (0: none now)
	Owner       string // the root the installed definition names ("" when there is no file)
	CouldNotAsk bool   // the manager could not be asked (Err says why)
	Err         error  // why part of the state could not be read
}

// backend is the service manager inside the package: it alone knows its files, labels and commands. The caller
// types Service and Web build one job each; every verb goes through this interface.
type backend interface {
	name() string      // "launchd", "systemd"; "" when the platform has no service manager
	available() bool   // a manager is there
	file(j job) string // the job's installed definition file
	inspect(ctx context.Context, j job) State
	install(ctx context.Context, j job) (string, error)
	restart(ctx context.Context, j job) (string, error)
	uninstall(ctx context.Context, j job) (string, error)
	listServes(j job) ([]string, error) // the serve jobs' files installed for j's home
	// lockWeb serializes the web job's changes across projects where the manager needs it: the returned func
	// releases it. It wraps one verb's manager calls, never a wait for a serve (a serve's start ensures web).
	lockWeb(ctx context.Context, j job) (func(), error)
	// definitionEnv is the variables the job's installed definition holds (the plist's EnvironmentVariables on
	// launchd, the unit's Environment lines on systemd), in their order; nil when there is no definition or it
	// names none.
	definitionEnv(j job) []EnvVar
	// missingAppLine is the backend's missing-app warning: "" unless its definitions name an app it cannot find.
	missingAppLine(j job) string
	// outside is the command line that runs args, started by a job in a session of its own, so that the job's end does
	// not end it.
	outside(args []string) []string
}

// backendFor is the manager for a GOOS value (the caller's injected runtime.GOOS): launchd on darwin; on linux
// systemd's user manager when one answers and reads the user unit directory under home (xdgConfigHome: the
// caller's XDG_CONFIG_HOME); the explicit no-manager backend everywhere else.
func backendFor(goos, home, xdgConfigHome string) backend {
	switch goos {
	case "darwin":
		return launchdBackend{}
	case "linux":
		if dir, ok := systemdReachable(home, xdgConfigHome); ok {
			return systemdBackend{dir: dir}
		}
	}
	return noneBackend{}
}

// job is one service job in neutral terms: a serve job per project, the web job per machine. Each backend
// renders its own definition from these inputs when asked; nothing backend-specific is built here.
type job struct {
	id         string   // the job's manager name (launchd's label: obor.serve.<name>, obor.web)
	verb       string   // "serve" or "web": the program the job runs
	name       string   // serve: the project's config name (the owner message's); web: ""
	root       string   // serve: the project's root the installed definition must name; web: ""
	checkOwner bool     // serve: owner checks guard every mutation; web: none
	kit        string   // the obor kit: the job runs through ~/.obor/bin/obor when executable, else <kit>/bin/obor
	dir        string   // the job's working directory (serve: root; web: home)
	log        string   // where the job's stdout and stderr go
	path       string   // the caller's PATH (written through stablePath)
	env        []EnvVar // the terminal's variables as the caller has them (none: not written)
	home       string   // the user's home: the manager's files live under it
	uid        int      // the caller's user id (the manager's domain)
	before     func() error
	retry      string // the install verb's retry command ("obor serve install", "obor web open")
	fnmDir     string // the caller's FNM_DIR ("" : home's .local/share/fnm), for the definition's PATH
}

// noneBackend is the explicit no-service-manager backend: it refuses every mutation with Elsewhere and reports
// nothing installed or loaded.
type noneBackend struct{}

func (noneBackend) name() string    { return "" }
func (noneBackend) available() bool { return false }
func (noneBackend) file(job) string { return "" }
func (noneBackend) inspect(context.Context, job) State {
	return State{}
}
func (noneBackend) install(context.Context, job) (string, error) {
	return Elsewhere, nil
}
func (noneBackend) restart(context.Context, job) (string, error) {
	return Elsewhere, nil
}
func (noneBackend) uninstall(context.Context, job) (string, error) {
	return Elsewhere, nil
}
func (noneBackend) listServes(job) ([]string, error)             { return nil, nil }
func (noneBackend) lockWeb(context.Context, job) (func(), error) { return func() {}, nil }
func (noneBackend) definitionEnv(job) []EnvVar                   { return nil }
func (noneBackend) missingAppLine(job) string                    { return "" }
func (noneBackend) outside(args []string) []string               { return args }
