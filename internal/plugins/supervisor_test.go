package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/sysproc"
)

// rig is a machine's plugin files in a temp state home, with a supervisor whose processes are fakes. Its tests run in a
// synctest bubble, so the poll, the backoff and the stable run are on the bubble's clock.
type rig struct {
	t    *testing.T
	home string
	path string // PATH
	out  *safeBuffer

	mu        sync.Mutex
	runs      []*fakeRun
	refuse    error // what a launch answers
	slowStop  time.Duration
	processes []sysproc.Process
	differ    int      // what the check of a git plugin's checkout answers
	unread    error    // and its error
	show      error    // what the desktop answers a note with
	told      []string // the notes shown and withdrawn, in order
}

// fakeRun is one launched process.
type fakeRun struct {
	pid  int
	at   time.Time
	spec startSpec
	out  io.Writer
	done chan Exit
	told bool // stop was called
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	r := &rig{t: t, home: filepath.Join(dir, "home"), path: filepath.Join(dir, "bin"), out: &safeBuffer{}}
	for _, d := range []string{r.home, r.path} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *rig) env(k string) (string, bool) {
	v, ok := map[string]string{"OBOR_STATE_HOME": r.home, "HOME": "/home/x", "PATH": r.path, "LANG": "C.UTF-8",
		"OBOR_ROLE": "lead", "SECRET_OF_WEB": "x"}[k]
	return v, ok
}

// plugin writes a linked plugin's directory with its manifest, the keys of extra added or replaced, and a script it runs.
func (r *rig) plugin(name string, extra map[string]any) Entry {
	r.t.Helper()
	dir := filepath.Join(filepath.Dir(r.home), "code-"+name)
	m := map[string]any{"api": 1, "name": name, "version": "1.0.0", "description": "A test plugin",
		"run": map[string]any{"command": []string{"./run.sh"}}}
	for k, v := range extra {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		r.t.Fatal(err)
	}
	write(r.t, filepath.Join(dir, ManifestFile), string(b), 0o644)
	write(r.t, filepath.Join(dir, "run.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	return Entry{Name: name, Source: dir, Linked: true, Enabled: true}
}

// needsBun is the extra of a plugin that needs the program bun, which bun puts on the rig's PATH or takes away.
var needsBun = map[string]any{"needs": map[string]any{"programs": []string{"bun"}}}

func (r *rig) bun(there bool) {
	r.t.Helper()
	path := filepath.Join(r.path, "bun")
	if there {
		write(r.t, path, "#!/bin/sh\n", 0o755)
	} else if err := os.Remove(path); err != nil {
		r.t.Fatal(err)
	}
}

func write(t *testing.T, path, text string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), perm); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) list(entries ...Entry) {
	r.t.Helper()
	if _, err := UpdateList(r.env, func(l *List) error { l.Plugins = entries; return nil }); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) launch(spec startSpec, out io.Writer, _ time.Duration) (*process, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refuse != nil {
		return nil, r.refuse
	}
	f := &fakeRun{pid: 1000 + len(r.runs), at: time.Now(), spec: spec, out: out, done: make(chan Exit, 1)}
	r.runs = append(r.runs, f)
	slow := r.slowStop
	return &process{pid: f.pid, done: f.done, stop: sync.OnceFunc(func() {
		r.mu.Lock()
		f.told = true
		r.mu.Unlock()
		time.AfterFunc(slow, func() { f.done <- Exit{Code: -1, Signal: "SIGTERM"} })
	})}, nil
}

func (r *rig) table(context.Context) ([]sysproc.Process, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.processes), nil
}

func (r *rig) started() []*fakeRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.runs)
}

// supervisor is a supervisor over the rig's fakes.
func (r *rig) supervisor() *Supervisor {
	return &Supervisor{Env: r.env, Shim: "/kit/bin/obor", Version: "v0.64.0", Out: r.out, launch: r.launch,
		processes: r.table,
		Checkout: func(context.Context, string, string) (int, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.differ, r.unread
		},
		Notify: func(_ context.Context, n osnotify.Note) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.told = append(r.told, "note "+n.Key+": "+n.Title+": "+n.Body)
			return r.show
		},
		Withdraw: func(_ context.Context, key string) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.told = append(r.told, "withdraw "+key)
			return nil
		}}
}

