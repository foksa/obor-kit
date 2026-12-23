package view

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/testkit"
)

// What the page shows of a lane, over its last good row (none, on the store's task, on another task) and the read:
// git answered, ran out of time, was cut off in the merge-base (whose failure alone is no error of the table), or
// failed otherwise. The lane's task has landed, so its state is git's to tell: free when last read.
func TestLaneMemory(t *testing.T) {
	const timedOut, noRepo = "context deadline exceeded", "git status: not a git repository"
	now := time.Now()
	past, cancel := context.WithDeadline(context.Background(), now.Add(-time.Second))
	defer cancel()
	type want struct {
		state, reason string // reason: contained in the row's ("": none)
		age           int64  // -1: read now
		paths         []string
	}
	remembered := func(reason string) want { return want{"free", reason, 40, nil} }
	reads := []struct {
		name string
		ctx  context.Context
		fail string // the git verb that fails ("": none)
		err  error
		want map[string]want // by last good row
	}{
		{"good", context.Background(), "", nil, map[string]want{
			"none":         {"dirty-free", "", -1, []string{"new.go"}},
			"same task":    {"dirty-free", "", -1, []string{"new.go"}},
			"another task": {"dirty-free", "", -1, []string{"new.go"}}}},
		{"timed out", past, "status", errors.New("signal: terminated"), map[string]want{
			"none":         {"reading", timedOut, -1, nil},
			"same task":    remembered(timedOut),
			"another task": {"reading", timedOut, -1, nil}}},
		{"cut off in merge-base", past, "merge-base", errors.New("signal: terminated"), map[string]want{
			"none":         {"reading", timedOut, -1, []string{"new.go"}},
			"same task":    remembered(timedOut),
			"another task": {"reading", timedOut, -1, []string{"new.go"}}}},
		{"another error", context.Background(), "status", errors.New("not a git repository"), map[string]want{
			"none":         {"unknown", noRepo, -1, nil},
			"same task":    remembered(noRepo),
			"another task": {"unknown", noRepo, -1, nil}}},
	}
	for _, r := range reads {
		for _, last := range []string{"none", "same task", "another task"} {
			t.Run(r.name+", last "+last, func(t *testing.T) {
				p := testkit.NewPlain(t)
				p.PlainLane("L-01", "task/T-01")
				p.Config()
				cfg, m := p.Cfg(), &LaneMemory{}
				landed := func(task string) {
					p.State("L-01", map[string]any{"task": task, "branch": "task/" + task, "head": "beef", "landed": true})
				}
				landed("T-01")
				if last != "none" {
					lt := laneTable(p, cfg, map[string]laneFacts{"L-01": {Branch: "task/T-01", Merged: true}})
					if ls, ages := m.recall(lt, now.Add(-40*time.Second)); len(ls) != 1 || ls[0].State != "free" || ages[0] != nil {
						t.Fatalf("precondition: the last good row %+v, age %v; want free, read then", ls, ages)
					}
				}
				if last == "another task" {
					landed("T-02")
				}
				lt := checks.NewLaneTable(r.ctx, cfg)
				git := laneGit(p, map[string]laneFacts{"L-01": {Branch: "task/T-01", Merged: true, Dirty: []string{"new.go"}}})
				failed := false
				lt.Git = func(ctx context.Context, dir string, args ...string) (string, error) {
					if args[0] == r.fail {
						failed = true
						return "", r.err
					}
					return git(ctx, dir, args...)
				}
				ls, ages := m.recall(lt, now)
				if failed != (r.fail != "") || len(ls) != 1 {
					t.Fatalf("precondition: git failed %v, %d lanes; want the %q read to fail and one lane", failed, len(ls), r.fail)
				}
				l, w, age := ls[0], r.want[last], int64(-1)
				if ages[0] != nil {
					age = *ages[0]
				}
				if l.State != w.state || age != w.age || !slices.Equal(l.Paths, w.paths) || l.Branch != "task/T-01" {
					t.Errorf("%+v, age %d; want %+v on task/T-01", l, age, w)
				}
				if (l.Reason == "") != (w.reason == "") || !strings.Contains(l.Reason, w.reason) {
					t.Errorf("reason %q, want %q", l.Reason, w.reason)
				}
			})
		}
	}
}

// One lane's git outlasts the page's read: that lane keeps its last good row with its age, its submit time the
// store's current one, and the lane that answered in time shows its new state in the same answer. The bubble's clock
// passes the read's limit only once every other read has ended.
func TestSlowLaneHoldsBackNoOther(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.PlainLane("L-02", "task/T-02")
	p.Config()
	p.Dispatched("L-01")
	p.Dispatched("L-02")
	lanes := map[string]laneFacts{"L-01": {Branch: "task/T-01"}, "L-02": {Branch: "task/T-02"}}
	git, slow, m := laneGit(p, lanes), false, &LaneMemory{}
	r := reading{
		ask: func(context.Context, string) (wire.Status, error) { return wire.Status{}, errors.New("serve down") },
		git: func(ctx context.Context, dir string, args ...string) (string, error) {
			if slow && dir == p.LaneDir("L-01") {
				<-ctx.Done()
				return "", errors.New("signal: terminated")
			}
			return git(ctx, dir, args...)
		},
		memory: m,
	}
	load := func(now time.Time) []Lane {
		t.Helper()
		var v Project
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var err error
			if v, err = r.load(ctx, p.Root, now, 5); err != nil {
				t.Fatal(err)
			}
		})
		if len(v.Lanes) != 2 {
			t.Fatalf("lanes %+v, want two", v.Lanes)
		}
		return v.Lanes
	}
	now := time.Now()
	for _, l := range load(now) {
		if l.State != "working" || l.ReadAge != nil || l.Dirty() || l.DoneAge != nil {
			t.Fatalf("precondition: %+v; want working, clean, not submitted, read now", l)
		}
	}
	slow = true
	lanes["L-02"] = laneFacts{Branch: "task/T-02", Dirty: []string{"new.go"}}
	p.Submit("L-01")
	ls := load(now.Add(7 * time.Second))
	if l := ls[0]; l.State != "working" || l.Column != "working" || l.Task != "T-01" || l.ReadAge == nil || *l.ReadAge != 7 {
		t.Errorf("the slow lane %+v (age %v); want its last good row, 7 s old", l, l.ReadAge)
	}
	if ls[0].DoneAge == nil {
		t.Error("the slow lane has no submit time; want the store's current one")
	}
	if l := ls[1]; l.ReadAge != nil || !slices.Equal(l.Paths, []string{"new.go"}) {
		t.Errorf("the other lane %+v (age %v); want its new state, read now", l, l.ReadAge)
	}
}
