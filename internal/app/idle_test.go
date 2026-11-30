package app

import (
	"context"
	"encoding/json"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// idleRefusal is the text obor idle shows while the pipeline is busy (a test fails when it is idle).
func idleRefusal(t *testing.T, a *App, p *proj) string {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	n := p.idleNow(loadCfg(t, p.root))
	if n.ok {
		t.Fatal("idleNow says the pipeline is idle, want a refusal")
	}
	return p.idleText(n, a.opt.Now())
}

// Every condition that keeps the pipeline from being idle is named by its refusal: the task, the review or the agent
// in flight.
func TestIdleRefusalNamesWhatIsInFlight(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		setup func(t *testing.T) (*App, *proj)
		want  string
	}{
		{name: "an open task", want: "NOT IDLE: T-c open (L-01)",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				r.submitted("T-c")
				return r.a, r.p
			}},
		{name: "a merged task on its after-merge steps", want: "NOT IDLE: T-c after-merge steps pending",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				r.submitted("T-c")
				r.merged("T-c")
				return r.a, r.p
			}},
		{name: "a rejected task", want: "NOT IDLE: T-c rejected",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				r.submitted("T-c")
				r.a.record(r.p, event.Record{Task: "T-c", Attempt: 1, Step: event.StepGate, Kind: event.KindResult},
					event.GateOut{Outcome: outGreen, Candidate: port.Candidate{SHA: "cand", Patch: "patch"}})
				r.a.record(r.p, event.Record{Task: "T-c", Attempt: 1, Step: event.StepReview, Kind: event.KindIntent},
					event.Job{Patch: "patch"})
				r.a.record(r.p, event.Record{Task: "T-c", Attempt: 1, Step: verdictStep(wire.MethodReject, "c1"),
					Kind: event.KindResult}, event.VerdictResult{Job: "T-c/1/review", Note: "no"})
				return r.a, r.p
			}},
		{name: "a review request", want: "NOT IDLE: RV-5 review request pending",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				r.mustCall("r1", []string{"T-a"}, "", false)
				return r.a, r.p
			}},
		{name: "a verify", want: "NOT IDLE: RV-5 verify pending",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				r.started()
				r.a.mu.Lock()
				r.p.verifyDue = true
				r.a.mu.Unlock()
				return r.a, r.p
			}},
		{name: "a needs-you", want: "NOT IDLE: T-c needs you (L-03)",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				r.fact("T-c", event.StepNeedsYou, event.FactData{Lane: "L-03", Machine: Machine,
					Reason: "stalled: no work seen"})
				return r.a, r.p
			}},
		{name: "a reviewer's brief", want: "NOT IDLE: pj-rev holds a brief",
			setup: func(t *testing.T) (*App, *proj) {
				r := newReviewRig(t)
				if reply, err := r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1",
					Role: "lead", Agent: "pj-lead"}, To: "pj-rev", Text: "review the wave"}); err != nil ||
					!strings.HasPrefix(reply, "BRIEFED pj-rev") {
					t.Fatalf("brief: %q, %v", reply, err)
				}
				return r.a, r.p
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, p := c.setup(t)
			if got := idleRefusal(t, a, p); got != c.want {
				t.Errorf("idle refusal %q, want %q", got, c.want)
			}
		})
	}
}

