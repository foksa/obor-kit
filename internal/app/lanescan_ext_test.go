package app_test

import (
	"strings"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/port"
)

// The reuse preflight reads git itself: a lane the cached table calls free but git says dirty is refused.
func TestDispatchPreflightReadsGitNotTheCache(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, dispatching())
		r.tick = time.Hour // no tick refreshes the table during the test
		r.start()
		if l, ok := app.CachedLane(r.app, r.p.Root, "L-01"); !ok || l.State != "free" {
			t.Fatalf("precondition: the cached table does not call L-01 free: %+v, %v", l, ok)
		}
		r.setLane(func(l *port.Lane) { l.State = "dirty-free" }) // git's answer now
		reply, err := r.dispatch("d1", "L-01", "sonnet")
		if err == nil || !strings.Contains(err.Error(), "lane L-01 is dirty-free (uncommitted changes; --force to dispatch anyway)") || reply != "" {
			t.Fatalf("dispatch on the dirty lane: %q, %v; want the dirty-free refusal", reply, err)
		}
	})
}
