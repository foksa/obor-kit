package web

// term.go: the terminal view's WebSocket, GET /api/v1/agent/term?project=<name>&agent=<name>. It relays the agent's
// pane as the terminal draws it (the terminal's raw stream, port.PaneStreamer: a first paint, then live bytes) and
// takes what the page sends into the pane through the terminal's own send path (SendKeys and Write: the keys a
// terminal emulator's input encodes, the text between them, a paste as one text with its newlines, a mouse event, a
// scroll). Every message is classed: view, which can scroll or read but cannot act on the program (the stream, a scroll
// of herdr's own scrollback, a wheel turned into mouse wheel reports for a program that takes them), or input, which
// can (typed bytes, a mouse press, release or drag, and the PageUp/PageDown a scroll sends a full-screen program). Input is
// taken as the other agent writes are: only from the page itself (originCheck's Origin check, 403 before the
// handshake: a page on another origin can open a WebSocket) and only while the project's web.control is on; off, the
// socket still streams (it is a read) and every input message is refused with the bar's line, nothing written. Each
// connection is one stream: a page that lost it connects again and gets a fresh first paint.
//
// A browser gives the page neither the status nor the body of a refused handshake, so after the Origin check every
// refusal is an accepted socket that sends {"type":"end","code":"...","error":"..."} and closes: no project
// (no_project), no agent (no_agent), a config that does not load or no terminal stream (unreadable), and the pane's
// refusals as the screen read gives them (no_agent, not_identified, unreadable). A refused input message is
// {"type":"error","error":"..."} (a mouse or scroll message's own error), and the connection stays: web.control is
// read again before each message.
//
// The server's messages: a text message {"type":"paint","repaint":bool,"cols":n,"rows":n} before bytes that redraw the
// whole screen (repaint: the page resets its terminal first) or come with a new size (0: unchanged), a binary message
// of the pane's bytes (the view keeps no history of its own: what it shows is the pane's stream, and the terminal
// scrolls the pane, Scroll below), and {"type":"end","code":"...","error":"..."} when the stream ended (no code) or the
// socket was refused, before the close. The server pings every 20 s and closes on no pong within 10 s (a page asleep or
// gone: its Fit ends with the connection); a frame the page does not take within 10 s (wsWriteWait: a peer that reads
// nothing, its send buffer full) closes it too, as an end does without waiting behind that write.
//
// Who may type (the role table, typeRefusal): the agent's class (lead, role, drive, worker or the integrator) is kept
// from the upgrade, and each input message reads the project's config once and takes the class's Can from that read
// (wire.WebControls), since web.control can be turned on while the socket is open. The agent's row is read only where
// a decision needs its status (a dialog key a worker or the integrator sends), at most once a second, with a short
// timeout. A text, a paste and a new line go only where the class can be prompted (lead, role, drive), which takes
// every key too; a lane worker takes only a dialog's keys (port.AnswerKey, and a click or a drag, which is a dialog's
// press) and only while serve's status says it is blocked; the integrator takes a dialog's key too (its answer, the
// role table) and no text. The PageUp/PageDown a scroll sends the program are input that is no dialog key: only a row
// that can be prompted takes them. The wheel is viewing (it scrolls, it cannot press anything), so every row takes it
// while web.control is on. While a keys-face walk this obor web sent holds the agent (walkMark) input is refused, not
// queued: "the page is answering"; viewing, the wheel's reports included, is not held. A dialog key typed alone wakes
// the agent's streams (answerNudge), at most once per 250 ms, so the keys face reads the step it moved to.
//
// Scroll: the terminal owns scrolling. The page's text message {"type":"scroll","lines":n} (a wheel or a drag: n < 0
// back, n > 0 toward the bottom) scrolls the pane in the terminal (TermPane.Scroll, port.PaneScroller), for every
// viewer of it, its stream showing the scrolled view; {"type":"bottom"} brings it back to the live screen. A swipe and
// its fling send the same scroll messages as a wheel, so all get the same answer: a scroll is viewing where the
// terminal scrolls its own buffer (herdr's scrollback: the program sees nothing) and where the adapter sends a program
// that takes the mouse the wheel, and input where it sends PageUp/PageDown to a full-screen program. The adapter's
// branch says which, so the rule reaches it (port.ScrollRule): the wheel needs web.control, the pages need the role
// rule too, and it refuses that branch before writing. The scroll messages that come while a scroll
// is in the terminal make one scroll after it, their rows summed (termScrolls). After each scroll the server sends
// {"type":"scroll","back":n}, where the pane's view is (n: rows above the bottom; the page offers the way back while
// n > 0), and where the terminal says it (TermPane.WatchScroll, port.ScrollWatcher) also at the upgrade and on each
// change it reports; a scroll refused, or a terminal that cannot scroll, is {"type":"scroll","error":"..."}.
//
// Mouse: as a terminal emulator does, the server hands a click to a pane's program that asked for mouse reports. The
// page's text message {"type":"mouse","button":b,"action":"press"|"release"|"motion","col":c,"row":r,"alt":bool,
// "ctrl":bool} (b: 0 left, 1 middle, 2 right; the cell under the pointer, 1-based; the modifiers held), or
// {"type":"mouse","action":"wheel","lines":n,"col":c,"row":r,...} (the wheel turned n rows over that cell: the page
// sends the wheel so while the program takes the mouse, the scroll message otherwise) goes to the pane through the
// terminal (TermPane.Mouse, port.PaneMouser), which sends it as SGR mouse reports where the program asked for them (a
// motion where it asked for motion) and nothing elsewhere. A press, a release and a drag are input under the role
// rule (a click is a dialog's key); a wheel is viewing, taken by every row and not held by a keys-face walk. Input
// takes the scroll's path from there: gathered with the scroll messages and carried out by the same goroutine, in
// order, a motion that follows a motion replacing it (termScrolls). The mode the server sends at the upgrade and
// after each mouse message, {"type":"mouse","on":bool,"motion":bool}, means "the program takes the mouse from this
// view": web.control and the role rule gate it, so a view that may not hand the program a press is told off (and the
// page keeps its own selection and links). A press, a release or a drag the rule refuses is dropped and answered with
// the mode off, no line; a message out of range, or one the terminal refused, is {"type":"mouse","error":"..."}.
//
// Fit (fit.go): first after the upgrade, and again each time the view's Fit changes, the server sends
// {"type":"fit","can":bool,"on":bool,"cols":n,"rows":n,"note":"...","error":"..."}: whether the terminal can size the
// pane alone, whether this view's Fit is on, the size the pane is held at, the toggle's line, and why the Fit ended or
// was refused. The page's text message {"type":"fit","cols":n,"rows":n} holds the pane at that size,
// {"type":"unfit"} gives it its size back, and {"type":"restore"} (Restore, on a view of a pane another view fitted)
// releases whichever view's Fit holds the pane, as `obor fit off` does (fitoff.go); the page sends typed bytes as
// binary messages. A Fit writes to the pane (it resizes the program), so with web.control off it is refused; unfit and
// restore give the size back and pass, as `obor fit off` does.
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
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/terminal"
)

