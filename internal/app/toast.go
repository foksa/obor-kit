// toast.go: the owner's toast, a rule action's best-effort after (rules.go).
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// notifyDue is whether an owner note that fell due at due is shown by a serve that started at start: a due time
// before the start fell due while serve was down and is stale; a zero start (no serve start known) shows.
func notifyDue(due, start time.Time) bool {
	return start.IsZero() || !due.Before(start)
}

// noteState is a delayed owner note's state at a pass (waitDue).
type noteState int

const (
	noteWaits noteState = iota // its wait is younger than the delay
	noteGoes                   // due now: the note goes
	noteStale                  // fell due while serve was down: the last serve's to show, consumed unshown
)

// waitDue is the due time and state at now of the owner note of a wait that began at began, delay after it (the
// settings' wait_delay): a replayed wait (its record replayed at this serve's start, its time whole seconds) whose due
// time fell before serve's start is stale (notifyDue); a live one (appended by this serve) never is, so a delay of 0
// does not drop a wait recorded in serve's first second, whose whole-second time is before the start. Otherwise the
// note waits until now reaches its due time, and goes from then on.
func waitDue(began time.Time, delay time.Duration, replayed bool, start, now time.Time) (time.Time, noteState) {
	due := began.Add(delay)
	switch {
	case replayed && !notifyDue(due, start):
		return due, noteStale
	case now.Before(due):
		return due, noteWaits
	}
	return due, noteGoes
}

// needsOccurrence is the tracked wait of a watchdog's needs-you at a dialog after one observation of its pane, the
// occurrence step of its delayed note (needsNoteRule): w is the wait tracked so far (seen false: none yet, or only
// what the load read from the log: the occurrence last noted and whether it was), fact the fact's time, since the
// observation's since and blocked whether its status is blocked. A first observation counts from the fact's time,
// blocked or not, and is w's occurrence (an occurrence in progress at startup is the one last noted, consumed, or,
// none noted, the first, pending). A tracked wait's non-blocked observation is remembered; a blocked one after a
// non-blocked one, or with another since (the pane left the dialog and came back unseen), is the next occurrence,
// counted from its own since, its note not consumed. A blocked observation with the same since keeps w as it is.
func needsOccurrence(w needsWait, seen bool, fact, since time.Time, blocked bool) needsWait {
	obs := since.UnixNano()
	switch {
	case !seen:
		w.began, w.obs, w.blocked = fact, obs, blocked
	case !blocked:
		w.obs, w.blocked = obs, false
	case !w.blocked || w.obs != obs:
		w = needsWait{began: since, obs: obs, blocked: true, occ: w.occ + 1, shown: w.shown}
	}
	return w
}

// notifyState is the owner's notification state of this serve process: the sent marks, the delivery
// result log, the quiet period, the wake time and the last good settings read. One value on App
// (a.notes), defined here; all of it is the process's live state, so a restart starts it afresh (but
// what the load reads back into needsNotes and blocked from the dialog notes' recorded outcomes, and into
// blocked and waits from the open waits). Every field is guarded by App.mu, except wakeTimer, which the merge loop's goroutine
// only touches outside mu (armWake, loop.go).
type notifyState struct {
	// blocked: by agent, its noted wait (blockedNote, blockedRule): one toast per wait, the note
	// withdrawn once the wait ends (endBlockedNotes). The load seeds the outcomes recorded and not
	// ended (blocked.noted), and the open waits of the log with none (rememberBlockedNotes).
	blocked map[string]blockedNote
	// waits: by agent, each open agent.waiting of the log the load replayed (rememberBlockedNotes), as the
	// since (UnixNano) of the observation it is (heldWaits): a restart dates the observation anew, the fact
	// keeps its since. 0: no connected pass has matched it yet.
	waits map[string]int64
	// toasts: the delivery results notify logged, by title and outcome: one line each per serve start
	// (a dialog note logs each outcome with its key, logResult).
	toasts map[[2]string]bool
	// needsNotes: by needs-you fact seq, the delayed owner note's wait of a needs-you at a dialog
	// (needsNoteRule), its occurrence consumed once, and the key of the needs-you note shown for the fact
	// (dialog or needs_you; "" none). A key is remembered when the note is shown (needsToast) and at load
	// (rememberNeedsNotes: a dialog note recorded shown, an ordinary needs-you whose first line is
	// recorded); it is withdrawn once the fact leaves force (withdrawEndedNeeds) or a watchdog
	// fact's pane is observed out of its dialog, off the rule pass with noteWait's deadline. The dialog notes'
	// outcomes are recorded (fact needs.noted): the load reads them back, the rest of this state starts
	// afresh.
	needsNotes map[int64]needsWait
	// ownerNoted: the owner-wait (its seq) whose delayed note was consumed (ownerNoteRule).
	ownerNoted int64
	// quietEnd: the end of the quiet period the last pass was in (quiet.go; zero: none). A pass in a
	// period sets it; the first pass at or after its end consumes it (the period's summary, or
	// nothing when the list is empty).
	quietEnd time.Time
	// wakeDue: the earliest due time of a delayed owner note the current rule pass left waiting
	// (zero: none), which the wake timer is armed for after the pass (armWake). wakeTimer: that
	// timer (nil: disarmed; the merge loop's goroutine only, outside mu).
	wakeDue   time.Time
	wakeTimer *time.Timer
	// lastSettings: the last good read of the machine settings in this serve (a read that fails
	// keeps it, and logs its error once per changed error; settingsErr and settingsWarn are the
	// last error and warnings so logged).
	lastSettings settings.Settings
	hasSettings  bool
	settingsErr  string
	settingsWarn string
}

