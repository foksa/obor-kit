package app_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// The owner-wait (obor idle --owner) as the case table of docs/research/idle-owner-prep.md states it, one row per case:
// each row starts from ownerWaiting's state (the wait recorded on a fresh project, then T-1's merge: a new key with its
// line that needs no acknowledgement), runs its event, checks what serve sent and the wait after, and then restarts
// serve (replayedIdle), which must fold the same state from its log.

const ownerWhy = "the API key"

// ownerLineFor is the owner-wait's line after task's merge.
func ownerLineFor(r *loopRig, task string) string {
	r.t.Helper()
	return `[obor] idle: nothing in flight (last: ` + task + ` merged ` + r.scratch.TargetHead()[:7] + `); waiting on owner: ` +
		ownerWhy + ` — dispatch what does not need them`
}

// ownerWaitShown is obor idle's text for an idle state while the wait recorded at began is in force.
func ownerWaitShown(began time.Time) string {
	return "IDLE: waiting on owner: " + ownerWhy + " (since " + began.Local().Format("Jan 2 15:04") + ")"
}

// busyWaitShown is obor idle's text for a busy pipeline while the owner-wait is in force; open is what is in flight.
func busyWaitShown(open string) string {
	return "NOT IDLE: " + open + "; waiting on owner: " + ownerWhy
}

// ownerWait records the owner-wait for why as the lead.
func (r *loopRig) ownerWait(callID, why string) {
	r.t.Helper()
	if reply, err := r.line(callID, &wire.IdleReq{Owner: true, Why: why}); err != nil || reply != "WAITING ON OWNER: "+why {
		r.t.Fatalf("obor idle --owner: %q, %v", reply, err)
	}
}

// idleShown is obor idle's answer (no text): the state as it shows it.
func (r *loopRig) idleShown() string {
	r.t.Helper()
	reply, err := r.line(fmt.Sprintf("q%d", r.callIDs.Add(1)), &wire.IdleReq{})
	if err != nil {
		r.t.Fatalf("obor idle: %v", err)
	}
	return reply
}

// ownerWaiting is the rows' start: the lead records the owner-wait on a fresh project (no key yet), then T-1 merges:
// a new key, whose line needs no acknowledgement. pre (nil: none) runs before serve starts. It returns when the wait
// began.
func ownerWaiting(t *testing.T, pre func(r *loopRig), opts ...rigOpt) (*loopRig, time.Time) {
	t.Helper()
	r := newLoopRig(t, opts...)
	if pre != nil {
		pre(r)
	}
	r.start()
	began := r.clock.Now()
	r.ownerWait("o1", ownerWhy)
	r.mergedTask()
	r.settleIdle()
	line := ownerLineFor(r, "T-1")
	r.waitFor("the owner-wait's line", func() bool { return r.inbox.count("pj-lead", line) == 1 })
	return r, began
}

// replayedIdle restarts serve, a replay of its log, and checks that obor idle and obor status show the state they
// showed before it.
func (r *loopRig) replayedIdle() {
	r.t.Helper()
	shown, st := r.idleShown(), r.app.Status().Project.Idle
	r.stop()
	r.start()
	if got := r.idleShown(); got != shown {
		r.t.Errorf("obor idle after the replay %q, before it %q", got, shown)
	}
	got := r.app.Status().Project.Idle
	if (got == nil) != (st == nil) || got != nil && *got != *st {
		r.t.Errorf("status idle after the replay %+v, before it %+v", got, st)
	}
}

// waitsOn checks the wait began at is in force: obor idle and obor status show it.
func (r *loopRig) waitsOn(began time.Time) {
	r.t.Helper()
	if got := r.idleShown(); got != ownerWaitShown(began) {
		r.t.Errorf("obor idle %q, want %q", got, ownerWaitShown(began))
	}
	why := strings.TrimPrefix(ownerWaitShown(began), "IDLE: ")
	if st := r.app.Status().Project.Idle; st == nil || !st.Acked || st.Why != why {
		r.t.Errorf("status idle %+v, want acknowledged by the wait (%q)", st, why)
	}
}

// busyWait checks obor idle shows open in flight with the owner-wait still in force.
func (r *loopRig) busyWait(open string) {
	r.t.Helper()
	if got := r.idleShown(); got != busyWaitShown(open) {
		r.t.Errorf("obor idle %q, want the wait in force on %q (%q)", got, open, busyWaitShown(open))
	}
}

