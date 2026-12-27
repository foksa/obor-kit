package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
)

// TestBlockedRule is the blocked agent's rule table: every agent pane obor resolves that the terminal reports blocked
// gets one toast per wait, none while it stays blocked, and one more for a new wait; a lane worker of an open task is
// the watchdog's, and a pane with a trust needs-you is the needs rule's. Each toast's delivery result is logged with its
// note's key.
func TestBlockedRule(t *testing.T) {
	t.Parallel()
	pass := func(h *harness) {
		h.a.rulePass(context.Background(), []rule{{name: ruleBlocked, when: blockedRule}}, withAppCfg(h.a, &Loop{}))
	}
	// lead is a pane of the project labelled with the lead's agent, blocked by the terminal.
	lead := func(h *harness) {
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
			Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
		h.connect()
		assertResolved(t, h, "w1:p3")
	}
	role := func(h *harness) {
		addRecord(t, h, event.MsgTask, event.StepBriefed, event.KindFact, event.Message{To: "pj-rev"})
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev",
			Agent: "claude", Status: "blocked"})
		h.connect()
		assertResolved(t, h, "w1:p4")
	}
	t.Run("a blocked lead: one toast", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		lead(h)
		pass(h)
		want := "obor: pj: pj-lead waits on you: permission: approve Bash"
		if len(h.panes.notes) != 1 || h.panes.notes[0] != want {
			t.Fatalf("toasts %q, want %q", h.panes.notes, want)
		}
		// The result is logged with its key, and through what: a toast that was shown is visible too.
		out := h.a.opt.Out.(*syncBuffer).String()
		if !strings.Contains(out, `notification "obor: pj: pj-lead waits on you" (`+h.panes.fullNotes[0].Key+`): shown through herdr`) {
			t.Errorf("serve log %q does not name the toast's shown result through herdr", out)
		}
	})
	t.Run("still blocked next pass: none", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		lead(h)
		pass(h)
		pass(h)
		pass(h)
		if len(h.panes.notes) != 1 {
			t.Errorf("toasts %q, want the wait's one", h.panes.notes)
		}
	})
	t.Run("idle then blocked again: a second toast", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		lead(h)
		pass(h)
		h.clock.add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "idle" })
		pass(h)
		h.clock.add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "blocked" })
		assertResolved(t, h, "w1:p3")
		pass(h)
		if len(h.panes.notes) != 2 {
			t.Fatalf("toasts %q, want one for each wait", h.panes.notes)
		}
		out := h.a.opt.Out.(*syncBuffer).String()
		// Two dialog notes with one title: two lines, each naming its key.
		for _, n := range h.panes.fullNotes {
			if line := `notification "obor: pj: pj-lead waits on you" (` + n.Key + `): shown`; strings.Count(out, line) != 1 {
				t.Errorf("serve log %q does not name %q once", out, line)
			}
		}
		if h.panes.fullNotes[0].Key == h.panes.fullNotes[1].Key {
			t.Errorf("both waits' notes under key %q, want one each", h.panes.fullNotes[0].Key)
		}
	})
	t.Run("a toast not shown: logged, not retried", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		lead(h)
		calls := 0
		h.panes.notifyFn = func() error {
			calls++
			return &port.NotShown{Reason: "rate_limited"}
		}
		pass(h)
		pass(h)
		if calls != 1 {
			t.Errorf("toast calls %d, want the wait's one (no retry)", calls)
		}
		out := h.a.opt.Out.(*syncBuffer).String()
		h.a.mu.Lock()
		key := fmt.Sprintf("pj/blocked/pj-lead/%d", h.a.obs["w1:p3"].since.UnixNano())
		h.a.mu.Unlock()
		if !strings.Contains(out, `notification "obor: pj: pj-lead waits on you" (`+key+`): not shown: rate_limited through herdr`) {
			t.Errorf("serve log %q does not name the toast's not-shown result and its reason", out)
		}
	})
	t.Run("a blocked lane agent of an open task: none", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.a.mu.Lock()
		p := h.proj()
		if p.tasks["T-1"] == nil || p.lanes[0].Agent != "pj-l-01" {
			h.a.mu.Unlock()
			t.Fatalf("precondition: task T-1 open %v on lane %q", p.tasks["T-1"] != nil, p.lanes[0].Agent)
		}
		h.a.mu.Unlock()
		h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
		assertResolved(t, h, "w1:p1")
		pass(h)
		if len(h.panes.notes) != 0 {
			t.Errorf("toasts %q, want none: the watchdog's needs-you toasts the lane's worker", h.panes.notes)
		}
	})
	t.Run("a blocked role agent: one toast with the question's first line", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.panes.screen = "Allow the command?\n$ make check\n\n1. yes  2. no"
		role(h)
		pass(h)
		want := "obor: pj: pj-rev waits on you: Allow the command?"
		if len(h.panes.notes) != 1 || h.panes.notes[0] != want {
			t.Errorf("toasts %q, want %q", h.panes.notes, want)
		}
	})
	t.Run("a blocked role agent at a question: one toast worded from the dialog's type", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.panes.screen = claudeQuestionScreen
		role(h)
		pass(h)
		want := "obor: pj: pj-rev waits on you: " + describe.AtQuestion
		if len(h.panes.notes) != 1 || h.panes.notes[0] != want {
			t.Errorf("toasts %q, want %q", h.panes.notes, want)
		}
	})
	t.Run("a role agent blocked at its trust dialog: the trust needs-you's one toast", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.panes.screen = trustDialogScreen // the trust needs-you's delayed note reads its pane at the dialog
		role(h)                            // pj-rev's pane w1:p4, blocked
		const hint = "pj-rev waits at a 'Trust this folder?' dialog in pane w1:p4: select its trust option"
		h.a.trustNeeds(h.proj(), "pj-rev", &trustHold{pane: "w1:p4", hint: hint})
		h.a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule},
			{name: ruleBlocked, when: blockedRule}}, withAppCfg(h.a, &Loop{}))
		if len(h.panes.notes) != 1 {
			t.Fatalf("toasts %q, want the trust needs-you's one alone", h.panes.notes)
		}
		if !strings.Contains(h.panes.notes[0], hint) {
			t.Errorf("toast %q, want the trust needs-you's, its reason %q", h.panes.notes[0], hint)
		}
	})
	t.Run("after a project reload while blocked: none", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		lead(h)
		pass(h)
		reloadRig(t, h)
		h.connect() // a reloaded project connects again: the same pane observation and identity table
		assertResolved(t, h, "w1:p3")
		pass(h)
		if len(h.panes.notes) != 1 {
			t.Errorf("toasts %q, want none again for the same wait", h.panes.notes)
		}
	})
}