// run starts s and returns what stops it and waits for its end.
func (r *rig) run(s *Supervisor) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	synctest.Wait()
	return sync.OnceFunc(func() { cancel(); <-done })
}

// pass lets d go by and everything that is then due happen.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (r *rig) state(name string) PluginState {
	r.t.Helper()
	st, err := LoadState(r.env)
	if err != nil {
		r.t.Fatal(err)
	}
	return st.Plugins[name]
}

// Each reason a plugin does not start is its state with the reason, and no process; an enabled one that passes runs.
func TestSupervisorStates(t *testing.T) {
	other := map[string]string{"darwin": "linux"}[runtime.GOOS]
	if other == "" {
		other = "darwin"
	}
	required := map[string]any{"settings": []map[string]any{{"key": "chat", "title": "Chat id", "type": "string", "required": true}}}
	stored := func(file string) func(*rig, *Entry) {
		return func(r *rig, e *Entry) {
			p, _ := SettingsPath(r.env, e.Name)
			write(r.t, p, file, 0o600)
		}
	}
	for _, c := range []struct {
		name    string
		extra   map[string]any
		edit    func(r *rig, e *Entry)
		gitPath bool
		state   string // "": not in state.json
		reason  string // a part of it
		runs    int
	}{
		{name: "enabled", state: StateRunning, runs: 1},
		{name: "git plugin in a path", gitPath: true, state: StateRunning, runs: 1},
		{name: "not in the list", edit: func(_ *rig, e *Entry) { e.Name = "another" }},
		{name: "disabled", edit: func(_ *rig, e *Entry) { e.Enabled = false }, state: StateDisabled},
		{name: "missing program", extra: map[string]any{"needs": map[string]any{"programs": []string{"bun"}}},
			state: StateCannotStart, reason: "bun is not on obor web's PATH"},
		{name: "missing command", extra: map[string]any{"run": map[string]any{"command": []string{"bun", "main.ts"}}},
			state: StateCannotStart, reason: "bun is not on obor web's PATH"},
		{name: "a needed program that is there", extra: map[string]any{"needs": map[string]any{"programs": []string{"bun"}}},
			edit:  func(r *rig, _ *Entry) { write(r.t, filepath.Join(r.path, "bun"), "#!/bin/sh\n", 0o755) },
			state: StateRunning, runs: 1},
		{name: "a script that cannot be run", extra: map[string]any{"run": map[string]any{"command": []string{"./no.sh"}}},
			state: StateCannotStart, reason: "is not there or cannot be run"},
		{name: "missing required setting", extra: required, state: StateNeedsSettings, reason: "Chat id is not set"},
		{name: "a stored value of the wrong type", extra: required, edit: stored(v1(`{"chat":5}`)),
			state: StateNeedsSettings, reason: "the stored value does not fit, enter it again: Chat id"},
		{name: "a secret under a setting that is none", extra: required, edit: stored(v1(`{"chat":{"secret":"hunter2"}}`)),
			state: StateNeedsSettings, reason: "the stored value does not fit, enter it again: Chat id"},
		{name: "settings in a form without a version", extra: required, edit: stored(`{"chat":"hunter2"}`),
			state: StateNeedsSettings, reason: SettingsFormReason()},
		{name: "settings that do not load", extra: required, edit: stored(`{"chat":"hunter2"`),
			state: StateNeedsSettings, reason: "settings must be a JSON object"},
		{name: "wrong platform", extra: map[string]any{"platforms": []string{other}},
			state: StateCannotStart, reason: "it runs only on " + other + "; this is " + runtime.GOOS},
		{name: "too new api", extra: map[string]any{"api": 2},
			state: StateCannotStart, reason: "it needs plugin api 2; this obor speaks api 1"},
		{name: "too new min_obor", extra: map[string]any{"min_obor": "0.66.0"},
			state: StateCannotStart, reason: "it needs obor 0.66.0 or later; this is 0.64.0"},
		{name: "another name in the manifest", extra: map[string]any{"name": "other"},
			state: StateCannotStart, reason: "names the plugin other, the list names it demo"},
		{name: "broken manifest", extra: map[string]any{"version": ""},
			state: StateCannotStart, reason: "obor-plugin.json does not load: version is required"},
		{name: "no directory", edit: func(_ *rig, e *Entry) { e.Source += "-gone" },
			state: StateCannotStart, reason: "its directory is not there"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				var e Entry
				wantDir := ""
				if c.gitPath {
					commit := strings.Repeat("a", 40)
					root, err := CodeDir(r.env, "demo", commit)
					if err != nil {
						t.Fatal(err)
					}
					wantDir = filepath.Join(root, "sub")
					write(t, filepath.Join(wantDir, ManifestFile),
						`{"api":1,"name":"demo","version":"1.0.0","description":"A test plugin","run":{"command":["./run.sh"]}}`, 0o644)
					write(t, filepath.Join(wantDir, "run.sh"), "#!/bin/sh\nexit 0\n", 0o755)
					e = Entry{Name: "demo", Source: "file:///repo", Commit: commit, Path: "sub", Enabled: true}
				} else {
					e = r.plugin("demo", c.extra)
				}
				if c.edit != nil {
					c.edit(r, &e)
				}
				if e.Name == "demo" {
					r.list(e)
				} else {
					r.list()
				}
				stop := r.run(r.supervisor())
				defer stop()
				pass(5 * time.Second)
				got := r.state("demo")
				if got.State != c.state || !strings.Contains(got.Reason, c.reason) || (c.reason == "") != (got.Reason == "") {
					t.Errorf("state %q, reason %q; want %q, %q", got.State, got.Reason, c.state, c.reason)
				}
				if strings.Contains(got.Reason, "hunter2") {
					t.Errorf("reason %q holds a stored value", got.Reason)
				}
				if n := len(r.started()); n != c.runs {
					t.Errorf("%d processes started, want %d", n, c.runs)
				}
				if (got.PID != 0) != (c.runs > 0) {
					t.Errorf("state names pid %d with %d processes", got.PID, c.runs)
				}
				if c.gitPath {
					runs := r.started()
					if len(runs) != 1 || runs[0].spec.dir != wantDir {
						t.Errorf("git path start dir = %v, want %q", func() string {
							if len(runs) == 0 {
								return ""
							}
							return runs[0].spec.dir
						}(), wantDir)
					}
				}
			})
		})
	}
}

