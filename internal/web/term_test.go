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
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdr/herdrtest"
	"obor/internal/launch"
	"obor/internal/rex"
	"obor/internal/testkit"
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
	c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	req := "GET " + termPath + "?project=pj&agent=" + agent + " HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\n" +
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
	ws := &wsClient{c: c, r: r}
	if op, b := ws.recv(t); op != wsText || json.Unmarshal(b, &ws.hello) != nil || ws.hello.Type != "fit" {
		t.Fatalf("first message %d %s, want the Fit message", op, b)
	}
	return resp.Status, ws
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

// The WebSocket is taken as the other agent writes are: no handshake is a bad request, an Origin that is not the
// page's is refused, and web.control off refuses it as disabled before the pane is opened.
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
	if status, _ := dialTerm(t, srv, "pj-l1", srv.URL); !strings.HasPrefix(status, "403") ||
		!strings.Contains(status, `"code":"disabled"`) {
		t.Errorf("web.control off: %s, want 403 disabled", status)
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
// close; the pane's refusal is the screen read's.
func TestTermStreamsAndTypes(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	chunks := make(chan port.Chunk, 4)
	ctl := &typedControl{}
	var mu sync.Mutex
	var end error
	s.Term = func(_ context.Context, _, agent string) (TermPane, error) {
		if agent != "pj-l1" {
			return TermPane{}, launch.ErrUnknownAgent
		}
		errOf := func() error { mu.Lock(); defer mu.Unlock(); return end }
		return TermPane{Pane: "w1:p1", Control: ctl, Stream: &port.PaneStream{C: chunks, Err: errOf, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	if status, _ := dialTerm(t, srv, "nobody", srv.URL); !strings.HasPrefix(status, "404") ||
		!strings.Contains(status, `"code":"no_agent"`) {
		t.Errorf("an unknown agent: %s, want 404 no_agent", status)
	}
	status, ws := dialTerm(t, srv, "pj-l1", srv.URL)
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
	ws.send(t, true, wsText, []byte("2"))
	ws.send(t, false, wsText, []byte("h"))
	ws.send(t, true, wsPing, []byte("p"))
	ws.send(t, true, wsContinuation, []byte("i"))
	ws.send(t, true, wsText, []byte(`{"type":"newline"}`)) // Shift+Enter: the key a new line is, not Enter
	if op, b = ws.recv(t); op != wsPong || string(b) != "p" {
		t.Fatalf("after a ping: %d %q, want its pong", op, b)
	}
	want := []string{"w1:p1 keys up", "w1:p1 keys 2", "w1:p1 text hi", "w1:p1 keys " + port.KeyNewline}
	deadline := time.Now().Add(5 * time.Second)
	for !reflect.DeepEqual(ctl.all(), want) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := ctl.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("typed %q, want %q", got, want)
	}

	mu.Lock()
	end = errors.New("the observer ended")
	mu.Unlock()
	close(chunks)
	op, b = ws.recv(t)
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "end" || m.Error != "the observer ended" {
		t.Fatalf("at the stream's end: %d %s, want the end message with its error", op, b)
	}
	if op, _ = ws.recv(t); op != wsClose {
		t.Errorf("after the end message: opcode %d, want close", op)
	}
}

// A message of typed bytes is keys and texts in order: the keys a terminal emulator encodes (Enter, Tab, Backspace,
// Esc, arrows in both cursor modes, ctrl+ letters), a digit or space alone as a key, a text run as one text; an escape
// sequence obor has no name for (a query's reply) is dropped.
func TestStrokes(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []stroke
	}{
		{"\r", []stroke{{Keys: []string{"enter"}}}},
		{"1", []stroke{{Keys: []string{"1"}}}},
		{" ", []stroke{{Keys: []string{"space"}}}},
		{"a", []stroke{{Text: "a"}}},
		{"12", []stroke{{Text: "12"}}},
		{"\x1b", []stroke{{Keys: []string{"esc"}}}},
		{"\x1bOA\x1b[B\x1b[C\x1b[D\t\x7f\x03", []stroke{{Keys: []string{"up", "down", "right", "left", "tab", "backspace", "ctrl+c"}}}},
		{"hé llo\r", []stroke{{Text: "hé llo"}, {Keys: []string{"enter"}}}},
		{"\x1b[?1;2cok", []stroke{{Text: "ok"}}},
		{"\x1b[1;2D\x1b[Z", []stroke{{Keys: []string{"shift+left", "shift+tab"}}}},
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

// CR or LF typed outside a paste is Enter, after the text typed before it.
func TestTypedNewlineIsEnter(t *testing.T) {
	ctl := &typedControl{}
	in := &termInput{c: ctl, pane: "t1"}
	for _, msg := range []string{"ls\r", "\n"} {
		if err := in.typeMsg(context.Background(), []byte(msg), 0); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := ctl.all(), []string{"t1 text ls", "t1 keys enter", "t1 keys enter"}; !reflect.DeepEqual(got, want) {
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

// web.control turned off while the terminal is open: the next message is refused, nothing of it typed, with an end
// message that says why and the close.
func TestTermControlOffMidConnection(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	ctl := &typedControl{}
	s.Term = func(context.Context, string, string) (TermPane, error) {
		return TermPane{Pane: "w1:p1", Control: ctl, Stream: &port.PaneStream{C: make(chan port.Chunk),
			Err: func() error { return nil }, Close: func() {}}}, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	status, ws := dialTerm(t, srv, "pj-l1", srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	ws.send(t, true, wsText, []byte("a"))
	deadline := time.Now().Add(5 * time.Second)
	for len(ctl.all()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got, want := ctl.all(), []string{"w1:p1 text a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("with web.control on: typed %q, want %q", got, want)
	}

	p.Config(testkit.Set("web.control", "off"))
	ws.send(t, true, wsText, []byte("hello"))
	op, b := ws.recv(t)
	var m termMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "end" || !strings.Contains(m.Error, "web.control is off") {
		t.Fatalf("after web.control off: %d %s, want the end message saying web.control is off", op, b)
	}
	if op, _ = ws.recv(t); op != wsClose {
		t.Errorf("after the end message: opcode %d, want close", op)
	}
	if got, want := ctl.all(), []string{"w1:p1 text a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after web.control off: typed %q, want nothing more than %q", got, want)
	}
}
