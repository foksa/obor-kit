package event

import (
	"strconv"
	"strings"
)

// The steps a record names (Record.Step) and the task keys of the project-level facts (Record.Task). The comment of
// each says which kind of record it is and what its data is; the data types of the merge loop's own steps are
// package app's.

// Task keys of the project's own records: a needs-you or a fact of the project, not of a task.
const (
	// DiskTask is the task key of a project's low-disk needs-you: the project's, not a task's.
	DiskTask = "disk"
	// WatchTask is the task key of a project's watch facts.
	WatchTask = "watch"
	// NightlyTask is the task key of a project's nightly full check: its steps and its needs-you, the project's.
	NightlyTask = "nightly"
	// PauseTask is the task key of a project's pause facts.
	PauseTask = "pause"
	// LoopTask is the task key of a project's loop error: a needs-you of the project, not of a task.
	LoopTask = "loop"
	// ReviewTask is the task key of a project's review requests and of a failed start's needs-you.
	ReviewTask = "review"
	// MsgTask is the task key of a project's lines: their facts, deliveries and needs-you.
	MsgTask = "msg"
	// ServeTask is the task key of a failed self-restart's needs-you: the project's serve, not a task's.
	ServeTask = "serve"
	// ConfigTask is the task key of the owner's setup edits (obor web).
	ConfigTask = "config"
	// PruneTask is the task key of the facts of obor prune runs (data: Pruned).
	PruneTask = "prune"
	// IdleTask is the task key of the lead's acknowledgement of the project's idle state.
	IdleTask = "idle"
	// PromptTask is the task key of the owner's own acts on an agent's pane: a prompt typed there, an answer at its
	// dialog (obor prompt, obor answer, obor web), a start of the stopped agent (obor web).
	PromptTask = "prompt"
	// RuleTask is the task key of the needs-you of a rule whose action failed ruleFails passes in a row.
	RuleTask = "rule"
	// VersionTask is the task key of the versions of the tools obor drives (the agent CLIs, the terminal): the
	// project's facts, one per change (internal/app/versions.go).
	VersionTask = "version"
	// TrustTask is the task key of the needs-you of an agent start held by a "Trust this folder?" dialog: one per
	// pane (its data's Pane), ended by a resumed fact naming the pane.
	TrustTask = "trust"
	// LaneTaskPrefix is the prefix of a configured lane's missing-worktree needs-you key: LaneTaskPrefix+lane. It is
	// the project's, not a task's: serve could not add the lane's worktree or run its setup.
	LaneTaskPrefix = "lane:"
	// InterruptTask is the task key of a project's interrupt facts: the owner's or the web's end of an agent's turn
	// (data: Interrupted).
	InterruptTask = "interrupt"
)

// ProjectKey is task a key of the project's own needs-you facts (the merge loop's, the nightly's, the lines', the
// disk's, the review requests', a failed self-restart's, a failing rule's, the config rewrite's, an interrupt's), not
// a task id.
func ProjectKey(task string) bool {
	switch task {
	case LoopTask, NightlyTask, MsgTask, DiskTask, ReviewTask, ServeTask, RuleTask, ConfigTask, TrustTask,
		PruneTask, InterruptTask:
		return true
	}
	return strings.HasPrefix(task, LaneTaskPrefix)
}

// StepAnswered is the fact of an answer (task MsgTask; data: Message, Task the task whose question it ends).
const StepAnswered = "answered"

// StepAgentWaiting is the fact of an agent blocked at a dialog waiting on the owner's input (task MsgTask;
// data: Waiting).
const StepAgentWaiting = "agent.waiting"

// StepAgentWaitingEnded is the fact that ends an agent's wait (task MsgTask; data: Waiting): the agent's pane left
// its blocked dialog, or the pane went.
const StepAgentWaitingEnded = "agent.waiting.ended"

// StepHookWait is the fact of a wait on the owner that an agent's own hook reported (task MsgTask; data: HookWait): the
// agent's open one from here, in place of an open one before it.
const StepHookWait = "hook.wait"

// StepHookWaitEnded is the fact that ends an agent's open hook wait (task MsgTask; data: HookWait, Agent, Session and ID
// alone): its hook reported the end or a turn event, or its pane ended it.
const StepHookWaitEnded = "hook.wait.ended"

// StepNeedsNoted is the fact of the outcome of a needs-you's delayed dialog note, one per occurrence (task MsgTask;
// data: NeedsNoted): no line, no needs-you; replay reads it to know which occurrence's note was consumed and whether
// one was shown.
const StepNeedsNoted = "needs.noted"

