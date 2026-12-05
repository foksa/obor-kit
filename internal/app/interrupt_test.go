package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
)

// interruptHarness is pj with its lead, a role agent and a lane's drive agent beside the worker, all identified by
// their panes, and a FakeAgents the interrupt goes through.
func interruptHarness(t *testing.T) (*harness, *FakeAgents) {
	t.Helper()
	h := newHarness(t)
	h.withLead()
	h.snap.Panes = append(h.snap.Panes,
		port.Pane{ID: "w1:p5", Group: "pj", Cwd: h.root, Agent: "codex", Label: "pj-lead", Status: "idle"},
		port.Pane{ID: "w1:p6", Group: "pj", Cwd: h.root, Agent: "opencode", Label: "pj-advisor", Status: "idle"},
		port.Pane{ID: "w1:p7", Group: "pj", Cwd: h.lane("L-01"), Agent: "pi", Label: "pj-l-01-drive", Status: "idle"})
	fa := &FakeAgents{}
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: fa}), nil }
	h.connect()
	return h, fa
}

// interrupt is one interrupt request in h's project, from the owner (no role) unless role says otherwise.
func interrupt(h *harness, agent, source, callID, role string) (string, error) {
	return h.a.interruptCall(context.Background(), wire.InterruptReq{Envelope: wire.Envelope{Root: h.root, Agent: agent,
		Role: role, CallID: callID}, Source: source})
}

// refusalCode is err's refusal code ("" when it carries none).
func refusalCode(err error) string {
	var r interface{ Code() string }
	if errors.As(err, &r) {
		return r.Code()
	}
	return ""
}

// interruptFacts is every interrupt fact of h's log.
func interruptFacts(t *testing.T, h *harness) []event.Interrupted {
	t.Helper()
	var out []event.Interrupted
	for _, r := range readLog(t, h.root) {
		if r.Kind != event.KindFact || r.Step != event.StepInterrupted {
			continue
		}
		if r.Task != event.InterruptTask {
			t.Fatalf("the interrupt fact's task key is %q, want %q", r.Task, event.InterruptTask)
		}
		var d event.Interrupted
		if err := json.Unmarshal(r.Data, &d); err != nil {
			t.Fatalf("the interrupt fact's data: %v", err)
		}
		out = append(out, d)
	}
	return out
}

// Each target type (the lead, a role agent, a drive agent, a lane worker) is identified by its pane, gets its kind's
// interrupt keys through the launcher, and the fact names it, the source and the pane.
func TestInterruptEachTarget(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, agent, pane, kind string }{
		{"lead", "pj-lead", "w1:p5", "codex"},
		{"role agent", "pj-advisor", "w1:p6", "opencode"},
		{"drive agent", "pj-l-01-drive", "w1:p7", "pi"},
		{"worker", "pj-l-01", "w1:p1", "claude"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, fa := interruptHarness(t)
			// Precondition: the target's pane is what the identity table proves.
			if got := h.where(c.agent); got != "identified "+c.pane+" label" {
				t.Fatalf("precondition: whereIs(%s) = %q", c.agent, got)
			}
			reply, err := interrupt(h, c.agent, "cli", "c1", "")
			if err != nil {
				t.Fatalf("interrupt %s: %v", c.agent, err)
			}
			want := "INTERRUPTED " + c.agent + " (pane " + c.pane + ")"
			if reply != want {
				t.Errorf("reply = %q, want %q", reply, want)
			}
			if events := fa.Events(); len(events) != 1 || events[0] != "interrupt "+c.agent+" "+c.pane+" "+c.kind {
				t.Errorf("the launcher got %v, want one interrupt of %s in %s as %s", events, c.agent, c.pane, c.kind)
			}
			facts := interruptFacts(t, h)
			if len(facts) != 1 {
				t.Fatalf("%d interrupt facts, want 1", len(facts))
			}
			if facts[0].Agent != c.agent || facts[0].Source != "cli" || facts[0].Pane != c.pane || facts[0].Call != "c1" ||
				facts[0].Reply != want {
				t.Errorf("the fact is %+v, want %s from cli in %s, call c1, reply %q", facts[0], c.agent, c.pane, want)
			}
		})
	}
}

// A stopped agent is refused with code stopped, a name no proof holds with no_agent, two panes claiming it with
// not_identified, and a serve not connected to the terminal with not_identified too: nothing is sent and no fact is
// recorded.
func TestInterruptRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		setup func(h *harness)
		agent string
		code  string
	}{
		{"stopped agent", func(h *harness) {
			h.status("w1:p1", func(p *port.Pane) { p.Agent = "" })
		}, "pj-l-01", "stopped"},
		{"unknown agent", func(h *harness) {}, "pj-nobody", "no_agent"},
		{"two panes claim it", func(h *harness) { h.add(h.twin()) }, "pj-l-01", "not_identified"},
		{"not connected", func(h *harness) {
			h.a.mu.Lock()
			h.a.connected = false
			h.a.mu.Unlock()
		}, "pj-l-01", "not_identified"},
		{"stopped project", func(h *harness) {
			if err := os.MkdirAll(filepath.Dir(project.StoppedFile(h.root)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(project.StoppedFile(h.root), []byte("why: test\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "pj-l-01", "stopped"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, fa := interruptHarness(t)
			c.setup(h)
			_, err := interrupt(h, c.agent, "web", "c1", "")
			if err == nil {
				t.Fatalf("interrupt %s: no refusal", c.agent)
			}
			if got := refusalCode(err); got != c.code {
				t.Errorf("interrupt %s: code %q (err %v), want %q", c.agent, got, err, c.code)
			}
			if events := fa.Events(); len(events) != 0 {
				t.Errorf("the launcher got %v, want nothing", events)
			}
			if facts := interruptFacts(t, h); len(facts) != 0 {
				t.Errorf("%d interrupt facts, want none", len(facts))
			}
		})
	}
}

// A repeated call id answers the stored reply and sends no second interrupt: the fact is the call's receipt.
func TestInterruptCallIDIsTheReceipt(t *testing.T) {
	t.Parallel()
	h, fa := interruptHarness(t)
	first, err := interrupt(h, "pj-l-01", "web", "c1", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := interrupt(h, "pj-l-01", "web", "c1", "")
	if err != nil {
		t.Fatalf("the repeated call id: %v", err)
	}
	if second != first {
		t.Errorf("the repeated call id answered %q, want the stored %q", second, first)
	}
	if events := fa.Events(); len(events) != 1 {
		t.Errorf("the launcher got %v, want one interrupt", events)
	}
	if facts := interruptFacts(t, h); len(facts) != 1 {
		t.Errorf("%d interrupt facts, want 1", len(facts))
	}
}

// An interrupt is the owner's or the lead's: another role is refused before any key, and a source is required.
func TestInterruptRefusesAnAgentAndNeedsItsSource(t *testing.T) {
	t.Parallel()
	h, fa := interruptHarness(t)
	if _, err := interrupt(h, "pj-l-01", "cli", "c1", "worker"); err == nil {
		t.Error("a worker's interrupt was accepted")
	}
	if _, err := interrupt(h, "pj-l-01", "", "c2", ""); err == nil {
		t.Error("an interrupt without a source was accepted")
	}
	if events := fa.Events(); len(events) != 0 {
		t.Errorf("the launcher got %v, want nothing", events)
	}
}
