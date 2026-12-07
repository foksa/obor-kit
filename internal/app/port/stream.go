package port

import (
	"context"
	"errors"
)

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

// PaneScroller is a terminal's way to scroll what a pane shows, for obor web's terminal view, which keeps no history
// of its own: the terminal scrolls the pane for every viewer (its own window too), and the pane's stream shows it.
// Scroll moves the pane's view lines rows (lines < 0: back, up into what scrolled off the screen; lines > 0: toward
// the bottom; ScrollBottom: back to the bottom), and says how many rows above the bottom the view is after it. Where
// the pane's program takes the wheel (a full-screen program that asked for mouse reports) the terminal sends it the
// wheel, as the terminal's own window does, and the program scrolls its own content: the view stays at 0 (the terminal
// does not know where the program is), and ScrollBottom sends nothing. A pane the terminal can scroll in neither way
// is refused before anything is sent, with a line that says scrolling is not available there. A pane that is gone is
// NotFound.
//
// A scroll the terminal sends the program reaches it as input (the wheel, or PageUp/PageDown): mayInput is false
// where obor web may send no input to the pane (web.control off, or its role rule refuses), and Scroll then refuses
// that branch before anything is sent (InputRefused) while a scroll of the terminal's own scrollback still goes.
type PaneScroller interface {
	Scroll(ctx context.Context, pane string, lines int, mayInput bool) (back int, err error)
}

// InputRefused is a PaneScroller's refusal of a scroll that would reach the program while mayInput was false: nothing
// was sent. The caller says why in its own words.
var InputRefused = errors.New("the scroll would type into the program")

// ScrollBottom is Scroll's lines that bring the pane's view back to the bottom: the live screen.
const ScrollBottom = 0

// PaneMouser is a terminal's way to hand the mouse to a pane's program, for obor web's terminal view, as a terminal
// emulator does: Mouse reads which mouse reports the program asked for (MouseMode) and, where it asked for them, sends
// it evs as SGR mouse reports (shellpane.MouseReports: a motion only where it asked for motion), in one write. A
// program that asked for none gets nothing; evs empty reads the mode alone. A pane that is gone is NotFound.
type PaneMouser interface {
	Mouse(ctx context.Context, pane string, evs []MouseEvent) (MouseMode, error)
}

// MouseEvent is one mouse event on a pane's cell (Col, Row: 1-based): Button 0 (left), 1 (middle) or 2 (right)
// pressed (Press), released, or moved while held (Motion); or, with Wheel set, the wheel turned Wheel rows there (< 0
// up, > 0 down; Button and the rest unused). Alt and Ctrl are the modifiers held with it.
type MouseEvent struct {
	Button        int
	Press, Motion bool
	Wheel         int
	Col, Row      int
	Alt, Ctrl     bool
}

// MouseMode is which mouse reports a pane's program takes: On, SGR mouse reports of presses and releases; Motion,
// moves with a button held too.
type MouseMode struct{ On, Motion bool }

// ScrollWatcher is a PaneScroller that says where the pane's view is: WatchScroll sends how many rows above the bottom
// it shows now (0: the live screen), then each change the terminal reports (herdr's for a scroll in its own window;
// none for a Scroll, whose answer says it), until ctx ends or the watch is lost (the channel then closes). A program
// that scrolls its own content is always at 0: the terminal does not know where it is.
type ScrollWatcher interface {
	WatchScroll(ctx context.Context, pane string) (<-chan int, error)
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
