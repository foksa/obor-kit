package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/store"
)

// focusRig is a project with a lead, one lane whose row holds T-1 and a loop whose Focus records the agents it was asked
// for and answers bundle (err when set).
type focusRig struct {
	h      *harness
	agents []string
	bundle string
	err    error
}

func newFocusRig(t *testing.T) *focusRig {
	t.Helper()
	h := newHarness(t)
	h.withLead()
	r := &focusRig{h: h, bundle: "dev.herdr.app"}
	h.a.opt.Loop = func(root string) (*Loop, error) {
		return withCfg(root, &Loop{Focus: func(_ context.Context, agent string) (string, error) {
			r.agents = append(r.agents, agent)
			if r.err != nil {
				return "", r.err
			}
			return r.bundle, nil
		}}), nil
	}
	h.connect()
	h.a.mu.Lock()
	h.proj().folded.lr.rows["L-01"] = store.LaneRow{Lane: "L-01", Task: "T-1"}
	h.a.mu.Unlock()
	return r
}

// click is one click_focus request through the socket's handler, as the click's caller sends it.
func (r *focusRig) click(kind, id string) (string, error) {
	call, err := json.Marshal(wire.ClickFocusReq{Envelope: wire.Envelope{Root: r.h.root, CallID: "c1"}, Kind: kind, ID: id})
	if err != nil {
		r.h.t.Fatal(err)
	}
	do, ok := r.h.a.handlers()[wire.MethodClickFocus]
	if !ok {
		r.h.t.Fatalf("the socket has no %s method", wire.MethodClickFocus)
	}
	return do(wire.MethodClickFocus, call)
}

// A click's target resolves to an agent in serve: an agent's own name, the project's lead, the agent of the lane whose row
// holds the task; the reply is the bundle id the loop's Focus answered, and Focus is asked once, for that agent.
func TestClickFocusResolvesTheTargetsAgent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, kind, id, agent string }{
		{"an agent: its own name", "a", "pj-advisor", "pj-advisor"},
		{"a project: its lead", "p", "", "pj-lead"},
		{"a task: its lane's agent", "t", "T-1", "pj-l-01"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newFocusRig(t)
			reply, err := r.click(c.kind, c.id)
			if err != nil || reply != "dev.herdr.app" {
				t.Fatalf("click %s %q = %q, %v; want the bundle id dev.herdr.app", c.kind, c.id, reply, err)
			}
			if len(r.agents) != 1 || r.agents[0] != c.agent {
				t.Errorf("Focus was asked for %q, want [%s]", r.agents, c.agent)
			}
		})
	}
}

// Nothing is focused for a target serve cannot resolve, and each refusal names what is missing: a task whose lane row
// is gone or whose task landed, an agent target with no name, a kind serve does not know, a project this serve does not
// serve. A pane the terminal cannot focus (Focus's error) is the reply's error, as it is. A terminal with no bundle to
// raise answers "".
func TestClickFocusRefusals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, kind, id, root string
		landed               bool
		focus                error
		want                 string
		asked                int
	}{
		{name: "a task that holds no lane", kind: "t", id: "T-8", want: "task T-8 holds no lane"},
		{name: "a task that has landed", kind: "t", id: "T-1", landed: true, want: "task T-1 holds no lane"},
		{name: "an agent target with no name", kind: "a", want: "an agent target names no agent"},
		{name: "a kind serve does not know", kind: "x", id: "T-1", want: "unknown target kind x"},
		{name: "a project this serve does not serve", kind: "p", root: "/elsewhere", want: "no served project at /elsewhere"},
		{name: "a gone pane: the terminal's error", kind: "a", id: "pj-l-01", focus: errors.New("focus w1:p1: pane w1:p1 not found"),
			want: "focus w1:p1: pane w1:p1 not found", asked: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newFocusRig(t)
			r.err = c.focus
			if c.landed {
				r.h.a.mu.Lock()
				r.h.proj().folded.loop["T-1"] = &mtask{task: "T-1", lane: "L-01", state: stMerged}
				r.h.a.mu.Unlock()
			}
			if c.root != "" {
				r.h.root = c.root
			}
			reply, err := r.click(c.kind, c.id)
			if err == nil || !strings.Contains(err.Error(), c.want) || reply != "" {
				t.Errorf("click %s %q = %q, %v; want an error with %q", c.kind, c.id, reply, err, c.want)
			}
			if len(r.agents) != c.asked {
				t.Errorf("Focus was asked %d times (%q), want %d", len(r.agents), r.agents, c.asked)
			}
		})
	}
}

// A terminal that names no app answers "" (nothing to raise), and a loop with no Focus refuses, naming the project.
func TestClickFocusWithNoBundleAndNoFocus(t *testing.T) {
	t.Parallel()
	r := newFocusRig(t)
	r.bundle = ""
	if reply, err := r.click("p", ""); err != nil || reply != "" || len(r.agents) != 1 {
		t.Errorf("click with no bundle = %q, %v after %d asks; want \"\", nil after one", reply, err, len(r.agents))
	}
	r.h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }
	if _, err := r.click("p", ""); err == nil || !strings.Contains(err.Error(), "serve has no terminal focus for pj") {
		t.Errorf("a loop with no Focus: %v, want the refusal naming pj", err)
	}
}