// TestBlockedNoteWithdrawn: the blocked rule's note, once shown, is withdrawn once with its key when its wait ends
// (the pane leaves blocked); a note not shown is not withdrawn; after a restart, the open wait the log holds is
// withdrawn once when the first pass finds it over.
func TestBlockedNoteWithdrawn(t *testing.T) {
	t.Parallel()
	pass := func(a *App) {
		a.rulePass(context.Background(), []rule{{name: ruleBlocked, when: blockedRule},
			{name: ruleOwnerWaiting, when: ownerWaitingRule}}, withAppCfg(a, &Loop{}))
	}
	// lead puts the lead's pane w1:p3 at a dialog and returns its note's key (the observation's since).
	lead := func(h *harness) string {
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
			Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
		h.connect()
		assertResolved(t, h, "w1:p3")
		h.a.mu.Lock()
		defer h.a.mu.Unlock()
		return fmt.Sprintf("pj/blocked/pj-lead/%d", h.a.obs["w1:p3"].since.UnixNano())
	}
	t.Run("shown, the wait ends: one withdrawal with its key", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		var rec withdrawRecorder
		rec.install(h)
		key := lead(h)
		pass(h.a)
		if len(h.panes.fullNotes) != 1 || h.panes.fullNotes[0].Key != key {
			t.Fatalf("precondition: notes %+v, want the lead's under %q", h.panes.fullNotes, key)
		}
		pass(h.a)
		if got := rec.got(); len(got) != 0 {
			t.Fatalf("withdrawn %v while the lead still waits, want none", got)
		}
		h.clock.add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "idle" })
		pass(h.a)
		rec.wait(t, key)
		pass(h.a)
		h.clock.add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "blocked" }) // a new wait: its own note, not withdrawn yet
		assertResolved(t, h, "w1:p3")
		pass(h.a)
		if len(h.panes.fullNotes) != 2 {
			t.Fatalf("notes %+v, want a second for the new wait", h.panes.fullNotes)
		}
		if got := rec.got(); !slices.Equal(got, []string{key}) {
			t.Errorf("withdrawn %v, want the ended wait's key once", got)
		}
	})
	t.Run("not shown: none withdrawn", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		var rec withdrawRecorder
		rec.install(h)
		calls := 0
		h.panes.notifyFn = func() error {
			calls++
			return &port.NotShown{Reason: "rate_limited"}
		}
		lead(h)
		pass(h.a)
		if calls != 1 {
			t.Fatalf("precondition: %d toast calls, want the wait's one", calls)
		}
		h.clock.add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "idle" })
		pass(h.a)
		pass(h.a)
		if got := rec.got(); len(got) != 0 {
			t.Errorf("withdrawn %v for a note not shown, want none", got)
		}
	})
	// restart restarts h's serve at now with its panes, the lead's status set to status, as h.a, and runs a pass.
	restart := func(t *testing.T, h *harness, now time.Time, status string, rec *withdrawRecorder) *App {
		t.Helper()
		a := restartedApp(t, h, now, rec.withdraw)
		panes := slices.Clone(h.snap.Panes)
		for i := range panes {
			if panes[i].ID == "w1:p3" {
				panes[i].Status = status
			}
		}
		h.a = a // the next restart closes this serve's log
		a.connect(context.Background(), port.Snapshot{Panes: panes}, false)
		pass(a)
		return a
	}
	t.Run("restarted, still blocked: no withdrawal, no second note; withdrawn when answered", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		key := lead(h)
		pass(h.a)
		if len(h.panes.fullNotes) != 1 || h.panes.fullNotes[0].Key != key {
			t.Fatalf("precondition: notes %+v, want the lead's under %q", h.panes.fullNotes, key)
		}
		if got := blockedNotedRecords(t, h.root); len(got) != 1 || got[0].Outcome != event.NotedShown ||
			got[0].Pane != "w1:p3" {
			t.Fatalf("precondition: blocked.noted %+v, want the lead's note shown at w1:p3", got)
		}
		var rec withdrawRecorder
		a := restart(t, h, h.clock.now().Add(time.Minute), "blocked", &rec)
		a.mu.Lock()
		n := a.notes.blocked["pj-lead"]
		a.mu.Unlock()
		if n.since == 0 || n.key != key {
			t.Fatalf("precondition: the replayed wait %+v not matched to the new observation under %q", n, key)
		}
		for range 3 {
			pass(a)
		}
		// a second restart, the lead still at its dialog: the same wait again
		a = restart(t, h, h.clock.now().Add(2*time.Minute), "blocked", &rec)
		pass(a)
		if got := rec.got(); len(got) != 0 {
			t.Fatalf("withdrawn %v while the lead still waits across restarts, want none", got)
		}
		if len(h.panes.fullNotes) != 1 {
			t.Fatalf("notes %+v across restarts, want the wait's one", h.panes.fullNotes)
		}
		h.status("w1:p3", func(p *port.Pane) { p.Status = "idle" })
		pass(a)
		rec.wait(t, key)
		pass(a)
		if got := rec.got(); !slices.Equal(got, []string{key}) {
			t.Errorf("withdrawn %v once answered, want the wait's key once", got)
		}
		if got := blockedNotedEnds(t, h.root); len(got) != 1 || got[0].Agent != "pj-lead" {
			t.Errorf("blocked.noted.ended %+v, want the lead's one", got)
		}
	})
	t.Run("restarted, not blocked: withdrawn at the first connected pass", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		key := lead(h)
		pass(h.a)
		if len(h.panes.fullNotes) != 1 || h.panes.fullNotes[0].Key != key {
			t.Fatalf("precondition: notes %+v, want the lead's under %q", h.panes.fullNotes, key)
		}
		var rec withdrawRecorder
		a := restart(t, h, h.clock.now().Add(time.Minute), "idle", &rec)
		rec.wait(t, key)
		pass(a)
		if got := rec.got(); !slices.Equal(got, []string{key}) {
			t.Errorf("withdrawn %v, want the old wait's key once", got)
		}
		if got := blockedNotedEnds(t, h.root); len(got) != 1 || got[0].Agent != "pj-lead" {
			t.Errorf("blocked.noted.ended %+v, want the lead's one", got)
		}
		if len(h.panes.fullNotes) != 1 {
			t.Errorf("notes %+v, want none after the restart", h.panes.fullNotes)
		}
	})
	t.Run("restarted, a note not shown, still blocked: no note", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		calls := 0
		h.panes.notifyFn = func() error {
			calls++
			return &port.NotShown{Reason: "rate_limited"}
		}
		lead(h)
		pass(h.a)
		if got := blockedNotedRecords(t, h.root); calls != 1 || len(got) != 1 || got[0].Outcome != event.NotedFailed {
			t.Fatalf("precondition: %d toast calls, blocked.noted %+v, want the wait's one, failed", calls, got)
		}
		var rec withdrawRecorder
		a := restart(t, h, h.clock.now().Add(time.Minute), "blocked", &rec)
		pass(a)
		if calls != 1 {
			t.Errorf("toast calls %d after the restart, want the wait's one", calls)
		}
		if got := rec.got(); len(got) != 0 {
			t.Errorf("withdrawn %v for a note not shown, want none", got)
		}
	})
	t.Run("restarted with an open wait and no outcome recorded: its key withdrawn once", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		lead(h)
		h.a.rulePass(context.Background(), []rule{{name: ruleOwnerWaiting, when: ownerWaitingRule}}, withAppCfg(h.a, &Loop{}))
		h.a.mu.Lock()
		since := h.a.obs["w1:p3"].since.UnixNano()
		h.a.mu.Unlock()
		key := fmt.Sprintf("pj/blocked/pj-lead/%d", since)
		if len(h.panes.fullNotes) != 0 || len(blockedNotedRecords(t, h.root)) != 0 {
			t.Fatalf("precondition: notes %+v, want none and no outcome recorded", h.panes.fullNotes)
		}
		var rec withdrawRecorder
		a := restart(t, h, h.clock.now().Add(time.Minute), "blocked", &rec)
		rec.wait(t, key)
		pass(a)
		if got := rec.got(); !slices.Equal(got, []string{key}) {
			t.Errorf("withdrawn %v, want the open wait's key once", got)
		}
	})
}

