// The API's JSON, as internal/web and internal/view write it (Go's json tags; omitempty fields optional).

export interface Background {
  pid: number;
  command: string;
  background: boolean;
  label?: string;
  age: number;
}

export interface Running {
  step: string;
  task?: string;
  command?: string;
  since: number;
  waits?: string; // a pending serve restart: what holds it, ", "-joined
  cuts?: string; // a pending serve restart past its wait: the work it cuts
}

export interface Serve {
  up: boolean;
  since?: string;
  error?: string;
  terminal: boolean;
  terminal_note?: string;
  skew?: string;
  project: boolean;
  starting?: boolean; // serve has read no terminal snapshot yet: its agents are not known
  merging: boolean;
  log_error?: string;
  pid?: number;
  launchd?: string;
}

export interface Job {
  id: string;
  delivered: boolean;
}

// Task is one task the view knows: the sections name it by id, project.tasks[id] (taskOf) has its fields.
export interface Task {
  task: string;
  title?: string;
  spec_rev?: number;
  lane?: string;
  agent?: string;
  task_state?: string;
  open?: boolean;
  phase?: string;
  waiting?: boolean; // serve's waiting predicate: the dispatch waits (its task line is the queue's)
  step?: number;
  attempt?: number;
  running?: string;
  effort?: string;
  ref?: string; // its spec's Ref: an external tracker's id
  job?: Job;
}

export interface Lane {
  lane: string;
  type: string;
  dir: string;
  branch: string | null;
  task: string | null;
  state: string;
  reason: string | null;
  done_age: number | null;
  dirty: boolean;
  paths?: string[]; // the uncommitted paths a dirty lane holds, when known: what a wait names
  warning: string | null;
  op?: string;
  agent?: string;
  agent_status?: string;
  agent_note?: string; // its agent's pane note (hc: the blocked kind and msg): shown only
  free: boolean;
  column: string;
  since?: number;
  background?: Background[];
}

export interface BriefStatus {
  to: string;
  since: number;
  delivered: boolean;
  worked?: boolean;
  stage: string; // wire.Brief*: not delivered, working, waiting, done
  text?: string; // the head of its line (serve sends at most 300 bytes)
  text_clipped?: boolean; // the line is longer than text: the agent's detail page shows it whole
}

export interface Role {
  role: string;
  agent: string;
  type?: string; // the model it runs, as the Setup page names it ("opus:high")
  status?: string;
  note?: string; // its pane's note (hc: the blocked kind and msg): shown only
  age?: number;
  brief?: BriefStatus;
  session?: string;
  background?: Background[];
}

export interface NeedsYou {
  task: string;
  reason: string;
  answer?: string;
  since?: number;
}

export interface FullCheck {
  sha: string;
  verdict: string;
  at: number;
  summary: string;
}

export interface Pause {
  until: number | null;
  reason: string;
  by?: string;
}

export interface PendingStep {
  step: string;
  task?: string;
  since: number;
  error?: string;
  failed_at?: number;
}

export interface AgentStatus {
  machine: string;
  workspace: string;
  pane: string;
  name?: string;
  agent: string;
  lane?: string;
  task?: string;
  status: string;
  // Waits is why the agent waits on the owner without a dialog, when serve derives one from its folded state (an
  // interrupted lane worker or role brief, the lead's owner-wait): the line to show and since when (epoch seconds).
  waits?: WaitStatus;
  // Question is the structured question the agent's CLI shows in its dialog, as its question hook posted it (serve
  // holds it in memory), only while status is blocked.
  question?: Question;
  // QuestionShown: with question, a screen read of serve's showed one of its question steps (not the dialog's last
  // step) while the pane is blocked this time (the row takes the question at the last step on that alone).
  question_shown?: boolean;
  // QuestionAnswered: with question, serve's record of each question's answer in its order (null: none), kept only for
  // a kind whose tab row marks no step answered (OpenCode, agy); the row's dialog.read already carries it.
  question_answered?: (boolean | null)[];
  // Asked is how the agent's last posted question ended, for 30 s after serve cleared it.
  asked?: QuestionEnd;
  note?: string; // the terminal's own line on that status (hc: the blocked kind and msg, an error's msg): shown only
  age: number;
  session?: string;
  transcript?: string;
  started?: number;
  hint?: string;
}

