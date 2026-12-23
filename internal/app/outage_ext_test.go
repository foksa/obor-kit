package app_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
	"obor/internal/testkit"
)

// deskNotes is the desktop path of the outage's note: what serve posted through it.
type deskNotes struct {
	mu    sync.Mutex
	notes []osnotify.Note
}

func (d *deskNotes) all() []osnotify.Note {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.notes)
}

// outage is herdr's outage recorded under the state home of env, the projects waiting served on it, its note posted to d.
func (d *deskNotes) outage(env project.Env, waiting ...string) *app.TerminalOutage {
	return &app.TerminalOutage{Terminal: "herdr", Env: env, Waiting: func() []string { return slices.Clone(waiting) },
		Notify: func(_ context.Context, n osnotify.Note) (string, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.notes = append(d.notes, n)
			return "app", nil
		}}
}

// outageRig is a loop rig, not started, whose outage note goes to the returned desktop.
func outageRig(t *testing.T, opts ...rigOpt) (*loopRig, *deskNotes) {
	r, d := newLoopRig(t, opts...), &deskNotes{}
	r.outage = d.outage(r.p.Env())
	return r, d
}

// waitGone waits until serve's status names the outage, and returns it.
func (r *loopRig) waitGone() *wire.OutageStatus {
	r.t.Helper()
	r.waitFor("the outage in the status", func() bool { return r.app.Status().Outage != nil })
	return r.app.Status().Outage
}

// gonePasses waits for ticks with no terminal that began after the call, each one's merge-loop pass done.
func (r *loopRig) gonePasses() {
	r.t.Helper()
	_, n := app.Counts(r.app)
	r.waitFor("three passes with no terminal", func() bool { _, now := app.Counts(r.app); return now >= n+3 })
	if r.app.Status().Connected {
		r.t.Fatal("precondition: the passes had no terminal")
	}
}

// laterGone moves the clock on by d while the terminal is gone.
func (r *loopRig) laterGone(d time.Duration) {
	r.t.Helper()
	r.clock.Add(d)
	r.gonePasses()
}

func (r *loopRig) waitBack() {
	r.t.Helper()
	r.terminalBack(r.t)
	r.waitFor("connected again", func() bool { return r.app.Status().Connected })
}

func wantNotes(t *testing.T, d *deskNotes, n int, when string) {
	t.Helper()
	if got := d.all(); len(got) != n {
		t.Fatalf("%s: notes %+v, want %d", when, got, n)
	}
}

const herdrKey = "terminal/herdr"

// A terminal gone for under 5 minutes tells nobody; at 5 minutes the owner gets one note, through the desktop path and
// not the terminal; its return withdraws it; gone again, a new note goes.
func TestOutageNoteOncePerOutage(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, d := outageRig(t)
		r.start()
		if o := r.app.Status().Outage; o != nil {
			t.Fatalf("precondition: connected, yet an outage %+v", o)
		}
		toasts := len(r.notifications())
		began := r.clock.Now()
		r.terminalGone()
		if o := r.waitGone(); !o.Down || o.Terminal != "herdr" || o.Since != began.Unix() {
			t.Errorf("outage %+v, want herdr not running since %d", o, began.Unix())
		}
		r.laterGone(5*time.Minute - time.Second)
		wantNotes(t, d, 0, "gone 4m59s")
		r.laterGone(time.Second)
		wantNotes(t, d, 1, "gone 5m")
		n := d.all()[0]
		if n.Key != herdrKey || n.Kind != osnotify.KindTerminalGone || n.Body != "herdr isn't running: proj is waiting for it" {
			t.Errorf("note %+v", n)
		}
		r.laterGone(21 * time.Hour)
		wantNotes(t, d, 1, "gone 21h")
		if got := len(r.notifications()); got != toasts {
			t.Errorf("%d notes asked of the missing terminal", got-toasts)
		}
		if w := r.withdrawals(); len(w) != 0 {
			t.Fatalf("withdrawn while gone: %q", w)
		}

		r.waitBack()
		r.waitFor("the note withdrawn", func() bool { return slices.Equal(r.withdrawals(), []string{herdrKey}) })
		if o := r.app.Status().Outage; o != nil {
			t.Errorf("outage after the return: %+v", o)
		}

		r.terminalGone()
		r.waitGone()
		r.laterGone(5 * time.Minute)
		wantNotes(t, d, 2, "gone again for 5m")
	})
}

