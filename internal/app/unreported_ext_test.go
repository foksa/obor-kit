package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/settings"
)

// A worker's unreported stop: its Stop hook let a stop through on stop_hook_active while its task awaited its
// task_done, and its turn request says so (TurnReq.Unreported). Serve records the worker's question at once.

// unreportedReason is the question the rig's worker's unreported stop records.
const unreportedReason = "asks: pj-l-01 stopped without a report (a question in chat?): read its pane w1:p1"

// unreportedStep is its fact as the log's steps show it.
const unreportedStep = "0 fact needs-you{" + unreportedReason + "}"

// unreportedRig is the fetch rig with T-1's worker on attempt 1, its session's inbox recorded (a line to it is
// posted), the settings' wait_delay 10 s (a lane's dialog note goes at its 5 s floor), its pane idle: it stopped.
func unreportedRig(t *testing.T) *loopRig {
	t.Helper()
	r := fetchRig(t)
	secs := 10
	r.settings = func() (settings.Settings, []string, error) {
		return settings.Settings{Notifications: settings.Notifications{WaitDelay: &secs}}, nil, nil
	}
	r.inbox.record("pj-l-01")
	r.start()
	r.mustDispatch("d1")
	r.waitStep("1 result work")
	r.workerNext("n1")
	r.waitFor("working", func() bool { return r.taskState() == "working" })
	r.workerIs("idle")
	return r
}

// stopTurn is pj-l-01's Stop hook's turn request, unreported or not.
func (r *loopRig) stopTurn(unreported bool) (string, error) {
	return r.line(wire.NewCallID(), &wire.TurnReq{Envelope: wire.Envelope{Agent: "pj-l-01", Role: "worker"},
		Lane: "L-01", Ended: true, Unreported: unreported})
}

// unreportedInForce is how many of T-1's unreported-stop questions are in force.
func (r *loopRig) unreportedInForce() int {
	n := 0
	for _, f := range r.app.Status().Project.Facts {
		if f.Task == "T-1" && f.Step == event.StepNeedsYou && f.Fact().Reason == unreportedReason {
			n++
		}
	}
	return n
}

// unreportedNotes is the owner's notes of the unreported stop shown so far.
func (r *loopRig) unreportedNotes() int {
	n := 0
	for _, x := range r.notifications() {
		if x.Body == "T-1 in L-01: "+unreportedReason {
			n++
		}
	}
	return n
}

// withdraw is the rig's Options.Withdraw: it records the key.
func (r *loopRig) withdraw(_ context.Context, key string) error {
	r.mu.Lock()
	r.withdrawn = append(r.withdrawn, key)
	r.mu.Unlock()
	return nil
}

// withdrawals is the keys withdrawn so far.
func (r *loopRig) withdrawals() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.withdrawn)
}

// raised is unreportedRig with its unreported stop told, its question in force and noted to the owner at the floor
// (none a second before it).
func raised(t *testing.T) *loopRig {
	t.Helper()
	r := unreportedRig(t)
	reply, err := r.stopTurn(true)
	if err != nil || reply != "TURN pj-l-01 (needs-you T-1: stopped without a report)" {
		t.Fatalf("the unreported stop: %q, %v", reply, err)
	}
	r.waitStep(unreportedStep)
	r.clock.Add(4 * time.Second)
	r.passes()
	if n := r.unreportedNotes(); n != 0 {
		t.Fatalf("%d notes a second before the floor, want none", n)
	}
	r.clock.Add(time.Second)
	r.waitFor("the owner's note at the floor", func() bool { return r.unreportedNotes() == 1 })
	return r
}

