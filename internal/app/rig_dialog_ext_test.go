package app_test

import (
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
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

// A worker its terminal reads idle is blocked while a wait its hook reported is open, its needs-you worded by the hook's
// text, and idle again at the wait's end; a working one stays working with a wait open, and is blocked once idle. A
// background question's wait does the same: a working pane with one open stays working (a skipped question's, the
// codex-skip capture included), idle turns it blocked, and working again clears it while the wait stays open.
func TestHookWaitCorrectsTheStatus(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, started())
		status := func(want string) {
			t.Helper()
			r.waitFor("pj-l-01 "+want, func() bool { return agentStatus(r, "pj-l-01") == want })
		}
		background := false
		wait := func(ev, id string) {
			t.Helper()
			c := &wire.WaitReq{Background: background, Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-l-01", Role: "worker", CallID: wire.NewCallID()},
				Event: ev, Session: "s1", ID: id, Type: agents.DialogQuestion, Text: "Which colour?"}
			if _, err := r.ask(c); err != nil {
				t.Fatalf("%s %s: %v", ev, id, err)
			}
		}
		status("idle")
		wait(wire.WaitStart, "q1")
		status("blocked")
		r.waitFor("the needs-you", func() bool { return len(blockedFacts(r)) == 1 })
		if f := blockedFacts(r)[0].Fact(); f.Dialog != agents.DialogQuestion || f.Question != "Which colour?" {
			t.Errorf("the needs-you's dialog %q, question %q; want the hook's", f.Dialog, f.Question)
		}
		wait(wire.WaitEnd, "q1")
		status("idle")

		r.statusEvent("w1:p1", "working", "claude")
		status("working")
		wait(wire.WaitStart, "q2")
		r.kickPass() // the panes read again with the wait open
		if got := agentStatus(r, "pj-l-01"); got != "working" {
			t.Errorf("working with a wait open reads %q, want working", got)
		}
		r.statusEvent("w1:p1", "idle", "claude")
		status("blocked")
		wait(wire.WaitEnd, "q2")
		status("idle")

		r.statusEvent("w1:p1", "working", "claude")
		status("working")
		background = true
		wait(wire.WaitStart, "q3")
		r.kickPass() // the panes read again with the background wait open
		if got := agentStatus(r, "pj-l-01"); got != "working" {
			t.Errorf("a working pane with a background question open reads %q, want working", got)
		}
		wait(wire.WaitEnd, "q2") // an older ask's end
		r.kickPass()
		if got := agentStatus(r, "pj-l-01"); got != "working" {
			t.Errorf("a working pane after another ask's end reads %q, want working", got)
		}
		r.statusEvent("w1:p1", "idle", "claude")
		status("blocked")
		r.statusEvent("w1:p1", "working", "claude")
		status("working") // the skip capture: no stale blocked once the pane reads working
		wait(wire.WaitEnd, "q3")
		status("working")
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
