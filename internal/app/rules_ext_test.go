package app_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// With no inbox record for the lead the line is queued (obor status lists it) and the owner's notification is
// unchanged; a restart queues no second one, and the record posts it once.
func TestNeedsYouLineQueuedWithoutAnInbox(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, dispatching())
		r.inbox.unrecord("pj-lead")
		r.armPrepare(func() error { return port.Refused{Line: "lane_setup in L-01: rc 1: boom"} })
		r.start()
		r.mustDispatch("d1")
		r.waitFor("the notification", func() bool { return len(r.notifications()) == 1 })
		// The needs rule's line is the toast's record: once it is in the log, a restart sends none again.
		r.waitFor("the needs line recorded", func() bool { return len(r.needsLineFacts()) == 1 })
		r.waitFor("the line queued", func() bool { return len(r.waiting()) == 1 })
		w := r.waiting()[0]
		if w.To != "pj-lead" || !strings.HasPrefix(w.Line, "[obor] needs-you T-1 (L-01): lane: lane_setup in L-01: rc 1: boom") {
			t.Fatalf("waiting %+v, want the needs-you line to pj-lead", w)
		}
		r.stop()
		r.start()
		r.advance(0)
		if n, ww := len(r.needsLineFacts()), r.waiting(); len(ww) != 1 || n != 1 {
			t.Errorf("after a restart: waiting %+v, %d facts; want one line queued once", ww, n)
		}
		if n := r.inbox.count("pj-lead", w.Line); n != 0 {
			t.Errorf("posted %d times with no record", n)
		}
		r.inbox.record("pj-lead")
		r.waitFor("the line posted", func() bool { return r.inbox.count("pj-lead", w.Line) == 1 })
		if n := len(r.notifications()); n != 1 {
			t.Errorf("notifications %d, want 1", n)
		}
	})
}

// A needs-you repeat that fell due while serve was down: the repeat line goes across the restart (its Of records
// it done) and no owner note goes with a repeat, then or later. Its first line rode the one toast.
func TestNeedsRepeatAcrossRestart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, _ := reviewed(t)
		if reply, err := r.ask(&wire.VerdictReq{Envelope: wire.Envelope{Root: r.p.Root,
			Agent: "pj-int", Role: "integrator", CallID: "h1"}, Verb: wire.MethodHold, Task: "T-1",
			Note: "spec deviation: the owner decides"}); err != nil || reply != "HOLD T-1 (job T-1/1/review): the owner is told" {
			t.Fatalf("hold: %q, %v", reply, err)
		}
		var seq int64
		for _, rec := range r.records() {
			if rec.Task == "T-1" && rec.Step == event.StepNeedsYou {
				seq = rec.Seq
			}
		}
		if seq == 0 {
			t.Fatal("precondition: no needs-you fact for T-1")
		}
		r.waitFor("the first line's toast", func() bool { return len(r.notifications()) == 1 })
		r.waitFor("the first line delivered", func() bool {
			if len(r.needsLineFacts()) != 1 {
				return false
			}
			_, ok := r.record(event.MsgTask, event.KindResult, "deliver."+strconv.FormatInt(r.needsLineFacts()[0].Seq, 10))
			return ok
		})
		r.stop()
		r.clock.Add(31 * time.Minute) // past the repeat's 30 min from its delivery, while serve is down
		r.start()
		r.passes()
		r.waitFor("the repeat line", func() bool { return len(r.againLines(seq)) == 1 })
		if n := len(r.notifications()); n != 1 {
			t.Errorf("%d notifications after the restart, want the first line's one alone", n)
		}
		r.later(5 * time.Minute)
		if n := len(r.againLines(seq)); n != 1 {
			t.Errorf("%d repeat lines later, want the one recorded done", n)
		}
		if n := len(r.notifications()); n != 1 {
			t.Errorf("%d notifications later, want still one", n)
		}
	})
}

// The needs-you of a lead line waiting over a day toasts nothing and leaves only the original line queued. (That the
// rule lines no needs-you of the project's own lines is TestNeedsRule's.)
func TestWaitingLineNeedsYouQueuesNoLine(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := lineRig(t, "idle", "working") // the reviewer works: no done reminder among the lines this test counts
		r.inbox.unrecord("pj-lead")
		r.start()
		if _, err := r.line("s1", &wire.SendReq{Text: "hello", From: "other"}); err != nil {
			t.Fatal(err)
		}
		r.advance(25 * time.Hour)
		want := "fact needs-you{line to pj-lead from other waiting over 1d for its delivery: " + sentLine("other", "hello") +
			" (undelivered: " + noRecordWhy + ")}" // why it waits
		r.waitFor("the line's needs-you", func() bool { return r.taskStep(event.MsgTask, want) == 1 })
		if facts := r.msgFacts(); len(facts) != 1 || r.answerOf(facts[0]) != "" {
			t.Errorf("facts %+v; want the line's needs-you, no command to answer it", facts)
		}
		r.advance(0)
		r.advance(0)
		if w, notes := r.waiting(), len(r.notifications()); len(w) != 1 ||
			!strings.HasPrefix(w[0].Line, "[obor other]") || notes != 0 {
			t.Errorf("waiting %+v, notifications %d; want only the original line, none", w, notes)
		}
	})
}
