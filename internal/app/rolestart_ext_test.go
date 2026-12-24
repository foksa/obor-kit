package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// roleStartFlow is one automatic start of a role agent: the integrator's job, a review, a brief. agent is the role's
// agent (no pane at first), edits configure it for the rig, and trigger starts it needing the agent.
type roleStartFlow struct {
	name, agent, role string
	edits             []func(map[string]any)
	trigger           func(t *testing.T, r *loopRig)
	// absent is the record prefix that says the start began (a job's intent, a fired review, a delivery's intent):
	// while the start waits for the terminal's panes, none is recorded.
	absent string
}

// roleStartFlows are the three automatic role-agent starts.
func roleStartFlows() []roleStartFlow {
	return []roleStartFlow{{
		name: "integrator's job", agent: "pj-int", role: "integrator", absent: "1 intent review",
		trigger: func(t *testing.T, r *loopRig) {
			r.work("feature.txt", "feature\n")
			r.submit()
		},
	}, {
		name: "review", agent: "pj-rev", role: "reviewer", absent: "0 fact review.fire",
		edits: []func(map[string]any){testkit.Set("agents.roles.reviewer", "opus")},
		trigger: func(t *testing.T, r *loopRig) {
			if _, err := r.line("r1", &wire.ReviewReq{}); err != nil {
				t.Fatalf("review request: %v", err)
			}
		},
	}, {
		name: "brief", agent: "pj-advisor", role: "advisor", absent: "0 intent deliver",
		edits: []func(map[string]any){testkit.Set("agents.roles.advisor", "opus")},
		trigger: func(t *testing.T, r *loopRig) {
			if _, err := r.line("b1", &wire.BriefReq{To: "pj-advisor", Text: "look at x", Fresh: true}); err != nil {
				t.Fatalf("brief: %v", err)
			}
		},
	}}
}

// roleFlowRig is the rig for f with agent's role typed (opus) and the lead typed, o PlaceAgent placeAgentPane,
// and an OnLaunch roleStartAgent (the pane Launch.Place places, the agent running there).
func roleFlowRig(t *testing.T, f roleStartFlow) *loopRig {
	t.Helper()
	edits := append([]func(map[string]any){
		testkit.Set("agents.roles.lead", "opus"),
		testkit.Set("agents.roles."+f.role, "opus"),
	}, f.edits...)
	r := newLoopRig(t, noCheck(), withConfig(edits...))
	r.placeAgent = r.placeAgentPane
	r.agents.OnLaunch = r.roleStartAgent
	return r
}

// roleStartAgent is the launcher's start of a role agent on the rig: the agent's home pane (labelled with its name at
// its shell) when there is one, else the pane Launch.Place places; the agent runs there, idle, as launch's start
// returns once its agent runs in the pane.
func (r *loopRig) roleStartAgent(ctx context.Context, req port.Launch) (port.Started, error) {
	pane := req.Pane
	if pane == "" {
		for _, p := range r.panes() {
			if p.Label == req.Agent && p.Agent == "" {
				pane = p.ID
				break
			}
		}
	}
	if pane == "" {
		if req.Place == nil {
			return port.Started{}, errors.New("no pane labelled " + req.Agent + " (pass --pane)")
		}
		var err error
		if pane, err = req.Place.Place(ctx, nil); err != nil {
			return port.Started{}, err
		}
	}
	r.setPane(pane, func(p *port.Pane) { p.Label, p.Agent, p.Status = req.Agent, "claude", "idle" })
	r.announce(pane)
	return port.Started{Line: "RESTARTED " + req.Agent + " (pane " + pane + ", session new)", Pane: pane, Kind: "claude",
		Session: "new"}, nil
}

// roleLaunches is the launches of agent, in order.
func (r *loopRig) roleLaunches(agent string) []port.Launch {
	var out []port.Launch
	for _, l := range r.agents.Launches() {
		if l.Agent == agent {
			out = append(out, l)
		}
	}
	return out
}

// rolePane is the one pane of r's terminal labelled agent (ok false: none, or more than one).
func rolePane(r *loopRig, agent string) (port.Pane, bool) {
	var out port.Pane
	n := 0
	for _, p := range r.panes() {
		if p.Label == agent {
			out, n = p, n+1
		}
	}
	return out, n == 1
}

// needsYouRecorded reports whether r's log has any needs-you fact.
func (r *loopRig) needsYouRecorded() bool {
	for _, rec := range r.records() {
		if rec.Step == event.StepNeedsYou {
			return true
		}
	}
	return false
}

