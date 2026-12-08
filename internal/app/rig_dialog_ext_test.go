package app_test

import (
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
)

// A worker at agy's file-access dialog (a read outside the workspace: the frame tests/conformance KIND=access captured,
// kinds/agy's dialog rule reads it as a permission) reads blocked in serve's watchdog even though herdr reports the
// pane idle: the app corrects the terminal's word by the screen (port.AtDialog), and the watchdog's needs-you{blocked}
// carries the dialog's type and its lines.
func TestWorkerAtAgyFileAccessDialogIsBlocked(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, started())
		r.waitFor("pj-l-01 idle", func() bool { return agentStatus(r, "pj-l-01") == "idle" })
		if n := len(blockedFacts(r)); n != 0 {
			t.Fatalf("precondition: %d needs-you blocked facts before the dialog: %q", n, r.steps())
		}
		r.setPane("w1:p1", func(p *port.Pane) { p.Agent = "agy" })
		r.setScreen("w1:p1", dialogSample(t, "agy-herdr-access-read.txt"))
		r.push()
		r.waitFor("the file-access dialog's needs-you", func() bool { return len(blockedFacts(r)) == 1 })
		f := blockedFacts(r)[0]
		if f.Fact().Dialog != agents.DialogPermission {
			t.Errorf("the needs-you's dialog %q, want %q", f.Fact().Dialog, agents.DialogPermission)
		}
		if q := f.Fact().Question; !strings.Contains(q, "Allow access to this file?") || !strings.Contains(q, "Reason: outside workspace") {
			t.Errorf("the needs-you's question:\n%s\nwant agy's file-access lines", q)
		}
		if got := agentStatus(r, "pj-l-01"); got != "blocked" {
			t.Errorf("pj-l-01's status %q, want blocked", got)
		}
	})
}

// blockedFacts is r's needs-you{blocked} facts for T-1.
func blockedFacts(r *loopRig) []event.Record {
	var out []event.Record
	for _, f := range r.app.Status().Project.Facts {
		if f.Task == "T-1" && f.Step == event.StepNeedsYou && f.Fact().Reason == "blocked" {
			out = append(out, f)
		}
	}
	return out
}

// agentStatus is agent's status in r's status.
func agentStatus(r *loopRig, agent string) string {
	for _, a := range r.app.Status().Project.Agents {
		if a.Name == agent {
			return a.Status
		}
	}
	return ""
}
