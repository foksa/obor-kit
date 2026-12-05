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
// interrupt keys through the launcher, and the fact names it, the source and the pane; a worker's, its open task.
func TestInterruptEachTarget(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, agent, pane, kind, task string }{
		{"lead", "pj-lead", "w1:p5", "codex", ""},
		{"role agent", "pj-advisor", "w1:p6", "opencode", ""},
		{"drive agent", "pj-l-01-drive", "w1:p7", "pi", ""},
		{"worker", "pj-l-01", "w1:p1", "claude", "T-1"},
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
				facts[0].Reply != want || facts[0].Task != c.task {
				t.Errorf("the fact is %+v, want %s from cli in %s, call c1, reply %q, task %q", facts[0], c.agent, c.pane,
					want, c.task)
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
			_, err := interrupt(h, c.agent, "cli", "c1", "")
			if err == nil {
				t.Fatalf("interrupt %s: no refusal", c.agent)
			}
			if got := refusalCode(err); got != c.code {
				t.Errorf("interrupt %s: code %q (err %v), want %q", c.agent, got, err, c.code)
			}
			var r *wire.Refusal
			if !errors.As(err, &r) || r.Code != c.code {
				t.Errorf("interrupt %s: %v is not a wire.Refusal with code %q: the socket carries no code", c.agent, err,
					c.code)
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
	first, err := interrupt(h, "pj-l-01", "cli", "c1", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := interrupt(h, "pj-l-01", "cli", "c1", "")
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

// The integrator is serve's job agent, not an interrupt target: refused with code integrator before any key, the
// prose pointing at obor resume, though a pane proves it; no fact.
func TestInterruptRefusesTheIntegrator(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.write(filepath.Join(h.root, ".obor", "config.json"),
		`{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"agents":{"roles":{"integrator":""}}}`)
	h.snap.Panes = append(h.snap.Panes,
		port.Pane{ID: "w1:int", Group: "pj", Cwd: h.root, Agent: "claude", Label: "pj-int", Status: "working"})
	fa := &FakeAgents{}
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: fa}), nil }
	h.connect()
	if h.proj().integrator != "pj-int" || h.where("pj-int") != "identified w1:int label" {
		t.Fatalf("precondition: the integrator %q, whereIs(pj-int) = %q; want pj-int identified in w1:int",
			h.proj().integrator, h.where("pj-int"))
	}
	_, err := interrupt(h, "pj-int", "cli", "c1", "")
	if got := refusalCode(err); got != "integrator" {
		t.Fatalf("interrupt of the integrator: code %q (err %v), want integrator", got, err)
	}
	const want = "interrupt: pj-int is the integrator, serve's job agent (obor resume <T-xx> re-prompts a merge-loop task's job)"
	if err.Error() != want {
		t.Errorf("the refusal = %q, want %q", err, want)
	}
	if events := fa.Events(); len(events) != 0 {
		t.Errorf("the launcher got %v, want nothing", events)
	}
	if facts := interruptFacts(t, h); len(facts) != 0 {
		t.Errorf("%d interrupt facts, want none", len(facts))
	}
}

// web.control gates the web's interrupt: off refuses it with code disabled, naming the key, before any key is sent or
// fact recorded; the owner's shell (source cli) is never gated; on sends the kind's keys as usual.
func TestInterruptWebControl(t *testing.T) {
	t.Parallel()
	const off = `interrupt: obor web may not interrupt while web.control is off (set web.control: "on" in .obor/config.json)`
	t.Run("off", func(t *testing.T) {
		t.Parallel()
		h, fa := interruptHarness(t) // the fixture names no web.control: off
		_, err := interrupt(h, "pj-l-01", "web", "c1", "")
		if err == nil || refusalCode(err) != wire.Disabled || err.Error() != off {
			t.Fatalf("web interrupt while off: %v (code %q); want %q with %q", err, refusalCode(err), wire.Disabled, off)
		}
		if events := fa.Events(); len(events) != 0 {
			t.Errorf("the launcher got %v, want nothing", events)
		}
		if facts := interruptFacts(t, h); len(facts) != 0 {
			t.Errorf("%d interrupt facts, want none", len(facts))
		}
	})
	t.Run("cli while off", func(t *testing.T) {
		t.Parallel()
		h, fa := interruptHarness(t)
		if _, err := interrupt(h, "pj-l-01", "cli", "c1", ""); err != nil {
			t.Fatalf("cli interrupt while off: %v", err)
		}
		if events := fa.Events(); len(events) != 1 {
			t.Errorf("the launcher got %v, want one cli interrupt", events)
		}
	})
	t.Run("on", func(t *testing.T) {
		t.Parallel()
		h, fa := interruptHarness(t)
		h.write(filepath.Join(h.root, ".obor", "config.json"),
			`{"version":2,"project":{"name":"pj"},"web":{"control":"on"}}`)
		reply, err := interrupt(h, "pj-l-01", "web", "c1", "")
		if err != nil || reply != "INTERRUPTED pj-l-01 (pane w1:p1)" {
			t.Fatalf("web interrupt while on: %q, %v", reply, err)
		}
		if events := fa.Events(); len(events) != 1 {
			t.Errorf("the launcher got %v, want one web interrupt", events)
		}
		if facts := interruptFacts(t, h); len(facts) != 1 || facts[0].Source != wire.PromptWeb {
			t.Errorf("interrupt facts %+v, want one with source web", facts)
		}
	})
}

// interruptedWorker is the identified worker of T-1 on L-01 (newIdentHarness), its agent of kind, connected,
// interrupted by the owner through a FakeAgents: its fact carries T-1 and T-1 is interrupted. The log's last seq is
// returned.
func interruptedWorker(t *testing.T, kind string) (*harness, int64) {
	t.Helper()
	h, _ := newIdentHarness(t)
	h.pane("w1:p1").Agent = kind
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: &FakeAgents{}}), nil }
	h.connect()
	if h.proj().interrupted("T-1") {
		t.Fatal("precondition: T-1 is interrupted before any interrupt")
	}
	if _, err := interrupt(h, "pj-l-01", "cli", "c1", ""); err != nil {
		t.Fatal(err)
	}
	if facts := interruptFacts(t, h); len(facts) != 1 || facts[0].Task != "T-1" {
		t.Fatalf("precondition: the interrupt facts %+v, want one carrying T-1", facts)
	}
	if !h.proj().interrupted("T-1") {
		t.Fatal("precondition: T-1 is not interrupted after its worker's interrupt")
	}
	return h, h.lastSeq()
}

