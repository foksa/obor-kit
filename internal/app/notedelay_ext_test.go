package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
	"obor/internal/settings"
	"obor/internal/testkit"
)

// The delayed owner notes (settings' wait_delay), one flow each: a lead at a dialog, two agents waiting, a worker's
// dialog needs-you, obor idle --owner, a restart on either side of the due time, and a delay of 0 in serve's first
// second. Each rig runs a tick of an hour and nothing else kicks the loop: the wake timer runs the pass at a due time.

// noteDelay is the flows' wait_delay.
const noteDelay = 10 * time.Second

// delayRig is newLoopRig with the lead pj-lead running identified in w1:p5, the settings' wait_delay set to delay and
// lead_asks on (off by default), and a tick of an hour; not started.
func delayRig(t *testing.T, delay time.Duration, opts ...rigOpt) *loopRig {
	t.Helper()
	r := newLoopRig(t, opts...)
	leadRunningPane(r)
	r.tick = time.Hour // no tick runs: the wake timer is what wakes the loop at a due time
	secs := int(delay / time.Second)
	r.settings = func() (settings.Settings, []string, error) {
		return settings.Settings{Notifications: settings.Notifications{WaitDelay: &secs,
			Kinds: map[osnotify.Kind]bool{osnotify.KindLeadAsks: true}}}, nil, nil
	}
	return r
}

// waitFacts is how many agent.waiting (step StepAgentWaiting) or agent.waiting.ended facts agent has in the log: the
// rule pass records them from the observation, so each is a pass that saw the agent's wait begin or end.
func (r *loopRig) waitFacts(agent, step string) int {
	n := 0
	for _, rec := range r.records() {
		var d event.Waiting
		if rec.Task == event.MsgTask && rec.Step == step && json.Unmarshal(rec.Data, &d) == nil && d.Agent == agent {
			n++
		}
	}
	return n
}

// kickPass refreshes the terminal and waits for a pass on the new stream: a pass after the time a test moved the
// clock to, where no timer is armed.
func (r *loopRig) kickPass() {
	r.t.Helper()
	n := app.StreamPasses(r.app)
	r.push()
	r.waitFor("a pass after the refresh", func() bool { return app.StreamPasses(r.app) > n })
}

// noNotes fails t when any note was shown.
func noNotes(t *testing.T, r *loopRig, why string) {
	t.Helper()
	if got := r.notifications(); len(got) != 0 {
		t.Errorf("notifications %+v, want none (%s)", got, why)
	}
}

// The owner's 12-13 case: the lead at a dialog answered within the delay sends nothing; still at it when the delay
// has passed sends one note, at the delay and not a second before.
func TestDelayedLeadDialogNote(t *testing.T) {
	t.Parallel()
	t.Run("answered within the delay: no note", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			r.start()
			r.statusEvent("w1:p5", "blocked", "")
			r.waitFor("the lead's wait seen", func() bool { return r.waitFacts("pj-lead", event.StepAgentWaiting) == 1 })
			r.clock.Add(noteDelay / 2)
			r.statusEvent("w1:p5", "idle", "")
			r.waitFor("the lead's wait ended", func() bool { return r.waitFacts("pj-lead", event.StepAgentWaitingEnded) == 1 })
			r.clock.Add(noteDelay)
			r.kickPass()
			noNotes(t, r, "the dialog was answered within the delay")
		})
	})
	t.Run("still waiting at the delay: one note, exactly then", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			r.start()
			r.statusEvent("w1:p5", "blocked", "")
			r.waitFor("the lead's wait seen", func() bool { return r.waitFacts("pj-lead", event.StepAgentWaiting) == 1 })
			r.clock.Add(noteDelay - time.Second)
			r.passes() // the wake timer's: no tick runs
			noNotes(t, r, "a second before the delay")
			r.clock.Add(time.Second)
			r.waitFor("the note at the delay", func() bool { return len(r.notifications()) == 1 })
			if got := r.notifications()[0]; got.Title != "obor: proj: pj-lead waits on you" {
				t.Errorf("note %+v, want the lead's wait", got)
			}
		})
	})
}

