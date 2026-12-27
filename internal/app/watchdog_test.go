package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
)

func factRec(task, step, reason string) event.Record {
	data, _ := json.Marshal(event.FactData{Lane: "L-01", Pane: "w1:p1", Reason: reason})
	return event.Record{Task: task, Step: step, Kind: event.KindFact, Data: data}
}

// unknownAt5ThenQuiet: Busy fails at 5 min, answers quiet at 10.
func unknownAt5ThenQuiet(h *harness) {
	h.panes.busyErr = errors.New("process_info unavailable")
	h.tick(5 * minute)
	h.panes.busyErr = nil
	h.tick(5 * minute)
}

// workingAt5IdleAt6: connected; T-1's agent works at 5 min and is idle again at 6.
func workingAt5IdleAt6(h *harness) {
	h.connect()
	h.clock.add(5 * minute)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "working" })
	h.clock.add(minute)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
}

// freshWriteBetweenUnknowns: Busy fails at +1 min, the transcript is written at +1.5, Busy still fails at +2.
func freshWriteBetweenUnknowns(h *harness) {
	h.panes.busyErr = errors.New("process_info unavailable")
	h.tick(minute)
	h.panes.last = h.clock.now().Add(30 * time.Second)
	h.tick(minute)
}

// agentChangedAt5AfterAWriteAt4: connected with an hour-old transcript; written at 4 min, unsampled; at 5 the pane's
// agent changes (a reset event, its check samples at once).
func agentChangedAt5AfterAWriteAt4(h *harness) {
	h.panes.last = h.clock.now().Add(-time.Hour)
	h.connect()
	h.clock.add(5 * minute)
	h.panes.last = h.clock.now().Add(-minute)
	h.status("w1:p1", func(p *port.Pane) { p.Agent = "codex" })
}

// stalled: connected, T-1 stalled{idle} 11 min in.
func stalled(h *harness) { h.connect(); h.tick(11 * time.Minute) }

// escalated: T-1 stalled, then needs-you{stalled} 10 min after.
func escalated(h *harness) { stalled(h); h.tick(10 * time.Minute) }

