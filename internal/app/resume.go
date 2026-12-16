package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"obor/internal/app/event"
	"obor/internal/app/wire"
	"slices"
	"strings"
	"time"
)

// obor resume <T-xx> ["<text>"] [--regate|--sendback] is the one verb that sends the lead's or the owner's word
// to a task; serve picks the action from the task's state (resumeAct):
//   - a worker's question in force (its Blocked: report, needs-you{asks}, row 16b): the answer, fact answered{to: the
//     worker, line "[obor answer] <text>"}, delivered in the same attempt as its kind takes a line; --regate instead
//     gates the lane as it is (a Blocked "re-gate, not my diff");
//   - a stalled or stopped worker (the watchdog's needs-you{stalled}, a stop on an API error): the text as the
//     same line; a worker that is idle with its job open, before the watchdog stalls it, takes the same line (a
//     working or blocked worker is refused, the refusal naming its status);
//   - a driving task: the text as the line to the drive agent (answered{driver}), each its own line;
//   - a green candidate, a review or resolve job out: the lead's sendback (the text its why);
//   - a merge-loop needs-you (row 40): what its cause takes: held → the decision to the integrator (reprompt), a
//     failed step → retry, a gate or publish failure → regate, an undelivered or stalled job → reprompt; a red gate or
//     sendbacks past K, or a resolve rejected → the owner's choice, --regate or --sendback.
//
// obor resume nightly "<why>" ends the nightly's full-check RED needs-you (its why the resumed fact's note).
//
// A flag only where two actions fit; one that does not fit is refused naming what would happen. The text is required
// for an answer, a line, a sendback, a hold's decision and obor resume nightly; elsewhere it is the decision the
// integrator's next job carries. One fact per action; a repeated call id gets the stored reply.

// The actions of obor resume besides the unblocked fact's (wire.ResumeRegate, ResumeReprompt, ResumeRetry).
const (
	actAnswer   = "answer"   // the worker's question: the answer line
	actLine     = "line"     // a stalled or stopped worker: the line
	actIdle     = "idle"     // a worker idle with its job open: the line
	actDrive    = "drive"    // a driving task: the line to the drive agent
	actSendback = "sendback" // the lead's sendback: the next attempt, its fix job the text
)

// resumeDoes is what obor resume does by action act, for its refusals and the needs-you lines.
func resumeDoes(act string) string {
	return map[string]string{
		actAnswer:           "sends the worker the answer",
		actLine:             "sends the worker the line",
		actIdle:             "sends the idle worker the line",
		actDrive:            "sends the drive agent the line",
		actSendback:         "sends it back to its worker",
		wire.ResumeRegate:   "gates it again",
		wire.ResumeReprompt: "sends the integrator its job anew",
		wire.ResumeRetry:    "retries the failed step",
	}[act]
}

func resumeReply(task, to, cause string) string {
	return fmt.Sprintf("RESUMED %s: %s (%s)", task, to, Dash(cause))
}

func answerReply(task, agent string) string {
	return fmt.Sprintf("ANSWERED %s: obor serve sends %s the answer", task, agent)
}

