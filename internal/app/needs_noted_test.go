package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/settings"
)

// A dialog note's outcome is recorded per occurrence (fact needs.noted) and a restart reads it back: a recorded
// occurrence is never noted again, a recorded shown is withdrawn once its fact ends, and an occurrence with no outcome
// is judged by the live rule after the restart (the floor, looking). One test per case; each restarts
// serve with restartedAppAt on the same log, panes and notification path.

// notedDelay is the cases' wait_delay in seconds: a lane agent's dialog note goes at the floor (5 s), any other at this
// delay; none while the owner looks.
const notedDelay = 60

// passNotes runs the needs rule and its dialog-note rule once on a, the owner looking at every pane when looking.
func passNotes(a *App, looking bool) {
	fx := withAppCfg(a, &Loop{})
	if looking {
		fx.Looking = func(context.Context, string) bool { return true }
	}
	a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule}}, fx)
}

// notedRecords is the needs.noted facts of h's log, in order.
func notedRecords(t *testing.T, h *harness) []event.NeedsNoted {
	t.Helper()
	var out []event.NeedsNoted
	for _, r := range readLog(t, h.root) {
		if r.Task == event.MsgTask && r.Step == event.StepNeedsNoted {
			var d event.NeedsNoted
			if err := json.Unmarshal(r.Data, &d); err != nil {
				t.Fatalf("needs.noted %d: %v", r.Seq, err)
			}
			out = append(out, d)
		}
	}
	return out
}

// workerDialog puts the lane worker's pane w1:p1 at a dialog in h at h's clock and runs a pass (its line, no note yet:
// the floor is 5 s); it returns the watchdog's needs-you seq and its note's key.
func workerDialog(t *testing.T, h *harness, looking bool) (int64, string) {
	t.Helper()
	h.a.opt.Settings = waitDelaySettings(notedDelay)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	h.a.mu.Lock()
	fs := h.proj().needsYou()
	h.a.mu.Unlock()
	if len(fs) != 1 || fs[0].Seq != seq || fs[0].Fact().Lane == "" || !atDialogNeeds(fs[0]) {
		t.Fatalf("precondition: needs-you facts %+v, want the lane worker's blocked fact %d", fs, seq)
	}
	passNotes(h.a, looking)
	if n := len(h.panes.fullNotes); n != 0 {
		t.Fatalf("precondition: %d notes at the dialog's start, want none before the floor", n)
	}
	return seq, fmt.Sprintf("pj/needs/T-1/%d", seq)
}

// trustDialog records a trust needs-you of agent at pane in h, its screen at the trust dialog, and runs a pass at
// h's clock (its first line; no note before the delay or the floor).
func trustDialog(t *testing.T, h *harness, agent, pane string) int64 {
	t.Helper()
	h.a.opt.Settings = waitDelaySettings(notedDelay)
	h.panes.screen = "Do you trust this folder?"
	h.fact(event.TrustTask, event.StepNeedsYou, event.FactData{Machine: Machine, Pane: pane, Agent: agent,
		Reason: agent + " waits at a 'Trust this folder?' dialog"})
	seq, _ := lastFact(t, h.root, event.TrustTask, event.StepNeedsYou)
	passNotes(h.a, false)
	if n := len(h.panes.fullNotes); n != 0 {
		t.Fatalf("precondition: %d notes at the trust dialog's start, want none", n)
	}
	return seq
}

// restartAt restarts serve on h's log at clock's time (wait_delay notedDelay), connected to h's panes now, and checks
// that the needs-you fact seq is the one fact in force.
func restartAt(t *testing.T, h *harness, clock *testClock, seq int64, withdraw func(context.Context, string) error,
	set ...func(*Options)) *App {
	t.Helper()
	a := restartedAppAt(t, h, clock, withdraw, append([]func(*Options){waitDelaySetting(notedDelay)}, set...)...)
	a.connect(context.Background(), port.Snapshot{Panes: slices.Clone(h.snap.Panes)}, false)
	a.mu.Lock()
	fs := a.p.needsYou()
	a.mu.Unlock()
	if len(fs) != 1 || fs[0].Seq != seq {
		t.Fatalf("precondition: needs-you facts %+v after the restart, want fact %d alone", fs, seq)
	}
	return a
}

// paneStatus sets pane id's status in h's snapshot and sends its status event to a.
func paneStatus(h *harness, a *App, id, status string) {
	p := h.pane(id)
	p.Status = status
	eventNow(a, port.Event{Kind: port.EventStatus, Pane: id, Status: p.Status, Agent: p.Agent, New: *p})
}