// noteDue notes due as a delayed owner note's due time the rule pass leaves waiting: the wake timer is armed for the
// earliest (armWake). A due time not after now (a note due but not this pass's: one action a pass) wakes the loop at
// once.
func (a *App) noteDue(due time.Time) {
	a.mu.Lock()
	if a.notes.wakeDue.IsZero() || due.Before(a.notes.wakeDue) {
		a.notes.wakeDue = due
	}
	a.mu.Unlock()
}

// waitDelay is the settings' wait_delay, read through Options.Settings outside a.mu (settingsNow); no loader is the
// zero policy, no delay.
func (a *App) waitDelay() time.Duration {
	if a.opt.Settings == nil {
		return 0
	}
	return settings.Delay(a.settingsNow())
}

// noteWait bounds a delayed owner note's delivery.
const noteWait = 5 * time.Second

// toast shows the owner a note as the terminal's desktop notification, fire and forget: the lead's line is
// recorded first, and no answer of the terminal changes that. A toast not shown (busy, rate_limited, disabled, no
// foreground client) or any error is logged and dropped: the toast is best effort by contract, and the lead is the one
// who acts.
func (a *App) toast(ctx context.Context, p *proj, n osnotify.Note) {
	_ = a.notify(ctx, p, n)
}

// notify is the one owner notification path, and logs its delivery result (logResult) in this serve's
// log: a toast that was shown says so, and through the backend Notify names (the project's terminal when it names
// none: the panes' own notifier of the default), so a silent or in-app-only toast is visible in serve.log and not
// only a failure (docs/research/owner-notifications.md "Concern"). The result is the action's: a caller that holds a
// toast's failure as a rule failure (the idle ping's call) gets the error.
func (a *App) notify(ctx context.Context, p *proj, n osnotify.Note) error {
	_, err := a.notifyOutcome(ctx, p, n)
	return err
}

// notifyOutcome is notify with the note's outcome (event.Noted*): suppressed by the settings, shown, or failed (its
// delivery not shown or erred).
func (a *App) notifyOutcome(ctx context.Context, p *proj, n osnotify.Note) (string, error) {
	if a.opt.Settings != nil {
		if outcome, reason := a.decideSettings(p, n); outcome != settings.OutcomeShown {
			a.logResult(n, "not shown: "+reason, p.terminal)
			return event.NotedSuppressed, nil // a success: the lead's line stands, and no rule fails on it
		}
	}
	if shown, err := a.showNote(ctx, p, n); !shown {
		return event.NotedFailed, err
	}
	return event.NotedShown, nil
}

// showNote delivers n through the notification path and logs its result (logResult),
// with no settings decision of its own: notify's delivery half, and the one path of a note whose kind
// is none of the settings kinds (the quiet hours' morning summary, quiet.go, whose items already
// passed settings.Eligible in quietItems). shown is whether a backend took the note.
func (a *App) showNote(ctx context.Context, p *proj, n osnotify.Note) (bool, error) {
	return a.showThrough(ctx, a.opt.Notify, p.terminal, n)
}

