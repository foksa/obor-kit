package view

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/testkit"
)

// slowGit is git (laneGit's) with some reads that do not answer: fail is lane dir + " " + verb → the read's error (nil:
// it outlasts the page's time).
func slowGit(git func(context.Context, string, ...string) (string, error),
	fail map[string]error) func(context.Context, string, ...string) (string, error) {
	return func(ctx context.Context, dir string, args ...string) (string, error) {
		err, ok := fail[dir+" "+args[0]]
		if !ok {
			return git(ctx, dir, args...)
		}
		if err == nil {
			<-ctx.Done()
			err = errors.New("signal: terminated")
		}
		return "", err
	}
}

// inPageTime runs read under the page's time (5 s) in a bubble: its clock passes the limit only once every other read
// has ended.
func inPageTime(t *testing.T, read func(ctx context.Context)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		read(ctx)
	})
}

// loadLanes is the lanes of obor web's page of p, serve down, its git reads run by git.
func loadLanes(t *testing.T, p *testkit.Project, git func(context.Context, string, ...string) (string, error)) []Lane {
	t.Helper()
	var v Project
	inPageTime(t, func(ctx context.Context) {
		r := reading{git: git, ask: func(context.Context, string) (wire.Status, error) {
			return wire.Status{}, errors.New("serve down")
		}}
		var err error
		if v, err = r.load(ctx, p.Root, time.Now(), 5); err != nil {
			t.Error(err)
		}
	})
	return v.Lanes
}

// What the page and Setup show of a lane, over the store's row and the read (git answered, status ran out of time,
// merge-base was cut off, another error), and what the lane table itself says: a failed read is never free there, and
// obor status shows the table's own state.
func TestSlowReadShowsTheStoresState(t *testing.T) {
	const statusOut, cutOff = "git status: context deadline exceeded", "git: context deadline exceeded"
	const noRepo = "git status: not a git repository"
	rows := map[string]map[string]any{
		"none":                 {},
		"open task":            {"task": "T-01", "branch": "task/T-01", "type": "opus"},
		"landed, HEAD equal":   {"task": "T-01", "branch": "task/T-01", "type": "opus", "head": headA, "landed": true},
		"landed, HEAD differs": {"task": "T-01", "branch": "task/T-01", "type": "opus", "head": "beef", "landed": true},
	}
	for _, c := range []struct {
		row, read     string
		table         string // the lane table's state
		state, reason string // the page's
	}{
		{"none", "good", "free", "free", ""},
		{"open task", "good", "working", "working", ""},
		{"landed, HEAD equal", "good", "free", "free", ""},
		{"landed, HEAD differs", "good", "free", "free", ""},

		{"none", "status timed out", "unknown", "free", statusOut},
		{"open task", "status timed out", "unknown", "working", statusOut},
		{"landed, HEAD equal", "status timed out", "unknown", "free", statusOut},
		{"landed, HEAD differs", "status timed out", "unknown", "working", statusOut},

		// only a landed row at another HEAD asks for merge-base
		{"none", "merge-base cut off", "free", "free", ""},
		{"open task", "merge-base cut off", "working", "working", ""},
		{"landed, HEAD equal", "merge-base cut off", "free", "free", ""},
		{"landed, HEAD differs", "merge-base cut off", "working", "working", cutOff},

		{"none", "another error", "unknown", "unknown", noRepo},
		{"open task", "another error", "unknown", "unknown", noRepo},
		{"landed, HEAD equal", "another error", "unknown", "unknown", noRepo},
		{"landed, HEAD differs", "another error", "unknown", "unknown", noRepo},
	} {
		t.Run(c.row+", "+c.read, func(t *testing.T) {
			p := testkit.NewPlain(t)
			p.PlainLane("L-01", "task/T-01")
			p.Config()
			p.State("L-01", rows[c.row])
			dir := p.LaneDir("L-01")
			fail := map[string]map[string]error{
				"good":               {},
				"status timed out":   {dir + " status": nil},
				"merge-base cut off": {dir + " merge-base": nil},
				"another error":      {dir + " status": errors.New("not a git repository")},
			}[c.read]
			if fail == nil || rows[c.row] == nil {
				t.Fatalf("precondition: no read %q or row %q", c.read, c.row)
			}
			git := slowGit(laneGit(p, map[string]laneFacts{"L-01": {Branch: "task/T-01", Merged: true}}), fail)

			inPageTime(t, func(ctx context.Context) {
				lt := checks.NewLaneTable(ctx, p.Cfg())
				lt.Git = git
				l := lt.LaneState(lt.Cfg.Lanes()[0])
				if l.State != c.table || (c.table == "unknown") != (l.Reason != "") {
					t.Errorf("the lane table says %q (%q), want %q", l.State, l.Reason, c.table)
				}
				if c.reason != "" && l.State == "free" {
					t.Error("the lane table says free on a failed read")
				}
				if v := Build(Input{Err: errors.New("serve down"), Lanes: lt, Now: time.Now()}); v.Lanes[0].State != c.table {
					t.Errorf("obor status shows %q, want the table's %q", v.Lanes[0].State, c.table)
				}
			})

			ls := loadLanes(t, p, git)
			if len(ls) != 1 {
				t.Fatalf("lanes %+v, want one", ls)
			}
			l := ls[0]
			if l.State != c.state || l.Column != c.state || l.Free != (c.state == "free") || l.Reason != c.reason {
				t.Errorf("the page shows %q, column %q, free %v (%q); want %q (%q)", l.State, l.Column, l.Free, l.Reason, c.state, c.reason)
			}
			if l.Task != "T-01" || l.Dirty() {
				t.Errorf("the page's row %+v; want HEAD's task T-01 and no changes", l)
			}

			inPageTime(t, func(ctx context.Context) {
				s, err := LoadSetup(ctx, p.Root, git)
				if err != nil || len(s.Lanes) != 1 || s.Lanes[0].State != c.state {
					t.Fatalf("Setup shows %+v, %v; want %q", s.Lanes, err, c.state)
				}
				if runs := s.Lanes[0].Type != ""; runs != (c.state == "working") {
					t.Errorf("Setup's lane runs %q in state %s; want a model only while it works", s.Lanes[0].Type, c.state)
				}
			})
		})
	}
}