// workerTurn is the worker's turn hook as it sends it: its turn's start, or its end (ended).
func workerTurn(t *testing.T, h *harness, ended bool) string {
	t.Helper()
	reply, err := h.a.turnCall(wire.TurnReq{Envelope: wire.Envelope{Root: h.root, Agent: "pj-l-01", Role: "worker"},
		Lane: "L-01", Ended: ended})
	if err != nil {
		t.Fatalf("turn (ended %v): %v", ended, err)
	}
	return reply
}

// replay closes h's log and reloads the project from it.
func replay(t *testing.T, h *harness) *proj {
	t.Helper()
	h.proj().log.Close()
	h.a.closeLog()
	return reloadProj(t, h)
}

// The interrupt wait ends by one rule (interruptEnds), one row per event it meets while in force, the event the first
// action after the interrupt. An end the worker's turn shows is fact resumed{interrupted}; after any end of an open
// task a quiet spell past Idle twice stalls and escalates; while the wait is in force the same spell records one
// needs-you naming obor resume, no stall.
func TestInterruptWaitEnds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		kind  string // the worker's kind
		event func(t *testing.T, h *harness, seq int64)
		ends  bool
		fact  bool // the end is fact resumed{interrupted}
		then  func(t *testing.T, h *harness)
	}{
		{name: "1 turn-start hook", kind: "claude", ends: true, fact: true,
			event: func(t *testing.T, h *harness, _ int64) {
				if reply := workerTurn(t, h, false); reply != "TURN pj-l-01 (the interrupt of T-1 ended)" {
					t.Errorf("the turn-start hook answered %q", reply)
				}
			}},
		{name: "2 the interrupted turn's end hook", kind: "claude",
			event: func(t *testing.T, h *harness, _ int64) {
				if reply := workerTurn(t, h, true); reply != "TURN pj-l-01 (no stop)" {
					t.Errorf("the turn-end hook answered %q", reply)
				}
			}},
		{name: "3 working after idle, no turn hook", kind: "codex", ends: true, fact: true,
			event: func(t *testing.T, h *harness, seq int64) {
				if h.proj().turnHooked("codex") {
					t.Fatal("precondition: codex reports its turns by hook")
				}
				h.status("w1:p1", func(p *port.Pane) { p.Status = "working" }) // the interrupted turn ending
				h.tick(minute)
				if !h.proj().interrupted("T-1") || len(h.facts(seq)) != 0 {
					t.Fatalf("a working status straight after the interrupt ended it: %v", h.facts(seq))
				}
				h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
				h.tick(minute)
				h.status("w1:p1", func(p *port.Pane) { p.Status = "working" }) // a new turn
				h.tick(minute)
			}},
		{name: "4 active sample while ready", kind: "claude", ends: true, fact: true,
			event: func(t *testing.T, h *harness, _ int64) {
				h.panes.busy = true
				h.tick(minute)
				h.panes.busy = false
			}},
		{name: "5 obor resume", kind: "claude", ends: true,
			event: func(t *testing.T, h *harness, _ int64) {
				h.fact(event.MsgTask, event.StepAnswered, event.Message{To: "pj-l-01", From: "owner",
					Line: "[obor answer] go on", Call: "r1", Task: "T-1", Reply: "RESUMED T-1: reprompt (worker idle)"})
			}},
		{name: "6 drop", kind: "claude", ends: true,
			event: func(t *testing.T, h *harness, _ int64) {
				h.fact("T-1", event.StepDropped, event.FactData{Lane: "L-01"})
			}},
		{name: "7 replay", kind: "claude",
			event: func(t *testing.T, h *harness, _ int64) {
				replay(t, h)
				t.Cleanup(func() { h.proj().log.Close(); h.a.closeLog() })
			},
			then: func(t *testing.T, h *harness) { // an end recorded stays ended
				workerTurn(t, h, false)
				if replay(t, h).interrupted("T-1") {
					t.Error("a replay past the recorded end restored the interrupt")
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, seq := interruptedWorker(t, c.kind)
			c.event(t, h, seq)
			if got := h.proj().interrupted("T-1"); got == c.ends {
				t.Fatalf("T-1 interrupted %v after the event, want %v", got, !c.ends)
			}
			if c.fact {
				eq(t, h.facts(seq), []string{"T-1 resumed"}, "facts of the end")
				if recs := h.records(); recs[len(recs)-1].Fact().Cause != causeInterrupted {
					t.Errorf("the resumed fact %+v, want cause %s", recs[len(recs)-1].Fact(), causeInterrupted)
				}
			}
			if c.name == "6 drop" { // a closed task has no stall timer
				return
			}
			h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
			seq = h.lastSeq()
			h.tick(11 * minute) // the baseline
			h.tick(11 * minute)
			h.tick(11 * minute)
			want := []string{"T-1 needs-you{" + reasonInterrupted("T-1") + "}"}
			if c.ends {
				want = []string{"T-1 stalled{idle}", "T-1 needs-you{stalled}"}
			}
			eq(t, h.facts(seq), want, "facts of the quiet spell after the event")
			if c.then != nil {
				c.then(t, h)
			}
		})
	}
}
