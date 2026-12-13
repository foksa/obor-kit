// toast.go: the owner's toast, a rule action's best-effort after (rules.go).
package app

import (
	"context"
	"errors"

	"obor/internal/app/port"
	"obor/internal/osnotify"
)

// toast shows the owner a note as the terminal's desktop notification, fire and forget: the lead's line is
// recorded first, and no answer of the terminal changes that. A toast not shown (busy, rate_limited, disabled, no
// foreground client) or any error is logged and dropped: the toast is best effort by contract, and the lead is the one
// who acts.
func (a *App) toast(ctx context.Context, p *proj, n osnotify.Note) {
	_ = a.notify(ctx, p, n)
}

// notify is the one owner notification path, and logs its delivery result once per title and outcome in this serve's
// log: a toast that was shown says so, and through which terminal (or the OS notification it has none of its own),
// so a silent or in-app-only toast is visible in serve.log and not only a failure
// (docs/research/owner-notifications.md "Concern"). The result is the action's: a caller that holds a toast's failure
// as a rule failure (the idle ping's call) gets the error.
func (a *App) notify(ctx context.Context, p *proj, n osnotify.Note) error {
	var err error
	var ns *port.NotShown
	result := "shown"
	switch {
	case a.opt.Notify == nil:
		result = "not shown: no notification path"
	default:
		err = a.opt.Notify(ctx, n)
		switch {
		case errors.As(err, &ns):
			result = "not shown: " + ns.Reason
		case err != nil:
			result = "failed: " + err.Error()
		}
	}
	a.mu.Lock()
	key := [2]string{n.Title, result}
	if a.toasts[key] {
		a.mu.Unlock()
		return err
	}
	a.toasts[key] = true
	a.mu.Unlock()
	a.logf("notification %q: %s through %s", n.Title, result, notifyVia(a.panes, p.terminal))
	return err
}

// notifyVia is what showed a toast: the terminal's own notification when its panes have one (port.Notifier), else
// the OS notification osnotify shows for a terminal that has none.
func notifyVia(panes port.Panes, terminal string) string {
	if _, ok := panes.(port.Notifier); ok {
		return terminal
	}
	return "the OS notification"
}