// Each automatic start of a role agent with no pane, on an old connection, places one pane as obor setup role does,
// starts the agent in it, and raises no needs-you.
func TestRoleStartWithNoPanePlacesOne(t *testing.T) {
	t.Parallel()
	for _, f := range roleStartFlows() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := roleFlowRig(t, f)
				r.start()
				r.later(time.Minute) // the connection is Gone old: no wait for a pane
				if len(r.placedAgents()) != 0 || r.launchesOf(f.agent) != 0 {
					t.Fatalf("precondition: placed %q, launched %d before the start", r.placedAgents(), r.launchesOf(f.agent))
				}
				f.trigger(t, r)
				r.waitFor("a placed pane with the agent started in it", func() bool {
					p, ok := rolePane(r, f.agent)
					return len(r.placedAgents()) == 1 && r.launchesOf(f.agent) == 1 && ok && p.Agent != ""
				})
				if placed := r.placedAgents(); len(placed) != 1 || placed[0] != f.agent {
					t.Fatalf("placed %q, want one pane for %s", placed, f.agent)
				}
				if p, ok := rolePane(r, f.agent); !ok || p.Agent != "claude" {
					t.Errorf("the placed pane %+v (one: %v), want it labelled %s running claude", p, ok, f.agent)
				}
				l := r.roleLaunches(f.agent)
				if len(l) != 1 || l[0].Place == nil || l[0].Pane != "" {
					t.Errorf("launches %+v, want one start with the placer and no pane named", l)
				}
				if r.facts() != 0 || r.needsYouRecorded() {
					t.Errorf("a needs-you with a placed pane: facts %d, %q", r.facts(), r.steps())
				}
				r.passes()
				if got := len(r.placedAgents()); got != 1 {
					t.Errorf("placements after the start: %d, want the one", got)
				}
			})
		})
	}
}

// A failed placement is needs-you as today with the placement's error, naming `obor setup role <role>` before the
// command that retries the work.
func TestRoleStartFailedPlacementIsNeedsYou(t *testing.T) {
	t.Parallel()
	const placeErr = "terminal pane split w1:p1 failed: boom"
	for _, f := range roleStartFlows() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := roleFlowRig(t, f)
				r.placeAgent = func(context.Context, string, []string) (string, error) {
					return "", fmt.Errorf("%s; obor setup role %s", placeErr, f.role)
				}
				r.start()
				r.later(time.Minute)
				f.trigger(t, r)
				r.waitFor("the placement's needs-you", func() bool { return r.facts() == 1 })
				var fact event.Record
				for _, q := range r.app.Status().Project.Facts {
					if q.Step == event.StepNeedsYou {
						fact = q
					}
				}
				reason := fact.Fact().Reason
				for _, want := range []string{placeErr, "obor setup role " + f.role} {
					if !strings.Contains(reason, want) {
						t.Errorf("the needs-you %q does not name %q", reason, want)
					}
				}
				answer := r.answerOf(fact)
				retry := map[string]string{
					"integrator's job": "obor resume T-1",
					"review":           "obor review start",
					"brief":            "obor brief pj-advisor --fresh",
				}[f.name]
				if !strings.Contains(answer, retry) && !strings.Contains(reason, retry) {
					t.Errorf("the needs-you %q (answer %q) names no %q", reason, answer, retry)
				}
				combined := reason + " " + answer
				if i, j := strings.Index(combined, "obor setup role "+f.role), strings.Index(combined, retry); i < 0 || j < 0 || i > j {
					t.Errorf("the needs-you %q names no `obor setup role %s` before %q", combined, f.role, retry)
				}
				if got := len(r.placedAgents()); got != 0 {
					t.Errorf("a failed placement recorded %d panes", got)
				}
				for _, p := range r.panes() {
					if p.Label == f.agent && p.Agent != "" {
						t.Errorf("a failed placement started %s in %s", f.agent, p.ID)
					}
				}
			})
		})
	}
}

// Each automatic start of a role agent whose role has no model set is needs-you with the one placement text from
// setup.PlaceAgent, naming `obor setup role <role>`; nothing is placed or started.
func TestRoleStartMissingModelIsOneText(t *testing.T) {
	t.Parallel()
	for _, f := range roleStartFlows() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				f.edits = append(f.edits, testkit.Set("agents.roles."+f.role, ""))
				r := roleFlowRig(t, f)
				r.start()
				r.later(time.Minute)
				f.trigger(t, r)
				r.waitFor("the missing model's needs-you", func() bool { return r.facts() == 1 })
				var fact event.Record
				for _, q := range r.app.Status().Project.Facts {
					if q.Step == event.StepNeedsYou {
						fact = q
					}
				}
				want := "roles." + f.role + " is not set (a model ref, e.g. <model>[:<effort>]): a new pane for " +
					f.agent + " needs it; obor setup role " + f.role
				if reason := fact.Fact().Reason; !strings.Contains(reason, want) {
					t.Errorf("the needs-you %q does not name %q", reason, want)
				}
				if len(r.placedAgents()) != 0 {
					t.Errorf("a missing model placed %q; want none", r.placedAgents())
				}
				for _, p := range r.panes() {
					if p.Label == f.agent && p.Agent != "" {
						t.Errorf("a missing model started %s in %s", f.agent, p.ID)
					}
				}
			})
		})
	}
}

