package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"strconv"
	"strings"
	"time"

	"obor/internal/app/wire"
	"obor/internal/config"
)

// The merge loop (docs/state-model.md rows 16–38, rules 3–5). A worker's task_done submits its task; submit
// pins the lane's commit, the gate merges and compiles it in the scratch (Scratch: serve's own worktree, seconds) and
// the test runs the class's checks on that candidate in the task's lane (in parallel across lanes); a tested
// candidate is a review job for the integrator, whose verdict accepts, sends back or rejects it; an accepted candidate
// is published, then the after-merge work runs. A red gate or test sends the task back to its worker (K times, then the
// owner decides), a conflict is a resolve job for the integrator, a moved target is merged and compiled again (the
// accept binds to the task's own diff, which a move keeps: no test, no review). Each step is a record first: replay folds them into each task's
// state (foldLoop) and the loop goes on from there; settle closes what a crash left open, and each step's effect is
// a function of durable inputs, safe to run again after a crash at any point in it (docs/state-model.md "Crash
// classes").
//
// A job for the integrator has timers (watchJob): undelivered, idle with it, or the integrator gone, it is prompted once more, then the owner is
// told. The integrator holds a job for the owner with its hold tool; obor resume ends a needs-you (re-gate, re-prompt, or
// retry a failed step). Every effect follows one failure rule (App.do).

// Loop is what the merge loop drives in one project.
type Loop struct {
	// Cfg is the project's config as the adapters were built from it: the one a pass (or a socket verb that takes a
	// Loop) runs on, so a merge that changes the config file mid-pass changes nothing in it. Every use in the core
	// reads this value; a config that does not load builds no Loop.
	Cfg *config.Config
	// Workflow is the project's git workflow (port.Workflow: the merge slot, the lanes, the target, the
	// review's git; merge.workflow picks it at serve start). Nil: a Loop without one (tests): nothing
	// is gated, published, dispatched or reviewed.
	Workflow port.Workflow
	Agents   port.Launcher
	// PlaceLane places a new pane for lane's worker in its worktree and returns its id, as obor setup pane <LANE> does
	// (a lane-only tab of the project, labelled the lane's agent); no agent runs there yet. serve's start places one
	// when a dispatch finds no pane in the lane, and starts the worker in it on the next pass. Nil: a Loop without one
	// (tests): a lane with no pane is needs-you{no pane in lane}.
	PlaceLane func(ctx context.Context, lane string) (string, error)
	// PlaceAgent places a new pane for the lead or a role agent, agent, and returns its id, as obor setup role <role>
	// --start places it (a lead tab or a roles tab, in the role's cwd); env is the start's env for its shell, and the
	// start that asked (Launch.Place) types its line there. serve's start of a stopped agent with no pane calls it
	// (agentStart). Nil: a Loop without one (tests): such an agent is refused as the launcher refuses it (no pane
	// labelled it).
	PlaceAgent func(ctx context.Context, agent string, env []string) (string, error)
	// EnsureLane adds a configured lane's missing worktree and runs its setup, as `obor setup lane <LANE>` does
	// (cmd/obor wires setup's one code path). Serve calls it off its pass, one attempt a lane at a time. Nil: serve
	// adds none (tests).
	EnsureLane func(ctx context.Context, lane string) error
	// Prompter types job wakes and lines to the agents in their panes (nil: none typed; posted ones need Inbox).
	Prompter port.Prompter
	// Specs is what a dispatch reads of a task's id and spec; Kit is the obor kit (the worker prompt's template).
	// Without Workflow and Specs the app dispatches nothing (dispatch.go).
	Specs Specs
	Kit   string
	// Nightly is the project's nightly full check (nightly.at; off is At ""; nil: a Loop without
	// one, tests).
	Nightly *Nightly
	// Disk is the project volume's free space (nil: not watched).
	Disk *Disk
	// Versions is the version line of each agent CLI a model of the config can start, by kind; a kind with no entry
	// was not read (versions.go). Nil: not watched.
	Versions func(ctx context.Context) map[string]string
	// Inbox posts the project's lines to its lead into the lead's Claude session (obor send, a brief's finished
	// line; nil: none posted): nothing is typed into the pane the owner writes in.
	Inbox Poster
	// Restart restarts this serve on a new obor binary (claimed by the binary follow). The adapter ends
	// serve as a signal does (it cancels; then launchd starts it again, or serve execs the kit's shim itself) and
	// returns nil once it did. Nil: never restarted.
	Restart func(ctx context.Context) error
	// Config is the main checkout's config file and its git: the owner's setup edits (configset.go; nil: none).
	Config ConfigFile
	// Prune is the main repo's git for obor prune (gitprune.go; nil: no prune).
	Prune port.Pruner
	// Focus is a desktop note's click on agent (clickfocus.go): its pane found and focused in the project's terminal,
	// built so that no terminal server is started for it, and the bundle id of the app that holds the pane's window
	// ("": nothing to raise). Nil: a Loop without one (tests): a click is refused.
	Focus func(ctx context.Context, agent string) (bundle string, err error)
	// Looking is the terminal and Mac half of whether the owner looks at pane now: the Mac unlocked and in use, the
	// terminal's app in front and the pane focused in it (cmd/obor's looker). obor web's fresh seen report for the
	// agent is the other half (lookHold, seenFresh). Any failure is false. No dialog note goes while it is true
	// (needsNoteRule, blockedRule). Nil: nobody looks (tests, a platform with no read).
	Looking func(ctx context.Context, pane string) bool
	// noTerminal: the adapters of a pass with no terminal (offline).
	noTerminal bool
}

// offline is what a rule may use of fx on a pass with no terminal: the config and the nightly, no adapter that reads
// or writes a pane (nil: fx is).
func (fx *Loop) offline() *Loop {
	if fx == nil {
		return nil
	}
	return &Loop{Cfg: fx.Cfg, Nightly: fx.Nightly, noTerminal: true}
}

