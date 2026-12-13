// toast.go: the owner's toast, a rule action's best-effort after (rules.go).
package app

import (
	"context"
	"errors"
	"time"

	"obor/internal/app/port"
	"obor/internal/osnotify"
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
	a.mu.Lock()
	key := [2]string{n.Title, result + " through " + backend}
	if a.toasts[key] {
		a.mu.Unlock()
		return err
	}
	a.toasts[key] = true
	a.mu.Unlock()
	a.logf("notification %q: %s through %s", n.Title, result, backend)
	return err
}