// resume answers obor resume (under a.verdicts, then a.submitMu: task_done's and land's lock, in their order):
// resumeDecide's refusal or stored reply, else its action's one fact. Every action records a fact, so the decision is
// taken under both locks: a task that moved meanwhile (a task_done decided before it: submitted) is refused
// by its state as it is now, nothing recorded, and a task_done waiting on the lock decides on the state the resume
// left (a --regate's submitted takes no submission), so a late submission never brings a gated task back.
func (a *App) resume(c wire.ResumeReq) (string, error) {
	a.verdicts.Lock()
	defer a.verdicts.Unlock()
	a.hook(hookResumeWaits)
	a.submitMu.Lock()
	defer a.submitMu.Unlock()
	a.hook(hookResumeLocked)
	if c.CallID == "" || c.Task == "" {
		return "", errors.New("resume: a call id and a task are required")
	}
	if err := a.resumeSource(c); err != nil {
		return "", err
	}
	a.mu.Lock()
	p := a.projAt(c.Root)
	if c.Task == event.NightlyTask {
		a.mu.Unlock()
		return a.resumeNightly(p, c)
	}
	act, mt, reply, err := a.resumeDecide(p, c)
	if err == nil && reply == "" && act == actSendback {
		p.held[c.Task] = actSendback // no step of the old attempt starts until the sendback has folded
	}
	a.mu.Unlock()
	if err != nil || reply != "" {
		return reply, err
	}
	c.Text = strings.TrimSpace(c.Text)
	switch act {
	case actSendback:
		return a.leadSendback(p, c, mt)
	case actAnswer, actLine, actIdle, actDrive:
		return a.resumeLine(p, c, mt, act)
	}
	d := mt.needs.fact.Fact()
	if !a.record(p, event.Record{Task: c.Task, Attempt: mt.attempt, Step: event.StepUnblocked, Kind: event.KindFact},
		event.FactData{Lane: mt.lane, Machine: Machine, Agent: c.Agent, Reason: act, Merge: true, Cause: d.Cause, Call: c.CallID,
			Note: c.Text, Source: c.Source}) {
		return "", fmt.Errorf("resume: the event log of %s refused it", p.name)
	}
	a.wake()
	return resumeReply(c.Task, act, d.Cause), nil
}

// resumeSource admits c's source: none or cli (a shell's), or web; a web-sourced resume only while the project's
// web.control is on (Disabled otherwise), except a repeated call id, whose stored reply resumeDecide answers. The owner's
// shell is never gated. The config is the call's Loop's (as an owner prompt's), read before resume takes a.mu.
func (a *App) resumeSource(c wire.ResumeReq) error {
	switch c.Source {
	case "", wire.PromptCLI:
		return nil
	case wire.PromptWeb:
	default:
		return fmt.Errorf("resume: source %q is neither %s nor %s", c.Source, wire.PromptCLI, wire.PromptWeb)
	}
	a.mu.Lock()
	p := a.projAt(c.Root)
	stored := false
	if p != nil {
		for _, m := range []string{wire.MethodResume, wire.MethodSendback} {
			_, ok := p.folded.calls[verdictStep(m, c.CallID)]
			stored = stored || ok
		}
	}
	a.mu.Unlock()
	if p == nil || stored {
		return nil
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return fmt.Errorf("resume: %v", err)
	}
	if !wire.WebControls(wire.RoleWorker, fx.Cfg).Resume {
		return refusal(wire.Disabled, "resume: obor web may not resume a task while web.control is off (set "+
			`web.control: "on" in .obor/config.json)`)
	}
	return nil
}

// resumeNightly answers obor resume nightly "<why>": the why ends the nightly's full-check RED needs-you in force (fact
// resumed, its reason the needs-you's, the why its note). A why is required and no flag fits; refused when no
// full-check RED needs-you is in force, naming the nightly needs-you that is. A repeated call id gets the stored reply.
func (a *App) resumeNightly(p *proj, c wire.ResumeReq) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("resume: no served project at %s", c.Root)
	}
	if reply, stored := p.folded.calls[verdictStep(wire.MethodResume, c.CallID)]; stored {
		return reply, nil
	}
	refused := leadOrOwner(wire.MethodResume, "resumes a task", c.Envelope)
	switch {
	case !p.merging:
		return "", mergeOff(p)
	case refused != nil:
		return "", refused
	case c.Source == wire.PromptWeb: // no lane worker holds the nightly
		return "", webNoWorker(c.Task)
	case c.Flag != "":
		return "", errors.New(`resume nightly: no flag: say the why, obor resume nightly "<why>"`)
	case strings.TrimSpace(c.Text) == "":
		return "", errors.New(`resume nightly: say the why: obor resume nightly "<why>"`)
	}
	held := ""
	for _, f := range p.folded.active[event.NightlyTask] {
		if f.Step == event.StepNeedsYou {
			held = f.Fact().Reason
		}
	}
	switch {
	case held == "":
		return "", errors.New("resume nightly: no nightly needs-you in force: nothing for it to end")
	case !strings.HasPrefix(held, redPrefix):
		return "", fmt.Errorf("resume nightly: the nightly needs-you in force is %s, not a full-check RED one", held)
	}
	d := event.FactData{Machine: Machine, Agent: c.Agent, Reason: held, Note: strings.TrimSpace(c.Text), Call: c.CallID,
		Source: c.Source}
	if !a.recordLocked(p, event.Record{Task: event.NightlyTask, Step: event.StepResumed, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("resume: the event log of %s refused it", p.name)
	}
	a.wake()
	return nightlyResumeReply(held, d.Note), nil
}

