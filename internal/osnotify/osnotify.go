// Package osnotify shows desktop notifications: on Linux over D-Bus (DBusNotifier, the first backend of
// cmd/obor's notification chain, whose click opens the note's target), on macOS through the installed obor
// app (AppNotifier, first there too: it hands the note to the app in a spool file) and through osascript last;
// on another platform it answers why none showed. Alert is a macOS alert, for a command with
// no terminal to print to. A Note also carries the page it is about (Target): what a click should open.
package osnotify

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"slices"
	"strings"
)

// TargetKind is what a note is about, the closed set of pages a click can open: a task, an agent or the project
// (TargetNone: obor web's "/" — the start page; the zero value).
type TargetKind string

const (
	TargetNone    TargetKind = ""
	TargetTask    TargetKind = "task"
	TargetAgent   TargetKind = "agent"
	TargetProject TargetKind = "project"
)

// Target is the page a note is about: its kind, the project, and its subject (a task id for TargetTask, an agent
// name for TargetAgent; "" for TargetProject and TargetNone).
type Target struct {
	Kind    TargetKind
	Project string
	ID      string
}

// Kind is what a note is about, the closed set the machine settings file's
// notifications.kinds keys name. A backend that only shows the note (the spool, a
// platform notifier) ignores it; the decision makers (serve's notify, the detached
// restart's notifier) read it.
type Kind string

// The note kinds.
const (
	KindNeedsYou      Kind = "needs_you"
	KindDialog        Kind = "dialog"
	KindLeadAsks      Kind = "lead_asks"
	KindIdle          Kind = "idle"
	KindRestartFailed Kind = "restart_failed"
)

// kinds is every note kind, the closed set Valid checks membership in and Kinds lists: the one
// writing of the set, so a reader over every kind (the settings defaults, a page's effective
// kinds) cannot drift from what Valid accepts.
var kinds = []Kind{KindNeedsYou, KindDialog, KindLeadAsks, KindIdle, KindRestartFailed}

// Kinds is every note kind, in the order above.
func Kinds() []Kind { return slices.Clone(kinds) }

// Valid reports whether k is one of the note kinds.
func (k Kind) Valid() bool { return slices.Contains(kinds, k) }

// Note is one notification for the owner. A later note with the same Key replaces this one ("": replaces
// nothing); Group is the project, whose notes group together; Kind says which settings kind it is ("": the
// senders that are not the owner's notes, a test note among them).
type Note struct {
	Key    string
	Group  string
	Kind   Kind
	Title  string
	Body   string
	Target Target
}

// Notifier shows a notification. Post is its seam (nil: osascript); GOOS names the platform it acts for ("": this
// one).
type Notifier struct {
	Post func(ctx context.Context, n Note) error
	GOOS string
}

// Show posts n, bounded by ctx; its error is why nothing showed: another platform than darwin, or osascript's own
// message.
func (n Notifier) Show(ctx context.Context, note Note) error {
	if cmp.Or(n.GOOS, runtime.GOOS) != "darwin" {
		return errors.New("no notifications outside macOS")
	}
	post := n.Post
	if post == nil {
		post = osascript
	}
	if err := post(ctx, note); err != nil {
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
func osascript(ctx context.Context, n Note) error {
	return runScript(ctx, notification, n.Title, n.Body)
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