// idleRoleRoot is lineRoot's project with the advisor and the researcher configured beside the reviewer: the role
// agents a brief may reach (serve hands the lead and the integrator jobs, a lane's worker a dispatch).
func idleRoleRoot(t *testing.T) string {
	t.Helper()
	root := lineRoot(t)
	cfg := `{"version":2,"project":{"name":"proj","agent_prefix":"pj"},` +
		`"agents":{"roles":{"integrator":"","reviewer":"","advisor":"","researcher":""}}}`
	if err := os.WriteFile(filepath.Join(root, ".obor/config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// idleBriefNow is idleNow of p at its config (under mu).
func idleBriefNow(t *testing.T, a *App, p *proj) idle {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	return p.idleNow(loadCfg(t, p.root))
}

// An open brief to any role agent of the config is work in flight, and its finished brief is an idle end of its own:
// the advisor and the researcher alike (the reviewer's brief is idle_test's row above).
func TestIdleCountsARoleAgentsBrief(t *testing.T) {
	t.Parallel()
	for _, agent := range []string{"pj-advisor", "pj-researcher"} {
		t.Run(agent, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
			a, p := lineApp(t, idleRoleRoot(t), &now)
			if n := idleBriefNow(t, a, p); !n.ok {
				t.Fatalf("precondition: idle %+v before the brief", n)
			}
			if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepBriefed, Kind: event.KindFact},
				event.Message{To: agent, From: "pj-lead", Line: "[obor pj-lead] look at this"}) {
				t.Fatal("the log refused the brief")
			}
			if n := idleBriefNow(t, a, p); n.ok || n.why != agent+" holds a brief" {
				t.Errorf("idle %+v with %s's brief open, want NOT IDLE: %s holds a brief", n, agent, agent)
			}
			seq, ok := a.recordSeq(p, event.Record{Task: event.MsgTask, Step: event.StepMessage, Kind: event.KindFact},
				event.Message{To: "pj-lead", From: "obor", Ends: agent, Line: "[obor] " + agent + " finished"})
			if !ok {
				t.Fatal("the log refused the finished line")
			}
			a.mu.Lock()
			n, open := p.idleOpen(loadCfg(t, p.root))
			a.mu.Unlock()
			if !n.ok || n.end != seq {
				t.Errorf("idle %+v after %s's brief ended at %d, want idle keyed by that end", n, agent, seq)
			}
			if !open {
				t.Errorf("%s's brief end %d is acknowledged, want its own idle line", agent, seq)
			}
		})
	}
}

// The lead and the integrator are handed jobs, so a brief to either is no work in flight.
func TestIdleIgnoresTheLeadAndIntegratorsBriefs(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	a, p := lineApp(t, idleRoleRoot(t), &now)
	for _, agent := range []string{"pj-lead", "pj-int"} {
		if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepBriefed, Kind: event.KindFact},
			event.Message{To: agent, From: "pj-lead", Line: "[obor pj-lead] look at this"}) {
			t.Fatalf("the log refused the brief to %s", agent)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, agent := range []string{"pj-lead", "pj-int"} {
		if p.out.Brief(agent) == nil {
			t.Fatalf("precondition: %s has no open brief", agent)
		}
	}
	if n := p.idleNow(loadCfg(t, p.root)); !n.ok {
		t.Errorf("idle %+v with the lead's and the integrator's briefs open, want idle", n)
	}
}

// A project that never merged or dropped is idle: the last says "no merge yet", and its end is none (0), so no state
// is keyed and no line goes out before the first end.
func TestIdleNowFreshProject(t *testing.T) {
	t.Parallel()
	r := newReviewRigWith(t, false)
	r.a.mu.Lock()
	n := r.p.idleNow(loadCfg(t, r.p.root))
	text := r.p.idleText(n, r.a.opt.Now())
	r.a.mu.Unlock()
	if !n.ok || n.end != 0 || n.last != "no merge yet" {
		t.Fatalf("idle %+v, want idle with no end and last \"no merge yet\"", n)
	}
	if text != "IDLE (last: no merge yet)" {
		t.Errorf("idle text %q, want IDLE (last: no merge yet)", text)
	}
}

