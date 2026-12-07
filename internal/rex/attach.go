package rex

import (
	"context"
	"strings"
	"sync"
	"time"

	"obor/internal/app/port"
)

var _ port.PaneStreamer = (*Client)(nil)

// AttachPoll is how often Attach reads the block's screen again; AttachSizeEvery how many of those reads go by between
// two reads of its size.
const (
	AttachPoll      = 250 * time.Millisecond
	AttachSizeEvery = 8
)

// vtArgs is the format method's vt read of a whole screen to replay: its escape sequences with the cursor, the modes
// that differ from their defaults and the style at the cursor.
type vtArgs struct {
	formatArgs
	Cursor bool `json:"extra_cursor"`
	Modes  bool `json:"extra_modes"`
	Style  bool `json:"extra_style"`
}

// Attach is the block's stream (port.PaneStreamer), read by polling: Rex's own stream of a block (data.connect's
// rex.data.terminal.v1, `rex block stream`) is not described anywhere obor can read, and its CLI does not implement
// it. The first paint is the format method's vt read (the screen and its scrollback as escape sequences, with the
// cursor and modes) with the block's size (the size method); every AttachPoll the screen is read again and sent as a
// repaint when it changed, the size every AttachSizeEvery reads, sent when it changed. A failed read ends the stream
// (the block gone: NotFound).
func (cl *Client) Attach(ctx context.Context, pane string) (*port.PaneStream, error) {
	a, err := cl.find(ctx, pane)
	if err != nil {
		return nil, err
	}
	read := func(ctx context.Context, sized bool) (paint, error) {
		var p paint
		if sized {
			var sz struct {
				Columns int `json:"columns"`
				Rows    int `json:"rows"`
			}
			if err := cl.call(ctx, &sz, Terminal+".size", blockParams(a.Session, pane, nil)); err != nil {
				return paint{}, err
			}
			p.cols, p.rows = sz.Columns, sz.Rows
		}
		vt, err := cl.content(ctx, a.Session, pane, vtArgs{formatArgs: formatArgs{Format: port.FormatVT}, Cursor: true,
			Modes: true, Style: true})
		if err != nil {
			return paint{}, err
		}
		p.screen = vt
		return p, nil
	}
	return polled(ctx, AttachPoll, AttachSizeEvery, read), nil
}

// paint is one read of a block: its screen as escape sequences, and its size when the read asked for it.
type paint struct {
	screen     string
	cols, rows int
}

// polled is a stream made by reading the screen every `every` (read; sized every sizeEvery reads, the first among
// them): the first read is the first paint, a repaint with its size; a later one is a repaint when its screen changed,
// and carries the size when that changed. The screen's line feeds are sent as CR LF: Rex ends each line with a bare
// LF, which a terminal replays as a move down that keeps the column. The first failed read ends the stream with its
// error.
func polled(ctx context.Context, every time.Duration, sizeEvery int, read func(ctx context.Context, sized bool) (paint, error)) *port.PaneStream {
	ctx, cancel := context.WithCancel(ctx)
	out := make(chan port.Chunk, 4)
	var mu sync.Mutex
	var end error
	stop := func(err error) {
		mu.Lock()
		if end == nil {
			end = err
		}
		mu.Unlock()
		cancel()
	}
	go func() {
		defer close(out)
		var last paint
		t := time.NewTicker(every)
		defer t.Stop()
		for n := 0; ; n++ {
			p, err := read(ctx, n%sizeEvery == 0)
			if err != nil {
				if ctx.Err() == nil {
					stop(err)
				}
				return
			}
			c := port.Chunk{}
			if n == 0 || p.screen != last.screen {
				c.Data, c.Repaint = []byte(strings.ReplaceAll(p.screen, "\n", "\r\n")), true
				last.screen = p.screen
			}
			if p.cols > 0 && (p.cols != last.cols || p.rows != last.rows) {
				c.Cols, c.Rows = p.cols, p.rows
				last.cols, last.rows = p.cols, p.rows
			}
			if c.Repaint || c.Cols > 0 {
				select {
				case out <- c:
				case <-ctx.Done():
					return
				}
			}
			select {
			case <-t.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	errOf := func() error {
		mu.Lock()
		defer mu.Unlock()
		return end
	}
	return &port.PaneStream{C: out, Err: errOf, Close: func() { stop(&Error{Op: "attach", Msg: "closed", down: true}) }}
}