// nightlyResumeReply is obor resume nightly's reply: the full-check RED needs-you it ended and the why.
func nightlyResumeReply(reason, why string) string {
	return fmt.Sprintf("RESUMED %s: %s (%s)", event.NightlyTask, reason, why)
}

// resumeDecide is resume's decision (under mu): the action and the task as it is now, or the stored reply of the call
// id, or the refusal: the merge loop off, a caller of another role, a web-sourced resume of a task no lane worker holds
// (workerHolds), the task not open, busy, no action that fits (resumeAct), no text where its action needs one.
func (a *App) resumeDecide(p *proj, c wire.ResumeReq) (string, mtask, string, error) {
	if p == nil {
		return "", mtask{}, "", fmt.Errorf("resume: no served project at %s", c.Root)
	}
	for _, m := range []string{wire.MethodResume, wire.MethodSendback} { // a sendback's reply is stored under its own step
		if reply, stored := p.folded.calls[verdictStep(m, c.CallID)]; stored {
			return "", mtask{}, reply, nil
		}
	}
	var mt mtask
	if m := p.folded.loop[c.Task]; m != nil {
		mt = *m
	}
	refused := leadOrOwner(wire.MethodResume, "resumes a task", c.Envelope)
	switch {
	case !p.merging:
		return "", mtask{}, "", mergeOff(p)
	case refused != nil:
		return "", mtask{}, "", refused
	case c.Source == wire.PromptWeb && !p.workerHolds(mt):
		return "", mtask{}, "", webNoWorker(c.Task)
	case mt.task == "":
		return "", mtask{}, "", fmt.Errorf("resume: %s is not open in obor serve", c.Task)
	}
	if why := p.busy(c.Task); why != "" {
		return "", mtask{}, "", busyErr("resume", c.Task, why)
	}
	act, err := p.resumeAct(mt, c.Flag)
	if err != nil {
		act, err = a.idleWorkerAct(p, mt, c.Flag, err)
	}
	if err != nil {
		return "", mtask{}, "", err
	}
	if strings.TrimSpace(c.Text) == "" && p.resumeNeedsText(mt, act) {
		return "", mtask{}, "", fmt.Errorf("resume %s: say the text: obor resume %s \"<text>\" %s", c.Task, c.Task,
			resumeDoes(act))
	}
	return act, mt, "", nil
}

// workerHolds: a lane worker holds mt now (under mu), the one task a web-sourced resume takes (a lead, role or drive
// agent takes a typed prompt; the rest is obor resume's in a shell): open on a lane whose row holds it, not a drive.
func (p *proj) workerHolds(mt mtask) bool {
	return mt.task != "" && mt.lane != "" && mt.state != stMerged && !states[mt.state].ended && !mt.drive &&
		p.laneTask(mt.lane) == mt.task
}

// webNoWorker is a web-sourced resume's refusal of a task no lane worker holds (code no_agent).
func webNoWorker(task string) error {
	return refusal(wire.PromptNoAgent, "resume: no lane worker holds "+task+": obor web resumes a worker's task "+
		"(obor resume "+task+" in a shell for the rest)")
}