// RV-458 #1: a lane no task holds, read well, then given T-02 while its status is slow, then dropped: the page shows the
// lane's current task and state at each step, never the first read's.
func TestSlowReadAfterDispatchAndDrop(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	lanes := map[string]laneFacts{"L-01": {Branch: "task/T-01", Dirty: []string{"old.go"}}}
	git := laneGit(p, lanes)
	slow := slowGit(git, map[string]error{p.LaneDir("L-01") + " status": nil})
	if l := loadLanes(t, p, git)[0]; l.State != "dirty-free" || l.Task != "T-01" {
		t.Fatalf("precondition: %+v; want no task's lane on T-01's branch, with changes", l)
	}
	lanes["L-01"] = laneFacts{Branch: "task/T-02"}
	p.State("L-01", map[string]any{"task": "T-02", "branch": "task/T-02"})
	if l := loadLanes(t, p, slow)[0]; l.State != "working" || l.Task != "T-02" || l.Dirty() {
		t.Errorf("dispatched: %+v; want working on T-02", l)
	}
	p.State("L-01", map[string]any{}) // the drop
	if l := loadLanes(t, p, slow)[0]; l.State != "free" || l.Task != "T-02" || l.Branch != "task/T-02" || l.Dirty() {
		t.Errorf("dropped: %+v; want free on its current branch, T-02's", l)
	}
}

// RV-458 #2: a lane the page read as missing, then set up: a slow status shows it free, not missing.
func TestSlowReadAfterSetup(t *testing.T) {
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("lanes.count", 1))
	git := laneGit(p, map[string]laneFacts{"L-01": {Branch: "task/T-01"}})
	if l := loadLanes(t, p, git)[0]; l.State != "missing" {
		t.Fatalf("precondition: %+v; want missing", l)
	}
	if err := os.MkdirAll(p.LaneDir("L-01"), 0o755); err != nil {
		t.Fatal(err)
	}
	slow := slowGit(git, map[string]error{p.LaneDir("L-01") + " status": nil})
	if l := loadLanes(t, p, slow)[0]; l.State != "free" || !strings.Contains(l.Reason, "deadline exceeded") {
		t.Errorf("set up: %+v; want free, its changes not read", l)
	}
}

// RV-458 #3: a working lane whose task lands while its status is slow is free at once.
func TestSlowReadAfterLanding(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Dispatched("L-01")
	git := laneGit(p, oneLane)
	if l := loadLanes(t, p, git)[0]; l.State != "working" || l.Free {
		t.Fatalf("precondition: %+v; want working", l)
	}
	p.State("L-01", map[string]any{"task": "T-01", "branch": "task/T-01", "head": headA, "landed": true})
	slow := slowGit(git, map[string]error{p.LaneDir("L-01") + " status": nil})
	if l := loadLanes(t, p, slow)[0]; l.State != "free" || !l.Free || l.Column != "free" {
		t.Errorf("landed: %+v; want free", l)
	}
}

// One lane's status outlasts the page's read: that lane shows its state and its submit time from the store, with no
// changes, and the lane that answered in time shows its new state in the same answer.
func TestSlowLaneHoldsBackNoOther(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.PlainLane("L-02", "task/T-02")
	p.Config()
	p.Dispatched("L-01")
	p.Dispatched("L-02")
	lanes := map[string]laneFacts{"L-01": {Branch: "task/T-01"}, "L-02": {Branch: "task/T-02"}}
	git := laneGit(p, lanes)
	ls := loadLanes(t, p, git)
	if len(ls) != 2 {
		t.Fatalf("lanes %+v, want two", ls)
	}
	for _, l := range ls {
		if l.State != "working" || l.Reason != "" || l.Dirty() || l.DoneAge != nil {
			t.Fatalf("precondition: %+v; want working, clean, not submitted, read in time", l)
		}
	}
	lanes["L-01"] = laneFacts{Branch: "task/T-01", Dirty: []string{"unseen.go"}}
	lanes["L-02"] = laneFacts{Branch: "task/T-02", Dirty: []string{"new.go"}}
	p.Submit("L-01")
	ls = loadLanes(t, p, slowGit(git, map[string]error{p.LaneDir("L-01") + " status": nil}))
	if l := ls[0]; l.State != "working" || l.Column != "working" || l.Task != "T-01" || l.Dirty() ||
		l.Reason != "git status: context deadline exceeded" {
		t.Errorf("the slow lane %+v; want working on T-01, its changes not read", l)
	}
	if ls[0].DoneAge == nil {
		t.Error("the slow lane has no submit time; want the store's")
	}
	if l := ls[1]; l.State != "working" || l.Reason != "" || !slices.Equal(l.Paths, []string{"new.go"}) {
		t.Errorf("the other lane %+v; want its new state", l)
	}
}