// Two agents waiting: the second's note waits for its own delay, counted from its own wait, not the first's note.
func TestDelayedDialogNoteTwoAgents(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := delayRig(t, noteDelay, withConfig(testkit.Set("agents.roles.researcher", "sonnet")))
		r.addPane(port.Pane{ID: "w1:p7", Label: "pj-researcher", Agent: "claude", Status: "idle", Cwd: r.p.Root})
		r.start()
		r.statusEvent("w1:p5", "blocked", "")
		r.waitFor("the lead's wait seen", func() bool { return r.waitFacts("pj-lead", event.StepAgentWaiting) == 1 })
		r.clock.Add(noteDelay / 2)
		r.statusEvent("w1:p7", "blocked", "")
		r.waitFor("the researcher's wait seen", func() bool {
			return r.waitFacts("pj-researcher", event.StepAgentWaiting) == 1
		})
		r.clock.Add(noteDelay / 2) // the lead's due time
		r.waitFor("the lead's note", func() bool { return len(r.notifications()) == 1 })
		if got := r.notifications()[0]; got.Title != "obor: proj: pj-lead waits on you" {
			t.Fatalf("note %+v, want the lead's first", got)
		}
		r.passes() // the wake timer's, armed for the researcher's due time
		if got := r.notifications(); len(got) != 1 {
			t.Errorf("notifications %+v before the researcher's own delay, want the lead's alone", got)
		}
		r.clock.Add(noteDelay / 2) // the researcher's due time
		r.waitFor("the researcher's note", func() bool { return len(r.notifications()) == 2 })
		if got := r.notifications()[1]; got.Title != "obor: proj: pj-researcher waits on you" {
			t.Errorf("note %+v, want the researcher's", got)
		}
	})
}

// A worker's dialog needs-you while the owner looks at its pane: its line to the lead goes at once; its note waits for
// the delay and goes only while the worker's pane is still at the dialog (a pane gone ready keeps the fact in force,
// not the note).
func TestDelayedWorkerDialogNeedsYou(t *testing.T) {
	t.Parallel()
	blocked := func(t *testing.T, r *loopRig) {
		t.Helper()
		ownerLooks(r)
		r.start()
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the needs-you line, at once", func() bool { return len(r.needsLineFacts()) == 1 })
	}
	t.Run("the pane goes ready before the delay: no note", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			blocked(t, r)
			r.clock.Add(noteDelay / 2)
			r.statusEvent("w1:p1", "idle", "")
			r.waitFor("the worker's wait ended", func() bool {
				return r.waitFacts("pj-l-01", event.StepAgentWaitingEnded) == 1
			})
			r.clock.Add(noteDelay)
			r.kickPass()
			noNotes(t, r, "the pane left the dialog before the delay")
		})
	})
	t.Run("still at the dialog at the delay: one note then", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			blocked(t, r)
			r.clock.Add(noteDelay - time.Second)
			r.passes() // the wake timer's: no tick runs
			noNotes(t, r, "a second before the delay")
			r.clock.Add(time.Second)
			r.waitFor("the note at the delay", func() bool { return len(r.notifications()) == 1 })
			if got := r.notifications()[0]; got.Title != "obor: proj needs you" {
				t.Errorf("note %+v, want the needs-you's", got)
			}
		})
	})
}

// ownerLooks makes the loop's Looking answer true for every pane: the owner looks at it.
func ownerLooks(r *loopRig) {
	r.looking = func(context.Context, string) bool { return true }
}

// A web seen report for the worker counts as the owner looking with no terminal or Mac read (Looking nil): a seen
// 10 s old when the floor comes keeps its dialog note on the settings' delay, not the floor.
func TestWorkerDialogNoteSeenFromWeb(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		const floor = 5 * time.Second
		r := delayRig(t, noteDelay) // no Looking: only obor web's seen report
		r.start()
		reply, err := r.ask(&wire.SeenReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-l-01", CallID: "seen-1"}})
		if err != nil || reply != "SEEN pj-l-01" {
			t.Fatalf("seen = %q, %v; want SEEN pj-l-01", reply, err)
		}
		r.clock.Add(5 * time.Second)
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the needs-you line, at once", func() bool { return len(r.needsLineFacts()) == 1 })
		r.clock.Add(floor - time.Second) // the seen report is 9 s old here
		r.passes()
		noNotes(t, r, "a second before the floor")
		r.clock.Add(time.Second) // the floor: the report is 10 s old, fresh, so the note waits the delay
		r.passes()
		noNotes(t, r, "at the floor, with the worker seen 10 s ago")
		r.clock.Add(noteDelay - floor - time.Second)
		r.passes()
		noNotes(t, r, "a second before the delay")
		r.clock.Add(time.Second)
		r.waitFor("the note at the delay", func() bool { return len(r.notifications()) == 1 })
		if got := r.notifications()[0]; got.Title != "obor: proj needs you" {
			t.Errorf("note %+v, want the worker's needs-you", got)
		}
	})
}