// K is how often a task is sent back before the owner decides (rule 3).
const K = 2

// The merge loop's steps are in internal/app/event (the integrator's jobs: StepReview, StepResolve; its verdicts:
// <method>.<call id>); these are the prefixes of its own.
const (
	stepStart = "start." // intent/result (S) start.<job step>[.N]: the integrator started for that job
	stepRetry = "retry." // prompt intent (P) retry.<job step>: the job again, not delivered in time
	stepNudge = "nudge." // prompt intent (P) nudge.<job step>: the job again, the integrator idle with it
)

// The causes of the merge loop's needs-you (FactData.Cause); resumeDefault is what obor resume does with each by
// default (none: the owner says which, obor resume --regate or --sendback: a red gate or sendbacks past K, a resolve
// rejected). A step that failed tries times is cause "<step> failed" (its key without .N):
// obor resume retries it by default.
const (
	causeUndelivered     = "job not delivered"
	causeStalled         = "job stalled"
	causeRed             = "red"
	causeGate            = "gate"
	causePublish         = "publish"
	causeSendbacks       = "sendbacks"
	causeResolveRejected = "resolve rejected"
	causeFix             = "fix job not sent"
	causeRejected        = "rejected"
	failedSuffix         = " failed"
)

var resumeDefault = map[string]string{
	event.CauseHeld: wire.ResumeReprompt, causeUndelivered: wire.ResumeReprompt, causeStalled: wire.ResumeReprompt,
	causeGate: wire.ResumeRegate, causePublish: wire.ResumeRegate, causeStop: wire.ResumeRetry,
}

// resumeDefaultOf is what obor resume does by default with a needs-you of cause ("": the owner says which).
func resumeDefaultOf(cause string) string {
	if strings.HasSuffix(cause, failedSuffix) {
		return wire.ResumeRetry
	}
	return resumeDefault[cause]
}

// afterSteps are a merged task's steps, in the step table's order.
// A result of any other step folds as no step's.
var afterSteps = afterStepsOf()

// afterStepsOf is the step table's after-merge steps, in its order.
func afterStepsOf() []string {
	var out []string
	for _, row := range kernelSteps {
		if row.after {
			out = append(out, row.step)
		}
	}
	return out
}

// tries is how many counted failures of one step make a needs-you (the failure rule: App.do).
const tries = 3

// The states of a merge-loop task: each a phase; a needs-you is a block on it (mtask.needs, block.go), never a state.
const (
	stSubmitted  = "submitted"           // submit it (pin the lane's commit), then gate it
	stCandidate  = "candidate"           // the slot merged and compiled it: its lane test is next
	stGreen      = "green"               // tested green, or a move compiled: keep the accept, or a review job
	stAwaiting   = "awaiting-accept"     // the review job is out
	stRed        = "red"                 // gate red: a sendback, or the owner after K
	stConflict   = wire.ScratchConflict  // the merge conflicts in the scratch: a resolve job
	stResolving  = wire.ScratchResolving // the resolve job is out
	stResolved   = wire.ScratchResolved  // gate the merge the integrator committed in the scratch
	stAccepted   = "accepted"            // publish it
	stMoved      = "moved"               // merge and compile the candidate again on the new target (no test)
	stPublished  = "published"           // the target holds the candidate
	stPending    = "pending"             // published, the merge not done yet (port.PublishPending): the Landed rule ends it
	stMerged     = "merged"              // terminal (then after_merge)
	stRejected   = "rejected"            // terminal; the owner is told
	stDropped    = "dropped"             // terminal; the lead abandoned it (obor drop)
	stWaiting    = "waiting"             // a dispatch waiting for its After tasks to merge (readiness rule 1)
	stDispatched = "dispatched"          // a dispatch's steps: lane.prepare, agent.start, the work job
	stWorking    = "working"             // the work job delivered, or sent back: the fix job; then task_done
	stDriving    = wire.TaskDriving      // the owner's drive agent works on it: no jobs, no watchdog; obor land submits it
	stDropping   = wire.PhaseDropping    // obor drop decided: its worker stopped, its lane freed, then dropped
)

// mtask is one task in the merge loop, folded from its records.
type mtask struct {
	task, lane, agent string
	attempt           int
	state             string
	sendbacks         int
	attemptVars              // what a new attempt resets (next)
	resolved          string // stResolved: the resolved merge's sha, pinned at refs/obor/resolved/<task>
	report            string // the last submission's report (task_done's)
	after             int    // stMerged: how many afterSteps have a result (all: a merge outside the app did them)
	head              string // stMerged: the merge's sha (mergedData.Head; "": a merge outside the app)
	mergedSeq         int64  // stMerged: the merged fact's seq (a watched set's last merge, mergewatch.go)
	dropped           string // stDropped: obor drop's why
	droppedSeq        int64  // stDropped: the dropped fact's seq (the idle line's last end)
	rejectedSeq       int64  // stRejected: the reject verdict's seq
	needs             block  // the needs-you on its phase (block.go; none: it goes on)
	// droppedRev: stDropped of a spec stored and never dispatched: the spec rev the drop recorded; a
	// spec.set of a later rev revives the task (foldSpecSet), a dispatch is refused until then. 0: a loop task's drop.
	droppedRev int
	// endedAt: stMerged, stDropped: its merged or dropped fact's time (the idle state's since); afterSeq,
	// afterAt: stMerged: the last after-merge step's result record (an idle key).
	endedAt  time.Time
	afterSeq int64
	afterAt  time.Time
	// A dispatched attempt (dispatch.go): the fact's data, time and seq (a waiting task: its waiting fact's data and
	// seq, which orders the waits; a submission keeps the seq: the lane's current task is its newest dispatch's); lane.prepare's
	// base (""), its refusal or agent.start's (refused; dispatchStage tells them apart); the step counters (the last N used); agent.start done.
	disp                    event.Dispatch
	at                      time.Time
	dispSeq                 int64
	base, refused           string
	prepares, starts, works int
	started                 bool
	startAt                 time.Time // when the last start that started its agent was written
	specRev                 int       // the spec rev the worker's last fetched job carried, or the newer one a task_done refusal showed it (0: none)
	// drive: the owner drives the task (obor drive): every attempt's, from its dispatch on; a red
	// gate, a sendback or a hold go back to driving, never to a worker.
	drive bool
	halt  halt // the stop of its worker a move or a drop asked for (stopstep.go)
	// A dropping task: obor drop's decision (dropData), lane.free's last N, its result in (freed) and its line.
	drop     dropData
	frees    int
	freed    bool
	freeLine string
}