// An exit, whatever its code, is followed by a restart after 1, 2, 4 and 8 s; the fifth in a row is failing, tried
// every 60 s; a run of 30 s ends failing, sets the wait back to 1 s and starts the count over.
func TestSupervisorBackoff(t *testing.T) {
	for _, code := range []int{0, 1} {
		t.Run(fmt.Sprintf("exit %d", code), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.list(r.plugin("demo", nil))
				stop := r.run(r.supervisor())
				defer stop()
				exit := func(runs int) PluginState {
					t.Helper()
					if n := len(r.started()); n != runs {
						t.Fatalf("precondition: %d runs, want %d", n, runs)
					}
					r.started()[runs-1].done <- Exit{Code: code}
					synctest.Wait()
					return r.state("demo")
				}
				for i, wait := range []time.Duration{1, 2, 4, 8, 60, 60} {
					wait *= time.Second
					want := StateRestarting
					if i >= 4 {
						want = StateFailing
					}
					at := time.Now()
					got := exit(i + 1)
					if got.State != want || got.PID != 0 || got.LastExit == nil || got.LastExit.Code != code ||
						!got.NextStart.Equal(at.Add(wait)) {
						t.Fatalf("after exit %d: %+v; want %s, no pid, exit %d, next start in %s", i+1, got, want, code, wait)
					}
					pass(wait - time.Millisecond)
					if n := len(r.started()); n != i+1 {
						t.Fatalf("restart %d came before its %s", i+1, wait)
					}
					pass(time.Millisecond)
					if n := len(r.started()); n != i+2 {
						t.Fatalf("restart %d did not come after %s", i+1, wait)
					}
				}
				if got := r.state("demo"); got.State != StateFailing || got.PID == 0 || got.Restarts != 6 {
					t.Fatalf("a failing plugin's new run: %+v; want still failing, with its pid and 6 restarts", got)
				}
				pass(stableAfter)
				if got := r.state("demo"); got.State != StateRunning {
					t.Fatalf("after a run of %s: %q, want running", stableAfter, got.State)
				}
				at := time.Now()
				if got := exit(7); got.State != StateRestarting || !got.NextStart.Equal(at.Add(time.Second)) {
					t.Errorf("the exit after a long run: %+v; want restarting in 1 s", got)
				}
				pass(time.Second)
				for i, wait := range []time.Duration{2, 4, 8, 16} { // the long run's exit is none of the five
					if got := exit(8 + i); got.State != StateRestarting {
						t.Fatalf("short exit %d after a long run: %q, want restarting", i+1, got.State)
					}
					pass(wait * time.Second)
				}
				if got := exit(12); got.State != StateFailing {
					t.Errorf("the fifth short exit after a long run: %q, want failing", got.State)
				}
			})
		})
	}
}