// termPath is the terminal view's WebSocket: gzipHandler never wraps it (the connection is hijacked).
const termPath = "/api/v1/agent/term"

// TermPane is an agent's pane as the terminal view holds it: its raw stream, and the control that types into it. Size
// holds the pane at a size for Fit (nil: the terminal cannot size one pane alone) and Fit is the toggle's line, what a
// Fit moves beyond the pane (terminal.Descriptor.Fit). AttachAt opens the pane's stream again drawn at cols×rows (0, 0:
// the pane's own size), for a stream drawn at a size of its own (port.SizedStreamer; nil: the stream follows the
// pane's size itself and is kept). Scroll scrolls the pane in the terminal (port.PaneScroller; nil: the terminal cannot),
// applying rule to the branch it would send, and WatchScroll says where its view is (port.ScrollWatcher; nil: the
// terminal does not say). Mouse hands the pane's program the mouse (port.PaneMouser; nil: the terminal cannot, and no
// program takes it).
type TermPane struct {
	Pane        string
	Stream      *port.PaneStream
	Control     port.PaneControl
	Size        port.PaneSizer
	Fit         string
	AttachAt    func(ctx context.Context, cols, rows int) (*port.PaneStream, error)
	Scroll      func(ctx context.Context, lines int, rule port.ScrollRule) (int, error)
	WatchScroll func(ctx context.Context) (<-chan int, error)
	Mouse       func(ctx context.Context, evs []port.MouseEvent) (port.MouseMode, error)
}

