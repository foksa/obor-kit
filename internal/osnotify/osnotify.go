// Package osnotify shows desktop notifications. DesktopFor chooses the platform's desktop backend, the first of
// cmd/obor's notification chain: on Linux D-Bus (DBusNotifier, whose click opens the note's target), on macOS
// the installed obor app (AppNotifier: it hands the note to the app in a spool file) with osascript as the
// script fallback; on another platform none, which answers why nothing showed. Alert is a macOS alert, for a
// command with no terminal to print to. A Note also carries the page it is about (Target): what a click should
// open.
package osnotify

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
)

// Desktop is the platform's desktop notification backend as DesktopFor chooses it: Name ("dbus", "app", "" for
// none), Show (how it shows a note: an UnavailableError when it showed nothing definitely, a DeniedError when
// the owner turned obor's notifications off, any other error when the note may have landed), Script (the
// script fallback: osascript on macOS, nil where the platform has none), Withdraw (removes the note shown under
// a key where the backend can; a key never shown or already removed is no error), State (its passive state for
// the Settings page) and Close (ends what it holds: D-Bus's connection and click listener). DesktopFor fills
// every field, the none backend's too: its Withdraw does nothing, and neither can an osascript note be
// withdrawn.
type Desktop struct {
	Name     string
	Show     func(ctx context.Context, n Note) error
	Script   func(ctx context.Context, n Note) error
	Withdraw func(ctx context.Context, key string) error
	State    func() DesktopState
	Close    func() error
}

// DesktopState is a desktop backend's passive state, read without asking the backend anything: on macOS
// whether the installed app can take notes (Capable) and the authorization the app last reported with its Unix
// time (Authorization "", Updated 0: none reported). A backend that knows nothing until a note posts (D-Bus)
// and the none backend leave every field zero.
type DesktopState struct {
	Capable       *bool
	Authorization string
	Updated       int64
}

// DesktopFor is the desktop backend for goos (the caller's runtime.GOOS): on linux D-Bus over a session-bus
// connection dialled at its first post, whose clicks open their target through open (nil: a short-lived
// command's backend, whose notes offer no click); on darwin the obor app at app (the caller's
// service.AppPath of home) with its spool under home (the caller's env), and osascript as the script
// fallback; elsewhere none, whose Show answers UnavailableError.
func DesktopFor(goos, home, app string, open func(ctx context.Context, t Target) error) Desktop {
	switch goos {
	case "linux":
		d := NewDBusNotifier(open)
		return Desktop{Name: "dbus", Show: d.Show, Withdraw: d.Withdraw, State: noState, Close: d.Close}
	case "darwin":
		a := AppNotifier{Home: home, App: app}
		return Desktop{Name: "app", Show: a.Show, Script: Notifier{}.Show, Withdraw: a.Withdraw, State: a.state, Close: closeNothing}
	}
	return Desktop{
		Show: func(context.Context, Note) error {
			return &UnavailableError{Reason: "no desktop notifications on " + goos}
		},
		Withdraw: withdrawNothing, State: noState, Close: closeNothing,
	}
}

func noState() DesktopState { return DesktopState{} }

func closeNothing() error { return nil }

func withdrawNothing(context.Context, string) error { return nil }

// TargetKind is what a note is about, the closed set of pages a click can open: a task, an agent or the project
// (TargetNone: obor web's "/" — the start page; the zero value).
type TargetKind string

const (
	TargetNone    TargetKind = ""
	TargetTask    TargetKind = "task"
	TargetAgent   TargetKind = "agent"
	TargetProject TargetKind = "project"
)

// Route is the kind's letter in obor web's page route and in the obor app's spool file (t, a, p; "" for
// TargetNone); ok is false for a kind outside the set, which each reader refuses in its own words.
func (k TargetKind) Route() (letter string, ok bool) {
	switch k {
	case TargetNone:
		return "", true
	case TargetTask:
		return "t", true
	case TargetAgent:
		return "a", true
	case TargetProject:
		return "p", true
	}
	return "", false
}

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
	KindTerminalGone  Kind = "terminal_gone"
	KindInternetOpen  Kind = "internet_open"
	KindPlugin        Kind = "plugin"
)

// kinds is every note kind, the closed set Valid checks membership in and Kinds lists: the one
// writing of the set, so a reader over every kind (the settings defaults, a page's effective
// kinds) cannot drift from what Valid accepts.
var kinds = []Kind{KindNeedsYou, KindDialog, KindLeadAsks, KindIdle, KindRestartFailed, KindTerminalGone, KindInternetOpen, KindPlugin}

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

// Notifier shows a notification through osascript, macOS's script fallback (DesktopFor offers it on darwin
// only). Post is its seam (nil: osascript).
type Notifier struct {
	Post func(ctx context.Context, n Note) error
}

// Show posts n, bounded by ctx; a failure is an UnavailableError with osascript's own message: nothing showed.
func (n Notifier) Show(ctx context.Context, note Note) error {
	post := n.Post
	if post == nil {
		post = osascript
	}
	if err := post(ctx, note); err != nil {
		return &UnavailableError{Reason: "osascript: " + err.Error()}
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
