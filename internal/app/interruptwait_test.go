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

// interruptedBrief is the line core with pj-rev (kind) briefed by a fresh start, its work seen and logged, then
// interrupted by the owner while its pane still works: the brief open, worked, marked interrupted.
func interruptedBrief(t *testing.T, kind string) *turnRig {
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
	r.deliver() // the work logged
	if b := r.p.out.Brief("pj-rev"); b == nil || !b.Worked() || b.Interrupted() || r.finished() != 0 {
		t.Fatalf("precondition: an open brief worked on, not interrupted, no finished line: %+v, %d finished", b,
			r.finished())
	}
	if _, err := interruptRev(r); err != nil {
		t.Fatal(err)
	}
	if b := r.p.out.Brief("pj-rev"); b == nil || !b.Interrupted() {
		t.Fatalf("precondition: the brief is not marked interrupted after its agent's interrupt: %+v", b)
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

// 1: a briefed role agent interrupted, its pane ready, does not "finish": no line to the lead, the brief open and not
// done in obor status; the interrupted turn's own end hook finishes nothing either.
func TestInterruptedBriefIsNoFinish(t *testing.T) {
	t.Parallel()
	r := interruptedBrief(t, "claude")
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
	if b := r.p.out.Brief("pj-rev"); r.finished() != 0 || b == nil || !b.Interrupted() {
		t.Errorf("after the interrupted turn's end hook: %+v, %d finished; want open, interrupted, 0", b, r.finished())
	}
}

// 2: then the owner's prompt starts a turn: the interrupt ends (fact turned), no finish while it has only begun, and the
// usual rule finishes the brief once that turn worked and the pane is ready: one "finished" line. A Claude role agent
// by its turn hooks; a Codex one by its rollout's turns, the interrupted turn's (read before the pane was ready since
// the interrupt, or its abort) deciding nothing.
func TestInterruptedBriefFinishesAfterTheNextTurn(t *testing.T) {
	t.Parallel()
	t.Run("claude", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "claude")
		r.status("idle")
		r.deliver()
		if reply := r.hook(false); reply != "TURN pj-rev (the interrupt of its brief ended)" {
			t.Fatalf("the owner's prompt's turn hook answered %q", reply)
		}
		r.deliver() // the pane still idle: the turn has only begun
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Interrupted() || r.state() != "open followed" || r.finished() != 0 {
			t.Fatalf("at the turn's start: %s (interrupted %v), %d finished; want open followed, not interrupted, 0",
				r.state(), b != nil && b.Interrupted(), r.finished())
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
	t.Run("codex", func(t *testing.T) {
		t.Parallel()
		r := interruptedBrief(t, "codex")
		r.turn = agents.Turn{ID: "old"} // the interrupted turn, its pane still working
		r.deliver()
		r.status("idle")
		r.turn = agents.Turn{ID: "old", Ended: true} // its turn_aborted
		r.deliver()
		r.deliver()
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Interrupted() || r.finished() != 0 ||
			r.facts(event.StepTurned, "") != 0 {
			t.Fatalf("on the interrupted turn: %+v, %d finished, %d turned; want interrupted, 0, 0", b, r.finished(),
				r.facts(event.StepTurned, ""))
		}
		r.turn = agents.Turn{ID: "new"} // the owner's prompt's task_started
		r.status("working")
		r.deliver()
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Interrupted() || !b.Followed() || r.finished() != 0 {
			t.Fatalf("at the new turn's start: %+v, %d finished; want followed, not interrupted, 0", b, r.finished())
		}
		r.turn = agents.Turn{ID: "new", Ended: true}
		r.status("idle")
		r.deliver()
		r.deliver()
		if r.finished() != 1 || r.state() != "closed" {
			t.Fatalf("after the new turn: %s, %d finished; want closed, 1", r.state(), r.finished())
		}
	})
}

// 3: a replay of the log with the mark in force restores it: still no finished line on the idle pane; a replay past the
// next turn's start leaves it ended.
func TestInterruptedBriefReplay(t *testing.T) {
	t.Parallel()
	r := interruptedBrief(t, "claude")
	r.status("idle")
	r.deliver()
	r.replayed() // no line, the same state
	if b := r.p.out.Brief("pj-rev"); b == nil || !b.Interrupted() || r.finished() != 0 {
		t.Fatalf("after a replay: %+v, %d finished; want interrupted, 0", b, r.finished())
	}
	r.hook(false)
	r.replayed()
	if b := r.p.out.Brief("pj-rev"); b == nil || b.Interrupted() || !b.Followed() {
		t.Errorf("a replay past the next turn's start: %+v, want followed, not interrupted", b)
	}
}

// 4: a role agent with no open brief interrupted: the fact names no brief, no brief is opened or marked, nothing else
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
	h, _ := interruptedWorker(t, "claude")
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

// 5: an interrupted worker quiet past Idle gets one needs-you naming obor resume <T-xx>, in force; no stalled fact.
func TestInterruptedWorkerQuietNeedsYou(t *testing.T) {
	t.Parallel()
	h, _ := interruptedQuiet(t)
	if !h.proj().has("T-1", event.StepNeedsYou, reasonInterrupted("T-1")) || h.proj().has("T-1", event.StepStalled, "idle") {
		t.Errorf("in force: needs-you %v, stalled %v; want the needs-you, no stall",
			h.proj().has("T-1", event.StepNeedsYou, reasonInterrupted("T-1")), h.proj().has("T-1", event.StepStalled, "idle"))
	}
}

// 6: still quiet past twice Idle: no second needs-you (once per interrupt), no stall.
func TestInterruptedWorkerNeedsYouOnce(t *testing.T) {
	t.Parallel()
	h, seq := interruptedQuiet(t)
	h.tick(11 * minute)
	h.tick(11 * minute)
	eq(t, h.facts(seq), []string{"T-1 needs-you{interrupted by the owner, waiting: obor resume T-1}"},
		"facts of the interrupted worker quiet past twice Idle")
}

// 7: the worker's next turn starts: the wait ends (fact resumed{interrupted}) and its needs-you with it.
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
