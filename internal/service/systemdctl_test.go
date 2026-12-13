package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain keeps every test off the real systemctl: a linux job meets no user manager unless the test installs a
// fake (fakeSystemctl), so the no-manager rows stay what a host without one gives.
func TestMain(m *testing.M) {
	ExecSystemctl = func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("systemctl: no user manager in the unit tests")
	}
	os.Exit(m.Run())
}

// fakeSystemd is an in-process systemctl --user (ExecSystemctl): it records every call (the arguments after
// --user) and keeps the manager's view of the units in dir: what daemon-reload read, enabled, ActiveState and pid.
// Its knobs: unitPath, the manager's UnitPath (dir with others around it); failShow, every show of a unit failing;
// failStart, the starts that fail (the unit is failed after one); failEnable and failRestart, the next enables and
// restarts that fail with the unit untouched; dropIns and frag, a unit's DropInPaths and a FragmentPath other than
// its file; barrier, a one-shot wait each caller (tagged by its ctx) makes at its first show.
type fakeSystemd struct {
	mu          sync.Mutex
	dir         string
	unitPath    string
	calls       []string
	units       map[string]*fakeUnit
	pid         int
	failShow    bool
	failStart   int
	failEnable  int
	failRestart int
	barrier     *barrier
}

// fakeUnit is one unit as the manager has it loaded.
type fakeUnit struct {
	frag    string // FragmentPath
	def     []byte // the definition the last daemon-reload read
	wd      string
	enabled bool
	active  string
	pid     int
	dropIns string
}

// tagKey tags a caller's ctx, so the fake's barrier and calls tell two concurrent callers apart.
type tagKey struct{}

// barrier holds each tagged caller's first show until every tag has arrived, or wait has passed.
type barrier struct {
	mu      sync.Mutex
	tags    int
	wait    time.Duration
	arrived map[any]bool
	all     chan struct{}
}

func (b *barrier) arrive(tag any) {
	b.mu.Lock()
	if b.arrived[tag] {
		b.mu.Unlock()
		return
	}
	b.arrived[tag] = true
	if len(b.arrived) == b.tags {
		close(b.all)
	}
	b.mu.Unlock()
	select {
	case <-b.all:
	case <-time.After(b.wait):
	}
}

// fakeSystemctl installs a fake user manager for home's unit directory and returns it.
func fakeSystemctl(t *testing.T, home string) *fakeSystemd {
	t.Helper()
	dir := filepath.Join(home, ".config", "systemd", "user")
	f := &fakeSystemd{dir: dir, unitPath: "/run/user/1000/systemd/user.control " + dir + " /etc/systemd/user",
		units: map[string]*fakeUnit{}, pid: 4242}
	was := ExecSystemctl
	ExecSystemctl = f.run
	t.Cleanup(func() { ExecSystemctl = was })
	return f
}

func (f *fakeSystemd) run(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) == 0 || args[0] != "--user" {
		return nil, fmt.Errorf("not a --user call: %q", args)
	}
	args = args[1:]
	unit := args[len(args)-1]
	if args[0] == "show" && f.barrier != nil && unit != "UnitPath" {
		if tag := ctx.Value(tagKey{}); tag != nil {
			f.mu.Lock()
			b := f.barrier
			f.mu.Unlock()
			b.arrive(tag)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, strings.Join(args, " "))
	u := f.units[unit]
	switch args[0] {
	case "show":
		if unit == "UnitPath" {
			return []byte("UnitPath=" + f.unitPath + "\n"), nil
		}
		if f.failShow {
			return nil, errors.New("exit status 1: Failed to connect to bus: No medium found")
		}
		return []byte(f.show(unit)), nil
	case "daemon-reload":
		f.reload()
	case "enable":
		if u == nil {
			return nil, fmt.Errorf("exit status 1: Unit file %s does not exist.", unit)
		}
		if f.failEnable > 0 {
			f.failEnable--
			return nil, fmt.Errorf("exit status 1: Failed to enable unit %s.", unit)
		}
		u.enabled = true
		if !supervisedStates[u.active] {
			if f.failStart > 0 {
				f.failStart--
				u.active, u.pid = "failed", 0
				return nil, fmt.Errorf("exit status 1: Job for %s failed because the control process exited with error code.", unit)
			}
			f.pid++
			u.active, u.pid = "active", f.pid
		}
	case "restart":
		if u == nil {
			return nil, fmt.Errorf("exit status 5: Unit %s not found.", unit)
		}
		if f.failRestart > 0 {
			f.failRestart--
			return nil, fmt.Errorf("exit status 1: Job for %s failed.", unit)
		}
		f.pid++
		u.active, u.pid = "active", f.pid
	case "disable":
		if u == nil {
			return nil, fmt.Errorf("exit status 1: Unit file %s does not exist.", unit)
		}
		u.enabled, u.active, u.pid = false, "inactive", 0
	case "stop":
		if u != nil {
			u.active, u.pid = "inactive", 0
		}
	case "reset-failed":
		if u != nil && u.active == "failed" {
			u.active = "inactive"
		}
	default:
		return nil, fmt.Errorf("unexpected systemctl call %q", strings.Join(args, " "))
	}
	return nil, nil
}

