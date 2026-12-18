//go:build integration

package plugins

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"obor/internal/sysproc"
)

// superviseHome names the state home for which this test binary is a supervisor process instead of a test run: an obor
// web that a test can KILL.
const superviseHome = "OBOR_TEST_SUPERVISE_HOME"

func TestMain(m *testing.M) {
	if home := os.Getenv(superviseHome); home != "" {
		realSupervisor(home).Run(context.Background())
		return
	}
	os.Exit(m.Run())
}

// realSupervisor is a supervisor with real processes over the state home.
func realSupervisor(home string) *Supervisor {
	env := func(k string) (string, bool) {
		v, ok := map[string]string{"OBOR_STATE_HOME": home, "HOME": "/home/x", "PATH": "/usr/bin:/bin", "LANG": "C",
			"TMPDIR": "/tmp", "OBOR_ROLE": "lead", "HERDR_PANE": "1"}[k]
		return v, ok
	}
	return &Supervisor{Env: env, Shim: "/kit/bin/obor", Version: "v0.64.0", Out: os.Stderr, grace: 500 * time.Millisecond}
}

// until polls ok for up to 10 s.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// family is a plugin whose script starts a child and names both pids in its data directory.
func family(r *rig) Entry {
	e := r.plugin("demo", nil)
	write(r.t, filepath.Join(e.Source, "run.sh"), `#!/bin/sh
trap '' TERM
sleep 300 &
echo "$$ $!" > "$OBOR_PLUGIN_DATA/pids.new"
mv "$OBOR_PLUGIN_DATA/pids.new" "$OBOR_PLUGIN_DATA/pids"
while :; do wait; done
`, 0o755)
	return e
}

// pids is the leader and child of the plugin's run that is not old's.
func pids(t *testing.T, r *rig, old int) (leader, child int) {
	t.Helper()
	data, _ := DataDir(r.env, "demo")
	until(t, "a new run's pids", func() bool {
		b, _ := os.ReadFile(filepath.Join(data, "pids"))
		f := strings.Fields(string(b))
		if len(f) != 2 {
			return false
		}
		leader, _ = strconv.Atoi(f[0])
		child, _ = strconv.Atoi(f[1])
		return leader > 0 && child > 0 && leader != old
	})
	return leader, child
}

// startReal runs s until the test or the returned stop ends it.
func startReal(t *testing.T, s *Supervisor) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

// obor web is killed: the next one ends the plugin's old group, its child included, whether the leader still runs or
// only the child does, and starts one new process. Its own stop then ends the whole group, though it ignores TERM.
func TestSupervisorEndsWhatAKilledOneLeft(t *testing.T) {
	for _, leaderGone := range []bool{false, true} {
		t.Run(map[bool]string{false: "the leader runs", true: "only the child runs"}[leaderGone], func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.list(family(r))
			web := exec.Command(os.Args[0])
			web.Env = append(os.Environ(), superviseHome+"="+r.home)
			web.Stderr = os.Stderr
			if err := web.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = web.Process.Kill()
				_ = web.Wait()
				// A KILL of obor web leaves its plugin's group, which state.json names until a supervisor has ended it.
				if st, err := LoadState(r.env); err == nil && st.Plugins["demo"].PGID > 0 {
					_ = sysproc.SignalGroup(st.Plugins["demo"].PGID, syscall.SIGKILL)
				}
			})
			leader, child := pids(t, r, 0)
			t.Cleanup(func() { _ = sysproc.SignalGroup(leader, syscall.SIGKILL) })
			until(t, "the group in state.json", func() bool {
				st := r.state("demo")
				return st.PID == leader && st.PIDStart != "" && (!leaderGone || slices.ContainsFunc(st.Members, func(m Member) bool { return m.PID == child }))
			})
			_ = web.Process.Kill()
			_ = web.Wait()
			if leaderGone {
				_ = syscall.Kill(leader, syscall.SIGKILL)
				until(t, "the leader's end", func() bool { return !sysproc.Alive(leader) })
			}
			if sysproc.Alive(leader) == leaderGone || !sysproc.Alive(child) {
				t.Fatalf("precondition: after the KILL leader alive %v, child alive %v", sysproc.Alive(leader), sysproc.Alive(child))
			}

			stop := startReal(t, realSupervisor(r.home))
			leader2, child2 := pids(t, r, leader)
			if sysproc.Alive(leader) || sysproc.Alive(child) {
				t.Errorf("the old group outlived the new start: leader %v, child %v", sysproc.Alive(leader), sysproc.Alive(child))
			}
			until(t, "the new run in state.json", func() bool { return r.state("demo").PID == leader2 })
			stop()
			until(t, "the new group's end", func() bool { return !sysproc.Alive(leader2) && !sysproc.Alive(child2) })
			if st := r.state("demo"); st.PID != 0 || st.PGID != 0 {
				t.Errorf("after the stop state.json names %+v", st)
			}
		})
	}
}

// A recorded pid that belongs to another program is left alone, and the plugin starts.
func TestSupervisorLeavesAnotherProgramAlone(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.list(family(r))
	stranger := exec.Command("sleep", "300")
	stranger.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := stranger.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stranger.Process.Kill(); _ = stranger.Wait() })
	pid := stranger.Process.Pid
	if _, err := SaveState(r.env, AbsentRev, State{Plugins: map[string]PluginState{
		"demo": {State: StateRunning, PID: pid, PGID: pid, PIDStart: "another start"}}}); err != nil {
		t.Fatal(err)
	}
	startReal(t, realSupervisor(r.home))
	pids(t, r, 0)
	if !sysproc.Alive(pid) {
		t.Error("the program that has the recorded pid now was ended")
	}
}

// A plugin's environment holds exactly the listed variables with their values, and its output and how it ended are in
// its log.
func TestPluginEnvironment(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.list(r.plugin("demo", map[string]any{"run": map[string]any{"command": []string{"env"}}}))
	s := realSupervisor(r.home)
	s.WebURL = func(context.Context) (string, bool) { return "https://mac.example.ts.net", true }
	startReal(t, s)
	path, _ := LogPath(r.env, "demo")
	var text string
	until(t, "the first run's end in the log", func() bool {
		b, _ := os.ReadFile(path)
		text = string(b)
		return strings.Contains(text, "obor: exited 0, next start in 1 s\n")
	})
	text, _, _ = strings.Cut(text, "obor: exited")
	var got []string
	for line := range strings.Lines(text) {
		if !strings.HasPrefix(line, "obor: started pid ") {
			got = append(got, strings.TrimSuffix(line, "\n"))
		}
	}
	dir := filepath.Join(r.home, "plugins", "demo")
	want := []string{"HOME=/home/x", "LANG=C", "OBOR_BIN=/kit/bin/obor", "OBOR_NO_SELF_HOST=1", "OBOR_PLUGIN_API=1", "OBOR_PLUGIN_DATA=" + dir + "/data",
		"OBOR_PLUGIN_NAME=demo", "OBOR_PLUGIN_SETTINGS=" + dir + "/settings.effective.json", "OBOR_STATE_HOME=" + r.home,
		"OBOR_WEB_URL=https://mac.example.ts.net", "PATH=/usr/bin:/bin", "PYTHONDONTWRITEBYTECODE=1", "TMPDIR=/tmp"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("environment:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
