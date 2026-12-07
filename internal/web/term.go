package web

// term.go: the terminal view's WebSocket, GET /api/v1/agent/term?project=<name>&agent=<name>. It relays the agent's
// pane as the terminal draws it (the terminal's raw stream, port.PaneStreamer: a first paint, then live bytes) and
// types what the page sends into the pane through the terminal's own send path (SendKeys and Write: the keys a
// terminal emulator's input encodes, and the text between them). It is a write, so it is taken as the other agent
// writes are: only from the page itself (sameOrigin's Origin check; a page on another origin can open a WebSocket) and
// only while the project's web.control is on (disabled, 403). Each connection is one stream: a page that lost it
// connects again and gets a fresh first paint.
//
// The server's messages: a text message {"type":"paint","repaint":bool,"cols":n,"rows":n} before bytes that redraw the
// whole screen (repaint: the page resets its terminal first) or come with a new size (0: unchanged), a binary message
// of the pane's bytes, and {"type":"end","error":"..."} when the stream ended, before the close. The page's messages,
// text or binary, are the bytes its terminal emulator encoded for what was typed; a refused write is
// {"type":"error","error":"..."}, and the connection stays.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"unicode/utf8"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
)

// termPath is the terminal view's WebSocket: gzipHandler never wraps it (the connection is hijacked).
const termPath = "/api/v1/agent/term"

// TermPane is an agent's pane as the terminal view holds it: its raw stream, and the control that types into it.
type TermPane struct {
	Pane    string
	Stream  *port.PaneStream
	Control port.PaneControl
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
	defer tp.Stream.Close()
	ws, err := wsAccept(w, r)
	if err != nil {
		refuseV1(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	go func() {
		defer cancel()
		for {
			_, msg, err := ws.read()
			if err != nil {
				return
			}
			if err := typeInto(ctx, tp.Control, tp.Pane, msg); err != nil {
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
		case c, ok := <-tp.Stream.C:
			if !ok {
				why := "the stream ended"
				if err := tp.Stream.Err(); err != nil {
					why = err.Error()
				}
				b, _ := json.Marshal(termMsg{Type: "end", Error: why})
				_ = ws.write(wsText, b)
				ws.close(1000, "")
				return
			}
			if c.Repaint || c.Cols > 0 {
				b, _ := json.Marshal(termMsg{Type: "paint", Repaint: c.Repaint, Cols: c.Cols, Rows: c.Rows})
				if ws.write(wsText, b) != nil {
					return
				}
			}
			if len(c.Data) > 0 && ws.write(wsBinary, c.Data) != nil {
				return
			}
		}
	}
}

// stroke is one piece of typed input: keys (port.Keys' names, a digit or a ctrl+ letter) or a text.
type stroke struct {
	Keys []string
	Text string
}

// csiKeys are the escape sequences a terminal emulator sends for the keys obor names (normal and application cursor
// mode alike).
var csiKeys = map[string]string{
	"\x1b[A": port.KeyUp, "\x1b[B": port.KeyDown, "\x1b[C": port.KeyRight, "\x1b[D": port.KeyLeft,
	"\x1bOA": port.KeyUp, "\x1bOB": port.KeyDown, "\x1bOC": port.KeyRight, "\x1bOD": port.KeyLeft,
	"\x1b[1;2D": port.KeyShiftLeft, "\x1b[Z": "shift+tab", "\x1b[3~": "delete",
	"\x1b[H": "home", "\x1b[F": "end", "\x1b[5~": "pageup", "\x1b[6~": "pagedown",
}

// strokes is what one message of the page's typed bytes is, in order: each key a terminal emulator encodes (Enter,
// Tab, Backspace, Esc, an arrow, a ctrl+ letter: csiKeys and the control bytes) a key, a digit or a space typed alone a
// key (the dialog keys every terminal types alike: port.AnswerKey), and any other run of text a text. An escape
// sequence obor has no name for (a terminal's reply to a query, a focus report) is dropped: it is no keystroke.
func strokes(b []byte) []stroke {
	var out []stroke
	key := func(k string) {
		if n := len(out); n > 0 && out[n-1].Text == "" {
			out[n-1].Keys = append(out[n-1].Keys, k)
			return
		}
		out = append(out, stroke{Keys: []string{k}})
	}
	text := func(t string) {
		if n := len(out); n > 0 && len(out[n-1].Keys) == 0 {
			out[n-1].Text += t
			return
		}
		out = append(out, stroke{Text: t})
	}
	alone := len(b) == 1
	for i := 0; i < len(b); {
		c := b[i]
		switch {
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
	return out
}

// typeInto types one message of the page's bytes into pane, stroke by stroke (strokes): keys through SendKeys, a text
// through Write without Enter; a terminal that takes no text without Enter (hc) gets its characters as keys instead.
func typeInto(ctx context.Context, c port.PaneControl, pane string, b []byte) error {
	for _, s := range strokes(b) {
		if len(s.Keys) > 0 {
			if err := c.SendKeys(ctx, pane, s.Keys...); err != nil {
				return err
			}
			continue
		}
		if err := c.Write(ctx, pane, s.Text, false); err != nil {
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
		}
	}
	return nil
}