var rows = []row{
	// Rows 10–15 of docs/state-model.md: the baseline.
	{name: "row 10: idle 9 min: nothing yet", event: tick(9 * minute)},
	{name: "row 10, #5: idle 10 min, no child, no transcript known: quiet (Busy is evidence) → stalled",
		event: tick(11 * minute), facts: []string{"T-1 stalled{idle}"},
		check: func(t *testing.T, h *harness) {
			if f := h.records()[0].Fact(); f != (event.FactData{Lane: "L-01", Machine: "local", Group: "pj",
				Pane: "w1:p1", Agent: "pj-l-01", Reason: "idle"}) {
				t.Errorf("stalled data = %+v", f)
			}
		}},
	{name: "row 14: stalled, quiet 10 min more → needs-you{stalled}, notified", setup: stalled,
		event: tick(10 * minute), facts: []string{"T-1 needs-you{stalled}"}},
	{name: "row 14: needs-you{stalled} is notified once", setup: escalated, event: tick(30 * minute)},
	{name: "row 11: blocked, the first decision that sees it → needs-you{blocked} at once, with the pane's question",
		setup: func(h *harness) {
			h.pane("w1:p1").Status = "blocked"
			h.panes.screen = "Do you want to proceed?\n❯ 1. Yes\n  2. No"
		},
		event: connect, facts: []string{"T-1 needs-you{blocked}"},
		then: tick(20 * minute), later: []string{"T-1 needs-you{blocked}"},
		check: func(t *testing.T, h *harness) {
			f := h.records()[0].Fact()
			if f.Question != "Do you want to proceed?\n❯ 1. Yes\n2. No" {
				t.Errorf("the blocked needs-you's question = %q", f.Question)
			}
			if len(h.panes.screens) != 1 { // read once, for the fact it recorded
				t.Errorf("screen reads = %v, want one", h.panes.screens)
			}
		}},
	{name: "row 11: blocked at a question dialog → needs-you{blocked} with its dialog type and no screen lines",
		setup: func(h *harness) {
			h.pane("w1:p1").Status = "blocked"
			h.pane("w1:p1").Note = "question: answer: Which colour do you prefer?"
			h.panes.screen = "Which colour do you prefer?\n❯ 1. Red\n  2. Green"
		},
		event: connect, facts: []string{"T-1 needs-you{blocked}"},
		check: func(t *testing.T, h *harness) {
			if f := h.records()[0].Fact(); f.Dialog != agents.DialogQuestion || f.Question != "" {
				t.Errorf("the blocked needs-you's dialog %q, question %q; want question and none", f.Dialog, f.Question)
			}
		}},
	{name: "row 11: a Screen error records needs-you{blocked} without its question",
		setup: func(h *harness) {
			h.pane("w1:p1").Status = "blocked"
			h.panes.screenErr = errors.New("pane.read: no such pane")
		},
		event: connect, facts: []string{"T-1 needs-you{blocked}"},
		check: func(t *testing.T, h *harness) {
			if q := h.records()[0].Fact().Question; q != "" {
				t.Errorf("the blocked needs-you's question = %q, want none", q)
			}
		}},
	{name: "row 12: working event ends a stall → resumed", setup: stalled,
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Status = "working" }) },
		facts: []string{"T-1 resumed"}},
	{name: "row 15: pane closed with the task open → needs-you{pane exited}, notified", setup: connect,
		event: func(h *harness) { h.remove("w1:p1", port.EventClosed) }, facts: []string{"T-1 needs-you{pane exited}"}},
	{name: "row 15: pane exited (shell gone) → needs-you{pane exited}", setup: connect,
		event: func(h *harness) { h.remove("w1:p1", port.EventExited) }, facts: []string{"T-1 needs-you{pane exited}"}},
	{name: "a pane of another group in the lane's worktree is not watched",
		setup: func(h *harness) { h.pane("w1:p1").Group = "other"; h.connect() }, event: tick(30 * minute),
		check: func(t *testing.T, h *harness) {
			if len(h.panes.asked) != 0 {
				t.Errorf("Busy asked of %v", h.panes.asked)
			}
		}},

	// Events apply after the snapshot they follow; a new snapshot replaces what came before.
	{name: "#2 a status event after the snapshot wins: blocked replaces the snapshot's idle", setup: connect,
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" }) },
		facts: []string{"T-1 needs-you{blocked}"},
		then:  tick(11 * minute), later: []string{"T-1 needs-you{blocked}"}},
	{name: "#2 reconnect (lost connection, events_lost): the new snapshot replaces the old stream's blocked",
		setup: func(h *harness) {
			h.connect()
			h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
			h.tick(9 * minute)
			h.pane("w1:p1").Status = "idle"
		},
		event: connect, then: tick(2 * minute)},
	{name: "#2 a created event for a known pane replaces it: the agent it found is watched",
		setup: func(h *harness) { p := h.pane("w1:p1"); p.Agent, p.Status = "", ""; h.connect() },
		event: func(h *harness) {
			p := h.pane("w1:p1")
			p.Agent, p.Label, p.Status = "claude", "pj-l-01", "idle"
			eventNow(h.a, port.Event{Kind: port.EventCreated, Pane: p.ID, New: *p})
		},
		then: tick(11 * minute), later: []string{"T-1 stalled{idle}"}},

	// Metadata refresh.
	{name: "#4 a status event's metadata replaces the pane's: its new cwd puts it in L-01, its new name in the fact",
		setup: func(h *harness) { h.pane("w1:p1").Cwd = filepath.Join(h.wt, "elsewhere"); h.connect() },
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Cwd, p.Label = h.lane("L-01"), "pj-new" }) },
		then:  tick(11 * minute), later: []string{"T-1 stalled{idle}"},
		check: func(t *testing.T, h *harness) {
			if f := h.records()[0].Fact(); f.Agent != "pj-new" {
				t.Errorf("stalled names agent %q, want pj-new", f.Agent)
			}
		}},
	{name: "#4 a group opened after the connect: the refresh snapshot registers its panes",
		setup: func(h *harness) {
			h.pane("w1:p1").Group = "" // its workspace not listed yet: no group
			h.connect()
			h.tick(11 * minute)
			h.pane("w1:p1").Group = "pj"
		},
		event: connect, then: tick(11 * minute), later: []string{"T-1 stalled{idle}"}},
	{name: "#4 a moved pane (new id in the refresh snapshot): the new id is watched, the old one is no alarm",
		setup: func(h *harness) {
			h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w2:p9", Group: "other", Cwd: "/x"})
			h.connect()
			h.pane("w1:p1").ID = "w1:p5"
		},
		event: connect, then: tick(11 * minute), later: []string{"T-1 stalled{idle}"},
		check: func(t *testing.T, h *harness) {
			if f := h.records()[0].Fact(); f.Pane != "w1:p5" {
				t.Errorf("stalled names pane %q, want w1:p5", f.Pane)
			}
		}},

	// A failed Busy is unknown, never idle.
	{name: "#5 Busy fails: no stalled, however long",
		setup: func(h *harness) { h.panes.busyErr = errors.New("process_info unavailable"); h.connect() },
		event: tick(11 * minute), then: tick(30 * minute)},
	{name: "#5 Busy fails while stalled: no needs-you",
		setup: func(h *harness) { stalled(h); h.panes.busyErr = errors.New("process_info unavailable") },
		event: tick(11 * minute), then: tick(30 * minute)},
	{name: "#5 Busy fails but the transcript was written after the stall: activity → resumed",
		setup: func(h *harness) {
			stalled(h)
			h.panes.busyErr = errors.New("process_info unavailable")
			h.panes.last = h.clock.now().Add(2 * minute)
		},
		event: tick(3 * minute), facts: []string{"T-1 resumed"}},

	// The timer rule: a timer counts only the time between two consecutive known-quiet
	// observations; an unknown one stops it, and the next known-quiet one starts a fresh period at its own time.
	{name: "#10 unknown before quiet: an hour of failed Busy, then the first quiet check stalls nothing",
		setup: func(h *harness) {
			h.panes.busyErr = errors.New("process_info unavailable")
			h.connect()
			h.tick(60 * minute)
			h.panes.busyErr = nil
		},
		event: tick(0), then: tick(9 * minute)},
	{name: "#10 unknown before quiet: stalled Idle after the first quiet check",
		setup: func(h *harness) {
			h.panes.busyErr = errors.New("process_info unavailable")
			h.connect()
			h.tick(60 * minute)
			h.panes.busyErr = nil
		},
		event: tick(0), then: steps(tick(9*minute), tick(minute)), later: []string{"T-1 stalled{idle}"}},
	{name: "#10 unknown between quiet samples of a stall: no needs-you Idle after the stall",
		setup: func(h *harness) {
			stalled(h) // quiet at 11 min
			h.tick(5 * minute)
			h.panes.busyErr = errors.New("process_info unavailable")
			h.tick(3 * minute) // unknown at 19
			h.panes.busyErr = nil
		},
		event: tick(minute), then: tick(minute)}, // quiet at 20 (fresh period), 21: Idle after the stall, 1 min quiet
	{name: "#10 unknown between quiet samples of a stall: needs-you Idle after the quiet that followed it",
		setup: func(h *harness) {
			stalled(h)
			h.tick(5 * minute)
			h.panes.busyErr = errors.New("process_info unavailable")
			h.tick(3 * minute)
			h.panes.busyErr = nil
		},
		event: tick(minute), then: steps(tick(9*minute), tick(minute)), later: []string{"T-1 needs-you{stalled}"}},
	{name: "#10 unknown during escalation: stalled, an hour of failed Busy, then the first quiet check: no needs-you",
		setup: func(h *harness) {
			stalled(h)
			h.panes.busyErr = errors.New("process_info unavailable")
			h.tick(60 * minute)
			h.panes.busyErr = nil
		},
		event: tick(0), then: tick(9 * minute)},
	{name: "#10 unknown during escalation: needs-you Idle after the first quiet check, notified",
		setup: func(h *harness) {
			stalled(h)
			h.panes.busyErr = errors.New("process_info unavailable")
			h.tick(60 * minute)
			h.panes.busyErr = nil
		},
		event: tick(0), then: steps(tick(9*minute), tick(minute)), later: []string{"T-1 needs-you{stalled}"}},

	// The stall timer as a state machine over observed quiet time (minutes; Q quiet, U unknown, B busy,
	// A active). The connect samples at 0.
	{name: "T-335 Q0 Q9: nothing", event: tick(9 * minute)},
	{name: "T-335 Q0 Q10 → stalled", event: tick(10 * minute), facts: []string{"T-1 stalled{idle}"}},
	{name: "T-335 Q0 U5 Q10 Q19: nothing (U5 drops the baseline, Q10 is a new one)",
		event: unknownAt5ThenQuiet, then: tick(9 * minute)},
	{name: "T-335 Q0 U5 Q10 Q19 Q20 → stalled",
		event: unknownAt5ThenQuiet, then: steps(tick(9*minute), tick(minute)), later: []string{"T-1 stalled{idle}"}},
	{name: "T-335 B0 Q10 Q19: nothing (Q10 is the first quiet sample: a baseline, not a verdict)",
		setup: func(h *harness) { h.panes.busy = true; h.connect() },
		event: func(h *harness) { h.panes.busy = false; h.tick(10 * minute) }, then: tick(9 * minute)},
	{name: "T-335 B0 Q10 Q19 Q20 → stalled",
		setup: func(h *harness) { h.panes.busy = true; h.connect() },
		event: func(h *harness) { h.panes.busy = false; h.tick(10 * minute) },
		then:  steps(tick(9*minute), tick(minute)), later: []string{"T-1 stalled{idle}"}},
	{name: "T-335 Q0 Q10(stalled) Q19: nothing", setup: func(h *harness) { h.connect(); h.tick(10 * minute) },
		event: tick(9 * minute)},
	{name: "T-335 Q0 Q10(stalled) Q19 Q20 → needs-you{stalled}", setup: func(h *harness) { h.connect(); h.tick(10 * minute) },
		event: tick(9 * minute), then: tick(minute), later: []string{"T-1 needs-you{stalled}"}},
	{name: "T-335 Q0 Q10(stalled) A12 → resumed; Q13 Q22: nothing",
		setup: func(h *harness) { h.connect(); h.tick(10 * minute) },
		event: func(h *harness) { h.panes.last = h.clock.now().Add(time.Minute); h.tick(2 * minute) }, facts: []string{"T-1 resumed"},
		then: steps(tick(minute), tick(9*minute)), later: []string{"T-1 resumed"}},
	{name: "T-335 Q0 Q10(stalled) A12 → resumed; Q13 Q22 Q23 → stalled",
		setup: func(h *harness) { h.connect(); h.tick(10 * minute) },
		event: func(h *harness) { h.panes.last = h.clock.now().Add(time.Minute); h.tick(2 * minute) }, facts: []string{"T-1 resumed"},
		then: steps(tick(minute), tick(9*minute), tick(minute)), later: []string{"T-1 resumed", "T-1 stalled{idle}"}},
	{name: "T-335 replay with stalled in force: Q0 nothing", setup: func(h *harness) { h.log(factRec("T-1", event.StepStalled, "idle")) },
		event: connect},
	{name: "T-335 replay with stalled in force: Q0 Q10 → needs-you{stalled}",
		setup: func(h *harness) { h.log(factRec("T-1", event.StepStalled, "idle")) },
		event: connect, then: tick(10 * minute), later: []string{"T-1 needs-you{stalled}"}},
	{name: "T-335 working at 5, idle at 6: Q6 Q15 nothing", setup: workingAt5IdleAt6, event: tick(9 * minute)},
	{name: "T-335 working at 5, idle at 6: Q6 Q15 Q16 → stalled", setup: workingAt5IdleAt6,
		event: tick(9 * minute), then: tick(minute), later: []string{"T-1 stalled{idle}"}},
	// A transcript watermark (seenWrite) separate from the quiet baseline; an unknown
	// sample drops the baseline, not the watermark (minutes; W a transcript write).
	{name: "#15 FreshTranscriptAfterUnknown: stalled 11, U12, W12.5, U13 → resumed", setup: stalled,
		event: freshWriteBetweenUnknowns, facts: []string{"T-1 resumed"}},
	{name: "#15 RecoveryEscalates: stalled 11, U12, W12.5, U13 → resumed; Q14 Q24 → stalled afresh, no needs-you",
		setup: stalled, event: freshWriteBetweenUnknowns, facts: []string{"T-1 resumed"},
		then:  func(h *harness) { h.panes.busyErr = nil; h.tick(minute); h.tick(10 * minute) },
		later: []string{"T-1 resumed", "T-1 stalled{idle}"}},
	{name: "#15 needs-you{stalled} in force: U22, W22.5, U23 → resumed, no notification", setup: escalated,
		event: freshWriteBetweenUnknowns, facts: []string{"T-1 resumed"}},
	{name: "#15 an old transcript (written before the first sample): Q0 Q10 → stalled",
		setup: func(h *harness) { h.panes.last = h.clock.now().Add(-time.Hour); h.connect() },
		event: tick(10 * minute), facts: []string{"T-1 stalled{idle}"}},
	{name: "#15 reset (agent changed) with an unseen older write: Q5 Q15 → stalled",
		setup: agentChangedAt5AfterAWriteAt4, event: tick(10 * minute), facts: []string{"T-1 stalled{idle}"}},
	{name: "#15 reset (agent changed), a write after it: Q5 W8 A15 → nothing",
		setup: agentChangedAt5AfterAWriteAt4,
		event: func(h *harness) { h.panes.last = h.clock.now().Add(3 * minute); h.tick(10 * minute) }},

	// The first quiet sample is a baseline, never also the verdict.
	{name: "#13 first quiet only: a child ran until 9.5 min, the first quiet sample at 10 stalls nothing",
		setup: func(h *harness) {
			h.panes.busy = true
			h.connect()
			for range 19 {
				h.tick(30 * time.Second) // busy samples through 9.5 min
			}
			h.panes.busy = false
		},
		event: tick(30 * time.Second), then: tick(9*minute + 30*time.Second)},
	{name: "#13 first quiet only: stalled Idle after the first quiet sample",
		setup: func(h *harness) {
			h.panes.busy = true
			h.connect()
			for range 19 {
				h.tick(30 * time.Second)
			}
			h.panes.busy = false
		},
		event: tick(30 * time.Second), then: tick(10 * minute), later: []string{"T-1 stalled{idle}"}},
	{name: "#13 first quiet after busy: busy at 11, the first quiet at 21 stalls nothing; Idle after it → stalled",
		setup: func(h *harness) { h.connect(); h.panes.busy = true; h.tick(11 * minute) },
		event: func(h *harness) { h.panes.busy = false; h.tick(10 * minute) },
		then:  tick(10 * minute), later: []string{"T-1 stalled{idle}"}},

	// A needs-you's owner toast is the needs rule's call (linerules_test.go), not a watchdog's: a
	// replayed fact is a fact in force, and old notification records fold as nothing.

	// An exit decides on the lane as it is now, not as the last tick read it.
	{name: "#7 the pane closes after its done file was written: no alarm",
		setup: func(h *harness) { h.connect(); h.tick(minute); h.setLane("T-1", true) },
		event: func(h *harness) { h.remove("w1:p1", port.EventClosed) }},
	{name: "#7 the pane exits after the lane took another task: no alarm",
		setup: func(h *harness) { h.connect(); h.tick(minute); h.setLane("T-9", false) },
		event: func(h *harness) { h.remove("w1:p1", port.EventExited) }, then: tick(minute)},
	{name: "#7 the pane closes after the merge freed the lane: no alarm",
		setup: func(h *harness) { h.connect(); h.tick(minute); h.setLane("", false) },
		event: func(h *harness) { h.remove("w1:p1", port.EventClosed) }},
	{name: "#7 reconnect without the pane after its done file: no alarm",
		setup: func(h *harness) {
			h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w2:p9", Group: "other", Cwd: "/x"})
			h.connect()
			h.setLane("T-1", true)
			h.snap.Panes = h.snap.Panes[1:]
		},
		event: connect},

	// Idle time is per task.
	{name: "#8 a taskless idle lane takes a task: no stall at once",
		setup: func(h *harness) { h.setLane("", false); h.connect(); h.tick(60 * minute); h.setLane("T-99", false) },
		event: tick(minute), then: tick(9 * minute)},
	{name: "#8 a taskless idle lane takes a task: stalled Idle after it took it",
		setup: func(h *harness) { h.setLane("", false); h.connect(); h.tick(60 * minute); h.setLane("T-99", false) },
		event: tick(minute), then: tick(10 * minute), later: []string{"T-99 stalled{idle}"}},
	{name: "#8 the task is replaced in the same idle lane: the new task starts afresh",
		setup: func(h *harness) { stalled(h); h.setLane("T-5", false) },
		event: tick(minute), then: steps(tick(9*minute), tick(minute)), later: []string{"T-5 stalled{idle}"}},
	{name: "#8 a blocked taskless pane takes a task: needs-you{blocked} on the first decision that sees it",
		setup: func(h *harness) {
			h.pane("w1:p1").Status = "blocked"
			h.setLane("", false)
			h.connect()
			h.tick(60 * minute)
			h.setLane("T-99", false)
		},
		event: tick(minute), facts: []string{"T-99 needs-you{blocked}"}},

	// Observed activity ends a stall.
	{name: "#9 a busy child after the stall → resumed; quiet again → stalled afresh, not needs-you",
		setup: func(h *harness) { stalled(h); h.panes.busy = true },
		event: tick(11 * minute), facts: []string{"T-1 resumed"},
		then:  func(h *harness) { h.panes.busy = false; h.tick(minute); h.tick(10 * minute) }, // baseline, then Idle
		later: []string{"T-1 resumed", "T-1 stalled{idle}"}},
	{name: "#9 a busy child seen at once after the stall (any tick) → resumed",
		setup: func(h *harness) { stalled(h); h.panes.busy = true },
		event: tick(30 * time.Second), facts: []string{"T-1 resumed"}},
	{name: "#9 a transcript write after the stall → resumed",
		setup: func(h *harness) { stalled(h); h.panes.last = h.clock.now().Add(2 * minute) },
		event: tick(3 * minute), facts: []string{"T-1 resumed"}},
	{name: "#9 a transcript write within Idle postpones the stall: Idle from the next quiet sample",
		setup: func(h *harness) { h.connect(); h.panes.last = h.clock.now().Add(5 * minute) },
		event: tick(11 * minute), then: steps(tick(minute), tick(10*minute)), later: []string{"T-1 stalled{idle}"}},
	{name: "#9 a busy child after needs-you{stalled} → resumed",
		setup: func(h *harness) { escalated(h); h.panes.busy = true },
		event: tick(minute), facts: []string{"T-1 resumed"}},
	{name: "#9 working after needs-you{blocked} → resumed",
		setup: func(h *harness) { h.pane("w1:p1").Status = "blocked"; h.connect() },
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Status = "working" }) },
		facts: []string{"T-1 resumed"}},

	// Fable A1: the agent exits, its shell stays.
	{name: "A1 the agent exits, its shell stays → needs-you{agent exited} after Gone, notified", setup: connect,
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Agent, p.Status = "", "" }) },
		then:  tick(2 * minute), later: []string{"T-1 needs-you{agent exited}"}},
	{name: "A1 the agent restarts within Gone: no alarm", setup: connect,
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Agent, p.Status = "", "" }) },
		then: func(h *harness) {
			h.tick(30 * time.Second)
			h.status("w1:p1", func(p *port.Pane) { p.Agent, p.Label, p.Status = "claude", "pj-l-01", "idle" })
			h.tick(2 * minute)
		}},
	{name: "A1 a shell that never ran an agent for the task: no alarm",
		setup: func(h *harness) { p := h.pane("w1:p1"); p.Agent, p.Status = "", ""; h.connect() },
		event: tick(11 * minute)},
	{name: "A1 the agent exits after the done file: no alarm",
		setup: func(h *harness) { h.connect(); h.setLane("T-1", true) },
		event: func(h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Agent, p.Status = "", "" }) },
		then:  tick(2 * minute)},

	// Fable A2: herdr restarted.
	{name: "A2 herdr restarted (no pane id shared): no alarm; the lane's new pane is watched",
		setup: func(h *harness) {
			h.connect()
			h.tick(5 * minute)
			h.snap = port.Snapshot{Panes: []port.Pane{{ID: "w3:p7", Group: "pj", Cwd: h.lane("L-01"), Agent: "claude", Label: "pj-l-01",
				Status: "idle"}}}
		},
		event: connect, then: tick(11 * minute), later: []string{"T-1 stalled{idle}"},
		check: func(t *testing.T, h *harness) {
			if f := h.records()[0].Fact(); f.Pane != "w3:p7" || f.Group != "pj" {
				t.Errorf("stalled names %+v, want pane w3:p7 in pj", f)
			}
		}},
	{name: "A2 herdr restarted, the lane's agent did not come back: no alarm",
		setup: func(h *harness) {
			h.connect()
			h.snap = port.Snapshot{Panes: []port.Pane{{ID: "w3:p7", Group: "pj", Cwd: h.lane("L-01")}}}
		},
		event: connect, then: tick(5 * minute)},
	{name: "A2 contrast: a reconnect to the same session without the lane's pane → needs-you{pane exited}",
		setup: func(h *harness) {
			h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w2:p9", Group: "other", Cwd: "/x"})
			h.connect()
			h.snap.Panes = h.snap.Panes[1:]
		},
		event: connect, facts: []string{"T-1 needs-you{pane exited}"}},
}