// The list, the settings file and the address for other devices change while the supervisor runs: each change starts,
// stops or restarts its plugin and no other, with no backoff; a list that does not load changes nothing.
func TestSupervisorFollowsChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.slowStop = 2 * time.Second
		demo, other := r.plugin("demo", map[string]any{"settings": []map[string]any{{"key": "n", "title": "N", "type": "number", "default": 5}}}),
			r.plugin("other", nil)
		url, known := "https://one.ts.net", true
		s := r.supervisor()
		s.WebURL = func(context.Context) (string, bool) { r.mu.Lock(); defer r.mu.Unlock(); return url, known }
		stop := r.run(s)
		defer stop()
		last := func(want int, name string) *fakeRun {
			t.Helper()
			runs := r.started()
			if len(runs) != want || !slices.Contains(runs[want-1].spec.env, "OBOR_PLUGIN_NAME="+name) {
				t.Fatalf("%d runs, want %d, the last one %s", len(runs), want, name)
			}
			return runs[want-1]
		}
		poll := pollEvery + time.Millisecond

		r.list(demo)
		pass(poll)
		first := last(1, "demo")
		if !slices.Contains(first.spec.env, "OBOR_WEB_URL=https://one.ts.net") {
			t.Errorf("the first start has no address: %q", first.spec.env)
		}
		r.list(demo, other)
		pass(poll)
		kept := last(2, "other")
		if first.told {
			t.Error("adding a plugin stopped another")
		}

		listPath, _ := ListPath(r.env)
		good, err := os.ReadFile(listPath)
		if err != nil {
			t.Fatal(err)
		}
		write(t, listPath, "{", 0o600)
		pass(poll)
		if first.told || kept.told || !strings.Contains(r.out.String(), "is not a JSON object") {
			t.Errorf("a broken list: stopped %v %v, said %q; want both running and the error", first.told, kept.told, r.out)
		}
		write(t, listPath, string(good), 0o600)

		set, _ := SettingsPath(r.env, "demo")
		write(t, set, v1(`{"n":7,"gone":"x"}`), 0o600)
		pass(poll)
		if got := r.state("demo"); got.State != StateStopping || got.PID != first.pid || !first.told {
			t.Fatalf("a changed setting: %+v, told %v; want stopping, its pid still there", got, first.told)
		}
		pass(r.slowStop)
		last(3, "demo")
		effective, _ := EffectiveSettingsPath(r.env, "demo")
		if b, _ := os.ReadFile(effective); string(b) != "{\n  \"n\": 7\n}\n" {
			t.Errorf("the effective settings after the change: %s; want n alone, not the key the manifest does not have", b)
		}

		demo.Restarts++
		r.list(demo, other)
		pass(poll + r.slowStop)
		run4 := last(4, "demo")

		demo.Enabled = false
		r.list(demo, other)
		pass(poll + r.slowStop)
		if got := r.state("demo"); got.State != StateDisabled || got.PID != 0 || !run4.told {
			t.Errorf("a disabled plugin: %+v, told %v", got, run4.told)
		}

		r.mu.Lock()
		url, known = "", false
		r.mu.Unlock()
		pass(urlEvery + poll)
		if kept.told {
			t.Error("an address that cannot be read restarted a plugin")
		}
		r.mu.Lock()
		known = true
		r.mu.Unlock()
		pass(urlEvery + poll + r.slowStop)
		if env := last(5, "other").spec.env; !kept.told || slices.ContainsFunc(env, func(v string) bool { return strings.HasPrefix(v, "OBOR_WEB_URL") }) {
			t.Errorf("a removed address: told %v, environment %q; want a restart without OBOR_WEB_URL", kept.told, env)
		}

		r.list()
		pass(poll + r.slowStop)
		if st, err := LoadState(r.env); err != nil || len(st.Plugins) != 0 {
			t.Errorf("after both were removed: %+v, %v", st, err)
		}
		last(5, "other")
	})
}