// StepBlockedNoted is the fact of the outcome of a blocked agent's note (rule blocked), one per wait (task MsgTask;
// data: BlockedNoted): no line; replay reads the ones not ended, so a note shown before a restart stays the wait's
// while its pane is still blocked and is withdrawn once that wait ends.
const StepBlockedNoted = "blocked.noted"

// StepBlockedNotedEnded is the fact that ends a blocked agent's noted wait (task MsgTask; data: BlockedNoted, Agent
// and Since alone): its pane left the dialog or went, its shown note withdrawn.
const StepBlockedNotedEnded = "blocked.noted.ended"

// The dispatch's steps.
const (
	StepDispatched = "dispatch" // fact: the request passed its refusals (data: Dispatch)
	// StepWaiting is a dispatch that waits for its After tasks to merge (data: Dispatch; its task the waiting task).
	StepWaiting   = "waiting"
	StepPrepare   = "lane.prepare" // intent/result (G), lane.prepare.N after a refusal: port.PrepareInput → PrepareOut
	StepStartWork = "agent.start"  // intent/result (S), agent.start.N after a refusal: Start → StartOut
	StepWork      = "work"         // prompt intent (P), work.N after obor resume: the worker's job
	// StepWorkerStop is the merge loop's stop of a task's worker before the step that needs its lane: a move's
	// (before the redo's lane.prepare) or a drop's (before lane.free).
	// intent/result (S), worker.stop.N after a refusal obor resume retries: Stop → stopOut.
	StepWorkerStop = "worker.stop"
)

// A drop of a task that holds a lane: the decision, then its steps, then fact dropped.
const (
	StepDropping = "dropping"  // fact: obor drop decided on a task holding a lane (data: dropData): stop, free, dropped
	StepFree     = "lane.free" // intent/result (G), lane.free.N after a refusal: a dropping task's lane given back → freeOut
)

const (
	StepWatch   = "watch"   // fact: the lead watches a set of tasks' merges (data: WatchData)
	StepUnwatch = "unwatch" // fact: obor watch --rm ended it (data: WatchData)
)

// StepNightly is the nightly full check's intent/result (G), one key a day: nightly.<YYYY-MM-DD> → NightlyOut.
const StepNightly = "nightly"

// StepPruned is the fact of an obor prune run that deleted something (task PruneTask; data: Pruned).
const StepPruned = "pruned"

// StepConfigSet is the fact of a setup edit serve wrote and committed (task ConfigTask; data: ConfigSet).
const StepConfigSet = "config.set"

const (
	StepPaused   = "paused"   // fact: the project is paused (data: Pause)
	StepUnpaused = "unpaused" // fact: obor pause --clear ended it (data: Pause, the call's)
)

// The merge loop's steps (the integrator's jobs: StepReview, StepResolve; its verdicts: <method>.<call id>).
const (
	StepSubmitted  = "submitted"    // fact: the worker's task_done submits the task (data: Submit, its report)
	StepSubmit     = "submit"       // intent/result (G), submit.N: the lane's commit pinned → SubmitOut
	StepGate       = "gate"         // intent/result (G), gate.N within an attempt: the slot's merge and compile, GateIn → GateOut
	StepTest       = "test"         // intent/result (G), test.N: the class's checks in the lane, TestIn → TestOut
	StepKept       = "accept.kept"  // fact: the re-gated patch is the one accepted
	StepSendback   = "sendback"     // fact: the gate is red, back to the worker (data: Note)
	StepFix        = "fix"          // prompt intent (P) of the new attempt: the worker's fix job (data: Note)
	StepSync       = "lane.sync"    // intent/result (G), once per fix attempt before its fix job: port.SyncInput → syncOut
	StepPublish    = "publish"      // intent/result (G), publish.N: the candidate → GateOut
	StepMoved      = "target.moved" // fact: the target moved under the candidate
	StepMerged     = "merged"       // fact (data: MergedData)
	StepAfterMerge = "after_merge"  // intent/result (G): merge.after
	StepStop       = "agent.stop"   // intent/result (S): the lane's worker stopped (data: Stop)
	StepUnpin      = "unpin"        // intent/result (G): a rejected task's pins deleted
	StepDelivered  = "delivered"    // fact: the agent fetched its job (job_next)
	StepDropped    = "dropped"      // fact: the lead dropped the task (obor drop): terminal, no more steps (data: FactData{Reason, Agent})
	StepLost       = "job.lost"     // fact: the integrator exited with the job open: it is started, the job sent anew
	StepUnblocked  = "unblocked"    // fact: obor resume ended the needs-you (data: FactData, Reason regate|reprompt|retry)
	StepFailed     = "failed"       // fact: a step's effect failed, counted (data: FactData, Step the step's key)
	// StepSpecSeen is task_done's refusal of a job carried at an older spec rev: the worker was told the newer rev
	// (data: FactData, Rev: the rev now seen), so its next task_done on that rev submits.
	StepSpecSeen = "spec.seen"
	// StepSpecSet is the fact of a spec_set serve stored (task's attempt 0; data: SpecSet): its call's receipt, so a
	// retry of the call id after a restart answers the original reply (SM-02).
	StepSpecSet = "spec.set"
)