// The sampler reads the session's recorded transcript (sessionPane), not only the manifest's glob: a worker whose
// recorded transcript lies outside the glob is active on a fresh write there. The adapter's own glob resolution is
// activity's (internal/activity).
func TestWorkerActivityTranscript(t *testing.T) {
	t.Parallel()
	h, _ := newIdentHarness(t)
	file := filepath.Join(t.TempDir(), "ses-rec-1.jsonl")
	h.write(file, "line\n")
	old := h.clock.now().Add(-time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	// The transcript the pane carries, as the recorded session's: its last write, read at the sample.
	h.panes.activityFn = func(_ agents.Kind, p port.Pane) (time.Time, bool) {
		if p.Transcript != file {
			return time.Time{}, false
		}
		fi, err := os.Stat(p.Transcript)
		return fi.ModTime(), err == nil
	}
	h.connect()
	seq := h.lastSeq()
	h.tick(11 * minute) // no session recorded and no file the glob names: the worker is quiet
	eq(t, h.facts(seq), []string{"T-1 stalled{idle}"}, "a transcript outside the glob with no recorded session")
	fresh := h.clock.now().Add(minute)
	if err := os.Chtimes(file, fresh, fresh); err != nil {
		t.Fatal(err)
	}
	h.session("pj-l-01", "ses-rec-1", file, old.Unix())
	seq = h.lastSeq()
	h.tick(minute)
	eq(t, h.facts(seq), []string{"T-1 resumed"}, "the recorded transcript's fresh write")
}

func TestWatchdogTable(t *testing.T) {
	t.Parallel()
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			if tc.setup == nil {
				h.connect()
			} else {
				tc.setup(h)
			}
			seq, notes := h.lastSeq(), len(h.panes.notes)
			tc.event(h)
			eq(t, h.facts(seq), tc.facts, "facts the event recorded")
			if tc.then != nil {
				tc.then(h)
				eq(t, h.facts(seq), tc.later, "facts through the later steps")
			}
			if n := len(h.panes.notes) - notes; n != tc.notes {
				t.Errorf("notifications from the event on = %d, want %d (%q)", n, tc.notes, h.panes.notes)
			}
			if tc.check != nil {
				tc.check(t, h)
			}
		})
	}
}

