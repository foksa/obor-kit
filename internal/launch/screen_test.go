package launch_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"obor/internal/launch"
	"obor/internal/store"
)

// Screen is obor read's one read, callable outside cmd/obor: the pane PaneOf finds for the agent, read as its recent
// output.
func TestScreenReadsThePanesRecentText(t *testing.T) {
	t.Parallel()
	x := setup(t)
	const agent = "pj-l-01"
	if p := x.f.Agent("w1:p1", agent, "idle", x.lane, func(p *mpane) { p.Label, p.Screen = agent, "one\ntwo" }); p == nil {
		t.Fatal("precondition: no pane scripted")
	}
	text, err := x.launcher(io.Discard).Screen(context.Background(), agent, 2)
	if err != nil {
		t.Fatalf("Screen: %v", err)
	}
	if text != "one\ntwo" {
		t.Errorf("Screen read %q, want the pane's recent text", text)
	}
}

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
