package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/review"
	"obor/internal/app/wire"
)

// startedHead is the head the log's review.started names ("": none).
func startedHead(t *testing.T, h *harness) string {
	t.Helper()
	for _, rec := range readLog(t, h.root) {
		if rec.Task == event.ReviewTask && rec.Step == event.StepReviewStarted {
			var d review.Data
			_ = json.Unmarshal(rec.Data, &d)
			return d.Head
		}
	}
	return ""
}

// The reviewer or the deep dive working — its pane working, a brief open to it — holds no merge: T-1 publishes
// in the same pass, and obor status shows no hold phase.
func TestMergeDuringAReviewPublishesAtOnce(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, pane, to string }{
		{"reviewer working", "w1:rev", ""}, {"deep dive working", "w1:dd", ""},
		{"reviewer briefed", "", "pj-rev"}, {"deep dive briefed", "", "pj-deep-dive"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, _ := seedRoles(t)
			ctx := context.Background()
			if c.pane != "" {
				h.work(c.pane, true)
			}
			if c.to != "" {
				rv := newSched(h) // the scheduling rig, its integration branch at base1
				h.a.opt.Loop = func(root string) (*Loop, error) {
					return withCfg(root, &Loop{Workflow: WorkflowOf(rv), Agents: &FakeAgents{}}), nil
				}
				if _, err := h.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: h.root, CallID: "b1",
					Role: "lead"}, To: c.to, Text: "look"}); err != nil {
					t.Fatal(err)
				}
				f := newSched(h)
				h.a.opt.Loop = func(root string) (*Loop, error) {
					return withCfg(root, &Loop{Workflow: WorkflowOf(f), Agents: f, Prompter: f}), nil
				}
			}
			h.a.mu.Lock()
			briefed := c.to != "" && h.a.p.out.Brief(c.to) != nil
			working := c.pane != "" && !h.a.roleIdle(h.a.p, map[string]string{"w1:rev": "pj-rev", "w1:dd": "pj-deep-dive"}[c.pane])
			h.a.mu.Unlock()
			if !briefed && !working {
				t.Fatalf("precondition: the role neither briefed nor working")
			}
			if got := h.phase("T-1"); got != wire.PhasePublish {
				t.Errorf("accepted, %s: phase %q, want %q (no merge hold)", c.name, got, wire.PhasePublish)
			}
			h.pass(ctx)
			if got := h.state("T-1"); got != stMerged {
				t.Errorf("%s: T-1 %s after one pass, want merged", c.name, got)
			}
		})
	}
}

// The role worktree agents are the current config's: a deep dive added or a role removed while serve runs counts at
// the next check; a config that does not load keeps the last good set.
func TestWorktreeAgentsFollowTheConfig(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, from, to, agent string
		before, after         string // the agent's role worktree role before and after the change
	}{
		{"deep dive added", `{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"agents":{"roles":{"integrator":"","reviewer":""}}}`, admitCfg,
			"pj-deep-dive", "", "deep_dive"},
		{"role removed", admitCfg, `{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"agents":{"roles":{"integrator":"","deep_dive":""}}}`,
			"pj-rev", "reviewer", ""},
		{"config broken", admitCfg, `{"name":`, "pj-rev", "reviewer", "reviewer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, _ := seedRoles(t)
			h.write(filepath.Join(h.root, ".obor", "config.json"), c.from)
			role := func() string {
				h.a.mu.Lock()
				defer h.a.mu.Unlock()
				return h.a.p.wtRole(cfgAt(h.root), c.agent)
			}
			if got := role(); got != c.before {
				t.Fatalf("precondition: %s's role %q, want %q", c.agent, got, c.before)
			}
			h.write(filepath.Join(h.root, ".obor", "config.json"), c.to)
			if got := role(); got != c.after {
				t.Errorf("after the change: %s's role %q, want %q", c.agent, got, c.after)
			}
		})
	}
}

// An admission in force (config_set's: the only one) between the publish's selection and its execution
// refuses the publish's start (scratchStep decides at the start, not pickAccepted at the selection); released, the
// next pass publishes.
func TestAdmissionDecidedAtPublishStart(t *testing.T) {
	t.Parallel()
	r := newAdmitRig(t, false)
	h, ctx := r.h, context.Background()
	s := r.selectPublish()
	release, err := h.a.admit(ctx, h.a.p, "config_set")
	if err != nil {
		t.Fatal(err)
	}
	s(ctx, r.fx)
	h.a.effects.Wait()
	if n := len(r.s.began); n != 0 || countStep(t, h, nth(event.StepPublish, 1)) != 0 || h.state("T-1") != stAccepted {
		t.Fatalf("publish T-1 started while admitted: %d publishes, T-1 %s", n, h.state("T-1"))
	}
	release()
	h.pass(ctx)
	if got := h.state("T-1"); got != stMerged {
		t.Errorf("released: T-1 %s, want merged", got)
	}
}