// blockedNotedRecords is the blocked.noted facts of the log at root, in order.
func blockedNotedRecords(t *testing.T, root string) []event.BlockedNoted {
	t.Helper()
	return blockedNotedFacts(t, root, event.StepBlockedNoted)
}

// blockedNotedEnds is the blocked.noted.ended facts of the log at root, in order.
func blockedNotedEnds(t *testing.T, root string) []event.BlockedNoted {
	t.Helper()
	return blockedNotedFacts(t, root, event.StepBlockedNotedEnded)
}

func blockedNotedFacts(t *testing.T, root, step string) []event.BlockedNoted {
	t.Helper()
	var out []event.BlockedNoted
	for _, r := range readLog(t, root) {
		if r.Task == event.MsgTask && r.Step == step {
			var d event.BlockedNoted
			if err := json.Unmarshal(r.Data, &d); err != nil {
				t.Fatalf("%s %d: %v", step, r.Seq, err)
			}
			out = append(out, d)
		}
	}
	return out
}

// TestOwnerWaitingFacts is the owner-wait facts' table: a blocked agent the observation resolves (lead, worker,
// role) gets one agent.waiting fact per wait and one agent.waiting.ended at its end, none while it stays blocked, none twice
// for a wait a reload already recorded; obor status (and the view built on it) and the lead's lines show nothing
// new for them.
func TestOwnerWaitingFacts(t *testing.T) {
	t.Parallel()
	pass := func(h *harness) {
		h.a.rulePass(context.Background(), []rule{{name: ruleOwnerWaiting, when: ownerWaitingRule}}, withAppCfg(h.a, &Loop{}))
	}
	role := func(h *harness) {
		addRecord(t, h, event.MsgTask, event.StepBriefed, event.KindFact, event.Message{To: "pj-rev"})
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev",
			Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
		h.connect()
		assertResolved(t, h, "w1:p4")
	}
	waitsOf := func(h *harness) (starts, ends []event.Waiting) {
		for _, r := range readLog(t, h.root) {
			if r.Task != event.MsgTask || r.Kind != event.KindFact {
				continue
			}
			var d event.Waiting
			switch r.Step {
			case event.StepAgentWaiting:
				if json.Unmarshal(r.Data, &d) == nil {
					starts = append(starts, d)
				}
			case event.StepAgentWaitingEnded:
				if json.Unmarshal(r.Data, &d) == nil {
					ends = append(ends, d)
				}
			}
		}
		return starts, ends
	}
	obsSince := func(h *harness, id string) int64 {
		h.a.mu.Lock()
		defer h.a.mu.Unlock()
		return h.a.obs[id].since.UnixNano()
	}

	t.Run("a blocked role agent: one agent.waiting, ended at unblock, one more for a new wait", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		role(h)
		pass(h)
		pass(h)
		starts, ends := waitsOf(h)
		if len(starts) != 1 || len(ends) != 0 {
			t.Fatalf("starts %v ends %v, want one agent.waiting and no end", starts, ends)
		}
		d := starts[0]
		if d.Agent != "pj-rev" || d.Task != "" || d.Pane != "w1:p4" || d.Dialog != "permission" ||
			!strings.Contains(d.Note, "permission: approve Bash") {
			t.Fatalf("agent.waiting %+v, want pj-rev, no task, pane w1:p4, a permission dialog with its note", d)
		}
		if waitSinceNano(d.Since) != obsSince(h, "w1:p4") {
			t.Fatalf("agent.waiting since %q, want the observation's %d", d.Since, obsSince(h, "w1:p4"))
		}
		h.clock.add(time.Minute)
		h.status("w1:p4", func(p *port.Pane) { p.Status = "idle" })
		pass(h)
		pass(h)
		starts, ends = waitsOf(h)
		if len(starts) != 1 || len(ends) != 1 || ends[0].Agent != "pj-rev" || ends[0].Since != d.Since {
			t.Fatalf("starts %v ends %v, want the one wait ended by its since", starts, ends)
		}
		h.clock.add(time.Minute)
		h.status("w1:p4", func(p *port.Pane) { p.Status = "blocked" })
		assertResolved(t, h, "w1:p4")
		pass(h)
		starts, _ = waitsOf(h)
		if len(starts) != 2 || starts[1].Since == d.Since {
			t.Fatalf("starts %v, want a second agent.waiting at a new since", starts)
		}
	})
	t.Run("a blocked worker: agent.waiting with its task", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.a.mu.Lock()
		p := h.proj()
		if p.tasks["T-1"] == nil || p.lanes[0].Agent != "pj-l-01" {
			h.a.mu.Unlock()
			t.Fatalf("precondition: task T-1 open %v on lane %q", p.tasks["T-1"] != nil, p.lanes[0].Agent)
		}
		h.a.mu.Unlock()
		h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
		assertResolved(t, h, "w1:p1")
		pass(h)
		starts, _ := waitsOf(h)
		if len(starts) != 1 || starts[0].Agent != "pj-l-01" || starts[0].Task != "T-1" {
			t.Fatalf("starts %v, want pj-l-01's agent.waiting with task T-1", starts)
		}
	})
	t.Run("after a reload while blocked: no second agent.waiting; ended after it", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		role(h)
		pass(h)
		reloadRig(t, h)
		h.connect()
		assertResolved(t, h, "w1:p4")
		pass(h)
		starts, ends := waitsOf(h)
		if len(starts) != 1 || len(ends) != 0 {
			t.Fatalf("starts %v ends %v, want the recorded wait kept, nothing new", starts, ends)
		}
		h.clock.add(time.Minute)
		h.status("w1:p4", func(p *port.Pane) { p.Status = "idle" })
		pass(h)
		starts, ends = waitsOf(h)
		if len(starts) != 1 || len(ends) != 1 || ends[0].Since != starts[0].Since {
			t.Fatalf("starts %v ends %v, want agent.waiting.ended for the recorded wait", starts, ends)
		}
	})
	t.Run("its pane goes: agent.waiting.ended", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		role(h)
		pass(h)
		h.remove("w1:p4", port.EventClosed)
		pass(h)
		starts, ends := waitsOf(h)
		if len(starts) != 1 || len(ends) != 1 {
			t.Fatalf("starts %v ends %v, want the wait ended when its pane went", starts, ends)
		}
	})
	t.Run("status and the lead's lines show nothing new; the toast stays", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
			Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
		h.connect()
		assertResolved(t, h, "w1:p3")
		lines := 0
		for _, r := range readLog(t, h.root) {
			if r.Task == event.MsgTask && r.Step == event.StepMessage && r.Kind == event.KindFact {
				lines++
			}
		}
		both := []rule{{name: ruleBlocked, when: blockedRule}, {name: ruleOwnerWaiting, when: ownerWaitingRule}}
		h.a.rulePass(context.Background(), both, withAppCfg(h.a, &Loop{}))
		h.a.rulePass(context.Background(), both, withAppCfg(h.a, &Loop{}))
		starts, _ := waitsOf(h)
		if len(starts) != 1 {
			t.Fatalf("precondition: starts %v, want the one agent.waiting", starts)
		}
		if len(h.panes.notes) != 1 {
			t.Errorf("toasts %q, want the blocked wait's one (the desktop toast stays)", h.panes.notes)
		}
		st := h.a.Status()
		if st.Project == nil {
			t.Fatal("precondition: serve's status has no project")
		}
		for _, f := range st.Project.Facts {
			if f.Step == event.StepAgentWaiting || f.Step == event.StepAgentWaitingEnded || f.Step == event.StepNeedsYou {
				t.Errorf("status facts show %s %s, want nothing new for an owner wait", f.Step, f.Task)
			}
		}
		for _, ts := range st.Project.Tasks {
			if ts.Task == event.MsgTask {
				t.Errorf("status tasks show msg, want no task for an owner wait")
			}
		}
		after := 0
		for _, r := range readLog(t, h.root) {
			if r.Task == event.MsgTask && r.Step == event.StepMessage && r.Kind == event.KindFact {
				after++
			}
		}
		if after != lines {
			t.Errorf("lead lines %d -> %d, want none new for an owner wait", lines, after)
		}
	})
	t.Run("a blocked lead: agent.waiting with no task", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
			Agent: "claude", Status: "blocked", Note: "question: which colour?"})
		h.connect()
		assertResolved(t, h, "w1:p3")
		pass(h)
		starts, _ := waitsOf(h)
		if len(starts) != 1 || starts[0].Agent != "pj-lead" || starts[0].Task != "" || starts[0].Dialog != "question" {
			t.Fatalf("starts %v, want pj-lead's agent.waiting at a question, no task", starts)
		}
	})
}

