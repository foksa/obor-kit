package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"obor/internal/osnotify"
)

// The owner looks at a pane only when the terminal holds it focused, names its app, and the Mac shows someone at it
// with that app in front; a terminal or Mac read that fails is not looking, and the Mac is read only for a focused
// pane. Off macOS there is no read (nil: serve treats it as nobody looking).
func TestLooking(t *testing.T) {
	t.Parallel()
	const app = "dev.herdr.app"
	here := osnotify.Presence{Front: app, Idle: 2 * time.Second}
	for _, c := range []struct {
		name       string
		focused    bool
		bundle     string
		focusErr   error
		presence   osnotify.Presence
		presErr    error
		want       bool
		wantMacked bool // the Mac was read
	}{
		{name: "focused, its app in front, someone there: looking", focused: true, bundle: app, presence: here,
			want: true, wantMacked: true},
		{name: "another pane focused: not looking, the Mac not read", bundle: app, presence: here},
		{name: "no app known for the terminal: not looking, the Mac not read", focused: true, presence: here},
		{name: "the terminal read fails: not looking", focused: true, bundle: app, focusErr: errors.New("no herdr server"),
			presence: here},
		{name: "the Mac read fails: not looking", focused: true, bundle: app, presErr: errors.New("ioreg: exit 1"),
			wantMacked: true},
		{name: "another app in front: not looking", focused: true, bundle: app,
			presence: osnotify.Presence{Front: "com.google.Chrome", Idle: 2 * time.Second}, wantMacked: true},
		{name: "the Mac locked: not looking", focused: true, bundle: app,
			presence: osnotify.Presence{Front: app, Locked: true}, wantMacked: true},
		{name: "nobody at the Mac for a minute: not looking", focused: true, bundle: app,
			presence: osnotify.Presence{Front: app, Idle: time.Minute}, wantMacked: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var asked string
			macked := false
			l := look{
				focused: func(_ context.Context, pane string) (bool, string, error) {
					asked = pane
					return c.focused, c.bundle, c.focusErr
				},
				presence: func(context.Context) (osnotify.Presence, error) {
					macked = true
					return c.presence, c.presErr
				},
			}
			if got := l.looking(context.Background(), "w1:p1"); got != c.want {
				t.Errorf("looking = %v, want %v", got, c.want)
			}
			if asked != "w1:p1" {
				t.Errorf("terminal asked about %q, want w1:p1", asked)
			}
			if macked != c.wantMacked {
				t.Errorf("Mac read = %v, want %v", macked, c.wantMacked)
			}
		})
	}
	if lookerOf(nil, nil, nil, "linux") != nil {
		t.Error("lookerOf on linux is a read, want nil")
	}
}
