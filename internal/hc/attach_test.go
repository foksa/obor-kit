package hc_test

import (
	"context"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/hc"
	"obor/internal/hc/hctest"
)

// nextChunk is the pane stream's next chunk; false when C closed.
func nextChunk(t *testing.T, st *port.PaneStream) (port.Chunk, bool) {
	t.Helper()
	select {
	case c, ok := <-st.C:
		return c, ok
	case <-time.After(10 * time.Second):
		t.Fatal("no chunk and no end in 10 s")
	}
	return port.Chunk{}, false
}

// Attach is an observer on a framed connection: its first chunk is the first paint, a repaint with the terminal's
// size; then the program's output, each DATA credited back; a RESIZE is a size chunk; Close detaches (the core drops
// the viewer); a second Attach starts with a fresh first paint; the core's CLOSE ends the stream.
func TestAttachFirstPaintThenBytesAndReattach(t *testing.T) {
	core := hctest.New()
	core.Add(hc.Record{Address: "t1", PID: 1, Cwd: "/w", Cols: 120, Rows: 40})
	core.SetScreen("t1", "\x1b[Hscreen")
	cl := core.Client()

	st, err := cl.Attach(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if n, observers := core.Viewers("t1"); n != 1 || !observers {
		t.Fatalf("precondition: %d viewers (all observers: %v), want 1 observer", n, observers)
	}
	first, ok := nextChunk(t, st)
	if !ok || string(first.Data) != "\x1b[Hscreen" || !first.Repaint || first.Cols != 120 || first.Rows != 40 {
		t.Fatalf("first chunk %+v (ok %v), want the screen as a 120x40 repaint", first, ok)
	}
	core.Output("t1", []byte("live"))
	if c, _ := nextChunk(t, st); string(c.Data) != "live" || c.Repaint || c.Cols != 0 {
		t.Fatalf("output chunk %+v, want the bytes alone", c)
	}
	core.Resize("t1", 80, 24)
	if c, _ := nextChunk(t, st); c.Cols != 80 || c.Rows != 24 || len(c.Data) != 0 {
		t.Fatalf("resize chunk %+v, want 80x24 and no bytes", c)
	}
	deadline := time.Now().Add(5 * time.Second)
	for core.Credited("t1") != len("\x1b[Hscreen")+len("live") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := core.Credited("t1"); got != len("\x1b[Hscreen")+len("live") {
		t.Errorf("credited %d bytes, want every DATA byte", got)
	}
	st.Close()
	for n, _ := core.Viewers("t1"); n != 0 && time.Now().Before(deadline); n, _ = core.Viewers("t1") {
		time.Sleep(10 * time.Millisecond)
	}
	if n, _ := core.Viewers("t1"); n != 0 {
		t.Errorf("%d viewers after Close, want 0", n)
	}

	again, err := cl.Attach(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if c, _ := nextChunk(t, again); string(c.Data) != "\x1b[Hscreen" || !c.Repaint || c.Cols != 120 {
		t.Fatalf("reattach's first chunk %+v, want a fresh repaint of the screen", c)
	}
	core.Lost("t1")
	if c, ok := nextChunk(t, again); ok {
		t.Fatalf("chunk %+v after the core's CLOSE, want the end", c)
	}
	if err := again.Err(); !port.NotRunning(err) {
		t.Errorf("end %v, want the stream gone (NotRunning)", err)
	}
}

// A terminal that is not there is refused before any stream: NotFound.
func TestAttachUnknownTerminal(t *testing.T) {
	core := hctest.New()
	_, err := core.Client().Attach(context.Background(), "t9")
	if !port.NotFound(err) {
		t.Fatalf("Attach(t9) = %v, want NotFound", err)
	}
}