// TestReviewScreenCacheNewWait: a wait that begins on a pane between checks gets its own screen read, not the
// previous wait's cached dialog: permission, ended, then a question on the same pane with no check between the
// waits' rule passes, carries question in its agent.waiting fact.
func TestReviewScreenCacheNewWait(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	addRecord(t, h, event.MsgTask, event.StepBriefed, event.KindFact, event.Message{To: "pj-rev"})
	h.panes.screen = "Allow the command?\n1. yes  2. no"
	h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev",
		Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
	h.connect()
	assertResolved(t, h, "w1:p4")
	pass := func() {
		h.a.rulePass(context.Background(), []rule{{name: ruleOwnerWaiting, when: ownerWaitingRule}}, withAppCfg(h.a, &Loop{}))
	}
	waitsOf := func() (starts, ends []event.Waiting) {
		for _, r := range readLog(t, h.root) {
			if r.Task != event.MsgTask || r.Kind != event.KindFact {
				continue
			}
			var d event.Waiting
			switch r.Step {
			case event.StepAgentWaiting:
				if json.Unmarshal(r.Data, &d) == nil {
					starts = append(starts, d)
				}
			case event.StepAgentWaitingEnded:
				if json.Unmarshal(r.Data, &d) == nil {
					ends = append(ends, d)
				}
			}
		}
		return starts, ends
	}
	pass()
	starts, ends := waitsOf()
	if len(starts) != 1 || len(ends) != 0 || starts[0].Dialog != "permission" {
		t.Fatalf("precondition: starts %v ends %v, want the permission wait", starts, ends)
	}
	// The pane's events, with no check between them (a rule pass on the merge loop can run before the
	// refresher's check): idle ends the wait, blocked at a question begins the next one.
	send := func(status, note, screen string) {
		h.panes.screen = screen
		p := h.pane("w1:p4")
		p.Status, p.Note = status, note
		h.a.event(context.Background(), port.Event{Kind: port.EventStatus, Pane: "w1:p4", Status: status, Agent: p.Agent, New: *p})
	}
	h.clock.add(time.Minute)
	send("idle", "", "")
	pass()
	starts, ends = waitsOf()
	if len(starts) != 1 || len(ends) != 1 || ends[0].Since != starts[0].Since {
		t.Fatalf("starts %v ends %v, want the permission wait ended", starts, ends)
	}
	h.clock.add(time.Minute)
	send("blocked", "question: which colour?", claudeQuestionScreen)
	assertResolved(t, h, "w1:p4")
	pass()
	starts, ends = waitsOf()
	if len(starts) != 2 || len(ends) != 1 {
		t.Fatalf("starts %v ends %v, want a second wait after the end", starts, ends)
	}
	if starts[1].Dialog != "question" || starts[1].Since == starts[0].Since {
		t.Fatalf("second agent.waiting %+v, want a question dialog at a new since (not the cached permission)", starts[1])
	}
}