// wantNotes fails t unless exactly n notes were shown.
func wantNotes(t *testing.T, h *harness, n int, why string) {
	t.Helper()
	if got := len(h.panes.fullNotes); got != n {
		t.Fatalf("%d notes shown, want %d (%s)", got, n, why)
	}
}

// wantNoted fails t unless the log's needs.noted facts are want.
func wantNoted(t *testing.T, h *harness, want ...event.NeedsNoted) {
	t.Helper()
	if got := notedRecords(t, h); !slices.Equal(got, want) {
		t.Fatalf("needs.noted facts %+v, want %+v", got, want)
	}
}

// A worker's dialog noted at the floor (5 s), serve restarted at 20 s with the pane still blocked: no second note at
// the restart or at the settings' delay; the shown note is withdrawn when the fact ends.
func TestDialogNoteShownNotAgainAfterRestart(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	t0 := h.clock.now()
	seq, key := workerDialog(t, h, false)
	h.clock.set(t0.Add(dialogFloor))
	passNotes(h.a, false)
	wantNotes(t, h, 1, "the note at the floor")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown})
	var rec withdrawRecorder
	clock := &testClock{t: t0.Add(20 * time.Second)}
	a := restartAt(t, h, clock, seq, rec.withdraw)
	passNotes(a, false)
	clock.set(t0.Add(notedDelay * time.Second))
	passNotes(a, false)
	wantNotes(t, h, 1, "the occurrence noted before the restart, still blocked after it")
	if got := rec.got(); len(got) != 0 {
		t.Fatalf("withdrawn %v while the fact is in force, want none", got)
	}
	if !a.record(a.p, event.Record{Task: "T-1", Attempt: 1, Step: event.StepResumed, Kind: event.KindFact},
		event.FactData{Machine: Machine}) {
		t.Fatal("resumed fact refused")
	}
	passNotes(a, false)
	rec.wait(t, key)
}

// A worker's dialog the owner looks at (its note held at the floor), serve restarted at 20 s, still blocked: no note
// while the owner looks, at the settings' delay or past it; one note at the first pass they look no more, its outcome
// recorded for the occurrence.
func TestDialogNoteLookingAfterRestart(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	t0 := h.clock.now()
	seq, _ := workerDialog(t, h, true)
	h.clock.set(t0.Add(dialogFloor))
	passNotes(h.a, true)
	wantNotes(t, h, 0, "held at the floor: the owner looks")
	clock := &testClock{t: t0.Add(20 * time.Second)}
	a := restartAt(t, h, clock, seq, nil)
	passNotes(a, true)
	clock.set(t0.Add(notedDelay * time.Second))
	passNotes(a, true)
	clock.set(t0.Add(3 * notedDelay * time.Second))
	passNotes(a, true)
	wantNotes(t, h, 0, "the owner looks, at the delay and past it")
	wantNoted(t, h)
	passNotes(a, false)
	wantNotes(t, h, 1, "the first pass the owner looks no more")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown})
}

// A worker's dialog, serve restarted at 3 s before any note: one note when due (the floor, nobody looking), none
// before it and none again at the settings' delay.
func TestDialogNoteRestartBeforeAnyNote(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	t0 := h.clock.now()
	seq, _ := workerDialog(t, h, false)
	wantNoted(t, h)
	clock := &testClock{t: t0.Add(3 * time.Second)}
	a := restartAt(t, h, clock, seq, nil)
	passNotes(a, false)
	clock.set(t0.Add(dialogFloor - time.Second))
	passNotes(a, false)
	wantNotes(t, h, 0, "before the floor")
	clock.set(t0.Add(dialogFloor))
	passNotes(a, false)
	wantNotes(t, h, 1, "the floor")
	clock.set(t0.Add(notedDelay * time.Second))
	passNotes(a, false)
	wantNotes(t, h, 1, "the settings' delay, after the note")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown})
}

