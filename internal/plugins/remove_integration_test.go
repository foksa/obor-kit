//go:build integration

package plugins

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"obor/internal/sysproc"
)

// saver is a plugin with a child, whose TERM handler takes a moment, writes to its data directory and then copies what
// it wrote there to its code directory.
func saver(r *rig) Entry {
	e := r.plugin("demo", nil)
	write(r.t, filepath.Join(e.Source, "run.sh"), `#!/bin/sh
trap 'sleep 0.5; echo saved > "$OBOR_PLUGIN_DATA/saved" && cp "$OBOR_PLUGIN_DATA/saved" saved; exit 0' TERM
sleep 300 &
echo "$$ $!" > "$OBOR_PLUGIN_DATA/pids.new"
mv "$OBOR_PLUGIN_DATA/pids.new" "$OBOR_PLUGIN_DATA/pids"
while :; do wait; done
`, 0o755)
	return e
}

// killedWeb runs the list's plugin under an obor web that is then killed, and returns the group it left.
func killedWeb(t *testing.T, r *rig) (leader int) {
	t.Helper()
	web := exec.Command(os.Args[0])
	web.Env = append(os.Environ(), superviseHome+"="+r.home)
	web.Stderr = os.Stderr
	if err := web.Start(); err != nil {
		t.Fatal(err)
	}
	leader, _ = pids(t, r, 0)
	t.Cleanup(func() { _ = sysproc.SignalGroup(leader, syscall.SIGKILL) })
	until(t, "the group in state.json", func() bool { st := r.state("demo"); return st.PID == leader && st.PIDStart != "" })
	_ = web.Process.Kill()
	_ = web.Wait()
	if !sysproc.Alive(leader) {
		t.Fatal("precondition: the plugin ended with its obor web")
	}
	return leader
}

// removed checks that no process of the group is left, and the entry and the files with it; with keep data/ stays.
func removed(t *testing.T, r *rig, group int, keep bool) {
	t.Helper()
	if err := sysproc.SignalGroup(group, 0); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("a process of the group %d still runs (%v)", group, err)
	}
	if l, err := LoadList(r.env); err != nil || len(l.Plugins) != 0 {
		t.Errorf("the list holds %+v, %v", l, err)
	}
	dir, _ := PluginDir(r.env, "demo")
	left, err := os.ReadDir(dir)
	if keep {
		if len(left) != 1 || left[0].Name() != "data" {
			t.Errorf("kept %v, %v; want data alone", left, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("left %v, %v; want no directory", left, err)
	}
}

// saved checks that the plugin's TERM handler could write its data, which is there still when keep.
func saved(t *testing.T, r *rig, e Entry, keep bool) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(e.Source, "saved")); err != nil {
		t.Errorf("the plugin could not write its data while it stopped: %v", err)
	}
	data, _ := DataDir(r.env, "demo")
	if _, err := os.Stat(filepath.Join(data, "saved")); keep && err != nil {
		t.Errorf("the kept data lacks the last write: %v", err)
	}
}

// Remove returns once the plugin's whole group has ended and its files are gone, in that order: a plugin at work can
// still write its data, and one that ignores TERM is killed.
func TestRemoveStopsFirst(t *testing.T) {
	for _, c := range []struct {
		name         string
		keep, ignore bool
	}{{name: "its data goes"}, {name: "its data is kept", keep: true}, {name: "it ignores TERM", ignore: true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			s := realSupervisor(r.home)
			var e Entry
			if c.ignore {
				e = family(r)
			} else {
				e, s.grace = saver(r), stopGrace
			}
			r.list(e)
			startReal(t, s)
			leader, child := pids(t, r, 0)
			if !sysproc.Alive(leader) || !sysproc.Alive(child) {
				t.Fatal("precondition: the plugin does not run")
			}
			at := time.Now()
			if err := Remove(context.Background(), r.env, "demo", c.keep); err != nil {
				t.Fatal(err)
			}
			removed(t, r, leader, c.keep)
			if c.ignore {
				if d := time.Since(at); d < s.grace {
					t.Errorf("killed after %s, before its %s were over", d, s.grace)
				}
			} else {
				saved(t, r, e, c.keep)
			}
		})
	}
}

// With obor web killed the plugin still runs: Remove ends it, and so does the next obor web when the command was killed
// after its mark.
func TestRemoveEndsWhatAKilledWebLeft(t *testing.T) {
	for _, next := range []string{"the command", "the next obor web"} {
		t.Run(next, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			e := saver(r)
			r.list(e)
			leader := killedWeb(t, r)
			if next == "the command" {
				if err := Remove(context.Background(), r.env, "demo", true); err != nil {
					t.Fatal(err)
				}
			} else {
				e.Removing, e.KeepData = true, true
				r.list(e)
				s := realSupervisor(r.home)
				s.grace = stopGrace
				startReal(t, s)
				until(t, "the removal", func() bool { l, err := LoadList(r.env); return err == nil && len(l.Plugins) == 0 })
			}
			removed(t, r, leader, true)
			saved(t, r, e, true)
		})
	}
}

// obor web ends while it stops the plugin: the waiting Remove finishes the removal.
func TestRemoveOutlivesWeb(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	e := saver(r)
	r.list(e)
	s := realSupervisor(r.home)
	s.grace = stopGrace
	stop := startReal(t, s)
	leader, _ := pids(t, r, 0)
	done := make(chan error, 1)
	go func() { done <- Remove(context.Background(), r.env, "demo", false) }()
	until(t, "the stop", func() bool { return r.state("demo").State == StateStopping })
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	removed(t, r, leader, false)
	saved(t, r, e, false)
}
