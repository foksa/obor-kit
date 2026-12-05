package port

import (
	"context"
	"errors"
	"testing"
	"time"
)

// ctx is the port's tests' context.
var ctx = context.Background()

// fakeOps is an in-memory PaneOps for the port's tests: the pane each read reports (or the error it fails with), the
// terminal's panes, each text its Prompt typed and each start asked of it.
type fakeOps struct {
	pane    Pane
	readErr error
	panes   []Pane
	typed   []string
	starts  []AgentStart
}

func (c *fakeOps) Prompt(_ context.Context, pane, text string, _ bool) (bool, error) {
	c.typed = append(c.typed, pane+": "+text)
	return true, nil
}

func (c *fakeOps) Pane(context.Context, string) (Pane, error) { return c.pane, c.readErr }
func (c *fakeOps) Panes(context.Context) ([]Pane, error)      { return c.panes, nil }
func (c *fakeOps) ProcessInfo(context.Context, string) (ProcessInfo, error) {
	return ProcessInfo{}, nil
}
func (c *fakeOps) Screen(context.Context, string, int) (string, error)         { return "", nil }
func (c *fakeOps) Recent(context.Context, string, int) (string, error)         { return "", nil }
func (c *fakeOps) Styled(context.Context, string, int) (string, string, error) { return "", "", nil }
func (c *fakeOps) WaitStatus(context.Context, string, []string, time.Duration) error {
	return nil
}
func (c *fakeOps) RenamePane(context.Context, string, string) error { return nil }
func (c *fakeOps) Write(context.Context, string, string, bool) error {
	return nil
}
func (c *fakeOps) SendKeys(context.Context, string, ...string) error { return nil }
func (c *fakeOps) Start(_ context.Context, a AgentStart) (Pane, error) {
	c.starts = append(c.starts, a)
	return Pane{ID: a.Pane}, nil
}

// ownNamer is an adapter with a name registry of its own: Named reports found rather than scanning its panes.
type ownNamer struct {
	*fakeOps
	found Pane
}

func (n ownNamer) Named(context.Context, string) (Pane, error) { return n.found, nil }

// The guard in front of every terminal's Prompt: a pane that runs no agent is refused as NotFound, a blocked one as
// Blocked with its Note in the message (or without one), a failed read of the pane is returned; each of them before any
// key or text. An idle agent is typed to through the adapter's own Prompt.
func TestControl(t *testing.T) {
	t.Parallel()
	readErr := errors.New("hc terminal.get: no core answered")
	for _, tc := range []struct {
		name  string
		c     *fakeOps
		check func(err error) bool
		want  string // the refusal's message; "" when the prompt goes through
	}{
		{"no agent", &fakeOps{pane: Pane{ID: "t1"}}, NotFound, "t1 runs no agent"},
		{"blocked", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "blocked",
			Note: "permission: approve Bash: ls"}}, Blocked, "t1 is blocked (permission: approve Bash: ls): typing would answer its dialog"},
		{"blocked with no note", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "blocked"}}, Blocked,
			"t1 is blocked: typing would answer its dialog"},
		{"pane read fails", &fakeOps{readErr: readErr}, func(err error) bool { return errors.Is(err, readErr) },
			readErr.Error()},
		{"idle", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			began, err := Control(tc.c).Prompt(ctx, "t1", "wake", true)
			if tc.check == nil {
				if !began || err != nil {
					t.Fatalf("Prompt = began %v, %v; want it typed", began, err)
				}
				if got := tc.c.typed; len(got) != 1 || got[0] != "t1: wake" {
					t.Errorf("typed %q, want the wake through the adapter's Prompt", got)
				}
				return
			}
			if began || !tc.check(err) {
				t.Fatalf("Prompt = began %v, %v; want a refusal before any typing", began, err)
			}
			if err.Error() != tc.want {
				t.Errorf("refusal = %q, want %q", err.Error(), tc.want)
			}
			if got := tc.c.typed; len(got) != 0 {
				t.Errorf("typed %q, want nothing", got)
			}
		})
	}
}

// A terminal's own agent start survives the guard: Start is part of PaneOps.
func TestControlKeepsStart(t *testing.T) {
	t.Parallel()
	c := &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}}
	a := AgentStart{Pane: "t1", Kind: "claude"}
	if p, err := Control(c).Start(ctx, a); err != nil || p.ID != "t1" {
		t.Errorf("Start through the control = %+v, %v; want the terminal's start", p, err)
	}
	if len(c.starts) != 1 || c.starts[0].Pane != a.Pane || c.starts[0].Kind != a.Kind {
		t.Errorf("started %+v, want the terminal's own Start asked once", c.starts)
	}
}

