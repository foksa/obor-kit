package plugins

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/osnotify"
)

// gitPlugin is a git plugin of the rig, its checkout written without git: r.differ and r.unread are what the check of it
// answers.
func (r *rig) gitPlugin(name string) Entry {
	r.t.Helper()
	e := Entry{Name: name, Source: "file:///repo", Commit: strings.Repeat("a", 40), Enabled: true}
	dir, err := CodeDir(r.env, name, e.Commit)
	if err != nil {
		r.t.Fatal(err)
	}
	write(r.t, filepath.Join(dir, ManifestFile),
		`{"api":1,"name":"`+name+`","version":"1.0.0","description":"A test plugin","run":{"command":["./run.sh"]}}`, 0o644)
	write(r.t, filepath.Join(dir, "run.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	return e
}

func (r *rig) is(differ int, unread error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.differ, r.unread = differ, unread
}

func (r *rig) wantNotes(when string, want ...string) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.told, want) {
		r.t.Errorf("%s: the owner got %q, want %q", when, r.told, want)
	}
}

// fail ends the plugin's runs until it is failing, and waits for its next run: five exits, and one more when the run
// before them had lasted.
func (r *rig) fail(name string) {
	r.t.Helper()
	for range failingAfter + 1 {
		if r.state(name).State == StateFailing {
			break
		}
		runs := r.started()
		runs[len(runs)-1].done <- Exit{Code: 1}
		synctest.Wait()
		pass(time.Until(r.state(name).NextStart))
	}
	if got := r.state(name); got.State != StateFailing || got.PID == 0 {
		r.t.Fatalf("precondition: %+v, want a failing plugin in its next run", got)
	}
}

const (
	failingNote = "note plugin/demo: obor: plugin demo is failing: exit 1, 4 restarts · tries again every 60 s. Its log: obor plugin logs demo"
	changedNote = "note plugin/demo: obor: plugin demo changed on disk: 2 files differ from aaaaaaa · not started. " +
		"To put its files back: obor plugin update demo"
	demoGone = "withdraw plugin/demo"
)

// A git plugin whose files are not its commit's does not start, with the state and its reason; one that cannot be
// checked does not start either. Once the check passes it starts by itself.
func TestSupervisorChecksTheCheckout(t *testing.T) {
	for _, c := range []struct {
		name          string
		differ        int
		unread        error
		none          bool // the supervisor has no check
		state, reason string
	}{
		{name: "changed files", differ: 2, state: StateChangedOnDisk, reason: "2 files differ from aaaaaaa · not started"},
		{name: "no commit to read", unread: errors.New("exit status 128"), state: StateChangedOnDisk,
			reason: "its commit aaaaaaa cannot be read · not started"},
		{name: "no git", unread: &exec.Error{Name: "git", Err: exec.ErrNotFound}, state: StateCannotStart,
			reason: "git is not on obor web's PATH"},
		{name: "no check", none: true, state: StateCannotStart,
			reason: "it did not start: obor cannot check its files · tries again every 60 s"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.is(c.differ, c.unread)
				r.list(r.gitPlugin("demo"))
				s := r.supervisor()
				if c.none {
					s.Checkout = nil
				}
				stop := r.run(s)
				defer stop()
				pass(2 * backoffMax)
				if got := r.state("demo"); got.State != c.state || got.Reason != c.reason || len(r.started()) != 0 {
					t.Fatalf("%+v with %d runs; want %s, %q and none", got, len(r.started()), c.state, c.reason)
				}
				if c.none {
					return
				}
				r.is(0, nil)
				pass(backoffMax)
				if got := r.state("demo"); got.State != StateRunning || len(r.started()) != 1 {
					t.Errorf("the files are the commit's again: %+v with %d runs; want one that runs", got, len(r.started()))
				}
				r.is(1, nil)
				r.started()[0].done <- Exit{}
				pass(2 * time.Second)
				if got := r.state("demo"); got.State != StateChangedOnDisk || len(r.started()) != 1 {
					t.Errorf("changed while it ran, then ended: %+v with %d runs; want no second one", got, len(r.started()))
				}
			})
		})
	}
}