// An entry marked as being removed stops its plugin, as stopping, and only then loses its files and itself; no other
// plugin is touched, and a new add of the name runs. One that was marked before obor web started never starts. Files that
// cannot be deleted are tried again, and an obor web that ends in the middle leaves the rest to the next.
func TestSupervisorRemoves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.slowStop = 2 * time.Second
		demo, other := r.plugin("demo", nil), r.plugin("other", nil)
		marked := demo
		marked.Removing = true
		data, _ := DataDir(r.env, "demo")
		kept := filepath.Join(data, "kept")
		left := func(entry, file bool) {
			t.Helper()
			l, err := LoadList(r.env)
			_, ferr := os.Stat(kept)
			if err != nil || (l.Index("demo") >= 0) != entry || (ferr == nil) != file || l.Index("other") < 0 {
				t.Fatalf("the list %+v, %v, the file %v; want the entry %v, the file %v", l, err, ferr, entry, file)
			}
		}
		poll := pollEvery + time.Millisecond

		r.list(demo, other)
		stop := r.run(r.supervisor())
		write(t, kept, "x", 0o600)
		r.list(marked, other)
		pass(poll)
		if got := r.state("demo"); got.State != StateStopping || got.PID == 0 {
			t.Fatalf("a marked plugin: %+v, want stopping with its pid", got)
		}
		left(true, true)
		pass(r.slowStop)
		left(false, false)
		if st, err := LoadState(r.env); err != nil || len(st.Plugins) != 1 {
			t.Errorf("state.json after the removal: %+v, %v", st, err)
		}

		r.list(demo, other)
		pass(poll)
		if n := len(r.started()); n != 3 {
			t.Fatalf("after a new add %d runs, want 3", n)
		}
		write(t, kept, "x", 0o600)
		r.list(marked, other)
		pass(poll)
		stop()
		left(true, true)

		if err := os.Chmod(data, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(data, 0o700) })
		stop = r.run(r.supervisor())
		defer stop()
		pass(poll)
		left(true, true)
		if got := r.state("demo"); got.State != StateStopping || !strings.Contains(r.out.String(), "demo: not removed yet: ") {
			t.Errorf("files that cannot be deleted: %+v, said %q", got, r.out)
		}
		if err := os.Chmod(data, 0o700); err != nil {
			t.Fatal(err)
		}
		pass(removeRetry + poll)
		left(false, false)
		for i, run := range r.started() {
			if i > 2 && slices.Contains(run.spec.env, "OBOR_PLUGIN_NAME=demo") {
				t.Error("a marked plugin was started")
			}
		}
	})
}

// Of two supervisors one runs the plugins and the other says who does; when the first stops, its plugin is stopped,
// and the second takes over.
func TestSupervisorOnePerMachine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.list(r.plugin("demo", nil))
		stop := r.run(r.supervisor())
		defer stop()
		stop2 := r.run(r.supervisor())
		defer stop2()
		pass(2 * lockRetry)
		if n := len(r.started()); n != 1 {
			t.Fatalf("two supervisors started %d processes, want 1", n)
		}
		if want := fmt.Sprintf("another obor web runs them (pid %d)\n", os.Getpid()); strings.Count(r.out.String(), want) != 1 {
			t.Errorf("the second said %q, want %q once", r.out, want)
		}
		stop()
		if got := r.state("demo"); got.PID != 0 || got.State != StateRestarting || !r.started()[0].told {
			t.Errorf("after the first stopped: %+v, told %v; want no pid and a stopped process", got, r.started()[0].told)
		}
		pass(lockRetry)
		if n := len(r.started()); n != 2 {
			t.Errorf("after the first stopped %d processes were started, want the second supervisor's too", n)
		}
	})
}

