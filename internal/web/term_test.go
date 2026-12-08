package web

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/herdr/herdrtest"
	"obor/internal/launch"
	"obor/internal/rex"
	"obor/internal/testkit"
	"obor/internal/view"
)

// typedControl is a pane control that records what is typed (SendKeys, Write) and nothing else.
type typedControl struct {
	port.PaneControl
	mu    sync.Mutex
	typed []string
	noTxt bool  // Write refuses a text without Enter before sending it, as hc does one it cannot type whole (port.Unsent)
	lost  error // Write types the text, then fails with lost: its answer lost after the request went
}

func (c *typedControl) SendKeys(_ context.Context, pane string, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = append(c.typed, pane+" keys "+strings.Join(keys, ","))
	return nil
}

func (c *typedControl) Write(_ context.Context, pane, text string, submit bool) error {
	if c.noTxt && !submit {
		return unsentErr{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = append(c.typed, pane+" text "+text)
	return c.lost
}

// unsentErr is a refusal before sending (port.Unsent), as hc's Write without Enter of a text it cannot type whole.
type unsentErr struct{}

func (unsentErr) Error() string { return "no bracketed paste" }
func (unsentErr) Unsent() bool  { return true }

func (c *typedControl) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.typed...)
}

// wsClient is the test's end of a WebSocket: it masks what it sends. hello is the server's first message, its Fit
// message.
type wsClient struct {
	c     net.Conn
	r     *bufio.Reader
	hello fitMsg
}

// dialTerm opens the terminal WebSocket of agent on srv with origin; the response's status line and, on 101, the
// client, its first message (the Fit message) read into hello.
func dialTerm(t *testing.T, srv *httptest.Server, agent, origin string) (string, *wsClient) {
	t.Helper()
	return dialTermAs(t, srv, strings.TrimPrefix(srv.URL, "http://"), agent, origin)
}

// dialTermAs is dialTerm under Host host (the name the request arrives as).
func dialTermAs(t *testing.T, srv *httptest.Server, host, agent, origin string) (string, *wsClient) {
	t.Helper()
	status, ws := dialTermQuery(t, srv, host, "project=pj&agent="+agent, origin)
	if ws == nil {
		return status, nil
	}
	if op, b := ws.recv(t); op != wsText || json.Unmarshal(b, &ws.hello) != nil || ws.hello.Type != "fit" {
		t.Fatalf("first message %d %s, want the Fit message", op, b)
	}
	return status, ws
}

// dialTermQuery opens the terminal WebSocket with query under Host host: the response's status line and, on 101, the
// client, nothing read from it yet.
func dialTermQuery(t *testing.T, srv *httptest.Server, host, query, origin string) (string, *wsClient) {
	t.Helper()
	c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	req := "GET " + termPath + "?" + query + " HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\n" +
		"Connection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + key + "\r\nOrigin: " + origin + "\r\n\r\n"
	if _, err := c.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(resp.Body)
		return resp.Status + " " + string(body), nil
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	if got, want := resp.Header.Get("Sec-WebSocket-Accept"), base64.StdEncoding.EncodeToString(sum[:]); got != want {
		t.Fatalf("Sec-WebSocket-Accept %q, want %q", got, want)
	}
	return resp.Status, &wsClient{c: c, r: r}
}

// endOf reads the server's next message as the end message, then the close: the end message.
func (w *wsClient) endOf(t *testing.T) termMsg {
	t.Helper()
	op, b := w.recv(t)
	var m termMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "end" {
		t.Fatalf("message %d %s, want the end message", op, b)
	}
	if op, _ = w.recv(t); op != wsClose {
		t.Fatalf("after the end message: opcode %d, want close", op)
	}
	return m
}

// termRows gives s's rows read the lead (idle), the integrator (idle) and the lane's worker pj-l1 at workerStatus: the
// role table's read of the terminal socket. It returns the lead's name.
func termRows(t *testing.T, p *testkit.Project, s *Server, workerStatus string) string {
	t.Helper()
	cfg := p.Cfg()
	lead, integrator := cfg.AgentName("lead", ""), cfg.AgentName("integrator", "")
	if lead == "" || integrator == "" {
		t.Fatalf("precondition: the config names a lead and an integrator: %q %q", lead, integrator)
	}
	v := view.Project{Serve: view.Serve{Up: true, Project: true},
		Lead:   &view.Role{Role: "lead", Agent: lead, Status: "idle"},
		Roles:  []view.Role{{Role: "integrator", Agent: integrator, Status: "idle"}},
		Lanes:  []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: "pj-l1"}, AgentStatus: workerStatus}},
		Agents: []wire.AgentStatus{{Name: "pj-l1", Lane: "L-01", Task: "T-01", Status: workerStatus}}}
	s.Rows = rowsOf(p, v)
	return lead
}

// waitTyped waits up to 5 s for ctl to have typed want, and fails the test when it has not.
func waitTyped(t *testing.T, ctl *typedControl, want []string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !reflect.DeepEqual(ctl.all(), want) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := ctl.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("typed %q, want %q", got, want)
	}
}

// send writes one masked frame.
func (w *wsClient) send(t *testing.T, fin bool, op byte, payload []byte) {
	t.Helper()
	b0 := op
	if fin {
		b0 |= 0x80
	}
	mask := [4]byte{1, 2, 3, 4}
	h := []byte{b0, 0x80 | byte(len(payload))}
	h = append(h, mask[:]...)
	for i, c := range payload {
		h = append(h, c^mask[i%4])
	}
	if _, err := w.c.Write(h); err != nil {
		t.Fatal(err)
	}
}