// A terminal serve could not start: one log line per reason however often it fails, and the note names the last one.
func TestOutageNamesTheFailedStart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, d := outageRig(t)
		r.start()
		r.terminalGone()
		r.waitGone()
		r.gonePasses()
		const line = "terminal: obor could not start it: "
		if out := r.out.String(); strings.Contains(out, line) {
			t.Fatalf("precondition: no start has failed:\n%s", out)
		}
		for _, why := range []string{"no herdr", "no room"} {
			r.terminalUnstarted(why)
			r.waitFor("the line of "+why, func() bool { return strings.Contains(r.out.String(), line+why) })
			r.gonePasses()
			if n := strings.Count(r.out.String(), line+why); n != 1 {
				t.Errorf("%d lines of %q, want 1:\n%s", n, why, r.out)
			}
		}
		r.laterGone(5 * time.Minute)
		wantNotes(t, d, 1, "gone 5m")
		want := "herdr isn't running: proj is waiting for it. obor could not start it: no room"
		if got := d.all()[0].Body; got != want {
			t.Errorf("note %q, want %q", got, want)
		}
	})
}

// A short outage that nobody was told of withdraws nothing.
func TestOutageShortWithdrawsNothing(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, d := outageRig(t)
		r.start()
		r.terminalGone()
		r.waitGone()
		r.laterGone(time.Minute)
		r.waitBack()
		r.passes()
		if w := r.withdrawals(); len(w) != 0 || len(d.all()) != 0 {
			t.Errorf("withdrawn %q, notes %+v; want none", w, d.all())
		}
	})
}

// The terminal down from serve's start counts too. A serve restarted during the outage names its first start, sends no
// second note, and withdraws the one its predecessor sent.
func TestOutageNoteAcrossRestart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, d := outageRig(t)
		r.terminalGone()
		began := r.clock.Now()
		r.launch()
		r.waitGone()
		r.laterGone(5 * time.Minute)
		wantNotes(t, d, 1, "down from the start for 5m")
		r.stop()

		r.clock.Add(time.Hour)
		r.launch()
		r.waitFor("the outage's first start in the status", func() bool {
			o := r.app.Status().Outage
			return o != nil && o.Since == began.Unix()
		})
		r.laterGone(10 * time.Minute)
		wantNotes(t, d, 1, "restarted in the outage")
		r.waitBack()
		r.waitFor("the note withdrawn", func() bool { return slices.Equal(r.withdrawals(), []string{herdrKey}) })
	})
}

// A serve that starts hours into an outage nobody was told of (a Mac booting) waits its own 5 minutes.
func TestOutageNoteDelayCountsFromTheServe(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, d := outageRig(t)
		r.terminalGone()
		r.launch()
		r.waitGone()
		r.laterGone(time.Minute)
		r.stop()
		r.clock.Add(8 * time.Hour)
		r.launch()
		r.waitGone()
		r.laterGone(5*time.Minute - time.Second)
		wantNotes(t, d, 0, "8h into the outage, 4m59s into the serve")
		r.laterGone(time.Second)
		wantNotes(t, d, 1, "5m into the serve")
	})
}

// Two projects' serves on one terminal: the owner gets one note that names both, under one key; each serve's own words
// for it are the same (a machine record each: both post).
func TestOutageNoteTwoProjects(t *testing.T) {
	t.Parallel()
	for _, shared := range []bool{true, false} {
		name := "one machine"
		if !shared {
			name = "a record each"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				d := &deskNotes{}
				env := testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": filepath.Join(t.TempDir(), "state")})
				a, b := newLoopRig(t), newLoopRig(t, withConfig(testkit.Set("project.name", "axis")))
				a.outage = d.outage(env, "axis", "proj")
				if !shared {
					env = testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": filepath.Join(t.TempDir(), "state")})
				}
				b.outage = d.outage(env, "axis", "proj")
				for _, r := range []*loopRig{a, b} {
					r.terminalGone()
					r.launch()
					r.waitGone()
				}
				for _, r := range []*loopRig{a, b} {
					r.laterGone(6 * time.Minute)
				}
				want := 1
				if !shared {
					want = 2
				}
				wantNotes(t, d, want, "both gone 6m")
				for _, n := range d.all() {
					if n.Key != herdrKey || n.Body != "herdr isn't running: axis, proj are waiting for it" {
						t.Errorf("note %+v", n)
					}
				}
				a.waitBack()
				b.waitBack()
				for what, r := range map[string]*loopRig{"proj": a, "axis": b} {
					for _, key := range r.withdrawals() {
						if key != herdrKey {
							t.Errorf("%s withdrew %q", what, key)
						}
					}
				}
				a.waitFor("the note withdrawn", func() bool { return len(a.withdrawals())+len(b.withdrawals()) >= want })
			})
		})
	}
}