// obor idle and obor idle "<why>" both answer with the refusal and what is in flight; the ack attempt records nothing.
func TestIdleCallRefusalNamesWhatIsInFlight(t *testing.T) {
	t.Parallel()
	r := newReviewRig(t)
	r.submitted("T-c")
	env := wire.Envelope{Root: r.p.root, Role: "lead", Agent: "pj-lead"}
	if reply, err := r.a.idleCall(wire.IdleReq{Envelope: env}); err == nil {
		t.Fatalf("obor idle without a call id: %q, want the error", reply)
	}
	env.CallID = "i1"
	if reply, err := r.a.idleCall(wire.IdleReq{Envelope: env}); err != nil || reply != "NOT IDLE: T-c open (L-01)" {
		t.Errorf("obor idle: %q, %v; want the refusal", reply, err)
	}
	env.CallID = "i2"
	if reply, err := r.a.idleCall(wire.IdleReq{Envelope: env, Why: "nothing to dispatch"}); err != nil ||
		reply != "NOT IDLE: T-c open (L-01)" {
		t.Errorf("obor idle <why>: %q, %v; want the refusal", reply, err)
	}
	if r.p.folded.idleAck.Key != 0 || r.p.folded.idleAck.Why != "" {
		t.Errorf("acknowledgement %+v recorded, want none", r.p.folded.idleAck)
	}
}

// A keyless idle.ack names an epoch, no key: it acknowledges nothing, while its call's reply still folds for the
// caller.
func TestKeylessIdleAckAcknowledgesNothing(t *testing.T) {
	t.Parallel()
	p := &proj{folded: newFolded()}
	p.foldRecord(event.Record{Task: event.IdleTask, Step: event.StepIdleAck, Kind: event.KindFact,
		Data: []byte(`{"epoch":9,"why":"old ack","by":"ob-lead","call":"c1","reply":"ACKED idle: old ack"}`)})
	if p.folded.idleAck.Key != 0 || p.folded.idleAck.Why != "" {
		t.Errorf("an old idle record acknowledged %+v; want nothing", p.folded.idleAck)
	}
	if got := p.folded.calls[verdictStep(wire.MethodIdle, "c1")]; got != "ACKED idle: old ack" {
		t.Errorf("the old ack's call reply %q, want the stored reply", got)
	}
}

// The last linked fix merged, the verify owed but not briefed (the reviewer working): no idle line.
// Briefed, the reviewer working: still none. Finished, nothing else in flight: one idle line.
func TestIdleWaitsForTheVerifyBrief(t *testing.T) {
	t.Parallel()
	r := fixRig(t)
	r.working(true) // the reviewer works: the verify is owed, not briefed
	r.merged("T-a")
	r.merged("T-b")
	r.afterStepsDone("T-a")
	r.afterStepsDone("T-b")
	if !r.idleOK() {
		t.Fatal("precondition: the merged fixes before a verify pass are idle")
	}
	// The first pass starts the window; the one past it would post the line without the owed verify.
	r.idlePass()
	if lines := r.idlePosts(); len(lines) != 0 || r.idleOK() {
		t.Fatalf("idle lines %q on the first pass (idle %t), want none, the verify owed", lines, r.idleOK())
	}
	r.now = r.now.Add(2 * idleSettle)
	r.idlePass()
	if lines := r.idlePosts(); len(lines) != 0 {
		t.Errorf("idle lines %q while the verify is owed, want none", lines)
	}

	r.working(false)
	r.idlePass()
	if n := len(verifyBriefs(t, r.p.root)); n != 1 || r.idleOK() {
		t.Fatalf("precondition: %d verify briefs (idle %t), want one, in flight", n, r.idleOK())
	}
	r.now = r.now.Add(2 * idleSettle)
	r.idlePass()
	if lines := r.idlePosts(); len(lines) != 0 {
		t.Errorf("idle lines %q while the verify is briefed, want none", lines)
	}

	r.finish()
	r.idleSettled()
	lines := r.idlePosts()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "[obor] idle: nothing in flight") {
		t.Errorf("idle lines %q after the verify finished, want one", lines)
	}
	r.idlePass()
	if n := len(r.idlePosts()); n != 1 {
		t.Errorf("%d idle lines after another pass, want the one", n)
	}
}

