package wire

import (
	"encoding/json"
	"fmt"
	"time"

	"obor/internal/project"
	"obor/internal/store"
)

// The app socket's requests: one type per method, each an Envelope and its method's fields only, its doc
// comment the method's documented request. The JSON keys are the fields' wire names ("note" carries a hold's
// why, resume's text, spec_set's what-changed …), less the keys no serve of either version reads for that
// method (a no-task method sends no empty "task", task_done and the verdicts no "pane", web pause no
// "source"); the golden test names each one and why it is unread. The wire guarantee is not byte-for-byte
// equality with an older line: every key a serve of either version reads for the method is sent, and every
// older line decodes here; a key a method does not use is ignored, as any unknown key.

// Envelope is every request's caller: who calls (its derived agent name, project.Self, and its role; both empty:
// the owner), from which project, and the call's id (a repeated id gets serve's stored reply, so every call has its
// own: NewCallID). It is embedded first in each request type, its keys flat in the request's JSON.
type Envelope struct {
	Root  string `json:"root"`
	Agent string `json:"agent"`
	Role  string `json:"role"`
	// Version is the calling binary's version.Version, stamped by the client on every call (Verdict): an empty
	// one is a binary older than the field, and serve names either difference in its refusal.
	Version string `json:"version,omitempty"`
	CallID  string `json:"call_id"`
}

// Env is the request's envelope, for a caller filling any request's identity (obor mcp, the CLI).
func (e *Envelope) Env() *Envelope { return e }

// Req is a request of the app socket: its method and its envelope. The request types implement it as pointers
// (*AcceptReq …: the client stamps the envelope's version).
type Req interface {
	Method() string
	Env() *Envelope
}

// VerdictReq is the integrator's verdict on the job it answers (its MCP tools; obor mcp fills Task and Job from the job
// job_next fetched last). Job "" answers the task's current job. Verb is the method:
//   - accept: the candidate whose patch hash Patch names may be published, Note a note for the merge log;
//   - sendback: back to the worker with its notes (Note: why; the lead's is obor resume --sendback);
//   - reject: drop the patch (a resolve job: the resolve failed; Note: why);
//   - resolved: the conflict is merged in the scratch: gate it again;
//   - hold: the owner must decide: needs-you{held: Note}, the job stays open.
//
// Reply: <VERB> <task> (job <id>). Refused: no call id or task, not the project's integrator, the task dropped, no job
// open or a stale one, a job that does not take the verb, an accept's stale patch, a sendback, reject or hold without
// its why.
type VerdictReq struct {
	Envelope
	Verb  string `json:"-"`
	Task  string `json:"task"`
	Job   string `json:"job,omitempty"`
	Patch string `json:"patch,omitempty"`
	Note  string `json:"note,omitempty"`
}

func (r VerdictReq) Method() string { return r.Verb }

// DropReq is the lead's or the owner's drop (obor drop): the task Task ended for good, whatever it waits for, Why why.
// Force also stops a busy worker; Discard discards the task's lane's uncommitted changes and unmerged commits.
// Reply: DROPPED <task>, or DROPPING <task> while its worker stops.
type DropReq struct {
	Envelope
	Task    string `json:"task"`
	Why     string `json:"note,omitempty"`
	Force   bool   `json:"force,omitempty"`
	Discard bool   `json:"discard,omitempty"`
}

func (DropReq) Method() string { return MethodDrop }

// ResumeReq is the lead's or the owner's word to the task Task (obor resume T-xx ["<text>"] [--regate|--sendback],
// ResumeArgs), or to the nightly (Task "nightly", obor resume nightly "<why>"): serve picks the action from the
// task's state (a question's answer, a stalled or stopped worker's line, a drive's line, a sendback, a needs-you's
// decision; the nightly: end its full-check RED), Text the word, Flag ResumeRegate or ResumeSendback where two fit
// ("": the action the task's state takes). Source is where it was sent from (PromptWeb: obor web; PromptCLI or "": a
// shell, the lead's or the owner's): its facts record it, and a web-sourced resume is refused (Disabled) while the
// project's web.control is off.
type ResumeReq struct {
	Envelope
	Task   string `json:"task"`
	Text   string `json:"note,omitempty"`
	Flag   string `json:"to,omitempty"`
	Source string `json:"source,omitempty"`
}

