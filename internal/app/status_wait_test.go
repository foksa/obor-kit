package app

import (
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/wire"
)

// statusAgent is agent's row of serve's status answer (nil: not listed).
func statusAgent(a *App, agent string) *wire.AgentStatus {
	ps := a.Status().Project
	if ps == nil {
		return nil
	}
	for i := range ps.Agents {
		if ps.Agents[i].Name == agent {
			return &ps.Agents[i]
		}
	}
	return nil
}

// Serve ships on an agent's status row why it waits on the owner and since when, for the three states its fold holds —
// an interrupted lane worker's task, a role agent's interrupted brief, the lead's owner-wait while its pane is not
// working — and drops it when the wait ends, or, for the lead, while its pane works.
func TestStatusCarriesTheWaitOnTheOwner(t *testing.T) {
	t.Parallel()
	t.Run("interrupted worker", func(t *testing.T) {
		h, _ := interruptedWorker(t, "claude", agents.Turn{})
		as := statusAgent(h.a, "pj-l-01")
		if as == nil || as.Waits == nil {
			t.Fatalf("pj-l-01's row %+v, want a wait on the owner", as)
		}
		if as.Waits.Why != waitTaskInterrupted || as.Waits.Since != h.clock.now().Unix() {
			t.Errorf("the worker's wait %+v, want %q since %d", as.Waits, waitTaskInterrupted, h.clock.now().Unix())
		}
		workerTurn(t, h, false) // its next turn began: the wait ends
		if as := statusAgent(h.a, "pj-l-01"); as != nil && as.Waits != nil {
			t.Errorf("after its next turn began: %+v, want no wait", as.Waits)
		}
	})
	t.Run("interrupted brief", func(t *testing.T) {
		r := interruptedBrief(t, "claude", agents.Turn{})
		as := statusAgent(r.a, "pj-rev")
		if as == nil || as.Waits == nil {
			t.Fatalf("pj-rev's row %+v, want a wait on the owner", as)
		}
		if as.Waits.Why != waitBriefInterrupted || as.Waits.Since != r.now.Unix() {
			t.Errorf("the brief's wait %+v, want %q since %d", as.Waits, waitBriefInterrupted, r.now.Unix())
		}
		r.hook(false) // its next turn began: the wait ends
		if as := statusAgent(r.a, "pj-rev"); as != nil && as.Waits != nil {
			t.Errorf("after its next turn began: %+v, want no wait", as.Waits)
		}
	})
	t.Run("lead owner-wait", func(t *testing.T) {
		now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
		a, p := lineApp(t, lineRoot(t), &now)
		if !a.record(p, event.Record{Task: event.IdleTask, Step: event.StepIdleAck, Kind: event.KindFact},
			idleAck{Owner: true, Why: "the API key", By: p.out.Lead()}) {
			t.Fatal("the log refused the owner-wait")
		}
		as := statusAgent(a, p.out.Lead())
		if as == nil || as.Waits == nil {
			t.Fatalf("the lead's row %+v, want a wait on the owner", as)
		}
		if as.Status != "idle" {
			t.Fatalf("precondition: the lead's pane is %q, want idle", as.Status)
		}
		if as.Waits.Why != "the API key" || as.Waits.Since != now.Unix() {
			t.Errorf("the lead's wait %+v, want the owner-wait since %d", as.Waits, now.Unix())
		}
		lineStatus(a, "w:lead", "working", now) // the lead goes on working in its own turn
		as = statusAgent(a, p.out.Lead())
		if as == nil {
			t.Fatal("the lead's row, want a row while its pane works")
		}
		if as.Status != "working" {
			t.Fatalf("precondition: the lead's pane is %q, want working", as.Status)
		}
		if as.Waits != nil {
			t.Errorf("while its pane works: %+v, want no wait on the lead's row", as.Waits)
		}
		if got := a.Status().Project.OwnerWait; got == nil || got.Why != "the API key" || got.Since != now.Unix() {
			t.Errorf("the owner-wait in force %+v, want the API key since %d while the lead works", got, now.Unix())
		}
		lineStatus(a, "w:lead", "idle", now)
		as = statusAgent(a, p.out.Lead())
		if as == nil || as.Waits == nil {
			t.Fatalf("once its pane stops working: the lead's row %+v, want the wait again", as)
		}
		if as.Status != "idle" {
			t.Fatalf("precondition: the lead's pane is %q, want idle", as.Status)
		}
		if as.Waits.Why != "the API key" || as.Waits.Since != now.Unix() {
			t.Errorf("the lead's wait %+v, want the owner-wait since %d once it stops working", as.Waits, now.Unix())
		}
		if !a.record(p, event.Record{Task: event.IdleTask, Step: event.StepIdleAck, Kind: event.KindFact},
			idleAck{Why: "nothing next", By: p.out.Lead()}) {
			t.Fatal("the log refused the acknowledgement")
		}
		if as := statusAgent(a, p.out.Lead()); as != nil && as.Waits != nil {
			t.Errorf("after the owner-wait ended: %+v, want no wait", as.Waits)
		}
	})
}
