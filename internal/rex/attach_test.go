package rex

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/port"
)

// fakeBlock is a block's screen and size as polled's read sees them, with the reads it took.
type fakeBlock struct {
	mu         sync.Mutex
	screen     string
	cols, rows int
	reads      int
	sized      int
	fail       error
}

func (b *fakeBlock) read(_ context.Context, sized bool) (paint, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	if b.fail != nil {
		return paint{}, b.fail
	}
	p := paint{screen: b.screen}
	if sized {
		b.sized++
		p.cols, p.rows = b.cols, b.rows
	}
	return p, nil
}

func (b *fakeBlock) set(fn func(b *fakeBlock)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(b)
}

// recv is the stream's next chunk if one is ready once the bubble's goroutines are idle (false: none, or C closed).
func recv(st *port.PaneStream) (port.Chunk, bool) {
	synctest.Wait()
	select {
	case c, ok := <-st.C:
		return c, ok
	default:
		return port.Chunk{}, false
	}
}

// The polled stream's first paint is the first read, a repaint with the block's size, its LFs sent as CR LF; a read
// whose screen did not change sends nothing, a changed screen is a repaint, a changed size (read every sizeEvery reads)
// is a size chunk; a failed read ends the stream with its error. A second stream starts with a fresh first paint.
func TestPolledFirstPaintThenRepaintsAndReattach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBlock{screen: "one\ntwo", cols: 100, rows: 30}
		st := polled(context.Background(), time.Second, 2, b.read)
		defer st.Close()
		first, ok := recv(st)
		if !ok || string(first.Data) != "one\r\ntwo" || !first.Repaint || first.Cols != 100 || first.Rows != 30 {
			t.Fatalf("first chunk %+v (ok %v), want the screen as a 100x30 repaint with CR LF", first, ok)
		}
		time.Sleep(time.Second)
		if c, ok := recv(st); ok {
			t.Fatalf("chunk %+v for an unchanged screen, want none", c)
		}
		if b.reads != 2 {
			t.Fatalf("precondition: %d reads after one poll, want 2", b.reads)
		}
		b.set(func(b *fakeBlock) { b.screen = "three" })
		time.Sleep(time.Second)
		if c, _ := recv(st); string(c.Data) != "three" || !c.Repaint || c.Cols != 0 {
			t.Fatalf("chunk %+v after the screen changed, want a repaint of it and no size", c)
		}
		b.set(func(b *fakeBlock) { b.cols, b.rows = 80, 24 })
		time.Sleep(time.Second) // an unsized read: nothing yet
		if c, ok := recv(st); ok {
			t.Fatalf("chunk %+v from an unsized read, want none", c)
		}
		time.Sleep(time.Second)
		if c, _ := recv(st); c.Cols != 80 || c.Rows != 24 || c.Repaint {
			t.Fatalf("chunk %+v after the size changed, want 80x24 alone", c)
		}
		if b.sized != 3 || b.reads != 5 {
			t.Errorf("%d sized reads in %d, want every 2nd of 5", b.sized, b.reads)
		}
		st.Close()
		synctest.Wait()

		again := polled(context.Background(), time.Second, 2, b.read)
		defer again.Close()
		if c, _ := recv(again); string(c.Data) != "three" || !c.Repaint || c.Cols != 80 {
			t.Fatalf("second stream's first chunk %+v, want a fresh 80x24 repaint", c)
		}
		gone := &Error{Op: Terminal + ".format", Code: "not_found", Msg: "no block"}
		b.set(func(b *fakeBlock) { b.fail = gone })
		time.Sleep(time.Second)
		if c, ok := recv(again); ok {
			t.Fatalf("chunk %+v after a failed read, want the end", c)
		}
		if !port.NotFound(again.Err()) {
			t.Errorf("end %v, want the read's NotFound", again.Err())
		}
	})
}

// Attach's first paint is the format method's vt read whole: the lines that scrolled off the 2-row screen come before
// it, so the view's terminal keeps them as its scrollback. Rex has no history read of its own (port.PaneHistory).
func TestAttachFirstPaintCarriesScrollback(t *testing.T) {
	cl, calls := rexStub(t, "old 1\nold 2\nscreen 1\nscreen 2", "", false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := cl.Attach(ctx, "block:b")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var first port.Chunk
	select {
	case first = <-st.C:
	case <-time.After(10 * time.Second):
		t.Fatal("no first paint in 10 s")
	}
	if string(first.Data) != "old 1\r\nold 2\r\nscreen 1\r\nscreen 2" || !first.Repaint || first.Cols != 80 || first.Rows != 2 {
		t.Fatalf("first paint %+v, want the vt read with its scrollback as an 80x2 repaint", first)
	}
	if c := calls(); !strings.Contains(strings.Join(c, "\n"), `"extra_cursor":true`) {
		t.Errorf("calls %q, want the vt read with the cursor", c)
	}
	if _, ok := any(cl).(port.PaneHistory); ok {
		t.Error("Rex has a history read: its first paint would carry the scrollback twice")
	}
}
