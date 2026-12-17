package app

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
)

// The first connect's rule: another instance than recorded restores; the same one, a woken project (obor
// stop's pause at the load) and, with nothing recorded, a herdr that started before serve's last activity (or no
// activity known: a new project) do not; nothing recorded and a herdr started after it restores.
func TestFirstRestore(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 11, 9, 8, 0, 0, 123, time.UTC)
	cur := started.Format(time.RFC3339Nano)
	other := started.Add(-time.Hour).Format(time.RFC3339Nano)
	for _, c := range []struct {
		name    string
		was     string
		last    time.Time
		woke    bool
		restore bool
	}{
		{"another instance recorded", other, time.Time{}, false, true},
		{"the same instance recorded", cur, started.Add(-time.Hour), false, false},
		{"another instance, woken from obor stop", other, time.Time{}, true, false},
		{"nothing recorded, herdr started after serve's last activity", "", started.Add(-time.Minute), false, true},
		{"nothing recorded, herdr started before serve's last activity", "", started.Add(time.Minute), false, false},
		{"nothing recorded, no activity known", "", time.Time{}, false, false},
		{"nothing recorded, woken from obor stop", "", started.Add(-time.Minute), true, false},
	} {
		if why := firstRestore(c.was, cur, c.last, c.woke); (why != "") != c.restore {
			t.Errorf("%s: firstRestore = %q, want restore %v", c.name, why, c.restore)
		}
	}
}

// firstRestoreConnect is serve's restore decision and start at its first connect to snap (no connection lost), its
// snapshot's panes aside.
func firstRestoreConnect(h *harness, wg *sync.WaitGroup, snap port.Snapshot) {
	h.a.connectRestore(context.Background(), wg, snap, h.a.restoreWhy(snap, true, false))
}

// fakeRestorer is a restore run (port.Restorer) for the app's tests: it counts serve's calls, waits for release while
// release is set (a restore that takes its time), then asks OpenWork for each of its agents as launch.Restorer does
// before a restart, and calls restart for those with work open (nil: the restart fails, the pane stays at its shell).
// roles is agent → role; open is OpenWork's answer per agent when the run reached it.
type fakeRestorer struct {
	a       *App
	roles   map[string]string
	release chan struct{}
	restart func(agent string)
	open    map[string]bool
	calls   int
}

func (r *fakeRestorer) RestoreProject(ctx context.Context, _ string, _ port.Lost) {
	r.calls++
	if r.release != nil {
		select {
		case <-r.release:
		case <-ctx.Done():
			return
		}
	}
	for agent, role := range r.roles {
		open, err := r.a.OpenWork(agent, role)
		if err != nil {
			continue
		}
		r.open[agent] = open
		if open && r.restart != nil {
			r.restart(agent)
		}
	}
}

// firstConnect loads h's project at h's clock and runs serve's first connect to a terminal started at started, nothing
// recorded in InstanceFile: the restores asked for, and the instance recorded after it.
func firstConnect(t *testing.T, h *harness, started time.Time) (int, string) {
	t.Helper()
	if _, err := os.Stat(InstanceFile(h.root)); !os.IsNotExist(err) {
		t.Fatalf("precondition: an instance is recorded (%v)", err)
	}
	fr := &fakeRestorer{}
	h.a.opt.Restore = fr
	h.a.loadProject()
	var wg sync.WaitGroup
	firstRestoreConnect(h, &wg, port.Snapshot{Instance: started.UTC().Format(time.RFC3339Nano)})
	wg.Wait()
	b, err := os.ReadFile(InstanceFile(h.root))
	if err != nil {
		t.Fatalf("instance not recorded: %v", err)
	}
	return fr.calls, strings.TrimSpace(string(b))
}

// The first start after the upgrade (no instance recorded) with the old serve's failed
// self-restart needs-you pending and herdr restarted after it: the load's settlement (a resumed fact, newer than herdr's
// start) does not hide the restart: the restore runs once and the instance is recorded.
func TestRV165UpgradeAfterFailedServeRestart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.log(event.Record{Task: event.ServeTask, Step: event.StepNeedsYou, Kind: event.KindFact,
		Data: []byte(`{"reason":"serve restart on the new obor binary failed: failed"}`)})
	started := h.clock.now().Add(time.Hour)
	h.clock.add(2 * time.Hour)
	calls, rec := firstConnect(t, h, started)
	recs := h.records()
	if last := recs[len(recs)-1]; last.Task != event.ServeTask || last.Step != event.StepResumed || last.TS <= started.UTC().Format(time.RFC3339) {
		t.Fatalf("precondition: the load did not settle the needs-you after herdr's start: last record %+v", last)
	}
	if calls != 1 {
		t.Fatalf("restore calls = %d, want 1 (herdr started %v, last activity %v)", calls, started, h.a.lastActivity())
	}
	if want := started.UTC().Format(time.RFC3339Nano); rec != want {
		t.Fatalf("instance recorded %q, want %q", rec, want)
	}
}

// Nothing recorded and herdr started before the log's last activity from before serve's start: no restore,
// and the instance is recorded.
func TestFirstConnectNoRestoreHerdrBeforeLastActivity(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	started := h.clock.now().Add(-time.Hour)
	h.log(event.Record{Task: event.ServeTask, Step: event.StepNeedsYou, Kind: event.KindFact,
		Data: []byte(`{"reason":"serve restart on the new obor binary failed: failed"}`)})
	h.clock.add(time.Hour)
	calls, rec := firstConnect(t, h, started)
	if last := h.a.lastActivity(); !started.Before(last) {
		t.Fatalf("precondition: herdr started %v, not before the last activity %v", started, last)
	}
	if calls != 0 {
		t.Fatalf("restore calls = %d, want 0", calls)
	}
	if want := started.UTC().Format(time.RFC3339Nano); rec != want {
		t.Fatalf("instance recorded %q, want %q", rec, want)
	}
}

// A terminal whose panes name no run (herdr): a reconnect and a first connect to another instance than recorded each
// restore every pane; with runs (hc), a reconnect whose panes kept their runs restores none.
func TestRestoreWhyEveryPaneWithoutRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.a.opt.Restore = &fakeRestorer{}
	h.a.loadProject()
	h.write(InstanceFile(h.root), "2026-10-24T08:00:00Z\n")
	if c := h.a.restoreWhy(port.Snapshot{}, false, true); c.why != "reconnected" || !c.lost.All {
		t.Errorf("reconnect = %+v, want every pane", c)
	}
	if c := h.a.restoreWhy(port.Snapshot{Instance: h.clock.now().Format(time.RFC3339Nano)}, true, false); c.why == "" || !c.lost.All {
		t.Errorf("first connect to another instance = %+v, want every pane", c)
	}
	h.connect()
	snap := h.snap
	snap.PaneRuns = true
	if c := h.a.restoreWhy(snap, false, true); c.why != "" || !c.lost.None() {
		t.Errorf("reconnect with runs, none changed = %+v, want no restore", c)
	}
}
