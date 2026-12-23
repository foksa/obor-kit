package port

import (
	"errors"
	"fmt"
	"testing"
)

// AtDialog, by the terminal's word, the open wait its hook reported and what the screen shows (its kind's dialog, none,
// a read that failed): an idle or done agent is blocked by the dialog, by an open wait with no read of the screen, and
// by a subagent's permission only with the dialog; a working or unknown one only by a subagent's permission with the
// dialog, its screen not read without one; the terminal's blocked stays, unread.
func TestAtDialog(t *testing.T) {
	t.Parallel()
	const frame = "❯ 4. [✔] Kiwi\nenter to confirm · ctrl+g to edit in Vim · esc to cancel"
	rule := func(kind, screen string) bool { return kind == "claude" && screen == frame }
	screens := []struct {
		name, text string
		err        error
	}{{"dialog", frame, nil}, {"none", "❯ ", nil}, {"read failed", frame, errors.New("herdr pane.read: gone")}}
	for _, c := range []struct {
		terminal string
		wait     Wait
		want     [3]string // the status AtDialog answers, by screens
		reads    int
	}{
		{"idle", WaitNone, [3]string{"blocked", "idle", "idle"}, 1},
		{"idle", WaitOpen, [3]string{"blocked", "blocked", "blocked"}, 0},
		{"idle", WaitSubagent, [3]string{"blocked", "idle", "idle"}, 1},
		{"done", WaitNone, [3]string{"blocked", "done", "done"}, 1},
		{"done", WaitOpen, [3]string{"blocked", "blocked", "blocked"}, 0},
		{"done", WaitSubagent, [3]string{"blocked", "done", "done"}, 1},
		{"working", WaitNone, [3]string{"working", "working", "working"}, 0},
		{"working", WaitOpen, [3]string{"working", "working", "working"}, 0},
		{"working", WaitSubagent, [3]string{"blocked", "working", "working"}, 1},
		{"unknown", WaitNone, [3]string{"unknown", "unknown", "unknown"}, 0},
		{"unknown", WaitOpen, [3]string{"unknown", "unknown", "unknown"}, 0},
		{"unknown", WaitSubagent, [3]string{"blocked", "unknown", "unknown"}, 1},
		{"blocked", WaitNone, [3]string{"blocked", "blocked", "blocked"}, 0},
		{"blocked", WaitOpen, [3]string{"blocked", "blocked", "blocked"}, 0},
		{"blocked", WaitSubagent, [3]string{"blocked", "blocked", "blocked"}, 0},
	} {
		for i, screen := range screens {
			t.Run(fmt.Sprintf("%s, wait %d, %s", c.terminal, c.wait, screen.name), func(t *testing.T) {
				reads := 0
				pane := Pane{ID: "t1", Agent: "claude", Status: c.terminal, Note: "n"}
				got := AtDialog(pane, c.wait, rule, func() (string, error) { reads++; return screen.text, screen.err })
				if got.Status != c.want[i] || reads != c.reads {
					t.Errorf("status %q, %d screen reads; want %q, %d", got.Status, reads, c.want[i], c.reads)
				}
				if got.ID != pane.ID || got.Agent != pane.Agent || got.Note != pane.Note {
					t.Errorf("pane %+v, want %+v with only its status changed", got, pane)
				}
			})
		}
	}
}

// AtDialog keeps the terminal's word, whatever wait is open, for a pane that runs no agent; and with no rule, no screen
// or another kind's dialog on it, for all but an open wait at idle.
func TestAtDialogKeepsTheTerminalsWord(t *testing.T) {
	t.Parallel()
	claude := func(kind, _ string) bool { return kind == "claude" }
	screen := func() (string, error) { return "a dialog", nil }
	for _, c := range []struct {
		name   string
		agent  string
		seen   DialogSeen
		screen func() (string, error)
		open   string // the status with WaitOpen
	}{
		{"no agent", "", func(string, string) bool { return true }, screen, "idle"},
		{"no rule", "claude", nil, screen, "blocked"},
		{"no screen", "claude", claude, nil, "blocked"},
		{"another kind's dialog", "codex", claude, screen, "blocked"},
	} {
		for wait, want := range map[Wait]string{WaitNone: "idle", WaitSubagent: "idle", WaitOpen: c.open} {
			if got := AtDialog(Pane{ID: "t1", Agent: c.agent, Status: "idle"}, wait, c.seen, c.screen); got.Status != want {
				t.Errorf("%s, wait %d: status %q, want %q", c.name, wait, got.Status, want)
			}
		}
	}
}