// StepRefetched is the fact of a worker's fetch of a job it fetched already, while a failed delivery to it or a waiting
// line for its task is there: its settlement (data: FactData, Job the job, Agent and Lane its worker's).
const StepRefetched = "refetched"

// CauseHeld is the integrator's hold, the one cause of a merge-loop needs-you obor status lists as an event of its
// own ("held T-xx: why"; every cause is in obor status' needs-you line).
const CauseHeld = "held"

const (
	StepReviewRequest = "review.request" // fact: a review is requested (data: review.Data)
	StepReviewRm      = "review.rm"      // fact: obor review --rm ended it (data: review.Data)
	StepReviewFire    = "review.fire"    // fact: a pass fires the request (data: review.Data, Request its seq)
	StepReviewStarted = "review.started" // fact: the reviewer started on the brief (data: review.Data)
	StepReviewClosed  = "review.closed"  // fact: serve committed the review's close (data: review.Data)
	// StepReviewClosing is the close's snapshot, recorded before its commit (data: review.Data, ID, Head the
	// reviewed head, Tasks the covered tasks): what the commit, its review.closed fact and every later reader see, also
	// when a crash cuts the fact from the commit.
	StepReviewClosing = "review.closing"
)

const (
	StepMessage = "message" // fact: a line to type (data: Message)
	StepBriefed = "briefed" // fact: a role agent was briefed (data: Message; Line "" when its start carried it)
	StepWorked  = "worked"  // fact: a briefed agent's pane worked since its brief (data: workedData)
	StepHold    = "hold"    // fact: a briefed role agent's running-work hold set or cleared (data: outbox.Hold)
)

// StepIdleAck is the fact of the lead's or the owner's acknowledgement of the project's idle state (no task in flight,
// no needs-you and no brief open to the reviewer or the deep dive), with a why (data: idleAck, Key and Why).
const StepIdleAck = "idle.ack"

// StepOwnerPrompt is the fact of the owner's own prompt typed into an agent's pane (task PromptTask; data:
// OwnerPrompt; its text is a prompts row of kind owner).
const StepOwnerPrompt = "owner.prompt"

// StepOwnerAnswer is the fact of the owner's answer at the dialog an agent waits at: keys, and a text, sent into its
// pane (task PromptTask; data: OwnerAnswer; the text itself is never stored).
const StepOwnerAnswer = "owner.answer"

// StepOwnerStart is the fact of the owner's start of a stopped lead or role agent, in its pane or one serve placed
// (task PromptTask; data: OwnerStart).
const StepOwnerStart = "owner.start"

// StepVersion is the fact of a tool's version as serve read it (task VersionTask; data: Version).
const StepVersion = "version"

// Job steps: the integrator's jobs, prompted by the merge loop as intents with these steps (a later job of the same
// attempt: review.2, resolve.2 …); their data is Job.
const (
	StepReview  = "review"  // awaiting-accept: accept, sendback or reject
	StepResolve = "resolve" // resolving: resolved or reject
)

// StepServeRestart is the running line's item for a pending self-restart: serve ends itself on the new build
// once after_merge ran green.
const StepServeRestart = "restart"

const (
	StepStopped = "stopped" // fact: an agent's turn ended on an API error (data: stoppedData)
	StepTurned  = "turned"  // fact: a briefed role agent's stop ended with its next turn (data: turnedData)
)

// StepInterrupted is the fact of an interrupt of an agent's turn by the owner or the lead (task InterruptTask; data:
// Interrupted, whose Source is where it was sent from). The agent keeps running and its job state is unchanged: a
// worker's task stays open as after any turn, its worker waiting on the owner (data Task: no stall) until its next turn.
const StepInterrupted = "interrupted"

// StepN splits step.N into step and N (N 1 when it has none). view reads a step's base through it: one split.
func StepN(step string) (string, int) {
	if i := strings.LastIndexByte(step, '.'); i > 0 {
		if n, err := strconv.Atoi(step[i+1:]); err == nil && n > 1 {
			return step[:i], n
		}
	}
	return step, 1
}
