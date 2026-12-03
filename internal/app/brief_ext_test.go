package app_test

import (
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// briefWorked is the line rig with pj-rev briefed, its line delivered and its work seen (working, no idle yet).
func briefWorked(t *testing.T) *loopRig {
	r := lineRig(t, "idle", "idle")
	r.start()
	if _, err := r.line("b1", &wire.BriefReq{To: "pj-rev", Text: "verify finding 3"}); err != nil {
		t.Fatal(err)
	}
	r.waitBriefDelivered()
	r.agentIs("w1:p6", "pj-rev", "working")
	r.waitFor("the work in the log", func() bool { return r.taskStep(event.MsgTask, "fact worked") == 1 })
	r.passes()
	if finishedLines(r) != 0 || len(r.briefs()) != 1 {
		t.Fatalf("working: %d finished lines, briefs %+v; want none, one open", finishedLines(r), r.briefs())
	}
	return r
}

func TestBriefEndsWhenItsAgentIsGone(t *testing.T) {
	t.Parallel()
	t.Run("exits at its shell", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := briefWorked(t)
			r.agentGone("w1:p6", "pj-rev", func(p *port.Pane) { p.Agent, p.Status = "", "" })
			r.waitFor("the finished line", func() bool { return finishedLines(r) == 1 })
			r.passes()
			if n, b := finishedLines(r), r.briefs(); n != 1 || len(b) != 0 {
				t.Errorf("%d finished lines, briefs %+v; want one, none open", n, b)
			}
		})
	})
	t.Run("pane closed", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := briefWorked(t)
			r.removePane("w1:p6")
			r.waitFor("the finished line", func() bool { r.push(); return finishedLines(r) == 1 })
			if b := r.briefs(); len(b) != 0 {
				t.Errorf("briefs %+v, want none open", b)
			}
		})
	})
	t.Run("not identified", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := briefWorked(t)
			// The pane still runs its agent, but nothing proves it is pj-rev (its label and name gone).
			r.setName("w1:p6", "")
			r.agentGone("w1:p6", "pj-rev", func(p *port.Pane) { p.Label = "" })
			r.passes()
			r.later(30 * time.Second)
			if n, b := finishedLines(r), r.briefs(); n != 0 || len(b) != 1 {
				t.Fatalf("30s not identified: %d finished lines, briefs %+v; want none, one open", n, b)
			}
			r.later(31 * time.Second)
			r.waitFor("the finished line", func() bool { return finishedLines(r) == 1 })
			if b := r.briefs(); len(b) != 0 {
				t.Errorf("61s not identified: briefs %+v, want none open", b)
			}
		})
	})
}

// A brief not worked on stays open when its agent stops (a brief to a stopped role agent starts it).
func TestBriefNotWorkedStaysOpenWhenItsAgentStops(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := lineRig(t, "idle", "idle")
		r.start()
		if _, err := r.line("b1", &wire.BriefReq{To: "pj-rev", Text: "verify finding 3"}); err != nil {
			t.Fatal(err)
		}
		r.waitBriefDelivered()
		r.agentGone("w1:p6", "pj-rev", func(p *port.Pane) { p.Agent, p.Status = "", "" })
		r.later(2 * time.Minute)
		if n, b := finishedLines(r), r.briefs(); n != 0 || len(b) != 1 || b[0].To != "pj-rev" {
			t.Errorf("%d finished lines, briefs %+v; want none, pj-rev's open", n, b)
		}
	})
}

// A usage-limit stop in force keeps the brief open though its agent exits.
func TestBriefUnderAStopStaysOpenWhenItsAgentIsGone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := claudeRoleStop(t, true, "rate_limit", resetIn(time.Hour))
		r.agentGone("w1:p6", "pj-rev", func(p *port.Pane) { p.Agent, p.Status = "", "" })
		r.later(2 * time.Minute)
		if n, b := finishedLines(r), r.briefs(); n != 0 || len(b) != 1 {
			t.Errorf("%d finished lines, briefs %+v; want none, one open", n, b)
		}
	})
}

