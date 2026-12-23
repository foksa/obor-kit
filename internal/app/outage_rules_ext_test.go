package app_test

import (
	"strings"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/testkit"
)

// The rules with no terminal (rules.go, needsTerminal and needsNoTerminal), in the flow.

// Serve restarted with the terminal down keeps every open agent.waiting (the lead's, a worker's, a role agent's) open
// until the reconnect. Then the one whose pane left the dialog ends, once, and the others go on with no second fact: a
// wait that goes on ends when its pane leaves the dialog, and the next dialog there is a new wait. The same in a
// project that does not merge (observe-only).
func TestWaitsStayOpenWithNoTerminal(t *testing.T) {
	t.Parallel()
	panes := map[string]string{"pj-lead": "w1:p5", "pj-l-01": "w1:p1", "pj-researcher": "w1:p7"}
	researcher := testkit.Set("agents.roles.researcher", "sonnet")
	for _, observeOnly := range []bool{false, true} {
		for answered := range panes {
			name := "merging, answered meanwhile: " + answered
			if observeOnly {
				name = "observe-only, answered meanwhile: " + answered
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				bubble(t, func(t *testing.T) {
					r := newLoopRig(t, withConfig(researcher))
					if observeOnly {
						r.p.Config(researcher, testkit.Set("merge.check", "echo 1 pass")) // no integrator role
					}
					leadRunningPane(r)
					r.addPane(port.Pane{ID: panes["pj-researcher"], Label: "pj-researcher", Agent: "claude", Status: "idle",
						Cwd: r.p.Root})
					want := func(when, agent string, starts, ends int) {
						t.Helper()
						s, e := r.waitFacts(agent, event.StepAgentWaiting), r.waitFacts(agent, event.StepAgentWaitingEnded)
						if s != starts || e != ends {
							t.Errorf("%s: %s has %d agent.waiting and %d ended, want %d and %d", when, agent, s, e, starts, ends)
						}
					}
					r.start()
					for agent, pane := range panes {
						r.statusEvent(pane, "blocked", "")
						r.waitFor(agent+"'s wait", func() bool { return r.waitFacts(agent, event.StepAgentWaiting) == 1 })
					}
					r.stop()

					r.terminalGone()
					r.clock.Add(time.Minute) // the reconnect's observation is dated later than the waits
					r.launch()
					r.gonePasses()
					for agent := range panes {
						want("with no terminal", agent, 1, 0)
					}

					r.setPane(panes[answered], func(p *port.Pane) { p.Status = "idle" })
					r.waitBack()
					r.waitFor(answered+"'s end", func() bool { return r.waitFacts(answered, event.StepAgentWaitingEnded) == 1 })
					r.passes()
					for agent := range panes {
						if agent == answered {
							want("reconnected, answered", agent, 1, 1)
						} else {
							want("reconnected, still at the dialog", agent, 1, 0)
						}
					}

					for agent, pane := range panes {
						if agent == answered {
							continue
						}
						r.statusEvent(pane, "idle", "")
						r.waitFor(agent+"'s end", func() bool { return r.waitFacts(agent, event.StepAgentWaitingEnded) == 1 })
						r.clock.Add(time.Second)
						r.statusEvent(pane, "blocked", "")
						r.waitFor(agent+"'s next wait", func() bool { return r.waitFacts(agent, event.StepAgentWaiting) == 2 })
						r.passes()
						want("at its next dialog", agent, 2, 1)
					}
				})
			})
		}
	}
}