// A state file that cannot be written is said and stops no plugin; a start the system refuses is tried again.
func TestSupervisorKeepsRunningOnErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.list(r.plugin("demo", nil))
		r.refuse = errors.New("resource temporarily unavailable")
		stop := r.run(r.supervisor())
		defer stop()
		if got := r.state("demo"); got.State != StateCannotStart || !strings.Contains(got.Reason, "it did not start: resource") {
			t.Fatalf("a refused start: %+v", got)
		}
		path, _ := StatePath(r.env)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(path, "x"), "", 0o600) // a directory: no rename replaces it
		r.mu.Lock()
		r.refuse = nil
		r.mu.Unlock()
		pass(backoffMax + pollEvery)
		runs := r.started()
		if len(runs) != 1 || runs[0].told || !strings.Contains(r.out.String(), path) {
			t.Fatalf("with no state file: %d runs, said %q; want one that runs, and the path", len(runs), r.out)
		}
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		pass(2 * pollEvery)
		if got := r.state("demo"); got.State != StateRunning || got.PID != runs[0].pid {
			t.Errorf("once the file can be written: %+v; want the running plugin", got)
		}
	})
}

// The recorded last output line is the plugin's last whole line, cleaned, with its secrets taken out. A secret the
// owner replaced while the plugin runs is in no file, nor is the new one, in what it prints until its end.
func TestSupervisorLastLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.list(r.plugin("demo", map[string]any{"settings": []map[string]any{{"key": "token", "title": "T", "type": "secret"}}}))
		set, _ := SettingsPath(r.env, "demo")
		write(t, set, v1(`{"token":{"secret":"hunter2"}}`), 0o600)
		stop := r.run(r.supervisor())
		defer stop()
		run := r.started()[0]
		fmt.Fprint(run.out, "one\n\x1b[31mtoken hunter2 refused\x1b[0m\n\nhunt")
		pass(lineEvery + pollEvery)
		if got := r.state("demo").LastLine; got != "token ••• refused" {
			t.Errorf("last line %q", got)
		}
		fmt.Fprint(run.out, "er2 again")
		run.done <- Exit{Code: 1}
		synctest.Wait()
		if got := r.state("demo").LastLine; got != "••• again" {
			t.Errorf("last line after the exit %q", got)
		}

		r.mu.Lock()
		r.slowStop = time.Second
		r.mu.Unlock()
		pass(2 * time.Second)
		if n := len(r.started()); n != 2 {
			t.Fatalf("precondition: %d runs, want the second", n)
		}
		run = r.started()[1]
		fmt.Fprint(run.out, "with hunter2\nheld hunt") // written with the settings as they were
		write(t, set, v1(`{"token":{"secret":"other-one"}}`), 0o600)
		fmt.Fprint(run.out, "er2 and other-one\n")
		pass(pollEvery + pollEvery/2)
		fmt.Fprint(run.out, "stopping with hunter2 or other-one")
		pass(5 * time.Second)
		if n := len(r.started()); n != 3 {
			t.Fatalf("%d runs, want a third after the owner's change", n)
		}
		fmt.Fprint(r.started()[2].out, "now other-one\n")
		pass(lineEvery + pollEvery)
		logPath, _ := LogPath(r.env, "demo")
		statePath, _ := StatePath(r.env)
		for path, want := range map[string][]string{
			logPath:   {"held ••• and •••\n", "stopping with ••• or •••\nobor: stopped\n", "now •••\n"},
			statePath: {`"now •••"`},
		} {
			b, err := os.ReadFile(path)
			if err != nil || strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "other-one") {
				t.Errorf("%s holds a secret (%v):\n%s", path, err, b)
			}
			for _, w := range want {
				if !strings.Contains(string(b), w) {
					t.Errorf("%s lacks %q:\n%s", path, w, b)
				}
			}
		}
	})
}

// A new run starts with no last line of the run before it: one run that printed an error and four that ended silently
// leave failing with no last line, and a run that printed in its last run shows that line while failing.
func TestSupervisorLastLineOfTheRun(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines [5]string
		want  string
	}{
		{name: "four silent runs after an error", lines: [5]string{"old fatal error"}, want: ""},
		{name: "an error in the last run", lines: [5]string{"", "", "", "", "old fatal error"}, want: "old fatal error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.list(r.plugin("demo", nil))
				stop := r.run(r.supervisor())
				defer stop()
				for i, wait := range []time.Duration{0, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
					pass(wait)
					runs := r.started()
					if len(runs) != i+1 {
						t.Fatalf("precondition: %d runs, want %d", len(runs), i+1)
					}
					if i > 0 {
						if got := r.state("demo").LastLine; got != "" {
							t.Fatalf("run %d shows the last line %q of the run before", i+1, got)
						}
					}
					if c.lines[i] != "" {
						fmt.Fprint(runs[i].out, c.lines[i]+"\n")
					}
					runs[i].done <- Exit{Code: 1}
					synctest.Wait()
					if i < 4 {
						if got := r.state("demo"); got.State != StateRestarting || got.LastLine != c.lines[i] {
							t.Fatalf("after exit %d: %+v; want restarting with last line %q", i+1, got, c.lines[i])
						}
					}
				}
				if got := r.state("demo"); got.State != StateFailing || got.LastLine != c.want {
					t.Errorf("failing: %+v; want last line %q", got, c.want)
				}
			})
		})
	}
}

