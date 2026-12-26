package service

import (
	"fmt"
	"strings"
	"testing"
)

// The systemd unit text and file: the kit shim with serve or web, the project root (home for web) as working
// directory, the job's PATH and the terminal's variables, Type=exec, Restart=always with its delay, append
// logs, WantedBy=default.target, in the user unit directory. Hostile values (spaces, %, $, backslash,
// Unicode) carry each directive's own escaping; a newline, a baked session variable, a bad variable name,
// a relative kit or XDG base, a path systemd would strip or read specially, and a name past systemd's
// limit are refused.
func TestSystemdUnit(t *testing.T) {
	serveGolden := `# Written by obor: its install rewrites this file and its uninstall removes it.
[Unit]
Description=obor serve

[Service]
Type=exec
ExecStart="/kit/bin/obor" serve
WorkingDirectory=/work/pj
Environment="PATH=/opt/bin:/usr/bin"
Environment="HERDR_SOCKET_PATH=/tmp/herdr.sock"
Restart=always
RestartSec=2
StandardOutput=append:/work/pj/.obor/state/logs/serve.log
StandardError=append:/work/pj/.obor/state/logs/serve.log

[Install]
WantedBy=default.target
`
	webGolden := `# Written by obor: its install rewrites this file and its uninstall removes it.
[Unit]
Description=obor web

[Service]
Type=exec
ExecStart="/kit/bin/obor" web
WorkingDirectory=/home/pj
Environment="PATH=/opt/bin:/usr/bin"
Environment="HERDR_SOCKET_PATH=/tmp/herdr.sock"
Restart=always
RestartSec=2
StandardOutput=append:/home/pj/.obor/web.log
StandardError=append:/home/pj/.obor/web.log

[Install]
WantedBy=default.target
`
	hostileGolden := `# Written by obor: its install rewrites this file and its uninstall removes it.
[Unit]
Description=obor serve

[Service]
Type=exec
ExecStart="/opt/kit 100%% $$x/bin/obor" serve
WorkingDirectory=/work/p j%%/$\ünïcodé
Environment="PATH=/opt/a b/bin:/opt/100%%/bin:/opt/$v/bin:/opt/back\\slash/bin"
Environment="HERDR_SOCKET_PATH=va l%%ue$\\x"
Restart=always
RestartSec=2
StandardOutput=append:/work/p j%%/$\ünïcodé/.obor/state/logs/serve.log
StandardError=append:/work/p j%%/$\ünïcodé/.obor/state/logs/serve.log

[Install]
WantedBy=default.target
`
	termEnv := []EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/herdr.sock"}}
	plain := Service{Name: "pj", Root: "/work/pj", Kit: "/kit", Home: "/home/pj",
		Path: "/opt/bin:/usr/bin", Env: termEnv}
	hostile := Service{Name: "p jünï", Root: "/work/p j%/$\\ünïcodé", Kit: "/opt/kit 100% $x",
		Home: "/home/p j", Path: "/opt/a b/bin:/opt/100%/bin:/opt/$v/bin:/opt/back\\slash/bin",
		Env: []EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "va l%ue$\\x"}}}
	withEnv := func(env []EnvVar) Service { s := plain; s.Env = env; return s }
	serveUnit := func(s Service) ([]byte, error) { return systemdBackend{}.unit(s.job()) }
	webUnit := func(w Web) ([]byte, error) { return systemdBackend{}.unit(w.job()) }
	serveFile := func(s Service, xdg string) (string, error) {
		if _, err := unitName(s.job()); err != nil {
			return "", err
		}
		dir, err := systemdUnitDir(s.Home, xdg)
		if err != nil {
			return "", err
		}
		return systemdBackend{dir: dir}.file(s.job()), nil
	}
	webFile := func(w Web, xdg string) (string, error) {
		dir, err := systemdUnitDir(w.Home, xdg)
		if err != nil {
			return "", err
		}
		return systemdBackend{dir: dir}.file(w.job()), nil
	}

	type refusal struct {
		name string
		unit func() ([]byte, error)
		file func() (string, error)
		want string
	}
	refuses := []refusal{
		{"a newline in the project root", func() ([]byte, error) {
			s := plain
			s.Root = "/work/p\nj"
			return serveUnit(s)
		}, nil, "holds a newline"},
		{"a newline in a variable value", func() ([]byte, error) {
			return serveUnit(withEnv([]EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h\nsock"}}))
		}, nil, "holds a newline"},
		{"a session bus variable", func() ([]byte, error) {
			return serveUnit(withEnv([]EnvVar{{Name: "DBUS_SESSION_BUS_ADDRESS", Value: "unix:path=/run/user/501/bus"}}))
		}, nil, "never baked into a unit"},
		{"a display variable", func() ([]byte, error) {
			return serveUnit(withEnv([]EnvVar{{Name: "DISPLAY", Value: ":0"}}))
		}, nil, "never baked into a unit"},
		{"a variable name that is no name", func() ([]byte, error) {
			return serveUnit(withEnv([]EnvVar{{Name: "BAD-NAME", Value: "x"}}))
		}, nil, "not a valid variable name"},
		{"PATH among the terminal variables", func() ([]byte, error) {
			return serveUnit(withEnv([]EnvVar{{Name: "PATH", Value: "/opt/bin"}}))
		}, nil, "terminal variables hold PATH"},
		{"a relative kit path", func() ([]byte, error) {
			s := plain
			s.Kit = "relative/kit"
			return serveUnit(s)
		}, nil, "is not absolute"},
		{"a relative XDG_CONFIG_HOME", nil, func() (string, error) {
			return serveFile(plain, "relative")
		}, "is not absolute"},
		{"a trailing space in the working directory", func() ([]byte, error) {
			s := plain
			s.Root = "/work/pj "
			return serveUnit(s)
		}, nil, "leading or trailing space"},
		{"a working directory ending in a backslash", func() ([]byte, error) {
			s := plain
			s.Root = "/work/pj\\"
			return serveUnit(s)
		}, nil, "ends in a backslash"},
		{"a '-' working directory", func() ([]byte, error) {
			return unitDef{description: "obor serve", prog: "/kit/bin/obor", verb: "serve",
				dir: "-relative", log: "/work/pj/x.log", path: "/usr/bin"}.bytes()
		}, nil, "reads specially"},
		{"a '~' working directory", func() ([]byte, error) {
			return unitDef{description: "obor serve", prog: "/kit/bin/obor", verb: "serve",
				dir: "~/pj", log: "/work/pj/x.log", path: "/usr/bin"}.bytes()
		}, nil, "reads specially"},
	}

	for _, c := range []struct {
		name        string
		unit        func() ([]byte, error)
		file        func() (string, error)
		wantUnit    string
		wantUnitErr string
		wantFile    string
		wantFileErr string
		alsoName    string
		alsoFile    string
		refusals    []refusal
	}{
		{"serve plain, XDG_CONFIG_HOME set",
			func() ([]byte, error) { return serveUnit(plain) },
			func() (string, error) { return serveFile(plain, "/home/pj/.config") },
			serveGolden, "", "/home/pj/.config/systemd/user/obor-serve-pj.service", "", "", "", nil},
		{"web plain, XDG_CONFIG_HOME unset",
			func() ([]byte, error) {
				return webUnit(Web{Kit: "/kit", Home: "/home/pj", Path: "/opt/bin:/usr/bin", Env: termEnv})
			},
			func() (string, error) { return webFile(Web{Home: "/home/pj"}, "") },
			webGolden, "", "/home/pj/.config/systemd/user/obor-web.service", "", "", "", nil},
		{"hostile values are quoted",
			func() ([]byte, error) { return serveUnit(hostile) },
			func() (string, error) { return serveFile(hostile, "/xdg config") },
			hostileGolden, "", "/xdg config/systemd/user/obor-serve-p\\x20j\\xc3\\xbcn\\xc3\\xaf.service", "", "", "", nil},
		{"refuses what would make a wrong unit",
			nil, nil, "", "", "", "", "", "", refuses},
		{"an overlong name",
			nil,
			func() (string, error) {
				return serveFile(Service{Name: strings.Repeat("a", 245), Home: "/home/pj"}, "")
			},
			"", "", "", "over systemd's 255-byte limit", "", "", nil},
		{"escaping cannot collide: a slash and a dash differ",
			nil,
			func() (string, error) { return serveFile(Service{Name: "a/b", Home: "/home/pj"}, "") },
			"", "", "/home/pj/.config/systemd/user/obor-serve-a-b.service", "", "a-b",
			"/home/pj/.config/systemd/user/obor-serve-a\\x2db.service", nil},
	} {
		if c.refusals != nil {
			for _, r := range c.refusals {
				if r.unit != nil {
					if _, err := r.unit(); err == nil || !strings.Contains(err.Error(), r.want) {
						t.Errorf("%s (%s): error %v, want it to name %q", c.name, r.name, err, r.want)
					}
				} else if _, err := r.file(); err == nil || !strings.Contains(err.Error(), r.want) {
					t.Errorf("%s (%s): error %v, want it to name %q", c.name, r.name, err, r.want)
				}
			}
			continue
		}
		if c.unit != nil {
			got, err := c.unit()
			if c.wantUnitErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantUnitErr) {
					t.Errorf("%s: unit error %v, want %q", c.name, err, c.wantUnitErr)
				}
			} else if err != nil {
				t.Errorf("%s: unit: %v", c.name, err)
			} else if string(got) != c.wantUnit {
				t.Errorf("%s: unit:\n%s\nwant:\n%s", c.name, got, c.wantUnit)
			}
		}
		if c.file != nil {
			got, err := c.file()
			switch {
			case c.wantFileErr != "":
				if err == nil || !strings.Contains(err.Error(), c.wantFileErr) {
					t.Errorf("%s: file error %v, want %q", c.name, err, c.wantFileErr)
				}
			case err != nil:
				t.Errorf("%s: file: %v", c.name, err)
			case got != c.wantFile:
				t.Errorf("%s: file %q, want %q", c.name, got, c.wantFile)
			}
			if c.alsoName != "" {
				also, err := serveFile(Service{Name: c.alsoName, Home: "/home/pj"}, "")
				if err != nil {
					t.Errorf("%s: second file: %v", c.name, err)
				} else if also != c.alsoFile {
					t.Errorf("%s: second file %q, want %q", c.name, also, c.alsoFile)
				} else if got == also {
					t.Errorf("%s: both names land on %q", c.name, got)
				}
			}
		}
	}
}

