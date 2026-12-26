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

// OutageStatus is serve without its terminal: since when (unix seconds), and whether the terminal is not running (down) or
// refuses serve.
export interface OutageStatus {
  terminal: string;
  since: number;
  down: boolean;
}

export interface Serve {
  up: boolean;
  since?: string;
  error?: string;
  terminal: boolean;
  terminal_note?: string;
  outage?: OutageStatus;
  skew?: string;
  project: boolean;
  starting?: boolean; // serve has read no terminal snapshot yet: its agents are not known
  merging: boolean;
  log_error?: string;
  pid?: number;
  backend?: string;
  state?: string;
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
  reason: string | null; // why it is unknown or missing; on any other state: git's error, its changes were not read in time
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
  untested?: string; // agent kinds whose version differs from their last green live conformance record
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
// absent: unknown), its note (what it waits for; absent: none: at a prompt, its pane's note as the terminal says: hc's
// blocked kind and msg), and, for a wait on the owner, why, since when and the line to show. An agent that is both is
// one entry.
// WaitingAt is what a blocked agent waits at: the dialog type its pane's note names (a question, a permission or trust
// dialog), else any other.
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
  shown_new: number; // shown pages whose seen_rev is below rev
  running: Running[];
  roles: Role[];
  waiting: Waiting[]; // the agents blocked at a dialog or with a recorded wait on the owner, counted apart from needs_you
  background: number;
  lanes: LaneDot[];
  full_check?: FullCheck | null;
  paused?: Pause | null;
  review_open?: ReviewOpenStatus;
  owner_wait?: OwnerWait;
  muted: boolean | null; // notifications muted in the machine settings now (null: the settings file does not load)
  mute_until: number; // its end in Unix seconds (0: no expiry)
  mute_until_text?: string; // its end on the host's clock
  zone: string; // the host's current zone
  offset: number; // the host's UTC offset now, in seconds east
  events: Event[];
  error?: string;
}

// Shown is one file an agent showed the owner (/api/shown): an image's type (image/png; absent for the other kinds), the
// agent ("": the owner's own shell) and the task ("": none) it was shown for, when it was first shown and last shown
// again (epoch seconds), its revision and the last one the owner opened (0: never). A page of several images (kind
// images) has them in images, in the order given, and no path of its own. stays is how many of its originals, the agent's
// own files, a delete leaves: those that are not temporary.
export interface Shown {
  id: string;
  kind: "image" | "images" | "markdown" | "text" | "html";
  image_type?: string;
  images?: ShownImage[];
  title: string;
  path: string;
  agent: string;
  task: string;
  shown: number;
  updated: number;
  rev: number;
  seen_rev: number;
  bytes: number;
  stays: number;
}

// ShownImage is one image of a page of several: its type, its file's path and its size.
export interface ShownImage {
  type: string;
  path: string;
  bytes: number;
}

// ShownText is /api/shown/text: a markdown, text or HTML page's text at a revision.
export interface ShownText {
  rev: number;
  text: string;
}

// Machine is /api/machine: how many of the machine's projects run, and the names of its stopped ones (/api/projects
// leaves those out).
export interface Machine {
  running: number;
  stopped: string[];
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
  scratch?: string;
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
  intro: string;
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
  prompt: boolean;
  interrupt: boolean;
  resume: boolean; // a lane worker's task (/api/v1/task/resume), while web.control is on
  answer: boolean; // this view may type: its dialog's keys (a worker's are keys only), while web.control is on
  start: boolean; // the lead's or a role agent's start while stopped (/api/v1/agent/start), while web.control is on
}

// AgentRow is one agent of /api/v1/agents and a stream's status event: its project's name when the list spans the
// machine (absent: the request's project), its role class (lead, role, drive, worker), its lane's task, its pane's
// status, note and since (epoch seconds), why it waits on the owner when serve knows (waits, waits_since, waits_why),
// its verbs, the longest prompt in bytes its terminal types whole when it can be prompted (absent: no prompt, or none
// known), and what its kind leaves in the input after an interrupt (after_interrupt) and what it does with a prompt
// typed while it works (while_working: set on a row that can be prompted; the slot offers "replace the input" only for
// "restores" and tells what a typed prompt will do from "steers", "queued" and "unknown"), and the type of dialog it
// waits at (set only while its status is blocked).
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
}