// reload is daemon-reload: each unit file in dir is read again; a unit whose file is gone is forgotten.
func (f *fakeSystemd) reload() {
	files, _ := filepath.Glob(filepath.Join(f.dir, "*.service"))
	seen := map[string]bool{}
	for _, file := range files {
		name := filepath.Base(file)
		seen[name] = true
		b, _ := os.ReadFile(file)
		wd, _ := unitRoot(b)
		u := f.units[name]
		if u == nil {
			u = &fakeUnit{active: "inactive"}
			f.units[name] = u
		}
		if u.frag == "" || u.frag == file {
			u.frag = file
		}
		u.def, u.wd = b, wd
	}
	for name, u := range f.units {
		if !seen[name] && u.frag == filepath.Join(f.dir, name) {
			delete(f.units, name)
		}
	}
}

// show is the unit's show answer: loaded from its fragment, or not-found.
func (f *fakeSystemd) show(unit string) string {
	u := f.units[unit]
	if u == nil {
		return "FragmentPath=\nWorkingDirectory=\nLoadState=not-found\nUnitFileState=\nActiveState=inactive\n" +
			"SubState=dead\nMainPID=0\nDropInPaths=\nNeedDaemonReload=no\n"
	}
	disk, err := os.ReadFile(filepath.Join(f.dir, unit))
	stale := "no"
	if u.frag == filepath.Join(f.dir, unit) && (err != nil || !bytes.Equal(disk, u.def)) {
		stale = "yes"
	}
	enabled := "disabled"
	if u.enabled {
		enabled = "enabled"
	}
	return fmt.Sprintf("FragmentPath=%s\nWorkingDirectory=%s\nLoadState=loaded\nUnitFileState=%s\nActiveState=%s\n"+
		"SubState=x\nMainPID=%d\nDropInPaths=%s\nNeedDaemonReload=%s\n", u.frag, u.wd, enabled, u.active, u.pid, u.dropIns, stale)
}

// mutations is the calls other than show: what the verbs did to the manager.
func (f *fakeSystemd) mutations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "show ") {
			out = append(out, c)
		}
	}
	return out
}

// running is the unit f has loaded, enabled and active from obor's file (nil: none), f's calls emptied.
func (f *fakeSystemd) running(t *testing.T, file string, def []byte) *fakeUnit {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, def, 0o644); err != nil {
		t.Fatal(err)
	}
	f.reload()
	u := f.units[filepath.Base(file)]
	f.pid++
	u.enabled, u.active, u.pid = true, "active", f.pid
	f.calls = nil
	return u
}

// linux is a project's serve job in a temp home on linux, its root inside the home.
func linux(t *testing.T) Service {
	home := t.TempDir()
	return Service{Name: "pj", Root: filepath.Join(home, "pj"), Kit: "/kit", Home: home, GOOS: "linux", Path: "/usr/bin"}
}

