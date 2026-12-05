package launch_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/launch"
	"obor/internal/store"
)

// An agent neither the config nor a recorded session knows is ErrUnknownAgent, with read's message.
func TestScreenRefusesAnUnknownAgent(t *testing.T) {
	t.Parallel()
	x := setup(t)
	_, err := x.launcher(io.Discard).Screen(context.Background(), "pj-nobody", 60)
	if !errors.Is(err, launch.ErrUnknownAgent) {
		t.Fatalf("Screen error %v, want ErrUnknownAgent", err)
	}
	if got, want := err.Error(), "unknown agent pj-nobody (no lane, role or recorded session)"; got != want {
		t.Errorf("Screen refusal %q, want %q", got, want)
	}
}

// A known agent with no pane labelled with its name is ErrNoPane, whether the config or a recorded session knows it,
// and a pane that goes between the lookup and the read is the same refusal.
func TestScreenRefusesNoPane(t *testing.T) {
	t.Parallel()
	t.Run("a configured agent", func(t *testing.T) {
		x := setup(t)
		_, err := x.launcher(io.Discard).Screen(context.Background(), "pj-l-01", 60)
		if !errors.Is(err, launch.ErrNoPane) {
			t.Fatalf("Screen error %v, want ErrNoPane", err)
		}
		if got, want := err.Error(), "no pane labelled pj-l-01"; got != want {
			t.Errorf("Screen refusal %q, want %q", got, want)
		}
	})
	t.Run("a recorded session", func(t *testing.T) {
		x := setup(t)
		recordSessions(t, x.p.Root, store.Session{Agent: "pj-old", Kind: "claude", ID: "sid-old", Started: time.Now().Unix()})
		_, err := x.launcher(io.Discard).Screen(context.Background(), "pj-old", 60)
		if !errors.Is(err, launch.ErrNoPane) {
			t.Fatalf("Screen error %v, want ErrNoPane", err)
		}
		if got, want := err.Error(), "no pane labelled pj-old"; got != want {
			t.Errorf("Screen refusal %q, want %q", got, want)
		}
	})
	t.Run("the pane goes between the lookup and the read", func(t *testing.T) {
		x := setup(t)
		x.f.Agent("w1:p1", "pj-l-01", "idle", x.lane, func(p *mpane) { p.Label = "pj-l-01" })
		x.f.Once("Recent", termError("recent", "not found", "pane w1:p1 not found"))
		_, err := x.launcher(io.Discard).Screen(context.Background(), "pj-l-01", 60)
		if !errors.Is(err, launch.ErrNoPane) {
			t.Fatalf("Screen error %v, want ErrNoPane", err)
		}
		if got, want := err.Error(), "no pane labelled pj-l-01"; got != want {
			t.Errorf("Screen refusal %q, want %q", got, want)
		}
	})
}

// A terminal that cannot list its panes or read one is ErrTerminalUnreachable, named as such rather than as a missing
// pane.
func TestScreenRefusesAnUnreachableTerminal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, method string }{
		{"pane list", "Panes"},
		{"pane read", "Recent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := setup(t)
			x.f.Agent("w1:p1", "pj-l-01", "idle", x.lane, func(p *mpane) { p.Label = "pj-l-01" })
			x.f.Fail(c.method, errors.New("herdr went away"))
			_, err := x.launcher(io.Discard).Screen(context.Background(), "pj-l-01", 60)
			if !errors.Is(err, launch.ErrTerminalUnreachable) {
				t.Fatalf("Screen error %v, want ErrTerminalUnreachable", err)
			}
			if got, want := err.Error(), "terminal unreachable: herdr went away"; got != want {
				t.Errorf("Screen refusal %q, want %q", got, want)
			}
		})
	}
}

// Styled is the terminal's one styled read of the agent's pane, as it answered, with its text the read stripped of its
// escapes (no second read); its refusals are Screen's.
func TestStyledTextIsTheReadStripped(t *testing.T) {
	t.Parallel()
	x := setup(t)
	x.f.Agent("w1:p1", "pj-l-01", "idle", x.lane, func(p *mpane) {
		p.Label, p.Screen = "pj-l-01", "another read"
		p.Styled, p.Format = "\x1b[0m\x1b[1m❯\x1b[0m hi\r\n\x1b[38;5;1mred\x1b[0m", port.FormatANSI
	})
	s, err := x.launcher(io.Discard).Styled(context.Background(), "pj-l-01", 60)
	want := launch.Screen{Text: "❯ hi\nred", Styled: "\x1b[0m\x1b[1m❯\x1b[0m hi\r\n\x1b[38;5;1mred\x1b[0m", Format: port.FormatANSI}
	if err != nil || s != want {
		t.Fatalf("Styled = %+v, %v; want %+v", s, err, want)
	}
	for _, c := range x.f.Calls() {
		if strings.HasPrefix(c, "Screen") || strings.HasPrefix(c, "Recent") {
			t.Errorf("Styled made a second read: %s", c)
		}
	}
	x.f.Once("Styled", termError("styled", "not found", "pane w1:p1 not found"))
	if _, err := x.launcher(io.Discard).Styled(context.Background(), "pj-l-01", 60); !errors.Is(err, launch.ErrNoPane) {
		t.Errorf("Styled of a pane that went = %v, want ErrNoPane", err)
	}
}