// recv reads one server frame: its opcode and payload (the server never masks).
func (w *wsClient) recv(t *testing.T) (byte, []byte) {
	t.Helper()
	var h [2]byte
	if _, err := io.ReadFull(w.r, h[:]); err != nil {
		t.Fatal(err)
	}
	if h[1]&0x80 != 0 {
		t.Fatal("a masked server frame")
	}
	n := int(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		_, _ = io.ReadFull(w.r, b[:])
		n = int(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		_, _ = io.ReadFull(w.r, b[:])
		n = int(binary.BigEndian.Uint64(b[:]))
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(w.r, p); err != nil {
		t.Fatal(err)
	}
	return h[0] & 0x0F, p
}

// The WebSocket is taken as the other agent writes are: no handshake is a bad request and an Origin that is not the
// page's is refused, both before the handshake; after it, no such project is an end message with its code
// (no_project), the pane never opened. web.control off is no refusal: the socket streams (TestTermControlOff).
func TestTermRefusals(t *testing.T) {
	_, _, s := fixture(t)
	opened := 0
	s.Term = func(context.Context, string, string) (TermPane, error) { opened++; return TermPane{}, errors.New("no") }
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + termPath + "?project=pj&agent=pj-l1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a plain GET: %d, want 400", resp.StatusCode)
	}
	if status, _ := dialTerm(t, srv, "pj-l1", "http://evil.example"); !strings.HasPrefix(status, "403") ||
		!strings.Contains(status, "is not this page's") {
		t.Errorf("another Origin: %s, want 403", status)
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	for _, c := range []struct{ query, code, says string }{
		{"project=nope&agent=pj-l1", codeNoProject, "no such project: nope"},
	} {
		status, ws := dialTermQuery(t, srv, host, c.query, srv.URL)
		if ws == nil {
			t.Fatalf("%s: %s, want 101 and the end message", c.query, status)
		}
		if m := ws.endOf(t); m.Code != c.code || !strings.Contains(m.Error, c.says) {
			t.Errorf("%s: end %+v, want code %s saying %q", c.query, m, c.code, c.says)
		}
	}
	if opened != 0 {
		t.Errorf("the pane was opened %d times, want never", opened)
	}
}

// With obor web on its Tailscale address, the terminal WebSocket under that Host with the page's Origin from it
// (http://<tailscale ip>:<port>) is taken (101); another Origin under it is 403.
func TestTermOriginFromTailscaleListen(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	const ts = "100.67.51.2:8787"
	s.Listen = ts
	chunks := make(chan port.Chunk)
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: &typedControl{},
			Stream: &port.PaneStream{C: chunks, Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	if status, _ := dialTermAs(t, srv, ts, "pj-l1", "http://evil.example"); !strings.HasPrefix(status, "403") ||
		!strings.Contains(status, "is not this page's") {
		t.Errorf("another Origin under the Tailscale Host: %s, want 403", status)
	}
	status, ws := dialTermAs(t, srv, ts, "pj-l1", "http://"+ts)
	if ws == nil || !strings.HasPrefix(status, "101") {
		t.Fatalf("the Tailscale address's Origin: %s, want 101", status)
	}
	ws.c.Close()
}

// With web.control on the WebSocket relays the pane's stream (a paint message before a repaint's bytes, the bytes
// as a binary message) and types what the page sends, stroke by stroke: an arrow and a digit alone as keys, a text
// (here sent in two fragments) as a text, a ping answered on the way. The stream's end is an end message and the
// close; the pane's refusal is the screen read's code in an end message.
func TestTermStreamsAndTypes(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	lead := termRows(t, p, s, "working")
	chunks := make(chan port.Chunk, 4)
	ctl := &typedControl{}
	var mu sync.Mutex
	var end error
	s.Term = func(_ context.Context, _, agent string) (TermPane, error) {
		if agent != lead {
			return TermPane{}, launch.ErrUnknownAgent
		}
		errOf := func() error { mu.Lock(); defer mu.Unlock(); return end }
		return TermPane{Pane: "w1:p1", Control: ctl, Stream: &port.PaneStream{C: chunks, Err: errOf, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	if status, ws := dialTermQuery(t, srv, strings.TrimPrefix(srv.URL, "http://"), "project=pj&agent=nobody",
		srv.URL); ws == nil {
		t.Errorf("an unknown agent: %s, want 101 and the end message", status)
	} else if m := ws.endOf(t); m.Code != wire.PromptNoAgent {
		t.Errorf("an unknown agent: end %+v, want code no_agent", m)
	}
	status, ws := dialTerm(t, srv, lead, srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	chunks <- port.Chunk{Data: []byte("\x1b[2Jhello"), Repaint: true, Cols: 80, Rows: 24}
	op, b := ws.recv(t)
	var m termMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m != (termMsg{Type: "paint", Repaint: true, Cols: 80, Rows: 24}) {
		t.Fatalf("first message %d %s, want the 80x24 repaint's paint message", op, b)
	}
	if op, b = ws.recv(t); op != wsBinary || string(b) != "\x1b[2Jhello" {
		t.Fatalf("second message %d %q, want the bytes", op, b)
	}
	chunks <- port.Chunk{Data: []byte("more")}
	if op, b = ws.recv(t); op != wsBinary || string(b) != "more" {
		t.Fatalf("an increment: %d %q, want its bytes alone", op, b)
	}

	ws.send(t, true, wsBinary, []byte("\x1b[A"))
	ws.send(t, true, wsBinary, []byte("2"))
	ws.send(t, false, wsBinary, []byte("h"))
	ws.send(t, true, wsPing, []byte("p"))
	ws.send(t, true, wsContinuation, []byte("i"))
	ws.send(t, true, wsText, []byte(`{"type":"newline"}`)) // Shift+Enter: the key a new line is, not Enter
	if op, b = ws.recv(t); op != wsPong || string(b) != "p" {
		t.Fatalf("after a ping: %d %q, want its pong", op, b)
	}
	waitTyped(t, ctl, []string{"w1:p1 keys up", "w1:p1 keys 2", "w1:p1 text hi", "w1:p1 keys " + port.KeyNewline})

	mu.Lock()
	end = errors.New("the observer ended")
	mu.Unlock()
	close(chunks)
	if m := ws.endOf(t); m.Error != "the observer ended" || m.Code != "" {
		t.Fatalf("at the stream's end: %+v, want the end message with its error and no code", m)
	}
}

// A message of typed bytes is keys and texts in order: the keys a terminal emulator encodes (CR Enter, LF the new
// line, Tab, Backspace, Esc, arrows in both cursor modes, ctrl+ letters and the control bytes no letter names), a digit
// or space alone as a key, a text run as one text; an escape sequence obor has no name for (a query's reply) is
// dropped.
func TestStrokes(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []stroke
	}{
		{"\r", []stroke{{Keys: []string{"enter"}}}},
		{"\n", []stroke{{Keys: []string{port.KeyNewline}}}},
		{"1", []stroke{{Keys: []string{"1"}}}},
		{" ", []stroke{{Keys: []string{"space"}}}},
		{"a", []stroke{{Text: "a"}}},
		{"12", []stroke{{Text: "12"}}},
		{"\x1b", []stroke{{Keys: []string{"esc"}}}},
		{"\x1bOA\x1b[B\x1b[C\x1b[D\t\x7f\x03", []stroke{{Keys: []string{"up", "down", "right", "left", "tab", "backspace", "ctrl+c"}}}},
		{"\x00\x1c\x1d\x1e\x1f", []stroke{{Keys: []string{"ctrl+@", "ctrl+\\", "ctrl+]", "ctrl+^", "ctrl+_"}}}},
		{"hé llo\r", []stroke{{Text: "hé llo"}, {Keys: []string{"enter"}}}},
		{"\x1b[?1;2cok", []stroke{{Text: "ok"}}},
		{"\x1b[1;2D\x1b[Z", []stroke{{Keys: []string{"shift+left", "shift+tab"}}}},
		{"a\x1bb\x1b\x7f\x1b.", []stroke{{Text: "a"}, {Keys: []string{"alt+b", "alt+backspace", "alt+."}}}},
		{"\x1b]11;rgb:1c1c/1c1c/1c1c\x1b\\ok\x1b]10;rgb:0/0/0\x07\x1bP>|ghostty\x1b\\", []stroke{{Text: "ok"}}},
		{"\x1b[200~a\r\nb\rc\x1b[201~", []stroke{{Text: "a\nb\nc", Paste: true}}},
		{"x\x1b[200~p\x1b[201~y\x1b[200~\x1b[201~", []stroke{{Text: "x"}, {Text: "p", Paste: true}, {Text: "y"}}},
	} {
		got, rest := strokes([]byte(c.in))
		if !reflect.DeepEqual(got, c.want) || rest != nil {
			t.Errorf("strokes(%q) = %+v, rest %q; want %+v, no rest", c.in, got, rest, c.want)
		}
	}
	if got, rest := strokes([]byte("a\x1b[200~fir\nst")); !reflect.DeepEqual(got, []stroke{{Text: "a"}}) ||
		string(rest) != "\x1b[200~fir\nst" {
		t.Errorf("a paste with no end: %+v, rest %q; want the text before it, the paste from its start as rest", got, rest)
	}
}

// typeMsg types one message of the page's bytes as the socket does after the role check: its strokes (take), then
// each typed (typeAll); a paste over wsMaxMessage bytes is its error after the strokes before it.
func (in *termInput) typeMsg(ctx context.Context, b []byte, pasteMax int) error {
	ss, over := in.take(b)
	if err := in.typeAll(ctx, ss, pasteMax); err != nil {
		return err
	}
	return over
}

// A typed text the terminal refused before sending (port.Unsent) is said as refused, nothing of it typed, and is
// never typed as keys.
func TestTypedTextRefused(t *testing.T) {
	ctl := &typedControl{noTxt: true}
	err := (&termInput{c: ctl, pane: "t1"}).typeMsg(context.Background(), []byte("Ab c"), 0)
	if err == nil || !strings.Contains(err.Error(), "the text was refused, nothing of it typed") || !port.Unsent(err) {
		t.Errorf("a refused text: %v, want the refusal with its cause", err)
	}
	if got := ctl.all(); len(got) != 0 {
		t.Errorf("a refused text typed %q, want nothing (no keys)", got)
	}
}

// CR typed outside a paste is Enter, after the text typed before it; LF is the new line a terminal's Ctrl+J sends,
// never a submit.
func TestTypedNewlineIsNotEnter(t *testing.T) {
	ctl := &typedControl{}
	in := &termInput{c: ctl, pane: "t1"}
	for _, msg := range []string{"ls\r", "\n"} {
		if err := in.typeMsg(context.Background(), []byte(msg), 0); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := ctl.all(), []string{"t1 text ls", "t1 keys enter", "t1 keys " + port.KeyNewline}; !reflect.DeepEqual(got, want) {
		t.Errorf("typed %q, want %q", got, want)
	}
}

// A paste goes whole or not at all: one split across messages is one write once its end comes; one the terminal
// refused before sending (hc: a program with no bracketed paste), or one over the terminal's paste limit, is refused
// with nothing typed, never typed as keys.
func TestPasteWholeOrRefused(t *testing.T) {
	ctx := context.Background()
	ctl := &typedControl{}
	in := &termInput{c: ctl, pane: "t1"}
	if err := in.typeMsg(ctx, []byte("\x1b[200~first\n"), 0); err != nil {
		t.Fatal(err)
	}
	if got := ctl.all(); len(got) != 0 {
		t.Fatalf("a paste's first half typed %q, want nothing yet", got)
	}
	if err := in.typeMsg(ctx, []byte("second\x1b[201~\r"), 0); err != nil {
		t.Fatal(err)
	}
	if got, want := ctl.all(), []string{"t1 text first\nsecond", "t1 keys enter"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a split paste, then Enter: typed %q, want %q", got, want)
	}

	hc := &typedControl{noTxt: true}
	err := (&termInput{c: hc, pane: "t1"}).typeMsg(ctx, []byte("\x1b[200~first\nsecond\x1b[201~"), 0)
	if err == nil || !strings.Contains(err.Error(), "the paste was refused") {
		t.Errorf("a paste into hc: %v, want the refusal", err)
	}
	if got := hc.all(); len(got) != 0 {
		t.Errorf("a paste into hc typed %q, want nothing", got)
	}

	long := &typedControl{}
	err = (&termInput{c: long, pane: "t1"}).typeMsg(ctx, []byte("\x1b[200~123456\x1b[201~"), 5)
	if err == nil || !strings.Contains(err.Error(), "at most 5") {
		t.Errorf("a paste over the limit: %v, want the refusal naming it", err)
	}
	if got := long.all(); len(got) != 0 {
		t.Errorf("a paste over the limit typed %q, want nothing", got)
	}
}

// RV-356 #4: a Write that fails after its request went (herdr, Rex: the answer lost) may have typed the text, so the
// error says so neutrally, never "not typed", and a text is not typed again as keys (it would be there twice); a
// refusal before sending (hc) stays "nothing of it typed".
func TestWriteErrorAfterSendIsNeutral(t *testing.T) {
	ctx := context.Background()
	lost := errors.New("herdr pane.send_input: no answer")
	for _, msg := range []string{"\x1b[200~first\nsecond\x1b[201~", "ls"} {
		ctl := &typedControl{lost: lost}
		err := (&termInput{c: ctl, pane: "t1"}).typeMsg(ctx, []byte(msg), 0)
		if err == nil || !strings.HasPrefix(err.Error(), mayHaveSent) || !errors.Is(err, lost) ||
			strings.Contains(err.Error(), "not typed") || strings.Contains(err.Error(), "nothing of it typed") {
			t.Errorf("%q, its answer lost: %v, want %q with the cause", msg, err, mayHaveSent)
		}
		if got := ctl.all(); len(got) != 1 || strings.Contains(got[0], " keys ") {
			t.Errorf("%q, its answer lost: typed %q, want the one write, no keys after it", msg, got)
		}
	}
	err := (&termInput{c: &typedControl{noTxt: true}, pane: "t1"}).typeMsg(ctx,
		[]byte("\x1b[200~first\x1b[201~"), 0)
	if err == nil || !strings.Contains(err.Error(), "nothing of it typed") {
		t.Errorf("a paste hc refused before sending: %v, want nothing of it typed", err)
	}
}

// A bracketed paste of two lines reaches herdr as one pane.send_input of the text with its newline and no Enter: it
// waits in the pane, nothing run.
func TestPasteIntoHerdr(t *testing.T) {
	f := herdrtest.New()
	f.Shell("w1:p1", "", "")
	srv := herdrtest.ServeMem(t, f)
	in := &termInput{c: srv.Client(), pane: "w1:p1"}
	if err := in.typeMsg(context.Background(), []byte("\x1b[200~first\nsecond\x1b[201~"), 0); err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, r := range srv.Requests() {
		if strings.HasPrefix(r.Method, "pane.send") {
			sent = append(sent, r.Method+" "+string(r.Params))
		}
	}
	if want := []string{`pane.send_input {"pane_id":"w1:p1","text":"first\nsecond"}`}; !reflect.DeepEqual(sent, want) {
		t.Errorf("herdr got %q, want %q", sent, want)
	}
	if p := f.Pane("w1:p1"); p.Pending != "first\nsecond" {
		t.Errorf("the pane's pending input %q, want the paste unsent", p.Pending)
	}
}

// rexTyping is a pane control that types through a Rex client (its Write and SendKeys) and does nothing else.
type rexTyping struct {
	port.PaneControl
	cl *rex.Client
}

func (r rexTyping) Write(ctx context.Context, pane, text string, submit bool) error {
	return r.cl.Write(ctx, pane, text, submit)
}

func (r rexTyping) SendKeys(ctx context.Context, pane string, keys ...string) error {
	return r.cl.SendKeys(ctx, pane, keys...)
}

// A bracketed paste of two lines reaches Rex as one paste event of the text with its newline, and no Enter key.
func TestPasteIntoRex(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	stub := "#!/bin/sh\nprintf '%s %s %s\\n' \"$1\" \"$3\" \"$4\" >> '" + log + "'\n" +
		"case \"$3\" in target.resolve) printf '%s\\n' " +
		`'{"results":[{"status":"resolved","target":{"session_id":"s1","window_id":"w1"}}]}' ;; esac` + "\n"
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	in := &termInput{c: rexTyping{cl: &rex.Client{Bin: bin, Env: []string{"PATH=/usr/bin:/bin"}}}, pane: "block:b1"}
	if err := in.typeMsg(context.Background(), []byte("\x1b[200~first\nsecond\x1b[201~"), 0); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(l, "api target.resolve ") {
			calls = append(calls, l)
		}
	}
	want := []string{`api block.event {"block_id":"block:b1","event":{"type":"paste","payload":{"text":"first\nsecond"}},"session_id":"s1"}`}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("rex got %q, want %q", calls, want)
	}
}

// scrollOf reads the server's next message as a scroll message.
func (w *wsClient) scrollOf(t *testing.T) scrollMsg {
	t.Helper()
	op, b := w.recv(t)
	var m scrollMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "scroll" {
		t.Fatalf("message %d %s, want the scroll message", op, b)
	}
	return m
}

// back is a scroll message's rows above the bottom (-1: none in it).
func (m scrollMsg) back() int {
	if m.Back == nil {
		return -1
	}
	return *m.Back
}

// The page's scroll messages scroll the pane in the terminal (TermPane.Scroll: a wheel's rows, bottom as
// ScrollBottom), into a lane worker that takes no input and while a keys-face walk holds it: a scroll of the
// terminal's own scrollback is viewing, so it goes with no input, nothing typed, each answered
// with where the pane's view is ({"type":"scroll","back":n}); the watch's (TermPane.
// WatchScroll) comes at the upgrade and on each change it reports; a scroll the terminal refuses is the scroll
// message's error, and the connection stays.
func TestTermScroll(t *testing.T) {
	var mu sync.Mutex
	var scrolled []int
	watch := make(chan int, 4)
	s, ctl, ws, _ := termSocket(t, func(string) string { return "pj-l1" }, "working", func(s *Server) {
		term := s.Term
		s.Term = func(ctx context.Context, root, agent string) (TermPane, error) {
			tp, err := term(ctx, root, agent)
			tp.Scroll = func(_ context.Context, lines int, _ port.ScrollRule) (int, error) {
				mu.Lock()
				defer mu.Unlock()
				scrolled = append(scrolled, lines)
				if lines == 99 {
					return 0, errors.New("no such scroll")
				}
				return max(0, -lines), nil
			}
			tp.WatchScroll = func(context.Context) (<-chan int, error) {
				watch <- 0
				return watch, nil
			}
			return tp, err
		}
	})
	if m := ws.scrollOf(t); m.back() != 0 || m.Error != "" {
		t.Fatalf("at the upgrade: %+v, want back 0", m)
	}
	root := s.projects()[0].Root
	release := s.walks.hold(root, "pj-l1")
	defer release()
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
	if m := ws.scrollOf(t); m.back() != 3 {
		t.Errorf("after a scroll up of 3: %+v, want back 3", m)
	}
	watch <- 7 // scrolled in the terminal's own window
	if m := ws.scrollOf(t); m.back() != 7 {
		t.Errorf("after the watch's change: %+v, want back 7", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"bottom"}`))
	if m := ws.scrollOf(t); m.back() != 0 {
		t.Errorf("after bottom: %+v, want back 0", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":99}`))
	if m := ws.scrollOf(t); m.Error != "no such scroll" || m.Back != nil {
		t.Errorf("a refused scroll: %+v, want its error alone", m)
	}
	mu.Lock()
	got := slices.Clone(scrolled)
	mu.Unlock()
	if want := []int{-3, port.ScrollBottom, 99}; !reflect.DeepEqual(got, want) {
		t.Errorf("scrolled %v, want %v", got, want)
	}
	if typed := ctl.all(); len(typed) != 0 {
		t.Errorf("typed %q, want nothing: a scroll is no typing", typed)
	}
}

// The scroll messages that come while a scroll is in the terminal reach it as one scroll after it, their rows summed
// (a burst of a drag's messages is one terminal call); a bottom among them drops the rows before it and goes first;
// the reader is not held meanwhile (typed bytes are answered while the terminal scrolls).
func TestTermScrollMerges(t *testing.T) {
	var mu sync.Mutex
	var scrolled []int
	started, release := make(chan struct{}, 4), make(chan struct{})
	_, _, ws, _ := termSocket(t, func(string) string { return "pj-l1" }, "working", func(s *Server) {
		term := s.Term
		s.Term = func(ctx context.Context, root, agent string) (TermPane, error) {
			tp, err := term(ctx, root, agent)
			tp.Scroll = func(_ context.Context, lines int, _ port.ScrollRule) (int, error) {
				mu.Lock()
				first := len(scrolled) == 0
				scrolled = append(scrolled, lines)
				mu.Unlock()
				started <- struct{}{}
				if first {
					<-release // the terminal takes its time over the first scroll
				}
				return 0, nil
			}
			return tp, err
		}
	})
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-1}`))
	<-started
	for _, m := range []string{`{"type":"scroll","lines":-2}`, `{"type":"scroll","lines":-3}`, `{"type":"bottom"}`,
		`{"type":"scroll","lines":-4}`, `{"type":"scroll","lines":-5}`} {
		ws.send(t, true, wsText, []byte(m))
	}
	ws.send(t, true, wsBinary, []byte("x")) // typed: a lane worker takes none, and the refusal comes while the scroll holds
	if op, b := ws.recv(t); op != wsText || !strings.Contains(string(b), `"error"`) {
		t.Fatalf("%d %s, want the typed bytes' refusal while the first scroll is in the terminal", op, b)
	}
	close(release)
	for range 3 {
		if m := ws.scrollOf(t); m.Error != "" {
			t.Fatalf("a scroll's answer: %+v", m)
		}
	}
	mu.Lock()
	got := slices.Clone(scrolled)
	mu.Unlock()
	if want := []int{-1, port.ScrollBottom, -9}; !reflect.DeepEqual(got, want) {
		t.Errorf("scrolled %v, want %v: the first, then the bottom, then the rows after it in one", got, want)
	}
}

// A terminal that cannot scroll (no TermPane.Scroll) answers a scroll with the scroll message's error, and says
// nothing of where the view is.
func TestTermScrollUnavailable(t *testing.T) {
	_, _, ws, _ := termSocket(t, func(lead string) string { return lead }, "working", nil)
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-1}`))
	if m := ws.scrollOf(t); m.Error != "scrolling is not available on this terminal" || m.Back != nil {
		t.Errorf("a scroll: %+v, want the line that scrolling is not available", m)
	}
}