// A blocked worker's needs-you line and the owner's toast (its delayed note: no settings, no delay) carry the pane's
// note after the reason and the pane's question, and say where a person answers it (docs/state-model.md row 11); the
// fact's reason stays the key blocked.
func TestBlockedNeedsYouCarriesTheQuestion(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.panes.screen = "Do you want to proceed?\n❯ 1. Yes\n  2. No"
	seq := h.lastSeq()
	h.status("w1:p1", func(p *port.Pane) { p.Status, p.Note = "blocked", "permission: approve Bash: ls" })
	eq(t, h.facts(seq), []string{"T-1 needs-you{blocked}"}, "the blocked pane's fact, its reason the key")
	h.a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule}},
		withAppCfg(h.a, &Loop{}))
	_, lines := ruleLines(t, h)
	if len(lines) != 1 {
		t.Fatalf("needs-you lines = %q, want one", lines)
	}
	for _, want := range []string{"needs-you T-1 (L-01): blocked (permission: approve Bash: ls):", "Do you want to proceed?",
		"1. Yes 2. No", "answer in pane w1:p1"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("line %q does not carry %q", lines[0], want)
		}
	}
	if len(h.panes.notes) != 1 {
		t.Fatalf("owner toasts = %q, want one", h.panes.notes)
	}
	for _, want := range []string{"blocked (permission: approve Bash: ls):", "Do you want to proceed?", "answer in pane w1:p1"} {
		if !strings.Contains(h.panes.notes[0], want) {
			t.Errorf("toast %q does not carry %q", h.panes.notes[0], want)
		}
	}
}