// mustUnit is s's unit text.
func mustUnit(t *testing.T, unit func() ([]byte, error)) []byte {
	t.Helper()
	b, err := unit()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The serve verbs on a fake user manager: install fresh, current, changed while running, refusing a foreign file,
// a shadowing unit and an overriding drop-in; a failed start and its rerun; restart; uninstall; a manager that
// could not be asked refusing every mutation. Each row names the calls made (shows aside), the line or the
// refusal, and the unit file and manager state it leaves.
func TestSystemdVerbs(t *testing.T) {
	type env struct {
		f    *fakeSystemd
		s    Service
		file string
		unit []byte // the unit an install writes now
	}
	old := func(e env) []byte {
		return bytes.Replace(e.unit, []byte(`"/kit/bin/obor"`), []byte(`"/old/bin/obor"`), 1)
	}
	for _, c := range []struct {
		name      string
		setup     func(t *testing.T, e env)
		act       func(ctx context.Context, e env) (string, error)
		wantLine  string // a prefix of the line
		wantErr   string // a part of the refusal
		wantCalls []string
		check     func(t *testing.T, e env)
	}{
		{name: "install, fresh: written, read, enabled and started",
			act:       func(ctx context.Context, e env) (string, error) { return e.s.Install(ctx) },
			wantLine:  "INSTALLED obor.serve.pj (",
			wantCalls: []string{"daemon-reload", "enable --now obor-serve-pj.service"},
			check: func(t *testing.T, e env) {
				if st := e.s.Inspect(context.Background()); !st.Installed || !st.Loaded || !st.Current || st.PID == 0 {
					t.Errorf("after a fresh install: %+v", st)
				}
			}},
		{name: "install, current and running: nothing restarted",
			setup:     func(t *testing.T, e env) { e.f.running(t, e.file, e.unit) },
			act:       func(ctx context.Context, e env) (string, error) { return e.s.Install(ctx) },
			wantLine:  "INSTALLED obor.serve.pj (",
			wantCalls: []string{"daemon-reload", "enable --now obor-serve-pj.service"},
			check: func(t *testing.T, e env) {
				if pid := e.f.units["obor-serve-pj.service"].pid; pid != 4243 {
					t.Errorf("pid %d after installing a current unit, want the running 4243", pid)
				}
			}},
		{name: "install, changed while running: rewritten and restarted",
			setup:     func(t *testing.T, e env) { e.f.running(t, e.file, old(e)) },
			act:       func(ctx context.Context, e env) (string, error) { return e.s.Install(ctx) },
			wantLine:  "INSTALLED obor.serve.pj (",
			wantCalls: []string{"daemon-reload", "enable --now obor-serve-pj.service", "restart obor-serve-pj.service"},
			check: func(t *testing.T, e env) {
				if pid := e.f.units["obor-serve-pj.service"].pid; pid == 4243 || pid == 0 {
					t.Errorf("pid %d after the restart, want a new one", pid)
				}
			}},
		{name: "install refuses a unit file obor did not write",
			setup: func(t *testing.T, e env) {
				e.f.running(t, e.file, bytes.TrimPrefix(e.unit, []byte(unitMarker)))
			},
			act:     func(ctx context.Context, e env) (string, error) { return e.s.Install(ctx) },
			wantErr: "is a unit file obor did not write",
		},
		{name: "install refuses a unit another file shadows",
			setup: func(t *testing.T, e env) {
				e.f.running(t, e.file, e.unit).frag = "/run/user/1000/systemd/user.control/obor-serve-pj.service"
			},
			act:     func(ctx context.Context, e env) (string, error) { return e.s.Install(ctx) },
			wantErr: "a file obor did not write",
		},
		{name: "install refuses a unit a drop-in overrides",
			setup: func(t *testing.T, e env) {
				e.f.running(t, e.file, e.unit).dropIns = "/usr/lib/systemd/user/service.d/10-timeout-abort.conf " +
					filepath.Join(e.f.dir, "obor-.service.d", "x.conf")
			},
			act:     func(ctx context.Context, e env) (string, error) { return e.s.Install(ctx) },
			wantErr: "obor-.service.d/x.conf overrides obor-serve-pj.service",
		},
		{name: "a manager that could not be asked: install, restart and uninstall refuse, nothing written",
			setup: func(t *testing.T, e env) { e.f.failShow = true },
			act: func(ctx context.Context, e env) (string, error) {
				for _, verb := range []func(context.Context) (string, error){e.s.Restart, e.s.Uninstall} {
					if line, err := verb(ctx); err == nil || !strings.Contains(err.Error(), "could not ask systemd") {
						return line, fmt.Errorf("a verb went on: %v", err)
					}
				}
				return e.s.Install(ctx)
			},
			wantErr: "could not ask systemd about obor-serve-pj.service",
			check: func(t *testing.T, e env) {
				if _, err := os.Stat(e.file); !os.IsNotExist(err) {
					t.Errorf("a unit file written on a manager that could not be asked: %v", err)
				}
			}},
		{name: "a failed start: FAIL, and the rerun resets and starts it",
			setup: func(t *testing.T, e env) { e.f.failStart = 1 },
			act: func(ctx context.Context, e env) (string, error) {
				if _, err := e.s.Install(ctx); err == nil || !strings.Contains(err.Error(), "did not start: obor serve install again") {
					return "", fmt.Errorf("the failed start: %v", err)
				}
				return e.s.Install(ctx)
			},
			wantLine: "INSTALLED obor.serve.pj (",
			wantCalls: []string{"daemon-reload", "enable --now obor-serve-pj.service",
				"daemon-reload", "reset-failed obor-serve-pj.service", "enable --now obor-serve-pj.service"},
		},
		{name: "install, enable fails after the reload: the rerun restarts the running unit",
			setup: func(t *testing.T, e env) {
				e.f.running(t, e.file, old(e))
				e.f.failEnable = 1
			},
			act: func(ctx context.Context, e env) (string, error) {
				if _, err := e.s.Install(ctx); err == nil || !strings.Contains(err.Error(), "did not start: obor serve install again") {
					return "", fmt.Errorf("the failed enable: %v", err)
				}
				if st := e.s.Inspect(context.Background()); st.Current || !st.Loaded || st.PID != 4243 {
					return "", fmt.Errorf("after the failed enable, a running unit on its old definition: %+v", st)
				}
				return e.s.Install(ctx)
			},
			wantLine: "INSTALLED obor.serve.pj (",
			wantCalls: []string{"daemon-reload", "enable --now obor-serve-pj.service",
				"daemon-reload", "enable --now obor-serve-pj.service", "restart obor-serve-pj.service"},
			check: func(t *testing.T, e env) {
				if pid := e.f.units["obor-serve-pj.service"].pid; pid == 4243 || pid == 0 {
					t.Errorf("pid %d after the rerun, want the restarted one", pid)
				}
				if st := e.s.Inspect(context.Background()); !st.Current || !st.Loaded {
					t.Errorf("after the rerun: %+v", st)
				}
				if _, err := os.Stat(e.file + ".restart-pending"); !os.IsNotExist(err) {
					t.Errorf("the pending-restart marker after the rerun: %v", err)
				}
			}},
		{name: "install, restart fails: the unit stays pending and the rerun restarts it",
			setup: func(t *testing.T, e env) {
				e.f.running(t, e.file, old(e))
				e.f.failRestart = 1
			},
			act: func(ctx context.Context, e env) (string, error) {
				if _, err := e.s.Install(ctx); err == nil || !strings.Contains(err.Error(), "still runs its old definition: obor serve install again") {
					return "", fmt.Errorf("the failed restart: %v", err)
				}
				if st := e.s.Inspect(context.Background()); st.Current || !st.Loaded || st.PID != 4243 {
					return "", fmt.Errorf("after the failed restart, a running unit on its old definition: %+v", st)
				}
				return e.s.Install(ctx)
			},
			wantLine: "INSTALLED obor.serve.pj (",
			wantCalls: []string{"daemon-reload", "enable --now obor-serve-pj.service", "restart obor-serve-pj.service",
				"daemon-reload", "enable --now obor-serve-pj.service", "restart obor-serve-pj.service"},
			check: func(t *testing.T, e env) {
				if pid := e.f.units["obor-serve-pj.service"].pid; pid == 4243 || pid == 0 {
					t.Errorf("pid %d after the rerun, want the restarted one", pid)
				}
				if st := e.s.Inspect(context.Background()); !st.Current || !st.Loaded {
					t.Errorf("after the rerun: %+v", st)
				}
				if _, err := os.Stat(e.file + ".restart-pending"); !os.IsNotExist(err) {
					t.Errorf("the pending-restart marker after the rerun: %v", err)
				}
			}},
		{name: "restart: a new pid",
			setup:     func(t *testing.T, e env) { e.f.running(t, e.file, e.unit) },
			act:       func(ctx context.Context, e env) (string, error) { return e.s.Restart(ctx) },
			wantLine:  "RESTARTED obor.serve.pj",
			wantCalls: []string{"restart obor-serve-pj.service"},
			check: func(t *testing.T, e env) {
				if st := e.s.Inspect(context.Background()); !st.Loaded || st.PID == 4243 || st.PID == 0 {
					t.Errorf("after the restart: %+v", st)
				}
			}},
		{name: "uninstall: disabled and stopped, removed, read again",
			setup:     func(t *testing.T, e env) { e.f.running(t, e.file, e.unit) },
			act:       func(ctx context.Context, e env) (string, error) { return e.s.Uninstall(ctx) },
			wantLine:  "UNINSTALLED obor.serve.pj",
			wantCalls: []string{"disable --now obor-serve-pj.service", "daemon-reload"},
			check: func(t *testing.T, e env) {
				if _, err := os.Stat(e.file); !os.IsNotExist(err) {
					t.Errorf("the unit file after the uninstall: %v", err)
				}
				if st := e.s.Inspect(context.Background()); st.Installed || st.Loaded {
					t.Errorf("after the uninstall: %+v", st)
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := linux(t)
			f := fakeSystemctl(t, s.Home)
			e := env{f: f, s: s, file: filepath.Join(f.dir, "obor-serve-pj.service"), unit: mustUnit(t, func() ([]byte, error) { return systemdBackend{}.unit(s.job()) })}
			if m := s.Manager(); m != "systemd" {
				t.Fatalf("precondition: manager %q, want systemd", m)
			}
			if got := s.File(); got != e.file {
				t.Fatalf("precondition: file %q, want %q", got, e.file)
			}
			if c.setup != nil {
				c.setup(t, e)
			}
			before, _ := os.ReadFile(e.file)
			line, err := c.act(context.Background(), e)
			switch {
			case c.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("line %q, error %v; want a refusal naming %q", line, err, c.wantErr)
				}
				if after, _ := os.ReadFile(e.file); !bytes.Equal(before, after) {
					t.Errorf("a refusal changed the unit file:\n%s", after)
				}
			case err != nil:
				t.Fatalf("error %v", err)
			case !strings.HasPrefix(line, c.wantLine):
				t.Errorf("line %q, want %q…", line, c.wantLine)
			}
			if got := strings.Join(f.mutations(), "\n"); got != strings.Join(c.wantCalls, "\n") {
				t.Errorf("calls:\n%s\nwant:\n%s", got, strings.Join(c.wantCalls, "\n"))
			}
			if c.wantErr == "" && strings.HasPrefix(c.wantLine, "INSTALLED") {
				if b, _ := os.ReadFile(e.file); !bytes.Equal(b, e.unit) {
					t.Errorf("the unit file after the install:\n%s\nwant:\n%s", b, e.unit)
				}
			}
			if c.check != nil {
				c.check(t, e)
			}
		})
	}
}

// The probe: a user manager whose UnitPath holds the unit directory is systemd; one that reads other directories
// (another HOME) or does not answer is no manager, and the verbs say to run serve yourself.
func TestSystemdProbe(t *testing.T) {
	s := linux(t)
	f := fakeSystemctl(t, s.Home)
	f.unitPath = "/home/someone/.config/systemd/user /etc/systemd/user"
	if m := s.Manager(); m != "" {
		t.Errorf("a manager reading another home: %q, want none", m)
	}
	if line, err := s.Install(context.Background()); err != nil || line != Elsewhere {
		t.Errorf("install with no manager for this home: %q, %v", line, err)
	}
	f.unitPath = "/run/user/1000/systemd/user.control " + f.dir
	failed := len(f.calls)
	if m := s.Manager(); m != "systemd" {
		t.Errorf("a manager reading this home, after probes that failed: %q, want systemd", m)
	}
	if len(f.calls) != failed+1 || f.calls[failed] != "show -p UnitPath" {
		t.Errorf("calls %q: want one more probe after the %d that failed", f.calls, failed)
	}
	_ = s.Manager()
	if len(f.calls) != failed+1 {
		t.Errorf("an answered probe asked again: %q", f.calls)
	}
}

// Two projects ensuring the web unit at once (it runs an old definition): the web lock lets one rewrite and
// restart it; the other's recheck under the lock finds it current, so the page is restarted once and the two
// verbs' calls do not interleave.
func TestSystemdWebEnsureAtOnce(t *testing.T) {
	home := t.TempDir()
	f := fakeSystemctl(t, home)
	w := Web{Kit: "/kit", Home: home, GOOS: "linux", Path: "/usr/bin"}
	unit := mustUnit(t, func() ([]byte, error) { return systemdBackend{}.unit(w.job()) })
	f.running(t, filepath.Join(f.dir, systemdWebUnit), bytes.Replace(unit, []byte(`"/kit/bin/obor"`), []byte(`"/old/bin/obor"`), 1))
	ctx := context.Background()
	for _, who := range []string{"A", "B"} {
		if st := w.Inspect(ctx); st.Current || !st.Loaded {
			t.Fatalf("precondition for %s: a running web with an old definition, got %+v", who, st)
		}
	}
	f.calls = nil
	f.barrier = &barrier{tags: 2, wait: 300 * time.Millisecond, arrived: map[any]bool{}, all: make(chan struct{})}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, who := range []string{"A", "B"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = w.Install(context.WithValue(ctx, tagKey{}, who))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("install %d: %v", i, err)
		}
	}
	restarts := 0
	for _, c := range f.mutations() {
		if c == "restart "+systemdWebUnit {
			restarts++
		}
	}
	if restarts != 1 {
		t.Errorf("%d restarts of the web unit, want 1: %q", restarts, f.mutations())
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, systemdWebUnit)); !bytes.Equal(b, unit) {
		t.Errorf("the web unit after both installs:\n%s", b)
	}
}