// The review force-closed under a verify that did not finish: the pass finds it closed (its
// review.closed fact), owes no verify, lines nothing of it, and the one idle line comes out; later passes add none.
func TestIdleClosedRoundStopsCounting(t *testing.T) {
	t.Parallel()
	r := briefedVerify(t)
	r.afterStepsDone("T-a")
	r.afterStepsDone("T-b")
	r.stop("s1", "overloaded", "API overloaded")
	r.working(false)
	owed := func() bool { // the pass's verify read, the rule's action not run
		r.a.verifyRead(context.Background(), r.p, withAppCfg(r.a, &Loop{Workflow: WorkflowOf(r.git), Agents: r.agents}))
		r.a.mu.Lock()
		defer r.a.mu.Unlock()
		return r.p.verifyDue
	}
	if !owed() {
		t.Fatal("precondition: the verify that did not finish is not owed")
	}
	r.closedBy("RV-5", "RV-5 closed · 2222222 · approved · forced")
	if owed() {
		t.Error("a closed review owes a verify")
	}
	r.idleSettled()
	if lines := r.idlePosts(); len(lines) != 1 {
		t.Fatalf("idle lines %q after the closed round, want one", lines)
	}
	r.idlePass()
	if n, l := len(r.idlePosts()), r.verifyLines(); n != 1 || len(l) != 0 || len(verifyBriefs(t, r.p.root)) != 1 {
		t.Errorf("%d idle lines, verify lines %q, %d verify briefs after another pass; want the one, none, the first",
			n, l, len(verifyBriefs(t, r.p.root)))
	}
}

// lastFinished is the log's newest finished line (a message fact with Ends), its seq and time.
func lastFinished(t *testing.T, root string) (seq int64, at time.Time) {
	t.Helper()
	for _, rec := range readLog(t, root) {
		var m event.Message
		if rec.Task == event.MsgTask && rec.Step == event.StepMessage && json.Unmarshal(rec.Data, &m) == nil && m.Ends != "" {
			seq, at = rec.Seq, event.RecordTime(rec)
		}
	}
	if seq == 0 {
		t.Fatal("no finished line in the log")
	}
	return seq, at
}

// A merge, then an hour-long verify: the idle state is keyed by the verify's finished line, not the merge, so
// its age counts from the verify's end and the acknowledgement of the merge's state does not cover it.
func TestIdleKeyIsTheVerifyEnd(t *testing.T) {
	t.Parallel()
	r := fixRig(t)
	r.merged("T-a")
	r.merged("T-b")
	r.afterStepsDone("T-a")
	r.afterStepsDone("T-b")
	if !r.idleOK() {
		t.Fatal("precondition: the merged fixes before a verify pass are idle")
	}
	// The lead acknowledges the state the merges left, before the verify is in flight.
	if got, err := r.a.idleCall(wire.IdleReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "i1", Role: "lead",
		Agent: "pj-lead"}, Why: "the fixes are in"}); err != nil || got != "ACKED idle: the fixes are in" {
		t.Fatalf("obor idle: %q, %v", got, err)
	}
	r.working(true) // the reviewer works: the verify is owed, not briefed
	r.idlePass()
	if r.idleOK() || len(verifyBriefs(t, r.p.root)) != 0 {
		t.Fatalf("precondition: idle %t, %d verify briefs; want the verify owed, not briefed", r.idleOK(),
			len(verifyBriefs(t, r.p.root)))
	}
	r.now = r.now.Add(time.Hour) // the verify runs an hour
	r.working(false)
	r.idlePass()
	if n := len(verifyBriefs(t, r.p.root)); n != 1 {
		t.Fatalf("precondition: %d verify briefs, want one", n)
	}
	r.now = r.now.Add(time.Hour)
	r.finish()
	r.idlePass() // the verify rule's pass reads the finished verify: nothing owed (the idle window starts)
	if !r.idleOK() {
		t.Fatal("precondition: the verify finished, nothing in flight, not idle")
	}
	finished, at := lastFinished(t, r.p.root)
	r.idleSettled()
	if lines := r.idlePosts(); len(lines) != 1 || !strings.HasPrefix(lines[0], "[obor] idle: nothing in flight") {
		t.Fatalf("idle lines %q after the verify, want one: the merge's acknowledgement does not cover its end", lines)
	}
	if _, did := r.p.folded.did[event.Of{Kind: ruleIdle, Seq: finished}]; !did {
		t.Errorf("the idle line is not keyed by the finished record %d", finished)
	}
	if st := r.a.Status().Project.Idle; st == nil || st.Since != at.Unix() || st.Acked {
		t.Errorf("status idle %+v, want since the finished record (%d) and not acknowledged", st, at.Unix())
	}
}