// A secret the plugin printed, and the owner replaced since, is in no part in the log files, state.json, the page's lines
// or the command's after the restart, however long it is.
func TestSupervisorReplacedSecret(t *testing.T) {
	for name, secret := range map[string]string{
		"short":                             "hunter2",
		"longer than a last line":           strings.Repeat("hunter2-", 700),
		"longer than what a line may reach": strings.Repeat("hunter2-", 9000),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.list(r.plugin("demo", map[string]any{"settings": []map[string]any{{"key": "token", "title": "T", "type": "secret"}}}))
				set, _ := SettingsPath(r.env, "demo")
				write(t, set, v1(`{"token":{"secret":"`+secret+`"}}`), 0o600)
				stop := r.run(r.supervisor())
				defer stop()
				logPath, _ := LogPath(r.env, "demo")
				statePath, _ := StatePath(r.env)
				search := func(when string) {
					t.Helper()
					logged, err := os.ReadFile(logPath)
					if err != nil {
						t.Fatal(err)
					}
					state, err := os.ReadFile(statePath)
					if err != nil {
						t.Fatal(err)
					}
					page, err := LogTail(r.env, "demo", 200)
					if err != nil || !slices.Contains(page, "sent •••") {
						t.Errorf("%s the page shows %.300q, %v; want the line with dots", when, page, err)
					}
					for where, text := range map[string]string{"the log": string(logged), "state.json": string(state),
						"the page": strings.Join(page, "\n"), "the command": strings.Join(LogLines(logged), "\n")} {
						if i := strings.Index(text, "hunt"); i >= 0 {
							t.Errorf("%s %s holds a part of the secret: %.60q", when, where, text[i:])
						}
					}
				}

				run := r.started()[0]
				fmt.Fprint(run.out, "sent "+secret[:5])
				fmt.Fprint(run.out, secret[5:]+"\n")
				pass(lineEvery + pollEvery)
				if got := r.state("demo").LastLine; got != "sent •••" {
					t.Errorf("last line %.80q", got)
				}
				search("while it runs")
				fmt.Fprint(run.out, "ends with "+secret)
				run.done <- Exit{Code: 1}
				synctest.Wait()
				if got := r.state("demo").LastLine; got != "ends with •••" {
					t.Errorf("last line after the exit %.80q", got)
				}
				search("after its exit")

				write(t, set, v1(`{"token":{"secret":"other-one"}}`), 0o600)
				pass(5 * time.Second)
				if n := len(r.started()); n < 2 {
					t.Fatalf("precondition: %d runs, want one after the owner's change", n)
				}
				search("after the restart")
			})
		})
	}
}

// With no plugin in the list the supervisor holds the lock and records its PATH in state.json, and frees the lock at its
// end.
func TestSupervisorWithNoPlugin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		lockPath, err := SupervisorLockPath(r.env)
		if err != nil {
			t.Fatal(err)
		}
		lock := project.NewLock(lockPath)
		if st, err := LoadState(r.env); err != nil || st.Path != "" || lock.Held() {
			t.Fatalf("precondition: %+v, %v, the lock held %v; want neither", st, err, lock.Held())
		}
		stop := r.run(r.supervisor())
		defer stop()
		if !lock.Held() {
			t.Error("the supervisor does not hold the lock")
		}
		if st, err := LoadState(r.env); err != nil || st.Path != r.path || len(st.Plugins) != 0 {
			t.Errorf("state.json = %+v, %v; want the supervisor's PATH %q and no plugin", st, err, r.path)
		}
		stop()
		if lock.Held() {
			t.Error("the lock is held after the supervisor's end")
		}
	})
}

