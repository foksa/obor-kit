package launch

import (
	"context"
	"errors"
	"fmt"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
	"obor/internal/store"
)

// The refusals of a screen read (Screen, Styled), each a sentinel a caller can tell apart with errors.Is: the agent
// the config and serve's sessions do not know (ErrUnknownAgent), no pane labelled with its name (ErrNoPane, PaneOf's),
// and a terminal that cannot list or read its panes (ErrTerminalUnreachable).
var (
	ErrUnknownAgent        = errors.New("unknown agent")
	ErrTerminalUnreachable = errors.New("terminal unreachable")
)

// Screen is a styled read of an agent's pane (Styled): the read as the terminal answered it, its format (port's
// FormatANSI, FormatVT or FormatText) and its text, the read with its escapes removed (shellpane.Strip), so the text's
// rows are the styled read's rows.
type Screen struct {
	Text, Styled, Format string
}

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

// Styled is agent's pane's screen as the terminal draws it, its last lines, in one read (the terminal's Styled), with
// its text: the same pane and refusals as Screen.
func (l *Launcher) Styled(ctx context.Context, agent string, lines int) (Screen, error) {
	var s Screen
	err := l.readPane(ctx, agent, func(pane string) (err error) {
		s.Styled, s.Format, err = l.H.Styled(ctx, pane, lines)
		return err
	})
	if err != nil {
		return Screen{}, err
	}
	s.Text = shellpane.Strip(s.Styled, s.Format)
	return s, nil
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