// WaitStatus is an agent's wait on the owner: why it waits (the line the page shows as is) and since when (epoch
// seconds, the fact's time). A blocked pane's dialog is no wait of its own.
export interface WaitStatus {
  why: string;
  since: number;
}

// Question is an agent's structured question: id the CLI's call id, its questions in the dialog's order.
export interface Question {
  id: string;
  questions: QuestionItem[];
}

// QuestionItem is one question: its header ("" for agy), its text, its options, whether several may be chosen and
// whether it allows no own answer (no_own: OpenCode's custom answers off).
export interface QuestionItem {
  header?: string;
  question: string;
  options: QuestionOption[];
  multi?: boolean;
  no_own?: boolean;
}

// QuestionOption is one option: its label and description ("" for agy).
export interface QuestionOption {
  label: string;
  description?: string;
}

// QuestionEnd is how an agent's posted question ended: its id, how (serve sent an answer into its pane in the 10 s
// before it left blocked: web; anything else: terminal) and when serve cleared it (epoch seconds).
export interface QuestionEnd {
  id: string;
  how: "web" | "terminal";
  at: number;
}

export interface MessageStatus {
  to: string;
  from?: string;
  line: string;
  age: number;
  held?: string;
}

export interface WatchStatus {
  task: string;
  by?: string;
  note?: string;
  since: number;
}

// Idle is the project's idle state: the pipeline is empty since its fact's time, what ended it, and the
// lead's acknowledgement (acked and why).
export interface Idle {
  since: number;
  last?: string;
  acked?: boolean;
  why?: string;
}

// OwnerWait is the owner-wait in force (obor idle --owner), whatever the pipeline does: what the lead waits on and
// since when (epoch seconds).
export interface OwnerWait {
  why: string;
  since: number;
}

export interface MergeItem {
  task: string;
  stage: string;
  waits_on?: string;
  why?: string;
}

export interface WaitItem {
  task: string;
  waits_on: string;
  after?: string[];
  why?: string;
  high?: boolean; // its dispatch goes first for the next free lane (Priority: high)
  level?: string;
  types?: string[];
  difficulty?: string;
  model?: string;
  since?: number;
}

export interface ReviewItem {
  after?: string[];
  waiting?: string[];
  held?: string;
  note?: string;
  by?: string;
  since: number;
  state: string;
}

// ReviewOpenStatus is the open review (wire.ReviewOpenStatus): its stage (REVIEW_STAGES, review.ts), the tasks its cycle
// covered, its fix tasks, the reviewer and its pane's status, since when the stage holds and its file once written.
export interface ReviewOpenStatus {
  id: string;
  stage: string;
  tasks?: string[];
  fixes?: ReviewFix[];
  agent?: string;
  agent_status?: string;
  since: number;
  file?: string;
}

export interface ReviewFix {
  task: string;
  state: string; // open, merged, verified, dropped, rejected
}

export interface OutboxItem {
  kind: string;
  to: string;
  from?: string;
  line?: string;
  since: number;
  delivered?: boolean;
  worked?: boolean;
  held?: string;
}

export interface Queue {
  scratch: { task: string; why: string } | null;
  merge: MergeItem[];
  waiting: WaitItem[];
  review: ReviewItem[];
  outbox: OutboxItem[];
  pause: Pause | null;
  nightly: { at: string; next: number } | null;
}

export interface Event {
  seq: number;
  ts: string;
  task?: string;
  line: string;
  bad?: boolean;
  kind: string;
}

// Cursor is /api/cursor's answer: the project's newest record's seq, what a page's first read is current past.
export interface Cursor {
  seq: number;
}

// FeedCursor is the list feed's cursor event: a project and its newest record's seq, sent first and on each change.
export interface FeedCursor {
  project: string;
  seq: number;
}

export interface ProjectView {
  serve: Serve;
  running: Running[];
  pending: PendingStep[];
  lanes: Lane[];
  tasks: Record<string, Task>;
  agents: AgentStatus[];
  roles: Role[];
  lead?: Role;
  needs_you: NeedsYou[];
  full_check: FullCheck | null;
  paused: Pause | null;
  messages: MessageStatus[];
  review?: string;
  review_open?: ReviewOpenStatus;
  watches?: WatchStatus[];
  idle?: Idle;
  owner_wait?: OwnerWait;
  queue: Queue;
  events: Event[];
  notes?: string[];
}