// claudeQuestionScreen is a Claude question dialog's bottom as its kind's rule reads it: its free-text choice and hint.
const claudeQuestionScreen = "  Which colour do you prefer?\n  ❯ 1. Red\n    2. Green\n    3. Blue\n    4. Type something else\n\n" +
	"  ↑/↓ to navigate · enter to select · esc to cancel"

// A blocked worker at a question dialog (its note's type, or its kind's rule on its screen) raises the needs-you line
// and the owner's toast all the same, worded from the dialog's type (describe.AtQuestion) without the question's text;
// the fact's reason stays the key blocked.
func TestBlockedNeedsYouAtAQuestion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, note, screen string }{
		{"a question note", "question: answer: Which colour do you prefer?", "Which colour do you prefer?\n❯ 1. Red"},
		{"no note, Claude's question on the screen", "", claudeQuestionScreen},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			h.panes.screen = c.screen
			seq := h.lastSeq()
			h.status("w1:p1", func(p *port.Pane) { p.Status, p.Note = "blocked", c.note })
			eq(t, h.facts(seq), []string{"T-1 needs-you{blocked}"}, "the blocked pane's fact, its reason the key")
			h.a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule}},
				withAppCfg(h.a, &Loop{}))
			_, lines := ruleLines(t, h)
			if len(lines) != 1 || !strings.Contains(lines[0], ": "+describe.AtQuestion) || strings.Contains(lines[0], "❯") {
				t.Errorf("needs-you lines = %q, want one with %q, no screen lines", lines, describe.AtQuestion)
			}
			if len(h.panes.notes) != 1 || !strings.HasSuffix(h.panes.notes[0], ": "+describe.AtQuestion) {
				t.Errorf("owner toasts = %q, want one ending %q", h.panes.notes, describe.AtQuestion)
			}
		})
	}
}