// attemptVars are the fields of mtask a new attempt resets: next replaces them in one assignment.
type attemptVars struct {
	gates, reviews int // the step counters of the attempt (the last N used)
	resolves, pubs int
	submits        int
	input          string             // submit's sha, the lane gate's and the moved gate's input ("": submit first)
	cand           port.Candidate     // the attempt's last green candidate
	tests          int                // the attempt's last test step's N
	tested         string             // the attempt's last green lane test's checks (the review job names them; "": none)
	gateRev        int                // the spec rev in cand's merge message (0: none)
	accepted       string             // the patch hash the integrator accepted in this attempt
	line           string             // the last gate or publish line, or the integrator's note
	mismatch       *port.Mismatch     // the last gate's replay mismatch (nil: none)
	kind           string             // the attempt's last gate's kind: lane, resolved, moved
	job            string             // the attempt's last integrator job's step (review, resolve.2 …; "": none yet)
	patch          string             // the patch hash that job was prompted with (its intent's event.Job)
	delivered      bool               // the integrator took that job (fact delivered)
	lost           int                // how often the integrator exited with a job open since the last resume
	fixed          bool               // stWorking: the fix job of this attempt is out
	decision       string             // the lead's or the owner's text of this attempt's last obor resume (its next job carries it)
	fixes          int                // the attempt's last fix job's N (fix, fix.2 … after obor resume)
	fails          map[string]failure // counted failures per step key since the attempt began or the last resume
	work           string             // a dispatched attempt's work job step ("": not sent in this attempt, or sent anew after obor resume)
	lined          bool               // stDriving: the lead's line that the drive came back (line: why) is recorded
	sync           bool               // stWorking: next started the attempt on its worker: lane.sync before its fix job
	synced         *syncOut           // the attempt's lane.sync result (nil: none yet)
}

// failure is one step's counted failures in an attempt: how many, and the last one's reason and time (obor status'
// pending line names them).
type failure struct {
	n   int
	at  time.Time
	why string // the failed fact's reason: "<step>: <err>"
}

// nth is step's N-th key within an attempt: step, step.2, step.3 …
func nth(step string, n int) string {
	if n <= 1 {
		return step
	}
	return step + "." + strconv.Itoa(n)
}

// wake kicks the merge loop.
func (a *App) wake() {
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

// armWake sets the one wake timer to kick the merge loop at due, the earliest delayed owner note the last rule pass
// left waiting (noteDue), so that note goes at its due time with no tick or other kick; a due time already reached
// kicks at once, and zero (none waiting) stops it. The merge loop's goroutine only, outside a.mu. A pass arms only for
// a note that waits on time: one whose evidence is unknown (a disconnected terminal, a screen that cannot be read)
// notes no due time, so the timer never spins on it; the next tick or kick looks again.
func (a *App) armWake(due time.Time) {
	if a.notes.wakeTimer != nil {
		a.notes.wakeTimer.Stop()
		a.notes.wakeTimer = nil
	}
	if due.IsZero() {
		return
	}
	a.notes.wakeTimer = time.AfterFunc(max(due.Sub(a.opt.Now()), 0), a.wake)
}

// mergeLoop runs a pass (advance) at each kick until ctx ends; at its end it waits for the scratch effects still running (ctx cut them: their intents stay pending).
// Every pass counts in a.passes; one that ran connected to one terminal stream from its start to its end also counts in
// a.onStream: a pass in a resubscribe's gap (a refresh, the terminal gone) skipped the project or read its agents as
// "not connected", so it saw nothing a test set before it.
func (a *App) mergeLoop(ctx context.Context) {
	defer a.effects.Wait()
	defer a.armWake(time.Time{}) // the timer stops with the loop
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.kick:
		}
		a.mu.Lock()
		up, stream := a.connected, a.streams
		a.notes.wakeDue = time.Time{}
		a.mu.Unlock()
		fx := a.advance(ctx)
		a.rulePass(ctx, rules, fx)
		a.mu.Lock()
		due := a.notes.wakeDue
		a.mu.Unlock()
		a.armWake(due)
		a.mu.Lock()
		a.passes++
		if up && a.connected && a.streams == stream {
			a.onStream++
		}
		a.mu.Unlock()
	}
}