// The state table: captured systemctl show output maps to State — active, inactive but enabled, loaded
// without a file, not found, a foreign file, garbage. A loaded unit obor did not write carries Err and is
// never Current; an unreadable answer is CouldNotAsk.
func TestParseSystemdShow(t *testing.T) {
	file := "/home/pj/.config/systemd/user/obor-serve-pj.service"
	show := func(frag, wd, load, unitFile, active, sub, pid string) string {
		return fmt.Sprintf("FragmentPath=%s\nWorkingDirectory=%s\nLoadState=%s\nUnitFileState=%s\nActiveState=%s\nSubState=%s\nMainPID=%s\n",
			frag, wd, load, unitFile, active, sub, pid)
	}
	for _, c := range []struct {
		name    string
		show    string
		show2   string
		current bool
		want    State
		wantErr string
	}{
		{"active", show(file, "/work/pj", "loaded", "enabled", "active", "running", "4242"), "", true,
			State{File: file, Installed: true, Current: true, Loaded: true, PID: 4242, Owner: "/work/pj"}, ""},
		{"inactive but enabled", show(file, "/work/pj", "loaded", "enabled", "inactive", "dead", "0"), "", true,
			State{File: file, Installed: true, Current: true, Loaded: true, Owner: "/work/pj"}, ""},
		{"loaded without a file", show("", "/work/pj", "loaded", "transient", "active", "running", "4242"), "", true,
			State{File: file, Loaded: true, PID: 4242, Owner: "/work/pj"}, "loaded in systemd with no unit file"},
		{"not found", show("", "", "not-found", "", "inactive", "dead", "0"), "", true,
			State{File: file}, ""},
		{"a foreign file", show("/etc/systemd/system/obor-serve-pj.service", "/work/other", "loaded", "enabled", "active", "running", "4242"), "", true,
			State{File: file, Loaded: true, PID: 4242, Owner: "/work/other"}, "a file obor did not write"},
		{"garbage", "this is not show output\n",
			show(file, "/work/pj", "loaded", "enabled", "active", "running", "abc"), true,
			State{File: file, CouldNotAsk: true}, "could not ask systemd"},
	} {
		for _, out := range []string{c.show, c.show2} {
			if out == "" {
				continue
			}
			got := parseSystemdShow([]byte(out), file, c.current)
			if got.File != c.want.File || got.Installed != c.want.Installed || got.Current != c.want.Current ||
				got.Loaded != c.want.Loaded || got.PID != c.want.PID || got.Owner != c.want.Owner ||
				got.CouldNotAsk != c.want.CouldNotAsk {
				t.Errorf("%s: state %+v, want %+v", c.name, got, c.want)
			}
			if c.wantErr == "" {
				if got.Err != nil {
					t.Errorf("%s: err %v, want none", c.name, got.Err)
				}
			} else if got.Err == nil || !strings.Contains(got.Err.Error(), c.wantErr) {
				t.Errorf("%s: err %v, want it to name %q", c.name, got.Err, c.wantErr)
			}
		}
	}
}

// A command that must outlive the job leaves the unit's control group on systemd, and runs as it is elsewhere.
func TestOutside(t *testing.T) {
	t.Parallel()
	args := []string{"/kit/obor", "stop", "no agent for 24h"}
	if got, want := strings.Join(systemdBackend{}.outside(args), "|"),
		"systemd-run|--user|--scope|--quiet|--collect|--|/kit/obor|stop|no agent for 24h"; got != want {
		t.Errorf("systemd: %q, want %q", got, want)
	}
	for _, b := range []backend{launchdBackend{}, noneBackend{}} {
		if got := strings.Join(b.outside(args), "|"); got != strings.Join(args, "|") {
			t.Errorf("%q: %q, want the command as it is", b.name(), got)
		}
	}
}