// A plugin whose program is missing is tried again every minute, with the same state and no line in its log, and runs
// once the program is there.
func TestSupervisorRetriesARefusedStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.list(r.plugin("demo", needsBun))
		stop := r.run(r.supervisor())
		defer stop()
		first := r.state("demo")
		if first.State != StateCannotStart || first.Reason != "bun is not on obor web's PATH" {
			t.Fatalf("precondition: %+v, want cannot start", first)
		}
		pass(3*backoffMax + pollEvery)
		if got := r.state("demo"); !reflect.DeepEqual(got, first) || len(r.started()) != 0 {
			t.Errorf("after three tries: %+v with %d runs; want %+v and none", got, len(r.started()), first)
		}
		logPath, _ := LogPath(r.env, "demo")
		if b, err := os.ReadFile(logPath); len(b) != 0 || (err != nil && !errors.Is(err, os.ErrNotExist)) {
			t.Errorf("the tries logged %q, %v", b, err)
		}
		r.bun(true)
		pass(backoffMax)
		if got := r.state("demo"); got.State != StateRunning || got.Reason != "" || len(r.started()) != 1 {
			t.Errorf("a minute after the program came: %+v with %d runs; want one that runs", got, len(r.started()))
		}
	})
}

// A started plugin is in state.json with its pid and start time before the next one starts.
func TestSupervisorRecordsEachStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.processes = []sysproc.Process{{PID: 1000, PGID: 1000, Start: "a"}}
		r.list(r.plugin("demo", nil), r.plugin("other", nil))
		s := r.supervisor()
		var atSecond State
		s.launch = func(spec startSpec, out io.Writer, grace time.Duration) (*process, error) {
			if len(r.started()) == 1 {
				var err error
				if atSecond, err = LoadState(r.env); err != nil {
					t.Error(err)
				}
			}
			return r.launch(spec, out, grace)
		}
		stop := r.run(s)
		defer stop()
		if n := len(r.started()); n != 2 {
			t.Fatalf("precondition: %d runs, want 2", n)
		}
		var recorded []PluginState
		for _, p := range atSecond.Plugins {
			if p.PID != 0 {
				recorded = append(recorded, p)
			}
		}
		if len(recorded) != 1 || recorded[0].PID != 1000 || recorded[0].PGID != 1000 || recorded[0].PIDStart != "a" {
			t.Errorf("at the second start state.json names %+v; want the first one's pid 1000 and its start", recorded)
		}
	})
}

// The plugin environment always has OBOR_STATE_HOME: obor web's configured state home, or $HOME/.obor when unset.
func TestPluginEnvironmentStateHome(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, set, want string }{
		{"default", "", "/home/x/.obor"},
		{"set", "/custom/state", "/custom/state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env := func(k string) (string, bool) {
				v, ok := map[string]string{"HOME": "/home/x", "PATH": "/bin", "OBOR_STATE_HOME": c.set}[k]
				return v, ok && v != ""
			}
			h := host{env: env, shim: "/kit/bin/obor"}
			got, err := h.environ("demo")
			if err != nil {
				t.Fatal(err)
			}
			if want := "OBOR_STATE_HOME=" + c.want; !slices.Contains(got, want) {
				t.Errorf("environment %q lacks %q", got, want)
			}
		})
	}
}

// A recorded group is the plugin's when one process recorded in it still runs in it: the leader, or a child once the
// leader is gone. A pid with another start time, or one in another group, is another program's.
func TestOwnGroup(t *testing.T) {
	t.Parallel()
	rec := PluginState{PID: 10, PIDStart: "a", PGID: 10, Members: []Member{{PID: 11, Start: "b"}}}
	for _, c := range []struct {
		name    string
		running []sysproc.Process
		want    bool
	}{
		{"the leader", []sysproc.Process{{PID: 10, PGID: 10, Start: "a"}}, true},
		{"a child alone", []sysproc.Process{{PID: 11, PGID: 10, Start: "b"}}, true},
		{"nothing", nil, false},
		{"the pid reused", []sysproc.Process{{PID: 10, PGID: 10, Start: "z"}, {PID: 12, PGID: 10, Start: "z"}}, false},
		{"a child's pid in another group", []sysproc.Process{{PID: 11, PGID: 5, Start: "b"}}, false},
	} {
		if got := ownGroup(rec, c.running); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if ownGroup(PluginState{PID: 10, PGID: 10}, []sysproc.Process{{PID: 10, PGID: 10}}) {
		t.Error("a pid recorded with no start time counts as proof")
	}
}
