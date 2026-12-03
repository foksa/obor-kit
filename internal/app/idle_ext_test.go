package app_test

import "testing"

// A watch on the last task comes first, then the idle line of the same merge.
func TestIdleLineAfterTheWatchLine(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		r.start()
		if reply, err := r.watch("w1", "T-1", false); err != nil || reply != "WATCHING T-1" {
			t.Fatalf("watch: %q, %v", reply, err)
		}
		r.mergedTask()
		sha := r.scratch.TargetHead()[:7]
		watch, idle := "[obor] T-1 merged "+sha, idleLineText("T-1 merged "+sha)
		r.settleIdle()
		r.waitFor("both lines posted", func() bool {
			return r.inbox.count("pj-lead", watch) == 1 && r.inbox.count("pj-lead", idle) == 1
		})
		wi, ii := -1, -1
		for i, p := range r.inbox.posted() {
			switch p {
			case "pj-lead: " + watch:
				wi = i
			case "pj-lead: " + idle:
				ii = i
			}
		}
		if wi < 0 || ii < 0 || wi > ii {
			t.Errorf("watch line at %d, idle line at %d; want the watch line first: %q", wi, ii, r.inbox.posted())
		}
	})
}
