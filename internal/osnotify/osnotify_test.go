package osnotify

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// On darwin a notification shows with the title and body as they are (quotes and backslashes included); when it
// fails, or off darwin, Show's error is the reason.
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

	t.Run("darwin shows it with title and body as given", func(t *testing.T) {
		calls = nil
		want := call{`obor: "w1" needs you \ now`, `it said 'hi' \n "quoted" \"`}
		if err := (Notifier{GOOS: "darwin", Post: post(nil)}).Show(ctx, Note{Title: want.title, Body: want.body}); err != nil {
			t.Fatalf("Show = %v, want shown", err)
		}
		if len(calls) != 1 || calls[0] != want {
			t.Errorf("post calls = %q, want one with %q", calls, want)
		}
	})
	t.Run("a failure is an error with osascript's message", func(t *testing.T) {
		calls = nil
		err := (Notifier{GOOS: "darwin", Post: post(errors.New("execution error: not allowed"))}).Show(ctx, Note{Title: "t", Body: "b"})
		if len(calls) != 1 {
			t.Fatalf("post calls = %q, want one", calls)
		}
		if err == nil || err.Error() != "osascript: execution error: not allowed" {
			t.Errorf("Show = %v, want osascript's message", err)
		}
	})
	t.Run("another platform is an error and shows nothing", func(t *testing.T) {
		calls = nil
		err := (Notifier{GOOS: "linux", Post: post(nil)}).Show(ctx, Note{Title: "t", Body: "b"})
		if err == nil || !strings.Contains(err.Error(), "outside macOS") {
			t.Errorf("Show = %v, want the platform as the reason", err)
		}
		if len(calls) != 0 {
			t.Errorf("post calls = %q, want none off darwin", calls)
		}
	})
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