// resumeNeedsText: obor resume's act on mt needs a text: an answer, a line, a sendback (its why), a hold's decision.
func (p *proj) resumeNeedsText(mt mtask, act string) bool {
	switch act {
	case actAnswer, actLine, actIdle, actDrive, actSendback:
		return true
	}
	return act == wire.ResumeReprompt && mt.needs.fact.Fact().Cause == event.CauseHeld
}

// resumeAct is the action obor resume takes on mt with flag ("", regate or sendback) now (under mu), or the refusal: a
// state that takes no resume, nothing to resume, a flag that does not fit (naming what would happen), no flag where the
// owner chooses (naming both). resumeFits says which actions fit.
func (p *proj) resumeAct(mt mtask, flag string) (string, error) {
	t := mt.task
	if flag != "" && flag != wire.ResumeRegate && flag != wire.ResumeSendback {
		return "", fmt.Errorf("resume: --%s is no flag of obor resume (--regate or --sendback)", flag)
	}
	def, choice, err := p.resumeFits(mt)
	switch {
	case err != nil:
		return "", err
	case flag == "" && def != "":
		return def, nil
	case flag != "" && (flag == def || slices.Contains(choice, flag)):
		return flag, nil
	case flag == "":
		return "", fmt.Errorf("resume %s: say %s (%s)", t, flags(choice), mt.needs.fact.Fact().Reason)
	case def == "":
		return "", fmt.Errorf("resume %s: --%s does not fit (%s): say %s", t, flag, mt.needs.fact.Fact().Reason, flags(choice))
	}
	return "", fmt.Errorf("resume %s: --%s does not fit: obor resume %s %s", t, flag, t, resumeDoes(def))
}

// nothingToResume is resumeFits' refusal of a task with no question and no needs-you: the one a worker idle with its
// job open turns into a line (idleWorkerAct).
type nothingToResume string

func (e nothingToResume) Error() string { return string(e) }

// idleWorkerAct is obor resume's answer for a working task with nothing to resume (under mu: refusal err): with no
// flag and the task's job open, a worker that is idle (ready: not working, not blocked) takes the text as a line
// (actIdle); one that is working or blocked is refused, the refusal naming the worker's status. Any other refusal, and a
// worker not found in its lane (the worker start rule's), stays as it is.
func (a *App) idleWorkerAct(p *proj, mt mtask, flag string, err error) (string, error) {
	var nothing nothingToResume
	if !errors.As(err, &nothing) || flag != "" || !(mt.is(stWorking) || mt.is(stDispatched)) {
		return "", err
	}
	if _, open := mt.workerJob(); !open {
		return "", err
	}
	status := ""
	if w := p.tasks[mt.task]; w != nil {
		if at, _ := a.agentOf(p, w.lane); at.State == Identified {
			status = at.Pane.Status
		}
	}
	switch {
	case status == "":
		return "", err
	case Ready(status):
		return actIdle, nil
	}
	return "", fmt.Errorf("%w: the worker is %s", err, status)
}

// flags is the choice as obor resume's flags: "--regate or --sendback".
func flags(choice []string) string {
	out := make([]string, len(choice))
	for i, c := range choice {
		out[i] = "--" + c
	}
	return strings.Join(out, " or ")
}

