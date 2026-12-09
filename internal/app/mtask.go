// mtask.go: folding the merge loop's records into per-task state (mtask) and its accessors.
package app

import (
	"encoding/json"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"slices"
)

// foldLoop folds r into p's merge-loop tasks.
func (p *proj) foldLoop(r event.Record) {
	mt := p.folded.loop[r.Task]
	if r.Kind == event.KindFact && r.Step == event.StepDispatched {
		p.foldDispatch(r)
		return
	}
	if r.Kind == event.KindFact && r.Step == event.StepWaiting && r.Task != event.MsgTask {
		p.foldWaiting(r)
		return
	}
	// A dropped fact is terminal for the task whatever attempt it names (a submission decided
	// before the drop may record the next attempt first): live fold and replay end the task, and every later record of
	// it (submitted, a step result, a verdict) is ignored; only a new dispatch reopens it. A drop of a task the fold
	// does not know is the task's outcome too: a spec stored and never dispatched (its rev recorded: a dropped
	// task carries the rev, which every outcome reader sees as any drop; a spec.set of a later rev revives it,
	// foldSpecSet), or a task whose records the nightly prune deleted but this fact, whatever its rev.
	if r.Kind == event.KindFact && r.Step == event.StepDropped {
		if mt == nil {
			mt = &mtask{task: r.Task, attempt: r.Attempt, droppedRev: r.Fact().Rev}
			p.folded.loop[r.Task] = mt
		}
		if mt != nil {
			mt.unblock()
			mt.state, mt.dropped, mt.droppedSeq, mt.endedAt = stDropped, r.Fact().Reason, r.Seq, event.RecordTime(r)
		}
		return
	}
	// Fact dropping is the drop's decision on a task holding a lane, whatever attempt it names (as dropped):
	// its steps (the worker's stop, lane.free) run under the task's attempt, then fact dropped ends it.
	if r.Kind == event.KindFact && r.Step == event.StepDropping {
		if mt != nil && mt.state != stDropped {
			mt.foldDropping(r)
		}
		return
	}
	if r.Kind == event.KindFact && r.Step == event.StepSubmitted {
		var d event.Submit
		_ = json.Unmarshal(r.Data, &d)
		next := &mtask{task: r.Task, lane: d.Lane, agent: d.Agent, attempt: r.Attempt, state: stSubmitted,
			report: d.Report}
		if mt != nil {
			// The worker's spec rev outlives its attempt; a drive stays one.
			next.sendbacks, next.specRev, next.drive = mt.sendbacks, mt.specRev, mt.drive
			next.dispSeq = mt.dispSeq // the lane's current task is its newest dispatch's
			// The dispatch's identity outlives the submission: a move after a red gate or a sendback redoes the
			// task on its branch and target with the type it runs.
			next.disp, next.at = mt.disp, mt.at
		}
		p.folded.loop[r.Task] = next
		return
	}
	// A merged fact of a task the fold does not know is a task the nightly prune kept only this fact of: it
	// makes the task, merged at the fact's attempt, its after-merge steps done (as a merge outside the app's).
	if r.Kind == event.KindFact && r.Step == event.StepMerged && mt == nil {
		mt = &mtask{task: r.Task, attempt: r.Attempt, after: len(afterSteps)}
		p.folded.loop[r.Task] = mt
	}
	if mt == nil || r.Attempt != mt.attempt || mt.state == stDropped {
		return // another attempt's record, or the task is dropped
	}
	step, n := event.StepN(r.Step)
	switch r.Kind {
	case event.KindFact:
		switch r.Step {
		case event.StepKept:
			if mt.accepted != "" && mt.accepted == mt.cand.Patch { // a green gate of a new spec rev ended the accept
				mt.state = stAccepted
			}
		case event.StepSendback:
			var d event.Note
			_ = json.Unmarshal(r.Data, &d)
			mt.sendback(d.Note)
		case event.StepMoved:
			mt.state = stMoved
		case event.StepMerged:
			var d event.MergedData
			_ = json.Unmarshal(r.Data, &d)
			mt.unblock()
			mt.state = stMerged
			mt.head, mt.mergedSeq, mt.endedAt = d.Head, r.Seq, event.RecordTime(r)
			if d.Outside {
				mt.after = len(afterSteps)
			}
		case event.StepFailed:
			if mt.fails == nil {
				mt.fails = map[string]failure{}
			}
			f := mt.fails[r.Fact().Step]
			f.n, f.at, f.why = f.n+1, event.RecordTime(r), r.Fact().Reason
			mt.fails[r.Fact().Step] = f
		case event.StepNeedsYou:
			if r.Fact().Merge {
				mt.block(block{fact: r})
			}
		case event.StepSpecSeen:
			if rev := r.Fact().Rev; rev > mt.specRev { // the newer rev task_done's refusal showed the worker
				mt.specRev = rev
			}
		case event.StepRefetched:
			// The worker fetched its open job again: the needs-you a failed delivery to it raised, recorded after its
			// first delivery, ends here. Its line is settled by foldMsg (settles), as a first delivery's is.
			mt.settleDelivery(r)
		case event.StepDelivered:
			// The worker took its job: the needs-you a failed delivery to it raised (its wake refused, its job not
			// fetched in time) is settled. A start's or a gate's failure is not the worker's delivery and stays.
			mt.settleDelivery(r)
			if rev := r.Fact().Rev; rev > 0 {
				mt.specRev = rev
			}
			switch job := r.Fact().Job; {
			case mt.is(stDispatched) && mt.work != "" && job == JobID(event.Key{Task: mt.task, Attempt: mt.attempt, Step: mt.work}):
				mt.state = stWorking
			case mt.job != "" && job == JobID(mt.jobKey()):
				mt.delivered = true
			}
		case event.StepLost:
			if mt.job != "" && r.Fact().Job == JobID(mt.jobKey()) && (mt.is(stAwaiting) || mt.is(stResolving)) {
				mt.state = mt.jobState(false)
				mt.lost++
			}
		case event.StepUnblocked:
			mt.resumed(r.Fact())
		}
	case event.KindIntent:
		switch step {
		case event.StepGate:
			var d event.GateIn
			_ = json.Unmarshal(r.Data, &d)
			mt.kind = d.Kind
		case event.StepReview, event.StepResolve:
			var d event.Job
			_ = json.Unmarshal(r.Data, &d)
			mt.job, mt.patch, mt.delivered = r.Step, d.Patch, false
			if step == event.StepReview {
				mt.reviews, mt.state = n, stAwaiting
			} else {
				mt.resolves, mt.state = n, stResolving
			}
		case event.StepFix:
			mt.fixed, mt.fixes = true, n
		case event.StepWork:
			mt.work, mt.works = r.Step, n
		}
	case event.KindResult:
		if method, _ := verdictMethod(r.Step); method != "" {
			var v event.VerdictResult
			_ = json.Unmarshal(r.Data, &v)
			if mt.onHold() && mt.job != "" && v.Job == JobID(mt.jobKey()) {
				mt.unblock() // a verdict on a held (or late) job ends the needs-you
				mt.state = mt.jobState(true)
			}
			prev := mt.state
			mt.verdict(method, v)
			if prev != stRejected && mt.state == stRejected {
				mt.rejectedSeq = r.Seq
			}
			return
		}
		var g event.GateOut
		_ = json.Unmarshal(r.Data, &g)
		switch step {
		case event.StepSubmit:
			var d event.SubmitOut
			_ = json.Unmarshal(r.Data, &d)
			mt.submits, mt.input = n, d.SHA
			if d.Refused != "" {
				mt.block(block{cause: causeGate, why: "submit: " + d.Refused})
			}
		case event.StepGate:
			mt.gates, mt.line, mt.mismatch = n, g.Line, g.Mismatch
			switch g.Outcome {
			case outGreen:
				if g.SpecRev != mt.gateRev {
					mt.accepted = "" // the accept was of another spec rev: review again
				}
				mt.cand, mt.gateRev, mt.state = g.Candidate, g.SpecRev, stGreen
				// A lane or resolved merge the slot compiled is tested in the lane next; a moved one is not (row
				// 32). A gate of a candidate without a Base ran the checks itself: green as it folded then.
				if g.Candidate.Base != "" && mt.kind != port.InputMoved {
					mt.state = stCandidate
				}
			case outRed:
				mt.state = stRed
			case outConflict:
				mt.state = stConflict
			default:
				mt.block(block{cause: causeGate, why: "gate: " + g.Line})
			}
		case event.StepTest:
			var d event.TestOut
			_ = json.Unmarshal(r.Data, &d)
			mt.tests, mt.line = n, d.Line
			switch d.Outcome {
			case outGreen:
				mt.state, mt.tested = stGreen, d.Checks
			case outRed:
				mt.state = stRed
			default:
				mt.block(block{cause: causeGate, why: "test: " + d.Line})
			}
		case event.StepSync:
			var d syncOut
			_ = json.Unmarshal(r.Data, &d)
			mt.synced = &d
		case event.StepPrepare:
			var d event.PrepareOut
			_ = json.Unmarshal(r.Data, &d)
			mt.prepares, mt.base = n, d.Base
			if d.Refused != "" {
				mt.refused = "lane: " + d.Refused
			} else if mt.drive && mt.is(stDispatched) && d.Base != "" {
				mt.state = stDriving // a new drive: the lane is the owner's now
			}
		case event.StepWorkerStop:
			mt.foldStop(n, r.Data)
		case event.StepFree:
			mt.foldFree(n, r.Data)
		case event.StepStartWork:
			var d event.StartOut
			_ = json.Unmarshal(r.Data, &d)
			mt.starts, mt.started = n, d.Refused == ""
			if d.Refused != "" {
				mt.refused = "start: " + d.Refused
			} else {
				mt.startAt = event.RecordTime(r)
			}
		case event.StepPublish:
			mt.pubs, mt.line = n, g.Line
			switch g.Outcome {
			case outMerged:
				mt.state = stPublished
			case outMoved:
				mt.state = stMoved
			case outPending:
				mt.state = stPending
			default:
				mt.block(block{cause: causePublish, why: "publish: " + g.Line})
			}
		default:
			if i := slices.Index(afterSteps, r.Step); i >= 0 {
				mt.after = max(mt.after, i+1)
				if r.Seq > mt.afterSeq { // the last after-merge step (the idle key once it is the newest end)
					mt.afterSeq, mt.afterAt = r.Seq, event.RecordTime(r)
				}
			}
		}
	}
}