// On a young connection a role agent with no pane waits for the terminal's panes until opt.Gone, recording no fact
// that says the start began; Gone old, serve places one and starts the agent in it.
func TestRoleStartWaitsForTheTerminalsPanes(t *testing.T) {
	t.Parallel()
	for _, f := range roleStartFlows() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := roleFlowRig(t, f)
				r.start()
				f.trigger(t, r)
				r.passes()
				if len(r.placedAgents()) != 0 || r.launchesOf(f.agent) != 0 || r.hasPrefix(f.absent) {
					t.Fatalf("a start began on a young connection: placed %q, launches %d, %q", r.placedAgents(),
						r.launchesOf(f.agent), r.steps())
				}
				r.later(time.Minute - time.Second)
				if len(r.placedAgents()) != 0 || r.launchesOf(f.agent) != 0 || r.hasPrefix(f.absent) ||
					r.facts() != 0 || r.needsYouRecorded() {
					t.Fatalf("a start began before Gone: placed %q, launches %d, facts %d, %q", r.placedAgents(),
						r.launchesOf(f.agent), r.facts(), r.steps())
				}
				r.later(time.Second)
				r.waitFor("a placed pane with the agent started in it once Gone old", func() bool {
					p, ok := rolePane(r, f.agent)
					return len(r.placedAgents()) == 1 && r.launchesOf(f.agent) == 1 && ok && p.Agent != ""
				})
				if p, ok := rolePane(r, f.agent); !ok || p.Agent != "claude" {
					t.Errorf("the placed pane %+v (one: %v), want it labelled %s running claude", p, ok, f.agent)
				}
				if r.facts() != 0 || r.needsYouRecorded() {
					t.Errorf("a needs-you waiting for the terminal: facts %d, %q", r.facts(), r.steps())
				}
			})
		})
	}
}

// A brief to a configured role agent with no pane replies that serve places a pane and starts it, not the old
// queued message.
func TestBriefReplyWithNoPaneSaysServePlacesOne(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := roleFlowRig(t, roleStartFlow{name: "brief", agent: "pj-advisor", role: "advisor"})
		r.start()
		reply, err := r.line("b1", &wire.BriefReq{To: "pj-advisor", Text: "look at x", Fresh: true})
		if err != nil {
			t.Fatal(err)
		}
		want := "BRIEFED pj-advisor (no pane: serve places one and starts it fresh with this brief; the lead hears when " +
			"it finishes)"
		if reply != want {
			t.Errorf("the brief reply %q, want %q", reply, want)
		}
	})
}

// A brief to a role agent with two shells labelled alike (a pane serve cannot pick) is held: no start, no placement.
func TestBriefWithTwoLabelledShellsIsHeld(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := roleFlowRig(t, roleStartFlow{name: "brief", agent: "pj-advisor", role: "advisor"})
		r.addPane(port.Pane{ID: "w1:p7", Label: "pj-advisor", Cwd: r.p.Root})
		r.addPane(port.Pane{ID: "w1:p8", Label: "pj-advisor", Cwd: r.p.Root})
		r.start()
		r.later(time.Minute)
		if _, err := r.line("b1", &wire.BriefReq{To: "pj-advisor", Text: "look at x", Fresh: true}); err != nil {
			t.Fatal(err)
		}
		r.passes()
		if r.launchesOf("pj-advisor") != 0 || len(r.placedAgents()) != 0 {
			t.Errorf("two labelled shells: launched %d, placed %q; want none", r.launchesOf("pj-advisor"), r.placedAgents())
		}
		if w := r.waiting(); len(w) != 1 || w[0].To != "pj-advisor" {
			t.Errorf("lines waiting %+v, want the brief held", w)
		}
		if r.facts() != 0 || r.needsYouRecorded() {
			t.Errorf("a held brief with two labelled shells raised a needs-you: facts %d, %q", r.facts(), r.steps())
		}
	})
}

// A pane that appears before opt.Gone is used: no pane is placed and the agent starts in it.
func TestRoleStartUsesAPaneThatAppearsBeforeGone(t *testing.T) {
	t.Parallel()
	for _, f := range roleStartFlows() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := roleFlowRig(t, f)
				r.start()
				f.trigger(t, r)
				r.passes()
				if len(r.placedAgents()) != 0 || r.launchesOf(f.agent) != 0 {
					t.Fatalf("precondition: placed %q, launches %d before the pane appeared", r.placedAgents(),
						r.launchesOf(f.agent))
				}
				r.addPane(port.Pane{ID: "w1:p7", Label: f.agent, Cwd: r.p.Root})
				r.announce("w1:p7")
				r.waitFor("the agent started in the pane that appeared", func() bool {
					return r.paneOf("w1:p7").Agent != "" && r.launchesOf(f.agent) == 1
				})
				if p := r.paneOf("w1:p7"); p.Label != f.agent || p.Agent != "claude" {
					t.Errorf("the pane that appeared %+v, want it labelled %s running claude", p, f.agent)
				}
				if len(r.placedAgents()) != 0 {
					t.Errorf("placements with the pane that appeared: %q, want none", r.placedAgents())
				}
				r.later(time.Minute)
				if len(r.placedAgents()) != 0 || r.launchesOf(f.agent) != 1 {
					t.Errorf("placements %q, launches %d after Gone; want none more", r.placedAgents(), r.launchesOf(f.agent))
				}
				if r.facts() != 0 || r.needsYouRecorded() {
					t.Errorf("a needs-you with the pane that appeared: facts %d, %q", r.facts(), r.steps())
				}
			})
		})
	}
}
