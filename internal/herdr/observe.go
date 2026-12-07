package herdr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"obor/internal/app/port"
	"obor/internal/linestream"
	"obor/internal/project"
)

var _ port.PaneStreamer = (*Socket)(nil)

// Attach is the pane's raw stream (port.PaneStreamer): `herdr terminal session observe <pane>`, herdr's read-only
// terminal stream (it takes no input and never resizes the pane), its server the socket's (HERDR_SOCKET_PATH), sized
// as the pane is (paneSize: the observer draws at its own size, 120x40 unless told, with scrollback in the rows the
// pane does not have). It prints one JSON record per line: terminal.frame records of base64 ANSI bytes, the first a
// full frame of the screen with its size (width, height), then increments, and terminal.closed when herdr ends the
// stream. Each frame is a chunk; a full one is a repaint with the size it carries, but a later full frame of the same
// size is an increment (repaintOnce). Each Attach runs its own observer, so it starts with a full frame. A pane
// pane.layout does not know is NotFound before any observer; the stream ends at terminal.closed or when the observer
// exits (its stderr's line).
func (s *Socket) Attach(ctx context.Context, pane string) (*port.PaneStream, error) {
	return s.AttachAt(ctx, pane, 0, 0)
}

var _ port.SizedStreamer = (*Socket)(nil)

// AttachAt is Attach with the observer drawn at cols×rows (port.SizedStreamer): the size a control session holds the
// pane at (Fit), which the layout's rect does not show. 0, 0: the pane's size from its rect, as Attach.
func (s *Socket) AttachAt(ctx context.Context, pane string, cols, rows int) (*port.PaneStream, error) {
	pc, pr, err := s.paneSize(ctx, pane)
	if err != nil {
		return nil, err
	}
	if cols <= 0 || rows <= 0 {
		cols, rows = pc, pr
	}
	ctx, cancel := context.WithCancel(ctx)
	src, err := s.observe(ctx, pane, cols, rows)
	if err != nil {
		cancel()
		return nil, err
	}
	r := bufio.NewReaderSize(src, 1<<20)
	ls := linestream.Start[port.Chunk](ctx, cancel, func() ([]byte, error) { return r.ReadBytes('\n') }, 64,
		&Error{Kind: Unavailable, Op: "terminal session observe", Msg: "closed"})
	var size [2]int
	ls.Run(linestream.Rules[port.Chunk]{
		Apply: func(line []byte) ([]port.Chunk, error) {
			cs, err := frameChunk(line)
			for i, c := range cs {
				cs[i], size = repaintOnce(c, size)
			}
			return cs, err
		},
		End: func(err error) error {
			msg := "the observer ended"
			if c, ok := src.(interface{ Stderr() string }); ok {
				if l := project.FirstLine(strings.TrimSpace(c.Stderr())); l != "" {
					msg += ": " + l
				}
			}
			if strings.Contains(msg, "not found") {
				return &Error{Kind: NotFound, Op: "terminal session observe", Msg: msg}
			}
			return &Error{Kind: Unavailable, Op: "terminal session observe", Msg: msg}
		},
	})
	return &port.PaneStream{C: ls.C(), Err: ls.Err, Close: ls.Close}, nil
}

