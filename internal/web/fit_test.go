package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/testkit"
)

// fakeSizer is a terminal's Fit that records each call: a Fit of a pane at a size, a hold's resize and release.
type fakeSizer struct {
	mu  sync.Mutex
	log []string
}

func (z *fakeSizer) add(line string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.log = append(z.log, line)
}

func (z *fakeSizer) all() []string {
	z.mu.Lock()
	defer z.mu.Unlock()
	return append([]string(nil), z.log...)
}

func (z *fakeSizer) Fit(_ context.Context, pane string, cols, rows int) (port.PaneFit, error) {
	z.add(fmt.Sprintf("fit %s %dx%d", pane, cols, rows))
	return fakeHold{z}, nil
}

type fakeHold struct{ z *fakeSizer }

func (h fakeHold) Resize(_ context.Context, cols, rows int) error {
	h.z.add(fmt.Sprintf("resize %dx%d", cols, rows))
	return nil
}

func (h fakeHold) Release(_ context.Context, cols, rows int) error {
	h.z.add(fmt.Sprintf("release %dx%d", cols, rows))
	return nil
}

// fitRig is obor web with web.control on whose terminal view opens pane w1:p1 (agent pj-l1; any other agent's: w1:p2)
// with z as its Fit (nil: none): each view's stream is a channel of its own (streams, in the order opened), and each
// open again at a size goes to the sizer's log as "attach CxR".
type fitRig struct {
	srv     *httptest.Server
	s       *Server
	p       *testkit.Project
	root    string
	mu      sync.Mutex
	streams []chan port.Chunk
}

func newFitRig(t *testing.T, z *fakeSizer) *fitRig {
	t.Helper()
	p, _, s := fixture(t)
	p.Config(testkit.Set("web.control", "on"))
	g := &fitRig{s: s, p: p, root: p.Root}
	open := func() *port.PaneStream {
		g.mu.Lock()
		defer g.mu.Unlock()
		c := make(chan port.Chunk, 4)
		g.streams = append(g.streams, c)
		return &port.PaneStream{C: c, Err: func() error { return nil }, Close: func() {}}
	}
	s.Term = func(_ context.Context, _, agent string) (TermPane, error) {
		pane := "w1:p1"
		if agent != "pj-l1" {
			pane = "w1:p2"
		}
		tp := TermPane{Pane: pane, Control: &typedControl{}, Stream: open(), Fit: "the line"}
		if z != nil {
			tp.Size = z
			tp.AttachAt = func(_ context.Context, cols, rows int) (*port.PaneStream, error) {
				z.add(fmt.Sprintf("attach %dx%d", cols, rows))
				return open(), nil
			}
		}
		return tp, nil
	}
	g.srv = httptest.NewServer(s.Handler())
	t.Cleanup(g.srv.Close)
	return g
}

// view opens a terminal view of pj-l1 and paints it at 80x24, its stream's first paint.
func (g *fitRig) view(t *testing.T) *wsClient {
	t.Helper()
	return g.viewOf(t, "pj-l1")
}

// viewOf opens a terminal view of agent and paints it at 80x24, its stream's first paint.
func (g *fitRig) viewOf(t *testing.T, agent string) *wsClient {
	t.Helper()
	status, ws := dialTerm(t, g.srv, agent, g.srv.URL)
	if ws == nil {
		t.Fatalf("handshake: %s, want 101", status)
	}
	g.mu.Lock()
	c := g.streams[len(g.streams)-1]
	g.mu.Unlock()
	c <- port.Chunk{Data: []byte("x"), Repaint: true, Cols: 80, Rows: 24}
	if op, _ := ws.recv(t); op != wsText {
		t.Fatalf("after the first paint: opcode %d, want its paint message", op)
	}
	if op, _ := ws.recv(t); op != wsBinary {
		t.Fatalf("after the paint message: opcode %d, want its bytes", op)
	}
	return ws
}