// The unreported stop raises the worker's question at once: one fact needs-you{asks: …} naming the agent and its pane,
// the lead's line "[obor] needs-you T-1 (L-01): …" naming obor resume, and the owner's dialog note at the 5 s floor
// (raised), once. The lane row stays unblocked (the next stop loop is nudged again). Another unreported stop records
// nothing more; the worker's activity does not end it, and an idle wait adds no stall.
func TestUnreportedStopNeedsYou(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := raised(t)
		const line = "[obor] needs-you T-1 (L-01): " + unreportedReason
		r.waitFor("the lead's line", func() bool {
			for _, p := range r.inbox.posted() {
				if strings.HasPrefix(p, "pj-lead: "+line) && strings.Contains(p, `obor resume T-1`) {
					return true
				}
			}
			return false
		})
		if f := r.app.Status().Project.Facts; len(f) != 1 || f[0].Fact().Agent != "pj-l-01" || f[0].Fact().Pane != "w1:p1" {
			t.Fatalf("facts in force %+v, want the one question naming pj-l-01 in w1:p1", f)
		}
		if row, ok, err := r.laneRow("L-01"); err != nil || !ok || row.Task != "T-1" || row.Blocked || row.Finished != 0 {
			t.Errorf("L-01's row %+v (present %v, %v), want T-1 awaiting its task_done, not blocked", row, ok, err)
		}
		if reply, err := r.stopTurn(true); err != nil || reply != "TURN pj-l-01 (no stop)" {
			t.Errorf("a second unreported stop: %q, %v; want nothing recorded", reply, err)
		}
		r.workerIs("working")
		r.passes()
		r.workerIs("idle")
		r.later(25 * time.Minute)
		r.later(time.Minute)
		if r.count(unreportedStep) != 1 || r.hasPrefix("0 fact stalled") || r.hasPrefix("0 fact resumed") ||
			r.unreportedInForce() != 1 || r.facts() != 1 {
			t.Errorf("after activity and 26 min idle: %q; want only the one question in force", r.steps())
		}
		if n := r.unreportedNotes(); n != 1 {
			t.Errorf("%d notes, want one", n)
		}
	})
}

// obor resume on the question sends its text to the worker as "[obor answer] <text>" in the same attempt: the question
// ends and its note is withdrawn once. The worker's report then submits attempt 1.
func TestUnreportedStopResume(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := raised(t)
		if len(r.withdrawals()) != 0 {
			t.Fatalf("precondition: withdrawn %v while in force", r.withdrawals())
		}
		reply, err := r.answer("", "a1", "approved: install it")
		if err != nil || reply != "ANSWERED T-1: obor serve sends pj-l-01 the answer" {
			t.Fatalf("resume: %q, %v; want ANSWERED", reply, err)
		}
		r.waitFor("the answer posted to the worker", func() bool {
			return r.inbox.count("pj-l-01", "[obor answer] approved: install it") == 1
		})
		r.waitFor("the question ended", func() bool { return r.unreportedInForce() == 0 })
		r.waitFor("its note withdrawn", func() bool { return len(r.withdrawals()) == 1 })
		if w := r.withdrawals(); !strings.HasPrefix(w[0], "proj/needs/T-1/") {
			t.Errorf("withdrawn %v, want the question's note", w)
		}
		r.work("feature.txt", "feature\n")
		full := "Summary: done.\nSelf-check: ok.\nSkipped: none.\nOpen questions: none."
		if reply, err := r.callDone("pj-l-01", "worker", "t1", full); err != nil || reply != "submitted" {
			t.Fatalf("task_done after the answer: %q, %v", reply, err)
		}
		r.waitStep("1 fact submitted")
	})
}

// The worker's task_done ends the question (its lane no longer holds the task open) and withdraws its note; its
// Blocked: report ends it too, its own question then the one in force.
func TestUnreportedStopEnds(t *testing.T) {
	t.Parallel()
	t.Run("task_done", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := raised(t)
			r.work("feature.txt", "feature\n")
			full := "Summary: done.\nSelf-check: ok.\nSkipped: none.\nOpen questions: none."
			if reply, err := r.callDone("pj-l-01", "worker", "t1", full); err != nil || reply != "submitted" {
				t.Fatalf("task_done: %q, %v", reply, err)
			}
			r.waitFor("the question ended", func() bool { return r.unreportedInForce() == 0 })
			r.waitFor("its note withdrawn", func() bool { return len(r.withdrawals()) == 1 })
		})
	})
	t.Run("Blocked report", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := raised(t)
			if _, err := r.callDone("pj-l-01", "worker", "b1", "Summary: half done\nBlocked: may I run adb install?\n"); err != nil {
				t.Fatal(err)
			}
			r.waitStep("0 fact needs-you{asks: may I run adb install?}")
			r.waitFor("the unreported question ended", func() bool { return r.unreportedInForce() == 0 })
			if f := r.app.Status().Project.Facts; len(f) != 1 || f[0].Fact().Reason != "asks: may I run adb install?" {
				t.Errorf("facts in force %+v, want the Blocked: report's question alone", f)
			}
			r.waitFor("its note withdrawn", func() bool { return len(r.withdrawals()) == 1 })
		})
	})
}