// A dialog note delayed by wait_delay reads the screen again at its due time when the cached read is older or began
// before it: a role agent blocked with no note, the owner-wait fact reading the old screen before the delay is over
// (or a read begun before it and answered after), then a changed screen; the toast and its lead line carry the new
// screen.
func TestDelayedToastReadsScreenAtDue(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		straddle bool // the owner-wait read begins before the due time and returns after it
	}{
		{"a read before the due time", false},
		{"a read straddling the due time", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			h.a.opt.Settings = waitDelaySettings(1)
			addRecord(t, h, event.MsgTask, event.StepBriefed, event.KindFact, event.Message{To: "pj-rev"})
			h.panes.screen = "old permission prompt"
			h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev",
				Agent: "claude", Status: "blocked"})
			h.connect()
			assertResolved(t, h, "w1:p4")
			reads := func() int {
				n := 0
				for _, id := range h.panes.screens {
					if id == "w1:p4" {
						n++
					}
				}
				return n
			}
			h.clock.add(200 * time.Millisecond)
			if c.straddle {
				first := true
				h.a.opt.Screen = func(ctx context.Context, pane string, lines int) (string, error) {
					if pane == "w1:p4" && first {
						first = false
						h.clock.add(900 * time.Millisecond) // past the due time
					}
					return h.panes.Screen(ctx, pane, lines)
				}
			}
			h.a.rulePass(context.Background(), []rule{{name: ruleOwnerWaiting, when: ownerWaitingRule}},
				withAppCfg(h.a, &Loop{}))
			if reads() != 1 {
				t.Fatalf("precondition: screen reads = %d for the owner-wait fact, want 1", reads())
			}
			h.panes.screen = "new permission prompt"
			if !c.straddle {
				h.clock.add(800 * time.Millisecond) // wait_delay = 1
			}
			h.a.rulePass(context.Background(), []rule{{name: ruleBlocked, when: blockedRule}},
				withAppCfg(h.a, &Loop{}))
			if want := "obor: pj: pj-rev waits on you: new permission prompt"; len(h.panes.notes) != 1 || h.panes.notes[0] != want {
				t.Fatalf("toasts %q, want %q (screen read %d)", h.panes.notes, want, reads())
			}
			wantLine := "[obor] pj-rev waits on the owner: new permission prompt → obor read pj-rev"
			if got := waitLinesOf(t, h); len(got) != 1 || got[0] != wantLine {
				t.Errorf("wait lines %q, want %q", got, wantLine)
			}
			if reads() != 2 {
				t.Errorf("screen reads = %d, want 2 (the owner-wait read and the fresh toast read)", reads())
			}
		})
	}
}