// Quiet hours hold the note until their end; a muted project is not named, and with every project muted none goes.
func TestOutageNoteFollowsTheSettings(t *testing.T) {
	t.Parallel()
	mute := map[string]settings.Project{"proj": {Mute: "on"}}
	for _, c := range []struct {
		name    string
		notes   settings.Notifications
		waiting []string
		at5m    string // the note's body 5 minutes into the outage ("": none)
		at2h    string // and 2 hours into it
	}{
		{name: "quiet hours", notes: settings.Notifications{Quiet: &settings.Quiet{From: "11:00", To: "13:00"}},
			at2h: "herdr isn't running: proj is waiting for it"},
		{name: "one project muted", notes: settings.Notifications{Projects: mute}, waiting: []string{"axis"},
			at5m: "herdr isn't running: axis is waiting for it", at2h: "herdr isn't running: axis is waiting for it"},
		{name: "every project muted", notes: settings.Notifications{Projects: mute}},
		{name: "the kind off", notes: settings.Notifications{Kinds: map[osnotify.Kind]bool{osnotify.KindTerminalGone: false}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r, d := outageRig(t) // its clock is at 12:00
				r.outage = d.outage(r.p.Env(), c.waiting...)
				r.settings = func() (settings.Settings, []string, error) {
					return settings.Settings{Notifications: c.notes}, nil, nil
				}
				r.terminalGone()
				r.launch()
				r.waitGone()
				for _, step := range []struct {
					after time.Duration
					want  string
				}{{5 * time.Minute, c.at5m}, {115 * time.Minute, c.at2h}} {
					r.laterGone(step.after)
					got := ""
					for _, n := range d.all() {
						got += n.Body
					}
					if got != step.want {
						t.Errorf("%s later: notes %q, want %q", step.after, got, step.want)
					}
				}
			})
		})
	}
}

// A terminal that answers and refuses serve is an outage in the status, but not one that "isn't running": no note.
func TestOutageRefusedIsNotNotRunning(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, d := outageRig(t)
		r.start()
		r.terminalDown("another protocol")
		if o := r.waitGone(); o.Down {
			t.Errorf("outage %+v, want a terminal that runs", o)
		}
		r.laterGone(time.Hour)
		wantNotes(t, d, 0, "refused for 1h")
	})
}

// With no terminal from serve's start the nightly runs at its time, and once: the terminal's return runs it no second
// time. Its RED is recorded at once, and the lead's line about it goes out once the terminal is back.
func TestNightlyRunsWithNoTerminal(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		f := &nightlyFake{outs: []app.NightlyOut{{SHA: "abc1234def", Verdict: "RED", Line: "NIGHTLY RED abc1234"}}}
		r := nightlyRig(t, f, "13:00")
		leadRunningPane(r)
		r.terminalGone()
		r.launch()
		r.gonePasses()
		if n := f.count(); n != 0 {
			t.Fatalf("precondition: no run before 13:00: %d", n)
		}
		r.laterGone(time.Hour)
		r.waitStep("0 result nightly.2026-11-10")
		r.waitStep("0 fact needs-you{full-check RED abc1234}")
		r.gonePasses()
		if r.app.Status().Connected {
			t.Fatal("precondition: the run ended with no terminal")
		}
		red := func() int {
			n := 0
			for _, p := range r.inbox.posted() {
				if strings.Contains(p, "full-check RED abc1234") {
					n++
				}
			}
			return n
		}
		if n := red(); n != 0 {
			t.Errorf("%d lines to the lead with no terminal", n)
		}

		r.waitBack()
		r.waitFor("the lead's line", func() bool { return red() == 1 })
		r.passes()
		if n, runs := r.countPrefix("0 intent nightly."), f.count(); n != 1 || runs != 1 {
			t.Errorf("intents %d, runs %d after the return; want 1 each: %q", n, runs, r.steps())
		}
	})
}

// A pass with no terminal runs the nightly and nothing that reads panes: serve asks the terminal for nothing but its
// subscription, and a task dispatched meanwhile is not prepared.
func TestPassWithNoTerminalReadsNoPane(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		f := &nightlyFake{outs: []app.NightlyOut{{SHA: "abc1234def", Verdict: "GREEN"}}}
		r := newLoopRig(t, dispatching())
		r.clock.t = time.Date(2026, 11, 10, 12, 0, 0, 0, time.Local)
		r.night = f.nightly("13:00")
		r.start()
		r.setSpec("s1", "# T-1 — Waits\n\nDifficulty: medium\n")
		r.terminalGone()
		r.waitFor("disconnected", func() bool { return !r.app.Status().Connected })
		r.gonePasses() // a pass that began connected drives what it finds: it ends before the dispatch
		r.dispatched(r.dispatch("d1", "L-01"))
		r.gonePasses()
		before := len(r.tt.Calls(""))
		r.laterGone(time.Hour)
		r.waitStep("0 result nightly.2026-11-10") // the passes ran
		r.gonePasses()
		calls := r.tt.Calls("")[before:]
		if len(calls) == 0 {
			t.Fatal("precondition: serve retried its subscription")
		}
		for _, c := range calls {
			if c.Op != testkit.OpSubscribe {
				t.Errorf("a pass with no terminal asked it: %s", c)
			}
		}
		if p, starts := r.disp.applied(); p != 0 || starts != 0 {
			t.Errorf("prepares %d, starts %d with no terminal", p, starts)
		}
		if n := r.countPrefix("0 intent " + event.StepNightly); n != 1 {
			t.Errorf("nightly intents %d, want 1", n)
		}
	})
}
