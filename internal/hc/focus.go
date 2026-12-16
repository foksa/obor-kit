package hc

import (
	"context"
	"fmt"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdrapp"
)

// A click's Focus waits for a closed window to open within focusWindowBound, inside T-2227's 3 s click budget.
const (
	focusWindowBound = 2 * time.Second
	focusWindowPoll  = 100 * time.Millisecond
)

// Focus shows pane in the Herdr window (`herdr-app do agent.focus --terminal <tN>`) and returns the Herdr app's bundle
// id for the click to raise. With the window closed and the core alive, it opens the window first (bare herdr-app),
// waits for `herdr-app status` to answer within focusWindowBound, then focuses. A core that does not answer, a gone
// terminal, or a nonzero herdr-app call is an error, and the click opens obor web instead.
func (cl *Client) Focus(ctx context.Context, pane string) (string, error) {
	if pane == "" {
		return "", &Error{Op: "agent.focus", Msg: "focus needs the pane's hc address"}
	}
	if cl.App == nil {
		return "", &Error{Op: "agent.focus", Msg: "no herdr-app client"}
	}
	switch err := cl.App.Status(ctx); {
	case port.NotRunning(err):
		if _, err := cl.live(ctx, pane); err != nil {
			return "", err
		}
		if err := cl.App.Open(ctx); err != nil {
			return "", err
		}
		if err := waitFocusWindow(ctx, cl.App); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	}
	if err := cl.App.AgentFocus(ctx, pane); err != nil {
		return "", err
	}
	return herdrapp.BundleID, nil
}

// Focused is whether the Herdr window has pane focused (`herdr-app status`' focused pane, mapped to its terminal
// address by `herdr-app ls`), and the Herdr app's bundle id. A closed window is a port.NotRunning error: nothing is
// opened for it.
func (cl *Client) Focused(ctx context.Context, pane string) (bool, string, error) {
	if pane == "" {
		return false, "", &Error{Op: "focused", Msg: "focused needs the pane's hc address"}
	}
	if cl.App == nil {
		return false, "", &Error{Op: "focused", Msg: "no herdr-app client"}
	}
	terminal, err := cl.App.FocusedTerminal(ctx)
	if err != nil {
		return false, "", err
	}
	return terminal == pane, herdrapp.BundleID, nil
}

// waitFocusWindow waits for `herdr-app status` to answer after Open, bounded by focusWindowBound (or ctx).
func waitFocusWindow(ctx context.Context, app *herdrapp.Client) error {
	outer := ctx
	ctx, cancel := context.WithTimeout(ctx, focusWindowBound)
	defer cancel()
	expired := func() error {
		if outer.Err() != nil {
			return outer.Err()
		}
		return fmt.Errorf("herdr-app did not answer within %s", focusWindowBound)
	}
	for {
		err := app.Status(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return expired()
		}
		if !port.NotRunning(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return expired()
		case <-time.After(focusWindowPoll):
		}
	}
}
