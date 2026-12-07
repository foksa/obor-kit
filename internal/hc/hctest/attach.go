package hctest

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"obor/internal/hc"
)

// attach.go: the core's framed mode (hc's schema/README.md), written apart from the client's: after a hello with
// framed, every message is a frame [channel u32 LE][kind u8][len u32 LE][payload], JSON-RPC as DATA on channel 0.
// terminal.attach opens a channel on which the core sends the terminal's screen as its first paint, then what Output
// writes; the viewer's CREDIT frames are counted (Credited), a typing viewer's DATA is typed into the terminal
// (Typed), and its CLOSE detaches it.

const (
	kindData   byte = 0
	kindCredit byte = 1
	kindClose  byte = 2
	kindResize byte = 3
)

// attachment is one viewer's channel on a connection, attached to a terminal.
type attachment struct {
	k        *conn
	ch       uint32
	terminal string
	observe  bool
	credited int
}

// sized logs a viewer's size of terminal (Sized): its attach of a size, its RESIZE, its CLOSE.
func (c *Core) sized(terminal, line string) {
	if c.sizes == nil {
		c.sizes = map[string][]string{}
	}
	c.sizes[terminal] = append(c.sizes[terminal], line)
}

// Sized is what the sizing viewers (attaches without observe) did to terminal's size, in order: "attach 44x20",
// "resize 50x20", "close".
func (c *Core) Sized(terminal string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.sizes[terminal]...)
}

// frame writes one frame on k under its lock.
func (k *conn) frame(ch uint32, kind byte, payload []byte) error {
	b := make([]byte, 9, 9+len(payload))
	binary.LittleEndian.PutUint32(b[0:], ch)
	b[4] = kind
	binary.LittleEndian.PutUint32(b[5:], uint32(len(payload)))
	k.mu.Lock()
	defer k.mu.Unlock()
	_, err := k.Write(append(b, payload...))
	return err
}

// serveFramed answers k's frames until it closes: JSON-RPC on channel 0 (terminal.attach opens a channel, any other
// method is answered as in line mode), CREDIT and CLOSE on an attachment's channel.
func (c *Core) serveFramed(k *conn, r io.Reader) {
	defer c.detach(k)
	var next uint32 = 1
	for {
		var h [9]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return
		}
		ch, kind := binary.LittleEndian.Uint32(h[0:]), h[4]
		payload := make([]byte, binary.LittleEndian.Uint32(h[5:]))
		if _, err := io.ReadFull(r, payload); err != nil {
			return
		}
		if ch != 0 {
			c.channelFrame(k, ch, kind, payload)
			continue
		}
		var req struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if kind != kindData || json.Unmarshal(payload, &req) != nil {
			continue
		}
		if req.Method == "terminal.attach" {
			c.attach(k, next, req.ID, req.Params)
			next++
			continue
		}
		result, errKind, msg := c.answer(k, req.Method, req.Params)
		_ = k.frame(0, kindData, reply(req.ID, result, errKind, msg))
	}
}

// reply is one JSON-RPC answer: result, or the error of data.kind errKind.
func reply(id int, result any, errKind, msg string) []byte {
	out := map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
	if errKind != "" {
		out = map[string]any{"jsonrpc": "2.0", "id": id,
			"error": map[string]any{"code": -32000, "message": msg, "data": map[string]any{"kind": errKind}}}
	}
	b, _ := json.Marshal(out)
	return b
}

// attach answers terminal.attach on channel ch: the channel and the terminal, then the screen as the first paint.
func (c *Core) attach(k *conn, ch uint32, id int, raw json.RawMessage) {
	var p struct {
		Terminal string `json:"terminal"`
		Observe  bool   `json:"observe"`
		Cols     int    `json:"cols"`
		Rows     int    `json:"rows"`
	}
	_ = json.Unmarshal(raw, &p)
	c.mu.Lock()
	c.requests = append(c.requests, "terminal.attach")
	if kind := c.fails["terminal.attach"]; kind != "" {
		c.mu.Unlock()
		_ = k.frame(0, kindData, reply(id, nil, kind, "terminal.attach failed ("+kind+")"))
		return
	}
	i := slices.IndexFunc(c.recs, func(r hc.Record) bool { return r.Address == p.Terminal && r.State == "live" })
	if i < 0 {
		c.mu.Unlock()
		_ = k.frame(0, kindData, reply(id, nil, "not_found", "no terminal "+p.Terminal))
		return
	}
	rec, screen := c.recs[i], c.screens[p.Terminal]
	c.attached = append(c.attached, &attachment{k: k, ch: ch, terminal: p.Terminal, observe: p.Observe})
	if !p.Observe {
		c.sized(p.Terminal, fmt.Sprintf("attach %dx%d", p.Cols, p.Rows))
	}
	c.mu.Unlock()
	_ = k.frame(0, kindData, reply(id, map[string]any{"channel": ch, "terminal": rec, "resize_notifications": true,
		"automatic_input": false}, "", ""))
	_ = k.frame(ch, kindData, []byte(screen))
}

