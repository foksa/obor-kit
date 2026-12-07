package herdr_test

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdr/herdrtest"
)

// controls is a control session hook that records each session (its pane, size and takeover), prints records and
// notes when a session's ctx ended.
type controls struct {
	mu      sync.Mutex
	log     []string
	records string
}

func (c *controls) control(ctx context.Context, pane string, cols, rows int, takeover bool) (io.Reader, error) {
	c.mu.Lock()
	n := len(c.log)
	line := fmt.Sprintf("%s %dx%d", pane, cols, rows)
	if takeover {
		line += " takeover"
	}
	c.log = append(c.log, line)
	c.mu.Unlock()
	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, c.records)
		<-ctx.Done()
		c.mu.Lock()
		c.log = append(c.log, fmt.Sprintf("end %d", n))
		c.mu.Unlock()
		pw.Close()
	}()
	return pr, nil
}

func (c *controls) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.log...)
}

// Fit holds the pane with a control session of the size, returning at its first frame; Resize takes over with a
// session of the new size and ends the old one; Release takes over at the size given, then ends that session too. A
// pane the layout does not know is not found before any session; a session that ends before a frame is refused with
// its line. AttachAt draws the observer at the held size.
func TestFitControlSessionTakesOverAndReleases(t *testing.T) {
	f := fixture()
	f.Tab("w2:t1", 97, 23, "w2:a")
	s := herdrtest.Serve(t, f).Client()
	c := &controls{records: frameLine("\x1b[2J", true, 44, 20)}
	s.Control = c.control
	ctx := context.Background()

	if _, err := s.Fit(ctx, "w9:z", 44, 20); !port.NotFound(err) {
		t.Fatalf("Fit of an unknown pane: %v, want not found", err)
	}
	if got := c.all(); len(got) != 0 {
		t.Fatalf("sessions %q for an unknown pane, want none", got)
	}
	fit, err := s.Fit(ctx, "w2:a", 44, 20)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := c.all(), []string{"w2:a 44x20"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after Fit: sessions %q, want %q", got, want)
	}
	if err := fit.Resize(ctx, 50, 22); err != nil {
		t.Fatal(err)
	}
	if got, want := c.all(), []string{"w2:a 44x20", "w2:a 50x22 takeover", "end 0"}; !waitLog(c, want) {
		t.Fatalf("after Resize: sessions %q, want %q", got, want)
	}
	if err := fit.Release(ctx, 95, 21); err != nil {
		t.Fatal(err)
	}
	want := []string{"w2:a 44x20", "w2:a 50x22 takeover", "end 0", "w2:a 95x21 takeover", "end 1", "end 3"}
	if !waitLog(c, want) {
		t.Fatalf("after Release: sessions %q, want %q", c.all(), want)
	}

	o := &observed{records: frameLine("x", true, 44, 20)}
	s.Observe = o.observe
	st, err := s.AttachAt(ctx, "w2:a", 44, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if len(o.runs) != 1 || o.runs[0] != "w2:a 44x20" {
		t.Errorf("AttachAt's observers %v, want one at the held 44x20", o.runs)
	}

	s.Control = func(context.Context, string, int, int, bool) (io.Reader, error) {
		return strings.NewReader(""), nil
	}
	if _, err := s.Fit(ctx, "w2:a", 44, 20); err == nil || !strings.Contains(err.Error(), "the control session ended") {
		t.Errorf("a session that ends before a frame: %v, want its end refused", err)
	}
}

// waitLog waits for c's log to be want, its sessions in order and their ends in any order (each ends on its own
// goroutine).
func waitLog(c *controls, want []string) bool {
	sorted := func(l []string) []string {
		l = append([]string(nil), l...)
		sort.SliceStable(l, func(i, j int) bool {
			return !strings.HasPrefix(l[i], "end ") && strings.HasPrefix(l[j], "end ") ||
				strings.HasPrefix(l[i], "end ") && strings.HasPrefix(l[j], "end ") && l[i] < l[j]
		})
		return l
	}
	for range 500 {
		if reflect.DeepEqual(sorted(c.all()), sorted(want)) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}
