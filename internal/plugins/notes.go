package plugins

import (
	"context"
	"errors"
	"time"

	"obor/internal/osnotify"
	"obor/internal/settings"
)

const (
	noteWait  = 10 * time.Second // bounds showing or withdrawing one note
	noteRetry = time.Minute      // the wait before a note that did not show is tried again, and noteDelay's
)

// notes keeps one owner note per plugin in a state that has one (noteState). s.noted is which state each plugin's note
// tells of; state.json keeps it, so an obor web that starts again sends no second one. One note is shown or withdrawn at
// a time, beside the loop: a desktop can take seconds to answer.
func (s *Supervisor) notes(ctx context.Context) {
	now := time.Now()
	for _, u := range s.units {
		u.noteDue(now)
	}
	if s.Notify == nil || !s.listRead || s.telling {
		return
	}
	for name, state := range s.noted {
		if s.noteOver(name, state) {
			s.withdraw(ctx, name)
			return
		}
	}
	for name, u := range s.units {
		if u.noteOf != "" && s.noted[name] == "" && !now.Before(u.noteAt) && s.post(ctx, name, u) {
			return
		}
	}
}

// noteDue sets when u's note is first due, at the pass that finds u in another state than the one before.
func (u *unit) noteDue(now time.Time) {
	state := u.st.State
	if !u.wanted() || !noteState(state) {
		state = ""
	}
	if state != u.noteOf {
		u.noteOf, u.noteAt = state, now.Add(noteDelay(state))
	}
}

// noteState reports whether state is one the owner gets a note about.
func noteState(state string) bool {
	switch state {
	case StateFailing, StateChangedOnDisk, StateCannotStart, StateNeedsSettings:
		return true
	}
	return false
}

// noteDelay is how long state lasts before its note. An add leaves its plugin in needs settings or cannot start until
// the owner has finished it, so these two wait.
func noteDelay(state string) time.Duration {
	if state == StateCannotStart || state == StateNeedsSettings {
		return noteRetry
	}
	return 0
}

// noteOver reports whether the state that name's note tells of has ended. A plugin on its way to a start has not shown
// yet whether it has, and neither has a run after failing until it lasts.
func (s *Supervisor) noteOver(name, told string) bool {
	u := s.units[name]
	if u == nil || !u.wanted() {
		return true
	}
	switch u.st.State {
	case told, StateRestarting, StateStopping:
		return false
	case StateRunning:
		return told != StateFailing || time.Since(u.startedAt) >= stableAfter
	}
	return true
}

// post sends u's note when Settings let it show now, and reports whether it was sent. Quiet hours hold it: it is tried
// again, and goes once they end if the state is still there.
func (s *Supervisor) post(ctx context.Context, name string, u *unit) bool {
	now := time.Now()
	u.noteAt = now.Add(noteRetry)
	if cfg, _, err := settings.Load(s.Env); err == nil {
		s.settings = cfg
	}
	if outcome, why := settings.Decide(s.settings, "", osnotify.KindPlugin, now, false); outcome != settings.OutcomeShown {
		s.say("note "+name, "%s: its note is not shown: %s", name, why)
		return false
	}
	state, reason := u.st.Describe(now)
	n := osnotify.Note{Key: noteKey(name), Kind: osnotify.KindPlugin, Title: "obor: plugin " + name + " " + state}
	switch state {
	case StateFailing:
		n.Title = "obor: plugin " + name + " is failing"
		n.Body = reason + ". Its log: obor plugin logs " + name
	case StateChangedOnDisk:
		n.Body = reason + ". To put its files back: obor plugin update " + name
	default: // cannot start, needs settings
		n.Body = reason + ". obor web: Settings, Plugins"
	}
	// Recorded before it is sent: an obor web that ends meanwhile sends no second one.
	s.noted[name] = state
	s.tell(ctx, func(ctx context.Context) error { return s.Notify(ctx, n) }, func(err error) {
		var not *osnotify.UnavailableError
		switch {
		case errors.As(err, &not):
			delete(s.noted, name)
			s.say("note "+name, "%s: its note is not shown: %s", name, not.Reason)
		case err != nil: // it may have landed
			s.say("note "+name, "%s: its note: %v", name, err)
		default:
			s.quiet("note " + name)
		}
	})
	return true
}

// withdraw takes name's note away where the desktop can.
func (s *Supervisor) withdraw(ctx context.Context, name string) {
	delete(s.noted, name)
	s.quiet("note " + name)
	if s.Withdraw == nil {
		return
	}
	s.tell(ctx, func(ctx context.Context) error { return s.Withdraw(ctx, noteKey(name)) }, func(err error) {
		if err != nil {
			s.say("note "+name, "%s: its note is not withdrawn: %v", name, err)
		}
	})
}

// tell runs do beside the loop, and then done in it.
func (s *Supervisor) tell(ctx context.Context, do func(context.Context) error, done func(error)) {
	s.telling = true
	go func() {
		bounded, cancel := context.WithTimeout(ctx, noteWait)
		defer cancel()
		err := do(bounded)
		select {
		case s.told <- func() { done(err) }:
		case <-ctx.Done():
		}
	}()
}

// noteKey is a plugin's note: a later one takes the place of the one before.
func noteKey(name string) string { return "plugin/" + name }
