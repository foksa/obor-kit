package app_test

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/osnotify"
	"obor/internal/settings"
	"obor/internal/testkit"
)

// The quiet hours' morning summary (quiet.go), one row per case: a night with a needs-you still in
// force and one ended (with the lead running it is out, with no lead running it is in alone, and a
// dialog needs-you stays in with the lead running), a serve restarted in the period, one started
// after its end, an empty list, a schedule change mid-period, and a failed delivery attempted
// once. The rig's clock starts at
// noon on 2026-10-24 (UTC); the
// quiet period is 13:00-13:01 that day, a minute long so the wake timer armed for its end (a real
// timer duration on the bubble's clock) can fire inside a wait. The needs-you facts are seeded in
// the log before serve starts (the state a night writes), with the ended one's resumed fact before
// the end.

var quietSecs = 60

// quietRig is newLoopRig with a tick of an hour (no tick runs: the wake timer armed for the quiet
// end is what wakes the loop then), a minute's wait delay, and quiet hours 13:00-13:01; not
// started. With lead, the lead pj-lead also runs identified in w1:p5, so an ordinary needs-you is
// ineligible (the lead handles it by default) for its own toast and for the summary alike.
func quietRig(t *testing.T, lead bool) *loopRig {
	t.Helper()
	r := newLoopRig(t)
	if lead {
		leadRunningPane(r)
	}
	r.tick = time.Hour
	r.settings = func() (settings.Settings, []string, error) {
		return settings.Settings{Notifications: settings.Notifications{
			WaitDelay: &quietSecs,
			Kinds:     map[osnotify.Kind]bool{osnotify.KindLeadAsks: true},
			Quiet:     &settings.Quiet{From: "13:00", To: "13:01"}}}, nil, nil
	}
	return r
}

// quietAt is the rig clock's day (2026-10-24, UTC) at hh:mm:ss, for seeding records.
func quietAt(hh, mm, ss int) time.Time { return time.Date(2026, 10, 24, hh, mm, ss, 0, time.UTC) }

// seedQuietNeeds writes T-1's needs-you at 13:00:10 to the stopped rig's log, and when ended also
// T-2's at 13:00:20 with its resumed fact at 13:00:40 (ended before the period's end).
func seedQuietNeeds(t *testing.T, r *loopRig, ended bool) {
	t.Helper()
	write := func(at time.Time, task, step string, data event.FactData) {
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := app.WriteLog(r.p.Root, at, event.Record{Task: task, Attempt: 1, Step: step, Kind: event.KindFact, Data: raw}); err != nil {
			t.Fatal(err)
		}
	}
	write(quietAt(13, 0, 10), "T-1", event.StepNeedsYou, event.FactData{Lane: "L-01", Reason: "the gate is red"})
	if ended {
		write(quietAt(13, 0, 20), "T-2", event.StepNeedsYou, event.FactData{Lane: "L-02", Reason: "the other gate is red"})
		write(quietAt(13, 0, 40), "T-2", event.StepResumed, event.FactData{Machine: app.Machine})
	}
}

