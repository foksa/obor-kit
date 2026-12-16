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
// Who may type (the role table, decideInput): the agent's class (lead, role, drive, worker or the integrator) is kept
// from the upgrade, and each input message reads the project's config once and takes the class's Can from that read
// (wire.WebControls), since web.control can be turned on while the socket is open. The agent's row is read only where
// a decision needs its status (a dialog key, a click or a drag a worker or the integrator sends), read again for each
// such decision with a short timeout: no status is kept. One function decides every input message (decideInput). A
// text, a paste and a new line go only where the class can be prompted (lead, role, drive), which takes every key too;
// a lane worker takes only a dialog's keys (port.AnswerKey, and a click or a drag, which is a dialog's
// press) and only while serve's status says it is blocked; the integrator takes a dialog's key too (its answer, the
// role table) and no text. The PageUp/PageDown a scroll sends the program are input that is no dialog key: only a row
// that can be prompted takes them. The wheel is viewing (it scrolls, it cannot press anything), so every row takes it
// while web.control is on.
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
// "ctrl":bool,"mode":"on"|"off"} (b: 0 left, 1 middle, 2 right; the cell under the pointer, 1-based; the modifiers held;
// the mode the page believed when it sent the press the event belongs to), or
// {"type":"mouse","action":"wheel","lines":n,"col":c,"row":r,...} (the wheel turned n rows over that cell: the page
// sends the wheel so while the program takes the mouse, the scroll message otherwise) goes to the pane through the
// terminal (TermPane.Mouse, port.PaneMouser), which sends it as SGR mouse reports where the program asked for them (a
// motion where it asked for motion) and nothing elsewhere. A press, a release and a drag are input under the role
// rule (a click is a dialog's key); a wheel is viewing, taken by every row. Input
// takes the scroll's path from there: gathered with the scroll messages and carried out by the same goroutine, in
// order, a motion that follows a motion replacing it (termScrolls). The mode the server sends at the upgrade, after
// each mouse message, and on its own when a decision for any message reads another answer than the mode last sent (a
// status or web.control that changed), {"type":"mouse","on":bool,"motion":bool}, means "the program takes the mouse
// from this view": web.control and the role rule gate it, so a view that may not hand the program a press is told off
// (and the page keeps its own selection and links). A press, a release or a drag the rule refuses is dropped and
// answered with the mode off, no line; one the page sent under the mode off (it began the page's own selection) never
// reaches the program, even where the rule takes it now: it is answered with the fresh mode, and the page's next press
// goes by it. A message out of range, or one the terminal refused, is {"type":"mouse","error":"..."}.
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
//
// Seen: the page's text message {"type":"seen"} reports that its page is visible and focused on this terminal view (at
// once when that holds and every ~10 s while it lasts). obor web passes each one on to the agent's project serve as a
// wire.SeenReq for the agent (best effort: a serve that is not running or a failed call is dropped); serve counts the
// owner as looking at the agent's pane while the report is fresh. It is viewing, not input: web.control does not gate
// it and nothing is typed into the pane.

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
	"time"
	"unicode/utf8"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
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
	if o := s.originCheck(r); o != "" {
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
	role.load(ctx) // the class at the upgrade; a read that fails is taken again by the next decision
	// told: the mode this view was told last lets a press reach the program (decideInput's press)
	told := false
	if tp.Mouse != nil {
		cfg, refused := s.termControl(p.Root, p.Name)
		if refused != nil {
			wsEnd(ws, refused)
			return
		}
		// which mouse reports the view takes, for the page's first click (after the Fit message): a press's decision now
		told = s.decideInput(ctx, role, cfg, inputMsg{kind: inputButton, pageOn: true}).press == pressYes
		c.scrolls.readMouse(told)
	}
	go func() {
		defer cancel()
		in := &termInput{c: tp.Control, pane: tp.Pane}
		refuse := func(err error) {
			b, _ := json.Marshal(termMsg{Type: "error", Error: err.Error()})
			_ = ws.write(wsText, b)
		}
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
			f, ctl := ctlOf(op, msg)
			var m inputMsg
			var ev port.MouseEvent
			var over error
			switch {
			case ctl && (f.Type == "scroll" || f.Type == "bottom"):
				m.kind = inputScroll
			case ctl && f.Type == "seen":
				s.seen(ctx, p, agent)
				continue
			case ctl && f.Type == "mouse":
				var why string
				if ev, why = mouseOf(f); why != "" {
					sendMouse(ws, port.MouseMode{}, why)
					continue
				}
				m = inputMsg{kind: inputButton, pageOn: f.Mode == "on"}
				if ev.Wheel != 0 {
					m.kind = inputWheel
				}
			case ctl && f.Type == "newline":
				m.ss = []stroke{{Keys: []string{port.KeyNewline}}}
			case ctl: // fit, unfit, restore
				// unfit and restore give the pane its size back, as `obor fit off` does: web.control does not gate
				// them; a Fit resizes the program and does
				if f.Type == "fit" && !cfg.WebControlOn() {
					refuse(errors.New(controlOff))
					continue
				}
				if err := s.termFit(key, v, c, f); err != nil {
					e := s.fits.state(key, v)
					e.Why = err.Error()
					c.sendFit(e)
				}
				continue
			case op == wsText:
				// the page types as binary: a text message that is no control message is skew, never bytes typed
				refuse(errors.New(textNoControl))
				continue
			default:
				m.ss, over = in.take(msg)
			}
			d := s.decideInput(ctx, role, cfg, m)
			may := told // the mode the view takes now: the decision's, where it read one
			if d.press != pressUnread {
				may = d.press == pressYes
			}
			switch m.kind {
			case inputScroll:
				// viewing where the terminal scrolls its own scrollback, input where its branch reaches the program:
				// the adapter says which, so the rule goes there
				c.scrolls.add(f, d.rule, d.why)
			case inputWheel:
				if d.act == actRefuse {
					sendMouse(ws, port.MouseMode{}, d.why) // the bar's line
					break
				}
				c.scrolls.addMouse(ev, may)
				told = may
			case inputButton:
				// handed on, or answered with the mode alone (a press that may not reach the program, or one the page
				// sent under the mode off), no line
				if d.act == actGo {
					c.scrolls.addMouse(ev, may)
				} else {
					c.scrolls.readMouse(may)
				}
				told = may
			default:
				err := error(nil)
				if d.act == actRefuse {
					in.pending = nil
					err = errors.New(d.why)
				} else if err = in.typeAll(ctx, m.ss, pasteLimit(cfg)); err == nil {
					err = over
				}
				if err != nil {
					refuse(err)
				}
			}
			// the decision read another mode than the view was told (a status or web.control that changed): the fresh
			// mode goes on its own, after the message's own answer, so the page need not wait for a click to learn it
			if tp.Mouse != nil && may != told {
				c.scrolls.readMouse(may)
				told = may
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
// which mouse reports it takes: off where this view may not hand the program a press (with no events to hand on, no
// call). A terminal that cannot hand it the mouse takes none, and a call it refused is the mouse message's error.
func (c *termConn) mouse(ctx context.Context, m mouseState) {
	if c.tp.Mouse == nil || !m.mayPress && len(m.events) == 0 {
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
// and {"type":"bottom"} back to the live screen (Scroll), {"type":"mouse",...} is a mouse event on a cell (Mouse,
// mouseOf) with the mode the page believed when it sent it (mode: "on" the program takes the mouse from this view;
// anything else is off), and {"type":"seen"} reports the page visible and focused on the view (Seen).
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
	Mode   string `json:"mode"`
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
	case "fit", "unfit", "restore", "newline", "scroll", "bottom", "mouse", "seen":
		return f, true
	}
	return ctlReq{}, false
}

// seen tells the project's serve that agent's terminal view is visible and focused (the page's {"type":"seen"}): a
// wire.SeenReq for the envelope's Agent, sent to the project's serve (Server.Call, else serveCall). Best effort: a
// serve that is not running or a failed call is dropped, the page reporting again in ~10 s.
func (s *Server) seen(ctx context.Context, p project.Project, agent string) {
	call := s.Call
	if call == nil {
		call = serveCall
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	_, _ = call(ctx, p.Root, &wire.SeenReq{Envelope: wire.Envelope{Root: p.Root, Agent: agent, CallID: wire.NewCallID()}})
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

// screenCode is the v1 code of a launch read's refusal: launch.ErrUnknownAgent is no_agent, its ErrNoPane
// not_identified, and anything else (the terminal, a config that does not load) unreadable.
func screenCode(err error) string {
	switch {
	case errors.Is(err, launch.ErrUnknownAgent):
		return wire.PromptNoAgent
	case errors.Is(err, launch.ErrNoPane):
		return wire.PromptNotIdentified
	default:
		return codeUnreadable
	}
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

// pageOff is why a press, a release or a drag the page sent while it believed the program took no mouse from this
// view goes nowhere: the page began its own selection (or a tap) with it, so it never reaches the program; the page is
// answered with the mode the view takes now, and its next press goes by that.
const pageOff = "the page sent it under the mode off: its own selection"

// inputKind is what an input message is to the decision (decideInput).
type inputKind int8

const (
	inputTyped  inputKind = iota // typed bytes or a new line, as strokes
	inputScroll                  // a scroll or a bottom: the terminal's branch says whether it reaches the program
	inputWheel                   // a wheel over a program that takes the mouse: viewing
	inputButton                  // a press, a release or a drag: a dialog's key
)

// inputMsg is one input message as decideInput takes it: its kind, its strokes (inputTyped), and for a press, a
// release or a drag the mode the page believed when it sent it (pageOn: the program takes the mouse from this view).
type inputMsg struct {
	kind   inputKind
	ss     []stroke
	pageOn bool
}

// inputAct is what the socket does with an input message.
type inputAct int8

const (
	actGo     inputAct = iota // it goes to the pane: typed, handed on, or a scroll with its rule
	actRefuse                 // refused with its line: a typed message's error, a wheel's mouse error
	actMode                   // a press, a release or a drag that goes nowhere: answered with the mode now, no line
)

// pressRead is whether this view may hand the program a press now, as one decision read it: the mode the view is told.
type pressRead int8

const (
	pressUnread pressRead = iota // the decision read nothing that says (a worker's wheel or text: no status read)
	pressYes
	pressNo
)

// inputDecision is decideInput's answer: what the socket does (act), the line (a refusal's; for a scroll, why its
// branch into the program is refused), a scroll's rule, and whether a press may reach the program now (press).
type inputDecision struct {
	act   inputAct
	why   string
	rule  port.ScrollRule
	press pressRead
}

// decideInput is the one input decision (the role table, N21) on the input message m to the connection's agent. It
// decides from the class kept at the upgrade (role), cfg's web.control (read with the message), the agent's status read
// now for this decision where the class's rule depends on it (a dialog key, a press, a release or a drag to a worker or
// the integrator; never for the lead, a role or a drive agent, nor for a text, a scroll or a wheel, which the rule
// answers without it), and for a press, a release or a drag the mode the page believed. No status is kept between
// decisions.
//
// web.control off: every input refused (a press, a release or a drag answered with the mode off), a scroll only where
// the terminal scrolls its own scrollback. On: the wheel is viewing, every row takes it; a text, a paste, a new line
// and a scroll into the program only a row that can be prompted (mayType, mayTake); a dialog's key, a press, a release
// and a drag a row that can be prompted, or one that answers while its status is blocked; and a press, a release or a
// drag the page sent under the mode off never reaches the program: it is answered with the mode, so the page's next
// press goes by it. A class or status that could not be read refuses (unread): nothing is guessed.
func (s *Server) decideInput(ctx context.Context, role *termRole, cfg *config.Config, m inputMsg) inputDecision {
	if !cfg.WebControlOn() {
		d := inputDecision{act: actRefuse, why: controlOff, press: pressNo}
		switch m.kind {
		case inputScroll:
			d.act = actGo // its rule writes nothing: the terminal's own scrollback only
		case inputButton:
			d.act = actMode
		}
		return d
	}
	if m.kind == inputTyped && len(m.ss) == 0 {
		return inputDecision{} // nothing to type yet: a paste whose end has not come
	}
	can, why := role.can(ctx, cfg)
	if why != "" {
		return unread(m.kind, why)
	}
	row := AgentRow{Name: role.agent, Role: role.class, Can: can}
	answer := m.kind == inputButton || m.kind == inputTyped && allDialogKeys(m.ss)
	byStatus := can.Answer && !can.Prompt // a worker, the integrator: a dialog's key goes only while it is blocked
	if byStatus && answer {
		if row.Status, why = role.status(ctx); why != "" {
			return unread(m.kind, why)
		}
	}
	d := inputDecision{press: pressUnread}
	if !byStatus || answer {
		d.press = pressNo
		if mayTake(row, true) == "" {
			d.press = pressYes
		}
	}
	switch m.kind {
	case inputWheel:
		return d
	case inputScroll:
		d.why = mayTake(row, false)
		d.rule = port.ScrollRule{Control: true, Input: d.why == ""}
		return d
	case inputTyped:
		d.why = mayType(row, m.ss)
	case inputButton:
		if d.why = mayTake(row, true); d.why == "" && !m.pageOn {
			d.why = pageOff
		}
	}
	switch {
	case d.why == "":
	case m.kind == inputButton:
		d.act = actMode
	default:
		d.act = actRefuse
	}
	return d
}

// unread is the decision on an input of kind when the agent's class or status could not be read (why): no input goes,
// a press is answered with the mode off; a wheel (viewing) and a scroll of the terminal's own scrollback still go.
func unread(kind inputKind, why string) inputDecision {
	d := inputDecision{act: actRefuse, why: why, press: pressNo}
	switch kind {
	case inputWheel:
		d.act = actGo
	case inputScroll:
		d.act, d.rule = actGo, port.ScrollRule{Control: true}
	case inputButton:
		d.act = actMode
	}
	return d
}

// termRole is the role table's read of a terminal connection's agent: its class from the first read that lists it,
// kept for the connection (its Can comes from that class and each message's config, wire.WebControls), and its status
// read again for each decision that needs it (status).
type termRole struct {
	agent string
	read  func(context.Context) (AgentRow, *Unavailable)
	class string // the class the first read that listed the agent gave
	ok    bool   // a read listed the agent
}

// fresh reads the agent's row now, bounded by askTimeout: the first read that lists it keeps its class; why the read
// failed ("" when it did not): no class, status or permission is guessed.
func (r *termRole) fresh(ctx context.Context) (AgentRow, string) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	row, u := r.read(ctx)
	if u != nil {
		return AgentRow{}, fmt.Sprintf("%s's role or status is not read (%s): nothing typed", r.agent, u.Error)
	}
	if !r.ok {
		r.class, r.ok = row.Role, true
	}
	return row, ""
}

// load reads the agent's row at the upgrade, for its class; why it did not ("" it did).
func (r *termRole) load(ctx context.Context) string {
	_, why := r.fresh(ctx)
	return why
}

// can is the class's verbs with cfg's web.control (wire.WebControls), the class read first where no read listed the
// agent yet; why: what could not be read ("" when it could).
func (r *termRole) can(ctx context.Context, cfg *config.Config) (Can, string) {
	if !r.ok {
		if _, why := r.fresh(ctx); why != "" {
			return Can{}, why
		}
	}
	return canOf(r.class, cfg), ""
}

// status is the agent's status read now, for one decision; why: what could not be read.
func (r *termRole) status(ctx context.Context) (string, string) {
	row, why := r.fresh(ctx)
	return row.Status, why
}

// allDialogKeys: every stroke of ss is keys, each one a dialog's (dialogKeys).
func allDialogKeys(ss []stroke) bool {
	for _, s := range ss {
		if !dialogKeys(s) {
			return false
		}
	}
	return true
}

// mayType is the role table's rule (N21) on the strokes ss into row's agent: "" when they may be typed, else the
// refusal the terminal's bar shows. A row that can be prompted (lead, role, drive) takes them all; any row with no
// answer is view only; any other takes only a dialog's keys (port.AnswerKey, never a text, a paste or a new line), and
// those only while its status is blocked: a dialog serve reads as working (agy on herdr) is refused, answered in its
// terminal.
func mayType(row AgentRow, ss []stroke) string { return mayTake(row, allDialogKeys(ss)) }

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

// csiBases are the keys an escape sequence names by its final byte: the arrows (SS3 or CSI), Home and End (CSI, bare
// or 1;<mod>), and F1-F4 (SS3, or CSI 1;<mod>).
var csiBases = map[byte]string{
	'A': port.KeyUp, 'B': port.KeyDown, 'C': port.KeyRight, 'D': port.KeyLeft,
	'H': "home", 'F': "end", 'P': "f1", 'Q': "f2", 'R': "f3", 'S': "f4",
}

// csiTildeKeys are the keys a `CSI <n>~` sequence names by its number, with or without a modifier.
var csiTildeKeys = map[int]string{
	3: "delete", 5: "pageup", 6: "pagedown",
	11: "f1", 12: "f2", 13: "f3", 14: "f4", 15: "f5", 17: "f6", 18: "f7", 19: "f8",
	20: "f9", 21: "f10", 23: "f11", 24: "f12",
}

// csiKey is the key the escape sequence seq (ESC, its introducer, its parameters and its final byte) names: an arrow,
// Home, End, PageUp, PageDown, Delete or F1-F12 without a modifier, and each of those with Shift, Alt or Ctrl as xterm
// encodes it (CSI 1;<mod> A..D, H or F, CSI 1;<mod> P..S, CSI <n>;<mod> ~). "" when obor names none: the keystroke
// drops (a terminal's reply to a query, a key beyond F12, a modifier obor has no name for).
func csiKey(seq string) string {
	if len(seq) < 3 || seq[0] != 0x1b {
		return ""
	}
	body, final := seq[2:len(seq)-1], seq[len(seq)-1]
	if body == "" && final == 'Z' {
		return "shift+tab"
	}
	n, mod := 1, 1
	if body != "" {
		p, m, ok := strings.Cut(body, ";")
		if !ok {
			m = "1"
		}
		var err error
		if n, err = strconv.Atoi(p); err != nil {
			return ""
		}
		if mod, err = strconv.Atoi(m); err != nil {
			return ""
		}
	}
	var base string
	if final == '~' {
		base = csiTildeKeys[n]
	} else if n == 1 {
		base = csiBases[final]
	}
	if base == "" {
		return ""
	}
	if mod == 1 {
		return base
	}
	if mods := keyMods(mod); mods != "" {
		return mods + base
	}
	return ""
}

// keyMods is xterm's modifier parameter as herdr's name for it: 1 plus Shift (1), Alt (2) and Ctrl (4), in herdr's
// order. "" for no modifier or one obor names none of (super, hyper, meta).
func keyMods(mod int) string {
	bits := mod - 1
	if bits < 1 || bits > 7 {
		return ""
	}
	var out []string
	if bits&4 != 0 {
		out = append(out, "ctrl")
	}
	if bits&2 != 0 {
		out = append(out, "alt")
	}
	if bits&1 != 0 {
		out = append(out, "shift")
	}
	return strings.Join(out, "+") + "+"
}

// ctrlKeys are the names of the control bytes no letter names: NUL (Ctrl+@) and the four above Ctrl+Z, which the
// terminal's Ctrl with \, ], ^ or _ sends.
var ctrlKeys = map[byte]string{0x00: "ctrl+@", 0x1c: "ctrl+\\", 0x1d: "ctrl+]", 0x1e: "ctrl+^", 0x1f: "ctrl+_"}

// strokes is what the page's typed bytes are, in order: a bracketed paste a paste (its CR LF and CR as LF; an empty
// one nothing), each key a terminal emulator encodes (CR Enter, LF a new line (port.KeyNewline: Ctrl+J), Tab,
// Backspace, Esc, an arrow, Home, End, PageUp, PageDown, Delete or F1-F12 with Shift, Alt or Ctrl, a ctrl+ letter or
// the control bytes around them: csiKey, the letters and ctrlKeys; Alt with a key, which the legacy keyboard sends
// as Esc before it: one alt+ key, never an Esc and a text the program may read apart) a key, a digit or a space typed
// alone a key (the dialog keys every terminal types alike: port.AnswerKey), and any other run of text a text. An
// escape sequence obor has no name for (a terminal's reply to a query, a focus report) and a control string (OSC,
// DCS: a reply too) are dropped: no keystroke. rest is a paste whose end is not in b, from its start: the page's next
// message carries the rest of it.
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
			if k := csiKey(string(b[i:j])); k != "" {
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