// A web seen report keeps a worker's dialog note back at the floor, and the rule wakes at the report's expiry with no
// watchdog tick in between: stale seen (the boundary instant itself is still fresh) and no terminal focus, the note
// goes then; seen refreshed every 10 s keeps the note back until the settings' backstop.
func TestWorkerDialogNoteSeenExpiryWake(t *testing.T) {
	t.Parallel()
	const delay = 60 * time.Second
	sendSeen := func(t *testing.T, r *loopRig) {
		t.Helper()
		if reply, err := r.ask(&wire.SeenReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-l-01", CallID: "seen"}}); err != nil || reply != "SEEN pj-l-01" {
			t.Fatalf("seen = %q, %v; want SEEN pj-l-01", reply, err)
		}
	}
	blocked := func(t *testing.T, r *loopRig) {
		t.Helper()
		r.tick = 30 * time.Second // the probe's rig: no tick before the expiry
		r.start()
		sendSeen(t, r)
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the needs-you line, at once", func() bool { return len(r.needsLineFacts()) == 1 })
	}
	t.Run("no further seen: the note goes at the report's expiry", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, delay)
			blocked(t, r)
			r.clock.Add(5 * time.Second)
			r.passes()
			noNotes(t, r, "at the floor, with the worker seen 5 s ago")
			r.clock.Add(10 * time.Second) // the report is exactly seenFreshFor old: still fresh (the inclusive boundary)
			r.passes()
			noNotes(t, r, "at the report's freshness boundary")
			r.clock.Add(time.Second) // past the boundary
			r.waitFor("the note at the report's expiry", func() bool { return len(r.notifications()) == 1 })
			if got := r.notifications()[0]; got.Title != "obor: proj needs you" {
				t.Errorf("note %+v, want the worker's needs-you", got)
			}
		})
	})
	t.Run("seen refreshed every 10 s: no note until the backstop", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, delay)
			blocked(t, r)
			r.clock.Add(5 * time.Second)
			r.passes()
			noNotes(t, r, "at the floor, with the worker seen 5 s ago")
			for at := 10 * time.Second; at <= 50*time.Second; at += 10 * time.Second {
				r.clock.Add(5 * time.Second)
				sendSeen(t, r)
				r.clock.Add(5 * time.Second)
				r.passes()
				noNotes(t, r, fmt.Sprintf("at %s, with the report refreshed at %s", at+5*time.Second, at))
			}
			r.clock.Add(4 * time.Second)
			r.passes()
			noNotes(t, r, "a second before the backstop")
			r.clock.Add(time.Second)
			r.waitFor("the note at the backstop", func() bool { return len(r.notifications()) == 1 })
			if got := r.notifications()[0]; got.Title != "obor: proj needs you" {
				t.Errorf("note %+v, want the worker's needs-you", got)
			}
		})
	})
}

// A worker's dialog needs-you while nobody looks at its pane: its note goes 5 s after the dialog began, not a second
// before and not at the settings' delay. Looking is asked about the dialog's pane once the 5 s are up; no Looking, a
// false answer and an answer past the read's 500 ms bound are each nobody looking.
func TestWorkerDialogNoteNobodyLooking(t *testing.T) {
	t.Parallel()
	const floor = 5 * time.Second
	for _, c := range []struct {
		name    string
		looking func(ctx context.Context, pane string) bool // nil: none
	}{
		{name: "no Looking"},
		{name: "Looking false", looking: func(context.Context, string) bool { return false }},
		{name: "Looking past its bound", looking: func(ctx context.Context, _ string) bool {
			<-ctx.Done() // answers only once the bound is over: its true counts as no answer
			return true
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := delayRig(t, noteDelay)
				var mu sync.Mutex
				var asked []string
				if c.looking != nil {
					r.looking = func(ctx context.Context, pane string) bool {
						mu.Lock()
						asked = append(asked, pane)
						mu.Unlock()
						return c.looking(ctx, pane)
					}
				}
				r.start()
				r.statusEvent("w1:p1", "blocked", "")
				r.waitFor("the needs-you line, at once", func() bool { return len(r.needsLineFacts()) == 1 })
				r.clock.Add(floor - time.Second)
				r.passes() // the wake timer's: no tick runs
				noNotes(t, r, "a second before the floor")
				mu.Lock()
				early := len(asked)
				mu.Unlock()
				if early != 0 {
					t.Errorf("Looking asked %d times before the floor, want none", early)
				}
				r.clock.Add(time.Second)
				r.waitFor("the note at the floor", func() bool { return len(r.notifications()) == 1 })
				if got := r.notifications()[0]; got.Title != "obor: proj needs you" || got.Body != "T-1 in L-01: blocked" {
					t.Errorf("note %+v, want the worker's needs-you", got)
				}
				mu.Lock()
				defer mu.Unlock()
				if c.looking != nil && (len(asked) == 0 || asked[0] != "w1:p1") {
					t.Errorf("Looking asked about %q, want the dialog's pane w1:p1", asked)
				}
			})
		})
	}
}