// No question: a stop not marked unreported (the first stop, which the hook blocked), and an unreported stop met with
// the task's Blocked: report in force or its report submitted (the row blocked or finished, serve's view of it).
func TestUnreportedStopNone(t *testing.T) {
	t.Parallel()
	t.Run("not unreported", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := unreportedRig(t)
			if reply, err := r.stopTurn(false); err != nil || reply != "TURN pj-l-01 (no stop)" {
				t.Errorf("a stop's turn: %q, %v", reply, err)
			}
			r.later(10 * time.Second)
			if r.facts() != 0 || r.hasPrefix("0 fact needs-you") || len(r.notifications()) != 0 {
				t.Errorf("after a plain stop: %q, notes %+v; want nothing", r.steps(), r.notifications())
			}
		})
	})
	t.Run("Blocked report in force", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := unreportedRig(t)
			if _, err := r.callDone("pj-l-01", "worker", "b1", "Summary: half done\nBlocked: may I run adb install?\n"); err != nil {
				t.Fatal(err)
			}
			r.waitStep("0 fact needs-you{asks: may I run adb install?}")
			if row, ok, err := r.laneRow("L-01"); err != nil || !ok || !row.Blocked {
				t.Fatalf("precondition: L-01's row %+v (present %v, %v), want blocked", row, ok, err)
			}
			if reply, err := r.stopTurn(true); err != nil || reply != "TURN pj-l-01 (no stop)" {
				t.Errorf("an unreported stop with the question in force: %q, %v", reply, err)
			}
			r.passes()
			if r.has(unreportedStep) || r.facts() != 1 {
				t.Errorf("after it: %q; want the Blocked: report's question alone", r.steps())
			}
		})
	})
	t.Run("submitted", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := unreportedRig(t)
			r.work("feature.txt", "feature\n")
			full := "Summary: done.\nSelf-check: ok.\nSkipped: none.\nOpen questions: none."
			if reply, err := r.callDone("pj-l-01", "worker", "t1", full); err != nil || reply != "submitted" {
				t.Fatalf("task_done: %q, %v", reply, err)
			}
			r.waitStep("1 fact submitted")
			if reply, err := r.stopTurn(true); err != nil || !strings.HasPrefix(reply, "TURN pj-l-01 (no stop)") {
				t.Errorf("an unreported stop after the submission: %q, %v", reply, err)
			}
			r.passes()
			if r.has(unreportedStep) {
				t.Errorf("after it: %q; want no question", r.steps())
			}
		})
	})
}

// A replay (serve restarted after the note) keeps the one question in force with no second note; the hook's retry of
// the same stop after the restart records nothing.
func TestUnreportedStopReplay(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := raised(t)
		r.stop()
		r.start()
		r.later(10 * time.Second)
		r.later(time.Minute)
		if n := r.unreportedInForce(); n != 1 {
			t.Fatalf("after the replay: %d questions in force, want 1: %q", n, r.steps())
		}
		if n := r.unreportedNotes(); n != 1 {
			t.Errorf("after the replay: %d notes, want the one before it", n)
		}
		if reply, err := r.stopTurn(true); err != nil || reply != "TURN pj-l-01 (no stop)" {
			t.Errorf("the retried stop: %q, %v; want nothing recorded", reply, err)
		}
		r.passes()
		if n := r.count(unreportedStep); n != 1 {
			t.Errorf("%d question facts in the log, want 1: %q", n, r.steps())
		}
		if w := r.withdrawals(); len(w) != 0 {
			t.Errorf("withdrawn %v across the replay, want none", w)
		}
	})
}