// RowDialog is a blocked agent's dialog: its type as the terminal's note names it ("" when the note names none).
export interface RowDialog {
  type: "permission" | "question" | "trust" | "";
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

// Unavailable is a stream's unavailable event: the read (status) that failed now, its code and why;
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
// from this view; off, a press is the page's own selection and obor web hands it to no program); seen reports a
// visible, focused page showing the terminal view.
export interface CtlReq {
  type: "fit" | "unfit" | "restore" | "newline" | "scroll" | "bottom" | "mouse" | "seen";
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

// The machine settings (~/.obor/settings.json, internal/settings): the file's sparse shape, as GET /api/settings sends
// it and POST /api/settings/save takes it whole. A key left out is the default (SettingsAnswer.defaults).
// NoteKind is a kind of owner note (osnotify.Kind; lib/settings.ts KINDS lists them in Go's order).
export type NoteKind = "needs_you" | "dialog" | "lead_asks" | "idle" | "restart_failed" | "terminal_gone" | "internet_open" | "plugin";
export type NoteKinds = Partial<Record<NoteKind, boolean>>;

export interface Settings {
  version?: number;
  notifications?: Notifications;
}

// Click is what a click on a note opens on macOS (settings.Click): the target's terminal pane, obor web where that pane
// cannot be focused; or obor web's page.
export type Click = "terminal" | "web";

export interface Notifications {
  kinds?: NoteKinds;
  lead_handles_needs?: boolean;
  wait_delay?: number; // seconds, 0..3600
  click?: Click; // what a click on a note opens on macOS (absent: terminal)
  quiet?: Quiet;
  projects?: Record<string, ProjectNotes>; // by the registry's project name
}

// Quiet is the daily quiet hours, local "HH:MM" (to exclusive; to before from crosses midnight).
export interface Quiet {
  enabled?: boolean; // absent: on
  from?: string;
  to?: string;
}

// ProjectNotes is one project's entry (settings.Project): its mute ("on", or an RFC 3339 end) and its explicit kinds.
export interface ProjectNotes {
  mute?: string;
  kinds?: NoteKinds;
}

// SettingsAnswer is GET /api/settings (and a save's answer): the file, its revision, why it is not to be written
// (error, warnings: unknown keys), whether it does not load, the defaults, every listed project's row, what is left
// behind, the quiet hours now, the host's zone and its UTC offset now (seconds east), the mute menu's host-resolved ends,
// the desktop backend and whether a click on a note follows notifications.click here. An unreadable file carries no
// effective value: settings, defaults, left_behind, quiet, mute_choices and each project's state are null (each serve
// keeps the last settings it read). Every *_text is an end on the host's clock.
export interface SettingsAnswer {
  path: string;
  rev: string; // "absent" for no file
  error?: string;
  warnings: string[];
  unreadable: boolean;
  settings: Settings | null;
  defaults: Settings | null;
  projects: SettingsProject[];
  left_behind: LeftBehindProject[] | null;
  quiet: QuietStatus | null;
  zone: string;
  offset: number;
  mute_choices: MuteChoice[] | null;
  notify: NotifyInfo;
  click_focus: boolean; // a click on a note follows notifications.click on this host (macOS): the page shows the choice
}

// SettingsProject is a listed project's row: its name, whether it is stopped, and its notes (null: the file does not
// load).
export interface SettingsProject {
  name: string;
  stopped: boolean;
  state: SettingsProjectState | null;
}

// SettingsProjectState is a project's notes: muted now and until when (Unix seconds, 0: no expiry; its text on the
// host's clock), its effective kinds.
export interface SettingsProjectState {
  muted: boolean;
  mute_until: number;
  mute_until_text?: string;
  kinds: NoteKinds;
}

// LeftBehindProject is an entry for a name no listed project has: what it holds (a timed mute that holds: its end on the
// host's clock).
export interface LeftBehindProject {
  name: string;
  mute?: string;
  mute_until_text?: string;
  kinds?: NoteKinds;
}

// QuietStatus is whether quiet hours hold now, and until when (Unix seconds, and on the host's clock).
export interface QuietStatus {
  now: boolean;
  end?: number;
  end_text?: string;
}

// MuteChoice is one end the mute menu offers (id 1h, 3h, quiet, indefinite): its end (Unix seconds, 0: none; its text on
// the host's clock) and the exact value the file takes for it.
export interface MuteChoice {
  id: string;
  until: number;
  until_text?: string;
  mute: string;
}

// NotifyInfo is the machine's desktop backend ("app", "dbus", "": none): on macOS whether the obor app takes notes and
// the authorization it last reported (authorized, denied, provisional, notDetermined) with its age in seconds.
export interface NotifyInfo {
  backend: string;
  capable?: boolean;
  authorization?: string;
  authorization_updated?: number;
  authorization_age?: number;
}

// ReachState is whether other devices can open this obor web (web.ReachState).
export type ReachState =
  "funnel" | "listen" | "serve" | "other-port" | "no-rule" | "stopped" | "starting" | "signed-out" | "not-installed" | "could-not-ask";

// ReachAddress is one way into obor web: the direct Tailscale listener or a serve or Funnel rule that leads to it.
// Its address has no closing slash; off is the command that turns a rule off ("" for the direct listener and a rule
// in a terminal's foreground).
export interface ReachAddress {
  address: string;
  kind: "listen" | "serve" | "funnel";
  off: string;
}

// Reach is GET /api/reach: the state in Go's words (title, reason), the ways into obor web, the commands, and what
// follows them. warning comes while a way in is open; off_note follows the off commands; on_note where the on command
// is offered. addresses are the ways in, open or not.
export interface Reach {
  state: ReachState;
  title: string;
  reason: string;
  warning?: string;
  off_note?: string;
  on_note?: string;
  local?: string; // the address this machine itself opens obor web at
  name?: string;
  addresses: ReachAddress[];
  on: string;
  other_port?: number;
  other_address?: string;
}

// PluginsAnswer is GET /api/plugins and a plugin write's answer: why the list does not load (no plugin then), which obor
// web runs the plugins (other: the one with runner_pid), and each plugin in the list's order.
export interface PluginsAnswer {
  error?: string;
  runner: "here" | "other" | "none";
  runner_pid?: number;
  plugins: PluginRow[];
}

// PluginRow is one plugin: what the list and its manifest say, its state with obor's reason, and its settings. A manifest
// that does not load (manifest_error) leaves the rest of it empty. installation is a hash of what is installed and of its
// settings' keys and types: what an edit was typed for. rev is the revision of that and of its settings file: a save's base.
export interface PluginRow {
  name: string;
  version: string;
  description: string;
  linked: boolean;
  source: string;
  ref?: string;
  path?: string; // the plugin's directory in the repository
  commit?: string;
  commit_date?: string;
  project?: string; // the listed project whose checkout a linked directory lies in
  enabled: boolean;
  state: string;
  reason: string;
  needs_you: boolean; // it waits for the owner
  on_save?: "start" | "restart"; // what a save of its settings does to it (absent: nothing)
  empty_required?: number; // the required settings a start would find empty
  since?: number;
  next_start?: number;
  restarts?: number;
  last_line?: string;
  refusal?: string; // why it cannot start and what to do, in the CLI's words
  manifest_error?: string;
  run: string;
  needs: PluginNeeds;
  warnings: string[];
  settings: PluginSetting[];
  settings_error?: string;
  installation: string;
  rev: string;
}

// PluginNeeds is what the author says the plugin uses.
export interface PluginNeeds {
  programs: string[];
  network: string[];
  obor: string[];
}

// PluginSetting is one setting and its stored value. A secret has set and never value; its default is the word "set".
// title is "" when the author's shows nothing. problem is why the stored value is not one the setting takes.
export interface PluginSetting {
  key: string;
  title: string;
  type: "string" | "secret" | "number" | "boolean" | "choice";
  description?: string;
  required: boolean;
  default?: string | number | boolean;
  min?: number;
  max?: number;
  choices?: PluginChoice[];
  set: boolean;
  value?: string | number | boolean;
  problem?: string;
}

export interface PluginChoice {
  value: string;
  title: string;
}

// PluginLog is GET /api/plugins/log: the log's last lines, the newest last, every stored secret as dots.
export interface PluginLog {
  lines: string[];
}

// PluginSaveRefusal is a plugin save's 400: the message of each setting that needs a change, by key.
export interface PluginSaveRefusal {
  error: string;
  errors: Record<string, string>;
}

// SettingsTestAnswer is POST /api/settings/test's answer: the backend that took the fixed note, and the note.
export interface SettingsTestAnswer {
  backend: string;
  title: string;
  body: string;
}
