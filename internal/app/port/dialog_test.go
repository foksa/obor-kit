package port

import (
	"errors"
	"testing"
)

// AtDialog: an agent its terminal reads idle or done whose screen shows its kind's dialog is blocked, its Note kept;
// idle with no dialog, working at a dialog, a read that failed, a pane that runs no agent and no rule keep the
// terminal's word. The screen is read only for idle or done, and the rule gets the pane's kind and that screen. An open
// wait of its hook blocks an idle or done agent with no screen read, and leaves a working one and a bare pane; an open
// background question blocks a working agent too, and no other status.
func TestAtDialog(t *testing.T) {
	t.Parallel()
	const frame = "❯ 4. [✔] Kiwi\nenter to confirm · ctrl+g to edit in Vim · esc to cancel"
	dialog := func(kind, screen string) bool { return kind == "claude" && screen == frame }
	background := HookWait{Open: true, Background: true}
	readErr := errors.New("herdr pane.read: gone")
	for _, c := range []struct {
		name   string
		pane   Pane
		seen   DialogSeen
		screen string
		err    error
		want   string   // the status AtDialog answers
		reads  int      // screen reads
		wait   HookWait // the open wait its hook reported
	}{
		{"idle at the dialog", Pane{ID: "t1", Agent: "claude", Status: "idle", Note: "n"}, dialog, frame, nil, "blocked", 1, HookWait{}},
		{"done at the dialog", Pane{ID: "t1", Agent: "claude", Status: "done"}, dialog, frame, nil, "blocked", 1, HookWait{}},
		{"idle, no dialog", Pane{ID: "t1", Agent: "claude", Status: "idle"}, dialog, "❯ ", nil, "idle", 1, HookWait{}},
		{"done, another kind's rule", Pane{ID: "t1", Agent: "codex", Status: "done"}, dialog, frame, nil, "done", 1, HookWait{}},
		{"working at the dialog", Pane{ID: "t1", Agent: "claude", Status: "working"}, dialog, frame, nil, "working", 0, HookWait{}},
		{"blocked", Pane{ID: "t1", Agent: "claude", Status: "blocked"}, dialog, frame, nil, "blocked", 0, HookWait{}},
		{"the read fails", Pane{ID: "t1", Agent: "claude", Status: "idle"}, dialog, frame, readErr, "idle", 1, HookWait{}},
		{"no agent", Pane{ID: "t1", Status: "idle"}, dialog, frame, nil, "idle", 0, HookWait{}},
		{"no rule", Pane{ID: "t1", Agent: "claude", Status: "idle"}, nil, frame, nil, "idle", 0, HookWait{}},
		{"idle, an open wait", Pane{ID: "t1", Agent: "claude", Status: "idle", Note: "n"}, dialog, "❯ ", nil, "blocked", 0, HookWait{Open: true}},
		{"done, an open wait, no rule", Pane{ID: "t1", Agent: "claude", Status: "done"}, nil, "❯ ", nil, "blocked", 0, HookWait{Open: true}},
		{"working, an open wait", Pane{ID: "t1", Agent: "claude", Status: "working"}, dialog, frame, nil, "working", 0, HookWait{Open: true}},
		{"working, a background question", Pane{ID: "t1", Agent: "codex", Status: "working", Note: "n"}, dialog, "", nil, "blocked", 0, background},
		{"idle, a background question", Pane{ID: "t1", Agent: "codex", Status: "idle"}, dialog, "", nil, "blocked", 0, background},
		{"unknown, a background question", Pane{ID: "t1", Agent: "codex", Status: "unknown"}, dialog, "", nil, "unknown", 0, background},
		{"no agent, an open wait", Pane{ID: "t1", Status: "idle"}, dialog, frame, nil, "idle", 0, HookWait{Open: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			reads := 0
			got := AtDialog(c.pane, c.wait, c.seen, func() (string, error) { reads++; return c.screen, c.err })
			if got.Status != c.want {
				t.Errorf("status %q, want %q", got.Status, c.want)
			}
			if want := c.pane; got.ID != want.ID || got.Agent != want.Agent || got.Note != want.Note {
				t.Errorf("pane %+v, want %+v with only its status changed", got, want)
			}
			if reads != c.reads {
				t.Errorf("%d screen reads, want %d", reads, c.reads)
			}
		})
	}
}