// LaneDot is one lane of /api/projects: enough for the fleet page's lane strip; its task's fields are Task's (a free
// lane's: its last task's id alone).
export interface LaneDot {
  lane: string;
  column: string;
  type?: string;
  free: boolean;
  since?: number;
  task: string;
  title?: string;
  spec_rev?: number;
  agent?: string;
  task_state?: string;
  open?: boolean;
  phase?: string;
  waiting?: boolean; // serve's waiting predicate: the dispatch waits (its task line is the queue's)
  step?: number;
  attempt?: number;
  running?: string;
  effort?: string;
  ref?: string; // its spec's Ref: an external tracker's id
  job?: Job;
}

// Waiting is an agent whose pane waits for the owner's input (serve's status blocked, its blocked flag) or that serve's
// status says waits on the owner: its name, role (a lane's worker: "worker", with its lane), since when (epoch seconds;
// absent: unknown), its note (what it waits for; absent: none: at a prompt, the first text of the question serve holds
// for it while proven, else its pane's note as the terminal says: hc's blocked kind and msg),
// and, for a wait on the owner, why, since when and the line to show. An agent that is both is one entry.
// WaitingAt is what a blocked agent waits at: a question serve holds for it, a permission or trust dialog, any other.
export type WaitingAt = "question" | "permission" | "trust" | "dialog";

export interface Waiting {
  agent: string;
  role: string;
  lane?: string;
  blocked?: boolean;
  since?: number;
  note?: string;
  at?: WaitingAt; // what a blocked agent waits at (absent: not blocked, or an older serve)
  waits?: string;
  waits_since?: number;
  waits_why?: string;
}

export interface ProjectsEntry {
  name: string;
  root: string;
  up: boolean;
  busy: number;
  working: number; // the agents at work: the roles' entries whose pane works
  free: number;
  needs_you: number;
  queue: number;
  running: Running[];
  roles: Role[];
  waiting: Waiting[]; // the agents blocked at a dialog or with a recorded wait on the owner, counted apart from needs_you
  background: number;
  lanes: LaneDot[];
  full_check?: FullCheck | null;
  paused?: Pause | null;
  review_open?: ReviewOpenStatus;
  owner_wait?: OwnerWait;
  events: Event[];
  error?: string;
}

export interface TaskRecord {
  seq: number;
  ts: string;
  step: string;
  kind: string;
  line?: string;
  outcome?: string; // a gate's: green, red, conflict, fail
  pass?: boolean; // a gate's pass, the outcome as a yes or no
}

export interface Prompt {
  seq: number;
  kind: string;
  job?: string;
  task?: string;
  agent: string;
  ts: string;
  text: string;
}

// TaskDetail is a task's page: its Task, then what the page adds.
export interface TaskDetail {
  task: string;
  title?: string;
  spec_rev?: number;
  lane?: string;
  agent?: string;
  task_state?: string;
  open?: boolean;
  phase?: string;
  waiting?: boolean; // serve's waiting predicate: the dispatch waits (its task line is the queue's)
  step?: number;
  attempt?: number;
  running?: string;
  effort?: string;
  ref?: string; // its spec's Ref: an external tracker's id
  job?: Job;
  dispatched_at?: number;
  spec?: string;
  gated_rev?: number;
  report?: string;
  gate_line?: string;
  gate_pass?: boolean; // the last gate's pass, from serve (never the line's wording)
  needs_you: NeedsYou[];
  records: TaskRecord[];
  jobs: Prompt[];
}

export interface AgentSession {
  agent: string;
  id: string;
  kind?: string;
  transcript?: string;
  last_write?: number;
  pane?: string;
  lane?: string;
  task?: string;
  started: number;
  source?: string;
}

export interface AgentLine {
  seq: number;
  ts: string;
  from?: string;
  line: string;
}

// Sent is one of the owner's sends to an agent, as its History lists them: the fact's time, the verb (prompt,
// interrupt, resume, answer or start), the text's length, an answer's keys in order, whether a start was fresh, where
// it was sent from, the call id, serve's reply and the text while its prompts row lives (an answer's is never kept).
export interface Sent {
  ts: string;
  verb: string;
  len?: number;
  keys?: string[];
  fresh?: boolean;
  source?: string;
  call?: string;
  reply?: string;
  text?: string;
}

export interface AgentDetail {
  agent: string;
  status?: string;
  lane?: string;
  task?: string;
  sessions: AgentSession[];
  briefs: Prompt[];
  lines: AgentLine[];
  jobs: Prompt[];
  sent: Sent[];
  background?: Background[];
}

