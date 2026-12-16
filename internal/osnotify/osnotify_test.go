package osnotify

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A notification shows with the title and body as they are (quotes and backslashes included); when osascript
// fails, Show's error is an UnavailableError with osascript's message: nothing showed.
func TestShow(t *testing.T) {
	ctx := context.Background()
	type call struct{ title, body string }
	var calls []call
	post := func(err error) func(context.Context, Note) error {
		return func(_ context.Context, n Note) error {
			calls = append(calls, call{n.Title, n.Body})
			return err
		}
	}

	t.Run("it shows with title and body as given", func(t *testing.T) {
		calls = nil
		want := call{`obor: "w1" needs you \ now`, `it said 'hi' \n "quoted" \"`}
		if err := (Notifier{Post: post(nil)}).Show(ctx, Note{Title: want.title, Body: want.body}); err != nil {
			t.Fatalf("Show = %v, want shown", err)
		}
		if len(calls) != 1 || calls[0] != want {
			t.Errorf("post calls = %q, want one with %q", calls, want)
		}
	})
	t.Run("a failure is unavailable with osascript's message", func(t *testing.T) {
		calls = nil
		err := (Notifier{Post: post(errors.New("execution error: not allowed"))}).Show(ctx, Note{Title: "t", Body: "b"})
		if len(calls) != 1 {
			t.Fatalf("post calls = %q, want one", calls)
		}
		var un *UnavailableError
		if !errors.As(err, &un) || un.Reason != "osascript: execution error: not allowed" {
			t.Errorf("Show = %v, want an UnavailableError with osascript's message", err)
		}
	})
}

// The chooser is the one place a platform's desktop backend is picked: D-Bus on linux (no script fallback, no
// passive state), the obor app on darwin (osascript as its script fallback, the app's state), none elsewhere
// (its Show says why). Every field is set for each, the none backend's too.
func TestDesktopFor(t *testing.T) {
	// No real session bus is dialled: a linux host running this test has a bus address that names nothing.
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "no-bus"))
	ctx := context.Background()
	home := t.TempDir()
	for _, c := range []struct {
		goos       string
		name       string
		script     bool
		capable    bool // State reports a capability (false: no field)
		showReason string
	}{
		{goos: "linux", name: "dbus", showReason: "no session bus"},
		{goos: "darwin", name: "app", script: true, capable: true,
			showReason: "no installed obor.app can take notifications"},
		{goos: "windows", name: "", showReason: "no desktop notifications on windows"},
	} {
		t.Run(c.goos, func(t *testing.T) {
			d := DesktopFor(c.goos, home, filepath.Join(home, "Applications", "obor.app"), nil)
			if d.Show == nil || d.Withdraw == nil || d.State == nil || d.Close == nil {
				t.Fatalf("DesktopFor(%s): show set %v, withdraw set %v, state set %v, close set %v; want every field set",
					c.goos, d.Show != nil, d.Withdraw != nil, d.State != nil, d.Close != nil)
			}
			if d.Name != c.name {
				t.Errorf("DesktopFor(%s).Name = %q, want %q", c.goos, d.Name, c.name)
			}
			if (d.Script != nil) != c.script {
				t.Errorf("DesktopFor(%s): script fallback set %v, want %v", c.goos, d.Script != nil, c.script)
			}
			st := d.State()
			if (st.Capable != nil) != c.capable || st.Authorization != "" || st.Updated != 0 {
				t.Errorf("DesktopFor(%s).State() = %+v, want capability reported %v and no authorization", c.goos, st, c.capable)
			}
			var un *UnavailableError
			if err := d.Show(ctx, Note{Title: "t", Body: "b"}); !errors.As(err, &un) || !strings.Contains(un.Reason, c.showReason) {
				t.Errorf("DesktopFor(%s).Show = %v, want unavailable naming %q", c.goos, err, c.showReason)
			}
			if err := d.Withdraw(ctx, "k"); err != nil {
				t.Errorf("DesktopFor(%s).Withdraw of a key never shown = %v, want nil", c.goos, err)
			}
			if err := d.Close(); err != nil {
				t.Errorf("DesktopFor(%s).Close = %v, want nil", c.goos, err)
			}
		})
	}
}

// A target kind's route letter is the one mapping the spool and the click opener read; a kind outside the set
// has none.
func TestTargetKindRoute(t *testing.T) {
	for _, c := range []struct {
		kind   TargetKind
		letter string
		ok     bool
	}{
		{TargetNone, "", true},
		{TargetTask, "t", true},
		{TargetAgent, "a", true},
		{TargetProject, "p", true},
		{TargetKind("lane"), "", false},
	} {
		if letter, ok := c.kind.Route(); letter != c.letter || ok != c.ok {
			t.Errorf("TargetKind(%q).Route() = %q, %v; want %q, %v", c.kind, letter, ok, c.letter, c.ok)
		}
	}
}

// An alert's text is osascript's argument after `--`, never part of the script's source.
func TestAlertPassesItsTextAsAnArgument(t *testing.T) {
	const line = `-FAIL "quoted" \ it's`
	args := scriptArgs(alert, "obor", line)
	end := slices.Index(args, "--")
	if end < 0 || !slices.Equal(args[end+1:], []string{"obor", line}) {
		t.Fatalf("osascript's arguments = %q, want the title and the line as they are after --", args)
	}
	if source := strings.Join(args[:end], "\n"); !strings.Contains(source, "display alert") || strings.Contains(source, "quoted") {
		t.Errorf("the script = %q, want display alert without the line in it", source)
	}
}
