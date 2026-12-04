package app

import (
	"context"
	"testing"

	"obor/internal/app/port"
)

// ownPanes is a terminal whose panes have their own notification (port.Notifier).
type ownPanes struct{ port.Panes }

func (ownPanes) Notify(context.Context, string, string) error { return nil }

// barePanes is a terminal whose panes have none: a toast goes through the OS notification.
type barePanes struct{ port.Panes }

// TestNotifyVia pins the toast log's delivery: the terminal's own notification where its panes have one, else the OS
// notification osnotify shows, never the terminal's name for a delivery it did not make.
func TestNotifyVia(t *testing.T) {
	if got := notifyVia(ownPanes{}, "herdr"); got != "herdr" {
		t.Errorf("a terminal with its own notification is logged as through %q, want herdr", got)
	}
	if got := notifyVia(barePanes{}, "hc"); got != "the OS notification" {
		t.Errorf("a terminal without one is logged as through %q, want the OS notification", got)
	}
}