// With no wait_delay, the rules of one check share one screen read: the owner-wait fact and the toast due at the wait's
// start read the screen once.
func TestDelayedToastNoDelaySharesOneRead(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.a.opt.Settings = waitDelaySettings(0)
	addRecord(t, h, event.MsgTask, event.StepBriefed, event.KindFact, event.Message{To: "pj-rev"})
	h.panes.screen = "permission prompt"
	h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev",
		Agent: "claude", Status: "blocked"})
	h.connect()
	assertResolved(t, h, "w1:p4")
	h.a.rulePass(context.Background(), []rule{{name: ruleOwnerWaiting, when: ownerWaitingRule},
		{name: ruleBlocked, when: blockedRule}}, withAppCfg(h.a, &Loop{}))
	reads := 0
	for _, id := range h.panes.screens {
		if id == "w1:p4" {
			reads++
		}
	}
	if reads != 1 {
		t.Errorf("screen reads = %d for the two rules of one check, want 1", reads)
	}
	if want := "obor: pj: pj-rev waits on you: permission prompt"; len(h.panes.notes) != 1 || h.panes.notes[0] != want {
		t.Errorf("toasts %q, want %q", h.panes.notes, want)
	}
}

// TestReviewWaitingWithoutIntegrator: a project with no integrator (observe-only: its merge loop does not run)
// still gets its owner-wait facts from a rule pass: agent.waiting at a blocked pane, agent.waiting.ended when it
// leaves blocked, and both again across a terminal reconnect (a fresh snapshot).
func TestReviewWaitingWithoutIntegrator(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.write(h.root+"/.obor/config.json", `{"version":2,"project":{"name":"pj","agent_prefix":"pj"},`+
		`"lanes":{"count":1},"agents":{"roles":{"lead":""}}}`)
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }
	h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
		Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
	h.connect()
	t.Cleanup(func() { h.proj().log.Close(); h.a.closeLog() })
	if p := h.proj(); p.merging {
		t.Fatal("precondition: the project merges (it has an integrator role configured)")
	}
	assertResolved(t, h, "w1:p3")
	waitsOf := func() (starts, ends []event.Waiting) {
		for _, r := range readLog(t, h.root) {
			if r.Task != event.MsgTask || r.Kind != event.KindFact {
				continue
			}
			var d event.Waiting
			switch r.Step {
			case event.StepAgentWaiting:
				if json.Unmarshal(r.Data, &d) == nil {
					starts = append(starts, d)
				}
			case event.StepAgentWaitingEnded:
				if json.Unmarshal(r.Data, &d) == nil {
					ends = append(ends, d)
				}
			}
		}
		return starts, ends
	}
	pass := func() { h.a.rulePass(context.Background(), rules, withAppCfg(h.a, &Loop{})) }
	pass()
	pass()
	starts, ends := waitsOf()
	if len(starts) != 1 || len(ends) != 0 || starts[0].Agent != "pj-lead" || starts[0].Dialog != "permission" {
		t.Fatalf("starts %v ends %v, want pj-lead's one permission agent.waiting without an integrator", starts, ends)
	}
	h.clock.add(time.Minute)
	h.status("w1:p3", func(p *port.Pane) { p.Status, p.Note = "idle", "" })
	pass()
	starts, ends = waitsOf()
	if len(starts) != 1 || len(ends) != 1 || ends[0].Agent != "pj-lead" || ends[0].Since != starts[0].Since {
		t.Fatalf("starts %v ends %v, want the wait ended by its since", starts, ends)
	}
	// A reconnect (a fresh snapshot) with the pane blocked at a question: a new wait starts.
	h.clock.add(time.Minute)
	p := h.pane("w1:p3")
	p.Status, p.Note = "blocked", "question: which colour?"
	h.panes.screen = "" // the note names the dialog; a screen text here would show on the idle lane pane too
	h.connect()
	assertResolved(t, h, "w1:p3")
	pass()
	starts, ends = waitsOf()
	if len(starts) != 2 || starts[1].Dialog != "question" || starts[1].Since == starts[0].Since {
		t.Fatalf("starts %v ends %v, want a second agent.waiting (question) after the reconnect", starts, ends)
	}
	// A reconnect with the pane idle: that wait ends too.
	h.clock.add(time.Minute)
	p.Status, p.Note = "idle", ""
	h.connect()
	pass()
	starts, ends = waitsOf()
	if len(starts) != 2 || len(ends) != 2 || ends[1].Since != starts[1].Since {
		t.Fatalf("starts %v ends %v, want the reconnected wait ended by its since", starts, ends)
	}
}