func (ResumeReq) Method() string { return MethodResume }

// DispatchReq is the lead's or the owner's dispatch (obor dispatch): Task onto Lane, else the first free lane of Types.
// Force also takes a dirty-free lane and stops the agent's background tasks; After the tasks it waits for (obor
// dispatch --after); Level is set with Types by a waiting task's re-dispatch: the spec's level they came from. Reply:
// DISPATCHED <task> → <lane> (starting), or WAITING <task> … (queued).
type DispatchReq struct {
	Envelope
	Task  string   `json:"task"`
	Lane  string   `json:"lane,omitempty"`
	Types []string `json:"types,omitempty"`
	Force bool     `json:"force,omitempty"`
	After []string `json:"after,omitempty"`
	Level string   `json:"level,omitempty"`
}

func (DispatchReq) Method() string { return MethodDispatch }

// WatchReq is the lead's or the owner's watch (obor watch): Task the task or comma list watched ("": the open watches
// listed), Note the lead's note on the watch, Clear ends its watch (--rm). Reply: WATCHING <set>, the set's outcome,
// UNWATCHED <set>, or the open watches.
type WatchReq struct {
	Envelope
	Task  string `json:"task"`
	Note  string `json:"note,omitempty"`
	Clear bool   `json:"clear,omitempty"`
}

func (WatchReq) Method() string { return MethodWatch }

// PauseReq is a pause (obor pause; pause.go): Why its why, Until its end (epoch seconds, 0: until cleared), Model the
// model it holds (obor pause --model; "": the project's pause); Clear ends the pause in force.
type PauseReq struct {
	Envelope
	Why   string `json:"note,omitempty"`
	Until int64  `json:"until,omitempty"`
	Model string `json:"model,omitempty"`
	Clear bool   `json:"clear,omitempty"`
}

func (PauseReq) Method() string { return MethodPause }

// EndStopPause is the request that ends obor stop's pause at now: the pause m says it replaced goes on while it has
// not expired, else none.
func EndStopPause(id Envelope, m project.StopMarker, now time.Time) *PauseReq {
	r := &PauseReq{Envelope: id}
	r.CallID = NewCallID()
	if m.PauseWhy != "" && (m.PauseUntil == 0 || m.PauseUntil > now.Unix()) {
		r.Why, r.Until = m.PauseWhy, m.PauseUntil
	} else {
		r.Clear = true
	}
	return r
}

// ReviewReq is the lead's review request (obor review start): After the tasks it waits for, Note the lead's note; Clear
// ends the open request.
type ReviewReq struct {
	Envelope
	Note  string   `json:"note,omitempty"`
	After []string `json:"after,omitempty"`
	Clear bool     `json:"clear,omitempty"`
}

func (ReviewReq) Method() string { return MethodReview }

// SessionReq is an agent's session that began (its SessionStart hook, a launch; sessions.go): the session as
// serve records it, the one session shape (SessionRequest builds it: the envelope's Agent is its agent). Its key is not
// the flat "session" id a request may carry: a serve of either side reads the other's request and refuses it with
// both versions named (no session), never as an unreadable request.
type SessionReq struct {
	Envelope
	Session *store.Session `json:"session_fact,omitempty"`
}

func (SessionReq) Method() string { return MethodSession }

// StartedReq is a launcher's confirmed start (launch's one success path): the envelope's agent runs in a new process now,
// fresh or resumed, whatever session it reports — a fresh Codex start with no prompt writes no rollout before its first
// prompt, so a start is no session's to report. Serve ends that agent's skew entry for it. Reply: STARTED <agent>.
type StartedReq struct {
	Envelope
}

func (StartedReq) Method() string { return MethodStarted }