// advance is one pass over the project when it merges, its steps in this one list, in order: the lines (settled
// deliveries closed, then, on a pass that can post lines, the seen work logged, the role turns read, the finished
// briefs' lines, the deliveries, the role wakes, the lines' needs-you), the worker wakes, the loop's status, then
// each task driven as far as it goes now, in passOrder (the waiting ones last: a task they wait for may merge in the
// same pass), a configured lane's missing worktree started off the pass (laneAddPass), then the ticks, then the
// verify's read (the rule pass and every reader see it). It needs a terminal
// snapshot (the integrator's pane): with none, the pass is the nightly's step alone, which reads no pane
// (passOffline). It returns the pass's adapters (with no terminal those of Loop.offline; nil:
// the pass did not run, or its adapters or checkout failed), the rule pass's (mergeLoop runs it
// right after: its lines, the done reminder's among them, go out at the next pass's deliveries, which their record
// wakes).
func (a *App) advance(ctx context.Context) *Loop {
	a.mu.Lock()
	p := a.p
	run, up := p != nil && p.merging, a.connected
	a.mu.Unlock()
	if p != nil && a.followBinary(ctx, p) { // a project with no merge loop follows a new binary too
		return nil // serve ends now
	}
	if !run {
		return nil
	}
	if !up {
		return a.passOffline(ctx, p)
	}
	fx, err := a.loopOf(p)
	if err == nil {
		// First, on every pass: a settled line whose cut delivery closes here is not routed below.
		a.closeSettled(ctx, p)
		if fx.Prompter != nil || fx.Inbox != nil { // the line steps: none on a pass that cannot post a line
			now := a.opt.Now()       // the line steps' one time (briefsDone's and msgNeedsYou's)
			a.logWorked(p)           // before briefsDone: a brief's worked fact is in the log before its finished line
			a.roleTurns(ctx, p)      // before briefsDone: a Codex turn's end read now finishes its brief in this pass
			a.briefsDone(p, fx, now) // before deliver: a finished brief's line goes out in this pass
			a.deliver(ctx, p, fx)    // the lead's lines, then each role agent's oldest line
			a.roleWakes(ctx, p, fx)  // after deliver, as ever: the wakes due to stopped role agents
			a.msgNeedsYou(p, now)    // after deliver: a line delivered in this pass waits no more
		}
		a.stopWakes(ctx, p, fx)
	}
	a.loopStatus(ctx, p, &p.badLoop, err)
	if err != nil {
		a.logf("merge loop of %s: %v", p.name, err)
		return nil
	}
	a.mu.Lock()
	p.dispatching = fx.Workflow != nil && fx.Specs != nil
	tasks := p.passOrder()
	a.mu.Unlock()
	a.diskTick(p, fx)
	a.versionTick(ctx, p, fx)
	for _, task := range tasks {
		if ctx.Err() != nil {
			return nil
		}
		a.drive(ctx, p, fx, task)
	}
	a.laneAddPass(ctx, p, fx)
	a.nightly(ctx, p, fx)
	a.reviewCloseRead(ctx, p, fx) // once per process: the open review's close commit a crash cut from its fact
	a.reviewPass(ctx, p, fx)
	a.reviewDueTick(ctx, p, fx)
	a.verifyRead(ctx, p, fx) // the verify's round and due: the rule pass and every reader see one pass's read
	return fx
}

// passOffline is a pass with no terminal: the nightly, which needs the repository alone, and the notes of ended
// needs-yous withdrawn. What the nightly's end raises (a needs-you, the lead's line) is recorded by this pass and the
// rule pass, which runs on the adapters it returns (Loop.offline; nil: they failed); the lines go out once the terminal
// is back.
func (a *App) passOffline(ctx context.Context, p *proj) *Loop {
	fx, err := a.loopOf(p)
	a.loopStatus(ctx, p, &p.badLoop, err)
	if err != nil {
		a.logf("merge loop of %s: %v", p.name, err)
		return nil
	}
	a.nightly(ctx, p, fx)
	a.withdrawEndedNeeds(p)
	return fx.offline()
}

// record appends the fact r with data and folds it, in one a.mu section (the append is inside mu: the live fold order
// is the log order); false when the log failed. A verb that decides on folded state records with recordLocked
// in its own a.mu section instead (the rule at App.mu).
func (a *App) record(p *proj, r event.Record, data any) bool {
	_, ok := a.recordSeq(p, r, data)
	return ok
}

// recordSeq is record, also returning the record's seq (0 when the log failed).
func (a *App) recordSeq(p *proj, r event.Record, data any) (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.recordIn(p, r, data)
}

// recordLocked is record with a.mu held by the caller: the append and the fold in its section.
func (a *App) recordLocked(p *proj, r event.Record, data any) bool {
	_, ok := a.recordIn(p, r, data)
	return ok
}

// recordIn appends r with data and folds it (under mu): its seq and true once the append succeeded. A lane-row
// write that fails is logged, not returned: a caller whose reply promises a row checks laneRowsErr (the rule at
// App.appended).
func (a *App) recordIn(p *proj, r event.Record, data any) (int64, bool) {
	r.Data, _ = json.Marshal(data) // plain structs: cannot fail
	r, err := p.log.Append(r, a.opt.Now())
	if err != nil {
		a.logf("FAIL event log of %s: %v", p.name, err)
		return 0, false
	}
	_ = a.appended(p, r)
	return r.Seq, true
}

// appended folds r, which p's log has just appended, and runs what the fold calls for (under mu): every append of a
// running app ends here, in the a.mu section that wrote it (the live fold order is the log's; the replay folds with
// foldRecord alone). What runs follows from r and the fold's change alone, never from the caller:
//   - hookAppended, before the fold, on every record but an intent: a test holds a writer there, between its append
//     and its fold; a verdict's intent and result are one section, so its point is the result;
//   - endTaskLogs when the fold ended r's task (mtask.ended: not before, now);
//   - cutEndFact on a fact, cutEnd of r's key on a result (its step's result is in the log);
//   - settleEnded on a merged or dropped fact: the task's pending intents never run (the not-run results it writes
//     come back here as results, which settle nothing);
//   - laneRowsErr, always: its error is the result, logged here.
//
// The rule for a record whose append succeeded and whose lane-row write failed (the log and the lanes table are
// separate transactions): the record is kept, never appended again; the row error is returned to every caller whose
// reply promises something a row carries (a step that goes on, an effect that runs, a worker told its question is
// in force), and that caller retries the write through laneRowsErr before it promises it; an effect claim taken
// before the append (Log.Begin) is released either way (Finish). A caller whose reply promises no row value logs the
// error here and goes on: the next change or check writes the rows.
func (a *App) appended(p *proj, r event.Record) error {
	if r.Kind != event.KindIntent {
		a.hook(hookAppended)
	}
	was := p.taskEnded(r.Task)
	p.foldRecord(r)
	a.endTaskLogs(p, r.Task, was)
	switch r.Kind {
	case event.KindFact:
		p.cutEndFact(r)
		if r.Step == event.StepMerged || r.Step == event.StepDropped {
			a.settleEnded(p, r.Task)
		}
	case event.KindResult:
		p.cutEnd(r.Key())
	}
	if err := p.laneRowsErr(); err != nil {
		a.logf("FAIL lane rows of %s (%s %s %s): %v", p.name, r.Task, r.Step, r.Kind, err)
		return err
	}
	return nil
}

