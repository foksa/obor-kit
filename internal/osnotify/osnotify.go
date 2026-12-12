// Package osnotify shows a desktop notification for a terminal that has none of its own (internal/hc, internal/rex):
// on macOS a notification from osascript; on another platform none. Alert is a macOS alert, for a command with no
// terminal to print to.
package osnotify

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

// Notifier shows a notification. Post is its seam (nil: osascript); GOOS names the platform it acts for ("": this
// one).
type Notifier struct {
	Post func(ctx context.Context, title, body string) error
	GOOS string
}

// Show posts title and body, bounded by ctx; its error is why nothing showed: another platform than darwin, or
// osascript's own message.
func (n Notifier) Show(ctx context.Context, title, body string) error {
	if cmp.Or(n.GOOS, runtime.GOOS) != "darwin" {
		return errors.New("no notifications outside macOS")
	}
	post := n.Post
	if post == nil {
		post = osascript
	}
	if err := post(ctx, title, body); err != nil {
		return errors.New("osascript: " + err.Error())
	}
	return nil
}

// The scripts osascript runs: the title and body are their arguments, never part of their source.
const (
	notification = "display notification (item 2 of argv) with title (item 1 of argv)"
	alert        = "display alert (item 1 of argv) message (item 2 of argv)"
)

// Alert shows title and body in a macOS alert and returns once it is dismissed, or with why none showed.
func Alert(ctx context.Context, title, body string) error { return runScript(ctx, alert, title, body) }

// osascript posts the notification.
func osascript(ctx context.Context, title, body string) error {
	return runScript(ctx, notification, title, body)
}

// scriptArgs is osascript's arguments for the one-line script do: the title and body follow it after `--`, so a title
// that starts with a dash is no option.
func scriptArgs(do, title, body string) []string {
	return []string{"-e", "on run argv", "-e", do, "-e", "end run", "--", title, body}
}

// runScript runs do in osascript; a failure carries osascript's own message.
func runScript(ctx context.Context, do, title, body string) error {
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", scriptArgs(do, title, body)...).CombinedOutput()
	if err != nil {
		if m := strings.TrimSpace(string(out)); m != "" {
			return errors.New(m)
		}
		return err
	}
	return nil
}