// SpecSetReq is the lead's or the owner's spec (obor spec set; specs.go): Spec stored as Task's spec, Changed what
// changed. Reply: SET <task> rev <n>, or UNCHANGED <task> rev <n>, then a line naming the models a dispatch would try.
type SpecSetReq struct {
	Envelope
	Task    string `json:"task"`
	Changed string `json:"note,omitempty"`
	Spec    string `json:"spec,omitempty"`
}

func (SpecSetReq) Method() string { return MethodSpecSet }

// ConfigSetReq is the owner's setup edits (obor web, obor checks; configset.go): Changes in
// .obor/config.json, applied in order as one commit on main; Base the config.json revision (config.Rev) they were made
// on ("": not checked); Source where the owner made them ("web").
type ConfigSetReq struct {
	Envelope
	Changes []ConfigChange `json:"changes,omitempty"`
	Base    string         `json:"base,omitempty"`
	Source  string         `json:"source,omitempty"`
}

func (ConfigSetReq) Method() string { return MethodConfig }

// BackupReq asks serve to take a backup of the envelope's Root's database (obor nightly): serve is its one
// writer.
type BackupReq struct {
	Envelope
}

func (BackupReq) Method() string { return MethodBackup }

// PruneReq is obor prune (the owner's or the lead's) and the nightly's branch prune: serve deletes the task branches
// of finished tasks and the worktrees of lanes and roles the config no longer names. DryRun lists and deletes nothing;
// Unmerged adds the branches of tasks that ended unmerged over pruneUnmerged ago; Nightly is the nightly's own call
// (branches of tasks merged over pruneNightly ago, never worktrees or Unmerged). Reply: one line per deletion
// (`deleted task/T-982 (was 1a2b3c4)`), a kept worktree's line, and the summary line last (`PRUNE …`). Structured: the
// reply is a PruneReply's JSON instead of those lines, for a caller that decides from it (obor uninstall).
type PruneReq struct {
	Envelope
	DryRun     bool `json:"dry_run,omitempty"`
	Unmerged   bool `json:"unmerged,omitempty"`
	Nightly    bool `json:"nightly,omitempty"`
	Structured bool `json:"structured,omitempty"`
}

func (PruneReq) Method() string { return MethodPrune }

// PruneReply is a structured prune's reply: every task branch of the project, in git's order, whether or not it is
// checked out in a worktree. A branch that is not a task's (outside task/) is not in it.
type PruneReply struct {
	Branches []PruneBranch `json:"branches"`
}

// The states of a task as a PruneBranch reports it: its task is merged (or landed outside the app), ended unmerged
// (dropped), has not ended, or is not in serve's fold at all.
const (
	PruneMerged  = "merged"
	PruneEnded   = "unmerged"
	PruneOpen    = "open"
	PruneUnknown = "unknown"
)

// PruneBranch is a task branch of a PruneReply: its full tip sha, its task's State (a Prune* value above, whatever the
// checkout) with Ended, the time the task ended (merged or unmerged; "" for open and unknown, RFC 3339 otherwise), and
// Deletable: this request deletes the branch (DryRun: would), which is false for a checked-out branch, a task whose
// rules are not met and a delete git refused. State says what the task is, Deletable what prune does about it.
type PruneBranch struct {
	Name      string `json:"name"`
	SHA       string `json:"sha"`
	State     string `json:"state"`
	Ended     string `json:"ended,omitempty"`
	Deletable bool   `json:"deletable"`
}

// ParsePruneReply is a structured prune's reply read.
func ParsePruneReply(reply string) (PruneReply, error) {
	var r PruneReply
	if err := json.Unmarshal([]byte(reply), &r); err != nil {
		return PruneReply{}, fmt.Errorf("prune: reply is not structured (%v): serve is another version", err)
	}
	return r, nil
}

// SendReq is a line to another project's lead (obor send, obor mcp --desktop's tell_lead; messages.go): the
// envelope's Root the target project, From the sender project's name, Text the text. Desktop marks a line from the
// owner's desktop app: serve names its From "Claude desktop" and posts it with no reply (obor mcp --desktop).
type SendReq struct {
	Envelope
	Text    string `json:"note,omitempty"`
	From    string `json:"from,omitempty"`
	Desktop bool   `json:"desktop,omitempty"`
}

