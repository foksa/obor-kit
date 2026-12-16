package main

// Whether the owner looks at a pane, for serve's note of a lane agent's dialog (app.Loop.Looking): the terminal holds
// the pane focused, the terminal's app is in front, and the Mac is unlocked and in use. Any failure reads as not
// looking, so the note goes; serve bounds the whole read.

import (
	"context"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
)

// look is the read and what it touches outside this process.
type look struct {
	focused  func(ctx context.Context, pane string) (bool, string, error) // the terminal's focus of pane, its app's bundle id
	presence func(ctx context.Context) (osnotify.Presence, error)         // this Mac now
}

// looking: the terminal holds pane focused and names its app, and the Mac shows someone at it with that app in front
// (osnotify.Presence.Looking). The Mac is read only for a focused pane.
func (l look) looking(ctx context.Context, pane string) bool {
	focused, bundle, err := l.focused(ctx, pane)
	if err != nil || !focused || bundle == "" {
		return false
	}
	p, err := l.presence(ctx)
	return err == nil && p.Looking(bundle)
}

// lookerOf is the merge loop's Looking for cfg's project on goos: nil off macOS (no presence read there); on macOS the
// terminal built for a click at each read (its kinds are the last pass's; it starts no server) and the Mac's presence.
func lookerOf(cfg *config.Config, env project.Env, kinds func() agents.Kinds, goos string) func(context.Context, string) bool {
	if goos != "darwin" {
		return nil
	}
	l := look{
		focused: func(ctx context.Context, pane string) (bool, string, error) {
			t, err := clickTerminalOn(cfg, env, kinds)
			if err != nil {
				return false, "", err
			}
			return t.Control.Focused(ctx, pane)
		},
		presence: func(ctx context.Context) (osnotify.Presence, error) { return osnotify.ReadPresence(ctx, goos) },
	}
	return l.looking
}