// A review request ended by a failed --after task is an idle end of its own: that end is kept from setting
// the on-merge marker (reviewEnd), but idle reads its own (reviewIdleEnd), so the key and age count from the request's
// end (12:10), not from the task's drop (12:00). A --rm and a firing are ends of both markers.
func TestIdleKeyIsTheRequestEnd(t *testing.T) {
	t.Parallel()
	r := newReviewRig(t)
	r.submitted("T-b")
	r.mustCall("r1", []string{"T-b"}, "", false)
	if q := r.p.folded.review; q == nil || len(q.after) != 1 {
		t.Fatalf("precondition: no request waiting on T-b: %+v", q)
	}
	dropped := r.now
	r.dropped("T-b")
	r.now = r.now.Add(10 * time.Minute)
	r.pass()
	if r.p.folded.review != nil {
		t.Fatal("precondition: the request is still open")
	}
	end, at := lastFact(t, r.p.root, event.MsgTask, event.StepMessage)
	if !at.Equal(r.now) {
		t.Fatalf("precondition: the request ended at %v, want %v", at, r.now)
	}
	r.a.mu.Lock()
	n := r.p.idleNow(loadCfg(t, r.p.root))
	marker := r.p.folded.reviewEnd.seq
	r.a.mu.Unlock()
	if !n.ok || n.end != end || !n.at.Equal(at) || n.last != "T-b dropped: superseded" {
		t.Errorf("idle %+v, want key %d at %v (the request's end, not the drop at %v), last T-b dropped: superseded",
			n, end, at, dropped)
	}
	if marker != 0 {
		t.Errorf("the failed end set the on-merge marker (seq %d), want it unset (T-906)", marker)
	}

	// a --rm ends the request too, and is the marker's end as before
	r.mustCall("r2", nil, "", false)
	r.now = r.now.Add(time.Minute)
	r.mustCall("rm2", nil, "", true)
	rm, _ := lastFact(t, r.p.root, event.ReviewTask, event.StepReviewRm)
	r.a.mu.Lock()
	idleSeq, marker := r.p.folded.reviewIdleEnd.seq, r.p.folded.reviewEnd.seq
	r.a.mu.Unlock()
	if idleSeq != rm || marker != rm {
		t.Errorf("after the --rm: idle end %d, on-merge marker %d; want both %d", idleSeq, marker, rm)
	}

	// a firing ends it for both as well
	r.mustCall("r3", nil, "", false)
	r.now = r.now.Add(time.Minute)
	r.pass()
	fire, _ := lastFact(t, r.p.root, event.ReviewTask, event.StepReviewFire)
	r.a.mu.Lock()
	idleSeq, marker = r.p.folded.reviewIdleEnd.seq, r.p.folded.reviewEnd.seq
	r.a.mu.Unlock()
	if idleSeq != fire || marker != fire {
		t.Errorf("after the firing: idle end %d, on-merge marker %d; want both %d", idleSeq, marker, fire)
	}
}

