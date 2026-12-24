package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/testkit"
)

// startRig is the rig with the reviewer pj-rev and the lead pj-lead configured (both roles opus; edits change the
// config further), neither running nor with a pane, web.control on. Its Loop's PlaceAgent is placeAgentPane, and its
// launcher's start is startStopped; pre (nil: none) acts on the rig before serve starts.
func startRig(t *testing.T, pre func(r *loopRig), edits ...func(map[string]any)) *loopRig {
	t.Helper()
	edits = append([]func(map[string]any){testkit.Set("agents.roles.reviewer", "opus"),
		testkit.Set("agents.roles.lead", "opus"), testkit.Set("web.control", "on")}, edits...)
	r := newLoopRig(t, noCheck(), withConfig(edits...))
	r.placeAgent = r.placeAgentPane
	r.agents.OnLaunch = r.startStopped
	if pre != nil {
		pre(r)
	}
	r.start()
	return r
}

// placeAgentPane is the Loop's PlaceAgent on the rig: a shell pane labelled agent in the project (obor setup role's
// placement is setup's, which the app does not run), its created event sent. A role with no model is refused as
// setup.PlaceAgent refuses it (a project.NoTypeError naming `obor setup role <role>`).
func (r *loopRig) placeAgentPane(_ context.Context, agent string, _ []string) (string, error) {
	if info, ok := r.p.Cfg().AgentLookup(agent, ""); ok && info.Type == "" {
		return "", fmt.Errorf("%w; obor setup role %s", project.NoTypeError{Role: info.Role, Agent: agent}, info.Role)
	}
	r.mu.Lock()
	r.agentPlaces = append(r.agentPlaces, agent)
	id := fmt.Sprintf("w1:p%d", 80+len(r.agentPlaces))
	r.mu.Unlock()
	r.addPane(port.Pane{ID: id, Label: agent, Cwd: r.p.Root})
	r.announce(id)
	return id, nil
}

// placedAgents is the Loop's PlaceAgent calls so far.
func (r *loopRig) placedAgents() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.agentPlaces...)
}

// startStopped is the launcher's start of a stopped pj-rev or pj-lead with no pane, as launch makes it: a start that is
// not Fresh resumes the recorded session (rec-1), except the lead's, which has none (noSessionErr); the pane is the
// one Launch.Place places, and the agent runs there.
func (r *loopRig) startStopped(ctx context.Context, req port.Launch) (port.Started, error) {
	session := "rec-1"
	switch {
	case req.Agent != "pj-rev" && req.Agent != "pj-lead":
		return port.Started{}, errors.New("unexpected start of " + req.Agent)
	case req.Fresh:
		session = "new"
	case req.Agent == "pj-lead":
		return port.Started{}, noSessionErr{}
	}
	if req.Place == nil {
		return port.Started{}, errors.New("no pane labelled " + req.Agent + " (pass --pane)")
	}
	pane, err := req.Place.Place(ctx, nil)
	if err != nil {
		return port.Started{}, err
	}
	r.setPane(pane, func(p *port.Pane) { p.Agent, p.Status = "claude", "idle" })
	return port.Started{Line: fmt.Sprintf("RESTARTED %s (pane %s, session %s)", req.Agent, pane, session), Pane: pane,
		Kind: "claude"}, nil
}

// noSessionErr is launch's refusal of a start with no session to resume (port.NoSession).
type noSessionErr struct{}

func (noSessionErr) Error() string   { return "no session to resume (pass --fresh to start a new one)" }
func (noSessionErr) NoSession() bool { return true }

// agentStart is obor web's start request (source web) of agent.
func (r *loopRig) agentStart(callID, agent string, fresh bool) (string, error) {
	return r.ask(&wire.AgentStartReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: agent, CallID: callID},
		Source: wire.PromptWeb, Fresh: fresh})
}

// ownerStarts is the log's owner.start facts' data, oldest first.
func (r *loopRig) ownerStarts() []event.OwnerStart {
	var out []event.OwnerStart
	for _, rec := range r.records() {
		if rec.Task == event.PromptTask && rec.Step == event.StepOwnerStart && rec.Kind == event.KindFact {
			var d event.OwnerStart
			_ = json.Unmarshal(rec.Data, &d)
			out = append(out, d)
		}
	}
	return out
}