export interface SetupLevel {
  level: string;
  types: string[];
}

// SetupType is a model ref the setup names and what runs it.
export interface SetupType {
  ref: string;
  name: string;
  kind: string;
  model: string;
  effort: string;
}

// SetupModel is a model the config knows (agents.models): its kind, model id, its kind's efforts (the list, or any
// effort: the kind's CLI states none for it or none could be read; an empty list without any_effort: no effort) and
// its pause.
export interface SetupModel {
  name: string;
  kind: string;
  model: string;
  efforts: string[];
  any_effort: boolean;
  paused: Pause | null;
}

// SetupKind is an agent kind: the args its starts get.
export interface SetupKind {
  name: string;
  args: string[];
}

export interface SetupLane {
  lane: string;
  type: string;
  agent: string;
  state: string;
  locked?: boolean;
}

export interface SetupRole {
  role: string;
  agent: string;
  type: string;
  status: string;
}

export interface DispatchCount {
  level: string;
  type: string;
  recent: number;
  all: number;
}

export interface Setup {
  difficulty: SetupLevel[];
  types: SetupType[];
  models: SetupModel[];
  kinds: SetupKind[];
  lanes: SetupLane[];
  roles: SetupRole[];
  paused: Pause | null;
  distribution: DispatchCount[];
  web_control: string; // web.control: "off" (reads only) or "on" (prompt and interrupt)
  config_rev: string;
}

// /api/help (internal/help): a command's row, a README section, and the page's whole answer.
export interface HelpCommand {
  name: string;
  usage: string;
  desc: string;
  group: string;
}

export interface HelpSection {
  title: string;
  body: string;
}

export interface Help {
  groups: string[];
  commands: HelpCommand[];
  sections: HelpSection[];
}

// TaskFixes is a fix task's Fixes: line (view.TaskFixes): the review it fixes, the line's rest, the tasks that review
// started on.
export interface TaskFixes {
  review: string;
  note?: string;
  tasks?: string[];
}

// TaskRow is one row of /api/tasks (view.TaskRow): every task the store knows, newest activity first.
export interface TaskRow {
  task: string;
  title?: string;
  rev?: number;
  difficulty?: string;
  model?: string; // the spec's Model: refs, as written
  ran?: string; // the model ref its last dispatch chose
  state: string; // waiting | running | needs-you | in the merge loop | merged | dropped | never dispatched
  lane?: string;
  attempts?: number;
  merge_sha?: string;
  merged_at?: number;
  review?: string; // the review that covered it
  fixes?: TaskFixes;
  last?: number; // last activity, epoch seconds
}

// Doc is one markdown file git tracks in a project (view.Doc): its path from the root, its title, its newest commit's
// time.
export interface Doc {
  path: string;
  title?: string; // the doc's first level-1 heading; absent: none
  updated?: number; // epoch seconds; absent: staged, not committed yet
}

// DocGroup is one directory's docs (view.DocGroup; "" the root), newest commit first.
export interface DocGroup {
  dir: string;
  docs: Doc[];
}

// DocList is /api/docs (view.DocList): the pinned docs first, then the rest by directory, at HEAD.
export interface DocList {
  head: string;
  pinned: Doc[];
  groups: DocGroup[];
}

// DocText is /api/doc: one doc's text.
export interface DocText {
  path: string;
  text: string;
}

// DocHit is one line a docs search finds (view.DocHit): the doc's path, the line's number and the line, cut around the
// hit.
export interface DocHit {
  path: string;
  line: number;
  text: string;
}

// DocHits is /api/docsearch (view.DocHits): the text searched, its hits (at most 200) and whether the cap cut them.
export interface DocHits {
  q: string;
  hits: DocHit[];
  truncated: boolean;
}

// Can is an AgentRow's verbs (/api/v1): what a client may do with the agent, never read from its kind or terminal.
export interface Can {
  screen: boolean;
  prompt: boolean;
  interrupt: boolean;
  resume: boolean; // a lane worker's task (/api/v1/task/resume), while web.control is on
  answer: boolean; // keys at a dialog (/api/v1/agent/answer; a worker's are keys only), while web.control is on
  start: boolean; // the lead's or a role agent's start while stopped (/api/v1/agent/start), while web.control is on
}