// The owner-wait ends at work the lead or the owner issues now, not at serve's own start of a request recorded
// before it: a queued --after request whose dependency merged, and a lane wait that got a lane, keep the wait; a new
// direct dispatch ends it. Each row runs its request and event on a started rig, checks obor idle, and replays serve.
func TestOwnerWaitDispatchOrigin(t *testing.T) {
	t.Parallel()
	// queued is a row's run once its request is ready: serve dispatches T-1 and the wait stays.
	queued := func(t *testing.T, r *loopRig, ready func()) {
		t.Helper()
		ready()
		r.waitFor("T-1's queued dispatch", func() bool { return r.taskStep("T-1", "fact dispatch") == 1 })
		r.busyWait("T-1 open (L-01)")
	}
	for _, c := range []struct {
		name  string
		setup func(r *loopRig)
		run   func(t *testing.T, r *loopRig)
	}{
		{name: "1 a queued --after request's start keeps it",
			setup: func(r *loopRig) {
				r.specOf("T-2", "# T-2 — Dependency\n\nDifficulty: medium\n")
				if reply, err := r.waitAfter("d1", "T-2"); err != nil || !strings.HasPrefix(reply, waitingAfter2) {
					r.t.Fatalf("dispatch T-1 --after T-2: %q, %v; want the wait", reply, err)
				}
				r.ownerWait("o1", ownerWhy)
			},
			run: func(t *testing.T, r *loopRig) {
				queued(t, r, func() { r.scratch.Land("T-2") }) // obor merge by hand: the dependency is ready
			}},
		{name: "2 a new direct dispatch ends it",
			setup: func(r *loopRig) {
				r.ownerWait("o1", ownerWhy)
				r.specOf("T-1", "# T-1 — Work\n\nDifficulty: medium\n")
				if reply, err := r.dispatchLevel("d1"); err != nil || !strings.HasPrefix(reply, "DISPATCHED T-1 → L-01") {
					r.t.Fatalf("dispatch T-1: %q, %v; want the dispatch", reply, err)
				}
			},
			run: func(t *testing.T, r *loopRig) {
				t.Helper()
				if got := r.idleShown(); got != "NOT IDLE: T-1 open (L-01)" {
					t.Errorf("obor idle %q, want the task open with no wait", got)
				}
			}},
		{name: "3 a lane-free start of a waiting request keeps it",
			setup: func(r *loopRig) {
				r.setLane(func(l *port.Lane) { l.State, l.Task = "working", "T-9" })
				r.specOf("T-1", "# T-1 — Work\n\nDifficulty: medium\n")
				if reply, err := r.dispatchLevel("d1"); err != nil ||
					!strings.HasPrefix(reply, "WAITING T-1 (queued): waiting for a free lane") {
					r.t.Fatalf("dispatch T-1 onto no free lane: %q, %v; want the wait", reply, err)
				}
				r.ownerWait("o1", ownerWhy)
			},
			run: func(t *testing.T, r *loopRig) {
				queued(t, r, func() { r.setLane(func(l *port.Lane) { l.State, l.Task = "free", "" }) })
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := newLoopRig(t, dispatching())
				r.start()
				c.setup(r)
				c.run(t, r)
				r.replayedIdle()
			})
		})
	}
}