// A stopped role agent with no pane starts from the web: one NoStop launch that resumes (not Fresh), in the pane the
// Loop's PlaceAgent placed for it; the fact owner.start records it; the same call id again gets the stored reply and
// starts nothing more.
func TestAgentStartPlacesAndResumesARoleAgent(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := startRig(t, nil)
		if l := r.agents.Launches(); len(l) != 0 || len(r.placedAgents()) != 0 {
			t.Fatalf("precondition: launches %+v, placed %q before the start", l, r.placedAgents())
		}
		const want = "RESTARTED pj-rev (pane w1:p81, session rec-1)"
		reply, err := r.agentStart("s1", "pj-rev", false)
		if err != nil || reply != want {
			t.Fatalf("start: %q, %v; want %q", reply, err, want)
		}
		l := r.agents.Launches()
		if len(l) != 1 || l[0].Agent != "pj-rev" || l[0].Fresh || !l[0].NoStop || l[0].Place == nil {
			t.Errorf("launches %+v; want one NoStop resume of pj-rev with a placement", l)
		}
		if p := r.placedAgents(); !reflect.DeepEqual(p, []string{"pj-rev"}) {
			t.Errorf("placed %q; want one pane for pj-rev", p)
		}
		wantFact := event.OwnerStart{From: "owner", Agent: "pj-rev", Pane: "w1:p81", Source: wire.PromptWeb, Call: "s1",
			Reply: want}
		if f := r.ownerStarts(); len(f) != 1 || f[0] != wantFact {
			t.Errorf("owner.start facts %+v; want one %+v", f, wantFact)
		}
		if again, err := r.agentStart("s1", "pj-rev", false); err != nil || again != want {
			t.Errorf("the repeated call: %q, %v; want the stored reply %q", again, err, want)
		}
		if l := r.agents.Launches(); len(l) != 1 {
			t.Errorf("the repeated call launched again: %+v", l)
		}
	})
}

// The lead with no session to resume is refused with no_session, nothing placed or recorded; its fresh start then
// starts it in a placed pane, a new session.
func TestAgentStartLeadNoSessionThenFresh(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := startRig(t, nil)
		_, err := r.agentStart("s1", "pj-lead", false)
		const why = "start: no session to resume for pj-lead (start it fresh: a new session with its role's first prompt)"
		if refusalCode(err) != wire.StartNoSession || err.Error() != why {
			t.Fatalf("start of the lead with no session: %v (code %q); want %q with %q", err, refusalCode(err),
				wire.StartNoSession, why)
		}
		if p, f := r.placedAgents(), r.ownerStarts(); len(p) != 0 || len(f) != 0 {
			t.Errorf("a refused start placed %q, recorded %+v", p, f)
		}
		const want = "RESTARTED pj-lead (pane w1:p81, session new)"
		if reply, err := r.agentStart("s2", "pj-lead", true); err != nil || reply != want {
			t.Fatalf("fresh start: %q, %v; want %q", reply, err, want)
		}
		if l := r.agents.Launches(); len(l) != 2 || !l[1].Fresh || !l[1].NoStop {
			t.Errorf("launches %+v; want the refused one, then a fresh NoStop start", l)
		}
		if f := r.ownerStarts(); len(f) != 1 || !f[0].Fresh || f[0].Agent != "pj-lead" {
			t.Errorf("owner.start facts %+v; want the lead's fresh start", f)
		}
	})
}

// The starts an owner may not make are refused with their code before any launch, nothing placed or recorded: the
// rule's refusals, one row each (admit's: a lane's worker; whereRefusal's: an agent that runs already; their rows are
// TestAdmit's and TestWhereRefusal's), a stopped project, and a new pane for a role with no type (no_type, refused at
// the placement: no pane placed).
func TestAgentStartRefusals(t *testing.T) {
	t.Parallel()
	stop := func(r *loopRig) {
		if err := os.MkdirAll(filepath.Dir(project.StoppedFile(r.p.Root)), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(project.StoppedFile(r.p.Root), []byte("why: test\n"), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	running := func(r *loopRig) { r.addPane(agentPane("w1:p6", "pj-rev", r.p.Root)) }
	for _, c := range []struct {
		name, agent, code, text string
		pre                     func(r *loopRig)
		edits                   []func(map[string]any)
		launches                int
	}{
		{name: "lane", agent: "pj-l-01", code: wire.StartLane},
		{name: "running", agent: "pj-rev", code: wire.StartRunning, pre: running},
		{name: "stopped project", agent: "pj-rev", code: wire.PromptStopped},
		{name: "no type", agent: "pj-rev", code: wire.StartNoType, launches: 1,
			text:  "start: roles.reviewer is not set (a model ref, e.g. <model>[:<effort>]): a new pane for pj-rev needs it",
			edits: []func(map[string]any){testkit.Set("agents.roles.reviewer", "")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := startRig(t, c.pre, c.edits...)
				if c.name == "stopped project" {
					stop(r)
				}
				_, err := r.agentStart("s1", c.agent, false)
				if refusalCode(err) != c.code {
					t.Fatalf("start of %s: %v (code %q); want %q", c.agent, err, refusalCode(err), c.code)
				}
				if c.text != "" && err.Error() != c.text {
					t.Errorf("start of %s: %q; want %q", c.agent, err.Error(), c.text)
				}
				if l, p, f := r.agents.Launches(), r.placedAgents(), r.ownerStarts(); len(l) != c.launches || len(p) != 0 || len(f) != 0 {
					t.Errorf("a refused start launched %+v (want %d), placed %q, recorded %+v", l, c.launches, p, f)
				}
			})
		})
	}
}