// A Claude Code permission dialog's needs-you text carries the pending command, above its options, and its last option
// too: a person must see what runs and what the auto-deny is (docs/state-model.md row 11). A short question comes
// through unchanged.
func TestPermissionDialogKeepsCommandAndOptions(t *testing.T) {
	t.Parallel()
	const command = `git -C /Users/me/src/obor-kit diff --cached --stat && git -C /Users/me/src/obor-kit commit -m "T-1293: a blocked needs-you keeps the pending command and the options" && git -C /Users/me/src/obor-kit log --oneline -1`
	dialog := strings.Join([]string{
		" Bash command",
		"",
		"   git -C /Users/me/src/obor-kit diff --cached --stat &&",
		`   git -C /Users/me/src/obor-kit commit -m "T-1293: a blocked needs-you keeps the pending`,
		`   command and the options" && git -C /Users/me/src/obor-kit log --oneline -1`,
		"   Commit the staged fix",
		"",
		" ⚠ Claude Code will automatically block this request in 2:00, to avoid holding up an",
		" unattended session",
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. Yes, and don't ask again for git commit commands in /Users/me/src/obor-kit-wt/L-02",
		"   3. No, and tell Claude what to do differently (esc)",
	}, "\n")
	short := "Do you want to proceed?\n❯ 1. Yes\n  2. No"
	for _, c := range []struct {
		name, screen, command, lastOption, want string
	}{
		{name: "a Bash permission dialog: the command and the last of three options", screen: dialog,
			command: command, lastOption: "3. No, and tell Claude what to do differently (esc)"},
		{name: "a short question is unchanged", screen: short, want: "Do you want to proceed?\n❯ 1. Yes\n2. No"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.panes.screen = c.screen
			_, q := h.a.blockedRead(context.Background(), nil, port.Pane{ID: "w1:p1"}, 0, time.Time{})
			if c.want != "" && q != c.want {
				t.Fatalf("question = %q, want %q", q, c.want)
			}
			text := describe.NeedsText(event.FactData{Reason: "blocked", Pane: "w1:p1", Question: q})
			for _, want := range []string{c.command, c.lastOption, "answer in pane w1:p1"} {
				if want != "" && !strings.Contains(text, want) {
					t.Errorf("needs-you text %q does not carry %q", text, want)
				}
			}
		})
	}
}