// mouseOf reads the server's next message as a mouse message.
func (w *wsClient) mouseOf(t *testing.T) mouseMsg {
	t.Helper()
	op, b := w.recv(t)
	var m mouseMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "mouse" {
		t.Fatalf("message %d %s, want the mouse message", op, b)
	}
	return m
}

// takes is a mouse message's mode as "on", "on+motion" or "off" ("none": no mode in it).
func (m mouseMsg) takes() string {
	switch {
	case m.On == nil || m.Motion == nil:
		return "none"
	case *m.On && *m.Motion:
		return "on+motion"
	case *m.On:
		return "on"
	}
	return "off"
}

// The page's mouse messages reach the pane through the terminal (TermPane.Mouse) as the wheel's do: from the lead,
// which takes them all, at the cell and button they name with their modifiers, a wheel with its rows, in order, a
// press and its release in one call; at the upgrade the mode is read alone (no events); each call is answered with the
// mode the view takes ({"type":"mouse","on":..,"motion":..}), off where the view may not hand the program a press; a
// message out of range (a wheel of no rows too), or a call the terminal refuses, is the mouse message's error, nothing
// typed. While a keys-face walk holds the agent a wheel still goes (viewing) and a click is dropped, the mode off.
func TestTermMouse(t *testing.T) {
	var mu sync.Mutex
	var calls [][]port.MouseEvent
	s, ctl, ws, lead := termSocket(t, func(lead string) string { return lead }, "working", func(s *Server) {
		term := s.Term
		s.Term = func(ctx context.Context, root, agent string) (TermPane, error) {
			tp, err := term(ctx, root, agent)
			tp.Mouse = func(_ context.Context, evs []port.MouseEvent) (port.MouseMode, error) {
				mu.Lock()
				defer mu.Unlock()
				calls = append(calls, evs)
				if len(evs) > 0 && evs[0].Button == 2 {
					return port.MouseMode{}, errors.New("pane gone")
				}
				return port.MouseMode{On: true}, nil
			}
			return tp, err
		}
	})
	if m := ws.mouseOf(t); m.takes() != "on" || m.Error != "" {
		t.Fatalf("at the upgrade: %+v, want the mode, on", m)
	}
	// the press and release go in one frame each, back to back: the call after the first holds the rest; then a wheel
	// over a cell with Ctrl
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":0,"action":"press","col":12,"row":7,"alt":true}`))
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":0,"action":"release","col":12,"row":7,"alt":true}`))
	ws.send(t, true, wsText, []byte(`{"type":"mouse","action":"wheel","lines":-6,"col":30,"row":4,"ctrl":true}`))
	got := 0
	for got < 3 {
		if m := ws.mouseOf(t); m.takes() != "on" {
			t.Fatalf("a click's answer: %+v, want on", m)
		}
		mu.Lock()
		got = 0
		for _, c := range calls[1:] {
			got += len(c)
		}
		mu.Unlock()
	}
	// a keys-face walk holds the lead: the wheel is viewing and goes, a click is input and is dropped, the view told
	// the mode is off
	release := s.walks.hold(s.projects()[0].Root, lead)
	ws.send(t, true, wsText, []byte(`{"type":"mouse","action":"wheel","lines":2,"col":5,"row":5}`))
	if m := ws.mouseOf(t); m.takes() != "off" || m.Error != "" {
		t.Errorf("a wheel while the walk holds the lead: %+v, want it to go, the mode off", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":0,"action":"press","col":12,"row":7}`))
	if m := ws.mouseOf(t); m.takes() != "off" || m.Error != "" {
		t.Errorf("a click while the walk holds the lead: %+v, want it dropped, the mode off, no line", m)
	}
	release()
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":3,"action":"press","col":1,"row":1}`))
	if m := ws.mouseOf(t); m.Error != "a mouse button 3: the buttons are 0 to 2" || m.takes() != "none" {
		t.Errorf("a button out of range: %+v, want its error alone", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"mouse","action":"wheel","lines":0,"col":1,"row":1}`))
	if m := ws.mouseOf(t); m.Error != "a mouse wheel of no rows" || m.takes() != "none" {
		t.Errorf("a wheel of no rows: %+v, want its error alone", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":2,"action":"press","col":1,"row":1}`))
	if m := ws.mouseOf(t); m.Error != "pane gone" || m.takes() != "none" {
		t.Errorf("a refused call: %+v, want its error alone", m)
	}
	mu.Lock()
	var evs []port.MouseEvent
	for _, c := range calls[1:] {
		evs = append(evs, c...)
	}
	read := calls[0]
	mu.Unlock()
	if len(read) != 0 {
		t.Errorf("the upgrade's read sent %+v, want no events", read)
	}
	want := []port.MouseEvent{{Press: true, Col: 12, Row: 7, Alt: true}, {Col: 12, Row: 7, Alt: true},
		{Wheel: -6, Col: 30, Row: 4, Ctrl: true}, {Wheel: 2, Col: 5, Row: 5},
		{Button: 2, Press: true, Col: 1, Row: 1}}
	if !reflect.DeepEqual(evs, want) {
		t.Errorf("the terminal got %+v, want %+v", evs, want)
	}
	if typed := ctl.all(); len(typed) != 0 {
		t.Errorf("typed %q, want nothing: a click is no typing", typed)
	}
}

// A motion gathered after a motion replaces it (a drag's burst is its last cell); a press or release is never dropped.
func TestTermMouseMotionMerges(t *testing.T) {
	q := termScrolls{wake: make(chan struct{}, 1)}
	for _, ev := range []port.MouseEvent{{Press: true, Col: 1, Row: 1}, {Motion: true, Col: 2, Row: 1},
		{Motion: true, Col: 3, Row: 1}, {Col: 3, Row: 1}, {Motion: true, Col: 4, Row: 1}} {
		q.addMouse(ev, true)
	}
	_, _, mouse, _, _ := q.take()
	want := []port.MouseEvent{{Press: true, Col: 1, Row: 1}, {Motion: true, Col: 3, Row: 1}, {Col: 3, Row: 1},
		{Motion: true, Col: 4, Row: 1}}
	if mouse.read || !reflect.DeepEqual(mouse.events, want) || !mouse.mayPress {
		t.Errorf("gathered %+v (%+v), want %+v", mouse.events, mouse, want)
	}
}

// The first paint is the stream's own bytes: the view keeps no history, so nothing goes before it.
func TestTermFirstPaintCarriesNoHistory(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	lead := termRows(t, p, s, "working")
	c := make(chan port.Chunk, 1)
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: &typedControl{}, Stream: &port.PaneStream{C: c,
			Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	status, ws := dialTerm(t, srv, lead, srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	c <- port.Chunk{Data: []byte("screen"), Repaint: true, Cols: 80, Rows: 3}
	if op, b := ws.recv(t); op != wsText || !strings.Contains(string(b), `"paint"`) {
		t.Fatalf("%d %s, want the paint message", op, b)
	}
	if op, b := ws.recv(t); op != wsBinary || string(b) != "screen" {
		t.Errorf("the first paint's bytes %d %q, want the screen alone", op, b)
	}
}

// fakeInput is a pane's mouse and scroll adapters for the view's tests: they record what the view sent and, where the
// scroll's branch reaches the program (branch "wheel" or "keys": the terminal's branch, as hc's, Rex's and herdr's
// full-screen one), apply the rule to it and refuse it where it may not reach the program.
type fakeInput struct {
	mu      sync.Mutex
	scrolls []scrollCall
	mice    [][]port.MouseEvent
	branch  string // "wheel" or "keys": the scroll reaches the program; "": the terminal's own scrollback
}

// scrollCall is one Scroll the view asked for: its rows, the rule it carried and the branch it took.
type scrollCall struct {
	lines  int
	rule   port.ScrollRule
	branch string
}

func (f *fakeInput) scroll(_ context.Context, lines int, rule port.ScrollRule) (int, error) {
	f.mu.Lock()
	branch := f.branch
	f.scrolls = append(f.scrolls, scrollCall{lines, rule, branch})
	f.mu.Unlock()
	var err error
	switch branch {
	case "wheel":
		err = rule.Wheel()
	case "keys":
		err = rule.Keys()
	}
	if err != nil {
		return 0, err
	}
	return max(0, -lines), nil
}

func (f *fakeInput) mouse(_ context.Context, evs []port.MouseEvent) (port.MouseMode, error) {
	f.mu.Lock()
	f.mice = append(f.mice, append([]port.MouseEvent(nil), evs...))
	f.mu.Unlock()
	return port.MouseMode{On: true, Motion: true}, nil
}

// scrollsOf is every scroll the view asked for.
func (f *fakeInput) scrollsOf() []scrollCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]scrollCall(nil), f.scrolls...)
}