// The outcomes in a gate's or a publish's result (event.GateOut).
const (
	outGreen    = "green"
	outRed      = "red"
	outConflict = "conflict"
	outFail     = "fail"
	outMerged   = "merged"
	outMoved    = "moved"
	outHold     = "hold"
	outPending  = "pending"
)

// ended: the task is over (the nightly prune, its logs' end): dropped, or merged with its after-merge steps done. A
// rejected task is not ended (the owner still owes it a drop), nor is a merged one still running its steps.
func (mt *mtask) ended() bool {
	return mt.state == stDropped || mt.state == stMerged && mt.after >= len(afterSteps)
}

// endSeq is the seq of the record that ended mt (0: open).
func (mt *mtask) endSeq() int64 {
	switch mt.state {
	case stMerged:
		return mt.mergedSeq
	case stDropped:
		return mt.droppedSeq
	case stRejected:
		return mt.rejectedSeq
	}
	return 0
}

// taskEnded: the fold has the task ended now (mtask.ended); a task it does not know is not ended (its logs are
// nobody's to remove).
func (p *proj) taskEnded(task string) bool {
	mt := p.folded.loop[task]
	return mt != nil && mt.ended()
}

// sendback starts the next attempt: the worker fixes what note says.
func (mt *mtask) sendback(note string) {
	mt.sendbacks++
	mt.next(note)
}