// TestBlockedReadInFlightOldObservation is the controlled cache race: a screen read for an older observation,
// still in flight when the pane moves to a newer one, returns its own (older) dialog to its caller but never
// fills the newer observation's cache entry.
func TestBlockedReadInFlightOldObservation(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var mu sync.Mutex
	calls := 0
	entered := make(chan struct{})
	release := make(chan struct{})
	h.a.opt.Screen = func(_ context.Context, _ string, _ int) (string, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			close(entered)
			<-release
			return "Allow the command?\n1. yes  2. no", nil
		}
		return claudeQuestionScreen, nil
	}
	ctx := context.Background()
	perm := port.Pane{ID: "w1:p1", Agent: "claude", Status: "blocked", Note: "permission: approve Bash"}
	question := port.Pane{ID: "w1:p1", Agent: "claude", Status: "blocked", Note: "question: which colour?"}
	since1 := h.clock.now().UnixNano()
	since2 := since1 + int64(time.Minute)
	type result struct{ dialog, question string }
	old := make(chan result, 1)
	go func() {
		d, q := h.a.blockedRead(ctx, nil, perm, since1, time.Time{})
		old <- result{d, q}
	}()
	<-entered // the older observation's read is in flight
	if d, _ := h.a.blockedRead(ctx, nil, question, since2, time.Time{}); d != "question" {
		t.Fatalf("precondition: the new observation read dialog %q, want question", d)
	}
	close(release)
	if r := <-old; r.dialog != "permission" {
		t.Fatalf("the in-flight read returned %q, want its own permission dialog", r.dialog)
	}
	// The newer entry survived the older read finishing: a hit, no third screen read.
	if d, _ := h.a.blockedRead(ctx, nil, question, since2, time.Time{}); d != "question" {
		t.Fatalf("the new observation's entry after the old read finished: dialog %q, want question", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("screen reads = %d, want 2 (one per observation, the third a cache hit)", calls)
	}
}

