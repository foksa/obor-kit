package launch

import (
	"context"
	"errors"
	"fmt"

	"obor/internal/app/port"
	"obor/internal/store"
)

// The refusals of a screen read (Screen), each a sentinel a caller can tell apart with errors.Is: the agent
// the config and serve's sessions do not know (ErrUnknownAgent), no pane labelled with its name (ErrNoPane, PaneOf's),
// and a terminal that cannot list or read its panes (ErrTerminalUnreachable).
var (
	ErrUnknownAgent        = errors.New("unknown agent")
	ErrTerminalUnreachable = errors.New("terminal unreachable")
)

// Screen is agent's pane's last lines (the terminal's Recent: its recent output, long lines unwrapped): the pane
// PaneOf finds for the agent. An agent neither the config nor a recorded session knows is ErrUnknownAgent; one with
// no pane labelled with its name (or a pane that goes between the lookup and the read) is ErrNoPane; a terminal
// that cannot list its panes or read the pane is ErrTerminalUnreachable.
func (l *Launcher) Screen(ctx context.Context, agent string, lines int) (string, error) {
	var text string
	err := l.readPane(ctx, agent, func(pane string) (err error) {
		text, err = l.H.Recent(ctx, pane, lines)
		return err
	})
	return text, err
}

// readPane runs read on the pane PaneOf finds for agent, each failure as a screen read's refusal (Screen's).
func (l *Launcher) readPane(ctx context.Context, agent string, read func(pane string) error) error {
	pane, err := l.PaneOf(ctx, agent, "")
	switch {
	case errors.Is(err, ErrNoPane):
		if !l.knownAgent(agent) {
			return fmt.Errorf("%w %s (no lane, role or recorded session)", ErrUnknownAgent, agent)
		}
		return fmt.Errorf("%w labelled %s", ErrNoPane, agent)
	case err != nil:
		return fmt.Errorf("%w: %w", ErrTerminalUnreachable, err)
	}
	err = read(pane)
	switch {
	case port.NotFound(err): // the pane went between the lookup and the read
		return fmt.Errorf("%w labelled %s", ErrNoPane, agent)
	case err != nil:
		return fmt.Errorf("%w: %w", ErrTerminalUnreachable, err)
	}
	return nil
}

// knownAgent: the config names agent (a lane's worker or drive, or a role agent), or a session of it is recorded.
func (l *Launcher) knownAgent(agent string) bool {
	if l.Cfg == nil {
		return false
	}
	if _, ok := l.Cfg.AgentLookup(agent, ""); ok {
		return true
	}
	_, ok := store.CurrentAt(l.Cfg.Root, agent)
	return ok
}
