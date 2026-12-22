package main

// A desktop note's click on macOS: the target's pane focused in its terminal and the terminal's app brought forward,
// before obor web open opens a page. notifications.click (internal/settings) chooses it ("terminal", the default) or
// obor web's page ("web"); Linux has no such step. The click runs in a bare process (obor.app starts obor web open with
// no shell PATH and none of the terminal's variables), so it builds no terminal: it asks the serve of the target's
// project (wire.ClickFocusReq), which holds the terminal's environment, to resolve the target's agent and focus its
// pane (serveFocus), then runs `open -b` of the app serve names. A failure, a project whose serve does not run or no
// answer within clickFocusWait opens the page as without the step, after one line that says why (never an alert).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/settings"
)

// clickFocusWait bounds the whole terminal step: a click that cannot reach the pane by then opens the page.
const clickFocusWait = wire.ClickFocusWait

// clickFocus is a click's terminal step and what it touches outside this process.
type clickFocus struct {
	goos  string
	click func() (string, error)                                              // notifications.click as settings.Click reads the file
	root  func(name string) (string, bool)                                    // the root of the project the machine knows as name
	serve func(ctx context.Context, root string, t webTarget) (string, error) // the project's serve focuses t's pane: the bundle id to raise
	raise func(ctx context.Context, bundle string) error                      // brings the app with that bundle id forward
	wait  time.Duration
}

// clickFocusOf is the step over this machine: env's settings file and project registry, the project's serve socket,
// `open -b`.
func clickFocusOf(env project.Env, goos string) clickFocus {
	return clickFocus{
		goos: goos,
		click: func() (string, error) {
			s, _, err := settings.Load(env)
			return settings.Click(s), err
		},
		root:  func(name string) (string, bool) { return project.RootOf(name, env) },
		serve: askServe,
		raise: raiseApp,
		wait:  clickFocusWait,
	}
}

// focus is the step for t. done: the pane is focused and its app raised, so no page opens. Not done with a nil error:
// no step (not macOS, no target, notifications.click says web). Not done with an error: why the page opens instead.
func (c clickFocus) focus(ctx context.Context, t webTarget) (done bool, why error) {
	if c.goos != "darwin" || !t.set {
		return false, nil
	}
	click, err := c.click()
	if err != nil {
		return false, err
	}
	if click != settings.ClickTerminal {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.wait)
	defer cancel()
	res := make(chan error, 1) // the step's answer, read here or dropped once the wait is over
	go func() { res <- c.focusPane(ctx, t) }()
	select {
	case err := <-res:
		return err == nil, err
	case <-ctx.Done():
		return false, fmt.Errorf("the terminal did not answer within %s", c.wait)
	}
}

// focusPane asks the serve of t's project to focus t's pane and raises the app it names. No app named is an error:
// a focused pane the click cannot raise shows nothing, so the page opens instead.
func (c clickFocus) focusPane(ctx context.Context, t webTarget) error {
	root, ok := c.root(t.project)
	if !ok {
		return fmt.Errorf("this machine knows no project %q", t.project)
	}
	bundle, err := c.serve(ctx, root, t)
	if err != nil {
		return err
	}
	if bundle == "" {
		return errors.New("no app is recorded for the terminal's panes")
	}
	return c.raise(ctx, bundle)
}

// askServe is the click_focus call to the serve of the project at root, once: the bundle id serve answers ("": nothing
// to raise). A serve that does not run (no socket) is an error saying so at once, never a wait.
func askServe(ctx context.Context, root string, t webTarget) (string, error) {
	return wire.Once(ctx, wire.SocketPath(root), &wire.ClickFocusReq{
		Envelope: wire.Envelope{Root: root, CallID: wire.NewCallID()}, Kind: t.kind, ID: t.id})
}

// serveFocus is serve's focus of agent's pane through h, the pane control of the terminal built for a click
// (clickTerminalOn: Rex's client passes --autostart=false on every call, the pane list included): the pane PaneOf finds
// for agent, focused. It returns the bundle id of the app that holds the pane's window ("": nothing to raise).
func serveFocus(ctx context.Context, cfg *config.Config, h port.PaneControl, agent string) (string, error) {
	l := &launch.Launcher{Cfg: cfg, H: h, Out: io.Discard}
	pane, err := l.PaneOf(ctx, agent, "")
	if err != nil {
		return "", fmt.Errorf("the pane of %s: %w", agent, err)
	}
	bundle, err := h.Focus(ctx, pane)
	if err != nil {
		return "", fmt.Errorf("focus %s: %w", pane, err)
	}
	return bundle, nil
}

// clickFocuser is the merge loop's Focus (app.Loop.Focus) for cfg's project: the terminal built for a click, at each
// click (its kinds are the last pass's), and serveFocus over it.
func clickFocuser(cfg *config.Config, env project.Env, kinds func() agents.Kinds) func(context.Context, string) (string, error) {
	return func(ctx context.Context, agent string) (string, error) {
		t, err := clickTerminalOn(cfg, env, kinds)
		if err != nil {
			return "", err
		}
		return serveFocus(ctx, cfg, t.Control, agent)
	}
}

// raiseApp brings the app with bundle id forward: `open -b <bundle>`.
func raiseApp(ctx context.Context, bundle string) error {
	if b, err := exec.CommandContext(ctx, "/usr/bin/open", "-b", bundle).CombinedOutput(); err != nil {
		return fmt.Errorf("open -b %s: %v: %s", bundle, err, b)
	}
	return nil
}
