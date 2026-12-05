package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// interruptedBrief is the line core with pj-rev (kind) briefed by a fresh start, its work seen and logged, its
// transcript's last turn turn (Codex; zero: none read), then interrupted by the owner while its pane still works: the
// brief open, worked, marked interrupted with turn's id.
func interruptedBrief(t *testing.T, kind string, turn agents.Turn) *turnRig {
	t.Helper()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: kind, out: &FakeAgents{}}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	r.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: &FakeAgents{}}), nil }
	if _, err := r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1", Role: "lead"},
		To: "pj-rev"}); err != nil {
		t.Fatal(err)
	}
	r.status("working")
	r.turn = turn
	r.deliver() // the work logged
	if b := r.p.out.Brief("pj-rev"); b == nil || !b.Worked() || b.Interrupted() || r.finished() != 0 {
		t.Fatalf("precondition: an open brief worked on, not interrupted, no finished line: %+v, %d finished", b,
			r.finished())
	}
	if _, err := interruptRev(r); err != nil {
		t.Fatal(err)
	}
	if b := r.p.out.Brief("pj-rev"); b == nil || !b.Interrupted() || b.InterruptTurn() != turn.ID {
		t.Fatalf("precondition: the brief is not marked interrupted at turn %q after its agent's interrupt: %+v",
			turn.ID, b)
	}
	return r
}

// interruptRev is the owner's interrupt of pj-rev in r's project, from the shell.
func interruptRev(r *turnRig) (string, error) {
	return r.a.interruptCall(context.Background(), wire.InterruptReq{Envelope: wire.Envelope{Root: r.p.root,
		Agent: "pj-rev", CallID: "i1"}, Source: "cli"})
}

// stage is pj-rev's open brief's stage as obor status lists it ("": no open brief).
func (r *turnRig) stage() string {
	for _, b := range r.a.Status().Project.Briefs {
		if b.To == "pj-rev" {
			return b.Stage
		}
	}
	return ""
}

// interrupted: pj-rev's brief is open and marked interrupted.
func (r *turnRig) interrupted() bool {
	b := r.p.out.Brief("pj-rev")
	return b != nil && b.Interrupted()
}

// waitOver fails t unless T-1's interrupt wait ended by the facts from seq on: one fact resumed{interrupted}.
func waitOver(t *testing.T, h *harness, seq int64) {
	t.Helper()
	eq(t, h.facts(seq), []string{"T-1 resumed"}, "facts of the wait's end")
	if recs := h.records(); recs[len(recs)-1].Fact().Cause != causeInterrupted {
		t.Errorf("the resumed fact %+v, want cause %s", recs[len(recs)-1].Fact(), causeInterrupted)
	}
	if h.proj().interrupted("T-1") {
		t.Error("T-1 still interrupted after its wait's end")
	}
}

// The interrupt's turn decision (stopped.go turnDecide), one test per row of its table: evidence E about the agent's
// turn while an interrupt of turn T is in force, for a briefed role agent (its brief) and a lane worker (its wait),
// the evidence the first action after the interrupt, through its real entry: a hook's turn request (turnCall), a
// transcript's turn (roleTurns, the watchdog's check: turnStop). Codex gives T's id (its rollout's turn_id); a hook
// gives none.

// Row 1: a turn's start other than T's (a hook's start: T began before the interrupt) ends the wait: the brief follows
// the turn (fact turned) and finishes once that turn ends; the worker's wait ends (fact resumed{interrupted}).
func TestInterruptTurnStartOfAnotherTurn(t *testing.T) {
	t.Parallel()
	t.Run("brief", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "claude", agents.Turn{})
		r.status("idle")
		r.deliver()
		if reply := r.hook(false); reply != "TURN pj-rev (the interrupt of its brief ended)" {
			t.Fatalf("the owner's prompt's turn hook answered %q", reply)
		}
		r.deliver() // the pane still idle: the turn has only begun
		if r.interrupted() || r.state() != "open followed" || r.finished() != 0 {
			t.Fatalf("at the turn's start: %s (interrupted %v), %d finished; want open followed, not interrupted, 0",
				r.state(), r.interrupted(), r.finished())
		}
		r.status("working")
		r.deliver()
		if reply := r.hook(true); reply != "TURN pj-rev (its brief's turn ended)" {
			t.Errorf("the turn's end hook answered %q", reply)
		}
		r.status("idle")
		r.deliver()
		r.deliver()
		if r.finished() != 1 || r.state() != "closed" {
			t.Fatalf("after the turn: %s, %d finished; want closed, 1", r.state(), r.finished())
		}
	})
	t.Run("worker", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "claude", agents.Turn{})
		if reply := workerTurn(t, h, false); reply != "TURN pj-l-01 (the interrupt of T-1 ended)" {
			t.Errorf("the turn-start hook answered %q", reply)
		}
		waitOver(t, h, seq)
	})
}