// A GREEN nightly's newly failing step that ran with no terminal reaches the lead once, after the reconnect, also when
// a later check with the same failure, the next night's or one by hand, replaced the comparison before it.
func TestNightlyGreenLineWithNoTerminal(t *testing.T) {
	t.Parallel()
	const logPath = "/p/.obor/state/logs/nightly-conformance_live.log"
	const line = "pj-lead: [obor] nightly GREEN abc1234: conformance_live 8 fail (was: ok), log " + logPath
	for _, c := range []struct {
		name  string
		again func(r *loopRig, f *nightlyFake) // the check after the first night's
	}{
		{"the next night's", func(r *loopRig, f *nightlyFake) {
			r.laterGone(24 * time.Hour)
			r.waitStep("0 result nightly.2026-11-11")
		}},
		{"one by hand", func(r *loopRig, f *nightlyFake) {
			f.record(fullCheck(r, time.Minute, 8, logPath))
			r.laterGone(time.Minute)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				f := &nightlyFake{outs: []app.NightlyOut{green}}
				r := nightlyRig(t, f, "13:00")
				f.record(fullCheck(r, -time.Hour, -1, ""))
				f.full = []app.FullCheck{fullCheck(r, time.Hour, 8, logPath), fullCheck(r, 25*time.Hour, 8, logPath)}
				leadRunningPane(r)
				r.terminalGone()
				r.launch()
				r.laterGone(time.Hour)
				r.waitStep("0 result nightly.2026-11-10")
				r.gonePasses()
				c.again(r, f)
				r.gonePasses()
				last, err := r.night.Last()
				if err != nil || len(last.Was) != 2 || last.Was[1].OK || last.Steps[1].OK {
					t.Fatalf("precondition: the last two checks fail the step: %+v, %v", last, err)
				}
				if lines := greenLines(r); len(lines) != 0 {
					t.Errorf("lines %q with no terminal, want none delivered", lines)
				}
				r.waitBack()
				r.waitFor("the lead's line", func() bool { return len(greenLines(r)) > 0 })
				r.passes()
				if lines := greenLines(r); len(lines) != 1 || lines[0] != line {
					t.Errorf("the lead's lines %q, want %q once", lines, line)
				}
			})
		})
	}
}

// A needs-you that ends with no terminal has its note withdrawn at once: the log says it ended.
func TestEndedNeedsNoteWithdrawnWithNoTerminal(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		f := &nightlyFake{outs: []app.NightlyOut{green}}
		r := nightlyRig(t, f, "")
		red := fullCheck(r, 0, -1, "")
		red.Verdict = "RED"
		f.record(red)
		r.start()
		r.waitFor("the RED's note", func() bool { return redNotes(r) == 1 })
		r.terminalGone()
		r.waitFor("disconnected", func() bool { return !r.app.Status().Connected })
		r.gonePasses()
		if w := r.withdrawals(); len(w) != 0 {
			t.Fatalf("precondition: withdrawn %q while the needs-you is in force", w)
		}
		f.record(fullCheck(r, time.Minute, -1, ""))
		r.laterGone(time.Minute)
		r.waitFor("the note withdrawn", func() bool { return len(r.withdrawals()) == 1 })
		if r.app.Status().Connected {
			t.Error("withdrawn only after the reconnect")
		}
	})
}

// A quiet period that ends with no terminal gets its summary after the reconnect, once: the dialogs of the night are
// in it, and a period that began with no terminal is remembered too.
func TestQuietSummaryWaitsForTheTerminal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		lead bool
		gone func(t *testing.T, r *loopRig) // up to 13:00:45, in the period, the terminal gone
		want string
	}{
		{"a dialog observed before the outage", true, func(t *testing.T, r *loopRig) {
			r.clock.Add(time.Hour + 10*time.Second) // 13:00:10, in the period
			r.start()
			r.statusEvent("w1:p1", "blocked", "")
			r.waitFor("the worker's blocked needs-you", func() bool { return len(blockedFacts(r)) == 1 })
			r.clock.Add(5 * time.Second) // 13:00:15, the dialog note's due time
			r.waitFor("the dialog note held by quiet hours", func() bool {
				return strings.Contains(r.out.String(), "not shown: quiet hours")
			})
			r.terminalGone()
			r.waitFor("disconnected", func() bool { return !r.app.Status().Connected })
			r.laterGone(30 * time.Second) // 13:00:45
		}, "T-1 (L-01): blocked"},
		{"a period only seen with no terminal", false, func(t *testing.T, r *loopRig) {
			seedQuietNeeds(t, r, false)
			r.clock.Add(time.Hour + 45*time.Second)
			r.terminalGone()
			r.launch()
			r.gonePasses()
		}, "T-1 (L-01): the gate is red"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := quietRig(t, c.lead)
				r.tick = 0 // the rig's own: the passes with no terminal are the ticks'
				c.gone(t, r)
				r.laterGone(15 * time.Second) // 13:01:00, the period's end
				noNotes(t, r, "no terminal at the period's end")
				r.waitBack()
				r.waitFor("the summary", func() bool { return len(r.notifications()) == 1 })
				r.passes()
				want := notification{"obor: proj needs you", c.want}
				if got := r.notifications(); len(got) != 1 || got[0] != want {
					t.Errorf("notes %+v, want %+v once", got, want)
				}
			})
		})
	}
}
