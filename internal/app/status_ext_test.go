package app_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
)

// serve says when it last tried to start a task's lane agent — its newest agent.start record, a refused try too — so
// the view's no-plugin warning waits for the resume's retry, not the dispatch's first try; a replay knows it from the
// log.
func TestStatusStartedIsTheLastStartTry(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, dispatching())
		r.disp.set(func(d *dispatch) {
			d.fail["start"] = func() error { return errors.New("pj-l-01 has background tasks (--force stops them)") }
		})
		r.start()
		first := r.clock.Now().Unix()
		r.mustDispatch("d1")
		r.waitPrefix("1 fact needs-you{start: pj-l-01 has background tasks")
		r.needsYouState()
		r.waitSettled()
		if got := r.started(); got != first {
			t.Fatalf("after the refused start: started %d, want the try's time %d", got, first)
		}
		r.clock.Add(10 * time.Minute)
		r.disp.set(func(d *dispatch) { delete(d.fail, "start") })
		retry := r.clock.Now().Unix()
		r.mustResume("r1", "", "RESUMED T-1: retry (start)")
		r.waitStep("1 result agent.start.2")
		r.waitFor("the retry's start", func() bool { return r.started() == retry })
		r.stop()
		r.launch()
		r.firstCheck()
		if got := r.started(); got != retry {
			t.Errorf("after a replay: started %d, want the retry's %d", got, retry)
		}
	})
}

// obor status' a pending line lists the command steps whose intent waits — a failed one with its error and the age of
// that failure. (The steps a running line lists, and their elapsed time, are TestRunningStepsAreTheCommandStepsWhoseEffectRuns'.)

// TestStatusPendingAfterMergeFailure: a failed after_merge from the real loop, its intent held for obor resume, is a
// pending step with the failure's reason — not a running one with a growing elapsed. (The reason's fold and the failure's
// time are TestPendingStepsWaitForTheirEffect's.)
// A serve that answers before it has read a terminal snapshot says it is starting, with no agents (it does not know
// them yet); once its first stream connects it lists the panes' agents and is no longer starting.
func TestStatusStartingUntilTheFirstSnapshot(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		release, reached := r.holdSubscribe()
		defer release()
		r.launch()
		<-reached
		<-r.app.Loaded()
		st := r.app.Status()
		if st.Project == nil || st.Connected {
			t.Fatalf("precondition: the project loaded and no stream connected, got %+v", st)
		}
		if !st.Project.Starting || len(st.Project.Agents) != 0 {
			t.Errorf("before the first snapshot: starting %v, agents %+v; want starting and none", st.Project.Starting, st.Project.Agents)
		}
		release()
		r.waitFor("connected", func() bool { return r.app.Status().Connected })
		st = r.app.Status()
		if st.Project.Starting || len(st.Project.Agents) == 0 {
			t.Errorf("after the first snapshot: starting %v, agents %+v; want not starting and the panes' agents", st.Project.Starting, st.Project.Agents)
		}
	})
}

func TestStatusPendingAfterMergeFailure(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		r.work("feature.txt", "feature\n")
		r.armScratch("AfterMerge") // every try fails: git I/O: index.lock exists
		r.start()
		r.submit()
		r.accept("c1", r.patch(r.waitJob("pj-int", "T-1/1/review")))
		r.waitPrefix("1 fact needs-you{after_merge failed: git I/O: index.lock exists")
		r.waitFor("the needs-you in force", func() bool { return len(r.app.Status().Project.Facts) == 1 })
		st := r.app.Status()
		for _, s := range st.Project.Running {
			if s.Task == "T-1" && s.Step == event.StepAfterMerge {
				t.Errorf("running steps %+v: after_merge waits for obor resume, it does not run", st.Project.Running)
			}
		}
		var pending []wire.PendingStep
		for _, p := range st.Project.Pending {
			if p.Task == "T-1" && p.Step == event.StepAfterMerge {
				pending = append(pending, p)
			}
		}
		if len(pending) != 1 {
			t.Fatalf("pending steps %+v, want after_merge T-1", st.Project.Pending)
		}
		if !strings.Contains(pending[0].Error, "index.lock exists") {
			t.Errorf("the pending after_merge's error is %q, want the failed fact's reason", pending[0].Error)
		}
	})
}
