package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// The owner-wait's (obor idle --owner) cases, one row per event: each row starts from ownerWaiting's state (the wait
// recorded on a fresh project, then T-1's merge: a new key with its line that needs no acknowledgement), runs its
// event, checks what serve sent and the wait after, and then restarts serve (replayedIdle), which must fold the same
// state from its log.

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

// leadRunningPane puts the lead pj-lead running identified in w1:p5 before serve starts (for the ping's note).
func leadRunningPane(r *loopRig) {
	r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root))
}

// ownerWaitSeq is the last owner-wait's fact seq in r's log ("": none), for the reminder's key.
func (r *loopRig) ownerWaitSeq() int64 {
	r.t.Helper()
	var seq int64
	for _, rec := range r.records() {
		if rec.Task != event.IdleTask || rec.Step != event.StepIdleAck {
			continue
		}
		var d struct {
			Owner bool `json:"owner"`
		}
		if json.Unmarshal(rec.Data, &d) == nil && d.Owner {
			seq = rec.Seq
		}
	}
	if seq == 0 {
		r.t.Fatal("precondition: no owner-wait in the log")
	}
	return seq
}

// pingLines is r's log lines of the idle ping keyed by seq, in order.
func (r *loopRig) pingLines(seq int64) []string {
	r.t.Helper()
	var out []string
	for _, rec := range r.records() {
		var m event.Message
		if rec.Task == event.MsgTask && rec.Step == event.StepMessage && json.Unmarshal(rec.Data, &m) == nil &&
			m.Of.Kind == "idle.ping" && m.Of.Seq == seq {
			out = append(out, m.Line)
		}
	}
	return out
}

// ownerWait records the owner-wait for why as the lead, then waits for its note: the rig sets no settings, so no
// delay, and the pass the wait's kick runs shows it.
func (r *loopRig) ownerWait(callID, why string) {
	r.t.Helper()
	n := len(r.notifications())
	r.ownerWaitCall(callID, why)
	r.waitFor("the wait's note", func() bool { return len(r.notifications()) == n+1 })
}

// ownerWaitCall records the owner-wait for why as the lead (obor idle --owner): its reply alone, no note.
func (r *loopRig) ownerWaitCall(callID, why string) {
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
	w := r.app.Status().Project.OwnerWait
	r.stop()
	r.start()
	if got := r.idleShown(); got != shown {
		r.t.Errorf("obor idle after the replay %q, before it %q", got, shown)
	}
	got := r.app.Status().Project.Idle
	if (got == nil) != (st == nil) || got != nil && *got != *st {
		r.t.Errorf("status idle after the replay %+v, before it %+v", got, st)
	}
	if got := r.app.Status().Project.OwnerWait; (got == nil) != (w == nil) || got != nil && *got != *w {
		r.t.Errorf("status owner_wait after the replay %+v, before it %+v", got, w)
	}
}