// blockedRead's lines are what a blocked pane shows at a dialog that is no question: its last non-empty lines from a
// questionScreen-line window, trimmed, at most questionLines of them and questionChars runes (the beginning cut); a
// Screen error is no text.
func TestPaneQuestion(t *testing.T) {
	t.Parallel()
	// A screen of questionLines+1 numbered lines: the window keeps the last questionLines.
	var numbered []string
	for i := 1; i <= questionLines+1; i++ {
		numbered = append(numbered, strconv.Itoa(i))
	}
	for _, c := range []struct {
		name, screen string
		err          error
		want         string
	}{
		{name: "trimmed, blank lines dropped",
			screen: "\n  Do you want to proceed?  \n\n  1. Yes\n2. No\n\n", want: "Do you want to proceed?\n1. Yes\n2. No"},
		{name: "at most questionLines lines, the last ones",
			screen: strings.Join(numbered, "\n"), want: strings.Join(numbered[1:], "\n")},
		{name: "the question above blank rows, a border and a footer deeper than questionLines raw lines",
			screen: "Do you want to proceed?\n❯ 1. Yes\n  2. No\n" + strings.Repeat("\n", 6) + "────────\n? for shortcuts",
			want:   "Do you want to proceed?\n❯ 1. Yes\n2. No\n────────\n? for shortcuts"},
		{name: "over questionChars runes: the beginning is cut, the end stays",
			screen: "FIRST LINE\n" + strings.Repeat("z", questionChars-3) + "\nEND",
			want:   strings.Repeat("z", questionChars-4) + "\nEND"},
		{name: "a Screen error is no text", err: errors.New("pane.read: no such pane")},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.panes.screen, h.panes.screenErr = c.screen, c.err
			if _, got := h.a.blockedRead(context.Background(), nil, port.Pane{ID: "w1:p1"}, 0, time.Time{}); got != c.want {
				t.Errorf("lines = %q, want %q", got, c.want)
			}
		})
	}
}