// A worker blocked again after a restart that found its pane ready: the pane's ready observation is tracked in the
// new serve, so the new dialog is a live wait counted from its own blocked observation (due at that plus the delay),
// not from the old fact's time (whose due time fell before the restart and would consume the new wait unshown). The
// owner looks at the pane throughout.
func TestDelayedWorkerDialogNeedsYouAfterRestart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := delayRig(t, noteDelay)
		ownerLooks(r)
		r.start()
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the needs-you line, at once", func() bool { return len(r.needsLineFacts()) == 1 })
		r.clock.Add(noteDelay / 2)
		r.statusEvent("w1:p1", "idle", "")
		r.waitFor("the worker's wait ended", func() bool {
			return r.waitFacts("pj-l-01", event.StepAgentWaitingEnded) == 1
		})
		r.clock.Add(noteDelay) // past the first wait's due time, its pane ready
		r.stop()
		r.start()
		r.kickPass() // a pass in the new serve while the pane is ready
		noNotes(t, r, "the first dialog left before its delay and serve restarted after its due time")
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the worker's second wait seen", func() bool {
			return r.waitFacts("pj-l-01", event.StepAgentWaiting) == 2
		})
		r.clock.Add(noteDelay - time.Second)
		r.kickPass()
		noNotes(t, r, "a second before the second dialog's delay")
		r.clock.Add(time.Second)
		r.waitFor("the note for the second dialog", func() bool { return len(r.notifications()) == 1 })
		if got := r.notifications()[0]; got.Title != "obor: proj needs you" {
			t.Errorf("note %+v, want the needs-you's", got)
		}
	})
}

// A worker's dialog needs-you whose first line is delayed past its pane's ready period: the first serve does not
// merge (no integrator role configured), so no line goes out while the pane is blocked, then ready; an older
// needs-you of the same task (stalled, written before the start) heads the queue in the restarted serve, so its
// first pass tracks the ready pane before the worker's line is recorded. Blocked again after that, the dialog is
// a live wait counted from its own blocked observation, not from the (replayed) fact's time. (The older fact's
// line toasts at once: the blocked dialog's notes are counted by their body.) The owner looks at the pane throughout.
func TestDelayedWorkerDialogNeedsYouLineDelayed(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := delayRig(t, noteDelay)
		ownerLooks(r)
		blockedNotes := func() []notification {
			var out []notification
			for _, n := range r.notifications() {
				if strings.Contains(n.Body, ": blocked") {
					out = append(out, n)
				}
			}
			return out
		}
		r.p.Config(testkit.Set("merge.check", "echo 1 pass")) // no integrator role: this serve does not merge
		if err := app.WriteLog(r.p.Root, r.clock.Now(), event.Record{Task: "T-1", Attempt: 1,
			Step: event.StepNeedsYou, Kind: event.KindFact,
			Data: raw(event.FactData{Lane: "L-01", Reason: "stalled", Pane: "w1:p1"})}); err != nil {
			t.Fatal(err)
		}
		r.start()
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the worker's blocked needs-you fact", func() bool {
			n := 0
			for _, rec := range r.records() {
				if rec.Task == "T-1" && rec.Step == event.StepNeedsYou {
					n++
				}
			}
			return n == 2 // the stalled fact written before the start, and the blocked fact judged now
		})
		if n := len(r.needsLineFacts()); n != 0 {
			t.Fatalf("precondition: %d needs lines recorded in the non-merging serve, want none (the first line is delayed)", n)
		}
		r.clock.Add(3 * time.Second)
		r.statusEvent("w1:p1", "idle", "")
		r.waitFor("the worker's wait ended", func() bool {
			return r.waitFacts("pj-l-01", event.StepAgentWaitingEnded) == 1
		})
		r.clock.Add(noteDelay + 2*time.Second) // past the fact's due time, its pane ready
		r.stop()
		r.p.Config(testkit.Set("agents.roles.integrator", ""), testkit.Set("merge.check", "echo 1 pass"))
		r.start()
		r.waitFor("both needs lines recorded", func() bool { return len(r.needsLineFacts()) == 2 })
		if got := blockedNotes(); len(got) != 0 {
			t.Errorf("blocked-dialog notes %+v while the pane is ready in the restarted serve, want none", got)
		}
		r.clock.Add(time.Second)
		r.statusEvent("w1:p1", "blocked", "")
		r.waitFor("the worker's second wait seen", func() bool {
			return r.waitFacts("pj-l-01", event.StepAgentWaiting) == 2
		})
		r.clock.Add(noteDelay - time.Second)
		r.kickPass()
		if got := blockedNotes(); len(got) != 0 {
			t.Errorf("blocked-dialog notes %+v a second before the second dialog's delay, want none", got)
		}
		r.clock.Add(time.Second)
		r.waitFor("the note for the second dialog", func() bool { return len(blockedNotes()) == 1 })
		if got := blockedNotes()[0]; got.Title != "obor: proj needs you" {
			t.Errorf("note %+v, want the needs-you's", got)
		}
	})
}