func (SendReq) Method() string { return MethodSend }

// BriefReq is the lead's or the owner's brief (obor brief; brief.go): To the role agent, Text the brief ("": the
// restart's first prompt carried it). Prompt is a fresh start's first prompt (a review's start, the one brief without a
// line): recorded as the start's text. Fresh (obor brief --fresh): serve stops the running agent
// and starts it fresh on the brief, once the brief is recorded.
type BriefReq struct {
	Envelope
	Text   string `json:"note,omitempty"`
	To     string `json:"to,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Fresh  bool   `json:"fresh,omitempty"`
}

func (BriefReq) Method() string { return MethodBrief }

// StoppedReq is the StopFailure hook's (stopped.go): the envelope's agent (and role) stopped, Lane a worker's
// lane, Error the API error that ended its turn and Details its details.
type StoppedReq struct {
	Envelope
	Lane    string `json:"lane,omitempty"`
	Error   string `json:"error,omitempty"`
	Details string `json:"details,omitempty"`
}

func (StoppedReq) Method() string { return MethodStopped }

// TurnReq is an agent's next turn that began or ended (its UserPromptSubmit or Stop hook; stopped.go): Lane a worker's
// lane, Ended the hook is the turn's end (Stop); false: its start (UserPromptSubmit). Running: the Stop event's
// background_tasks has running work (an artifact watch in it is none; the agent's brief is not done while it is
// the last stop's; brief.go). Unreported: a worker's Stop hook let this stop through on stop_hook_active while its
// lane's task still awaits its task_done (guard.Stop): serve records the worker's question (stopped.go).
type TurnReq struct {
	Envelope
	Lane       string `json:"lane,omitempty"`
	Ended      bool   `json:"ended,omitempty"`
	Running    bool   `json:"running,omitempty"`
	Unreported bool   `json:"unreported,omitempty"`
}

func (TurnReq) Method() string { return MethodTurn }

// LeadLinesReq is the lead's UserPromptSubmit or Stop hook's when its kind has no inbox (leadlines.go): the lines
// queued for the envelope's agent, the lead, handed over and recorded as delivered. UntilMS is the instant its call
// ends, epoch milliseconds (Verdict stamps it; 0: no deadline, an older binary): serve records the lines as handed
// only while it can answer a margin before then, and leaves them queued after (for the next hook or the inbox), never
// handing them to a hook that stopped waiting. Reply: their text, one line per row ("": nothing to hand, or the call
// ended first).
type LeadLinesReq struct {
	Envelope
	UntilMS int64 `json:"until_ms,omitempty"`
}

func (LeadLinesReq) Method() string { return MethodLeadLines }

// SetDeadline stamps the instant its call ends (DeadlineReq).
func (r *LeadLinesReq) SetDeadline(until time.Time) { r.UntilMS = until.UnixMilli() }

// DeadlineReq is a request whose answer lands on a caller that may have stopped waiting for it: the client stamps
// the call's deadline on every such request (Verdict), and serve acts only while it can answer a margin before that
// instant (LeadLinesReq: its lines would else be recorded as handed to a hook that never saw them).
type DeadlineReq interface {
	Req
	SetDeadline(until time.Time)
}

// RestartJobReq is obor restart's: the job an agent's restart carries as its wake — the job job_next would
// hand the envelope's agent (with its role; Lane a worker's lane), with the same predicate and order. Reply: that job
// id, or "" when the agent has none.
type RestartJobReq struct {
	Envelope
	Lane string `json:"lane,omitempty"`
}

func (RestartJobReq) Method() string { return MethodRestartJob }

// ExitReq is the owner's or the lead's (obor stop): serve ends gracefully, as a signal ends it and as its
// self-restart does: the envelope's Root its project, Why why. The reply is EXITING; the caller
// confirms serve down by its serve.flock and socket.
type ExitReq struct {
	Envelope
	Why string `json:"note,omitempty"`
}

func (ExitReq) Method() string { return MethodExit }

// DriveReq is the owner's or the lead's (obor drive): Name the drive's name for a new drive (a new task on the
// first free untyped lane, Types its one type reference), else Task a drive's own task (its retry; any other task
// refused). The reply is the JSON of a DriveReply: the CLI starts the drive agent.
type DriveReq struct {
	Envelope
	Task  string   `json:"task"`
	Name  string   `json:"note,omitempty"`
	Types []string `json:"types,omitempty"`
}

func (DriveReq) Method() string { return MethodDrive }

// LandReq is the owner's, the lead's or the drive agent's (obor land): Task the driving task, Report the summary its
// submission carries. The reply is LANDED <task>: submitted.
type LandReq struct {
	Envelope
	Task   string `json:"task"`
	Report string `json:"report,omitempty"`
}

func (LandReq) Method() string { return MethodLand }

// TellLeadReq is the drive agent's (obor tell-lead): Lane the drive's lane, Text the text. Serve posts
// "[obor] [obor <task> drive] <text> (reply: obor resume <task> "…")" to the lead as a lead line. The reply is TOLD ….
type TellLeadReq struct {
	Envelope
	Text string `json:"note,omitempty"`
	Lane string `json:"lane,omitempty"`
}

func (TellLeadReq) Method() string { return MethodTellLead }

// IdleReq is the lead's or the owner's (obor idle): Why the why nothing is in flight acknowledges the idle state
// ("" shows it); Owner (obor idle --owner) records an owner-wait with Why as what the lead waits on. The wait ends at
// the owner's typed prompt (OwnerTypedReq) or a plain obor idle "<why>"; a dispatch, brief or review request
// keeps it. The reply is ACKED idle: <why>, WAITING ON OWNER: <why>, or the state (NOT IDLE: <what is in flight>,
// IDLE …).
type IdleReq struct {
	Envelope
	Why   string `json:"note,omitempty"`
	Owner bool   `json:"owner,omitempty"`
}

func (IdleReq) Method() string { return MethodIdle }

// OwnerTypedReq is the lead's UserPromptSubmit hook's when the owner typed the prompt (a kind that reports typed
// prompts): it ends the owner-wait in force, acknowledging the idle key it held. Reply: ENDED wait on owner: <why>,
// or NO WAIT (nothing recorded).
type OwnerTypedReq struct {
	Envelope
}

func (OwnerTypedReq) Method() string { return MethodOwnerTyped }

// OwnerPromptReq is the owner's own prompt to an agent (obor prompt <agent> "<text>" [--clear], obor web): To the agent
// (the lead, a role agent or a drive agent), Text what the owner wrote, Source where (PromptCLI, PromptWeb), Clear to
// replace the input line first (the kind's clear keys) instead of keeping its draft and typing after it. The envelope
// names no agent or role: agents are refused. Serve types Text untagged into To's pane as it resolves it now, and
// records fact owner.prompt; to the lead it also ends the owner-wait in force. Reply: PROMPTED <agent> …. A refusal
// of the closed set carries its code (Refusal: PromptBlocked …); nothing was typed. A web-sourced prompt is refused
// (Disabled) while the project's web.control is off; a cli-sourced one is never gated.
type OwnerPromptReq struct {
	Envelope
	To     string `json:"to"`
	Text   string `json:"note"`
	Source string `json:"source"`
	Clear  bool   `json:"clear,omitempty"`
}

func (OwnerPromptReq) Method() string { return MethodOwnerPrompt }

// The sources of an owner prompt (OwnerPromptReq.Source).
const (
	PromptCLI = "cli"
	PromptWeb = "web"
)

// The codes of an owner prompt's refusal (OwnerPromptReq), a closed set a client decides on without reading the prose:
// the agent waits at a dialog, is no agent the owner prompts (none of that name, or not the lead, a role or a drive
// agent), is not running, two panes claim it, is a lane worker or the integrator (serve's job agents: obor resume
// reaches the task they work on), the text is longer than the terminal takes in one typed text, the source is the web
// while the project's web.control is off (Disabled), and serve is not running or not connected to its terminal.
const (
	PromptBlocked       = "blocked"
	PromptNoAgent       = "no_agent"
	PromptStopped       = "stopped"
	PromptNotIdentified = "not_identified"
	PromptWorker        = "worker"
	PromptIntegrator    = "integrator"
	PromptTooLong       = "too_long"
	PromptServeDown     = "serve_down"
)

// Disabled is serve's refusal of a prompt, interrupt, answer, start or resume whose source is the web while the project's
// web.control is off: the owner's shell (source cli, or none) is never gated.
const Disabled = "disabled"

// Refusal is serve's refusal with a code of its method's closed set (Answer.Code): its Error is the prose. A call no
// serve took (Absent) carries no Refusal: its code is PromptServeDown.
type Refusal struct{ Code, Text string }

func (r *Refusal) Error() string { return r.Text }

// InboxReq is an agent session's inbox registration: its SessionStart, UserPromptSubmit and Stop hooks send it before
// anything else they ask serve, every kind's the same (inbox.go). The envelope's agent runs session Session ("": the
// session serve holds as the agent's current) with inbox record Record (the kind's InboxRecord from the hook's
// environment: Claude's messaging socket and token, a plugin kind's inbox_record variables). Began: the SessionStart
// hook's (a fresh session, whose identical record is live again). Serve records it when the stored record is missing
// or differs, except that a registration which is not a SessionStart's keeps a live record of another session (the
// late hook of an older session of the agent) and records nothing; an identical record keeps its refused mark unless
// Began. Reply: RECORDED <slot>, UNCHANGED <slot>, or KEPT <slot>: live session <session>.
type InboxReq struct {
	Envelope
	Session string        `json:"session,omitempty"`
	Record  project.Inbox `json:"record"`
	Began   bool          `json:"began,omitempty"`
}

func (InboxReq) Method() string { return MethodInbox }

// ReviewCloseReq is the lead's or the owner's (obor review close): Summary the summary, Accept each accepted
// finding's line for docs/accepted.md, Force closes with fixes pending. Serve commits the close on the
// integration branch and records fact review.closed; the reply is CLOSED <subject>.
type ReviewCloseReq struct {
	Envelope
	Summary string   `json:"note,omitempty"`
	Force   bool     `json:"force,omitempty"`
	Accept  []string `json:"accept,omitempty"`
}

func (ReviewCloseReq) Method() string { return MethodReviewClose }

// EventsReq is anyone's, as status is (obor events): the event feed, the records after Seq (the last seq the
// caller has; 0: from the first record) in seq order, one Answer{Record} line each, then Answer{Reply: FeedEnd};
// Follow keeps the connection and streams each new record until the caller or serve closes it (feed.go).
type EventsReq struct {
	Envelope
	Seq    int64 `json:"seq,omitempty"`
	Follow bool  `json:"follow,omitempty"`
}

func (EventsReq) Method() string { return MethodEvents }

// JobNextReq is the MCP job_next tool's (obor mcp: the envelope from the agent's environment and cwd, a call id per
// tool call): Job the job id the wake names (that job when it is open; "" the caller's oldest), Lane the caller's lane
// (OBOR_LANE) and Pane its herdr pane, when set. The reply is the JSON of a JobReply: the caller's open job, "none", or
// superseded by a newer one.
type JobNextReq struct {
	Envelope
	Job  string `json:"job,omitempty"`
	Lane string `json:"lane,omitempty"`
	Pane string `json:"pane,omitempty"`
}

func (JobNextReq) Method() string { return MethodJobNext }

// TaskDoneReq is the MCP task_done tool's: the worker's Report submits its task (row 16), Task the task, else the one
// Lane (the caller's OBOR_LANE) holds. The reply is "submitted" or the refusal.
type TaskDoneReq struct {
	Envelope
	Task   string `json:"task"`
	Lane   string `json:"lane,omitempty"`
	Report string `json:"report,omitempty"`
}

func (TaskDoneReq) Method() string { return MethodTaskDone }

// MergePreviewReq is the MCP merge_preview tool's (the worker's): Lane the caller's lane (OBOR_LANE). The reply is the
// lane's work merged onto the target's head now, clean or its conflicts (read-only: the gate still decides).
type MergePreviewReq struct {
	Envelope
	Lane string `json:"lane,omitempty"`
}

func (MergePreviewReq) Method() string { return MethodMergePreview }

// InterruptReq is the owner's or the lead's (obor interrupt, the web's API): the agent whose turn ends, the envelope's
// Agent (this request's one exception to the envelope's caller: it names the target, not the caller; the owner and the
// web have no agent name), and Source where the caller ran it ("cli", "web"). Serve sends the agent's kind's interrupt
// keys to the pane its identity table proves and nothing else: the agent keeps running, and what the input holds after
// it is the kind's. The fact records the sender (the owner, or the lead by its role), the agent, Source, a lane worker's
// open task and the call's reply. Refused with a code (integrator, no_agent, stopped, not_identified, serve_down,
// disabled): the integrator, no call id or agent, an unknown or stopped agent, two panes claiming it, serve cut off
// from its terminal, and a web-sourced interrupt while the project's web.control is off; a source other than cli or
// web is refused with no code.
type InterruptReq struct {
	Envelope
	Source string `json:"source,omitempty"`
}

func (InterruptReq) Method() string { return MethodInterrupt }

// AnswerReq is the owner's answer at the dialog an agent waits at (obor answer <agent> <key>… [--text "<t>"], obor
// web): the envelope's Agent is the target, as InterruptReq's is (the owner and the web have no agent name; a caller
// with a role is refused), Keys the keys in order (port.AnswerKey's set), Text typed with Enter after them ("": none),
// Source where (PromptCLI, PromptWeb). Serve reads the agent's pane once and sends every key of the call behind that
// read; it records fact owner.answer (the keys and the text's length, never the text). Reply: ANSWERED <agent>
// (<keys>). A refusal carries its code (Refusal: AnswerBadKey, AnswerNotBlocked, AnswerNoText, Disabled, PromptWorker,
// PromptNoAgent, PromptStopped, PromptNotIdentified, PromptServeDown); nothing was sent. A text with no key before it
// goes only to a kind whose question takes it without a key (BareText).
type AnswerReq struct {
	Envelope
	Keys   []string `json:"keys,omitempty"`
	Text   string   `json:"text,omitempty"`
	Source string   `json:"source"`
}

func (AnswerReq) Method() string { return MethodAnswer }

// AgentStartReq is the owner's start of a stopped agent (obor web's Start): the envelope's Agent is the target, as
// InterruptReq's is (the owner and the web have no agent name; a caller with a role is refused), Source where
// (PromptCLI, PromptWeb), Fresh a new session with the role's first prompt instead of resuming the recorded one. Only
// the lead or a role agent on no lane starts this way, never the integrator; serve places a pane for one that has none
// (obor setup role's placement). The fact owner.start records the agent, the pane, Fresh, the source, the call and the
// reply. Reply: the launcher's RESTARTED <agent> (pane …, session …), with the lead's quarantine warning or a trust
// dialog's hold after it. A refusal carries its code (Refusal: Disabled, PromptIntegrator, StartLane, PromptNoAgent,
// PromptNotIdentified, PromptServeDown, PromptStopped (the project is stopped), StartRunning, StartNoSession,
// StartNoType, StartFailed); nothing was started.
type AgentStartReq struct {
	Envelope
	Source string `json:"source"`
	Fresh  bool   `json:"fresh,omitempty"`
}

func (AgentStartReq) Method() string { return MethodAgentStart }

// The codes of a start's refusal that are its own (AgentStartReq; the integrator's is PromptIntegrator: serve's job
// agent takes its work from serve): a lane's agent (a worker's dispatch, a drive's obor drive), the agent running already, the lead with no
// session to resume and no fresh start asked (Start fresh gives it its role's first prompt), a new pane for a role with
// no type (roles.<role>), and a start the launcher failed (its line says why and how to run it again).
const (
	StartLane      = "lane"
	StartRunning   = "running"
	StartNoSession = "no_session"
	StartNoType    = "no_type"
	StartFailed    = "failed"
)

// The codes of an answer's refusal that are its own (AnswerReq): a key outside the answer's set (refused before any
// read), an agent at no dialog at the read (a key would type into its input; there is no force), a text where the
// dialog takes none (a permission or trust dialog, a kind whose question has no free-text choice, a dialog the
// terminal names no type for). A text to a lane worker is PromptWorker: a worker takes keys only.
const (
	AnswerBadKey     = "bad_key"
	AnswerNotBlocked = "not_blocked"
	AnswerNoText     = "no_text"
)

// WhereReq is anyone's, as status is (launch's start decision): which pane runs agent Name in the envelope's Root's
// project, and which agent each pane of Panes runs (pane ids: a start's target, a live pane labelled Name). Serve
// answers from its identity table, rebuilt now: the reply is the JSON of a WhereReply. Refused: no agent named, no
// served project at Root.
type WhereReq struct {
	Envelope
	Name  string   `json:"name"`
	Panes []string `json:"panes,omitempty"`
}

func (WhereReq) Method() string { return MethodWhere }

// ClickFocusWait is the bound of a desktop note's click on serve (ClickFocusReq): the caller's wait and serve's own, so
// a click that cannot reach its pane by then opens obor web's page instead.
const ClickFocusWait = 3 * time.Second

// ClickFocusReq is a desktop note's click on macOS (obor web open --target): the target Kind (t a task, a an agent, p
// a project) and its ID (none for a project). Serve, which holds the project's terminal environment, resolves the
// target's agent (an agent's own name, the project's lead, the agent of the lane that holds the task and has not
// landed it), finds its pane and focuses it in the terminal, with no terminal server started for it (Rex's autostart
// is off for the whole step). Reply: the bundle id of the app that holds the pane's window, for the caller to bring
// forward ("": nothing to raise). Refused, nothing focused: no served project at Root, a kind or an id that names no
// agent, a project with no lead, a task that holds no lane, an agent with no pane, the terminal's own refusal. The caller
// sends it once (wire.Once) and bounds it by ClickFocusWait; a serve that is not running is wire.Absent.
type ClickFocusReq struct {
	Envelope
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

func (ClickFocusReq) Method() string { return MethodClickFocus }

// SeenReq is obor web's report that a visible, focused page is showing the terminal view of the envelope's Agent (the
// page's terminal socket's {"type":"seen"} message). The envelope's Agent is the target (the owner and the web have no
// agent name; a caller with a role is refused). Serve remembers agent → last seen in memory, fresh for 15 s, and counts
// the owner as looking at the agent's pane while fresh (a lane agent's dialog note keeps wait_delay). Reply: SEEN
// <agent>. Refused: no agent named, no served project at Root.
type SeenReq struct {
	Envelope
}

func (SeenReq) Method() string { return MethodSeen }

// A WaitReq's events: the agent began to wait on the owner at a dialog, that wait ended, and a turn event of the session
// (its Stop, StopFailure, UserPromptSubmit or SessionStart hook), which ends a wait whose own end never came.
const (
	WaitStart = "start"
	WaitEnd   = "end"
	WaitTurn  = "turn"
)

// WaitReq is an agent's hook on a wait on the owner (obor hook wait, and the turn hooks; app's hookwait.go): Event, the
// Session that asks (a subagent's own when it asks) and the ask's ID ("": the kind gives none; an end without one ends
// the session's wait). A start also carries the dialog's Type (question or permission) and its Text (the question; a
// permission's tool and command), Background for a question the agent works on beside, and Subagent for one a subagent
// asks in its parent's pane. Reply: WAIT <agent> open, WAIT <agent> closed, or WAIT <agent> (none closed).
type WaitReq struct {
	Envelope
	Event   string `json:"event"`
	Session string `json:"session"`
	ID      string `json:"id,omitempty"`
	Type    string `json:"type,omitempty"`
	Text    string `json:"text,omitempty"`

	Background bool `json:"background,omitempty"`
	Subagent   bool `json:"subagent,omitempty"`
}

func (WaitReq) Method() string { return MethodWait }
