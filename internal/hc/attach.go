package hc

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
	"obor/internal/linestream"
	"obor/internal/project"
)

var _ port.PaneStreamer = (*Client)(nil)

// The kinds of a frame on a framed connection (hc's schema/README.md): DATA (on channel 0 one JSON-RPC message, on a
// stream's channel its bytes), CREDIT (u32 LE: bytes the receiver consumed), CLOSE (the channel is over; from the core
// a JSON reason) and RESIZE (u16 LE cols, u16 LE rows; core → observer the new size, viewer → core the viewer's).
const (
	frameData   byte = 0
	frameCredit byte = 1
	frameClose  byte = 2
	frameResize byte = 3
)

// frameMax is the largest payload hc sends in one frame (16 MiB).
const frameMax = 16 << 20

// writeFrame writes one frame: [channel u32 LE][kind u8][len u32 LE][payload].
func writeFrame(w io.Writer, ch uint32, kind byte, payload []byte) error {
	b := make([]byte, 9, 9+len(payload))
	binary.LittleEndian.PutUint32(b[0:], ch)
	b[4] = kind
	binary.LittleEndian.PutUint32(b[5:], uint32(len(payload)))
	_, err := w.Write(append(b, payload...))
	return err
}

// readFrame reads one frame.
func readFrame(r io.Reader) (ch uint32, kind byte, payload []byte, err error) {
	var h [9]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, 0, nil, err
	}
	n := binary.LittleEndian.Uint32(h[5:])
	if n > frameMax {
		return 0, 0, nil, fmt.Errorf("a frame of %d bytes, over hc's %d", n, frameMax)
	}
	payload = make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, 0, nil, err
	}
	return binary.LittleEndian.Uint32(h[0:]), h[4], payload, nil
}

// Attach is the terminal's raw stream (port.PaneStreamer): terminal.attach as an observer (observe: it never types or
// resizes) on a framed connection, sized as the terminal is (terminal.get's cols and rows), with resize_notifications
// so the core says a new size before its repaint. Its channel carries the first paint (the screen, its status and
// title), then the program's output; each DATA is a chunk (the first a repaint with the size), each RESIZE a chunk of
// the new size, and each DATA's bytes are credited back as they are passed on. The stream ends at the core's CLOSE
// (the terminal ended or was lost: reattach after it restarted) or when the connection goes; Close detaches.
func (cl *Client) Attach(ctx context.Context, pane string) (*port.PaneStream, error) {
	rec, err := cl.live(ctx, pane)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	fail := func(err error) (*port.PaneStream, error) {
		cancel()
		return nil, err
	}
	c, err := cl.dial(ctx, "terminal.attach")
	if err != nil {
		return fail(err)
	}
	context.AfterFunc(ctx, func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(shellpane.Timeout(cl.Timeout)))
	r := bufio.NewReaderSize(c, 1<<20)
	ch, err := attachFramed(ctx, c, r, map[string]any{"terminal": rec.Address, "cols": rec.Cols, "rows": rec.Rows,
		"observe": true, "resize_notifications": true})
	if err != nil {
		return fail(err)
	}
	_ = c.SetDeadline(time.Time{})
	a := &attached{c: c, ch: ch, cols: rec.Cols, rows: rec.Rows, first: true}
	ls := linestream.Start[port.Chunk](ctx, cancel, func() ([]byte, error) { return a.read(r) }, 64,
		&Error{Op: "terminal.attach", Msg: "closed", down: true})
	ls.Run(linestream.Rules[port.Chunk]{
		Apply: a.apply,
		End:   func(err error) error { return connError(ctx, "terminal.attach", err) },
	})
	detach := func() {
		_ = writeFrame(c, ch, frameClose, nil)
		ls.Close()
	}
	return &port.PaneStream{C: ls.C(), Err: ls.Err, Close: detach}, nil
}

// attachFramed is the attach's handshake on c: hello with framed, then terminal.attach with params as DATA on channel
// 0; the stream's channel.
func attachFramed(ctx context.Context, c net.Conn, r *bufio.Reader, params map[string]any) (uint32, error) {
	s := &session{c: c, r: r}
	if err := s.call(ctx, "hello", map[string]any{"generation": Generation, "framed": true}, &s.hello); err != nil {
		return 0, err
	}
	if err := checkHello(s.hello); err != nil {
		return 0, err
	}
	req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "terminal.attach", "params": params})
	if err := writeFrame(c, 0, frameData, req); err != nil {
		return 0, connError(ctx, "terminal.attach", err)
	}
	for {
		ch, kind, payload, err := readFrame(r)
		if err != nil {
			e := connError(ctx, "terminal.attach", err)
			e.sent = true
			return 0, e
		}
		if ch != 0 || kind != frameData {
			continue
		}
		var l line
		if err := json.Unmarshal(payload, &l); err != nil {
			return 0, &Error{Op: "terminal.attach", Msg: "unreadable answer: " + project.FirstLine(string(payload))}
		}
		if l.ID == nil || *l.ID != 1 {
			continue
		}
		if l.Error != nil {
			kind := l.Error.Data.Kind
			if kind == "" {
				kind = "code " + strconv.Itoa(l.Error.Code)
			}
			return 0, &Error{Op: "terminal.attach", Kind: kind, Msg: l.Error.Message}
		}
		var res struct {
			Channel *uint32 `json:"channel"`
		}
		if err := json.Unmarshal(l.Result, &res); err != nil || res.Channel == nil {
			return 0, &Error{Op: "terminal.attach", Msg: "no channel in the answer"}
		}
		return *res.Channel, nil
	}
}

// attached is one attach's stream: its channel, the size the core last said and whether the first paint is still to
// come.
type attached struct {
	c          net.Conn
	ch         uint32
	cols, rows int
	first      bool
}

// read is the next frame of the stream's channel, its kind byte before its payload (frames of other channels are
// skipped).
func (a *attached) read(r *bufio.Reader) ([]byte, error) {
	for {
		ch, kind, payload, err := readFrame(r)
		if err != nil {
			return nil, err
		}
		if ch == a.ch {
			return append([]byte{kind}, payload...), nil
		}
	}
}

// apply is one frame of the channel as chunks: DATA its bytes (credited back; the first paint a repaint with the
// size), RESIZE the new size, CLOSE the stream's end with the core's reason.
func (a *attached) apply(f []byte) ([]port.Chunk, error) {
	kind, payload := f[0], f[1:]
	switch kind {
	case frameData:
		credit := make([]byte, 4)
		binary.LittleEndian.PutUint32(credit, uint32(len(payload)))
		_ = writeFrame(a.c, a.ch, frameCredit, credit)
		c := port.Chunk{Data: payload}
		if a.first {
			a.first = false
			c.Repaint, c.Cols, c.Rows = true, a.cols, a.rows
		}
		return []port.Chunk{c}, nil
	case frameResize:
		if len(payload) < 4 {
			return nil, nil
		}
		a.cols, a.rows = int(binary.LittleEndian.Uint16(payload[0:])), int(binary.LittleEndian.Uint16(payload[2:]))
		if a.first {
			return nil, nil // the first paint carries it
		}
		return []port.Chunk{{Cols: a.cols, Rows: a.rows}}, nil
	case frameClose:
		msg := "the core closed the stream"
		if len(payload) > 0 {
			msg += ": " + project.FirstLine(string(payload))
		}
		return nil, &Error{Op: "terminal.attach", Msg: msg, down: true}
	}
	return nil, nil
}