// next starts mt's next attempt on its worker, the one point every sendback (a red gate's, the integrator's, the
// lead's) starts it: working, lane.sync merges the target into its lane (row 24a), then the fix job (note its text)
// is sent. A drive goes back to its owner, never to a worker, and syncs nothing.
func (mt *mtask) next(note string) {
	mt.attempt++
	mt.attemptVars = attemptVars{line: note, sync: !mt.drive}
	mt.state = stWorking
	if mt.drive {
		mt.state = stDriving
	}
}

// jobKey is the key of the attempt's last integrator job.
func (mt *mtask) jobKey() event.Key {
	return event.Key{Task: mt.task, Attempt: mt.attempt, Step: mt.job}
}

// openJob: the attempt's last integrator job is open, the one a verdict answers (docs/state-model.md "Jobs"): it is
// out (awaiting-accept, resolving), also while a block pauses it (a closed block ended it). A verdict result, job.lost,
// unblocked{reprompt|regate} and a sendback close it, as each moves the phase on; unblocked{retry} keeps the phase.
func (mt *mtask) openJob() bool {
	return mt.job != "" && len(states[mt.state].verdicts) > 0 && !mt.needs.closed()
}

// jobState is the state of the attempt's last job: out (open), or due to be sent.
func (mt *mtask) jobState(open bool) string {
	if base, _ := event.StepN(mt.job); base == event.StepResolve {
		if open {
			return stResolving
		}
		return stConflict
	}
	if open {
		return stAwaiting
	}
	return stGreen
}