// A state that needs the owner sends one note; the state staying, and obor web starting again, send none; its end
// withdraws the note, and the state coming back sends a new one.
func TestSupervisorNotesOnceAcrossRestart(t *testing.T) {
	t.Run("failing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.list(r.plugin("demo", nil))
			stop := r.run(r.supervisor())
			r.wantNotes("running")
			r.fail("demo")
			r.wantNotes("failing", failingNote)
			stop()

			stop = r.run(r.supervisor())
			defer stop()
			pass(stableAfter - time.Second)
			r.wantNotes("obor web started again, its run not stable yet", failingNote)
			r.fail("demo")
			r.wantNotes("still failing", failingNote)
			pass(stableAfter + pollEvery)
			r.wantNotes("a run that lasts", failingNote, demoGone)
			r.fail("demo")
			r.wantNotes("failing again", failingNote, demoGone, strings.Replace(failingNote, "4 restarts", "10 restarts", 1))
		})
	})
	t.Run("changed on disk", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.is(2, nil)
			r.list(r.gitPlugin("demo"))
			stop := r.run(r.supervisor())
			pass(2 * backoffMax)
			r.wantNotes("changed", changedNote)
			stop()
			stop = r.run(r.supervisor())
			defer stop()
			pass(2 * backoffMax)
			r.wantNotes("obor web started again", changedNote)
			r.is(0, nil)
			pass(backoffMax + pollEvery)
			r.wantNotes("the files are back", changedNote, demoGone)
		})
	})
}

// Switching a noted plugin off or removing it withdraws its note, also when obor web did not run meanwhile.
func TestSupervisorNoteEndsWithThePlugin(t *testing.T) {
	for _, c := range []struct {
		name          string
		removed, down bool
	}{{"switched off", false, false}, {"removed", true, false}, {"removed while obor web was down", true, true}} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.is(2, nil)
				e := r.gitPlugin("demo")
				r.list(e)
				stop := r.run(r.supervisor())
				defer func() { stop() }()
				pass(pollEvery)
				r.wantNotes("the precondition", changedNote)
				if c.down {
					stop()
				}
				if e.Enabled = false; c.removed {
					r.list()
				} else {
					r.list(e)
				}
				if c.down {
					stop = r.run(r.supervisor())
				}
				pass(2 * pollEvery)
				r.wantNotes(c.name, changedNote, demoGone)
				if st, err := LoadState(r.env); err != nil || len(st.Noted) != 0 {
					t.Errorf("state.json still names a note: %+v, %v", st, err)
				}
			})
		})
	}
}

// The note follows Settings: its kind switched off sends none until it is on again, quiet hours hold it, a note that no
// desktop showed is tried again and one that may have landed is not.
func TestSupervisorNotesFollowSettings(t *testing.T) {
	for _, c := range []struct {
		name, settings string
		show           error
		first, second  int // the notes handed to the desktop after the start, and after two more minutes
		after          int // and after two more, with empty settings
	}{
		{name: "the kind off", settings: `{"notifications":{"kinds":{"plugin":false}}}`, after: 1},
		{name: "quiet hours now", settings: `{"notifications":{"quiet":{"from":"00:00","to":"23:59"}}}`, after: 1},
		{name: "nothing showed", settings: `{}`, show: &osnotify.UnavailableError{Reason: "no app"}, first: 1, second: 3, after: 5},
		{name: "it may have landed", settings: `{}`, show: errors.New("open failed"), first: 1, second: 1, after: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.is(2, nil)
				r.show = c.show
				file := filepath.Join(r.home, "settings.json")
				write(t, file, c.settings, 0o600)
				r.list(r.gitPlugin("demo"))
				stop := r.run(r.supervisor())
				defer stop()
				sent := func(when string, want int) {
					t.Helper()
					r.mu.Lock()
					defer r.mu.Unlock()
					if len(r.told) != want {
						t.Errorf("%s: %d notes %q, want %d", when, len(r.told), r.told, want)
					}
				}
				sent("at the start", c.first)
				pass(2*noteRetry + 2*pollEvery)
				sent("two minutes later", c.second)
				write(t, file, `{}`, 0o600)
				pass(2*noteRetry + 2*pollEvery)
				sent("with empty settings", c.after)
			})
		})
	}
}

// A desktop that does not answer holds up no plugin and no stop.
func TestSupervisorNoteDoesNotBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.is(2, nil)
		r.list(r.gitPlugin("demo"))
		s := r.supervisor()
		asked := false
		s.Notify = func(ctx context.Context, _ osnotify.Note) error { asked = true; <-ctx.Done(); return ctx.Err() }
		stop := r.run(s)
		if !asked {
			t.Fatal("precondition: no note was sent")
		}
		r.list(r.gitPlugin("demo"), r.plugin("other", nil))
		pass(pollEvery + time.Millisecond)
		if n := len(r.started()); n != 1 {
			t.Errorf("%d plugins started while a note waits, want the other one", n)
		}
		at := time.Now()
		stop()
		if d := time.Since(at); d > time.Second {
			t.Errorf("the stop took %s", d)
		}
	})
}