// A brief to an agent serve identifies no pane of (no label, session or start proves it) is still queued, and the
// reply says so and how to start it; an identified pane's reply is the usual one. The lead's line needs no pane:
// posted to its session.
func TestLineToAnUnnamedPane(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, noCheck())
		r.addPane(port.Pane{ID: "w1:p5", Agent: "claude", Status: "idle", Cwd: r.p.Root}) // the lead's pane, unnamed
		r.addPane(port.Pane{ID: "w1:p6", Label: "pj-rev", Agent: "claude", Status: "working", Cwd: r.p.Root})
		r.start()
		reply, err := r.line("s1", &wire.SendReq{Text: "hello", From: "other"})
		if want := "SENT to pj-lead in proj (posted to its session)"; err != nil || reply != want {
			t.Errorf("send: %q, %v; want %q", reply, err, want)
		}
		reply, err = r.line("b1", &wire.BriefReq{To: "pj-sol", Text: "look at x"})
		if want := "BRIEFED pj-sol (queued: no pane runs pj-sol; `obor restart pj-sol` starts it)"; err != nil || reply != want {
			t.Errorf("brief: %q, %v; want %q", reply, err, want)
		}
		reply, err = r.line("b2", &wire.BriefReq{To: "pj-rev", Text: "verify"})
		if want := "BRIEFED pj-rev (delivered when its pane is idle; the lead hears when it finishes)"; err != nil || reply != want {
			t.Errorf("brief of a named pane: %q, %v; want %q", reply, err, want)
		}
		r.waitFor("the lead's line posted", func() bool { return r.inbox.count("pj-lead", leadText(sentLine("other", "hello"))) == 1 })
		r.passes()
		if w := r.waiting(); len(w) != 2 || w[0].To != "pj-sol" || w[1].To != "pj-rev" {
			t.Errorf("lines waiting %+v, want pj-sol's (unnamed) and pj-rev's (working) still queued", w)
		}
	})
}

// A role pane with a label but no agent name is found by its label: a brief to that agent has its line typed into the
// pane (by id: herdr has no name to address; a Codex pane, so typed), its work and idle end the brief, and the lead
// gets the finished line.
func TestBriefToALabelledPaneWithoutAName(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, noCheck())
		r.addPane(port.Pane{ID: "w1:p5", Label: "pj-lead", Agent: "claude", Status: "idle", Cwd: r.p.Root})
		r.addPane(port.Pane{ID: "w1:p6", Label: "pj-sol", Agent: "codex", Status: "idle", Cwd: r.p.Root})
		r.setName("w1:p6", "") // herdr holds no name for it: only the label proves it
		r.start()
		reply, err := r.line("b1", &wire.BriefReq{To: "pj-sol", Text: "look at x"})
		if err != nil || reply != "BRIEFED pj-sol (delivered when its pane is idle; the lead hears when it finishes)" {
			t.Fatalf("brief of the labelled pane: %q, %v; want the named pane's reply", reply, err)
		}
		r.waitFor("the brief typed into w1:p6", func() bool { return r.typedTo("w1:p6", "[obor pj-lead] look at x") == 1 })
		r.waitBriefDelivered()
		r.statusEvent("w1:p6", "working", "codex")
		r.waitFor("its work logged", func() bool { return r.taskStep(event.MsgTask, "fact worked") == 1 })
		r.clock.Add(2 * time.Minute)
		r.statusEvent("w1:p6", "idle", "codex")
		const done = "[obor] pj-sol finished (briefed 2m ago)"
		r.waitFor("the finished line posted to the lead", func() bool { return r.inbox.count("pj-lead", done) == 1 })
	})
}

// The lead's lines are never superseded: a send to the lead and another brief's finished line stay queued
// across a brief to a different role agent.
func TestBriefLeavesLeadLinesQueued(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := lineRig(t, "idle", "working")
		r.addPane(port.Pane{ID: "w1:p7", Label: "pj-sol", Agent: "claude", Status: "working", Cwd: r.p.Root})
		r.inbox.unrecord("pj-lead") // its lines wait
		r.start()
		if _, err := r.line("s1", &wire.BriefReq{To: "pj-sol"}); err != nil { // a fresh start's brief: sol works
			t.Fatal(err)
		}
		r.agentIs("w1:p7", "pj-sol", "idle")
		const done = "[obor] pj-sol finished (briefed 0s ago)"
		r.waitFor("the finished line queued for the lead", func() bool {
			for _, m := range r.waiting() {
				if m.To == "pj-lead" && m.Line == done {
					return true
				}
			}
			return false
		})
		if _, err := r.line("x1", &wire.SendReq{Text: "hello", From: "other"}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.line("b1", &wire.BriefReq{To: "pj-rev", Text: "first"}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.line("b2", &wire.BriefReq{To: "pj-rev", Text: "second"}); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, m := range r.waiting() {
			got[m.Line] = true
		}
		for _, line := range []string{done, sentLine("other", "hello"), "[obor pj-lead] second"} {
			if !got[line] {
				t.Errorf("waiting %+v lacks %q", r.waiting(), line)
			}
		}
		if got["[obor pj-lead] first"] {
			t.Errorf("the superseded brief still waits: %+v", r.waiting())
		}
		if len(got) != 3 {
			t.Errorf("waiting %d lines, want the two lead lines and the second brief", len(got))
		}
	})
}