func TestOwnerWaitCases(t *testing.T) {
	t.Parallel()
	reviewer := withConfig(testkit.Set("agents.roles.reviewer", ""))
	busyReviewer := func(r *loopRig) { // a busy reviewer keeps a review request in flight (its pane there at the start)
		r.addPane(port.Pane{ID: "w1:p5", Label: "pj-rev", Agent: "claude", Status: "working", Cwd: r.p.Root})
	}
	for _, c := range []struct {
		name string
		pre  func(r *loopRig)
		opts []rigOpt
		run  func(t *testing.T, r *loopRig, began time.Time)
	}{
		{name: "1 obor idle --owner begins a wait, a new one replaces it: one notification each, no line",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if got := r.notifications(); len(got) != 1 || got[0] != (notification{"obor: proj waits on you", ownerWhy}) {
					t.Fatalf("notifications %+v, want the one for the wait", got)
				}
				lines := len(r.inbox.posted())
				r.clock.Add(time.Minute)
				r.ownerWait("o2", "the release date")
				if got := r.notifications(); len(got) != 2 || got[1] != (notification{"obor: proj waits on you", "the release date"}) {
					t.Errorf("notifications %+v, want a second one for the new wait", got)
				}
				want := "IDLE: waiting on owner: the release date (since " + r.clock.Now().Local().Format("Jan 2 15:04") + ")"
				if got := r.idleShown(); got != want {
					t.Errorf("obor idle %q, want the new wait %q", got, want)
				}
				r.passes()
				if n := len(r.inbox.posted()); n != lines {
					t.Errorf("%d lines after the new wait, want none (%q)", n-lines, r.inbox.posted())
				}
			}},
		{name: "2 a new key while waiting: its line needs no ack, no idle line",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if got := r.idlePosts(); len(got) != 1 || got[0] != ownerLineFor(r, "T-1") {
					t.Errorf("idle lines %q, want the owner-wait's line alone", got)
				}
				r.waitsOn(began)
			}},
		{name: "3 30 min after that line: no ping and no idle notification",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.later(31 * time.Minute)
				r.passes()
				if n := len(r.idlePosts()); n != 1 {
					t.Errorf("%d idle lines after 31m, want the one", n)
				}
				if n := len(r.notifications()); n != 1 {
					t.Errorf("%d notifications, want the wait's one", n)
				}
				r.waitsOn(began)
			}},
		{name: "4 the owner's typed prompt ends it and covers the key: nothing sent",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if reply, err := r.line("t1", &wire.OwnerTypedReq{}); err != nil || reply != "ENDED wait on owner: "+ownerWhy {
					t.Fatalf("owner_typed: %q, %v", reply, err)
				}
				want := "IDLE: the owner's prompt ended the wait on owner: " + ownerWhy
				if got := r.idleShown(); got != want {
					t.Errorf("obor idle %q, want %q", got, want)
				}
				if reply, err := r.line("t1", &wire.OwnerTypedReq{}); err != nil || reply != "ENDED wait on owner: "+ownerWhy {
					t.Errorf("owner_typed again with the same call: %q, %v; want the stored reply", reply, err)
				}
				if reply, err := r.line("t3", &wire.OwnerTypedReq{}); err != nil || reply != "NO WAIT" {
					t.Errorf("owner_typed with no wait in force: %q, %v; want NO WAIT", reply, err)
				}
				r.later(31 * time.Minute)
				r.passes()
				if n, m := len(r.idlePosts()), len(r.notifications()); n != 1 || m != 1 {
					t.Errorf("%d idle lines, %d notifications after the end and 31m; want the wait's one each", n, m)
				}
			}},
		{name: "5 the lead's kind reports no typed prompt (agy, Codex): nothing reaches serve, the wait stays",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.later(time.Hour)
				r.waitsOn(began)
				if n := len(r.idlePosts()); n != 1 {
					t.Errorf("%d idle lines an hour on, want the one", n)
				}
			}},
		{name: "6 a prompt the hook does not report (obor's line) stays; a report not from the lead's hook is refused",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				// obor's own line to the lead (the wait's line itself) has been posted: the wait is still in force
				if _, err := r.line("t1", &wire.OwnerTypedReq{Envelope: wire.Envelope{Role: "worker", Agent: "pj-l-01"}}); err == nil ||
					err.Error() != "owner_typed: the lead's prompt hook reports the owner's prompt, not pj-l-01 (role worker)" {
					t.Errorf("owner_typed from a worker: %v, want the refusal", err)
				}
				r.waitsOn(began)
			}},
		{name: "7 the lead's review request ends it: today's rules from then on",
			pre: busyReviewer, opts: []rigOpt{reviewer},
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if reply, err := r.line("r1", &wire.ReviewReq{}); err != nil || reply != "REVIEW REQUESTED (now)" {
					t.Fatalf("review: %q, %v", reply, err)
				}
				if got := r.idleShown(); got != "NOT IDLE: RV-1 review request pending" {
					t.Errorf("obor idle %q, want busy with no wait", got)
				}
				if reply, err := r.line("r2", &wire.ReviewReq{Clear: true}); err != nil || reply != "REVIEW REQUEST ENDED" {
					t.Fatalf("review --rm: %q, %v", reply, err)
				}
				r.settleIdle()
				line := idleLineText("T-1 merged " + r.scratch.TargetHead()[:7])
				r.waitFor("the idle line of the request's end", func() bool { return r.inbox.count("pj-lead", line) == 1 })
			}},
		{name: "8 a plain obor idle ends it and acknowledges the key",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if reply, err := r.line("a1", &wire.IdleReq{Why: "nothing else to do"}); err != nil ||
					reply != "ACKED idle: nothing else to do" {
					t.Fatalf("obor idle <why>: %q, %v", reply, err)
				}
				if got := r.idleShown(); got != "IDLE: nothing else to do" {
					t.Errorf("obor idle %q, want the ack", got)
				}
				r.later(31 * time.Minute)
				r.passes()
				if n, m := len(r.idlePosts()), len(r.notifications()); n != 1 || m != 1 {
					t.Errorf("%d idle lines, %d notifications after the ack and 31m; want the wait's one each", n, m)
				}
			}},
		{name: "9 12 h after it began it ends: the open key gets the idle line, the ping 30 min later",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.clock.Add(began.Add(12 * time.Hour).Sub(r.clock.Now()))
				r.settleIdle()
				line := idleLineFor(r, "T-1")
				r.waitFor("the idle line", func() bool { return r.inbox.count("pj-lead", line) == 1 })
				r.later(31 * time.Minute)
				r.waitFor("the ping", func() bool { return len(r.idlePosts()) == 3 })
				if got := r.notifications(); len(got) != 2 || got[1].Title != "obor: proj is idle" {
					t.Errorf("notifications %+v, want the wait's and the idle one", got)
				}
			}},
		{name: "10 obor send from another project to the lead: the wait stays",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if reply, err := r.line("s1", &wire.SendReq{Text: "hello", From: "other"}); err != nil ||
					!strings.HasPrefix(reply, "SENT to pj-lead") {
					t.Fatalf("send: %q, %v", reply, err)
				}
				r.passes()
				r.waitsOn(began)
			}},
		{name: "11 a serve restart keeps it, the 12 h count from its record",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.stop()
				r.start()
				r.waitsOn(began)
				r.clock.Add(began.Add(12*time.Hour - time.Minute).Sub(r.clock.Now()))
				r.passes()
				r.waitsOn(began)
				r.later(time.Minute)
				if got := r.idleShown(); !strings.HasPrefix(got, "IDLE, not acknowledged since ") {
					t.Errorf("obor idle %q 12 h after the wait began, want the open state", got)
				}
			}},
		{name: "12 a new lead session finds it in serve's state: obor status and obor idle show it",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.waitsOn(began)
			}},
		{name: "13 a lost hook call (serve down) leaves it; a plain ack still ends it",
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.stop() // the hook finds no socket: nothing is told
				r.start()
				r.waitsOn(began)
				if reply, err := r.line("a1", &wire.IdleReq{Why: "answered elsewhere"}); err != nil ||
					reply != "ACKED idle: answered elsewhere" {
					t.Fatalf("obor idle <why>: %q, %v", reply, err)
				}
			}},
		{name: "14 obor idle shows it, idle and busy",
			pre: busyReviewer, opts: []rigOpt{reviewer},
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.waitsOn(began)
				// a review request is the lead's work: the wait begun after it is in force while it is pending
				if reply, err := r.line("r1", &wire.ReviewReq{}); err != nil || reply != "REVIEW REQUESTED (now)" {
					t.Fatalf("review: %q, %v", reply, err)
				}
				r.clock.Add(time.Minute)
				again := r.clock.Now()
				r.ownerWait("o2", ownerWhy)
				if got, want := r.idleShown(), busyWaitShown("RV-1 review request pending"); got != want {
					t.Errorf("obor idle %q, want %q", got, want)
				}
				if reply, err := r.line("r2", &wire.ReviewReq{Clear: true}); err != nil || reply != "REVIEW REQUEST ENDED" {
					t.Fatalf("review --rm: %q, %v", reply, err)
				}
				r.waitsOn(again)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r, began := ownerWaiting(t, c.pre, c.opts...)
				c.run(t, r, began)
				r.replayedIdle()
			})
		})
	}
}