// A publish runs during a review's start and both complete. The start reads the head (base1) and goes on with
// it while T-1's publish runs: the review starts on base1, the reviewer's worktree there, before the publish ends;
// released, T-1 merges, and its merge falls into the next review's scope.
func TestPublishDuringAReviewStart(t *testing.T) {
	t.Parallel()
	r := newAdmitRig(t, true)
	h, ctx := r.h, context.Background()
	if _, err := h.a.reviewCall(wire.ReviewReq{Envelope: wire.Envelope{Root: h.root, CallID: "r1", Role: "lead",
		Agent: "pj-lead"}}); err != nil {
		t.Fatal(err)
	}
	began := ""
	r.git.onHead = func() { // inside the review's start, at its head read: a pass begins T-1's publish
		h.a.advance(ctx)
		select {
		case began = <-r.s.began:
		case <-time.After(5 * time.Second):
		}
	}
	h.a.reviewPass(ctx, h.a.p, r.fx)
	if began != "T-1" {
		t.Fatalf("the publish of %q began during the review's start, want T-1's", began)
	}
	if got := h.state("T-1"); got == stMerged {
		t.Fatalf("precondition: T-1 merged before its publish was released")
	}
	if len(r.agents.Launches()) != 1 || startedHead(t, h) != "base1" || r.git.detachedAt() != "reviewer@base1" {
		t.Errorf("publish running: %d launches, started on %q, detached %q; want the review started on base1, the"+
			" reviewer's worktree there", len(r.agents.Launches()), startedHead(t, h), r.git.detachedAt())
	}
	r.released(ctx)
	if got := h.state("T-1"); got != stMerged {
		t.Errorf("released: T-1 %s, want merged", got)
	}
}

// Before an integrator start that launches it while no turn runs under the move, serve detaches the integrator's
// role worktree at the target branch's head (Detach, then Launch: the launch sees the head), adding it when it is
// missing; a fresh start over an idle integrator moves it first, a forced start over a working one moves nothing,
// and a failing Detach fails the start with nothing launched. (The fake records a detach by the dir it was given;
// adding a missing worktree is the workflow Detach's own contract, tested over real git.)
func TestIntegratorStartMovesItsWorktree(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		pane      string // the integrator pane's status in the snapshot ("": no pane)
		fresh     bool
		force     bool
		older     bool // the worktree sits at an older sha (the fake's record) before the start
		detachErr error
		wantLine  string
		wantErr   string // substring ("": none)
		launches  int
	}{
		{"no pane, at an older sha: detached at the target head before the launch", "", true, false, true, nil,
			"STARTED pj-int", "", 1},
		{"no pane, worktree missing: the detach adds it at the target head before the launch", "", true, false,
			false, nil, "STARTED pj-int", "", 1},
		{"idle, fresh: detached at the target head before the launch", "idle", true, false, false, nil,
			"STARTED pj-int", "", 1},
		{"working, forced: no move, the forced start still launches", "working", true, true, false, nil,
			"STARTED pj-int", "", 1},
		{"detach fails: the start fails, nothing launched", "", true, false, false, errors.New("no worktree"), "",
			"pj-int's worktree: no worktree", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.write(filepath.Join(h.root, ".obor", "config.json"),
				`{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"agents":{"roles":{"integrator":""}}}`)
			if c.pane != "" {
				h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p9", Group: "pj", Label: "pj-int", Agent: "claude",
					Status: c.pane, Cwd: h.root})
			}
			h.connect()
			ctx := context.Background()
			dir := loadCfg(t, h.root).RoleWorktree("integrator")
			f := NewFakeWorkflow("base1") // the target head
			if c.older {
				if err := f.Detach(ctx, dir, "older1"); err != nil {
					t.Fatal(err)
				}
			}
			if c.detachErr != nil {
				f.SetDetachErr(c.detachErr)
			}
			h.a.mu.Lock()
			w := h.a.whereIs(h.proj(), "pj-int")
			h.a.mu.Unlock()
			if (w.State == Identified) != (c.pane != "") {
				t.Fatalf("precondition: pj-int %v in its pane, want identified %v", w.State, c.pane != "")
			}
			if !c.older {
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("precondition: the integrator worktree %s: stat %v, want missing", dir, err)
				}
			}
			if c.older && f.Detached(dir) != "older1" {
				t.Fatalf("precondition: the worktree at %q, want older1", f.Detached(dir))
			}
			atLaunch := "<no launch>"
			ag := &FakeAgents{OnLaunch: func(context.Context, port.Launch) (port.Started, error) {
				atLaunch = f.Detached(dir)
				return port.Started{Line: "STARTED pj-int"}, nil
			}}
			fx := withAppCfg(h.a, &Loop{Workflow: WorkflowOf(f), Agents: ag})
			s, err := h.a.startIntegrator(ctx, fx, h.root, port.Launch{Fresh: c.fresh, Force: c.force, Prompt: "wake"})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("start: %v, want an error containing %q", err, c.wantErr)
				}
			} else if err != nil || s.Line != c.wantLine {
				t.Fatalf("start: %q, %v; want %q", s.Line, err, c.wantLine)
			}
			if len(ag.Launches()) != c.launches {
				t.Fatalf("launches %d (%+v), want %d", len(ag.Launches()), ag.Launches(), c.launches)
			}
			wantDetached, wantAtLaunch := "", "<no launch>"
			switch {
			case c.launches == 1 && c.pane != "working": // detached before the launch, at the target head
				wantDetached, wantAtLaunch = "base1", "base1"
			case c.launches == 1: // working, forced: launched, never detached
				wantAtLaunch = ""
			}
			if got := f.Detached(dir); got != wantDetached {
				t.Errorf("the integrator worktree detached at %q, want %q", got, wantDetached)
			}
			if atLaunch != wantAtLaunch {
				t.Errorf("at the launch the worktree was at %q, want %q", atLaunch, wantAtLaunch)
			}
		})
	}
}

