package web

// term.go: the terminal view's WebSocket, GET /api/v1/agent/term?project=<name>&agent=<name>. It relays the agent's
// pane as the terminal draws it (the terminal's raw stream, port.PaneStreamer: a first paint, then live bytes) and
// types what the page sends into the pane through the terminal's own send path (SendKeys and Write: the keys a
// terminal emulator's input encodes, the text between them, and a paste as one text with its newlines). It is a
// write, so it is taken as the other agent writes are: only from the page itself (sameOrigin's Origin check; a page
// on another origin can open a WebSocket) and only while the project's web.control is on (disabled, 403). Each
// connection is one stream: a page that lost it connects again and gets a fresh first paint.
//
// The server's messages: a text message {"type":"paint","repaint":bool,"cols":n,"rows":n} before bytes that redraw the
// whole screen (repaint: the page resets its terminal first) or come with a new size (0: unchanged), a binary message
// of the pane's bytes, and {"type":"end","error":"..."} when the stream ended, before the close. The page's messages,
// text or binary, are the bytes its terminal emulator encoded for what was typed or pasted; a refused write is
// {"type":"error","error":"..."}, and the connection stays. web.control is read again before each message: off, or a
// config that does not load, and the message is refused, nothing typed, with an end message and the close.
//
// Fit (fit.go): first after the upgrade, and again each time the view's Fit changes, the server sends
// {"type":"fit","can":bool,"on":bool,"cols":n,"rows":n,"note":"...","error":"..."}: whether the terminal can size the
// pane alone, whether this view's Fit is on, the size the pane is held at, the toggle's line, and why the Fit ended or
// was refused. The page's text message {"type":"fit","cols":n,"rows":n} holds the pane at that size,
// {"type":"unfit"} gives it its size back, and {"type":"restore"} (Restore, on a view of a pane another view fitted)
// releases whichever view's Fit holds the pane, as `obor fit off` does (fitoff.go); the page sends typed bytes as
// binary messages.
//
// Shift+Enter: a terminal emulator's Enter, shifted or not, is a CR in the legacy keyboard mode, a submit. The page
// sends Shift+Enter (and its key bar's newline key) as the text message {"type":"newline"}, typed as port.KeyNewline:
// the key each terminal adapter maps to the new line an agent's input takes without sending it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/terminal"
)

// termPath is the terminal view's WebSocket: gzipHandler never wraps it (the connection is hijacked).
const termPath = "/api/v1/agent/term"

// TermPane is an agent's pane as the terminal view holds it: its raw stream, and the control that types into it. Size
// holds the pane at a size for Fit (nil: the terminal cannot size one pane alone) and Fit is the toggle's line, what a
// Fit moves beyond the pane (terminal.Descriptor.Fit). AttachAt opens the pane's stream again drawn at cols×rows (0, 0:
// the pane's own size), for a stream drawn at a size of its own (port.SizedStreamer; nil: the stream follows the
// pane's size itself and is kept).
type TermPane struct {
	Pane     string
	Stream   *port.PaneStream
	Control  port.PaneControl
	Size     port.PaneSizer
	Fit      string
	AttachAt func(ctx context.Context, cols, rows int) (*port.PaneStream, error)
}

