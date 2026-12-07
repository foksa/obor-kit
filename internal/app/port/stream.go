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