// do runs effect once for in (the log's Begin and Finish) and folds its intent (once written: the effect runs) and its
// result, each in the a.mu section that wrote it; the effect runs outside mu. An effect that fails, or a ctx that ended
// (obor serve stops: nothing is decided on a cut-off effect), leaves the intent pending. A stored result is not folded
// again (it was folded where it was appended: folded after a later record it would undo that record); an intent
// already in the log is not folded again (a job's intent before its start: a verdict given since stays).
//
// The failure rule (every merge-loop effect; the table in docs/state-model.md "Crash classes"): an effect returns a
// result only for an outcome final for its step. Anything else is an error: no result, the step stays pending and is
// tried again on the next pass; failed counts it, and after tries counted failures the owner is told. An attempt that
// is not counted while serve runs is tried again only after a delay (uncounted).
//
// An effect that ran and whose result's write failed is never run again in this process: the next call writes the
// result it had (p.unwritten). A restart has only the log: the intent's crash class settles it.
//
// From the moment the effect runs until it returns its key is p.exec: obor status' running line lists those, and every
// other open intent as pending.
func (a *App) do(ctx context.Context, p *proj, in event.Intent, effect func(context.Context) (any, error)) (json.RawMessage, error) {
	a.mu.Lock()
	r, run, err := a.doBegin(p, in)
	a.mu.Unlock()
	a.hook(hookDoBegin)
	if err != nil {
		return nil, err
	}
	var v any
	if run {
		if v, err = effect(ctx); err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !run { // a stored result: the step goes on only once the rows are written, as after one written now
		if err := p.laneRowsErr(); err != nil {
			a.logf("%s %s %s: lane rows: %v", p.name, in.Task, in.Step, err)
			return nil, err
		}
		return r.Data, nil
	}
	delete(p.exec, in.Key)
	a.markLanes(p) // obor's own operation: a worktree may have changed
	if r, err = a.doFinish(p, in, v, err); err != nil {
		return nil, err
	}
	if err := a.appended(p, r); err != nil { // the result is in the log: the next pass finds it stored, above
		return nil, err
	}
	return r.Data, nil
}

// doBegin is do's first section (under mu): the stored result of a key that has one (nothing to fold: it was folded
// when written), or the unwritten result written and folded now; or run: the intent written and folded (a pending one
// is reused, not folded again) and the key's effect running from now (p.exec).
func (a *App) doBegin(p *proj, in event.Intent) (event.Record, bool, error) {
	if raw, lost := p.unwritten[in.Key]; lost {
		r, err := p.log.Append(event.Record{Task: in.Task, Attempt: in.Attempt, Step: in.Step, Kind: event.KindResult, Data: raw},
			a.opt.Now())
		if err != nil {
			a.logf("%s %s %s: its result: %v", p.name, in.Task, in.Step, err)
			return r, false, err
		}
		delete(p.unwritten, in.Key)
		err = a.appended(p, r) // here, not after do's next lock: a record appended meanwhile folds after it
		return r, false, err
	}
	r, done, wrote, err := p.log.Begin(in, a.opt.Now())
	switch {
	case err != nil:
		a.logf("%s %s %s: %v", p.name, in.Task, in.Step, err)
		return r, false, err
	case done:
		return r, false, nil
	}
	// No effect runs on rows not written. The intent written now is folded before the effect (a verdict on a job the
	// prompt just delivered finds it open; a start's try: folded.starts); a pending one reused was folded when written.
	if wrote {
		err = a.appended(p, r)
	} else {
		err = p.laneRowsErr()
	}
	if err != nil {
		p.log.Finish(in.Key, nil, false, a.opt.Now()) // Begin's claim released: the intent stays pending, the next do runs it
		return r, false, err
	}
	p.exec[in.Key] = a.opt.Now() // obor status' running line shows it, elapsed from now
	return r, true, nil
}

// doFinish is do's last section (under mu): the effect's run ends and its result v is written, or none when it failed
// (err: the intent stays pending). An effect that ran and whose result's write failed keeps it in p.unwritten.
func (a *App) doFinish(p *proj, in event.Intent, v any, err error) (event.Record, error) {
	if err != nil {
		p.log.Finish(in.Key, nil, false, a.opt.Now())
		a.logf("%s %s %s: %v", p.name, in.Task, in.Step, err)
		return event.Record{}, err
	}
	r, err := p.log.Finish(in.Key, v, true, a.opt.Now())
	if err != nil { // the effect happened; only its result is not in the log
		p.unwritten[in.Key] = r.Data
		a.logf("%s %s %s: %v", p.name, in.Task, in.Step, err)
	}
	return r, err
}

// cutByServe: err is a cancellation, serve's own (its ctx ended: a restart, a stop) or the effect's, so the effect
// was cut off, not failed: nothing is recorded as a failure or needs-you, and the intent stays pending, for the next
// serve's replay as after a crash, or for a later try (uncounted).
func cutByServe(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled)
}