// termMsg is a text message the server sends.
type termMsg struct {
	Type    string `json:"type"`
	Repaint bool   `json:"repaint,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Error   string `json:"error,omitempty"`
}

// termAPI is the terminal view's WebSocket. Before the upgrade, as an HTTP refusal: a request that is no WebSocket
// handshake (bad_request), an Origin that is not the page's (403), no project or agent, web.control off (disabled,
// 403), a config that does not load or no terminal stream (unreadable), and the pane's refusals as the screen read
// gives them (no_agent, not_identified, unreadable).
func (s *Server) termAPI(w http.ResponseWriter, r *http.Request) {
	if !wsUpgrade(r) {
		refuseV1(w, http.StatusBadRequest, codeBadRequest, termPath+" is a WebSocket: open it with Upgrade: websocket")
		return
	}
	if o := r.Header.Get("Origin"); o != "http://"+r.Host {
		fail(w, http.StatusForbidden, "Origin "+strconv.Quote(o)+" is not this page's (http://"+r.Host+")")
		return
	}
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	agent := r.URL.Query().Get("agent")
	if agent == "" {
		refuseV1(w, http.StatusBadRequest, wire.PromptNoAgent, "missing agent")
		return
	}
	cfg, err := config.Load(p.Root)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, fmt.Sprintf("%s: %v", p.Name, err))
		return
	}
	if !cfg.WebControlOn() {
		refuseV1(w, http.StatusForbidden, wire.Disabled, fmt.Sprintf("term: obor web may not type into %s while "+
			`web.control is off (set web.control: "on" in .obor/config.json)`, agent))
		return
	}
	if s.Term == nil {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, "obor web has no terminal stream")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tp, err := s.Term(ctx, p.Root, agent)
	if err != nil {
		refuseScreen(w, err)
		return
	}
	ws, err := wsAccept(w, r)
	if err != nil {
		tp.Stream.Close()
		refuseV1(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	key := fitKey(p.Root, tp.Pane)
	v, held := s.fits.join(p.Root, tp.Pane, agent)
	s.record(p.Root)
	defer s.fits.leave(key, v)
	c := &termConn{ws: ws, tp: tp, stream: tp.Stream}
	defer func() { c.stream.Close() }()
	if held != ([2]int{}) && !c.reattach(ctx, held) {
		return
	}
	c.sendFit(fitEvent{})
	go func() {
		defer cancel()
		in := &termInput{c: tp.Control, pane: tp.Pane}
		for {
			op, msg, err := ws.read()
			if err != nil {
				return
			}
			pasteMax, refused := termControl(p.Root, p.Name, agent)
			if refused != "" {
				b, _ := json.Marshal(termMsg{Type: "end", Error: refused})
				_ = ws.write(wsText, b)
				return
			}
			f, ctl := ctlOf(op, msg)
			switch {
			case ctl && f.Type == "newline":
				err = tp.Control.SendKeys(ctx, tp.Pane, port.KeyNewline)
			case ctl:
				if err := s.termFit(key, v, c, f); err != nil {
					e := s.fits.state(key, v)
					e.Why = err.Error()
					c.sendFit(e)
				}
				continue
			default:
				err = in.typeMsg(ctx, msg, pasteMax)
			}
			if err != nil {
				b, _ := json.Marshal(termMsg{Type: "error", Error: err.Error()})
				_ = ws.write(wsText, b)
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			ws.close(1000, "")
			return
		case e := <-v.ev:
			c.sendFit(e)
			if !c.reattach(ctx, [2]int{e.Cols, e.Rows}) {
				return
			}
		case ch, ok := <-c.stream.C:
			if !ok {
				why := "the stream ended"
				if err := c.stream.Err(); err != nil {
					why = err.Error()
				}
				b, _ := json.Marshal(termMsg{Type: "end", Error: why})
				_ = ws.write(wsText, b)
				ws.close(1000, "")
				return
			}
			if ch.Cols > 0 {
				c.setSize(ch.Cols, ch.Rows)
			}
			if ch.Repaint || ch.Cols > 0 {
				b, _ := json.Marshal(termMsg{Type: "paint", Repaint: ch.Repaint, Cols: ch.Cols, Rows: ch.Rows})
				if ws.write(wsText, b) != nil {
					return
				}
			}
			if len(ch.Data) > 0 && ws.write(wsBinary, ch.Data) != nil {
				return
			}
		}
	}
}

// termConn is one terminal view's connection: its WebSocket, its pane, the stream it relays now (opened again when
// the held size changes, TermPane.AttachAt), the size that stream drew at and the size the stream says the pane has.
type termConn struct {
	ws     *wsConn
	tp     TermPane
	stream *port.PaneStream
	drawn  [2]int
	mu     sync.Mutex
	size   [2]int
}

// setSize records the pane's size as the stream says it.
func (c *termConn) setSize(cols, rows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.size = [2]int{cols, rows}
}

// paneSize is the pane's size as the stream last said it.
func (c *termConn) paneSize() [2]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.size
}

// reattach opens the pane's stream again drawn at held (0, 0: the pane's own size) when the stream draws at a size of
// its own (AttachAt) and held is not the size it draws at; false when that fails, after the end message and the
// close.
func (c *termConn) reattach(ctx context.Context, held [2]int) bool {
	if c.tp.AttachAt == nil || held == c.drawn {
		return true
	}
	st, err := c.tp.AttachAt(ctx, held[0], held[1])
	if err != nil {
		b, _ := json.Marshal(termMsg{Type: "end", Error: "the stream did not open again at the new size: " + err.Error()})
		_ = c.ws.write(wsText, b)
		c.ws.close(1000, "")
		return false
	}
	c.stream.Close()
	c.stream, c.drawn = st, held
	return true
}

// fitMsg is the server's Fit message: whether the terminal can size the pane alone (Can) and the toggle's line
// (Note), whether this view's Fit is on, the size the pane is held at (0: none), and why this view's Fit ended or was
// refused (Error).
type fitMsg struct {
	Type  string `json:"type"`
	Can   bool   `json:"can"`
	On    bool   `json:"on"`
	Cols  int    `json:"cols,omitempty"`
	Rows  int    `json:"rows,omitempty"`
	Note  string `json:"note,omitempty"`
	Error string `json:"error,omitempty"`
}

// fitCannot is the toggle's line for a terminal that cannot size one pane alone.
const fitCannot = "This terminal cannot size one pane alone: Fit is off."

// sendFit sends e as the view's Fit message.
func (c *termConn) sendFit(e fitEvent) {
	m := fitMsg{Type: "fit", Can: c.tp.Size != nil, On: e.On, Cols: e.Cols, Rows: e.Rows, Note: c.tp.Fit, Error: e.Why}
	if !m.Can {
		m.Note = fitCannot
	}
	b, _ := json.Marshal(m)
	_ = c.ws.write(wsText, b)
}

// ctlReq is a page's control message: {"type":"fit","cols":n,"rows":n} holds the pane at that size, {"type":"unfit"}
// gives it its size back (Fit), {"type":"restore"} releases another view's Fit of the pane, {"type":"newline"} types
// a new line that sends nothing (port.KeyNewline: Shift+Enter).
type ctlReq struct {
	Type       string `json:"type"`
	Cols, Rows int
}

// fitMax is the largest size a Fit asks for, either way.
const fitMax = 1000

// ctlOf is msg as a page's control message: a text message that is a ctlReq. Typed bytes the page sends as binary; a
// text message that is no control message is typed bytes too.
func ctlOf(op byte, msg []byte) (ctlReq, bool) {
	var f ctlReq
	if op != wsText || len(msg) == 0 || msg[0] != '{' || json.Unmarshal(msg, &f) != nil {
		return ctlReq{}, false
	}
	return f, f.Type == "fit" || f.Type == "unfit" || f.Type == "restore" || f.Type == "newline"
}

// termFit carries out v's Fit message f on its pane: unfit gives the pane its size back, restore ends the Fit that
// holds the pane whoever's it is (its viewer told fitReleased; v's own, as unfit), fit holds it at f's size (the
// pane's size now kept for the release when no Fit holds it yet). A terminal that cannot size one pane alone, or a
// size out of range, is refused.
func (s *Server) termFit(key string, v *viewer, c *termConn, f ctlReq) error {
	if f.Type == "unfit" || f.Type == "restore" && s.fits.state(key, v).On {
		return s.fits.unfit(key, v)
	}
	if f.Type == "restore" {
		_, _, err := s.fits.end(key, nil, fitReleased)
		return err
	}
	if c.tp.Size == nil {
		return errors.New(fitCannot)
	}
	if f.Cols < 1 || f.Rows < 1 || f.Cols > fitMax || f.Rows > fitMax {
		return fmt.Errorf("a Fit of %dx%d: the size is 1 to %d either way", f.Cols, f.Rows, fitMax)
	}
	return s.fits.fit(key, v, c.tp.Size, c.tp.Pane, c.paneSize(), f.Cols, f.Rows)
}

// termControl is the project's config at root, read now, on typing into agent's pane: the longest paste its terminal
// takes whole (terminal.Descriptor.PromptMax; 0: none known), or why nothing may be typed (web.control off, or a
// config that does not load).
func termControl(root, name, agent string) (pasteMax int, refused string) {
	cfg, err := config.Load(root)
	if err != nil {
		return 0, fmt.Sprintf("%s: %v: nothing typed, the terminal is closed", name, err)
	}
	if !cfg.WebControlOn() {
		return 0, fmt.Sprintf("web.control is off: obor web may not type into %s; nothing typed, the terminal is "+
			"closed", agent)
	}
	if t, ok := terminal.Of(cfg.TerminalKind()); ok {
		pasteMax = t.PromptMax
	}
	return pasteMax, ""
}

// pasteStart and pasteEnd frame a bracketed paste: what a terminal emulator sends for a paste while the program in the
// pane has bracketed paste mode on.
const pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"

// stroke is one piece of typed input: keys (port.Keys' names, a digit or a ctrl+ letter), a text, or a paste (Paste:
// the text pasted, its newlines in it).
type stroke struct {
	Keys  []string
	Text  string
	Paste bool
}

// csiKeys are the escape sequences a terminal emulator sends for the keys obor names (normal and application cursor
// mode alike).
var csiKeys = map[string]string{
	"\x1b[A": port.KeyUp, "\x1b[B": port.KeyDown, "\x1b[C": port.KeyRight, "\x1b[D": port.KeyLeft,
	"\x1bOA": port.KeyUp, "\x1bOB": port.KeyDown, "\x1bOC": port.KeyRight, "\x1bOD": port.KeyLeft,
	"\x1b[1;2D": port.KeyShiftLeft, "\x1b[Z": "shift+tab", "\x1b[3~": "delete",
	"\x1b[H": "home", "\x1b[F": "end", "\x1b[5~": "pageup", "\x1b[6~": "pagedown",
}

// strokes is what the page's typed bytes are, in order: a bracketed paste a paste (its CR LF and CR as LF; an empty
// one nothing), each key a terminal emulator encodes (Enter, Tab, Backspace, Esc, an arrow, a ctrl+ letter: csiKeys
// and the control bytes) a key, a digit or a space typed alone a key (the dialog keys every terminal types alike:
// port.AnswerKey), and any other run of text a text. An escape sequence obor has no name for (a terminal's reply to a
// query, a focus report) is dropped: it is no keystroke. rest is a paste whose end is not in b, from its start: the
// page's next message carries the rest of it.
func strokes(b []byte) (out []stroke, rest []byte) {
	key := func(k string) {
		if n := len(out); n > 0 && out[n-1].Text == "" {
			out[n-1].Keys = append(out[n-1].Keys, k)
			return
		}
		out = append(out, stroke{Keys: []string{k}})
	}
	text := func(t string) {
		if n := len(out); n > 0 && len(out[n-1].Keys) == 0 && !out[n-1].Paste {
			out[n-1].Text += t
			return
		}
		out = append(out, stroke{Text: t})
	}
	alone := len(b) == 1
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case bytes.HasPrefix(b[i:], []byte(pasteStart)):
			body := b[i+len(pasteStart):]
			n := bytes.Index(body, []byte(pasteEnd))
			if n < 0 {
				return out, b[i:]
			}
			if t := strings.ReplaceAll(strings.ReplaceAll(string(body[:n]), "\r\n", "\n"), "\r", "\n"); t != "" {
				out = append(out, stroke{Text: t, Paste: true})
			}
			i += len(pasteStart) + n + len(pasteEnd)
		case c == 0x1b && i+1 < len(b) && (b[i+1] == '[' || b[i+1] == 'O'):
			j := i + 2
			for j < len(b) && (b[j] < 0x40 || b[j] > 0x7e) {
				j++
			}
			if j < len(b) {
				j++
			}
			if k, ok := csiKeys[string(b[i:j])]; ok {
				key(k)
			}
			i = j
		case c == 0x1b:
			key(port.KeyEsc)
			i++
		case c == '\r' || c == '\n':
			key(port.KeyEnter)
			i++
		case c == '\t':
			key(port.KeyTab)
			i++
		case c == 0x7f || c == 0x08:
			key("backspace")
			i++
		case c >= 0x01 && c <= 0x1a:
			key("ctrl+" + string(rune('a'+c-1)))
			i++
		case c < 0x20:
			i++
		case alone && (c == ' ' || c >= '1' && c <= '9'):
			if c == ' ' {
				key(port.KeySpace)
			} else {
				key(string(c))
			}
			i++
		default:
			r, n := utf8.DecodeRune(b[i:])
			if r != utf8.RuneError || n > 1 {
				text(string(b[i : i+n]))
			}
			i += n
		}
	}
	return out, nil
}

// termInput is one connection's typing into its pane. A paste whose end has not come yet waits in pending.
type termInput struct {
	c       port.PaneControl
	pane    string
	pending []byte
}

// typeMsg types one message of the page's bytes into the pane, stroke by stroke (strokes): keys through SendKeys, a
// text through Write without Enter (a terminal that takes no text without Enter, hc, gets its characters as keys
// instead), and a paste through one Write without Enter, its newlines in it. A paste is never typed as keys (each
// newline an Enter would send the lines before it): one longer than pasteMax (0: no limit known), or one the
// terminal does not take without Enter, is refused, nothing of it typed. A paste whose end does not come within
// wsMaxMessage bytes is refused too.
func (in *termInput) typeMsg(ctx context.Context, b []byte, pasteMax int) error {
	ss, rest := strokes(append(in.pending, b...))
	in.pending = rest
	for _, s := range ss {
		if err := typeStroke(ctx, in.c, in.pane, s, pasteMax); err != nil {
			return err
		}
	}
	if len(in.pending) > wsMaxMessage {
		in.pending = nil
		return fmt.Errorf("a paste over %d bytes: nothing pasted", wsMaxMessage)
	}
	return nil
}

// mayHaveSent is the line of a Write error that may come after the text reached the pane (every one but a refusal
// before sending, port.Unsent): the owner checks the pane before typing it again.
const mayHaveSent = "The paste may or may not have reached the pane: check it before retrying"

// mayHave is err (nil: nil) as mayHaveSent says it.
func mayHave(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s (%w)", mayHaveSent, err)
}

// typeStroke types s into pane (termInput.typeMsg). A text the terminal refused before sending (hc: no text without
// Enter) goes as its characters' keys; any other Write error is mayHaveSent, never typed again.
func typeStroke(ctx context.Context, c port.PaneControl, pane string, s stroke, pasteMax int) error {
	switch {
	case len(s.Keys) > 0:
		return c.SendKeys(ctx, pane, s.Keys...)
	case s.Paste && pasteMax > 0 && len(s.Text) > pasteMax:
		return fmt.Errorf("a paste of %d bytes; this terminal takes at most %d whole: nothing pasted", len(s.Text),
			pasteMax)
	case s.Paste:
		err := c.Write(ctx, pane, s.Text, false)
		if err != nil && port.Unsent(err) {
			return fmt.Errorf("the paste was refused, nothing of it typed (a paste goes whole, never as keys): %w", err)
		}
		return mayHave(err)
	}
	err := c.Write(ctx, pane, s.Text, false)
	if err == nil {
		return nil
	}
	if !port.Unsent(err) {
		return mayHave(err) // typed again as keys, it could be there twice
	}
	var keys []string
	for _, r := range s.Text {
		if r == ' ' {
			keys = append(keys, port.KeySpace)
		} else {
			keys = append(keys, string(r))
		}
	}
	if kerr := c.SendKeys(ctx, pane, keys...); kerr != nil {
		return errors.Join(err, kerr)
	}
	return nil
}