// An adapter with no name registry of its own gets the label scan: the live pane labelled name whose program reports an
// agent, and NotFound for a name no live agent holds.
func TestControlNamedScansLabels(t *testing.T) {
	t.Parallel()
	c := &fakeOps{panes: []Pane{
		{ID: "t1", Label: "w1", Agent: "claude", Group: "proj"},
		{ID: "t2", Label: "w2"},
		{ID: "t3", Label: "w2", Agent: "codex"},
	}}
	got, err := Control(c).Named(ctx, "w1")
	if err != nil || got.ID != "t1" || got.Agent != "claude" || got.Group != "" {
		t.Errorf("Named w1 = %+v, %v; want t1's live agent, no group", got, err)
	}
	if got, err = Control(c).Named(ctx, "w2"); err != nil || got.ID != "t3" {
		t.Errorf("Named w2 = %+v, %v; want the pane whose live agent holds the label", got, err)
	}
	if _, err = Control(c).Named(ctx, "nobody"); !NotFound(err) || err.Error() != "no live agent is labelled nobody" {
		t.Errorf("Named nobody = %v, want NotFound and its reason", err)
	}
}

// An adapter with its own name registry keeps it: the label scan is only for a terminal without one.
func TestControlKeepsOwnNamed(t *testing.T) {
	t.Parallel()
	c := ownNamer{fakeOps: &fakeOps{panes: []Pane{{ID: "t1", Label: "w1", Agent: "claude"}}},
		found: Pane{ID: "reg:w1"}}
	if got, err := Control(c).Named(ctx, "w1"); err != nil || got.ID != "reg:w1" {
		t.Errorf("Named w1 = %+v, %v; want the adapter's own registry", got, err)
	}
}

// snapshotPanes is a Panes whose snapshot carries note (or fails with err).
type snapshotPanes struct {
	note string
	err  error
}

func (p snapshotPanes) Subscribe(context.Context) (*Stream, error) { return nil, nil }
func (p snapshotPanes) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{Note: p.note}, p.err
}

// NoteOf is the note a terminal without one of its own gets: one snapshot's Note; its error propagates.
func TestNoteOf(t *testing.T) {
	t.Parallel()
	if got, err := NoteOf(snapshotPanes{note: "newer terminal"})(ctx); err != nil || got != "newer terminal" {
		t.Errorf("NoteOf = %q, %v; want the snapshot's note", got, err)
	}
	bad := errors.New("no answer")
	if _, err := NoteOf(snapshotPanes{err: bad})(ctx); err != nil {
		if !errors.Is(err, bad) {
			t.Errorf("NoteOf over a failed snapshot = %v, want its error", err)
		}
	}
}

// notifier is an adapter's own toast: it records each call.
type notifier struct{ calls int }

func (n *notifier) Notify(context.Context, string, string) error { n.calls++; return nil }

// pagePanes is a Panes that notifies through notifier.
type pagePanes struct {
	fakePanes
	n *notifier
}

func (p pagePanes) Notify(ctx context.Context, title, body string) error {
	return p.n.Notify(ctx, title, body)
}

// fakePanes is a Panes with no toast of its own.
type fakePanes struct{}

func (fakePanes) Subscribe(context.Context) (*Stream, error) { return nil, nil }
func (fakePanes) Snapshot(context.Context) (Snapshot, error) { return Snapshot{}, nil }

// Toast is the adapter's own toast when it has one; a terminal without one gets osnotify's, bounded by ctx, its failure
// a NotShown naming the terminal.
func TestToast(t *testing.T) {
	t.Parallel()
	p := pagePanes{n: &notifier{}}
	if err := Toast("hc", p)(ctx, "t", "b"); err != nil || p.n.calls != 1 {
		t.Errorf("Toast over an adapter with its own Notify = %v, calls %d; want the adapter's", err, p.n.calls)
	}
	// A cancelled context stops osnotify before osascript runs: the terminal's name is in the reason.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	var ns *NotShown
	if err := Toast("rex", fakePanes{})(canceled, "t", "b"); !errors.As(err, &ns) ||
		len(ns.Reason) < 5 || ns.Reason[:5] != "rex: " {
		t.Errorf("Toast over an adapter without one = %v, want a NotShown naming the terminal", err)
	}
}