// Row 2: T's own end (its end hook; its transcript's turn_aborted, read before and after the pane is ready) does
// nothing: no finished line, the brief open and not done; the worker still waits, nothing recorded.
func TestInterruptTurnOwnEnd(t *testing.T) {
	t.Parallel()
	t.Run("brief by hook", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "claude", agents.Turn{})
		r.status("idle")
		r.deliver()
		r.deliver()
		if r.finished() != 0 || r.state() != "open worked" {
			t.Fatalf("after the interrupt, idle: %s, %d finished; want open worked, 0", r.state(), r.finished())
		}
		if s := r.stage(); s == wire.BriefDone || s == "" {
			t.Errorf("obor status lists the interrupted brief as %q, want open and not done", s)
		}
		if reply := r.hook(true); reply != "TURN pj-rev (no stop)" {
			t.Errorf("the interrupted turn's end hook answered %q, want no stop", reply)
		}
		r.deliver()
		if !r.interrupted() || r.finished() != 0 {
			t.Errorf("after the interrupted turn's end hook: interrupted %v, %d finished; want true, 0", r.interrupted(),
				r.finished())
		}
	})
	t.Run("brief by transcript", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "codex", agents.Turn{ID: "old"})
		r.deliver() // T still running, the pane working
		r.status("idle")
		r.turn = agents.Turn{ID: "old", Ended: true} // its turn_aborted
		r.deliver()
		r.deliver()
		if !r.interrupted() || r.finished() != 0 || r.facts(event.StepTurned, "") != 0 {
			t.Fatalf("on the interrupted turn: interrupted %v, %d finished, %d turned; want true, 0, 0",
				r.interrupted(), r.finished(), r.facts(event.StepTurned, ""))
		}
	})
	t.Run("worker by hook", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "claude", agents.Turn{})
		if reply := workerTurn(t, h, true); reply != "TURN pj-l-01 (no stop)" {
			t.Errorf("the turn-end hook answered %q", reply)
		}
		if !h.proj().interrupted("T-1") || len(h.facts(seq)) != 0 {
			t.Errorf("after the interrupted turn's end hook: interrupted %v, facts %v; want true, none",
				h.proj().interrupted("T-1"), h.facts(seq))
		}
	})
	t.Run("worker by transcript", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "codex", agents.Turn{ID: "old"})
		h.status("w1:p1", func(p *port.Pane) { p.Status = "working" })
		h.tick(minute)
		h.panes.turn = agents.Turn{ID: "old", Ended: true}
		h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
		h.tick(minute)
		if !h.proj().interrupted("T-1") || len(h.facts(seq)) != 0 {
			t.Errorf("after the interrupted turn's end: interrupted %v, facts %v; want true, none",
				h.proj().interrupted("T-1"), h.facts(seq))
		}
	})
}