func TestQuietSummary(t *testing.T) {
	t.Parallel()
	t.Run("a night with one needs-you in force and one ended, the lead running: no summary (the lead handles it)", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, true)
			seedQuietNeeds(t, r, true)
			r.clock.Add(time.Hour + 45*time.Second) // 13:00:45, in the period
			r.start()
			if fact := r.needsYou(); fact.Task != "T-1" {
				t.Fatalf("precondition: needs-you in force %s, want T-1 alone (T-2 ended)", fact.Task)
			}
			r.kickPass() // a pass in the period: it remembers the 13:01 end and arms the wake timer
			noNotes(t, r, "in the quiet period")
			r.clock.Add(15 * time.Second) // 13:01:00, the period's end
			r.kickPass()
			noNotes(t, r, "the lead running handles the needs-you (lead_handles_needs by default), so it is not in the summary")
		})
	})
	t.Run("no lead running: the needs-you in force is in the summary, the ended one is not", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, false)
			seedQuietNeeds(t, r, true)
			r.clock.Add(time.Hour + 45*time.Second) // 13:00:45, in the period
			r.start()
			if fact := r.needsYou(); fact.Task != "T-1" {
				t.Fatalf("precondition: needs-you in force %s, want T-1 alone (T-2 ended)", fact.Task)
			}
			r.kickPass() // a pass in the period: it remembers the 13:01 end and arms the wake timer
			noNotes(t, r, "in the quiet period")
			r.clock.Add(15 * time.Second) // 13:01:00, the period's end
			r.waitFor("the morning summary", func() bool { return len(r.notifications()) == 1 })
			got := r.notifications()[0]
			want := notification{"obor: proj needs you", "T-1 (L-01): the gate is red"}
			if got != want {
				t.Errorf("note %+v, want %+v", got, want)
			}
			r.kickPass()
			if n := len(r.notifications()); n != 1 {
				t.Errorf("%d notifications after another pass, want the summary once", n)
			}
		})
	})
	t.Run("a dialog needs-you with the lead running stays in the summary", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, true)
			r.clock.Add(59*time.Minute + 30*time.Second) // 12:59:30, before the period
			r.start()
			r.statusEvent("w1:p1", "blocked", "")
			r.waitFor("the worker's blocked needs-you", func() bool { return len(blockedFacts(r)) == 1 })
			r.clock.Add(40 * time.Second) // 13:00:10, in the period
			r.kickPass()                  // a pass in the period: it remembers the 13:01 end and arms the wake timer
			noNotes(t, r, "in the quiet period")
			r.clock.Add(20 * time.Second) // 13:00:30, the dialog note's due time (the fact at 12:59:30 plus the minute's delay)
			r.kickPass()
			r.waitFor("the dialog note held by quiet hours", func() bool { return strings.Contains(r.out.String(), "not shown: quiet hours") })
			r.clock.Add(30 * time.Second) // 13:01:00, the period's end
			r.waitFor("the morning summary", func() bool { return len(r.notifications()) == 1 })
			got := r.notifications()[0]
			want := notification{"obor: proj needs you", "T-1 (L-01): blocked"}
			if got != want {
				t.Errorf("note %+v, want %+v", got, want)
			}
		})
	})
	t.Run("a serve restarted in the period still sends it", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, false)
			seedQuietNeeds(t, r, false)
			r.clock.Add(time.Hour + 45*time.Second) // 13:00:45, in the period
			r.start()
			r.kickPass() // a pass in the period: it remembers the 13:01 end
			r.stop()
			r.clock.Add(5 * time.Second) // 13:00:50, still in the period
			r.start()
			r.kickPass()
			noNotes(t, r, "before the period's end")
			r.clock.Add(10 * time.Second) // 13:01:00
			r.waitFor("the morning summary after the restart", func() bool { return len(r.notifications()) == 1 })
			if got := r.notifications()[0]; got.Body != "T-1 (L-01): the gate is red" {
				t.Errorf("note %+v, want the one naming T-1", got)
			}
		})
	})
	t.Run("a serve started after the end sends none", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, false)
			seedQuietNeeds(t, r, false)
			r.clock.Add(time.Hour + 2*time.Minute) // 13:02:00, after the end
			r.start()
			// The needs-you's own toast goes (no lead running, outside quiet hours); the
			// summary's note, with its short body's wording, does not.
			r.waitFor("the needs-you's own toast", func() bool { return len(r.notifications()) == 1 })
			r.kickPass()
			r.kickPass()
			for _, n := range r.notifications() {
				if n.Body == "T-1 (L-01): the gate is red" {
					t.Errorf("the morning summary note %+v shown, want none (serve started after the period's end)", n)
				}
			}
		})
	})
	t.Run("an empty list sends none", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, true)
			r.clock.Add(time.Hour + 45*time.Second) // 13:00:45, in the period
			r.start()
			r.kickPass()
			r.clock.Add(15 * time.Second) // 13:01:00
			r.kickPass()
			noNotes(t, r, "nothing was held")
		})
	})
	t.Run("a schedule change mid-period ends the old period with no summary", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, false)
			var disabled atomic.Bool
			r.settings = func() (settings.Settings, []string, error) {
				s := settings.Settings{Notifications: settings.Notifications{
					WaitDelay: &quietSecs,
					Kinds:     map[osnotify.Kind]bool{osnotify.KindLeadAsks: true}}}
				if !disabled.Load() {
					s.Notifications.Quiet = &settings.Quiet{From: "13:00", To: "13:01"}
				}
				return s, nil, nil
			}
			seedQuietNeeds(t, r, false)
			r.clock.Add(time.Hour + 45*time.Second) // 13:00:45, in the period
			r.start()
			r.kickPass() // remembers the 13:01 end
			disabled.Store(true)
			r.clock.Add(10 * time.Second) // 13:00:55, the period turned off
			r.kickPass()
			r.clock.Add(5 * time.Second) // 13:01:00, the old period's end
			r.kickPass()
			noNotes(t, r, "the old period ended by the schedule change")
		})
	})
	t.Run("a failed delivery is attempted exactly once", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := quietRig(t, false)
			seedQuietNeeds(t, r, false)
			r.clock.Add(time.Hour + 45*time.Second) // 13:00:45
			r.start()
			r.kickPass()
			r.tt.Before(func(c testkit.Call) error {
				if c.Op == testkit.OpNotify {
					return errors.New("notify boom")
				}
				return nil
			})
			r.clock.Add(15 * time.Second) // 13:01:00
			r.waitFor("the failed attempt", func() bool { return len(r.notifications()) == 1 })
			if out := r.out.String(); !strings.Contains(out, "failed: notify boom") {
				t.Errorf("serve log %q does not name the failed delivery", out)
			}
			r.kickPass()
			r.kickPass()
			if n := len(r.notifications()); n != 1 {
				t.Errorf("%d notify attempts after more passes, want exactly one", n)
			}
		})
	})
}
