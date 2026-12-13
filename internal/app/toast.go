// toast.go: the owner's toast, a rule action's best-effort after (rules.go).
package app

import (
	"context"
	"errors"
	"strings"
	"time"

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

// toast shows the owner a note as the terminal's desktop notification, fire and forget: the lead's line is
// recorded first, and no answer of the terminal changes that. A toast not shown (busy, rate_limited, disabled, no
// foreground client) or any error is logged and dropped: the toast is best effort by contract, and the lead is the one
// who acts.
func (a *App) toast(ctx context.Context, p *proj, n osnotify.Note) {
	_ = a.notify(ctx, p, n)
}

// notify is the one owner notification path, and logs its delivery result once per title and outcome in this serve's
// log: a toast that was shown says so, and through the backend Notify names (the project's terminal when it names
// none: the panes' own notifier of the default), so a silent or in-app-only toast is visible in serve.log and not
// only a failure (docs/research/owner-notifications.md "Concern"). The result is the action's: a caller that holds a
// toast's failure as a rule failure (the idle ping's call) gets the error.
func (a *App) notify(ctx context.Context, p *proj, n osnotify.Note) error {
	if a.opt.Settings != nil {
		if outcome, reason := a.decideSettings(p, n); outcome != settings.OutcomeShown {
			a.logResult(n.Title, "not shown: "+reason, p.terminal)
			return nil // suppressed is a success: the lead's line stands, and no rule fails on it
		}
	}
	var err error
	var ns *port.NotShown
	result := "shown"
	backend := p.terminal
	switch {
	case a.opt.Notify == nil:
		result = "not shown: no notification path"
	default:
		var shownBy string
		shownBy, err = a.opt.Notify(ctx, n)
		if shownBy != "" {
			backend = shownBy
		}
		switch {
		case errors.As(err, &ns):
			result = "not shown: " + ns.Reason
		case err != nil:
			result = "failed: " + err.Error()
		}
	}
	a.logResult(n.Title, result, backend)
	return err
}

// logResult logs one delivery result once per title and outcome in this serve's log.
func (a *App) logResult(title, result, backend string) {
	a.mu.Lock()
	key := [2]string{title, result + " through " + backend}
	if a.toasts == nil {
		a.toasts = map[[2]string]bool{}
	}
	if a.toasts[key] {
		a.mu.Unlock()
		return
	}
	a.toasts[key] = true
	a.mu.Unlock()
	a.logf("notification %q: %s through %s", title, result, backend)
}

// decideSettings is the settings decision for n, read through Options.Settings outside a.mu: the
// loader runs here, then the last good read is kept under mu (a read that fails keeps it, or the
// zero policy when none succeeded yet), its error and warnings logged once per changed text, and
// whether the project's lead agent runs is asked of the identity table under mu (the check the idle
// ping's note takes). The project is keyed by project.NameAt, the registry's name, never the merged
// config's name.
func (a *App) decideSettings(p *proj, n osnotify.Note) (settings.Outcome, string) {
	s, warns, err := a.opt.Settings()
	a.mu.Lock()
	leadRuns := false
	if lead := p.out.Lead(); lead != "" {
		leadRuns = a.whereIs(p, lead).State == Identified
	}
	var lines []string
	switch {
	case err != nil:
		if a.settingsErr != err.Error() {
			a.settingsErr = err.Error()
			if a.hasSettings {
				lines = append(lines, "settings: "+err.Error()+"; notifications follow the last good settings")
			} else {
				lines = append(lines, "settings: "+err.Error()+"; notifications follow the defaults")
			}
		}
		s = settings.Settings{}
		if a.hasSettings {
			s = a.lastSettings
		}
	default:
		a.settingsErr = ""
		a.lastSettings, a.hasSettings = s, true
		if w := strings.Join(warns, "; "); w != a.settingsWarn {
			a.settingsWarn = w
			if w != "" {
				lines = append(lines, "settings: "+w)
			}
		}
	}
	a.mu.Unlock()
	for _, line := range lines {
		a.logf("%s", line)
	}
	name := p.name
	if at, ok := project.NameAt(p.root); ok {
		name = at
	}
	return settings.Decide(s, name, n.Kind, a.opt.Now(), leadRuns)
}
