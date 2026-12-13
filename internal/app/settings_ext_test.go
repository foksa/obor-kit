package app_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// The idle ping through the settings: a kind turned off, and a project muted, each send no note,
// the ping's line still goes, and the suppressed note is no rule failure (no rule needs-you from it).
func TestSettingsSuppressIdlePing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		loader func(r *loopRig) func() (settings.Settings, []string, error)
		reason string
	}{
		{name: "the idle kind off",
			loader: func(r *loopRig) func() (settings.Settings, []string, error) {
				return func() (settings.Settings, []string, error) {
					return settings.Settings{Notifications: settings.Notifications{
						Kinds: map[osnotify.Kind]bool{osnotify.KindIdle: false}}}, nil, nil
				}
			}, reason: "off in settings"},
		{name: "the project muted",
			loader: func(r *loopRig) func() (settings.Settings, []string, error) {
				name, ok := project.NameAt(r.p.Root)
				if !ok {
					r.t.Fatal("precondition: the rig's project has no registry name")
				}
				return func() (settings.Settings, []string, error) {
					// Idle is set on: unset it is off by default, and the kind check would mask the mute.
					return settings.Settings{Notifications: settings.Notifications{
						Kinds:    map[osnotify.Kind]bool{osnotify.KindIdle: true},
						Projects: map[string]settings.Project{name: {Mute: "on"}}}}, nil, nil
				}
			}, reason: "muted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				// The loader is built on a rig that has not started: settingsRig starts its own, so build
				// the rows' rig here to give the loader its project name first.
				r := newLoopRig(t)
				leadRunningPane(r)
				r.settings = c.loader(r)
				r.start()
				r.mergedTask()
				r.settleIdle()
				line := idleLineFor(r, "T-1")
				r.waitFor("the idle line", func() bool { return r.inbox.count("pj-lead", line) == 1 })
				if n := len(r.notifications()); n != 0 {
					t.Fatalf("precondition: %d notifications before the ping, want none", n)
				}
				r.later(31 * time.Minute) // past idlePingAfter: the ping falls due
				r.waitFor("the ping's line", func() bool { return len(r.idlePosts()) == 2 })
				r.passes()
				if n := len(r.notifications()); n != 0 {
					t.Errorf("%d notifications shown, want none (%s)", n, c.reason)
				}
				if out := r.out.String(); !strings.Contains(out, "not shown: "+c.reason) {
					t.Errorf("serve log lacks the %q reason:\n%s", c.reason, out)
				}
				for _, f := range r.app.Status().Project.Facts {
					if f.Step == event.StepNeedsYou && strings.Contains(f.Fact().Reason, "rule idle.ping failed") {
						t.Errorf("the suppressed note failed its rule: %+v", f.Fact())
					}
				}
			})
		})
	}
}

// A load error after a good read keeps the good read: with the project muted by the good read, the
// loader failing still suppresses the next note (a dialog note, on by default, so the defaults
// alone would show it), and the error is logged once.
func TestSettingsLoadErrorKeepsLastGood(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		var fail atomic.Bool
		r := newLoopRig(t)
		leadRunningPane(r)
		name, ok := project.NameAt(r.p.Root)
		if !ok {
			t.Fatal("precondition: the rig's project has no registry name")
		}
		// Idle is set on: unset it is off by default, and the kind check would mask the mute. No wait delay: the
		// dialog note below is due at once, so only the mute keeps it from showing.
		noDelay := 0
		good := settings.Settings{Notifications: settings.Notifications{
			Kinds:     map[osnotify.Kind]bool{osnotify.KindIdle: true},
			WaitDelay: &noDelay,
			Projects:  map[string]settings.Project{name: {Mute: "on"}}}}
		r.settings = func() (settings.Settings, []string, error) {
			if fail.Load() {
				return settings.Settings{}, nil, errors.New("settings boom")
			}
			return good, nil, nil
		}
		r.start()
		r.mergedTask()
		r.settleIdle()
		line := idleLineFor(r, "T-1")
		r.waitFor("the idle line", func() bool { return r.inbox.count("pj-lead", line) == 1 })
		r.later(31 * time.Minute)
		r.waitFor("the ping's line", func() bool { return len(r.idlePosts()) == 2 })
		if n := len(r.notifications()); n != 0 {
			t.Fatalf("precondition: %d notifications under the good read's mute, want none", n)
		}
		fail.Store(true)
		// A fresh dialog note (the lead at a dialog): the last good read's mute drops it still, where
		// the defaults alone would show it.
		r.setPane("w1:p5", func(p *port.Pane) { p.Status = "blocked" })
		r.push()
		r.waitFor("the load error logged", func() bool { return strings.Contains(r.out.String(), "settings boom") })
		r.passes()
		if n := len(r.notifications()); n != 0 {
			t.Errorf("%d notifications after the load error, want none (the last good read stands)", n)
		}
		if n := strings.Count(r.out.String(), "settings boom"); n != 1 {
			t.Errorf("the load error logged %d times, want once:\n%s", n, r.out.String())
		}
	})
}

// A needs-you with the lead agent identified sends no note (the lead handles it by default), its
// line still goes; the loader here is the zero settings: the defaults alone do it.
func TestSettingsLeadHandlesNeeds(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r, reason := limitStopWith(t, "rate_limit", resetIn(time.Hour), func(r *loopRig) {
			leadRunningPane(r)
			r.settings = func() (settings.Settings, []string, error) {
				return settings.Settings{}, nil, nil
			}
		})
		leadLine := func() int {
			n := 0
			for _, p := range r.inbox.posted() {
				if strings.HasPrefix(p, "pj-lead: [obor] needs-you T-1") && strings.Contains(p, reason) {
					n++
				}
			}
			return n
		}
		r.waitFor("the needs-you line", func() bool { return leadLine() == 1 })
		r.passes()
		for _, note := range r.notifications() {
			if note.Title == "obor: proj needs you" {
				t.Errorf("a needs-you note shown while the lead runs: %+v", note)
			}
		}
		if out := r.out.String(); !strings.Contains(out, "not shown: the lead handles it") {
			t.Errorf("serve log lacks the lead-handles reason:\n%s", out)
		}
	})
}