// Row 3 (a Codex agent interrupted, the owner's prompt, its turn completed before serve reads its start): a completed
// turn other than T ends the wait and its end is applied as for a turn followed: the brief's finished line once (a
// replay gives no second), or on an error its stop (the brief open, stopped on that turn, not interrupted);
// the worker's wait ends (fact resumed{interrupted}).
func TestInterruptTurnCompletedNextTurn(t *testing.T) {
	t.Parallel()
	interruptedIdle := func(t *testing.T) *turnRig {
		r := interruptedBrief(t, "codex", agents.Turn{ID: "old"})
		r.status("idle")
		r.turn = agents.Turn{ID: "old", Ended: true} // its turn_aborted, read with the pane idle
		r.deliver()
		if !r.interrupted() || r.finished() != 0 {
			t.Fatalf("precondition: interrupted %v, %d finished on T's abort; want true, 0", r.interrupted(),
				r.finished())
		}
		return r
	}
	t.Run("brief, finished", func(t *testing.T) {
		t.Parallel()
		r := interruptedIdle(t)
		r.turn = agents.Turn{ID: "new", Ended: true} // its task_complete, its task_started never read
		r.deliver()
		r.deliver()
		if r.finished() != 1 || r.state() != "closed" {
			t.Fatalf("after the completed next turn: %s, %d finished; want closed, 1", r.state(), r.finished())
		}
		r.replayed()
	})
	t.Run("brief, failed", func(t *testing.T) {
		t.Parallel()
		r := interruptedIdle(t)
		r.turn = agents.Turn{ID: "new", Ended: true, Error: "usage_limit_exceeded", Details: "limit",
			Reset: r.now.Add(time.Hour)}
		r.deliver()
		r.deliver()
		if r.state() != "open stopped(new)" || r.interrupted() || r.stops() != 1 || r.finished() != 0 {
			t.Fatalf("after the next turn's limit: %s (interrupted %v), %d stops, %d finished; want open stopped(new), "+
				"not interrupted, 1, 0", r.state(), r.interrupted(), r.stops(), r.finished())
		}
		r.replayed()
	})
	t.Run("worker", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "codex", agents.Turn{ID: "old"})
		h.panes.turn = agents.Turn{ID: "new", Ended: true}
		h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
		h.tick(minute)
		waitOver(t, h, seq)
	})
}

// Row 4: a turn other than T read working, no ready sample since the interrupt, ends the wait (no idle gate when the
// turn's identity differs): the brief follows it and finishes at its end; the worker's wait ends.
func TestInterruptTurnWorkingNextTurn(t *testing.T) {
	t.Parallel()
	t.Run("brief", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "codex", agents.Turn{ID: "old"})
		if b := r.p.out.Brief("pj-rev"); b.IdleSeen {
			t.Fatal("precondition: a ready sample since the interrupt")
		}
		r.turn = agents.Turn{ID: "new"} // its task_started, the pane working throughout
		r.deliver()
		if r.interrupted() || r.state() != "open followed" || r.finished() != 0 {
			t.Fatalf("at the new turn's start: %s (interrupted %v), %d finished; want open followed, not "+
				"interrupted, 0", r.state(), r.interrupted(), r.finished())
		}
		r.turn = agents.Turn{ID: "new", Ended: true}
		r.status("idle")
		r.deliver()
		r.deliver()
		if r.finished() != 1 || r.state() != "closed" {
			t.Fatalf("after the new turn: %s, %d finished; want closed, 1", r.state(), r.finished())
		}
	})
	t.Run("worker", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "codex", agents.Turn{ID: "old"})
		h.status("w1:p1", func(p *port.Pane) { p.Status = "working" })
		if h.proj().tasks["T-1"].idleSeen {
			t.Fatal("precondition: a ready sample since the interrupt")
		}
		h.panes.turn = agents.Turn{ID: "new"}
		h.tick(minute)
		waitOver(t, h, seq)
	})
}

// Row 5: with no turn identity (no turn id read at the interrupt) the rule is the identity-free one: a transcript's
// turn read before the pane was ready since the interrupt is taken for T's and decides nothing, a start read after
// ends the brief's interrupt (fact turned) and its end finishes it; a worker's working status straight after the
// interrupt is T ending, one after a ready sample ends the wait.
func TestInterruptTurnNoIdentity(t *testing.T) {
	t.Parallel()
	t.Run("brief", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "codex", agents.Turn{})
		r.turn = agents.Turn{ID: "t2"} // a start read while the pane still works: maybe T's
		r.deliver()
		r.status("idle")
		r.turn = agents.Turn{ID: "t1", Ended: true} // an end
		r.deliver()
		r.deliver()
		if !r.interrupted() || r.finished() != 0 || r.facts(event.StepTurned, "") != 0 {
			t.Fatalf("before a start read after a ready pane: interrupted %v, %d finished, %d turned; want true, 0, 0",
				r.interrupted(), r.finished(), r.facts(event.StepTurned, ""))
		}
		r.turn = agents.Turn{ID: "t2"}
		r.status("working")
		r.deliver()
		if r.interrupted() || r.state() != "open followed" {
			t.Fatalf("at a start read after a ready pane: %s (interrupted %v); want open followed, not interrupted",
				r.state(), r.interrupted())
		}
		r.turn = agents.Turn{ID: "t2", Ended: true}
		r.status("idle")
		r.deliver()
		r.deliver()
		if r.finished() != 1 || r.state() != "closed" {
			t.Fatalf("after the turn: %s, %d finished; want closed, 1", r.state(), r.finished())
		}
	})
	t.Run("worker", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "codex", agents.Turn{})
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
		waitOver(t, h, seq)
	})
}

