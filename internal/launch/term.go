package launch

import (
	"context"

	"obor/internal/app/port"
)

// Attach is agent's pane and its raw stream (s's Attach), for obor web's terminal view: the pane PaneOf finds for
// agent, with the screen read's refusals (Screen's: ErrUnknownAgent, ErrNoPane, ErrTerminalUnreachable).
func (l *Launcher) Attach(ctx context.Context, agent string, s port.PaneStreamer) (string, *port.PaneStream, error) {
	var pane string
	var st *port.PaneStream
	err := l.readPane(ctx, agent, func(p string) (err error) {
		pane = p
		st, err = s.Attach(ctx, p)
		return err
	})
	return pane, st, err
}