// lastFact is the seq and time of the newest record of task at step (a test fails when there is none).
func lastFact(t *testing.T, root, task, step string) (int64, time.Time) {
	t.Helper()
	var seq int64
	var at time.Time
	for _, rec := range readLog(t, root) {
		if rec.Task == task && rec.Step == step {
			seq, at = rec.Seq, event.RecordTime(rec)
		}
	}
	if seq == 0 {
		t.Fatalf("no %s %s record in the log", task, step)
	}
	return seq, at
}

// With no work after it, the state is keyed as before: the merge (or the drop), and a merge's last after-merge
// step once that is newer. `last` names the last merge or drop.
func TestIdleKeyIsTheNewestEnd(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		last string
		// setup records the ends and returns the newest one's seq and time.
		setup func(r *reviewRig) (int64, time.Time)
	}{
		{name: "a merge with nothing after: the merge", last: "T-a merged (outside obor serve)",
			setup: func(r *reviewRig) (int64, time.Time) {
				r.submitted("T-a")
				seq, _ := r.a.recordSeq(r.p, event.Record{Task: "T-a", Attempt: 1, Step: event.StepMerged, Kind: event.KindFact},
					event.MergedData{Outside: true})
				return seq, r.now
			}},
		{name: "a drop: the drop", last: "T-a dropped: superseded",
			setup: func(r *reviewRig) (int64, time.Time) {
				r.submitted("T-a")
				seq, _ := r.a.recordSeq(r.p, event.Record{Task: "T-a", Attempt: 1, Step: event.StepDropped, Kind: event.KindFact},
					event.FactData{Reason: "superseded"})
				return seq, r.now
			}},
		{name: "a merge's last after-merge step: that step", last: "T-a merged ccccccc",
			setup: func(r *reviewRig) (int64, time.Time) {
				r.submitted("T-a")
				r.merged("T-a")
				r.now = r.now.Add(time.Minute)
				r.a.recordSeq(r.p, event.Record{Task: "T-a", Attempt: 1, Step: event.StepAfterMerge, Kind: event.KindResult}, nil)
				r.now = r.now.Add(time.Minute)
				seq, _ := r.a.recordSeq(r.p, event.Record{Task: "T-a", Attempt: 1, Step: event.StepStop, Kind: event.KindResult}, nil)
				return seq, r.now
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newReviewRig(t)
			want, at := c.setup(r)
			r.a.mu.Lock()
			n := r.p.idleNow(loadCfg(t, r.p.root))
			r.a.mu.Unlock()
			if !n.ok || n.end != want || !n.at.Equal(at) || n.last != c.last {
				t.Errorf("idle %+v, want key %d at %v with last %q", n, want, at, c.last)
			}
		})
	}
}

// An effect's durable sequence and time must identify the same idle epoch live
// and after replay. Use do, rather than injecting a result through record.
func TestEffectResultIdleEpochMatchesReplay(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	addRecord(t, h, "T-1", event.StepSubmitted, event.KindFact, event.Submit{Lane: "L-01"})
	addRecord(t, h, "T-1", event.StepMerged, event.KindFact, event.MergedData{Head: "abcdef0"})
	p := h.proj()
	for _, step := range afterSteps {
		h.now = h.now.Add(time.Minute)
		_, err := h.a.do(context.Background(), p, event.Intent{Key: event.Key{Task: "T-1", Attempt: 1, Step: step}},
			func(context.Context) (any, error) { return "done", nil })
		if err != nil {
			t.Fatal(err)
		}
	}
	live := p.idleNow(loadCfg(t, p.root))
	replayed := reloadProj(t, h).idleNow(loadCfg(t, h.root))
	if !live.ok || live.end != replayed.end || !live.at.Equal(replayed.at) {
		t.Fatalf("live idle %+v, replayed %+v; want the same final effect's epoch", live, replayed)
	}
}