// eventsOf is every mouse event the view sent, the upgrade's mode read (no events) left out.
func (f *fakeInput) eventsOf() []port.MouseEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []port.MouseEvent
	for _, evs := range f.mice {
		out = append(out, evs...)
	}
	return out
}

// termInputSocket is a terminal socket of the named agent ("lead", "integrator" or "worker") in a project with
// web.control on and termRows' rows (the worker at workerStatus), whose pane's mouse and scroll go to in (branch: the
// scroll's branch, "wheel" or "keys" where it reaches the program); mode is the mouse mode the upgrade reports. The
// server, in, the open client, the control that records typing and the agent's name.
func termInputSocket(t *testing.T, who, workerStatus, branch, mode string) (*Server, *fakeInput, *wsClient, *typedControl, string) {
	t.Helper()
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	lead := termRows(t, p, s, workerStatus)
	name := lead
	if who == "integrator" {
		name = p.Cfg().AgentName("integrator", "")
		if name == "" {
			t.Fatal("precondition: the config names an integrator")
		}
	} else if who == "worker" {
		name = "pj-l1"
	}
	ctl := &typedControl{}
	in := &fakeInput{branch: branch}
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: ctl, Mouse: in.mouse, Scroll: in.scroll,
			Stream: &port.PaneStream{C: make(chan port.Chunk), Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	status, ws := dialTerm(t, srv, name, srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	if m := ws.mouseOf(t); m.takes() != mode {
		t.Fatalf("at the upgrade: %+v, want the mode %q", m, mode)
	}
	return s, in, ws, ctl, name
}

// With web.control off the terminal view is read-only, not closed: the socket opens, the stream arrives, and a stroke,
// a paste, a new line and a wheel report are each refused with the bar's line, nothing typed; a click is dropped and
// answered with the mode off, no line, and no mouse event is handed to the pane.
func TestTermControlOff(t *testing.T) {
	p, _, s := fixture(t)
	if p.Cfg().WebControlOn() {
		t.Fatal("precondition: web.control is off")
	}
	lead := termRows(t, p, s, "working")
	ctl, in := &typedControl{}, &fakeInput{}
	chunks := make(chan port.Chunk, 2)
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: ctl, Mouse: in.mouse, Scroll: in.scroll,
			Stream: &port.PaneStream{C: chunks, Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	status, ws := dialTerm(t, srv, lead, srv.URL)
	if ws == nil {
		t.Fatalf("handshake with web.control off: %s, want 101", status)
	}
	if m := ws.mouseOf(t); m.takes() != "off" || m.Error != "" {
		t.Fatalf("at the upgrade: %+v, want the mode off: web.control is off", m)
	}
	chunks <- port.Chunk{Data: []byte("screen"), Repaint: true, Cols: 80, Rows: 3}
	if op, b := ws.recv(t); op != wsText || !strings.Contains(string(b), `"paint"`) {
		t.Fatalf("%d %s, want the paint message", op, b)
	}
	if op, b := ws.recv(t); op != wsBinary || string(b) != "screen" {
		t.Fatalf("the stream with web.control off: %d %q, want the bytes", op, b)
	}

	ws.send(t, true, wsBinary, []byte("a"))
	if got := ws.errorOf(t); got != controlOff {
		t.Errorf("a stroke: %q, want %q", got, controlOff)
	}
	ws.send(t, true, wsBinary, []byte(pasteStart+"hi"+pasteEnd))
	if got := ws.errorOf(t); got != controlOff {
		t.Errorf("a paste: %q, want %q", got, controlOff)
	}
	ws.send(t, true, wsText, []byte(`{"type":"newline"}`))
	if got := ws.errorOf(t); got != controlOff {
		t.Errorf("a new line: %q, want %q", got, controlOff)
	}
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":0,"action":"press","col":3,"row":2}`))
	if m := ws.mouseOf(t); m.Error != "" || m.takes() != "off" {
		t.Errorf("a click: %+v, want it dropped, the mode off, no line", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"mouse","action":"wheel","lines":-2,"col":3,"row":2}`))
	if m := ws.mouseOf(t); m.Error != controlOff || m.takes() != "none" {
		t.Errorf("a wheel report: %+v, want %q alone", m, controlOff)
	}
	if typed := ctl.all(); len(typed) != 0 {
		t.Errorf("typed %q, want nothing: web.control is off", typed)
	}
	if evs := in.eventsOf(); len(evs) != 0 {
		t.Errorf("the pane got %+v, want no mouse event with web.control off", evs)
	}

	chunks <- port.Chunk{Data: []byte("more")}
	if op, b := ws.recv(t); op != wsBinary || string(b) != "more" {
		t.Errorf("after the refusals: %d %q, want the stream to go on", op, b)
	}
}

// A scroll of the terminal's own scrollback is viewing and goes with web.control off; one whose terminal branch sends
// the program the wheel or the pages (hc's, Rex's, herdr's full-screen branch) is input and is refused, nothing sent.
func TestTermControlOffScroll(t *testing.T) {
	p, _, s := fixture(t)
	lead := termRows(t, p, s, "working")
	in := &fakeInput{}
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: &typedControl{}, Mouse: in.mouse, Scroll: in.scroll,
			Stream: &port.PaneStream{C: make(chan port.Chunk), Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	status, ws := dialTerm(t, srv, lead, srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	if m := ws.mouseOf(t); m.takes() != "off" || m.Error != "" {
		t.Fatalf("at the upgrade: %+v, want the mode off: web.control is off", m)
	}
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
	if m := ws.scrollOf(t); m.back() != 3 || m.Error != "" {
		t.Errorf("a scrollback scroll with web.control off: %+v, want back 3", m)
	}
	if got := in.scrollsOf(); len(got) != 1 || got[0].rule.Control {
		t.Errorf("the terminal got %+v, want the scroll with nothing written", got)
	}

	for _, branch := range []string{"wheel", "keys"} {
		in.mu.Lock()
		in.branch = branch // the same terminal's branch now reaches the program: the wheel or a page
		in.mu.Unlock()
		ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
		if m := ws.scrollOf(t); m.Error != controlOff || m.Back != nil {
			t.Errorf("a %s into the program with web.control off: %+v, want %q alone", branch, m, controlOff)
		}
	}
}

// web.control turned off while the terminal is open: the next input message is refused with the bar's line, nothing
// typed, and the connection stays (the stream goes on).
func TestTermControlOffMidConnection(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	lead := termRows(t, p, s, "working")
	ctl, in := &typedControl{}, &fakeInput{}
	chunks := make(chan port.Chunk, 1)
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: ctl, Mouse: in.mouse, Scroll: in.scroll,
			Stream: &port.PaneStream{C: chunks, Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	status, ws := dialTerm(t, srv, lead, srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	if m := ws.mouseOf(t); m.takes() != "on+motion" {
		t.Fatalf("at the upgrade: %+v, want the mouse mode read alone", m)
	}
	ws.send(t, true, wsBinary, []byte("a"))
	waitTyped(t, ctl, []string{"w1:p1 text a"})

	p.Config(testkit.Set("web.control", "off"))
	ws.send(t, true, wsBinary, []byte("hello"))
	if got := ws.errorOf(t); got != controlOff {
		t.Fatalf("after web.control off: %q, want %q", got, controlOff)
	}
	ws.send(t, true, wsText, []byte(`{"type":"mouse","button":0,"action":"press","col":1,"row":1}`))
	if m := ws.mouseOf(t); m.Error != "" || m.takes() != "off" {
		t.Errorf("a click after web.control off: %+v, want it dropped, the mode off, no line", m)
	}
	if got, want := ctl.all(), []string{"w1:p1 text a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after web.control off: typed %q, want nothing more than %q", got, want)
	}
	chunks <- port.Chunk{Data: []byte("more")}
	if op, b := ws.recv(t); op != wsBinary || string(b) != "more" {
		t.Errorf("after the refusals: %d %q, want the stream to go on", op, b)
	}
}

// web.control turned on while the terminal is open: the next typed message is typed, the role's Can read again with
// each decision (a lead's text and a blocked worker's dialog key go with no reconnect).
func TestTermControlOnMidConnection(t *testing.T) {
	for _, c := range []struct{ name, who, key, typed string }{
		{"the lead", "lead", "hi", "w1:p1 text hi"},
		{"a blocked worker", "worker", "2", "w1:p1 keys 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, _, s := fixture(t)
			if p.Cfg().WebControlOn() {
				t.Fatal("precondition: web.control is off")
			}
			lead := termRows(t, p, s, "blocked")
			name := lead
			if c.who == "worker" {
				name = "pj-l1"
			}
			ctl := &typedControl{}
			s.Term = func(context.Context, string, string) (TermPane, error) {
				return TermPane{Pane: "w1:p1", Control: ctl, Stream: &port.PaneStream{C: make(chan port.Chunk),
					Err: func() error { return nil }, Close: func() {}}}, nil
			}
			srv := httptest.NewServer(s.Handler())
			defer srv.Close()
			status, ws := dialTerm(t, srv, name, srv.URL)
			if ws == nil {
				t.Fatalf("handshake: %s, want 101", status)
			}
			ws.send(t, true, wsBinary, []byte(c.key))
			if got := ws.errorOf(t); got != controlOff {
				t.Fatalf("before web.control on: %q, want %q", got, controlOff)
			}
			p.Config(testkit.Set("web.control", "on"))
			ws.send(t, true, wsBinary, []byte(c.key))
			waitTyped(t, ctl, []string{c.typed})
		})
	}
}

// With web.control on the role table decides what input reaches the pane: a press on a view that may not take one (the
// integrator, a working worker) is dropped and answered with the mode off, no line; a blocked worker's and the lead's
// go (a click is a dialog's key). The wheel is viewing and goes for every one of them; the mode it reports is off
// where a press may not go.
func TestTermRoleInput(t *testing.T) {
	click := []byte(`{"type":"mouse","button":0,"action":"press","col":3,"row":2}`)
	drag := []byte(`{"type":"mouse","button":0,"action":"motion","col":4,"row":2}`)
	wheel := []byte(`{"type":"mouse","action":"wheel","lines":-2,"col":3,"row":2}`)
	for _, c := range []struct {
		name, who, status string
		mayPress          bool
	}{
		{"the integrator", "integrator", "blocked", false},
		{"a working worker", "worker", "working", false},
		{"a blocked worker", "worker", "blocked", true},
		{"the lead", "lead", "working", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			mode := "off"
			if c.mayPress {
				mode = "on+motion"
			}
			_, in, ws, ctl, name := termInputSocket(t, c.who, c.status, "wheel", mode)
			for _, msg := range [][]byte{click, drag} {
				ws.send(t, true, wsText, msg)
				if m := ws.mouseOf(t); m.Error != "" || m.takes() != mode {
					t.Errorf("a click: %+v, want the mode %q, no line", m, mode)
				}
			}
			ws.send(t, true, wsText, wheel)
			if m := ws.mouseOf(t); m.Error != "" || m.takes() != mode {
				t.Errorf("the wheel: %+v, want it to go, the mode %q", m, mode)
			}
			want := 1 // the wheel alone
			if c.mayPress {
				want = 3
			}
			if got := len(in.eventsOf()); got != want {
				t.Errorf("the pane got %d mouse events, want %d", got, want)
			}
			if typed := ctl.all(); len(typed) != 0 {
				t.Errorf("typed %q into %s, want nothing: a click is no typing", typed, name)
			}
		})
	}
}

// A scroll's branch decides the role rule: the wheel it sends a mouse-mode program is viewing, so the integrator's and
// a working worker's swipes scroll their full-screen agent; PageUp/PageDown are input, refused on the integrator's
// pane (the role table: a page is no dialog key, the refusal line, nothing sent); a scroll of the terminal's own
// scrollback still goes. The lead takes both.
func TestTermRoleScroll(t *testing.T) {
	for _, who := range []string{"integrator", "worker"} {
		_, in, ws, _, name := termInputSocket(t, who, "working", "wheel", "off")
		ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
		if m := ws.scrollOf(t); m.back() != 3 || m.Error != "" {
			t.Errorf("a swipe over the %s's mouse-mode program: %+v, want back 3", name, m)
		}
		ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-2}`)) // its fling's next step
		if m := ws.scrollOf(t); m.back() != 2 || m.Error != "" {
			t.Errorf("the %s's fling: %+v, want back 2", name, m)
		}
		if got := in.scrollsOf(); len(got) != 2 || !got[0].rule.Control || got[0].rule.Input ||
			!got[1].rule.Control || got[1].rule.Input {
			t.Errorf("the terminal got %+v, want the swipe and fling with web.control alone", got)
		}
		in.mu.Lock()
		in.branch = "keys" // PageUp/PageDown: input
		in.mu.Unlock()
		ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
		if m := ws.scrollOf(t); m.Error == "" || m.Back != nil {
			t.Errorf("a page into the %s's program: %+v, want the role's refusal alone", name, m)
		}
		in.mu.Lock()
		in.branch = "" // the terminal's own scrollback: viewing
		in.mu.Unlock()
		ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
		if m := ws.scrollOf(t); m.back() != 3 {
			t.Errorf("a scrollback scroll of the %s's pane: %+v, want back 3", name, m)
		}
	}

	_, in, ws, _, name := termInputSocket(t, "integrator", "blocked", "keys", "off")
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
	if m, want := ws.scrollOf(t), name+" takes no typed text (Resume its task)"; m.Error != want || m.Back != nil {
		t.Errorf("PageUp on the integrator: %+v, want the no-text line %q alone", m, want)
	}

	_, in, ws, _, _ = termInputSocket(t, "lead", "working", "wheel", "on+motion")
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
	if m := ws.scrollOf(t); m.back() != 3 || m.Error != "" {
		t.Errorf("the lead's wheel into its program: %+v, want back 3", m)
	}
	in.mu.Lock()
	in.branch = "keys"
	in.mu.Unlock()
	ws.send(t, true, wsText, []byte(`{"type":"scroll","lines":-3}`))
	if m := ws.scrollOf(t); m.back() != 3 || m.Error != "" {
		t.Errorf("the lead's page into its program: %+v, want back 3", m)
	}
	if got := in.scrollsOf(); len(got) != 2 || !got[0].rule.Input || !got[1].rule.Input {
		t.Errorf("the terminal got %+v, want both scrolls with input", got)
	}
}

// controlsOn is a row's verbs for role class with web.control on (wire.Controls).
func controlsOn(role string) Can {
	c := wire.Controls(role)
	return Can{Screen: true, Prompt: c.Prompt, Interrupt: c.Interrupt, Resume: c.Resume, Answer: c.Answer, Start: c.Start}
}

// The role table's rule on typed strokes: the lead (and any row that can be prompted) takes a text, a new line and any
// key; a lane worker takes no text, no new line and no other key, a dialog's keys only while it is blocked; the
// integrator takes a dialog's keys as a blocked worker does, and no text.
func TestMayType(t *testing.T) {
	row := func(name, role, status string) AgentRow {
		return AgentRow{Name: name, Role: role, Status: status, Can: controlsOn(role)}
	}
	text, newline := []stroke{{Text: "hi"}}, []stroke{{Keys: []string{port.KeyNewline}}}
	digit, arrows, ctrlC := []stroke{{Keys: []string{"2"}}}, []stroke{{Keys: []string{"up", "enter"}}},
		[]stroke{{Keys: []string{"ctrl+c"}}}
	lead, drive := row("pj-lead", wire.RoleLead, "idle"), row("pj-l2", wire.RoleDrive, "working")
	working, blocked := row("pj-l1", wire.RoleWorker, "working"), row("pj-l1", wire.RoleWorker, "blocked")
	integ, integWorking := row("pj-integrator", wire.RoleIntegrator, "blocked"), row("pj-integrator", wire.RoleIntegrator, "working")
	for _, c := range []struct {
		name string
		row  AgentRow
		ss   []stroke
		want string
	}{
		{"a text to the lead", lead, text, ""},
		{"ctrl+c to the lead", lead, ctrlC, ""},
		{"a new line to the drive agent", drive, newline, ""},
		{"a text to a worker", blocked, text, "pj-l1 takes no typed text (Resume its task)"},
		{"a new line to a worker", blocked, newline, "pj-l1 takes no typed text (Resume its task)"},
		{"ctrl+c to a worker", blocked, ctrlC, "pj-l1 takes no typed text (Resume its task)"},
		{"a key to a working worker", working, digit, "pj-l1 is not at a dialog as serve reads it: answer in its terminal"},
		{"a digit to a blocked worker", blocked, digit, ""},
		{"arrows and Enter to a blocked worker", blocked, arrows, ""},
		{"a digit to a blocked integrator", integ, digit, ""},
		{"a key to a working integrator", integWorking, digit, "pj-integrator is not at a dialog as serve reads it: answer in its terminal"},
		{"a text to a blocked integrator", integ, text, "pj-integrator takes no typed text (Resume its task)"},
	} {
		if c.row.Name == "" || c.row.Role == "" {
			t.Fatalf("%s: precondition: a named row with a role", c.name)
		}
		if got := mayType(c.row, c.ss); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The role table's rule on inputs that are no typed stroke: a click or a drag is a dialog's key (a blocked worker and
// a blocked integrator take it), a scroll that reaches the program is no dialog key (only a row that can be prompted
// takes it).
func TestMayTake(t *testing.T) {
	row := func(name, role, status string) AgentRow {
		return AgentRow{Name: name, Role: role, Status: status, Can: controlsOn(role)}
	}
	lead := row("pj-lead", wire.RoleLead, "idle")
	working, blocked := row("pj-l1", wire.RoleWorker, "working"), row("pj-l1", wire.RoleWorker, "blocked")
	integ, integWorking := row("pj-integrator", wire.RoleIntegrator, "blocked"), row("pj-integrator", wire.RoleIntegrator, "working")
	for _, c := range []struct {
		name   string
		row    AgentRow
		answer bool
		want   string
	}{
		{"a click to the lead", lead, true, ""},
		{"a scroll to the lead", lead, false, ""},
		{"a click to a blocked worker", blocked, true, ""},
		{"a click to a working worker", working, true, "pj-l1 is not at a dialog as serve reads it: answer in its terminal"},
		{"a scroll to a blocked worker", blocked, false, "pj-l1 takes no typed text (Resume its task)"},
		{"a click to a blocked integrator", integ, true, ""},
		{"a click to a working integrator", integWorking, true, "pj-integrator is not at a dialog as serve reads it: answer in its terminal"},
		{"a scroll to the integrator", integ, false, "pj-integrator takes no typed text (Resume its task)"},
	} {
		if c.row.Name == "" || c.row.Role == "" {
			t.Fatalf("%s: precondition: a named row with a role", c.name)
		}
		if got := mayTake(c.row, c.answer); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The role read of a connection: the identity (the name and class) is the first read's, kept; each decision reads the
// row again, so its status and its class's Can are the new read's (web.control can be turned on while the socket is
// open); a read that fails refuses, nothing guessed.
func TestTermRoleRead(t *testing.T) {
	reads := 0
	next := AgentRow{Name: "pj-l1", Role: wire.RoleWorker, Status: "blocked", Can: controlsOn(wire.RoleWorker)}
	var fail *Unavailable
	r := &termRole{agent: "pj-l1", read: func(context.Context) (AgentRow, *Unavailable) { reads++; return next, fail }}
	key := []stroke{{Keys: []string{"1"}}}
	ctx := context.Background()
	if why := r.check(ctx, key); why != "" || reads != 1 {
		t.Fatalf("the first key to a blocked worker: %q after %d reads, want it typed after one read", why, reads)
	}
	next.Status, next.Role, next.Can = "working", wire.RoleLead, controlsOn(wire.RoleLead) // its class does not count
	if why := r.check(ctx, key); !strings.Contains(why, "not at a dialog") || reads != 2 {
		t.Errorf("a key after the worker started working: %q after %d reads, want a new read that says working", why, reads)
	}
	if r.row.Role != wire.RoleWorker {
		t.Errorf("after a later read the class is %q, want the first read's worker", r.row.Role)
	}
	next.Status, next.Role, next.Can = "blocked", wire.RoleWorker, Can{Screen: true} // web.control off: no answer
	if why := r.check(ctx, key); !strings.Contains(why, "view only") || reads != 3 {
		t.Errorf("a key with web.control off: %q after %d reads, want the view-only line from the new read", why, reads)
	}
	next.Can = controlsOn(wire.RoleWorker) // turned on while the socket is open
	if why := r.check(ctx, key); why != "" || reads != 4 {
		t.Errorf("a key after web.control came back on: %q after %d reads, want it typed", why, reads)
	}
	fail = &Unavailable{Code: wire.PromptServeDown, Error: "obor serve is not running"}
	if why := r.check(ctx, key); why != "pj-l1's role or status is not read (obor serve is not running): nothing typed" {
		t.Errorf("a key when the read fails: %q, want the refusal naming why", why)
	}

	leadReads := 0
	lead := &termRole{agent: "pj-lead", read: func(context.Context) (AgentRow, *Unavailable) {
		leadReads++
		return AgentRow{Name: "pj-lead", Role: wire.RoleLead, Can: controlsOn(wire.RoleLead)}, nil
	}}
	if why := lead.check(ctx, key); why != "" {
		t.Fatalf("the lead's key: %q, want it typed", why)
	}
	if why := lead.check(ctx, []stroke{{Text: "hi"}}); why != "" {
		t.Errorf("the lead's text: %q, want it typed", why)
	}
	if leadReads != 2 {
		t.Errorf("the lead: %d reads, want each decision to read the row again", leadReads)
	}
}

// termSocket is a terminal socket on pane w1:p1 of agent in a project with web.control on and termRows' agents (the
// worker at workerStatus): the server, its Server, the control that records what is typed, the open client and the
// lead's name.
func termSocket(t *testing.T, agent func(lead string) string, workerStatus string, tune func(*Server)) (
	*Server, *typedControl, *wsClient, string) {
	t.Helper()
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	lead := termRows(t, p, s, workerStatus)
	ctl := &typedControl{}
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: ctl, Stream: &port.PaneStream{C: make(chan port.Chunk),
			Err: func() error { return nil }, Close: func() {}}}, nil
	}
	if tune != nil {
		tune(s)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	status, ws := dialTerm(t, srv, agent(lead), srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	return s, ctl, ws, lead
}

// errorOf reads the server's next message as a refused write's error message: its line.
func (w *wsClient) errorOf(t *testing.T) string {
	t.Helper()
	op, b := w.recv(t)
	var m termMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "error" {
		t.Fatalf("message %d %s, want the error message", op, b)
	}
	return m.Error
}

// The socket types by the role table: a text and a digit to a working lane worker are refused with the bar's words,
// nothing typed, and the connection stays (the next refusal comes on it).
func TestTermRefusesWorkerText(t *testing.T) {
	_, ctl, ws, _ := termSocket(t, func(string) string { return "pj-l1" }, "working", nil)
	ws.send(t, true, wsBinary, []byte("hi"))
	if got := ws.errorOf(t); got != "pj-l1 takes no typed text (Resume its task)" {
		t.Errorf("a text to the worker: %q, want its refusal", got)
	}
	ws.send(t, true, wsBinary, []byte("1"))
	if got := ws.errorOf(t); !strings.Contains(got, "not at a dialog") {
		t.Errorf("a digit to the working worker: %q, want its refusal", got)
	}
	if got := ctl.all(); len(got) != 0 {
		t.Errorf("typed %q into the worker, want nothing", got)
	}
}

// A text message that is no control message is refused, never typed into the pane: the page types its bytes as binary
// messages, so a text it does not class is skew.
func TestTermTextIsNoControlMessage(t *testing.T) {
	_, ctl, ws, _ := termSocket(t, func(lead string) string { return lead }, "working", nil)
	for _, msg := range []string{`{"type":"hello"}`, "hi", "{"} {
		ws.send(t, true, wsText, []byte(msg))
		if got := ws.errorOf(t); got != textNoControl {
			t.Errorf("a text message %q: %q, want %q", msg, got, textNoControl)
		}
	}
	if got := ctl.all(); len(got) != 0 {
		t.Errorf("typed %q, want nothing: a text message is no typing", got)
	}
}

// While a keys-face walk of this obor web holds the agent, typed bytes are refused ("the page is answering"), nothing
// typed and nothing queued; once the walk's reply came they are typed again.
func TestTermRefusedWhileWalkHolds(t *testing.T) {
	s, ctl, ws, lead := termSocket(t, func(lead string) string { return lead }, "working", nil)
	root := s.projects()[0].Root
	release := s.walks.hold(root, lead)
	if !s.walks.held(root, lead) {
		t.Fatal("precondition: the walk holds the lead")
	}
	ws.send(t, true, wsBinary, []byte("a"))
	if got := ws.errorOf(t); got != walkHeld {
		t.Errorf("typed during the walk: %q, want %q", got, walkHeld)
	}
	release()
	ws.send(t, true, wsBinary, []byte("b"))
	waitTyped(t, ctl, []string{"w1:p1 text b"})
}

// A dialog key typed alone wakes the agent's streams (answerNudge); a text typed does not.
func TestTermNudgesOnDialogKey(t *testing.T) {
	s, ctl, ws, lead := termSocket(t, func(lead string) string { return lead }, "working", nil)
	root := s.projects()[0].Root
	woke := s.answered.after(root, lead)
	ws.send(t, true, wsBinary, []byte("hi"))
	waitTyped(t, ctl, []string{"w1:p1 text hi"})
	select {
	case <-woke:
		t.Fatal("a text typed woke the streams, want no nudge")
	default:
	}
	ws.send(t, true, wsBinary, []byte("2"))
	select {
	case <-woke:
	case <-time.After(5 * time.Second):
		t.Fatal("a digit typed alone did not wake the streams")
	}
	if got, want := ctl.all(), []string{"w1:p1 text hi", "w1:p1 keys 2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("typed %q, want %q", got, want)
	}
}

// The server pings; a client that answers keeps the socket, one that does not is closed (1001) once the pong's wait
// is over.
func TestTermPingsAndClosesOnNoPong(t *testing.T) {
	_, _, ws, _ := termSocket(t, func(lead string) string { return lead }, "working", func(s *Server) {
		s.pingEvery, s.pongWait = 30*time.Millisecond, 20*time.Millisecond
	})
	op, b := ws.recv(t)
	if op != wsPing {
		t.Fatalf("first message after the Fit: opcode %d, want a ping", op)
	}
	ws.send(t, true, wsPong, b)
	if op, _ = ws.recv(t); op != wsPing {
		t.Fatalf("after the pong: opcode %d, want the next ping (the socket kept)", op)
	}
	op, b = ws.recv(t)
	if op != wsClose || len(b) < 2 || binary.BigEndian.Uint16(b) != 1001 {
		t.Fatalf("no pong: opcode %d %q, want close 1001", op, b)
	}
}