// fitMsgOf is the next message on ws, which must be a Fit message.
func fitMsgOf(t *testing.T, ws *wsClient) fitMsg {
	t.Helper()
	op, b := ws.recv(t)
	var m fitMsg
	if op != wsText || json.Unmarshal(b, &m) != nil || m.Type != "fit" {
		t.Fatalf("message %d %s, want a Fit message", op, b)
	}
	return m
}

// waitLog waits until z's log is want.
func waitLog(t *testing.T, z *fakeSizer, want []string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !reflect.DeepEqual(z.all(), want) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := z.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls %q, want %q", got, want)
	}
}

// A view's Fit holds the pane at the size the page sends, and the view's stream opens again drawn at it; unfit gives
// the pane the size its stream showed before the first Fit and opens the stream at the pane's own size; a view that
// closes with its Fit on gives the size back too.
func TestTermFitUnfitAndCloseRestore(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	ws := g.view(t)
	if ws.hello != (fitMsg{Type: "fit", Can: true, Note: "the line"}) {
		t.Fatalf("the first Fit message %+v, want can, off, with the terminal's line", ws.hello)
	}

	ws.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":20}`))
	if m := fitMsgOf(t, ws); m != (fitMsg{Type: "fit", Can: true, On: true, Cols: 44, Rows: 20, Note: "the line"}) {
		t.Fatalf("after fit: %+v, want on at 44x20", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20"})

	ws.send(t, true, wsText, []byte(`{"type":"unfit"}`))
	if m := fitMsgOf(t, ws); m.On || m.Cols != 0 || m.Error != "" {
		t.Fatalf("after unfit: %+v, want off, no size held", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20", "release 80x24", "attach 0x0"})

	ws.send(t, true, wsText, []byte(`{"type":"fit","cols":40,"rows":18}`))
	if m := fitMsgOf(t, ws); !m.On || m.Cols != 40 {
		t.Fatalf("after a second fit: %+v, want on at 40x18", m)
	}
	ws.c.Close()
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20", "release 80x24", "attach 0x0", "fit w1:p1 40x18",
		"attach 40x18", "release 80x24"})
}

// A second view's Fit takes the hold over: the hold is resized, never a second one; the first view is told its Fit
// ended and the size now held; the first view's close then gives nothing back, and the second view's unfit gives the
// pane the size from before the first Fit.
func TestTermFitTwoViewers(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	a, b := g.view(t), g.view(t)

	a.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":20}`))
	if m := fitMsgOf(t, a); !m.On || m.Cols != 44 || m.Rows != 20 {
		t.Fatalf("A after its fit: %+v, want on at 44x20", m)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 44 || m.Rows != 20 || m.Error != "" {
		t.Fatalf("B after A's fit: %+v, want off, told the 44x20 held", m)
	}
	b.send(t, true, wsText, []byte(`{"type":"fit","cols":50,"rows":22}`))
	if m := fitMsgOf(t, b); !m.On || m.Cols != 50 {
		t.Fatalf("B after its fit: %+v, want on at 50x22", m)
	}
	if m := fitMsgOf(t, a); m.On || m.Cols != 50 || m.Error != fitTaken {
		t.Fatalf("A after B's fit: %+v, want off at 50x22 with %q", m, fitTaken)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20", "attach 44x20", "resize 50x22", "attach 50x22",
		"attach 50x22"})

	a.c.Close()
	time.Sleep(100 * time.Millisecond) // A's view ends on its own goroutine
	if got := z.all(); len(got) != 6 {
		t.Fatalf("after A closed: calls %q, want nothing given back", got)
	}
	b.send(t, true, wsText, []byte(`{"type":"unfit"}`))
	if m := fitMsgOf(t, b); m.On {
		t.Fatalf("B after its unfit: %+v, want off", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20", "attach 44x20", "resize 50x22", "attach 50x22",
		"attach 50x22", "release 80x24", "attach 0x0"})
}

// A terminal that cannot size one pane alone says so in the first Fit message, and a Fit is refused with that line;
// a size out of range is refused before the terminal is asked.
func TestTermFitRefusals(t *testing.T) {
	g := newFitRig(t, nil)
	ws := g.view(t)
	if ws.hello.Can || ws.hello.Note != fitCannot {
		t.Fatalf("the first Fit message %+v, want cannot, with %q", ws.hello, fitCannot)
	}
	ws.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":20}`))
	if m := fitMsgOf(t, ws); m.On || m.Error != fitCannot {
		t.Fatalf("a Fit on that terminal: %+v, want off with %q", m, fitCannot)
	}

	z := &fakeSizer{}
	ws = newFitRig(t, z).view(t)
	ws.send(t, true, wsText, []byte(`{"type":"fit","cols":0,"rows":20}`))
	if m := fitMsgOf(t, ws); m.On || m.Error != "a Fit of 0x20: the size is 1 to 1000 either way" {
		t.Fatalf("a Fit of 0 columns: %+v, want refused", m)
	}
	if got := z.all(); len(got) != 0 {
		t.Errorf("calls %q for a size out of range, want none", got)
	}
}

// A Fit is a write to the pane (it resizes the program), so with web.control off it is refused; unfit and Restore give
// the pane its own size back, as `obor fit off` does, and pass.
func TestTermUnfitAndRestoreWithControlOff(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	a, b := g.view(t), g.view(t)
	a.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":30}`))
	if m := fitMsgOf(t, a); !m.On {
		t.Fatalf("precondition: A's Fit: %+v, want on", m)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 44 {
		t.Fatalf("precondition: B told A's Fit: %+v, want off at 44x30", m)
	}

	g.p.Config(testkit.Set("web.control", "off"))
	a.send(t, true, wsText, []byte(`{"type":"fit","cols":50,"rows":22}`))
	if got := a.errorOf(t); got != controlOff {
		t.Errorf("a Fit with web.control off: %q, want %q", got, controlOff)
	}
	a.send(t, true, wsText, []byte(`{"type":"unfit"}`))
	if m := fitMsgOf(t, a); m.On || m.Cols != 0 || m.Error != "" {
		t.Errorf("unfit with web.control off: %+v, want the Fit off, no line", m)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 0 || m.Error != "" {
		t.Errorf("B after the unfit: %+v, want off, no size held", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x30", "attach 44x30", "attach 44x30", "release 80x24", "attach 0x0",
		"attach 0x0"})

	g.p.Config(testkit.Set("web.control", "on"))
	a.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":30}`))
	if m := fitMsgOf(t, a); !m.On {
		t.Fatalf("precondition: A's second Fit: %+v, want on", m)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 44 {
		t.Fatalf("precondition: B told A's second Fit: %+v, want off at 44x30", m)
	}
	g.p.Config(testkit.Set("web.control", "off"))
	b.send(t, true, wsText, []byte(`{"type":"restore"}`))
	if m := fitMsgOf(t, a); m.On || m.Cols != 0 || m.Error != fitReleased {
		t.Errorf("A after B's Restore with web.control off: %+v, want off with %q", m, fitReleased)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 0 || m.Error != "" {
		t.Errorf("B after its Restore with web.control off: %+v, want off, no size held, no line", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x30", "attach 44x30", "attach 44x30", "release 80x24", "attach 0x0",
		"attach 0x0", "fit w1:p1 44x30", "attach 44x30", "attach 44x30", "release 80x24", "attach 0x0", "attach 0x0"})
}

// obor web's shutdown gives every held pane its size back, and its view is told the Fit is off.
func TestReleaseFitsAtShutdown(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	ws := g.view(t)
	ws.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":20}`))
	if m := fitMsgOf(t, ws); !m.On {
		t.Fatalf("after fit: %+v, want on", m)
	}
	if err := g.s.ReleaseFits(); err != nil {
		t.Fatal(err)
	}
	if m := fitMsgOf(t, ws); m.On {
		t.Fatalf("after ReleaseFits: %+v, want off", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20", "release 80x24", "attach 0x0"})
}

// fitsOf is the reply of a fits route on h.
func fitsOf(t *testing.T, w *httptest.ResponseRecorder) FitsReply {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("fits route: %d %s, want 200", w.Code, w.Body.String())
	}
	var r FitsReply
	decode(t, w, &r)
	return r
}

// The fits route lists every fitted pane of the project; the release of one agent's pane gives that pane its size back
// alone and its view is told fitReleased; the release with no agent takes every other one; with none fitted it
// releases nothing. A release without the page's Origin is refused, nothing released.
func TestFitsReleaseOneAgentAndAll(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	a, b := g.viewOf(t, "pj-l1"), g.viewOf(t, "pj-lead")
	a.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":20}`))
	b.send(t, true, wsText, []byte(`{"type":"fit","cols":50,"rows":22}`))
	if ma, mb := fitMsgOf(t, a), fitMsgOf(t, b); !ma.On || !mb.On {
		t.Fatalf("after both fits: %+v, %+v, want both on", ma, mb)
	}
	h := g.s.Handler()
	pl1 := Fitted{Agent: "pj-l1", Pane: "w1:p1", Cols: 44, Rows: 20, OwnCols: 80, OwnRows: 24}
	lead := Fitted{Agent: "pj-lead", Pane: "w1:p2", Cols: 50, Rows: 22, OwnCols: 80, OwnRows: 24}
	if got := fitsOf(t, get(t, h, FitsPath+"?project=pj")).Fits; !reflect.DeepEqual(got, []Fitted{pl1, lead}) {
		t.Fatalf("listed %+v, want both panes", got)
	}

	noOrigin := func(r *http.Request) { r.Header.Del("Origin") }
	if w := post(h, FitsReleasePath, `{"project":"pj"}`, DefaultListen, noOrigin); w.Code != http.StatusForbidden {
		t.Fatalf("a release without the Origin: %d %s, want 403", w.Code, w.Body.String())
	}
	released := func(body string) []Fitted { return fitsOf(t, post(h, FitsReleasePath, body, DefaultListen)).Released }
	if got := released(`{"project":"pj","agent":"pj-l1"}`); !reflect.DeepEqual(got, []Fitted{pl1}) {
		t.Fatalf("released %+v for pj-l1, want its pane alone", got)
	}
	if m := fitMsgOf(t, a); m.On || m.Cols != 0 || m.Error != fitReleased {
		t.Fatalf("pj-l1's view after the release: %+v, want off with %q", m, fitReleased)
	}
	if got := fitsOf(t, get(t, h, FitsPath+"?project=pj")).Fits; !reflect.DeepEqual(got, []Fitted{lead}) {
		t.Fatalf("listed %+v after pj-l1's release, want pj-lead's pane alone", got)
	}

	if got := released(`{"project":"pj"}`); !reflect.DeepEqual(got, []Fitted{lead}) {
		t.Fatalf("released %+v with no agent, want every fitted pane left", got)
	}
	if m := fitMsgOf(t, b); m.On || m.Error != fitReleased {
		t.Fatalf("pj-lead's view after the release: %+v, want off with %q", m, fitReleased)
	}
	if got := released(`{"project":"pj"}`); len(got) != 0 {
		t.Fatalf("released %+v with nothing fitted, want none", got)
	}
	if got := fitsOf(t, get(t, h, FitsPath+"?project=pj")).Fits; len(got) != 0 {
		t.Fatalf("listed %+v with nothing fitted, want none", got)
	}
	releases := 0
	for _, l := range z.all() {
		if l == "release 80x24" {
			releases++
		}
	}
	if releases != 2 {
		t.Errorf("calls %q, want two releases at the panes' own 80x24", z.all())
	}
}

// Another view of a fitted pane is told the size held with its Fit off; its Restore releases the other view's Fit:
// the pane gets its own size back, the fitting view's toggle goes off with fitReleased, the restoring view is told no
// size is held.
func TestTermFitRestoreFromAnotherView(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	a, b := g.view(t), g.view(t)
	a.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":30}`))
	if m := fitMsgOf(t, a); !m.On {
		t.Fatalf("A after its fit: %+v, want on", m)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 44 || m.Rows != 30 {
		t.Fatalf("B after A's fit: %+v, want off, told the 44x30 held", m)
	}
	b.send(t, true, wsText, []byte(`{"type":"restore"}`))
	if m := fitMsgOf(t, a); m.On || m.Cols != 0 || m.Error != fitReleased {
		t.Fatalf("A after B's Restore: %+v, want off with %q", m, fitReleased)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 0 || m.Error != "" {
		t.Fatalf("B after its Restore: %+v, want off, no size held, no line", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x30", "attach 44x30", "attach 44x30", "release 80x24", "attach 0x0",
		"attach 0x0"})
}

// A view opened after another view's Fit is told the size held, its own Fit off (the page shows Restore), in its
// first message; its Restore releases that Fit: the pane gets its own size back, the fitting view goes off with
// fitReleased, the late view is told no size is held.
func TestTermFitLateViewSeesFitAndRestores(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	a := g.view(t)
	a.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":30}`))
	if m := fitMsgOf(t, a); !m.On || m.Cols != 44 || m.Rows != 30 {
		t.Fatalf("precondition: A after its fit: %+v, want on at 44x30", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x30", "attach 44x30"})

	b := g.view(t)
	if want := (fitMsg{Type: "fit", Can: true, Cols: 44, Rows: 30, Note: "the line"}); b.hello != want {
		t.Fatalf("the late view's first Fit message %+v, want %+v (off, told the 44x30 held)", b.hello, want)
	}
	waitLog(t, z, []string{"fit w1:p1 44x30", "attach 44x30", "attach 44x30"})

	b.send(t, true, wsText, []byte(`{"type":"restore"}`))
	if m := fitMsgOf(t, a); m.On || m.Cols != 0 || m.Error != fitReleased {
		t.Fatalf("A after the late view's Restore: %+v, want off with %q", m, fitReleased)
	}
	if m := fitMsgOf(t, b); m.On || m.Cols != 0 || m.Error != "" {
		t.Fatalf("the late view after its Restore: %+v, want off, no size held, no line", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x30", "attach 44x30", "attach 44x30", "release 80x24", "attach 0x0",
		"attach 0x0"})
}

// A view's first event is the pane's Fit at its join, and a change before the view reads it replaces it: the view
// reads the newer state alone, whether the Fit was resized or released meanwhile.
func TestFitBoardJoinStateKeepsNewer(t *testing.T) {
	var b fitBoard
	z := &fakeSizer{}
	key := fitKey("/r", "w1:p1")
	a := b.join("/r", "w1:p1", "pj-l1")
	if e := <-a.ev; e != (fitEvent{}) {
		t.Fatalf("precondition: the first view's first event %+v, want no Fit", e)
	}
	if err := b.fit(key, a, z, "w1:p1", [2]int{80, 24}, 44, 30); err != nil {
		t.Fatal(err)
	}
	<-a.ev

	if e := <-b.join("/r", "w1:p1", "pj-l1").ev; e != (fitEvent{Cols: 44, Rows: 30}) {
		t.Fatalf("precondition: a view joined while fitted reads %+v first, want the 44x30 held, its own Fit off", e)
	}
	late := b.join("/r", "w1:p1", "pj-l1")
	if len(late.ev) != 1 {
		t.Fatalf("precondition: %d events queued at the late join, want the Fit's state", len(late.ev))
	}
	if err := b.fit(key, a, z, "w1:p1", [2]int{80, 24}, 50, 22); err != nil {
		t.Fatal(err)
	}
	if e := <-late.ev; e != (fitEvent{Cols: 50, Rows: 22}) {
		t.Fatalf("after a resize before the read: %+v, want the newer 50x22 alone", e)
	}
	if len(late.ev) != 0 {
		t.Fatalf("%d more events after the newer state, want none (the older 44x30 replaced)", len(late.ev))
	}

	later := b.join("/r", "w1:p1", "pj-l1")
	if _, ok, err := b.end(key, nil, fitReleased); !ok || err != nil {
		t.Fatalf("the release: ended %v, %v", ok, err)
	}
	if e := <-later.ev; e != (fitEvent{}) {
		t.Fatalf("after a release before the read: %+v, want no Fit (the 50x22 replaced)", e)
	}
	if len(later.ev) != 0 {
		t.Fatalf("%d more events after the release, want none", len(later.ev))
	}
}

// A Fit from a view the board has dropped is refused: a leave that took the view, or the whole pane, between the
// board's look and the op lock would leave a hold nobody releases.
func TestFitBoardRefusesAViewItDropped(t *testing.T) {
	var b fitBoard
	z := &fakeSizer{}
	key := fitKey("/r", "w1:p1")
	v, w := b.join("/r", "w1:p1", "pj-l1"), b.join("/r", "w1:p1", "pj-l1")
	<-v.ev
	<-w.ev
	if err := b.fit(key, v, z, "w1:p1", [2]int{80, 24}, 44, 30); err != nil {
		t.Fatal(err)
	}
	<-v.ev
	<-w.ev
	b.leave(key, v)
	<-w.ev // v's Fit released with it
	if err := b.fit(key, v, z, "w1:p1", [2]int{80, 24}, 50, 22); err == nil || err.Error() != fitNotOpen {
		t.Fatalf("a Fit from a view the board dropped: %v, want %q", err, fitNotOpen)
	}
	if got, want := z.all(), []string{"fit w1:p1 44x30", "release 80x24"}; !reflect.DeepEqual(got, want) {
		t.Errorf("calls %q, want %q: the refused Fit touched nothing", got, want)
	}
	if e := b.state(key, w); e.On || e.Cols != 0 {
		t.Errorf("the pane after the refused Fit: %+v, want no Fit held", e)
	}
}

// pipeWriter is a ResponseWriter whose Hijack hands over conn: a socket whose peer reads only when the test does
// (net.Pipe: a write waits for the read).
type pipeWriter struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (p pipeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return p.conn, bufio.NewReadWriter(bufio.NewReader(p.conn), bufio.NewWriter(p.conn)), nil
}

// A page that stops reading while its Fit is on (a phone asleep): the frame the server writes cannot finish, and
// once the write's bound passes the connection closes and the view's Fit is released, the pane at its own size.
func TestTermStalledWriterClosesAndReleasesFit(t *testing.T) {
	z := &fakeSizer{}
	g := newFitRig(t, z)
	const bound = 300 * time.Millisecond
	g.s.writeWait = bound
	srvEnd, cliEnd := net.Pipe()
	t.Cleanup(func() { cliEnd.Close() })
	r := httptest.NewRequest(http.MethodGet, termPath+"?project=pj&agent=pj-l1", nil)
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Sec-WebSocket-Version", "13")
	r.Header.Set("Sec-WebSocket-Key", "MDEyMzQ1Njc4OWFiY2RlZg==")
	r.Header.Set("Origin", "http://"+r.Host)
	done := make(chan struct{})
	go func() {
		defer close(done)
		g.s.termAPI(pipeWriter{httptest.NewRecorder(), srvEnd}, r)
	}()

	_ = cliEnd.SetReadDeadline(time.Now().Add(10 * time.Second))
	ws := &wsClient{c: cliEnd, r: bufio.NewReader(cliEnd)}
	resp, err := http.ReadResponse(ws.r, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake: %v %v, want 101", resp, err)
	}
	if m := fitMsgOf(t, ws); m.On || m.Cols != 0 {
		t.Fatalf("precondition: the first Fit message %+v, want off", m)
	}
	g.mu.Lock()
	first := g.streams[0]
	g.mu.Unlock()
	first <- port.Chunk{Data: []byte("x"), Repaint: true, Cols: 80, Rows: 24}
	ws.recv(t)
	ws.recv(t)
	ws.send(t, true, wsText, []byte(`{"type":"fit","cols":44,"rows":20}`))
	if m := fitMsgOf(t, ws); !m.On {
		t.Fatalf("precondition: after its fit: %+v, want on", m)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20"})

	// the page reads nothing more; the stream's next bytes are a frame no one takes
	g.mu.Lock()
	cur := g.streams[len(g.streams)-1]
	g.mu.Unlock()
	start := time.Now()
	cur <- port.Chunk{Data: []byte("output while the phone sleeps")}
	select {
	case <-done:
		t.Fatal("precondition: the socket ended before the write's bound, not by it")
	case <-time.After(bound / 2):
	}
	if got := z.all(); len(got) != 2 {
		t.Fatalf("precondition: calls %q while the write waits, want no release yet", got)
	}
	select {
	case <-done:
	case <-time.After(bound + 3*time.Second):
		t.Fatal("the socket did not close after a write the page did not take")
	}
	if el := time.Since(start); el < bound {
		t.Errorf("closed after %v, want the write's bound of %v first", el, bound)
	}
	waitLog(t, z, []string{"fit w1:p1 44x20", "attach 44x20", "release 80x24"})
	_ = cliEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadAll(cliEnd); err != nil {
		t.Errorf("the page's end after the close: %v, want EOF (the connection closed)", err)
	}
}

// close does not wait behind a write a peer does not take: the connection closes at once, which ends that write.
func TestWSCloseDoesNotWaitBehindBlockedWrite(t *testing.T) {
	srvEnd, cliEnd := net.Pipe()
	t.Cleanup(func() { cliEnd.Close() })
	ws := &wsConn{c: srvEnd, r: bufio.NewReader(srvEnd)} // no write bound: the write waits for the read alone
	wrote := make(chan error, 1)
	go func() { wrote <- ws.write(wsBinary, []byte("no one reads this")) }()
	select {
	case err := <-wrote:
		t.Fatalf("precondition: the write returned %v with no reader, want it waiting", err)
	case <-time.After(50 * time.Millisecond):
	}
	closed := make(chan struct{})
	go func() {
		ws.close(1001, "no pong")
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("close waited behind the blocked write")
	}
	select {
	case err := <-wrote:
		if err == nil {
			t.Error("the blocked write succeeded, want it ended by the close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the blocked write did not end with the close")
	}
}

// A terminal view records obor web's listen address in its project's state (Webs finds it), a record whose process is
// gone is removed and left out, and Forget removes this obor web's record.
func TestWebRecordAndForget(t *testing.T) {
	g := newFitRig(t, &fakeSizer{})
	g.s.Listen = "127.0.0.1:8799"
	if got := Webs(g.root); len(got) != 0 {
		t.Fatalf("precondition: records %+v before any view", got)
	}
	stale := filepath.Join(webDir(g.root), "99999999.json")
	if err := os.MkdirAll(webDir(g.root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte(`{"pid":99999999,"addr":"127.0.0.1:1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	g.view(t)
	if got, want := Webs(g.root), []Web{{PID: os.Getpid(), Addr: "127.0.0.1:8799"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("records %+v after a view, want %+v", got, want)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the stale record: %v, want removed", err)
	}
	if err := g.s.Forget(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(webFile(g.root, os.Getpid())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("this obor web's record after Forget: %v, want removed", err)
	}
}