// shutDown logs the one line a failure or needs-you leaves behind when serve is stopping instead of being
// recorded: nothing was decided on the cut-off effect.
func (a *App) shutDown(what string) {
	a.logf("shutting down: %s not recorded", what)
}

// failed counts err, the failure of mt's step (the failure rule: do): fact failed{step: why}, so a restart keeps the
// count. The tries-th is needs-you{<step> failed: why}; while it is in force the step is not tried, and obor resume
// ends it and the count. An attempt cut off by ctx or by the loss of the terminal's connection is not counted, nor the
// terminal's not-found or the agent's taking no input yet for mt's agent within startSettle of its start (unsettled):
// while serve runs the step then waits before its next try (uncounted). The task waits either way.
func (a *App) failed(ctx context.Context, p *proj, mt mtask, step string, err error) bool {
	a.mu.Lock()
	cut := cutByServe(ctx, err) || !a.connected || a.p != p
	a.mu.Unlock()
	if unsettled(err, mt.startAt, a.opt.Now()) {
		cut = true
	}
	if cut { // the step was cut, not failed
		a.uncounted(ctx, p, event.Key{Task: mt.task, Attempt: mt.attempt, Step: step},
			mt.task+" "+event.StepFailed+"{"+step+": "+err.Error()+"}")
		return false
	}
	if !a.record(p, event.Record{Task: mt.task, Attempt: mt.attempt, Step: event.StepFailed, Kind: event.KindFact},
		event.FactData{Lane: mt.lane, Machine: Machine, Reason: step + ": " + err.Error(), Merge: true, Step: step}) {
		return false
	}
	a.mu.Lock()
	m := p.folded.loop[mt.task]
	tell := m.attempt == mt.attempt && m.fails[step].n >= tries && !m.needs.held()
	a.mu.Unlock()
	if tell {
		base, _ := event.StepN(step)
		a.needsYou(p, &mt, base+failedSuffix, step+failedSuffix+": "+err.Error())
	}
	return false
}

// startSettle is how long after an agent's start the terminal's not-found for that agent and the agent's taking no
// typed input yet (port.NoInput) are transient (unsettled): herdr's own startup bound, and an agent's slow draw.
const startSettle = 30 * time.Second

// unsettled: err is the terminal's not-found for the agent started at startAt, or the agent's taking no typed input
// yet (port.NoInput, its kind's rule), less than startSettle before now: herdr may not know a new agent's name yet, or
// the agent may still be starting, so the step is not counted at once (failed).
func unsettled(err error, startAt, now time.Time) bool {
	return (port.NotFound(err) || port.NoInput(err)) && !startAt.IsZero() && now.Sub(startAt) < startSettle
}

// loopStatus notes that a pass over p failed (err) or did not (nil) at one source (the loop's adapters, the lanes
// read): a failure is recorded as a needs-you "loop: <error>" once per distinct error (the owner is notified, the
// lead has a reason), and it ends with the first pass in which no source fails. A pass cut by serve's own stop
// records nothing: it was not a failure, and the next serve's pass decides again.
func (a *App) loopStatus(ctx context.Context, p *proj, src *bool, err error) {
	if err != nil && cutByServe(ctx, err) {
		a.shutDown("loop " + event.StepNeedsYou + "{loop: " + err.Error() + "}")
		return
	}
	a.mu.Lock() // the source's mark, the check and the record are one section: two sources settle one needs-you
	defer a.mu.Unlock()
	*src = err != nil
	if err == nil && (p.badLoop || p.badLanes) { // another source still holds the loop: nothing to end yet
		return
	}
	reason := ""
	if err != nil {
		reason = "loop: " + err.Error()
	}
	a.settleNeedsLocked(p, event.LoopTask, reason)
}

// settleNeeds makes reason the one needs-you in force for task on p: "" ends the one in force (resumed); the same
// reason already in force, or "" with none in force, is nothing; another reason ends the old one first. True when the
// log took it (or there was nothing to record), false when a record was refused (the caller may try again).
func (a *App) settleNeeds(p *proj, task, reason string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settleNeedsLocked(p, task, reason)
}

// settleNeedsLocked is settleNeeds with a.mu held: the check and its records in the caller's section.
func (a *App) settleNeedsLocked(p *proj, task, reason string) bool {
	held, same := len(p.folded.active[task]) > 0, reason != "" && p.has(task, event.StepNeedsYou, reason)
	switch {
	case same, reason == "" && !held:
		return true
	case held && !a.recordLocked(p, event.Record{Task: task, Step: event.StepResumed, Kind: event.KindFact}, event.FactData{Machine: Machine}):
		return false
	case reason != "":
		return a.recordLocked(p, event.Record{Task: task, Step: event.StepNeedsYou, Kind: event.KindFact}, event.FactData{Machine: Machine, Reason: reason})
	}
	return true
}

// needsYou records the merge loop's needs-you for mt: the owner decides (obor resume, by cause).
func (a *App) needsYou(p *proj, mt *mtask, cause, reason string) bool {
	return a.record(p, event.Record{Task: mt.task, Attempt: mt.attempt, Step: event.StepNeedsYou, Kind: event.KindFact},
		event.FactData{Lane: mt.lane, Machine: Machine, Reason: reason, Merge: true, Cause: cause})
}

