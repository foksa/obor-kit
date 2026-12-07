package port

import "context"

// PaneStreamer is a terminal's raw stream of a pane (Terminal.Stream): what the pane's program draws, as the escape
// sequences a terminal emulator replays, for obor web's terminal view. Attach never types into the pane or resizes it.
type PaneStreamer interface {
	// Attach opens pane's stream: its first chunk is the first paint (the screen as it is now, with the pane's size),
	// then the program's output as it comes. Each Attach is a fresh stream with a fresh first paint, so a viewer that
	// lost its stream attaches again. A pane that is gone is NotFound.
	Attach(ctx context.Context, pane string) (*PaneStream, error)
}

// PaneStream is one open stream of a pane. C closes when the stream ends: ctx ended, Close was called, the pane or
// the terminal went; Err then says why (nil after Close or ctx).
type PaneStream struct {
	C     <-chan Chunk
	Err   func() error
	Close func()
}

// Chunk is a piece of a pane's stream: bytes to replay, and the pane's size in cells when it is known to have
// changed (the first paint always carries it; 0: unchanged). A chunk with Repaint set redraws the whole screen: the
// viewer resets its screen before it replays the bytes.
type Chunk struct {
	Data       []byte
	Cols, Rows int
	Repaint    bool
}

// SizedStreamer is a PaneStreamer whose stream is drawn at a size of its own, not at the pane's (herdr's observer):
// AttachAt draws it at cols×rows, the size a PaneFit holds (0, 0: the pane's size as the terminal's layout gives it).
type SizedStreamer interface {
	AttachAt(ctx context.Context, pane string, cols, rows int) (*PaneStream, error)
}

// PaneHistory is a PaneStreamer that reads what scrolled off a pane's screen (its scrollback), for the first paint of
// obor web's terminal view: History is the pane's last lines above its screen, at most lines of them, oldest first and
// one per LF, as text or the escape sequences a terminal replays ("": none). A terminal whose first paint already
// carries the scrollback (Rex's vt read) has none.
type PaneHistory interface {
	History(ctx context.Context, pane string, lines int) (string, error)
}

// PaneSizer is a terminal's way to set one pane's size (Terminal.Size), obor web's Fit: the pane's program sees the
// new size and redraws at it. Fit sets pane to cols×rows and holds it there until the hold's Release; the hold
// outlives ctx, which bounds only the call. A pane that is gone is NotFound.
type PaneSizer interface {
	Fit(ctx context.Context, pane string, cols, rows int) (PaneFit, error)
}

// PaneFit is one held size of a pane (PaneSizer.Fit). Resize sets a new size and holds it; Release sets the pane to
// cols×rows (its size before the first Fit) and ends the hold, after which the terminal's own sizing (the owner's
// window) applies again. Each call is bounded by its ctx.
type PaneFit interface {
	Resize(ctx context.Context, cols, rows int) error
	Release(ctx context.Context, cols, rows int) error
}