// Row 6: a replay restores the interrupt in force with T's id (T's evidence still decides nothing, another turn's
// still ends it); an end recorded stays ended.
func TestInterruptTurnReplay(t *testing.T) {
	t.Parallel()
	t.Run("brief by hook", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "claude", agents.Turn{})
		r.status("idle")
		r.deliver()
		r.replayed() // no line, the same state
		if !r.interrupted() || r.finished() != 0 {
			t.Fatalf("after a replay: interrupted %v, %d finished; want true, 0", r.interrupted(), r.finished())
		}
		r.hook(false)
		r.replayed()
		if r.interrupted() || r.state() != "open followed" {
			t.Errorf("a replay past the next turn's start: %s (interrupted %v); want open followed, not interrupted",
				r.state(), r.interrupted())
		}
	})
	t.Run("brief by transcript", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "codex", agents.Turn{ID: "old"})
		r.status("idle")
		r.turn = agents.Turn{ID: "old", Ended: true}
		r.deliver()
		r.replayed() // T's abort read again after the replay: nothing
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Interrupted() || b.InterruptTurn() != "old" {
			t.Fatalf("after a replay: %+v; want interrupted at turn old", b)
		}
		r.turn = agents.Turn{ID: "new", Ended: true}
		r.deliver()
		r.deliver()
		if r.finished() != 1 || r.state() != "closed" {
			t.Fatalf("after the completed next turn: %s, %d finished; want closed, 1", r.state(), r.finished())
		}
		r.replayed()
	})
	t.Run("worker", func(t *testing.T) {
		t.Parallel()
		h, seq := interruptedWorker(t, "codex", agents.Turn{ID: "old"})
		p := replay(t, h)
		t.Cleanup(func() { h.proj().log.Close(); h.a.closeLog() })
		if !p.interrupted("T-1") || p.interruptTurn("T-1") != "old" {
			t.Fatalf("after a replay: interrupted %v, turn %q; want true, old", p.interrupted("T-1"),
				p.interruptTurn("T-1"))
		}
		h.panes.turn = agents.Turn{ID: "new", Ended: true}
		h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
		h.tick(minute)
		waitOver(t, h, seq)
		if replay(t, h).interrupted("T-1") {
			t.Error("a replay past the recorded end restored the interrupt")
		}
	})
}

// Row 7: a stop in force (a Codex role agent's, on its rollout's turn old) and then an interrupt: a completed turn of
// another id decides by the stop's own rule, its end the brief's finish (the stop and the interrupt end with it).
func TestInterruptTurnStopInForce(t *testing.T) {
	t.Parallel()
	r := newTurnRig(t, "codex")
	r.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: &FakeAgents{}}), nil }
	if _, err := interruptRev(r); err != nil {
		t.Fatal(err)
	}
	if b := r.p.out.Brief("pj-rev"); b == nil || b.Stop() == nil || !b.Interrupted() || b.InterruptTurn() != "old" {
		t.Fatalf("precondition: a stopped brief interrupted at turn old: %+v", b)
	}
	r.turn = agents.Turn{ID: "new", Ended: true} // its start never read
	r.deliver()
	r.deliver()
	if r.finished() != 1 || r.state() != "closed" {
		t.Fatalf("after the completed next turn: %s, %d finished; want closed, 1", r.state(), r.finished())
	}
	r.replayed()
}