// settleDelivery ends the needs-you a failed delivery to mt's worker raised when r (a delivered or a refetched fact)
// names its open job: its wake refused or its job not fetched in time. A start's or a gate's failure is not the
// worker's delivery and stays.
func (mt *mtask) settleDelivery(r event.Record) {
	if k, ok := mt.workerJob(); ok && JobID(k) == r.Fact().Job && mt.needs.failedDelivery() {
		mt.unblock()
		mt.fails = nil
	}
}

// resumed folds obor resume's d: the block ends, and the failure counts with it; the task goes to resumeTarget's phase
// (reprompt: the job anew under its next key; retry: the paused phase's pending step again; regate: the gate or the
// publish again). A dispatch's refused step runs again under its next key, as do a refused worker.stop and a dropping
// task's refused lane.free; an undelivered job is sent anew.
func (mt *mtask) resumed(d event.FactData) {
	mt.unblock()
	mt.fails, mt.lost = nil, 0
	if d.Note != "" { // the integrator's next job carries it (decisionText)
		mt.decision = "Lead's decision (obor resume, " + Dash(d.Cause) + "): " + d.Note
		switch d.Cause {
		case event.CauseHeld:
			mt.decision = "Lead's decision on your hold: " + d.Note
		}
	}
	mt.state = mt.resumeTarget(d.Reason, d.Cause)
	if mt.state == stSubmitted && d.Reason != wire.ResumeRetry {
		mt.input = "" // the lane may have moved on: submit it again
	}
	if d.Cause == causeStop { // a refused worker.stop runs again under its next key
		mt.halt.retry()
	}
	if mt.state == stDropping { // a refused lane.free too
		mt.refused = ""
	}
	if mt.state == stDispatched {
		mt.refused = ""
		if d.Cause == causeUndelivered {
			mt.work = ""
		}
	}
	if mt.state == stWorking && mt.work == "" && d.Cause == causeUndelivered {
		mt.fixed = false // the fix job sent anew as fix.N
	}
}

// gateState is the state that runs a gate of kind.
func gateState(kind string) string {
	switch kind {
	case port.InputResolved:
		return stResolved
	case port.InputMoved:
		return stMoved
	}
	return stSubmitted
}

// verdict folds the integrator's verdict on the task's open job (its state's verdicts), or the lead's sendback
// (v.Lead); one that no longer fits the state changes nothing.
func (mt *mtask) verdict(method string, v event.VerdictResult) {
	if method == wire.MethodSendback && v.Lead {
		if mt.is(stGreen) || mt.is(stAwaiting) || mt.is(stResolving) || mt.onHold() {
			// The lead's sendback starts the next attempt but does not count toward K: K counts the gate's and the
			// integrator's sendbacks.
			mt.unblock()
			mt.next(v.Note)
		}
		return
	}
	if mt.paused() {
		return // the owner decides first: a verdict on a held job ended the block already (foldLoop)
	}
	for _, r := range states[mt.state].verdicts {
		if r.method == method {
			r.fold(mt, v)
			return
		}
	}
}

// loopTasks is p's merge-loop tasks by task name (under mu): a choice of the first, oldest or any one of them ranges
// over this, never over the map, so it never depends on Go's map order (the oldest job is by intent seq).
func (p *proj) loopTasks() []string {
	out := make([]string, 0, len(p.folded.loop))
	for task := range p.folded.loop {
		out = append(out, task)
	}
	slices.Sort(out)
	return out
}

// awaitsTaskDone: mt's attempt is its worker's and no task_done submitted it yet: dispatched, working (the work job or
// a fix job), also while a needs-you holds either.
func (mt *mtask) awaitsTaskDone() bool {
	return mt.state == stDispatched || mt.state == stWorking
}

// inLoop: mt (nil: none) is submitted and not ended: the merge loop holds it (gate, review, publish, a needs-you of
// those), not its worker. Merged or dropped while a lane still holds the task, the lane's watchdog is back.
// A drive is in the loop too: no watchdog watches the owner's agent.
func (mt *mtask) inLoop() bool {
	return mt != nil && !mt.awaitsTaskDone() && mt.state != stMerged && mt.state != stDropped
}