// ownerWaitOn checks status carries the wait begun at in force, whatever the pipeline does.
func (r *loopRig) ownerWaitOn(began time.Time) {
	r.t.Helper()
	if got := r.app.Status().Project.OwnerWait; got == nil || got.Why != ownerWhy || got.Since != began.Unix() {
		r.t.Errorf("status owner_wait %+v, want why %q since %d", got, ownerWhy, began.Unix())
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
	r.ownerWaitOn(began)
}

// busyWait checks obor idle shows open in flight with the owner-wait still in force, and status carries it.
func (r *loopRig) busyWait(open string, began time.Time) {
	r.t.Helper()
	if got := r.idleShown(); got != busyWaitShown(open) {
		r.t.Errorf("obor idle %q, want the wait in force on %q (%q)", got, open, busyWaitShown(open))
	}
	r.ownerWaitOn(began)
}

func TestOwnerWaitCases(t *testing.T) {
	t.Parallel()
	reviewer := withConfig(testkit.Set("agents.roles.reviewer", ""))
	researcher := withConfig(testkit.Set("agents.roles.researcher", "sonnet"))
	researcherPane := func(r *loopRig) {
		r.addPane(port.Pane{ID: "w1:p7", Label: "pj-researcher", Agent: "claude", Status: "idle", Cwd: r.p.Root})
	}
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
		{name: "7 the lead's review request keeps it",
			pre: busyReviewer, opts: []rigOpt{reviewer},
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if reply, err := r.line("r1", &wire.ReviewReq{}); err != nil || reply != "REVIEW REQUESTED (now)" {
					t.Fatalf("review: %q, %v", reply, err)
				}
				r.busyWait("RV-1 review request pending", began)
				if reply, err := r.line("r2", &wire.ReviewReq{Clear: true}); err != nil || reply != "REVIEW REQUEST ENDED" {
					t.Fatalf("review --rm: %q, %v", reply, err)
				}
				r.settleIdle()
				// the request's end is a new key: it gets the owner-wait's line again, not the idle line
				line := ownerLineFor(r, "T-1")
				r.waitFor("the owner-wait's line of the request's end", func() bool { return r.inbox.count("pj-lead", line) == 2 })
				r.waitsOn(began)
			}},
		{name: "7a a brief while waiting keeps it", pre: researcherPane, opts: []rigOpt{researcher},
			run: func(t *testing.T, r *loopRig, began time.Time) {
				if reply, err := r.line("b1", &wire.BriefReq{To: "pj-researcher", Text: "look at the docs"}); err != nil ||
					!strings.HasPrefix(reply, "BRIEFED pj-researcher") {
					t.Fatalf("brief pj-researcher: %q, %v", reply, err)
				}
				r.passes()
				r.busyWait("pj-researcher holds a brief", began)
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
			pre: leadRunningPane,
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
		{name: "9a 12 h after a wait begun while idle: the ping alone, aged from the wait",
			pre: leadRunningPane,
			run: func(t *testing.T, r *loopRig, began time.Time) {
				r.ownerWait("o2", ownerWhy) // idle now: the wait holds T-1's merge key
				r.clock.Add(12 * time.Hour)
				r.passes()
				ping := idleLineFor(r, "T-1") + " (again, 12h)"
				r.waitFor("the ping of the wait's key", func() bool { return r.inbox.count("pj-lead", ping) == 1 })
				if n := len(r.idlePosts()); n != 2 {
					t.Errorf("%d idle lines, want the wait's line and the ping alone: %q", n, r.idlePosts())
				}
				if got := r.notifications(); len(got) != 3 || got[2].Title != "obor: proj is idle" {
					t.Errorf("notifications %+v, want the two waits' and the idle one", got)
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

// The owner-wait reminder across serve's start: a wait begun while idle whose 12 h fell due while serve was down
// gets its line (the key recorded done) and no note, then or after a later start; expiring while serve runs, the
// note goes as today when the lead agent is identified, and not when it is not (its line still records the key).
func TestOwnerWaitReminderServeDown(t *testing.T) {
	t.Parallel()
	t.Run("restarted past expiry: no note, key done, no note later", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r, _ := ownerWaiting(t, nil)
			r.ownerWait("o2", ownerWhy) // idle now: the wait holds T-1's merge key
			seq := r.ownerWaitSeq()
			if n := len(r.notifications()); n != 2 {
				t.Fatalf("precondition: %d notifications, want the two waits'", n)
			}
			r.stop()
			r.clock.Add(13 * time.Hour) // past the wait's 12 h, while serve is down
			r.start()
			r.passes()
			r.waitFor("the reminder's line", func() bool { return len(r.pingLines(seq)) == 1 })
			if got := r.notifications(); len(got) != 2 {
				t.Errorf("notifications %+v after the restart, want the two waits' alone", got)
			}
			r.later(time.Hour)
			r.stop()
			r.start()
			r.passes()
			if n := len(r.pingLines(seq)); n != 1 {
				t.Errorf("%d reminder lines after a later start, want the one recorded done", n)
			}
			if got := r.notifications(); len(got) != 2 {
				t.Errorf("notifications %+v after the later start, want still the two waits'", got)
			}
		})
	})
	t.Run("expiring while serve runs with the lead identified: the note as today", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r, _ := ownerWaiting(t, leadRunningPane)
			r.ownerWait("o2", ownerWhy) // idle now: the wait holds T-1's merge key
			seq := r.ownerWaitSeq()
			r.clock.Add(12 * time.Hour)
			r.passes()
			r.waitFor("the reminder's line", func() bool { return len(r.pingLines(seq)) == 1 })
			if got := r.notifications(); len(got) != 3 || got[2].Title != "obor: proj is idle" {
				t.Errorf("notifications %+v, want the two waits' and the idle one", got)
			}
		})
	})
	t.Run("expiring with no lead identified: no note, and none when the lead appears later", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r, _ := ownerWaiting(t, nil)
			r.ownerWait("o2", ownerWhy) // idle now: the wait holds T-1's merge key
			seq := r.ownerWaitSeq()
			r.clock.Add(12 * time.Hour)
			r.passes()
			r.waitFor("the reminder's line", func() bool { return len(r.pingLines(seq)) == 1 })
			if got := r.notifications(); len(got) != 2 {
				t.Errorf("notifications %+v, want the two waits' alone", got)
			}
			r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root)) // the lead starts later
			r.push()
			r.passes()
			if n := len(r.pingLines(seq)); n != 1 {
				t.Errorf("%d reminder lines after the lead appeared, want the one recorded done", n)
			}
			if got := r.notifications(); len(got) != 2 {
				t.Errorf("notifications %+v after the lead appeared, want still the two waits'", got)
			}
		})
	})
}