// showThrough is showNote's delivery through notify (nil: no path), backend the name logged when notify names none.
func (a *App) showThrough(ctx context.Context, notify func(context.Context, osnotify.Note) (string, error), backend string,
	n osnotify.Note) (bool, error) {
	var err error
	var ns *port.NotShown
	result := "shown"
	shown := true
	switch {
	case notify == nil:
		result = "not shown: no notification path"
		shown = false
	default:
		var shownBy string
		shownBy, err = notify(ctx, n)
		if shownBy != "" {
			backend = shownBy
		}
		switch {
		case errors.As(err, &ns):
			result = "not shown: " + ns.Reason
			shown = false
		case err != nil:
			result = "failed: " + err.Error()
			shown = false
		}
	}
	a.logResult(n, result, backend)
	return shown, err
}

// logResult logs one delivery result of note n: a dialog note's every outcome, one line each naming its key (two notes
// with one title are two lines); any other kind's once per title and outcome in this serve's log.
func (a *App) logResult(n osnotify.Note, result, backend string) {
	title := n.Title
	if n.Kind == osnotify.KindDialog {
		a.logf("notification %q (%s): %s through %s", title, n.Key, result, backend)
		return
	}
	a.mu.Lock()
	key := [2]string{title, result + " through " + backend}
	if a.notes.toasts == nil {
		a.notes.toasts = map[[2]string]bool{}
	}
	if a.notes.toasts[key] {
		a.mu.Unlock()
		return
	}
	a.notes.toasts[key] = true
	a.mu.Unlock()
	a.logf("notification %q: %s through %s", title, result, backend)
}

// leadRunning is whether p's lead agent runs, identified in its pane (under mu): the leadRuns
// every settings decision takes, for notify (decideSettings) and for the quiet hours' summary
// alike (quietItems).
func (a *App) leadRunning(p *proj) bool {
	lead := p.out.Lead()
	return lead != "" && a.whereIs(p, lead).State == Identified
}

// decideSettings is the settings decision for n, on the settings read now (settingsNow); whether the
// project's lead agent runs is asked of the identity table under mu (the check the idle ping's note
// takes). The project is keyed by project.NameAt and nothing else: with no name at p's root the
// note is dropped, its reason naming the root (notify logs it).
func (a *App) decideSettings(p *proj, n osnotify.Note) (settings.Outcome, string) {
	name, ok := settingsName(p)
	if !ok {
		return settings.OutcomeDropped, fmt.Sprintf("no project name at %s", p.root)
	}
	s := a.settingsNow()
	a.mu.Lock()
	leadRuns := a.leadRunning(p)
	a.mu.Unlock()
	return settings.Decide(s, name, n.Kind, a.opt.Now(), leadRuns)
}

// settingsName is the project key settings decisions and per-project settings read by: the
// registry's name at p's root (project.NameAt) and nothing else. ok false is a root with no
// readable config: callers fail closed on it, never a configured name.
func settingsName(p *proj) (string, bool) {
	return project.NameAt(p.root)
}

// settingsNow is the machine settings read through Options.Settings outside a.mu (set: the caller
// checks): the loader runs here, then the last good read is kept under mu (a read that fails keeps
// it, or the zero policy when none succeeded yet), its error and warnings logged once per changed
// text.
func (a *App) settingsNow() settings.Settings {
	s, warns, err := a.opt.Settings()
	a.mu.Lock()
	var lines []string
	switch {
	case err != nil:
		if a.notes.settingsErr != err.Error() {
			a.notes.settingsErr = err.Error()
			if a.notes.hasSettings {
				lines = append(lines, "settings: "+err.Error()+"; notifications follow the last good settings")
			} else {
				lines = append(lines, "settings: "+err.Error()+"; notifications follow the defaults")
			}
		}
		s = settings.Settings{}
		if a.notes.hasSettings {
			s = a.notes.lastSettings
		}
	default:
		a.notes.settingsErr = ""
		a.notes.lastSettings, a.notes.hasSettings = s, true
		if w := strings.Join(warns, "; "); w != a.notes.settingsWarn {
			a.notes.settingsWarn = w
			if w != "" {
				lines = append(lines, "settings: "+w)
			}
		}
	}
	a.mu.Unlock()
	for _, line := range lines {
		a.logf("%s", line)
	}
	return s
}