// blockedRead's cache holds only a good read, and only for screenReadLife: an error then a good read of the same
// observation gives the good text; a screen changed within one observation is read again once screenReadLife passed.
func TestBlockedReadCacheRules(t *testing.T) {
	t.Parallel()
	perm := port.Pane{ID: "w1:p1", Agent: "claude", Status: "blocked", Note: "permission: approve Bash"}
	since := int64(1)
	t.Run("an error is not cached", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.panes.screenErr = fmt.Errorf("pane.read: no such pane")
		if _, q := h.a.blockedRead(context.Background(), nil, perm, since, time.Time{}); q != "" {
			t.Fatalf("precondition: question on the failed read = %q, want none", q)
		}
		h.panes.screenErr = nil
		h.panes.screen = "Allow the command?\n$ make check\n\n1. yes  2. no"
		d, q := h.a.blockedRead(context.Background(), nil, perm, since, time.Time{})
		if d != "permission" || !strings.Contains(q, "$ make check") {
			t.Errorf("after a good read of the same observation: dialog %q, lines %q; want permission with $ make check", d, q)
		}
		if len(h.panes.screens) != 2 {
			t.Errorf("screen reads = %d, want 2 (the failed read, then the good one)", len(h.panes.screens))
		}
	})
	t.Run("a good read expires after screenReadLife", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.panes.screen = "Allow the command?\n$ make check\n\n1. yes  2. no"
		_, first := h.a.blockedRead(context.Background(), nil, perm, since, time.Time{})
		if !strings.Contains(first, "$ make check") {
			t.Fatalf("precondition: first read lines = %q, want $ make check", first)
		}
		h.panes.screen = "Allow the command?\n$ go test ./...\n\n1. yes  2. no"
		if _, q := h.a.blockedRead(context.Background(), nil, perm, since, time.Time{}); !strings.Contains(q, "$ make check") {
			t.Errorf("within screenReadLife lines = %q, want the cached $ make check", q)
		}
		h.clock.add(screenReadLife)
		if _, q := h.a.blockedRead(context.Background(), nil, perm, since, time.Time{}); !strings.Contains(q, "$ go test ./...") {
			t.Errorf("after screenReadLife lines = %q, want the screen's $ go test ./...", q)
		}
		if len(h.panes.screens) != 2 {
			t.Errorf("screen reads = %d, want 2 (the first read and the one after the bound)", len(h.panes.screens))
		}
	})
}

// assertResolved: pane id is a pane of pj now, and the identity table proves the agent that runs it.
func assertResolved(t *testing.T, h *harness, id string) {
	t.Helper()
	h.a.mu.Lock()
	defer h.a.mu.Unlock()
	o := h.a.obs[id]
	if o == nil || o.pane.Agent == "" {
		t.Fatalf("precondition: %s is not a pane running an agent", id)
	}
	if _, ok := h.proj().reg.WhoIs(o.pane); !ok {
		t.Fatalf("precondition: the identity table does not resolve %s", id)
	}
}
