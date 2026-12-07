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
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/launch"
	"obor/internal/testkit"
)

// typedControl is a pane control that records what is typed (SendKeys, Write) and nothing else.
type typedControl struct {
	port.PaneControl
	mu    sync.Mutex
	typed []string
	noTxt bool // Write refuses a text without Enter, as hc does
}

func (c *typedControl) SendKeys(_ context.Context, pane string, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = append(c.typed, pane+" keys "+strings.Join(keys, ","))
	return nil
}

func (c *typedControl) Write(_ context.Context, pane, text string, submit bool) error {
	if c.noTxt && !submit {
		return errors.New("no text without Enter")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = append(c.typed, pane+" text "+text)
	return nil
}

func (c *typedControl) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.typed...)
}

// wsClient is the test's end of a WebSocket: it masks what it sends.
type wsClient struct {
	c net.Conn
	r *bufio.Reader
}

// dialTerm opens the terminal WebSocket of agent on srv with origin; the response's status line and, on 101, the
// client.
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
	return resp.Status, &wsClient{c: c, r: r}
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
	if op, b = ws.recv(t); op != wsPong || string(b) != "p" {
		t.Fatalf("after a ping: %d %q, want its pong", op, b)
	}
	want := []string{"w1:p1 keys up", "w1:p1 keys 2", "w1:p1 text hi"}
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
	} {
		if got := strokes([]byte(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("strokes(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

// A terminal that takes no text without Enter (hc) gets the text's characters as keys.
func TestTypeIntoTextAsKeys(t *testing.T) {
	ctl := &typedControl{noTxt: true}
	if err := typeInto(context.Background(), ctl, "t1", []byte("a b")); err != nil {
		t.Fatal(err)
	}
	if got, want := ctl.all(), []string{"t1 keys a,space,b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("typed %q, want %q", got, want)
	}
}