// channelFrame is a viewer's frame on its channel: CREDIT counted, a typing viewer's DATA typed (the terminal's unsent
// input, as a person's keys), CLOSE answered with an empty CLOSE and detached.
func (c *Core) channelFrame(k *conn, ch uint32, kind byte, payload []byte) {
	c.mu.Lock()
	i := slices.IndexFunc(c.attached, func(a *attachment) bool { return a.k == k && a.ch == ch })
	if i < 0 {
		c.mu.Unlock()
		return
	}
	a := c.attached[i]
	switch kind {
	case kindData:
		if !a.observe {
			c.shell.input[a.terminal] += string(payload)
			c.shell.typed[a.terminal] = append(c.shell.typed[a.terminal], string(payload))
		}
		c.mu.Unlock()
	case kindCredit:
		if len(payload) == 4 {
			a.credited += int(binary.LittleEndian.Uint32(payload))
		}
		c.mu.Unlock()
	case kindResize:
		if !a.observe && len(payload) == 4 {
			c.sized(a.terminal, fmt.Sprintf("resize %dx%d", binary.LittleEndian.Uint16(payload[0:]),
				binary.LittleEndian.Uint16(payload[2:])))
		}
		c.mu.Unlock()
	case kindClose:
		if !a.observe {
			c.sized(a.terminal, "close")
		}
		c.attached = slices.Delete(c.attached, i, i+1)
		c.mu.Unlock()
		_ = k.frame(ch, kindClose, nil)
	default:
		c.mu.Unlock()
	}
}

// detach drops k's attachments (its connection closed).
func (c *Core) detach(k *conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.attached = slices.DeleteFunc(c.attached, func(a *attachment) bool { return a.k == k })
}

// viewers is the attachments of terminal.
func (c *Core) viewers(terminal string) []*attachment {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*attachment
	for _, a := range c.attached {
		if a.terminal == terminal {
			out = append(out, a)
		}
	}
	return out
}

// Output sends b to every viewer of terminal as its program's output (DATA on each channel).
func (c *Core) Output(terminal string, b []byte) {
	for _, a := range c.viewers(terminal) {
		_ = a.k.frame(a.ch, kindData, b)
	}
}

// Resize says terminal's new size to every viewer (RESIZE).
func (c *Core) Resize(terminal string, cols, rows int) {
	p := make([]byte, 4)
	binary.LittleEndian.PutUint16(p[0:], uint16(cols))
	binary.LittleEndian.PutUint16(p[2:], uint16(rows))
	for _, a := range c.viewers(terminal) {
		_ = a.k.frame(a.ch, kindResize, p)
	}
}

// Lost ends every viewer's stream of terminal as hc does when it is lost: CLOSE with a JSON reason.
func (c *Core) Lost(terminal string) {
	for _, a := range c.viewers(terminal) {
		_ = a.k.frame(a.ch, kindClose, []byte(`{"reason":"lost"}`))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.attached = slices.DeleteFunc(c.attached, func(a *attachment) bool { return a.terminal == terminal })
}

// Viewers is how many viewers terminal has, and whether each is an observer.
func (c *Core) Viewers(terminal string) (n int, observers bool) {
	vs := c.viewers(terminal)
	observers = len(vs) > 0
	for _, a := range vs {
		observers = observers && a.observe
	}
	return len(vs), observers
}

// Credited is the bytes terminal's viewers have credited back, in all.
func (c *Core) Credited(terminal string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, a := range c.attached {
		if a.terminal == terminal {
			n += a.credited
		}
	}
	return n
}