// drive takes task as far as it goes now: one step after another until it waits for someone else (a verdict, a
// task_done, the owner) or a step fails (the next pass tries again).
func (a *App) drive(ctx context.Context, p *proj, fx *Loop, task string) {
	a.mu.Lock()
	mt := *p.folded.loop[task]
	_, testing := p.tests[task]
	running := p.running.Task == task || testing
	a.mu.Unlock()
	if running {
		return // its gate, publish or lane test runs: the task goes on once that has folded
	}
	if mt.landed() {
		// A merge outside the app (the owner's, by hand in git), or the merge a pending publish asked for: merged, no
		// second publish. Git that cannot tell, or not landed yet: the task waits for the next pass.
		landed, err := fx.Workflow.Landed(ctx, task)
		if err != nil {
			a.logf("merge loop of %s: %s: %v", p.name, task, err)
			return
		}
		if landed {
			merged := event.MergedData{Outside: true}
			if mt.is(stPending) { // the merge its publish asked for is done
				merged = event.MergedData{Head: mt.cand.SHA}
			}
			a.record(p, event.Record{Task: task, Attempt: mt.attempt, Step: event.StepMerged, Kind: event.KindFact}, merged)
			return
		}
	}
	for i := 0; i < maxSteps && ctx.Err() == nil; i++ {
		a.mu.Lock()
		step := a.next(p, p.folded.loop[task], fx.Cfg)
		a.mu.Unlock()
		if step == nil || !step(ctx, fx) {
			return
		}
	}
}

// maxSteps bounds one drive (a task's longest run of steps is about ten): a step whose record did not move the
// state cannot spin.
const maxSteps = 32

// step is one step of a task, decided under mu and run outside it; false: the task waits.
type step func(ctx context.Context, fx *Loop) bool

// next is mt's next step (under mu), nil when it waits. A selected step starts only after begin's atomic check (one
// rule for every kind): its task/attempt is still current and not ended (dropped, or a drop of it decided:
// p.ended); the same check holds the task (p.held) until the step returns (a job sample's read excepted: sampleJob),
// and a drop is refused meanwhile. Drop decides under the same lock (App.drop), so no effect starts after DROPPED, and
// none is still starting when DROPPED is returned.
func (a *App) next(p *proj, m *mtask, cfg *config.Config) step {
	if !m.needs.due() && p.taskCutWaits(m.task) {
		return nil // a step of it waits after an uncounted attempt (a due needs-you is recorded all the same)
	}
	s := a.pick(p, m, cfg)
	if s == nil {
		return nil
	}
	mt := *m
	return func(ctx context.Context, fx *Loop) bool {
		if !a.begin(p, mt) {
			return false
		}
		defer a.release(p, mt.task, mt.stepName())
		return s(ctx, fx)
	}
}

// begin checks that mt (as selected) is still p's current attempt, not dropped, not dropping since its selection (a
// drop's own steps are a dropping task's) and not claimed (proj.claim), and holds it: false, the step does not
// start. The lane rows are written first: a step whose record moved a row does not run on a
// missing or stale row, so a failing write holds every step until it is repaired.
func (a *App) begin(p *proj, mt mtask) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := p.folded.loop[mt.task]
	if m == nil || m.attempt != mt.attempt || m.state == stDropped || m.state == stDropping && mt.state != stDropping ||
		p.claim(mt.task) != "" {
		return false
	}
	if p.laneRowsErr() != nil {
		return false
	}
	p.held[mt.task] = mt.stepName()
	return true
}

// release ends the hold of task named name (begin's: the step's name; a lead's sendback's): a hold another claimed
// since (a sample's read holds nothing, sampleJob) stays.
func (a *App) release(p *proj, task, name string) {
	a.mu.Lock()
	if p.held[task] == name {
		delete(p.held, task)
	}
	a.mu.Unlock()
}

// stepName names the step pick selects for mt, for a refused drop's reply.
func (mt mtask) stepName() string {
	if f := states[mt.state].name; f != nil && !mt.paused() {
		return f(mt)
	}
	return "a step (" + mt.shown() + ")"
}

// pick is mt's next step (under mu), nil when it waits: a block first — a due one is recorded (pickDue), a held one
// waits for the owner — else its state's pick.
func (a *App) pick(p *proj, m *mtask, cfg *config.Config) step {
	switch {
	case m.needs.due():
		return a.pickDue(p, *m)
	case m.needs.held():
		return nil
	}
	if f := states[m.state].pick; f != nil {
		return f(a, p, *m, cfg)
	}
	return nil
}

// pickGate submits the lane (submitted, no input yet), else gates it: the lane, the resolved merge or the moved
// candidate (rows 16, 18). Another task's merge open in the scratch, or another gate or publish there: it waits
// (scratchWait; the submit needs no scratch, only no open merge).
func (a *App) pickGate(p *proj, mt mtask) step {
	holder, why := p.scratchWait(mt)
	if holder != "" && !runs(why) {
		return nil // a merge is open in the scratch: a gate would reset it
	}
	if mt.state == stSubmitted && mt.input == "" {
		return func(ctx context.Context, fx *Loop) bool { return a.submit(ctx, p, fx, mt) }
	}
	if holder != "" {
		return nil // another gate or publish holds the scratch
	}
	return func(ctx context.Context, fx *Loop) bool {
		if a.diskIsLow(p, fx) {
			return false // it would only fail; it starts once space is back
		}
		return a.scratchStep(ctx, p, mt, nth(event.StepGate, mt.gates+1), func(ctx context.Context) { a.gate(ctx, p, fx, mt) })
	}
}

// pickTest runs the candidate's lane test (row 18b): outside the scratch token, one per lane, in parallel with
// the other lanes' tests and with the slot's gates and publishes (laneStep). A pending self-restart holds nothing
// back: the test starts, and the restart goes in the first pass after the last one ends.
func (a *App) pickTest(p *proj, mt mtask) step {
	return func(ctx context.Context, fx *Loop) bool {
		if a.diskIsLow(p, fx) {
			return false // it would only fail; it starts once space is back
		}
		return a.laneStep(ctx, p, mt, nth(event.StepTest, mt.tests+1), func(ctx context.Context) { a.test(ctx, p, fx, mt) })
	}
}