// termMsg is a text message the server sends.
type termMsg struct {
	Type    string `json:"type"`
	Repaint bool   `json:"repaint,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Code    string `json:"code,omitempty"`
	Error   string `json:"error,omitempty"`
}

// scrollMsg is the server's scroll message: how many rows above the bottom the pane's view is, or why a scroll was
// refused (Error, Back left out).
type scrollMsg struct {
	Type  string `json:"type"`
	Back  *int   `json:"back,omitempty"`
	Error string `json:"error,omitempty"`
}

// sendScroll sends the scroll message m; false when the write failed.
func sendScroll(ws *wsConn, m scrollMsg) bool {
	m.Type = "scroll"
	b, _ := json.Marshal(m)
	return ws.write(wsText, b) == nil
}

// mouseMsg is the server's mouse message: which mouse reports the pane's program takes, or why a mouse message was
// refused (Error, the rest left out).
type mouseMsg struct {
	Type   string `json:"type"`
	On     *bool  `json:"on,omitempty"`
	Motion *bool  `json:"motion,omitempty"`
	Error  string `json:"error,omitempty"`
}

// sendMouse sends the mouse message of mode, or of why (not ""), a refusal.
func sendMouse(ws *wsConn, mode port.MouseMode, why string) {
	m := mouseMsg{Type: "mouse", Error: why}
	if why == "" {
		m.On, m.Motion = &mode.On, &mode.Motion
	}
	b, _ := json.Marshal(m)
	_ = ws.write(wsText, b)
}

// termEnd is why the terminal view's socket closes: the end message's code ("": the stream ended) and line.
type termEnd struct{ code, why string }

func (e *termEnd) Error() string { return e.why }

// wsEnd sends e as the end message, then closes the socket.
func wsEnd(ws *wsConn, e *termEnd) {
	b, _ := json.Marshal(termMsg{Type: "end", Code: e.code, Error: e.why})
	_ = ws.write(wsText, b)
	ws.close(1000, "")
}

// The server's keepalive (D13): a ping every termPingEvery, the socket closed when no pong came termPongWait after it.
const termPingEvery, termPongWait = 20 * time.Second, 10 * time.Second

// termAPI is the terminal view's WebSocket. Refused before the handshake, as HTTP: a request that is no WebSocket
// handshake (bad_request) and an Origin that is not the page's (403); every other refusal is an end message on the
// accepted socket (termOpen).
func (s *Server) termAPI(w http.ResponseWriter, r *http.Request) {
	if !wsUpgrade(r) {
		refuseV1(w, http.StatusBadRequest, codeBadRequest, termPath+" is a WebSocket: open it with Upgrade: websocket")
		return
	}
	if o := originCheck(r); o != "" {
		fail(w, http.StatusForbidden, o)
		return
	}
	ws, err := wsAccept(w, r)
	if err != nil {
		refuseV1(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	if s.writeWait > 0 {
		ws.writeWait = s.writeWait
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// an end (the page's side, a refusal) closes the socket at once, even while a write to a peer that reads nothing
	// holds it: that write fails, and the stream's loop returns, releasing the view's Fit
	defer context.AfterFunc(ctx, func() { ws.close(1000, "") })()
	agent := r.URL.Query().Get("agent")
	p, tp, err := s.termOpen(ctx, r.URL.Query().Get("project"), agent)
	if err != nil {
		var e *termEnd
		if !errors.As(err, &e) {
			e = &termEnd{codeUnreadable, err.Error()}
		}
		wsEnd(ws, e)
		return
	}
	key := fitKey(p.Root, tp.Pane)
	v := s.fits.join(p.Root, tp.Pane, agent)
	s.record(p.Root)
	defer s.fits.leave(key, v)
	c := &termConn{ws: ws, tp: tp, stream: tp.Stream, scrolls: termScrolls{wake: make(chan struct{}, 1)}}
	defer func() { c.stream.Close() }()
	go c.runScrolls(ctx)
	// the pane's Fit at the join, or a newer one that replaced it: a pane another view fitted shows that size, with
	// Restore, before the first paint
	first := <-v.ev
	if !c.reattach(ctx, [2]int{first.Cols, first.Rows}) {
		return
	}
	c.sendFit(first)
	role := &termRole{agent: agent, read: func(ctx context.Context) (AgentRow, *Unavailable) {
		read, err := s.rowsRead(ctx, p.Root)
		return agentState(read, err, agent, time.Now().Unix())
	}}
	role.load(ctx) // the identity at the upgrade; a read that fails is taken again, at most once a second
	if tp.Mouse != nil {
		cfg, refused := s.termControl(p.Root, p.Name)
		if refused != nil {
			wsEnd(ws, refused)
			return
		}
		// which mouse reports the view takes, for the page's first click (after the Fit message)
		c.scrolls.readMouse(s.pressRefusal(ctx, role, p.Root, cfg) == "")
	}
	go func() {
		defer cancel()
		in := &termInput{c: tp.Control, pane: tp.Pane}
		refuse := func(err error) {
			b, _ := json.Marshal(termMsg{Type: "error", Error: err.Error()})
			_ = ws.write(wsText, b)
		}
		var nudged time.Time
		for {
			op, msg, err := ws.read()
			if err != nil {
				return
			}
			cfg, refused := s.termControl(p.Root, p.Name)
			if refused != nil {
				wsEnd(ws, refused)
				return
			}
			on := cfg.WebControlOn()
			f, ctl := ctlOf(op, msg)
			if ctl {
				switch f.Type {
				case "scroll", "bottom":
					// viewing where the terminal scrolls its own scrollback or sends a mouse-mode program the wheel,
					// input where its branch sends PageUp/PageDown: the adapter says which, so the rule goes there
					rule, why := port.ScrollRule{Control: on}, controlOff
					if on {
						if why = s.inputRefusal(ctx, role, p.Root, cfg, false); why == "" {
							rule.Input = true
						}
					}
					c.scrolls.add(f, rule, why)
					continue
				case "mouse":
					ev, why := mouseOf(f)
					if why != "" {
						sendMouse(ws, port.MouseMode{}, why)
						continue
					}
					gate := s.pressRefusal(ctx, role, p.Root, cfg)
					switch {
					case ev.Wheel != 0 && !on:
						// the wheel needs web.control: its refusal is the bar's line
						sendMouse(ws, port.MouseMode{}, controlOff)
					case ev.Wheel == 0 && gate != "":
						// a press, a release or a drag that may not reach the program is dropped silently
						sendMouse(ws, port.MouseMode{}, "")
					default:
						c.scrolls.addMouse(ev, gate == "")
					}
					continue
				case "newline":
					// an input like a text: below
				default: // fit, unfit, restore
					// unfit and restore give the pane its size back, as `obor fit off` does: web.control does not gate
					// them; a Fit resizes the program and does
					if f.Type == "fit" && !on {
						refuse(errors.New(controlOff))
						continue
					}
					if err := s.termFit(key, v, c, f); err != nil {
						e := s.fits.state(key, v)
						e.Why = err.Error()
						c.sendFit(e)
					}
					continue
				}
			}
			if !ctl && op == wsText {
				// the page types as binary: a text message that is no control message is skew, never bytes typed
				refuse(errors.New(textNoControl))
				continue
			}
			ss, over := []stroke{{Keys: []string{port.KeyNewline}}}, error(nil)
			if !ctl {
				ss, over = in.take(msg)
			}
			why := controlOff
			if on {
				why = s.typeRefusal(ctx, role, p.Root, cfg, ss)
			}
			if why != "" {
				in.pending = nil
				err = errors.New(why)
			} else if err = in.typeAll(ctx, ss, pasteLimit(cfg)); err == nil {
				err = over
				if dialogKeyAlone(ss) && time.Since(nudged) >= termNudgeEvery {
					s.answered.nudge(p.Root, agent)
					nudged = time.Now()
				}
			}
			if err != nil {
				refuse(err)
			}
		}
	}()
	var watch <-chan int
	if tp.WatchScroll != nil {
		watch, _ = tp.WatchScroll(ctx) // a watch that fails: no way back offered, the scroll itself still goes
	}
	pingEvery, pongWait := s.termPing()
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	var pinged time.Time
	var pongBy <-chan time.Time
	for {
		select {
		case <-ctx.Done(): // the socket closed by the AfterFunc above
			return
		case <-ping.C:
			pinged = time.Now()
			if ws.write(wsPing, nil) != nil {
				return
			}
			pongBy = time.After(pongWait)
		case <-pongBy:
			pongBy = nil
			if !ws.pongSince(pinged) {
				ws.close(1001, "no pong")
				return
			}
		case e := <-v.ev:
			c.sendFit(e)
			if !c.reattach(ctx, [2]int{e.Cols, e.Rows}) {
				return
			}
		case back, ok := <-watch:
			if !ok {
				watch = nil
				continue
			}
			if !sendScroll(ws, scrollMsg{Back: &back}) {
				return
			}
		case ch, ok := <-c.stream.C:
			if !ok {
				why := "the stream ended"
				if err := c.stream.Err(); err != nil {
					why = err.Error()
				}
				wsEnd(ws, &termEnd{why: why})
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
	ws      *wsConn
	tp      TermPane
	stream  *port.PaneStream
	drawn   [2]int
	mu      sync.Mutex
	size    [2]int
	scrolls termScrolls
}

// termScrolls are the page's scroll and mouse messages the terminal has not been asked for yet: the rows of the scroll
// messages since the last scroll began, whether a bottom came among them (the rows before it dropped: the view goes
// back to the live screen, then by the rows after it), the rule the rows carry and why they may reach no program at
// all (the refusal the view's bar shows), the mouse messages in order (a motion after a motion
// replaces it) with whether this view may hand the program a press, and whether the mouse mode is to be read. One
// goroutine carries them out (runScrolls), off the reader,
// so the messages that come while a scroll is in the terminal make one scroll after it: a burst of a wheel's or a
// drag's messages is one terminal call with their rows, never a queue of calls, the mouse events one call too, and
// typing never waits behind either.
type termScrolls struct {
	mu     sync.Mutex
	lines  int
	bottom bool
	rule   port.ScrollRule
	why    string
	mouse  mouseState
	wake   chan struct{}
}

// mouseState is the page's mouse messages the terminal has not been asked for yet, with whether this view may hand the
// program a press (the mode it reports is off where it may not) and whether the mode is to be read at all.
type mouseState struct {
	events   []port.MouseEvent
	read     bool
	mayPress bool
}

// add gathers the scroll message f and wakes runScrolls: rule says what may reach the program now, why why nothing
// may ("" when something may).
func (q *termScrolls) add(f ctlReq, rule port.ScrollRule, why string) {
	q.mu.Lock()
	if f.Type == "bottom" {
		q.lines, q.bottom = 0, true
	} else {
		q.lines += f.Lines
	}
	q.rule, q.why = rule, why
	q.mu.Unlock()
	q.poke()
}

// addMouse gathers the mouse event ev (a motion after a motion replaces it) and wakes runScrolls; mayPress: this view
// may hand the program a press.
func (q *termScrolls) addMouse(ev port.MouseEvent, mayPress bool) {
	q.mu.Lock()
	if n := len(q.mouse.events); n > 0 && ev.Motion && q.mouse.events[n-1].Motion {
		q.mouse.events[n-1] = ev
	} else {
		q.mouse.events = append(q.mouse.events, ev)
	}
	q.mouse.mayPress = mayPress
	q.mu.Unlock()
	q.poke()
}

// readMouse asks runScrolls for the mouse mode alone, and wakes it.
func (q *termScrolls) readMouse(mayPress bool) {
	q.mu.Lock()
	q.mouse.read, q.mouse.mayPress = true, mayPress
	q.mu.Unlock()
	q.poke()
}

func (q *termScrolls) poke() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// take is what add, addMouse and readMouse gathered, and empties it.
func (q *termScrolls) take() (lines int, bottom bool, mouse mouseState, rule port.ScrollRule, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	lines, bottom, mouse, rule, why = q.lines, q.bottom, q.mouse, q.rule, q.why
	q.lines, q.bottom, q.mouse, q.rule, q.why = 0, false, mouseState{}, port.ScrollRule{}, ""
	return lines, bottom, mouse, rule, why
}

// runScrolls carries out the gathered scrolls and mouse events in the terminal until ctx ends: bottom first, then the
// rows, then the mouse.
func (c *termConn) runScrolls(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.scrolls.wake:
		}
		lines, bottom, mouse, rule, why := c.scrolls.take()
		if bottom {
			c.scroll(ctx, port.ScrollBottom, rule, why)
		}
		if lines != 0 {
			c.scroll(ctx, lines, rule, why)
		}
		if mouse.read || len(mouse.events) > 0 {
			c.mouse(ctx, mouse)
		}
	}
}

// mouse hands the gathered mouse events to the pane's program in the terminal (none: the mode read alone), then sends
// which mouse reports it takes: off where this view may not hand the program a press. A terminal that cannot hand it
// the mouse takes none, and a call it refused is the mouse message's error.
func (c *termConn) mouse(ctx context.Context, m mouseState) {
	if c.tp.Mouse == nil {
		sendMouse(c.ws, port.MouseMode{}, "")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, termScrollWait)
	defer cancel()
	mode, err := c.tp.Mouse(ctx, m.events)
	if err != nil {
		sendMouse(c.ws, port.MouseMode{}, err.Error())
		return
	}
	if !m.mayPress {
		mode = port.MouseMode{}
	}
	sendMouse(c.ws, mode, "")
}

// termScrollWait bounds one scroll of the pane, and one mouse call.
const termScrollWait = 5 * time.Second

// scroll scrolls the pane lines rows in the terminal (port.ScrollBottom: back to the live screen), rule saying what
// may reach the program, then sends where the pane's view is after it; a terminal that cannot scroll, a scroll it
// refused, and a branch it may not send (port.InputRefused: why says who refuses it) are the scroll message's error.
func (c *termConn) scroll(ctx context.Context, lines int, rule port.ScrollRule, why string) {
	if c.tp.Scroll == nil {
		sendScroll(c.ws, scrollMsg{Error: "scrolling is not available on this terminal"})
		return
	}
	ctx, cancel := context.WithTimeout(ctx, termScrollWait)
	defer cancel()
	back, err := c.tp.Scroll(ctx, lines, rule)
	switch {
	case errors.Is(err, port.InputRefused):
		if why == "" {
			why = err.Error()
		}
		sendScroll(c.ws, scrollMsg{Error: why})
	case err != nil:
		sendScroll(c.ws, scrollMsg{Error: err.Error()})
	default:
		sendScroll(c.ws, scrollMsg{Back: &back})
	}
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
		wsEnd(c.ws, &termEnd{why: "the stream did not open again at the new size: " + err.Error()})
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
// a new line that sends nothing (port.KeyNewline: Shift+Enter), {"type":"scroll","lines":n} scrolls the pane n rows
// and {"type":"bottom"} back to the live screen (Scroll), and {"type":"mouse",...} is a mouse event on a cell (Mouse,
// mouseOf).
type ctlReq struct {
	Type   string `json:"type"`
	Cols   int    `json:"cols"`
	Rows   int    `json:"rows"`
	Lines  int    `json:"lines"`
	Button int    `json:"button"`
	Action string `json:"action"`
	Col    int    `json:"col"`
	Row    int    `json:"row"`
	Alt    bool   `json:"alt"`
	Ctrl   bool   `json:"ctrl"`
}

// mouseOf is the mouse message f as its event, or why it is out of range: a button 0 to 2, an action press, release,
// motion or wheel (its rows, Lines, not 0), a cell 1 to fitMax either way; Alt and Ctrl are carried as they come.
func mouseOf(f ctlReq) (port.MouseEvent, string) {
	ev := port.MouseEvent{Button: f.Button, Press: f.Action == "press", Motion: f.Action == "motion", Col: f.Col, Row: f.Row,
		Alt: f.Alt, Ctrl: f.Ctrl}
	if f.Action == "wheel" {
		ev = port.MouseEvent{Wheel: f.Lines, Col: f.Col, Row: f.Row, Alt: f.Alt, Ctrl: f.Ctrl}
	}
	switch {
	case f.Button < 0 || f.Button > 2:
		return ev, fmt.Sprintf("a mouse button %d: the buttons are 0 to 2", f.Button)
	case f.Action != "press" && f.Action != "release" && f.Action != "motion" && f.Action != "wheel":
		return ev, fmt.Sprintf("a mouse action %q: the actions are press, release, motion and wheel", f.Action)
	case f.Action == "wheel" && f.Lines == 0:
		return ev, "a mouse wheel of no rows"
	case f.Col < 1 || f.Row < 1 || f.Col > fitMax || f.Row > fitMax:
		return ev, fmt.Sprintf("a mouse cell %d,%d: a cell is 1 to %d either way", f.Col, f.Row, fitMax)
	}
	return ev, ""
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
	switch f.Type {
	case "fit", "unfit", "restore", "newline", "scroll", "bottom", "mouse":
		return f, true
	}
	return ctlReq{}, false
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

// controlOff is the refusal of an input message while web.control is off: the terminal view streams the pane, and
// nothing typed or clicked reaches it.
const controlOff = "web.control is off: view only"

// textNoControl is the refusal of a text message that is no control message: the page types as binary messages, so a
// text it does not class as a control message is skew, never bytes typed.
const textNoControl = "a text message is not a control message: nothing typed"

// termControl is the project's config at root, read now: the message's web.control, the agent class's Can
// (wire.WebControls) and the terminal's paste limit come from it, or, for a config that does not load, why nothing may
// be written, as the end message (unreadable: the stream ends with it).
func (s *Server) termControl(root, name string) (*config.Config, *termEnd) {
	cfg, err := s.config(root)
	if err != nil {
		return nil, &termEnd{codeUnreadable, fmt.Sprintf("%s: %v: nothing written, the terminal is closed", name, err)}
	}
	return cfg, nil
}

// config is the config of the project at root (Server.Config when a test supplies it).
func (s *Server) config(root string) (*config.Config, error) {
	if s.Config != nil {
		return s.Config(root)
	}
	return config.Load(root)
}

// pasteLimit is the longest paste cfg's terminal takes whole (terminal.Descriptor.PromptMax; 0: none known).
func pasteLimit(cfg *config.Config) int {
	if t, ok := terminal.Of(cfg.TerminalKind()); ok {
		return t.PromptMax
	}
	return 0
}

// termOpen is the pane of agent in the project named name, opened for the terminal view (Server.Term, bound to ctx),
// or the refusal as its end message (termEnd): no project or one obor does not register (no_project), no agent
// (no_agent), a config that does not load (unreadable), no terminal stream (unreadable), and the pane's refusals as the
// screen read gives them (screenCode: no_agent, not_identified, unreadable). A read: web.control off does not refuse it,
// the socket's input messages are refused as they come.
func (s *Server) termOpen(ctx context.Context, name, agent string) (project.Project, TermPane, error) {
	p, missing := s.projectNamed(name)
	if missing != "" {
		return p, TermPane{}, &termEnd{codeNoProject, missing}
	}
	if agent == "" {
		return p, TermPane{}, &termEnd{wire.PromptNoAgent, "missing agent"}
	}
	if _, err := s.config(p.Root); err != nil {
		return p, TermPane{}, &termEnd{codeUnreadable, fmt.Sprintf("%s: %v", p.Name, err)}
	}
	if s.Term == nil {
		return p, TermPane{}, &termEnd{codeUnreadable, "obor web has no terminal stream"}
	}
	tp, err := s.Term(ctx, p.Root, agent)
	if err != nil {
		return p, TermPane{}, &termEnd{screenCode(err), err.Error()}
	}
	return p, tp, nil
}

// termPing is the socket's keepalive: a ping every termPingEvery, closed on no pong within termPongWait (a test's
// Server sets shorter ones).
func (s *Server) termPing() (every, wait time.Duration) {
	every, wait = termPingEvery, termPongWait
	if s.pingEvery > 0 {
		every = s.pingEvery
	}
	if s.pongWait > 0 {
		wait = s.pongWait
	}
	return every, wait
}

// termNudgeEvery is how often a dialog key typed in the terminal wakes the agent's streams, at most.
const termNudgeEvery = 250 * time.Millisecond

// walkHeld is the refusal of typed bytes while a keys-face walk of this obor web holds the agent (walkMark).
const walkHeld = "the page is answering"

// typeRefusal is why the strokes ss may not be typed into the connection's agent now ("": they may; none to type:
// ""): the role table's (termRole.check) with the message's config, then this obor web's walk mark on the agent in
// the project at root.
func (s *Server) typeRefusal(ctx context.Context, role *termRole, root string, cfg *config.Config, ss []stroke) string {
	if len(ss) == 0 {
		return ""
	}
	if why := role.check(ctx, cfg, ss); why != "" {
		return why
	}
	if s.walks.held(root, role.agent) {
		return walkHeld
	}
	return ""
}

// inputRefusal is why an input that is no typed stroke may not go to the connection's agent now ("": it may): the
// role table's (termRole.checkInput: answer, a dialog's key, a click or a drag) with the message's config, then this
// obor web's walk mark.
func (s *Server) inputRefusal(ctx context.Context, role *termRole, root string, cfg *config.Config, answer bool) string {
	if why := role.checkInput(ctx, cfg, answer); why != "" {
		return why
	}
	if s.walks.held(root, role.agent) {
		return walkHeld
	}
	return ""
}

// pressRefusal is why this view may not hand the pane's program a press now ("": it may): web.control off, the role
// table's rule (a press, a release and a drag are a dialog's key), or this obor web's walk mark. It gates the mouse
// mode the view is told as well: a view that may not press is told the program takes no mouse reports from it.
func (s *Server) pressRefusal(ctx context.Context, role *termRole, root string, cfg *config.Config) string {
	if !cfg.WebControlOn() {
		return controlOff
	}
	return s.inputRefusal(ctx, role, root, cfg, true)
}

// termRole is the role table's read of a terminal connection's agent: its class from the first read that lists it,
// kept for the connection; the class's Can with the config each message read (wire.WebControls), so web.control turned
// on while the socket is open reaches the next decision; and its status, read only where the decision needs it (a
// dialog key a worker or the integrator sends), at most once a second.
type termRole struct {
	agent string
	read  func(context.Context) (AgentRow, *Unavailable)
	row   AgentRow // the identity the first read gave; each later read's status
	ok    bool
	at    time.Time // when row was last read
	why   string    // why that read failed ("" when it did not)
}

// termStatusEvery is how often a decision that needs the agent's status reads it, at most.
const termStatusEvery = time.Second

// load reads the agent's row at the upgrade: the first that lists it keeps its identity (the name and class); why it
// did not ("" it did).
func (r *termRole) load(ctx context.Context) string { return r.fresh(ctx) }

// fresh reads the row now, bounded by askTimeout: the first read that lists the agent keeps its class, a later one
// gives its status; why the read failed ("" when it did not).
func (r *termRole) fresh(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	row, u := r.read(ctx)
	r.at = time.Now()
	if u != nil {
		r.why = u.Error
		return r.why
	}
	r.why = ""
	if r.ok {
		r.row.Status = row.Status
	} else {
		r.row, r.ok = row, true
	}
	return ""
}

// unknown is the refusal of a decision the row could not be read for: no class, status or permission is guessed.
func (r *termRole) unknown() string {
	return fmt.Sprintf("%s's role or status is not read (%s): nothing typed", r.agent, r.why)
}

// can is the agent's class's verbs with cfg's web.control (wire.WebControls, by the class kept at the upgrade), the
// identity read first if the upgrade's read did not list the agent; why: what could not be read ("" when it could).
func (r *termRole) can(ctx context.Context, cfg *config.Config) (Can, string) {
	if !r.ok && time.Since(r.at) >= termStatusEvery {
		r.fresh(ctx)
	}
	if !r.ok {
		return Can{}, r.unknown()
	}
	return canOf(r.row.Role, cfg), ""
}

// status is the agent's status for a decision that needs it, read at most once a second; why: what could not be read.
func (r *termRole) status(ctx context.Context) (string, string) {
	if time.Since(r.at) >= termStatusEvery {
		r.fresh(ctx)
	}
	if r.why != "" {
		return "", r.unknown()
	}
	return r.row.Status, ""
}

// check is why ss may not be typed by the role table (mayType): the class's Can with cfg, and the row's status read
// first where the rule needs it. A read that fails refuses: no class, status or permission is guessed.
func (r *termRole) check(ctx context.Context, cfg *config.Config, ss []stroke) string {
	can, why := r.can(ctx, cfg)
	if why != "" {
		return why
	}
	row := AgentRow{Name: r.agent, Role: r.row.Role, Can: can}
	if needsStatusType(can, ss) {
		if row.Status, why = r.status(ctx); why != "" {
			return why
		}
	}
	return mayType(row, ss)
}

// checkInput is why an input that is no typed stroke may not be sent by the role table (mayTake), its Can and status
// as check's.
func (r *termRole) checkInput(ctx context.Context, cfg *config.Config, answer bool) string {
	can, why := r.can(ctx, cfg)
	if why != "" {
		return why
	}
	row := AgentRow{Name: r.agent, Role: r.row.Role, Can: can}
	if needsStatusAnswer(can) && answer {
		if row.Status, why = r.status(ctx); why != "" {
			return why
		}
	}
	return mayTake(row, answer)
}

// needsStatusType: the rule's answer on ss reads the agent's status: every stroke is a dialog key, on a class that
// takes a dialog key but cannot be prompted (a worker, the integrator).
func needsStatusType(can Can, ss []stroke) bool {
	if !needsStatusAnswer(can) {
		return false
	}
	for _, s := range ss {
		if !dialogKeys(s) {
			return false
		}
	}
	return true
}

// needsStatusAnswer: the rule's answer reads the agent's status: a class that takes a dialog key (answer) but cannot
// be prompted, a worker or the integrator.
func needsStatusAnswer(can Can) bool { return can.Answer && !can.Prompt }

// mayType is the role table's rule (N21) on the strokes ss into row's agent: "" when they may be typed, else the
// refusal the terminal's bar shows. A row that can be prompted (lead, role, drive) takes them all; any row with no
// answer is view only; any other takes only a dialog's keys (port.AnswerKey, never a text, a paste or a new line), and
// those only while its status is blocked: a dialog serve reads as working (agy on herdr) is refused, answered in its
// terminal.
func mayType(row AgentRow, ss []stroke) string {
	for _, s := range ss {
		if !dialogKeys(s) {
			return mayTake(row, false)
		}
	}
	return mayTake(row, true)
}

// mayTake is the role table's rule on an input that is no typed stroke: answer, a dialog's key (a click or a drag, as
// Enter answers a dialog), or other input (a scroll that reaches the program, no dialog key). A row that can be
// prompted takes it; a row with no answer is view only; any other takes a dialog's key only while its status is
// blocked, and other input not at all.
func mayTake(row AgentRow, answer bool) string {
	if row.Can.Prompt {
		return ""
	}
	if !row.Can.Answer {
		return row.Name + " is view only: obor web types nothing into its pane"
	}
	if !answer {
		return row.Name + " takes no typed text (Resume its task)"
	}
	if row.Status != "blocked" {
		return row.Name + " is not at a dialog as serve reads it: answer in its terminal"
	}
	return ""
}

// dialogKeys: s is keys, each one a dialog's (port.AnswerKey).
func dialogKeys(s stroke) bool {
	if len(s.Keys) == 0 {
		return false
	}
	for _, k := range s.Keys {
		if !port.AnswerKey(k) {
			return false
		}
	}
	return true
}

// dialogKeyAlone: ss is one dialog key typed alone (Enter, Esc, Tab, Space, a digit, an arrow), a key that may move a
// dialog the keys face shows.
func dialogKeyAlone(ss []stroke) bool {
	return len(ss) == 1 && len(ss[0].Keys) == 1 && dialogKeys(ss[0])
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

// ctrlKeys are the names of the control bytes no letter names: NUL (Ctrl+@) and the four above Ctrl+Z, which the
// terminal's Ctrl with \, ], ^ or _ sends.
var ctrlKeys = map[byte]string{0x00: "ctrl+@", 0x1c: "ctrl+\\", 0x1d: "ctrl+]", 0x1e: "ctrl+^", 0x1f: "ctrl+_"}

// strokes is what the page's typed bytes are, in order: a bracketed paste a paste (its CR LF and CR as LF; an empty
// one nothing), each key a terminal emulator encodes (CR Enter, LF a new line (port.KeyNewline: Ctrl+J), Tab,
// Backspace, Esc, an arrow, a ctrl+ letter or the control bytes around them: csiKeys, the letters and ctrlKeys; Alt
// with a key, which the legacy keyboard sends as Esc before it: one alt+ key, never an Esc and a text the program may
// read apart) a key, a digit or a space typed alone a key (the dialog keys every terminal types alike: port.AnswerKey),
// and any other run of text a text. An escape sequence obor has no name for (a terminal's reply to a query, a focus
// report) and a control string (OSC, DCS: a reply too) are dropped: no keystroke. rest is a paste whose end is not in
// b, from its start: the page's next message carries the rest of it.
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
		case c == 0x1b && i+1 < len(b) && bytes.IndexByte([]byte("]P_^"), b[i+1]) >= 0:
			// a control string (OSC, DCS, APC, PM): a terminal's reply, up to its BEL or ST, dropped
			j := i + 2
			for j < len(b) && b[j] != 0x07 && !(b[j] == 0x1b && j+1 < len(b) && b[j+1] == '\\') {
				j++
			}
			i = min(len(b), j+1)
			if j < len(b) && b[j] == 0x1b {
				i = j + 2
			}
		case c == 0x1b && i+1 < len(b) && b[i+1] == 0x7f:
			key("alt+backspace")
			i += 2
		case c == 0x1b && i+1 < len(b) && b[i+1] > ' ' && b[i+1] < 0x7f:
			key("alt+" + string(b[i+1]))
			i += 2
		case c == 0x1b:
			key(port.KeyEsc)
			i++
		case c == '\r':
			key(port.KeyEnter)
			i++
		case c == '\n':
			key(port.KeyNewline) // Ctrl+J: a new line, never a submit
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
		case c <= 0x1f:
			if k, ok := ctrlKeys[c]; ok {
				key(k)
			}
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

// take is the strokes of b after the paste waiting in pending (strokes), the start of a paste whose end is not in it
// kept in pending; a paste whose end does not come within wsMaxMessage bytes is dropped, with its error.
func (in *termInput) take(b []byte) ([]stroke, error) {
	ss, rest := strokes(append(in.pending, b...))
	in.pending = rest
	if len(rest) > wsMaxMessage {
		in.pending = nil
		return ss, fmt.Errorf("a paste over %d bytes: nothing pasted", wsMaxMessage)
	}
	return ss, nil
}

// typeAll types ss into the pane in order, stopping at the first error (typeStroke): keys through SendKeys, a text
// through Write without Enter, and a paste through one Write without Enter, its newlines in it. A paste is never typed
// as keys (each newline an Enter would send the lines before it): one longer than pasteMax (0: no limit known) is
// refused, nothing of it typed.
func (in *termInput) typeAll(ctx context.Context, ss []stroke, pasteMax int) error {
	for _, s := range ss {
		if err := typeStroke(ctx, in.c, in.pane, s, pasteMax); err != nil {
			return err
		}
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

// typeStroke types s into pane (termInput.typeAll). A text or paste the terminal refused before sending (port.Unsent:
// hc's, one it cannot type whole) is said as refused, nothing of it typed; any other Write error is mayHaveSent. Either
// way it is never typed again as keys: a paste's newlines would each be an Enter, and a text could be there twice.
func typeStroke(ctx context.Context, c port.PaneControl, pane string, s stroke, pasteMax int) error {
	switch {
	case len(s.Keys) > 0:
		return c.SendKeys(ctx, pane, s.Keys...)
	case s.Paste && pasteMax > 0 && len(s.Text) > pasteMax:
		return fmt.Errorf("a paste of %d bytes; this terminal takes at most %d whole: nothing pasted", len(s.Text),
			pasteMax)
	}
	err := c.Write(ctx, pane, s.Text, false)
	switch {
	case err == nil:
		return nil
	case port.Unsent(err) && s.Paste:
		return fmt.Errorf("the paste was refused, nothing of it typed (a paste goes whole, never as keys): %w", err)
	case port.Unsent(err):
		return fmt.Errorf("the text was refused, nothing of it typed: %w", err)
	}
	return mayHave(err)
}