// AgentRow is one agent of /api/v1/agents and a stream's status event: its project's name when the list spans the
// machine (absent: the request's project), its role class (lead, role, drive, worker), its lane's task, its pane's
// status, note and since (epoch seconds), why it waits on the owner when serve knows (waits, waits_since, waits_why),
// its verbs, the longest prompt in bytes its terminal types whole when it can be prompted (absent: no prompt, or none
// known), and what its kind leaves in the input after an interrupt (after_interrupt) and what it does with a prompt
// typed while it works (while_working: set on a row that can be prompted; the slot offers "replace the input" only for
// "restores" and tells what a typed prompt will do from "steers", "queued" and "unknown"), and the dialog it waits at
// (set only while its status is blocked).
export interface AgentRow {
  project?: string;
  name: string;
  role: string;
  task?: string;
  status?: string;
  note?: string;
  since?: number;
  waits?: string;
  waits_since?: number;
  waits_why?: string;
  can: Can;
  prompt_max?: number;
  after_interrupt?: "empty" | "restores" | "unknown";
  while_working?: "steers" | "queued" | "unknown";
  dialog?: RowDialog;
  // question: the question the agent's CLI asks, on a stream's status row only, while that poll's screen shows one of
  // its questions or its last step (lib/question.ts validates and reads it).
  question?: RowQuestion;
  // asked: how the agent's last posted question ended, for 30 s after serve cleared it (serve's, copied).
  asked?: QuestionEnd;
}

// RowQuestion is a blocked agent's question for the Answer panel: the CLI's call id (the panel's key, and the match
// for asked) and its questions in the dialog's order.
export interface RowQuestion {
  id: string;
  questions: RowQuestionItem[];
}

// RowQuestionItem is one question of a RowQuestion: its header ("" for agy), its text, its options and whether several
// may be chosen (multi; the panel takes the read's).
export interface RowQuestionItem {
  header: string;
  question: string;
  options: QuestionOption[];
  multi: boolean;
}

// RowDialog is a blocked agent's dialog: its type as the terminal's note names it, else as the kind's rule finds it on
// the stream poll's screen ("" when neither names one); the digit of the free-text choice serve read on that screen
// (free; 0 or absent: none, and on a list row, which reads no screen) and whether that choice holds text typed in the
// terminal (typed); and what the owner's answer may send: a digit alone chooses and confirms (digits), text with Enter
// reaches the free-text choice (text: only where the screen shows one). With no type both are false: the page shows
// the keypad.
export interface RowDialog {
  type: "permission" | "question" | "trust" | "";
  free?: number;
  typed?: boolean;
  digits: boolean;
  text: boolean;
  read?: DialogRead; // a question dialog its kind's reader reads, on a stream's status row; absent: no reader (Codex)
  // with no read, while the dialog takes a digit (Codex's question, a permission or trust dialog), on a stream's status
  // row: its numbered choices as the screen draws them (digit, label, second line, the free row, the cursor), no actions
  numbered?: DialogRead;
}

// DialogRead is serve's read of a question dialog for the keys face: its steps in order (its questions, then its last
// step where it has one), the step shown (1-based; absent: not known), the step's numbered rows, whether the step is a
// multi-select as the kind's reader reads it (absent: an older serve that does not say), the actions it takes now (each
// one the answer verb's {action}), those of them that end the dialog now (closing), and the rows that leave the dialog
// (pressed as their digit); the digit of the choice the terminal's cursor is on (cursor; absent: not told), the shown
// step's question text (the posted one's while the read shows it, else the frame's title), whether the read is the
// dialog's last step (review), the free row's own text (typed) and whether its box is open (open).
export interface DialogRead {
  steps?: ReadStep[];
  step?: number;
  choices?: ReadChoice[];
  multi?: boolean;
  actions?: ReadAction[];
  closing?: ReadAction[];
  exits?: QuestionRow[];
  cursor?: number;
  question?: string;
  review?: boolean;
  typed?: string;
  open?: boolean;
}

// ReadAction is one action of the answer verb's {action} that a DialogRead may offer.
export type ReadAction = "choose" | "text" | "next" | "back" | "submit" | "go";

// ReadStep is one step of a DialogRead: its label ("": none known) and whether it has an answer as far as the screen tells
// (absent: it does not tell).
export interface ReadStep {
  label: string;
  answered?: boolean;
}

