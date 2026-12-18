// outage.go: serve with no terminal: the outage obor status names, its one owner note (the same for every project's
// serve on that terminal) and the wait between two subscribes, whose ticks keep the merge loop passing.
package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// outageDelay is how long serve has had no terminal before the owner is told.
const outageDelay = 5 * time.Minute

// TerminalOutage is what serve needs to tell the owner that its terminal is not running.
type TerminalOutage struct {
	Terminal string      // the terminal kind's name
	Env      project.Env // names the state home that holds the machine's record of the outage (project.Outage)
	// Waiting is the names of the projects whose serve waits for that terminal.
	Waiting func() []string
	// Notify shows a note with no help of the terminal, the desktop path alone, and names the backend that showed it.
	Notify func(ctx context.Context, n osnotify.Note) (backend string, err error)
}

// outage is the terminal's outage as this serve lives it (zero: none). since and down are under App.mu; the rest is
// Serve's goroutine's.
type outage struct {
	since time.Time // when it began, an earlier serve's record of it included
	down  bool      // the last subscribe's error says the terminal is not running (port.NotRunning)
	// from is when this serve first found the terminal not running: the note's delay counts from it, not from since, so
	// a Mac that boots hours after the outage began gives the owner the time to start the terminal.
	from     time.Time
	recorded bool   // the machine's record holds it
	settled  bool   // its note was claimed, here or by another serve
	posted   bool   // this serve posted its note
	failed   string // the last error of recording it, logged once
	// unstarted is why serve could not start the terminal (port.StartFailure; "": it tried no start, or none failed).
	unstarted string
}

// outageKey is the key of terminal's note: the terminal's, no project's, so every serve withdraws the same note.
func outageKey(terminal string) string { return "terminal/" + terminal }

// outageNote is the owner's note that terminal is not running and the projects names wait for it, with why obor could
// not start it (unstarted "": it did not try).
func outageNote(terminal string, names []string, unstarted string) osnotify.Note {
	verb := " are"
	if len(names) == 1 {
		verb = " is"
	}
	why := ""
	if unstarted != "" {
		why = ". obor could not start it: " + unstarted
	}
	return osnotify.Note{
		Key:   outageKey(terminal),
		Kind:  osnotify.KindTerminalGone,
		Title: "obor: no terminal",
		Body:  terminal + " isn't running: " + strings.Join(names, ", ") + verb + " waiting for it" + why,
	}
}

// terminalMissing notes a subscribe that failed with err: the outage begins at the first one, and the machine's record
// holds it once the terminal is known not to run. A record an earlier serve or another project's made gives its start.
func (a *App) terminalMissing(err error) {
	now := a.opt.Now()
	a.mu.Lock()
	st := &a.outage
	if st.since.IsZero() {
		st.since = now.Round(0) // the wall clock's: its age counts the time the machine slept
	}
	st.down = port.NotRunning(err)
	since, down := st.since, st.down
	a.mu.Unlock()
	st.unstarted = port.StartFailure(err)
	if !down {
		return
	}
	if st.from.IsZero() {
		st.from = now
	}
	o := a.opt.Outage
	if o == nil || st.recorded {
		return
	}
	rec, err := project.BeginOutage(o.Env, o.Terminal, since)
	if err != nil {
		if st.failed != err.Error() {
			st.failed = err.Error()
			a.logf("terminal: %v", err)
		}
		return
	}
	st.recorded = true
	if rec.Since.Before(since) {
		a.mu.Lock()
		st.since = rec.Since
		a.mu.Unlock()
	}
}

// terminalFound ends the outage at a subscribe that succeeded and withdraws its note. first: serve's first one, which
// also ends an outage only an earlier serve saw.
func (a *App) terminalFound(first bool) {
	a.mu.Lock()
	st := a.outage
	a.outage = outage{}
	a.mu.Unlock()
	o := a.opt.Outage
	if o == nil || st.since.IsZero() && !first {
		return
	}
	rec, err := project.EndOutage(o.Env, o.Terminal)
	if err != nil {
		a.logf("terminal: %v", err)
	}
	if st.posted || !rec.Noted.IsZero() { // posted: another serve may have ended the record first
		a.withdraw(outageKey(o.Terminal))
	}
}

// awaitTerminal waits d, the time to the next subscribe. Each tick meanwhile tells the owner of an outage that is due
// and wakes the merge loop, whose pass runs what needs no terminal (advance).
func (a *App) awaitTerminal(ctx context.Context, d time.Duration, tick <-chan time.Time) {
	next := time.NewTimer(d)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-next.C:
			return
		case <-tick:
			a.tellOutage(ctx)
			a.wake()
		}
	}
}

// tellOutage posts the outage's note once it is due, unless another serve claimed it. While the settings let no
// project's note show (quiet hours, every project muted) nothing is claimed: the note goes at the first tick that
// allows it, if the terminal is still gone.
func (a *App) tellOutage(ctx context.Context) {
	o, st, now := a.opt.Outage, &a.outage, a.opt.Now()
	if o == nil || !st.down || !st.recorded || st.settled || now.Sub(st.from) < outageDelay {
		return
	}
	names, why := a.outageNames(o, now)
	note := outageNote(o.Terminal, names, st.unstarted)
	if len(names) == 0 {
		a.logResult(note, "not shown: "+why, o.Terminal)
		return
	}
	mine, err := project.ClaimOutageNote(o.Env, o.Terminal, now)
	if err != nil {
		a.logResult(note, "not shown: "+err.Error(), o.Terminal)
		return
	}
	st.settled = true
	if !mine {
		return
	}
	st.posted = true
	ctx, cancel := context.WithTimeout(ctx, noteWait)
	defer cancel()
	_, _ = a.showThrough(ctx, o.Notify, o.Terminal, note)
}

// outageNames is the projects the note names, in name order: this serve's and every other that waits for the terminal,
// less those whose settings show no such note now. None: why is the last one's reason.
func (a *App) outageNames(o *TerminalOutage, now time.Time) (names []string, why string) {
	waiting := o.Waiting()
	a.mu.Lock()
	p := a.p
	a.mu.Unlock()
	if p != nil {
		if own, ok := settingsName(p); ok {
			waiting = append(waiting, own)
		}
	}
	slices.Sort(waiting)
	var s settings.Settings
	if a.opt.Settings != nil {
		s = a.settingsNow()
	}
	why = "no project waits for it"
	for _, name := range slices.Compact(waiting) {
		outcome, reason := settings.Decide(s, name, osnotify.KindTerminalGone, now, false)
		if outcome == settings.OutcomeShown {
			names = append(names, name)
		} else {
			why = reason
		}
	}
	return names, why
}

// outageStatus is obor status' outage (nil: none; under mu).
func (a *App) outageStatus() *wire.OutageStatus {
	if a.opt.Outage == nil || a.outage.since.IsZero() {
		return nil
	}
	return &wire.OutageStatus{Terminal: a.opt.Outage.Terminal, Since: a.outage.since.Unix(), Down: a.outage.down}
}