// The last-project rule: a project's removal leaves the web unit while another project's serve unit is installed
// (no call made to it); the last removal disables, removes and forgets it.
func TestSystemdWebUninstallLast(t *testing.T) {
	home := t.TempDir()
	f := fakeSystemctl(t, home)
	w := Web{Kit: "/kit", Home: home, GOOS: "linux", Path: "/usr/bin"}
	webFile := filepath.Join(f.dir, systemdWebUnit)
	f.running(t, webFile, mustUnit(t, func() ([]byte, error) { return systemdBackend{}.unit(w.job()) }))
	other := filepath.Join(f.dir, "obor-serve-other.service")
	if err := os.WriteFile(other, []byte(unitMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if line, err := w.UninstallLast(ctx); err != nil || line != "" {
		t.Errorf("one removal with another project's serve unit: %q, %v; want the page kept", line, err)
	}
	if got := f.mutations(); len(got) != 0 {
		t.Errorf("one removal touched the web unit: %q", got)
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	line, err := w.UninstallLast(ctx)
	if err != nil || line != "UNINSTALLED obor.web" {
		t.Errorf("the last removal: %q, %v", line, err)
	}
	if got, want := strings.Join(f.mutations(), "\n"), "disable --now obor-web.service\ndaemon-reload"; got != want {
		t.Errorf("the last removal's calls:\n%s\nwant:\n%s", got, want)
	}
	if _, err := os.Stat(webFile); !os.IsNotExist(err) {
		t.Errorf("the web unit file after the last removal: %v", err)
	}
}

// A systemd job in a home with no relay binary and no obor app: File, Inspect and Install need no launchd
// definition (no relay stat, no app stat): the unit runs the kit's shim directly, and there is no missing-app
// warning.
func TestSystemdJobWithoutRelayOrApp(t *testing.T) {
	s := linux(t)
	if _, err := os.Stat(filepath.Join(s.Home, ".obor", "bin", "obor")); !os.IsNotExist(err) {
		t.Fatalf("precondition: no relay binary in the home: %v", err)
	}
	if appInstalled(s.Home) {
		t.Fatal("precondition: no obor app in the home")
	}
	f := fakeSystemctl(t, s.Home)
	ctx := context.Background()
	if got, want := s.File(), filepath.Join(f.dir, "obor-serve-pj.service"); got != want {
		t.Fatalf("file %q, want %q", got, want)
	}
	if st := s.Inspect(ctx); st.Installed || st.Loaded || st.Current {
		t.Fatalf("state before the install: %+v", st)
	}
	if line := s.MissingAppLine(); line != "" {
		t.Errorf("missing-app warning on systemd: %q, want nothing", line)
	}
	line, err := s.Install(ctx)
	if err != nil || !strings.HasPrefix(line, "INSTALLED obor.serve.pj (") {
		t.Fatalf("install: %q, %v", line, err)
	}
	b, err := os.ReadFile(s.File())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `ExecStart="/kit/bin/obor" serve`) || strings.Contains(string(b), `"from"`) {
		t.Errorf("the unit does not run the kit's shim directly:\n%s", b)
	}
	if st := s.Inspect(ctx); !st.Installed || !st.Loaded || !st.Current {
		t.Errorf("state after the install: %+v", st)
	}
}
