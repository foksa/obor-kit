package hc_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/hc"
	"obor/internal/hc/hctest"
)

// Fit holds the terminal at a size as a sizing viewer (an attach without observe, of that size) whose output is
// credited back; Resize is a RESIZE of the new size on its channel; Release sends the size back, then detaches. A
// terminal that is gone is not found, no viewer attached.
func TestFitSizingViewerResizesAndReleases(t *testing.T) {
	core := hctest.New()
	core.Add(hc.Record{Address: "t1", PID: 1, Cwd: "/w", Cols: 120, Rows: 40})
	core.SetScreen("t1", "screen")
	cl := core.Client()
	ctx := context.Background()

	if _, err := cl.Fit(ctx, "t9", 44, 20); !port.NotFound(err) {
		t.Fatalf("Fit of a gone terminal: %v, want not found", err)
	}
	f, err := cl.Fit(ctx, "t1", 44, 20)
	if err != nil {
		t.Fatal(err)
	}
	if n, observers := core.Viewers("t1"); n != 1 || observers {
		t.Fatalf("after Fit: %d viewers (all observers: %v), want 1 that is no observer", n, observers)
	}
	waitSized := func(want []string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !reflect.DeepEqual(core.Sized("t1"), want) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := core.Sized("t1"); !reflect.DeepEqual(got, want) {
			t.Fatalf("sized %q, want %q", got, want)
		}
	}
	waitSized([]string{"attach 44x20"})
	deadline := time.Now().Add(5 * time.Second)
	for core.Credited("t1") != len("screen") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := core.Credited("t1"); got != len("screen") {
		t.Errorf("credited %d bytes, want the first paint's %d", got, len("screen"))
	}

	if err := f.Resize(ctx, 50, 22); err != nil {
		t.Fatal(err)
	}
	waitSized([]string{"attach 44x20", "resize 50x22"})
	if err := f.Release(ctx, 120, 40); err != nil {
		t.Fatal(err)
	}
	waitSized([]string{"attach 44x20", "resize 50x22", "resize 120x40", "close"})
	for n, _ := core.Viewers("t1"); n != 0 && time.Now().Before(deadline); n, _ = core.Viewers("t1") {
		time.Sleep(10 * time.Millisecond)
	}
	if n, _ := core.Viewers("t1"); n != 0 {
		t.Errorf("%d viewers after Release, want 0", n)
	}
}
