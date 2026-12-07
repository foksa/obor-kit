package hc

import (
	"bufio"
	"context"
	"encoding/binary"
	"net"
	"sync"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
)

var _ port.PaneSizer = (*Client)(nil)

// Fit holds the terminal at cols×rows (port.PaneSizer): a viewer of that size (terminal.attach without observe, on a
// framed connection of its own). hc sizes a terminal by its viewers, the last to attach setting the size, so the
// owner's window shows the terminal at this size too while it is held. The viewer never types: its DATA is only
// credited back. Resize is a RESIZE frame on its channel; Release sends the size back as a RESIZE and detaches (CLOSE),
// after which the terminal takes the remaining viewer's size, or the core's headless size when none is left.
func (cl *Client) Fit(ctx context.Context, pane string, cols, rows int) (port.PaneFit, error) {
	rec, err := cl.live(ctx, pane)
	if err != nil {
		return nil, err
	}
	c, err := cl.dial(ctx, "terminal.attach")
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(shellpane.Timeout(cl.Timeout)))
	r := bufio.NewReaderSize(c, 1<<16)
	ch, err := attachFramed(ctx, c, r, map[string]any{"terminal": rec.Address, "cols": cols, "rows": rows})
	if err != nil {
		c.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	f := &viewerFit{c: c, ch: ch}
	go f.drain(r)
	return f, nil
}

// viewerFit is one sizing viewer: its connection and channel; mu orders its frames (the drain's credits, the
// resizes).
type viewerFit struct {
	c  net.Conn
	ch uint32
	mu sync.Mutex
}

// frame writes one frame on the viewer's channel.
func (f *viewerFit) frame(kind byte, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return writeFrame(f.c, f.ch, kind, payload)
}

// drain credits back every DATA of the channel until the connection ends, so the core never holds the terminal's
// output for this viewer.
func (f *viewerFit) drain(r *bufio.Reader) {
	for {
		ch, kind, payload, err := readFrame(r)
		if err != nil {
			return
		}
		if ch != f.ch || kind != frameData {
			continue
		}
		credit := make([]byte, 4)
		binary.LittleEndian.PutUint32(credit, uint32(len(payload)))
		if f.frame(frameCredit, credit) != nil {
			return
		}
	}
}

// Resize is a RESIZE frame of cols×rows on the viewer's channel.
func (f *viewerFit) Resize(ctx context.Context, cols, rows int) error {
	p := make([]byte, 4)
	binary.LittleEndian.PutUint16(p[0:], uint16(cols))
	binary.LittleEndian.PutUint16(p[2:], uint16(rows))
	if err := f.frame(frameResize, p); err != nil {
		return connError(ctx, "terminal.attach", err)
	}
	return nil
}

// Release sends cols×rows, then detaches the viewer and closes its connection.
func (f *viewerFit) Release(ctx context.Context, cols, rows int) error {
	err := f.Resize(ctx, cols, rows)
	_ = f.frame(frameClose, nil)
	f.c.Close()
	return err
}