// resumeFits is what obor resume may do with mt now (under mu): its default action, the flags that choose another
// (or, with no default, the owner's choice between them), or why nothing fits.
func (p *proj) resumeFits(mt mtask) (def string, choice []string, err error) {
	t, st := mt.task, mt.shown()
	if !mt.may(vResume) {
		if mt.needs.due() || states[mt.state].pick != nil && !states[mt.state].ended {
			return "", nil, fmt.Errorf("resume: %s is %s; retry when it settles", t, st)
		}
		return "", nil, fmt.Errorf("resume: %s is %s", t, st)
	}
	working := mt.is(stWorking) || mt.is(stDispatched)
	switch {
	case mt.drive && mt.is(stDriving):
		return actDrive, nil, nil
	case working && p.question(t):
		return actAnswer, []string{wire.ResumeRegate}, nil // a Blocked "re-gate, not my diff": --regate
	case working && (p.has(t, event.StepNeedsYou, reasonStalled) || p.stops(t)):
		return actLine, nil, nil
	case mt.is(stGreen) || mt.is(stAwaiting) || mt.is(stResolving): // a drive's goes back to driving (foldSendback)
		return actSendback, nil, nil
	case !mt.needs.held() && mt.drive:
		return "", nil, errors.New("resume: " + driveAnswerable(mt))
	case !mt.needs.held():
		return "", nil, nothingToResume(fmt.Sprintf("resume: %s is %s with nothing to resume (no question, no needs-you)", t, st))
	}
	d := mt.needs.fact.Fact()
	rule := mt.resumeRule(d.Cause)
	to := cmp.Or(rule.to, resumeDefaultOf(d.Cause))
	switch {
	case rule.closed:
		return "", nil, fmt.Errorf("resume: %s is rejected (%s): obor drop %s frees its lane", t, d.Reason, t)
	case to != "":
		if _, err := mt.resumeTo(t, to); err != nil {
			return "", nil, err
		}
		return to, nil, nil
	}
	if _, err := mt.resumeTo(t, wire.ResumeRegate); err == nil {
		choice = append(choice, wire.ResumeRegate)
	}
	if mt.lane != "" && mt.agent != "" { // a sendback needs a worker to send the fix job to
		choice = append(choice, wire.ResumeSendback)
	}
	if len(choice) == 0 {
		return "", nil, fmt.Errorf("resume: %s has nothing obor resume can do (%s): obor drop it", t, d.Reason)
	}
	return "", choice, nil
}

// resumeTo is the target obor resume takes for task's needs-you in mt with to, or the refusal of mt's state: a
// needs-you in force that is not a reject's, and a target that fits it (reprompt needs an integrator job of the
// attempt, retry a failed step). A question's --regate (no needs-you) gates the lane as it is.
func (mt mtask) resumeTo(task, to string) (string, error) {
	d := mt.needs.fact.Fact()
	rule := mt.resumeRule(d.Cause) // by its phase: a dispatch's step runs again, an undelivered fix job is sent anew
	switch {
	case !mt.needs.held():
		return "", fmt.Errorf("resume: %s has no needs-you of the merge loop", task)
	case rule.closed:
		return "", fmt.Errorf("resume: %s is rejected (%s): obor drop %s frees its lane", task, d.Reason, task)
	case rule.only != "" && to != rule.only:
		return "", fmt.Errorf("resume: %s left its dispatch (%s): obor resume %s retries it", task, d.Reason, task)
	case to == wire.ResumeRetry && !strings.HasSuffix(d.Cause, failedSuffix) && !rule.retry:
		return "", fmt.Errorf("resume: %s has no failed step to retry (%s)", task, d.Reason)
	case to == wire.ResumeReprompt && (rule.noReprompt || !mt.repromptable()):
		return "", fmt.Errorf("resume: %s has no integrator job to re-prompt (%s): --regate", task, d.Reason)
	}
	return to, nil
}

// repromptable: the attempt has an integrator job to send anew: its last one, or the review job of a green candidate a
// needs-you held before it was sent.
func (mt mtask) repromptable() bool { return mt.job != "" || mt.state == stGreen }