// obor idle --owner: the reply sends no note; the owner's typed prompt within the delay cancels it, and a wait still
// in force at the delay sends one then.
func TestDelayedOwnerWaitNote(t *testing.T) {
	t.Parallel()
	t.Run("answered by a typed prompt within the delay: no note", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			r.start()
			r.ownerWaitCall("o1", ownerWhy)
			noNotes(t, r, "the reply sends none")
			r.clock.Add(noteDelay / 2)
			if reply, err := r.line("t1", &wire.OwnerTypedReq{}); err != nil || reply != "ENDED wait on owner: "+ownerWhy {
				t.Fatalf("owner_typed: %q, %v", reply, err)
			}
			r.clock.Add(noteDelay)
			r.kickPass()
			noNotes(t, r, "the owner's prompt ended the wait within the delay")
		})
	})
	t.Run("unanswered: one note at the delay", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			r.start()
			r.ownerWaitCall("o1", ownerWhy)
			r.clock.Add(noteDelay - time.Second)
			r.passes() // the wake timer's: no tick runs
			noNotes(t, r, "a second before the delay")
			r.clock.Add(time.Second)
			r.waitFor("the note at the delay", func() bool { return len(r.notifications()) == 1 })
			if got := r.notifications()[0]; got != (notification{"obor: proj waits on you", ownerWhy}) {
				t.Errorf("note %+v, want the owner-wait's", got)
			}
		})
	})
}

// A restart on either side of an owner-wait's due time: before it, the replayed wait's note goes at its due time;
// after it (the note shown by the serve before), the replayed wait is stale and shows no second note.
func TestDelayedNoteRestart(t *testing.T) {
	t.Parallel()
	t.Run("restarted before the due time: the note goes at it", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			r.start()
			r.ownerWaitCall("o1", ownerWhy)
			r.clock.Add(noteDelay / 2)
			r.stop()
			r.start()
			noNotes(t, r, "before the due time")
			r.clock.Add(noteDelay / 2)
			r.waitFor("the replayed wait's note at its due time", func() bool { return len(r.notifications()) == 1 })
		})
	})
	t.Run("restarted after the due time: no second note", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := delayRig(t, noteDelay)
			r.start()
			r.ownerWaitCall("o1", ownerWhy)
			r.clock.Add(noteDelay)
			r.waitFor("the note at the due time", func() bool { return len(r.notifications()) == 1 })
			r.clock.Add(noteDelay / 2)
			r.stop()
			r.start()
			r.kickPass()
			if got := r.notifications(); len(got) != 1 {
				t.Errorf("notifications %+v after the restart, want the one shown before it", got)
			}
		})
	})
}

// A delay of 0 in serve's first second: the wait's record carries a whole-second time before serve's sub-second
// start, and its note still goes (a live append, not a replayed one).
func TestDelayZeroFirstSecond(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := delayRig(t, 0)
		r.clock.Add(400 * time.Millisecond) // serve starts inside a second
		r.start()
		r.ownerWaitCall("o1", ownerWhy)
		r.waitFor("the note", func() bool { return len(r.notifications()) == 1 })
	})
}