// frame is one record `terminal session observe` prints.
type frame struct {
	Type   string `json:"type"`
	Bytes  string `json:"bytes"` // base64 ANSI
	Full   bool   `json:"full"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// frameChunk is one observer line as the stream's chunk: a terminal.frame's bytes (a full one a repaint with its
// size), nothing for another record, the stream's end at terminal.closed.
func frameChunk(line []byte) ([]port.Chunk, error) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil, nil
	}
	var f frame
	if err := json.Unmarshal(line, &f); err != nil {
		return nil, &Error{Op: "terminal session observe", Msg: "unreadable record: " + project.FirstLine(string(line))}
	}
	switch f.Type {
	case "terminal.closed":
		return nil, &Error{Kind: Unavailable, Op: "terminal session observe", Msg: "herdr closed the stream"}
	case "terminal.frame":
	default:
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(f.Bytes)
	if err != nil {
		return nil, &Error{Op: "terminal session observe", Msg: "a frame's bytes are no base64: " + err.Error()}
	}
	c := port.Chunk{Data: data}
	if f.Full {
		c.Repaint, c.Cols, c.Rows = true, f.Width, f.Height
	}
	return []port.Chunk{c}, nil
}

// repaintOnce is the observer's chunk c as the stream sends it, size the size of its last full frame: a full frame is
// a repaint only at the stream's first or at a new size. herdr's observer sends a full frame again now and then at the
// same size, every row drawn at its own place: a repaint there would reset the viewer's terminal and drop the
// scrollback it replayed before the first paint, so it goes as an increment.
func repaintOnce(c port.Chunk, size [2]int) (port.Chunk, [2]int) {
	if !c.Repaint {
		return c, size
	}
	if now := [2]int{c.Cols, c.Rows}; now != size {
		return c, now
	}
	return port.Chunk{Data: c.Data}, size
}

// paneSize is pane's size in cells as its program sees it: its pane.layout rect less herdr's border, which is
// pane.get's scroll.viewport_rows' rows short of the rect's height and as wide on each side (a 97x23 rect in a split
// holds 95x21 cells; a pane alone in its tab has no border, its 195x45 rect all cells). 0, 0: the layout gives the
// pane no size (the observer's own then). herdr's schema leaves scroll out of pane.get at will: with no viewport rows
// the border is the layout's, none for a pane alone in it, one cell on each side in a split.
func (s *Socket) paneSize(ctx context.Context, pane string) (cols, rows int, err error) {
	rects, err := s.Layout(ctx, pane)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range rects {
		if r.Pane != pane || r.W <= 2 || r.H <= 2 {
			continue
		}
		var a struct {
			Pane *struct {
				Scroll struct {
					Rows int `json:"viewport_rows"`
				} `json:"scroll"`
			} `json:"pane"`
		}
		if err := s.call(ctx, 0, &a, "pane.get", map[string]any{"pane_id": pane}); err != nil {
			return 0, 0, err
		}
		border := 2
		switch {
		case a.Pane != nil && a.Pane.Scroll.Rows > 0 && a.Pane.Scroll.Rows <= r.H:
			border = r.H - a.Pane.Scroll.Rows
		case len(rects) == 1:
			border = 0
		}
		return r.W - border, r.H - border, nil
	}
	return 0, 0, nil
}

// observe is the observer's output: s.Observe's when set (a test's records), else `herdr terminal session observe
// <pane> [--cols <cols> --rows <rows>]` run against the socket's server, ended with ctx. The pane goes first: herdr
// 0.x's parser refuses the options before it (`--cols 95` an unknown option 95, `--cols=95 --rows=21` the second).
func (s *Socket) observe(ctx context.Context, pane string, cols, rows int) (io.Reader, error) {
	if s.Observe != nil {
		return s.Observe(ctx, pane, cols, rows)
	}
	bin, err := exec.LookPath("herdr")
	if err != nil {
		return nil, &Error{Kind: Unavailable, Op: "terminal session observe", Msg: "herdr is not on PATH"}
	}
	args := []string{"terminal", "session", "observe", pane}
	if cols > 0 && rows > 0 {
		args = append(args, "--cols", strconv.Itoa(cols), "--rows", strconv.Itoa(rows))
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "HERDR_SOCKET_PATH="+s.Path)
	out := &observer{}
	cmd.Stderr = &out.stderr
	pr, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &Error{Kind: Unavailable, Op: "terminal session observe", Msg: err.Error()}
	}
	if err := cmd.Start(); err != nil {
		return nil, &Error{Kind: Unavailable, Op: "terminal session observe", Msg: "herdr did not start: " + err.Error()}
	}
	out.r, out.wait = pr, cmd.Wait
	return out, nil
}

// observer is a running observer's stdout; at its end the process is waited for, so its stderr is whole.
type observer struct {
	r      io.Reader
	wait   func() error
	stderr bytes.Buffer
	waited bool
}

func (o *observer) Read(p []byte) (int, error) {
	n, err := o.r.Read(p)
	if err != nil && !o.waited {
		o.waited = true
		_ = o.wait()
	}
	return n, err
}

// Stderr is what the observer wrote to stderr: whole once Read returned its end.
func (o *observer) Stderr() string { return o.stderr.String() }
