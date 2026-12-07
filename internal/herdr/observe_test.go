package herdr_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
)

// frameLine is one terminal.frame record as `herdr terminal session observe` prints it.
func frameLine(data string, full bool, w, h int) string {
	return fmt.Sprintf(`{"type":"terminal.frame","bytes":%q,"encoding":"ansi","full":%v,"width":%d,"height":%d,"seq":1}`+"\n",
		base64.StdEncoding.EncodeToString([]byte(data)), full, w, h)
}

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

// observed is an observer hook that records each observer it starts (its pane and size) and prints records.
type observed struct {
	runs    []string
	records string
}

func (o *observed) observe(_ context.Context, pane string, cols, rows int) (io.Reader, error) {
	o.runs = append(o.runs, fmt.Sprintf("%s %dx%d", pane, cols, rows))
	return strings.NewReader(o.records), nil
}

// sockWith is the fake herdr's client whose observer is o's, with pane w2:a in a 97x23 rect.
func sockWith(t *testing.T, o *observed) *herdr.Socket {
	t.Helper()
	f := fixture()
	f.Tab("w2:t1", 97, 23, "w2:a")
	s := herdrtest.Serve(t, f).Client()
	s.Observe = o.observe
	return s
}

// Attach runs one observer per call, sized as the pane is (its 97x23 rect less herdr's border: 95x21): its full
// first frame is a repaint with the frame's size, an increment is its bytes alone, another record type is skipped, and
// terminal.closed ends the stream. A second Attach runs a new observer, so it starts with a fresh full frame.
func TestAttachObserverFramesThenReattach(t *testing.T) {
	o := &observed{records: frameLine("\x1b[2Jscreen", true, 95, 21) + `{"type":"terminal.other"}` + "\n" +
		frameLine("more", false, 95, 21) + `{"type":"terminal.closed"}` + "\n"}
	s := sockWith(t, o)
	for round := 1; round <= 2; round++ {
		st, err := s.Attach(context.Background(), "w2:a")
		if err != nil {
			t.Fatal(err)
		}
		if len(o.runs) != round || o.runs[round-1] != "w2:a 95x21" {
			t.Fatalf("round %d: observers %v, want one more for w2:a at 95x21", round, o.runs)
		}
		first, _ := nextChunk(t, st)
		if string(first.Data) != "\x1b[2Jscreen" || !first.Repaint || first.Cols != 95 || first.Rows != 21 {
			t.Fatalf("round %d: first chunk %+v, want the full frame as a 95x21 repaint", round, first)
		}
		inc, _ := nextChunk(t, st)
		if string(inc.Data) != "more" || inc.Repaint || inc.Cols != 0 {
			t.Fatalf("round %d: second chunk %+v, want the increment's bytes alone", round, inc)
		}
		if c, ok := nextChunk(t, st); ok {
			t.Fatalf("round %d: chunk %+v after terminal.closed, want the end", round, c)
		}
		if err := st.Err(); !port.NotRunning(err) {
			t.Errorf("round %d: end %v, want the stream gone (NotRunning)", round, err)
		}
	}
}

// A pane the layout does not know is NotFound, and no observer runs; a pane the layout gives no size gets herdr's own.
func TestAttachUnknownPaneAndUnsized(t *testing.T) {
	o := &observed{records: frameLine("x", true, 120, 40)}
	s := sockWith(t, o)
	if _, err := s.Attach(context.Background(), "w9:x"); !port.NotFound(err) {
		t.Fatalf("Attach(w9:x) = %v, want NotFound", err)
	}
	if len(o.runs) != 0 {
		t.Fatalf("observers %v for an unknown pane, want none", o.runs)
	}
	st, err := s.Attach(context.Background(), "w1:p2") // the fixture's panes have no size
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if len(o.runs) != 1 || o.runs[0] != "w1:p2 0x0" {
		t.Fatalf("observers %v, want w1:p2 at herdr's own size", o.runs)
	}
	if c, _ := nextChunk(t, st); c.Cols != 120 || c.Rows != 40 || !c.Repaint {
		t.Errorf("first chunk %+v, want the frame's own 120x40", c)
	}
}

// A line that is no JSON ends the stream with its error.
func TestAttachUnreadableRecord(t *testing.T) {
	s := sockWith(t, &observed{records: "not json\n"})
	st, err := s.Attach(context.Background(), "w2:a")
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := nextChunk(t, st); ok {
		t.Fatalf("chunk %+v, want the end", c)
	}
	if err := st.Err(); err == nil || !strings.Contains(err.Error(), "unreadable record") {
		t.Errorf("end %v, want unreadable record", err)
	}
}