// A failing detach at an integrator job's start is that start's failure, counted as a failed start is today (a
// failed fact of the start step, its reason naming the worktree): nothing launched, the job not sent.
func TestIntegratorDetachFailureCountsAsAStartFailure(t *testing.T) {
	t.Parallel()
	h, f := seedSched(t, true)
	ctx := context.Background()
	addRecord(t, h, "T-1", nth(event.StepGate, 2), event.KindIntent, event.GateIn{Kind: port.InputLane, Lane: "L-01", Input: "s1"})
	addRecord(t, h, "T-1", nth(event.StepGate, 2), event.KindResult, event.GateOut{Outcome: outGreen, SpecRev: 1,
		Candidate: port.Candidate{Task: "T-1", SHA: "candidate1", Target: "base1", Patch: "same-diff"}})
	p := h.a.p
	mt := *p.folded.loop["T-1"]
	if mt.state != stGreen || len(f.Launches()) != 0 || countStep(t, h, event.StepFailed) != 0 {
		t.Fatalf("precondition: T-1 %s, %d launches, %d failed facts; want green, none, none", mt.state,
			len(f.Launches()), countStep(t, h, event.StepFailed))
	}
	f.SetDetachErr(errors.New("detach boom"))
	fx := withAppCfg(h.a, &Loop{Workflow: WorkflowOf(f), Agents: f, Prompter: f})
	if h.a.job(ctx, p, fx, mt, event.StepReview) {
		t.Fatal("the review job was sent though its start's detach failed")
	}
	if len(f.Launches()) != 0 {
		t.Errorf("%d launches, want none (the detach failed first)", len(f.Launches()))
	}
	h.a.mu.Lock()
	fails := p.folded.loop["T-1"].fails[stepStart+event.StepReview].n
	h.a.mu.Unlock()
	if fails != 1 {
		t.Errorf("the start step's counted failures %d, want 1", fails)
	}
	reason := ""
	for _, r := range readLog(t, h.root) {
		if r.Task == "T-1" && r.Step == event.StepFailed {
			var d event.FactData
			_ = json.Unmarshal(r.Data, &d)
			reason = d.Reason
		}
	}
	want := stepStart + event.StepReview + ": integrator pj-int not started: pj-int's worktree: detach boom"
	if reason != want {
		t.Errorf("the failed fact's reason %q, want %q", reason, want)
	}
}