// pickGreen keeps the accept bound to the patch (row 20), else sends a review job (row 19): a report's open questions
// go with it, for the integrator to decide or hold.
func (a *App) pickGreen(p *proj, mt mtask) step {
	if mt.accepted != "" && mt.accepted == mt.cand.Patch {
		return func(context.Context, *Loop) bool {
			return a.record(p, event.Record{Task: mt.task, Attempt: mt.attempt, Step: event.StepKept, Kind: event.KindFact},
				event.Job{Patch: mt.cand.Patch})
		}
	}
	return func(ctx context.Context, fx *Loop) bool {
		return a.job(ctx, p, fx, mt, nth(event.StepReview, mt.reviews+1))
	}
}

// pickConflict sends a resolve job (row 23).
func (a *App) pickConflict(p *proj, mt mtask) step {
	return func(ctx context.Context, fx *Loop) bool {
		return a.job(ctx, p, fx, mt, nth(event.StepResolve, mt.resolves+1))
	}
}

// pickRed sends the task back (row 21), or to the owner after K (row 22); a drive back to driving, always.
func (a *App) pickRed(p *proj, mt mtask) step {
	if mt.sendbacks < K || mt.drive {
		return func(context.Context, *Loop) bool {
			return a.record(p, event.Record{Task: mt.task, Attempt: mt.attempt, Step: event.StepSendback, Kind: event.KindFact},
				event.Note{Note: mt.line})
		}
	}
	return func(context.Context, *Loop) bool {
		return a.needsYou(p, &mt, causeRed, fmt.Sprintf("gate red after %d sendbacks: %s", K, mt.line))
	}
}

// pickDue records a due block's needs-you: the owner decides (row 22), unless a merge outside the app took the lane
// meanwhile (row 34).
func (a *App) pickDue(p *proj, mt mtask) step {
	return func(ctx context.Context, fx *Loop) bool {
		landed, err := fx.Workflow.Landed(ctx, mt.task)
		switch {
		case err != nil:
			a.logf("merge loop of %s: %s: %v", p.name, mt.task, err)
			return false
		case landed: // the gate refused a lane a merge outside the app took meanwhile
			return a.record(p, event.Record{Task: mt.task, Attempt: mt.attempt, Step: event.StepMerged, Kind: event.KindFact},
				event.MergedData{Outside: true})
		}
		return a.needsYou(p, &mt, mt.needs.cause, mt.needs.why)
	}
}

// pickAccepted publishes the candidate (row 33) once the scratch is free and no config_set is admitted; a
// role's start and the reviewer or the deep dive working hold nothing (they read their own worktree).
// This is a cheap filter at selection: scratchStep decides the admissions again at the publish's actual start, under
// the same lock that sets p.running.
func (a *App) pickAccepted(p *proj, mt mtask) step {
	if holder, _ := p.scratchWait(mt); holder != "" || p.admitting() {
		return nil
	}
	return func(ctx context.Context, fx *Loop) bool {
		return a.scratchStep(ctx, p, mt, nth(event.StepPublish, mt.pubs+1), func(ctx context.Context) { a.publish(ctx, p, fx, mt) })
	}
}

// pickPublished records the merge (row 34).
func (a *App) pickPublished(p *proj, mt mtask) step {
	return func(context.Context, *Loop) bool {
		return a.record(p, event.Record{Task: mt.task, Attempt: mt.attempt, Step: event.StepMerged, Kind: event.KindFact},
			event.MergedData{Head: mt.cand.SHA})
	}
}

// pickJob sends an open job again whose prompt failed, else watches it (rows 7–8, 31).
func (a *App) pickJob(p *proj, mt mtask) step {
	if p.log.Open(mt.jobKey()) { // its prompt failed: sent again under its key
		return func(ctx context.Context, fx *Loop) bool { return a.job(ctx, p, fx, mt, mt.job) }
	}
	return a.watchJob(p, mt)
}

// pickMerged runs the next after-merge step (rows 37–38).
func (a *App) pickMerged(p *proj, mt mtask) step {
	if mt.after >= len(afterSteps) {
		return nil // done (a step's needs-you: pick waits until obor resume)
	}
	return func(ctx context.Context, fx *Loop) bool { return a.afterStep(ctx, p, fx, mt) }
}

// pickWorking merges the target into a sent-back attempt's lane (lane.sync, row 24a), then sends its fix job and
// watches its delivery (row 24); a dispatched attempt waits for its task_done.
func (a *App) pickWorking(p *proj, mt mtask) step {
	fix := event.Key{Task: mt.task, Attempt: mt.attempt, Step: nth(event.StepFix, max(mt.fixes, 1))}
	switch {
	case mt.work != "":
		return nil // a dispatched attempt: its task_done submits it
	case mt.agent == "":
		return func(context.Context, *Loop) bool {
			return a.needsYou(p, &mt, causeFix, fmt.Sprintf("fix job %s not sent: the lane names no worker agent",
				JobID(fix)))
		}
	case mt.syncDue():
		return func(ctx context.Context, fx *Loop) bool { return a.laneSync(ctx, p, fx, mt) }
	case !mt.fixed:
		fix.Step = nth(event.StepFix, mt.fixes+1)
	case !p.log.Open(fix):
		return a.watchFix(p, mt, fix) // the same delivery timers as the work job's
	}
	return func(ctx context.Context, fx *Loop) bool { return a.fix(ctx, p, fx, mt, fix) }
}

// pickRejected deletes the pins, then tells the owner (row 29).
func (a *App) pickRejected(p *proj, mt mtask) step {
	if !p.log.Done(event.Key{Task: mt.task, Attempt: mt.attempt, Step: event.StepUnpin}) {
		return func(ctx context.Context, fx *Loop) bool { return a.unpin(ctx, p, fx, mt) }
	}
	return func(context.Context, *Loop) bool {
		return a.needsYou(p, &mt, causeRejected, "rejected by the integrator: "+mt.line)
	}
}