// A role agent with no open brief interrupted: the fact names no brief, no brief is opened or marked, nothing else
// is recorded, and its next brief starts unmarked.
func TestInterruptRoleAgentWithoutBrief(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: "claude", out: &FakeAgents{}}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	r.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: &FakeAgents{}}), nil }
	if r.p.out.Brief("pj-rev") != nil {
		t.Fatal("precondition: pj-rev has an open brief")
	}
	before := len(readLog(t, r.p.root))
	if _, err := interruptRev(r); err != nil {
		t.Fatal(err)
	}
	r.deliver()
	recs := readLog(t, r.p.root)[before:]
	if len(recs) != 1 || recs[0].Step != event.StepInterrupted {
		t.Fatalf("records after the interrupt: %v, want the interrupt fact alone", recs)
	}
	var d event.Interrupted
	if err := json.Unmarshal(recs[0].Data, &d); err != nil || d.Agent != "pj-rev" || d.Brief != 0 {
		t.Errorf("the interrupt fact %s (%v): want pj-rev's, naming no brief", recs[0].Data, err)
	}
	if r.p.out.Brief("pj-rev") != nil {
		t.Error("the interrupt opened a brief")
	}
	if _, err := r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1", Role: "lead"},
		To: "pj-rev"}); err != nil {
		t.Fatal(err)
	}
	if b := r.p.out.Brief("pj-rev"); b == nil || b.Interrupted() {
		t.Errorf("the next brief %+v, want open and not interrupted", b)
	}
}

// interruptedQuiet is the interrupted worker of T-1 (claude) quiet on an idle pane (its status event's sample the
// baseline): nothing recorded before Idle, then one needs-you naming obor resume, and no stall. The log's seq before
// the quiet spell is returned.
func interruptedQuiet(t *testing.T) (*harness, int64) {
	t.Helper()
	h, _ := interruptedWorker(t, "claude", agents.Turn{})
	seq := h.lastSeq()
	h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
	h.tick(5 * minute)
	if facts := h.facts(seq); len(facts) != 0 {
		t.Fatalf("precondition: quiet for less than Idle recorded %v", facts)
	}
	h.tick(6 * minute)
	eq(t, h.facts(seq), []string{"T-1 needs-you{interrupted by the owner, waiting: obor resume T-1}"},
		"facts of the interrupted worker quiet past Idle")
	return h, seq
}

// An interrupted worker quiet past Idle gets one needs-you naming obor resume <T-xx>, in force; no stalled fact.
func TestInterruptedWorkerQuietNeedsYou(t *testing.T) {
	t.Parallel()
	h, _ := interruptedQuiet(t)
	if !h.proj().has("T-1", event.StepNeedsYou, reasonInterrupted("T-1")) || h.proj().has("T-1", event.StepStalled, "idle") {
		t.Errorf("in force: needs-you %v, stalled %v; want the needs-you, no stall",
			h.proj().has("T-1", event.StepNeedsYou, reasonInterrupted("T-1")), h.proj().has("T-1", event.StepStalled, "idle"))
	}
}

// Still quiet past twice Idle: no second needs-you (once per interrupt), no stall.
func TestInterruptedWorkerNeedsYouOnce(t *testing.T) {
	t.Parallel()
	h, seq := interruptedQuiet(t)
	h.tick(11 * minute)
	h.tick(11 * minute)
	eq(t, h.facts(seq), []string{"T-1 needs-you{interrupted by the owner, waiting: obor resume T-1}"},
		"facts of the interrupted worker quiet past twice Idle")
}

// The worker's next turn starts: the wait ends (fact resumed{interrupted}) and its needs-you with it.
func TestInterruptedWorkerNeedsYouEndsWithTheWait(t *testing.T) {
	t.Parallel()
	h, seq := interruptedQuiet(t)
	if reply := workerTurn(t, h, false); reply != "TURN pj-l-01 (the interrupt of T-1 ended)" {
		t.Fatalf("the turn-start hook answered %q", reply)
	}
	eq(t, h.facts(seq), []string{"T-1 needs-you{interrupted by the owner, waiting: obor resume T-1}", "T-1 resumed"},
		"facts through the next turn's start")
	if p := h.proj(); p.interrupted("T-1") || p.has("T-1", event.StepNeedsYou, reasonInterrupted("T-1")) {
		t.Errorf("after the turn's start: interrupted %v, needs-you in force %v; want neither", p.interrupted("T-1"),
			p.has("T-1", event.StepNeedsYou, reasonInterrupted("T-1")))
	}
}
