package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
)

// TestBlockedRule is the blocked agent's rule table: every agent pane obor resolves that the terminal reports blocked
// gets one toast per wait, none while it stays blocked, and one more for a new wait; a lane worker of an open task is
// the watchdog's, and a pane with a trust needs-you is the needs rule's. The toast's delivery result is logged once per
// serve start.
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
		// The result is logged once, and through what: a toast that was shown is visible too.
		out := h.a.opt.Out.(*bytes.Buffer).String()
		if !strings.Contains(out, `notification "obor: pj: pj-lead waits on you": shown through herdr`) {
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
		h.now = h.now.Add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "idle" })
		pass(h)
		h.now = h.now.Add(time.Minute)
		h.status("w1:p3", func(p *port.Pane) { p.Status = "blocked" })
		assertResolved(t, h, "w1:p3")
		pass(h)
		if len(h.panes.notes) != 2 {
			t.Fatalf("toasts %q, want one for each wait", h.panes.notes)
		}
		out := h.a.opt.Out.(*bytes.Buffer).String()
		if strings.Count(out, `notification "obor: pj: pj-lead waits on you": shown`) != 1 {
			t.Errorf("serve log %q names the title's result more than once in this serve", out)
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
		out := h.a.opt.Out.(*bytes.Buffer).String()
		if !strings.Contains(out, `notification "obor: pj: pj-lead waits on you": not shown: rate_limited through herdr`) {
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
		role(h) // pj-rev's pane w1:p4, blocked
		const hint = "pj-rev waits at a 'Trust this folder?' dialog in pane w1:p4: select its trust option"
		h.a.trustNeeds(h.proj(), "pj-rev", &trustHold{pane: "w1:p4", hint: hint})
		h.a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleBlocked, when: blockedRule}},
			withAppCfg(h.a, &Loop{}))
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
		h.now = h.now.Add(time.Minute)
		h.status("w1:p4", func(p *port.Pane) { p.Status = "idle" })
		pass(h)
		pass(h)
		starts, ends = waitsOf(h)
		if len(starts) != 1 || len(ends) != 1 || ends[0].Agent != "pj-rev" || ends[0].Since != d.Since {
			t.Fatalf("starts %v ends %v, want the one wait ended by its since", starts, ends)
		}
		h.now = h.now.Add(time.Minute)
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
		h.now = h.now.Add(time.Minute)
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
		role(h)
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