// A dialog note held by quiet hours is recorded suppressed; after a restart with no settings (every note shown) the
// still-blocked dialog's note is not shown.
func TestDialogNoteSuppressedNotShownAfterRestart(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.a.opt.Settings = func() (settings.Settings, []string, error) {
		now := 0 // no delay: the note is due at once
		return settings.Settings{Notifications: settings.Notifications{WaitDelay: &now,
			Quiet: &settings.Quiet{From: "11:00", To: "13:00"}}}, nil, nil
	}
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	passNotes(h.a, false)
	wantNotes(t, h, 0, "quiet hours")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedSuppressed})
	clock := &testClock{t: h.clock.now().Add(time.Minute)}
	a := restartAt(t, h, clock, seq, nil, func(o *Options) { o.Settings = nil })
	passNotes(a, false)
	clock.add(time.Hour)
	passNotes(a, false)
	wantNotes(t, h, 0, "the occurrence was suppressed before the restart")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedSuppressed})
}

// A dialog note whose delivery failed is recorded failed and not tried again: neither on a later pass nor after a
// restart whose delivery works.
func TestDialogNoteFailedNotShownAgain(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.panes.notifyFn = func() error { return errors.New("notify boom") }
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	passNotes(h.a, false)
	passNotes(h.a, false)
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedFailed})
	h.panes.notifyFn = nil
	clock := &testClock{t: h.clock.now().Add(time.Minute)}
	a := restartAt(t, h, clock, seq, nil, func(o *Options) { o.Settings = nil })
	passNotes(a, false)
	wantNotes(t, h, 0, "the failed occurrence after the restart")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedFailed})
}

// A worker's dialog noted before a restart, then, after it, its pane leaves the dialog and comes back: the new
// occurrence notifies at its own floor, recorded as occurrence 1.
func TestDialogNoteNewOccurrenceAfterRestart(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	t0 := h.clock.now()
	seq, _ := workerDialog(t, h, false)
	h.clock.set(t0.Add(dialogFloor))
	passNotes(h.a, false)
	wantNotes(t, h, 1, "the first occurrence's note")
	clock := &testClock{t: t0.Add(20 * time.Second)}
	a := restartAt(t, h, clock, seq, nil)
	passNotes(a, false)
	wantNotes(t, h, 1, "the noted occurrence, still blocked at the restart")
	clock.set(t0.Add(25 * time.Second))
	paneStatus(h, a, "w1:p1", "idle")
	passNotes(a, false)
	clock.set(t0.Add(30 * time.Second))
	paneStatus(h, a, "w1:p1", "blocked")
	passNotes(a, false)
	wantNotes(t, h, 1, "the new occurrence before its floor")
	clock.set(t0.Add(30*time.Second + dialogFloor))
	passNotes(a, false)
	wantNotes(t, h, 2, "the new occurrence at its floor")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown},
		event.NeedsNoted{Needs: seq, Occurrence: 1, Outcome: event.NotedShown})
}

// A role agent's trust dialog uses the floor: serve restarted mid-wait, one note at the floor and none at the
// settings' delay counted from the fact.
func TestRoleAgentDialogNoteRestartMidWait(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	if info, ok := withAppCfg(h.a, &Loop{}).Cfg.AgentLookup("pj-int", ""); !ok || info.Lane != "" {
		t.Fatalf("precondition: pj-int is a role agent with no lane, got %+v, %v", info, ok)
	}
	t0 := h.clock.now()
	seq := trustDialog(t, h, "pj-int", "w1:p2")
	h.clock.set(t0.Add(dialogFloor - time.Second))
	passNotes(h.a, false)
	wantNotes(t, h, 0, "a role agent before the floor")
	clock := &testClock{t: t0.Add(3 * time.Second)}
	a := restartAt(t, h, clock, seq, nil)
	passNotes(a, false)
	clock.set(t0.Add(dialogFloor))
	passNotes(a, false)
	wantNotes(t, h, 1, "the role agent's trust note at the floor")
	clock.set(t0.Add(notedDelay * time.Second))
	passNotes(a, false)
	wantNotes(t, h, 1, "the settings' delay, after the floor's note")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown})
}

// A lane agent's trust dialog noted at the floor, serve restarted with its screen still at the dialog: no second note.
func TestLaneTrustDialogNoteNotAgainAfterRestart(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	t0 := h.clock.now()
	seq := trustDialog(t, h, "pj-l-01", "w1:p1")
	h.clock.set(t0.Add(dialogFloor))
	passNotes(h.a, false)
	wantNotes(t, h, 1, "the lane agent's trust note at the floor")
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown})
	clock := &testClock{t: t0.Add(20 * time.Second)}
	a := restartAt(t, h, clock, seq, nil)
	passNotes(a, false)
	clock.set(t0.Add(notedDelay * time.Second))
	passNotes(a, false)
	wantNotes(t, h, 1, "the trust occurrence noted before the restart")
}