// ReadChoice is one numbered row of a DialogRead: its digit, its label (the posted question's while serve holds it),
// whether it is ticked, whether it is the free row, and its screen row (the highlight's place); the posted option's
// description while the read shows its question, and the indented rows the screen draws under it (second: a numbered
// read's).
export interface ReadChoice {
  digit: number;
  label: string;
  ticked?: boolean;
  free?: boolean;
  row?: number;
  description?: string;
  second?: string;
}

// QuestionRow is one numbered row as the reader read it: its digit, its label, whether it is ticked and its screen row.
export interface QuestionRow {
  digit: number;
  label: string;
  ticked?: boolean;
  row?: number;
}

// Attention is one item of /api/v1/attention and the feed's attention event: its project, its kind (needs_you: serve's
// needs-you fact; waiting: an agent blocked at a prompt or waiting on the owner), the agent and whether its pane is
// blocked at a dialog (waiting only), the task (a needs-you fact's, or a waiting agent's lane's), why it needs the
// owner, since when (epoch seconds; absent: unknown), and the console's route that shows it.
export interface Attention {
  project: string;
  kind: "needs_you" | "waiting";
  agent?: string;
  blocked?: boolean; // waiting only: the agent's pane is blocked at a dialog (needs you); absent: a recorded wait (waiting for you)
  task?: string;
  why: string;
  since?: number;
  url: string;
}

// ScreenText is /api/v1/agent/screen's answer and a stream's screen event: the pane's last lines as text, and the
// styled form they were read from (empty when the terminal gives none) with its format (ansi, vt or text).
export interface ScreenText {
  agent: string;
  text: string;
  styled: string;
  format: string;
}

// Unavailable is a stream's unavailable event: the read (status or screen) that failed now, its code and why;
// the list feed's event also names the project whose read failed. It makes that read's shown value stale until its own
// event arrives.
export interface Unavailable {
  code: string;
  read: string;
  project?: string; // the list feed's project whose read failed; the agent stream leaves it out
  error: string;
}

// The terminal view's WebSocket (/api/v1/agent/term), as internal/web/term.go reads and writes it: the page's control
// messages, and the server's text messages.

// CtlReq is a page's control message: fit holds the pane at cols×rows, unfit gives it its size back, restore releases
// another view's Fit, newline types a new line that sends nothing, scroll moves the pane's view lines rows and bottom
// returns it to the live screen; a mouse message is a button's press, release or motion (or lines rows of wheel) on a
// cell, with alt and ctrl as held and the mode the page believed when it sent it (mode: on, the program takes the mouse
// from this view; off, a press is the page's own selection and obor web hands it to no program).
export interface CtlReq {
  type: "fit" | "unfit" | "restore" | "newline" | "scroll" | "bottom" | "mouse";
  cols?: number;
  rows?: number;
  lines?: number;
  button?: number;
  action?: "press" | "release" | "motion" | "wheel";
  col?: number;
  row?: number;
  alt?: boolean;
  ctrl?: boolean;
  mode?: "on" | "off";
}

// TermMsg is the server's plain text message: paint before bytes that redraw the screen (repaint) or come with a new
// size (0: unchanged), end when the stream ended or the socket was refused (its EndCode, none for a stream's end, and
// its error), and error when a typed write was refused.
export interface TermMsg {
  type: "paint" | "end" | "error";
  repaint?: boolean;
  cols?: number;
  rows?: number;
  code?: EndCode;
  error?: string;
}

// FitMsg is the server's Fit message: whether the terminal can size the pane alone (can) and the toggle's line (note),
// whether this view's Fit is on, the size the pane is held at (0: none), and why this view's Fit ended or was refused
// (error).
export interface FitMsg {
  type: "fit";
  can: boolean;
  on: boolean;
  cols?: number;
  rows?: number;
  note?: string;
  error?: string;
}

// ScrollMsg is the server's scroll message: how many rows above the bottom the pane's view is, or why a scroll was
// refused (error, back left out).
export interface ScrollMsg {
  type: "scroll";
  back?: number;
  error?: string;
}

// MouseMsg is the server's mouse message: which mouse reports the pane's program takes (on: presses and releases,
// motion: moves with a button held too), or why a mouse message was refused (error, the rest left out).
export interface MouseMsg {
  type: "mouse";
  on?: boolean;
  motion?: boolean;
  error?: string;
}

// EndCode is an end message's code: why the terminal view's socket closed ("" is the stream's own end, or the page's).
export type EndCode = "" | "no_agent" | "no_project" | "not_identified" | "unreadable" | "disabled";