// resumeLine records obor resume's line (an answer, a stalled, stopped or idle worker's line, a drive's line): fact
// answered{to: the worker or the drive agent, line "[obor answer] <text>"}, whose fold ends the task's question and
// watchdog facts (answered) and whose line deliver sends at the agent's next idle; a drive's lines are each their own
// (a newer one ends no older), and a land or a drop closes an undelivered one unsent.
func (a *App) resumeLine(p *proj, c wire.ResumeReq, mt mtask, act string) (string, error) {
	to := mt.agent
	a.mu.Lock()
	if w := p.tasks[c.Task]; w != nil && to == "" {
		to = w.lane.Agent
	}
	a.mu.Unlock()
	if to == "" {
		return "", fmt.Errorf("resume: %s has no worker to send the line to", c.Task)
	}
	m := event.Message{To: to, From: cmp.Or(c.Agent, "owner"), Line: "[obor answer] " + c.Text, Call: c.CallID,
		Task: c.Task, Driver: act == actDrive, Source: c.Source, Reply: answerReply(c.Task, to)}
	if act == actLine || act == actIdle {
		m.Reply = resumeReply(c.Task, wire.ResumeReprompt, reasonStalled)
		switch {
		case act == actIdle:
			m.Reply = resumeReply(c.Task, wire.ResumeReprompt, "worker idle")
		case p.stops(c.Task):
			m.Reply = resumeReply(c.Task, wire.ResumeReprompt, causeStopped)
		}
	}
	cfg, _ := p.cfgNow() // the note's: a config that does not load names no stopped role agent
	if note := a.unnamed(p, cfg, to, ""); note != "" && act != actLine && act != actIdle {
		m.Reply += " (" + note + ")"
	}
	if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepAnswered, Kind: event.KindFact}, m) {
		return "", fmt.Errorf("resume: the event log of %s refused it", p.name)
	}
	a.logf("%s %s by %s", p.name, m.Reply, Dash(c.Agent))
	a.wake()
	return m.Reply, nil
}

// leadSendback records the lead's or the owner's sendback of a task (obor resume's actSendback; c.Text: why),
// under a.verdicts, the task held (p.held) since the decision: the integrator's sendback transition, from a green
// candidate, an open job (awaiting-accept, resolving) or a needs-you of the owner's choice. The fold ends the job, the
// candidate and the needs-you and starts the next attempt; the merge loop sends the worker its fix job. K is the
// integrator's bound, not the lead's.
func (a *App) leadSendback(p *proj, c wire.ResumeReq, mt mtask) (string, error) {
	defer a.release(p, c.Task, actSendback)
	method := wire.MethodSendback
	job := ""
	reply := fmt.Sprintf("SENDBACK %s (attempt %d, %s)", c.Task, mt.attempt, mt.shown())
	if mt.openJob() {
		job = JobID(mt.jobKey())
		reply = fmt.Sprintf("SENDBACK %s (job %s)", c.Task, job)
	}
	in := event.Intent{Key: event.Key{Task: c.Task, Attempt: mt.attempt, Step: verdictStep(method, c.CallID)},
		Class: event.ClassFact, Data: event.Verdict{Job: job, Caller: c.Agent, Note: c.Text, Source: c.Source}}
	a.mu.Lock()
	r, err := a.verdictRecord(p, in, event.VerdictResult{Job: job, Reply: reply, Note: c.Text, Lead: true})
	if err != nil {
		a.mu.Unlock()
		return "", err
	}
	var v event.VerdictResult
	_ = json.Unmarshal(r.Data, &v)
	a.mu.Unlock()
	a.logf("%s %s by %s", p.name, v.Reply, Dash(c.Agent))
	a.wake()
	return v.Reply, nil
}

// driveAnswerable is why a drive cannot take the lead's line now (under mu; "": it can): only while it is driving; a
// drive that is dispatched (not yet driving) or landed (submitted, a gate, a review, a needs-you) has no line path
// until the merge loop sends it back to driving. obor resume and obor tell-lead share it: the reply tell-lead
// advertises must be one the drive can get.
func driveAnswerable(mt mtask) string {
	if mt.is(stDriving) {
		return ""
	}
	return fmt.Sprintf("%s is %s (landed: gate, review and merge follow; the lead cannot answer a drive until it is "+
		"driving again)", mt.task, mt.shown())
}

// answered ends task's question (an answer's fold): all its watchdog facts end, the question with them, and its
// worker's interrupt; the stall timer starts afresh (a reset event: the time the worker waited on its question is no
// stall).
func (p *proj) answered(task string) {
	p.clear(task)
	p.waitMeets(task, waitAnswered)
	if w := p.tasks[task]; w != nil {
		w.quietSince, w.seenWrite = time.Time{}, time.Time{}
	}
}
