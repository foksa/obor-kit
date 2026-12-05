// An agent's session as a client follows it (/api/v1): the stream's status and screen, each marked stale while its read
// is unavailable, the prose a refusal's code shows, and the page's writes apart from the stream: drafts and sends keyed
// by their target, with the client's call ids, the rule that settles them, and their storage. No framework: a page keeps
// the state it is handed.
import { ApiError, INDETERMINATE, type Client, type Reply, type StreamEvent } from "./api";
import type { AgentRow, Can, MessageEvent, MessageRow, MessagesPage, ScreenText, Unavailable } from "./types";

// WARN_MS is how long a read may fail before its view says so: a serve restart or a short hiccup heals within it, and
// until then each view keeps its last value with no warning.
export const WARN_MS = 5000;

// Failure is a read that does not answer now: the prose its warning shows, its refusal code ("": none) and since when
// it fails (ms).
export interface Failure {
  why: string;
  code: string;
  since: number;
}

// failing is a read's failure after one more failed answer (code, why) at now: a read that already fails keeps the
// time its failure began, whatever the newer answer says.
export function failing(prev: Failure | null, code: string, why: string, now: number): Failure {
  return { why, code, since: prev ? prev.since : now };
}

// warning is what failure f shows at now ("": nothing): its prose once it has lasted warnMs, or at once for a refusal
// that does not heal by itself (disabled: web control off, a config that does not load).
export function warning(f: Failure | null, now: number, warnMs = WARN_MS): string {
  if (!f) return "";
  return f.code === "disabled" || now - f.since >= warnMs ? f.why : "";
}

// Session is what the stream says of one agent: its row (null: none read yet), its last screen event (its text and
// styled form; null: none read yet), the failure of each read and of the stream itself (null: it answers), and what
// the views show of them (shown): why each value is stale ("": no warning) and the stream's refusal at its start
// (null: none shown).
export interface Session {
  row: AgentRow | null;
  screen: ScreenText | null;
  failed: { status: Failure | null; screen: Failure | null; stream: Failure | null };
  stale: { status: string; screen: string };
  refused: { code: string; text: string } | null;
}

export const emptySession = (): Session => ({
  row: null, screen: null, failed: { status: null, screen: null, stream: null }, stale: { status: "", screen: "" }, refused: null,
});

// applyEvent is s after one stream event at now: any event says the stream answers; a status or a screen is current
// again; an unavailable makes the read it names fail (the other keeps its state), as the route's contract says. What
// the views show follows from shown.
export function applyEvent(s: Session, e: StreamEvent, now: number): Session {
  const failed = { ...s.failed, stream: null };
  switch (e.event) {
    case "status":
      return { ...s, row: e.data as AgentRow, failed: { ...failed, status: null } };
    case "screen":
      return { ...s, screen: e.data as ScreenText, failed: { ...failed, screen: null } };
    case "unavailable": {
      const u = e.data as Unavailable;
      const why = u.error || u.code || "unavailable";
      if (u.read === "status") return { ...s, failed: { ...failed, status: failing(s.failed.status, u.code, why, now) } };
      if (u.read === "screen") return { ...s, failed: { ...failed, screen: failing(s.failed.screen, u.code, why, now) } };
      if (u.read === "messages") return { ...s, failed }; // the chat reader's (chatReader)
      return { ...s, failed: {
        ...failed, status: failing(s.failed.status, u.code, why, now), screen: failing(s.failed.screen, u.code, why, now),
      } };
    }
  }
  return { ...s, failed };
}

// lost is s with the stream gone at now (why, and the refusal's code when it was refused at its start): both values
// fail until the next stream's first event.
export function lost(s: Session, why: string, code: string, now: number): Session {
  return { ...s, failed: { ...s.failed, stream: failing(s.failed.stream, code, why, now) } };
}

// shown is s with what the views show at now: each value's warning is its own read's (warning), else the stream's,
// and the stream's refusal shows with the stream's warning. A failure of the status read leaves the screen's warning
// to the screen read.
export function shown(s: Session, now: number, warnMs = WARN_MS): Session {
  const stream = warning(s.failed.stream, now, warnMs);
  const f = s.failed.stream;
  return {
    ...s,
    stale: {
      status: warning(s.failed.status, now, warnMs) || stream,
      screen: warning(s.failed.screen, now, warnMs) || stream,
    },
    refused: stream && f?.code ? { code: f.code, text: refusalText(f.code, f.why) } : null,
  };
}

// statusStale is why s's row is not current now, whether its warning shows yet or not ("": current): the status
// read's failure, else the stream's. The writes' evidence reads it (observe), never the delayed warning.
export function statusStale(s: Session): string {
  return s.failed.status?.why || s.failed.stream?.why || "";
}

// nextWarning is how long from now until a failure of s that shows nothing yet would show (null: none waits).
export function nextWarning(s: Session, now: number, warnMs = WARN_MS): number | null {
  let next: number | null = null;
  for (const f of [s.failed.status, s.failed.screen, s.failed.stream]) {
    if (!f || warning(f, now, warnMs)) continue;
    const wait = f.since + warnMs - now;
    if (next === null || wait < next) next = wait;
  }
  return next;
}

const RETRY_MS = 3000; // a stream that ended or was refused is opened again after this

// followAgent keeps an agent's stream open until signal aborts, handing each new Session to onChange (shown, and again
// when a failure has lasted warnMs); a stream that ends, breaks or is refused fails both values (a refusal also
// shows as refused) and is opened again after retryMs. With a chat reader the stream wants messages too, from the
// reader's end and session once it has them, and hands the reader its events: its rows are stale while the stream's
// failure shows, current again with the next stream's first event.
export async function followAgent(
  client: Client, project: string, agent: string, signal: AbortSignal, onChange: (s: Session) => void,
  retryMs = RETRY_MS, chat?: ChatReader, warnMs = WARN_MS,
) {
  let s = emptySession();
  let chatStale = "";
  let timer: ReturnType<typeof setTimeout> | undefined;
  const show = () => {
    clearTimeout(timer);
    timer = undefined;
    if (signal.aborted) return;
    const now = Date.now();
    s = shown(s, now, warnMs);
    const why = warning(s.failed.stream, now, warnMs);
    if (chat && why !== chatStale) {
      chatStale = why;
      chat.stale(why);
    }
    onChange(s);
    const wait = nextWarning(s, now, warnMs);
    if (wait !== null) timer = setTimeout(show, wait);
  };
  signal.addEventListener("abort", () => clearTimeout(timer), { once: true });
  while (!signal.aborted) {
    let first = true;
    const on = (e: StreamEvent) => {
      if (chat && first) {
        chatStale = "";
        chat.stale("");
      }
      first = false;
      if (chat?.event(e)) {
        if (s.failed.stream) {
          s = { ...s, failed: { ...s.failed, stream: null } };
          show();
        }
        return;
      }
      s = applyEvent(s, e, Date.now());
      show();
    };
    const from = chat ? resumeFrom(chat.chat) : {};
    try {
      await client.stream(project, agent, on, signal, chat ? ["status", "screen", "messages"] : undefined, from.from, from.session);
      s = lost(s, "the stream ended", "", Date.now());
    } catch (e) {
      if (signal.aborted) return;
      const err = e as ApiError;
      s = lost(s, err.message, err.code ?? "", Date.now());
    }
    show();
    await new Promise<void>((r) => {
      const t = setTimeout(r, retryMs);
      signal.addEventListener("abort", () => { clearTimeout(t); r(); }, { once: true });
    });
  }
}

// Chat is an agent's transcript as the client holds it: the session its rows are of ("": none read yet), the rows of
// the lines from start to end (file offsets; end -1: the stream has not said where the file ends yet), whether the
// page that ends at the stream's first end was read (paged), a count of the resets (gen: a page asked before the
// last one is dropped), why the rows are stale ("": current) and why the last page back failed ("": none).
export interface Chat {
  session: string;
  rows: MessageRow[];
  start: number;
  end: number;
  paged: boolean;
  gen: number;
  stale: string;
  failed: string;
}

export const emptyChat = (): Chat =>
  ({ session: "", rows: [], start: -1, end: -1, paged: false, gen: 0, stale: "", failed: "" });

// applyMessage is c after one message event. The first event, a reset or another session starts the chat over at the
// event's end with no rows (the page back from there reads them, nextPage; at end 0 the history is empty, so already
// paged); any other event appends its rows and moves the end.
export function applyMessage(c: Chat, ev: MessageEvent): Chat {
  if (ev.reset || c.end < 0 || ev.session !== c.session) {
    return { ...emptyChat(), session: ev.session, start: ev.end, end: ev.end, paged: ev.end === 0, gen: c.gen + 1 };
  }
  const rows = ev.messages?.length ? [...c.rows, ...ev.messages] : c.rows;
  return { ...c, rows, end: ev.end, stale: "" };
}

// applyPage is c with page p before its rows, p asked in reset count gen: dropped (c unchanged) unless it is of c's
// reset and session and ends where c's rows start.
export function applyPage(c: Chat, p: MessagesPage, gen: number): Chat {
  if (gen !== c.gen || p.session !== c.session || p.end !== c.start) return c;
  return { ...c, rows: [...p.messages, ...c.rows], start: p.start, paged: true, failed: "" };
}

// pageFailed is c with why its page back, asked in reset count gen, failed (c unchanged for an older reset's page).
export function pageFailed(c: Chat, gen: number, why: string): Chat {
  return gen === c.gen ? { ...c, failed: why } : c;
}

// nextPage is the offset the page before c's rows ends at (before=), null when there is none to ask: no end known
// yet, or the rows start at the file's first line.
export function nextPage(c: Chat): number | null {
  return c.end < 0 || c.start <= 0 ? null : c.start;
}

// resumeFrom is what a stream opened again asks to follow from: c's end and session once the stream gave them.
export function resumeFrom(c: Chat): { from?: number; session?: string } {
  return c.end < 0 ? {} : { from: c.end, session: c.session };
}

// ChatReader is one agent's chat as a page follows it: followAgent hands it the stream's events (event: true for a
// message event and an unavailable of the messages read, which are its own) and the stream's state (stale), and the
// view asks for the page before its rows (more: one at a time per reset; a reset asks for its first page itself).
// onChange gets each new Chat.
export interface ChatReader {
  readonly chat: Chat;
  event(e: StreamEvent): boolean;
  stale(why: string): void;
  more(): Promise<void>;
}

export function chatReader(
  client: Client, project: string, agent: string, signal: AbortSignal, onChange: (c: Chat) => void,
): ChatReader {
  let c = emptyChat();
  let asking = -1; // the reset count of the page asked now (-1: none)
  const set = (next: Chat) => {
    if (next === c) return;
    c = next;
    onChange(c);
  };
  async function more() {
    const before = nextPage(c);
    if (before === null || asking === c.gen) return;
    const gen = c.gen;
    asking = gen;
    try {
      const p = await client.messages(project, agent, { before }, signal);
      set(applyPage(c, p, gen));
    } catch (e) {
      if (signal.aborted) return;
      set(pageFailed(c, gen, (e as Error).message));
    } finally {
      if (asking === gen) asking = -1;
    }
  }
  return {
    get chat() { return c; },
    event(e) {
      if (e.event === "unavailable" && (e.data as Unavailable).read === "messages") {
        const u = e.data as Unavailable;
        set({ ...c, stale: u.error || u.code || "unavailable" });
        return true;
      }
      if (e.event !== "message") return false;
      set(applyMessage(c, e.data as MessageEvent));
      if (!c.paged) void more();
      return true;
    },
    stale(why) {
      if (why !== c.stale) set({ ...c, stale: why });
    },
    more,
  };
}

// refusalText is what a v1 refusal shows a person, by its code; serve_down shows the server's own prose (serve not
// running, or cut off from its terminal), and so does a code it does not know (or none). internal/web's types_test.go
// holds every code the server sends to a case here.
export function refusalText(code: string, error: string): string {
  switch (code) {
    case "blocked": return "Waiting at a dialog: answer it in the terminal.";
    case "disabled": return "Web control is off for this project: turn web.control on under Setup → Web.";
    case "stopped": return "The agent is not running.";
    case "no_agent": return "No such agent here: " + error;
    case "not_identified": return "obor cannot tell which pane runs this agent now: " + error;
    case "worker": return "A lane worker takes no typed prompt: use Resume on its task.";
    case "integrator": return "The integrator takes no prompt or interrupt: obor resume its task in a shell.";
    case "too_long": return "Too long for the terminal to type in one prompt: shorten it, or put the rest in a file and name it.";
    case "serve_down": return error || "obor serve is not running for this project.";
    case "no_project": return "No such project here: " + error;
    case "bad_request": return "obor web cannot take this request: " + error;
    case "unreadable": return "obor cannot read this now: " + error;
    case "no_messages": return "No chat to read for this agent: " + error;
    case "not_blocked": return "The agent is not at a dialog now: nothing was pressed.";
    case "bad_key": return "That key is not one this dialog takes: nothing was pressed.";
    case "no_text": return "This dialog takes no typed answer: tap a choice or a key.";
    case "running": return "The agent runs already: nothing was started.";
    case "no_session": return "No session to resume: Start fresh begins a new one with its role's first prompt.";
    case "no_type": return "Its role has no model set (roles.<role> under Setup): no pane was placed. " + error;
    case "lane": return "A lane's agent starts by its dispatch, not from here.";
    case "failed": return "The start failed: " + error;
    case "indeterminate": return "No answer came: it may still land. Ask again sends the same call, never twice.";
  }
  return error;
}

// callId is a fresh call id: one per send, so serve tells a new send from a retry of the same one.
export function callId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

// Target is what a write goes to: a prompt (clear: its input line replaced first) or an interrupt to an agent, a resume
// to a task, an answer's keys to the
// dialog an agent waits at (keyed by its agent alone: one answer at a time, whichever keys it pressed; its draft is
// the free-text answer typed for that dialog), a start of a
// stopped agent (keyed by its agent alone too: a fresh start replaces a plain one's refusal). A draft and a send
// belong to their target, never to the row the stream shows now.
export type Target =
  | { kind: "prompt"; agent: string; clear?: boolean }
  | { kind: "interrupt"; agent: string }
  | { kind: "answer"; agent: string; keys: string[] }
  | { kind: "start"; agent: string; fresh: boolean }
  | { kind: "resume"; task: string };

export const targetKey = (t: Target): string => (t.kind === "resume" ? `resume ${t.task}` : `${t.kind} ${t.agent}`);

// targetLabel is a target as a person reads it: "Prompt pj-lead", "Interrupt pj-lead", "Answer pj-lead", "Start
// pj-lead", "Resume T-01".
export function targetLabel(t: Target): string {
  if (t.kind === "resume") return "Resume " + t.task;
  if (t.kind === "answer") return "Answer " + t.agent;
  if (t.kind === "start") return "Start " + t.agent;
  return (t.kind === "prompt" ? "Prompt " : "Interrupt ") + t.agent;
}

// SendState is where a send stands: pending (no answer yet), done (serve's reply), refused (serve or obor web said no:
// sending it again is a new send), indeterminate (no answer could be read, so it may have landed: Retry sends it again
// with the same call id and gets serve's first answer).
export type SendState = "pending" | "done" | "refused" | "indeterminate";

// Sent is one send: its target, the text submitted ("" for an interrupt), its call id, its state, when its state began
// (ms; 0 while pending), and serve's reply (done) or the code and the prose a person reads (refused, indeterminate).
// blockedSeen marks a blocked refusal whose agent a fresh status has shown blocked: the Answer line speaks for it.
export interface Sent {
  target: Target;
  text: string;
  callId: string;
  state: SendState;
  reply: string;
  code: string;
  why: string;
  at: number;
  blockedSeen?: boolean;
}

// Answer is what a send's answer sets on it.
export type Answer = Pick<Sent, "state" | "reply" | "code" | "why">;

// Draft is unsent text and its target.
export interface Draft {
  target: Target;
  text: string;
}

// Writes is a page's drafts and the last send to each target, both keyed by targetKey, the sends that were done
// during this tab's life ("Sent from this page", newest first), and the target of the newest send from the console
// (last, a targetKey; absent: none), which the status line shows.
export interface Writes {
  drafts: Record<string, Draft>;
  sent: Record<string, Sent>;
  settled: Sent[];
  last?: string;
}

export const emptyWrites = (): Writes => ({ drafts: {}, sent: {}, settled: [] });

export const draftOf = (w: Writes, t: Target): string => w.drafts[targetKey(t)]?.text ?? "";

// setDraft is w with t's draft text ("": none).
export function setDraft(w: Writes, t: Target, text: string): Writes {
  const drafts = { ...w.drafts };
  if (text === "") delete drafts[targetKey(t)];
  else drafts[targetKey(t)] = { target: t, text };
  return { ...w, drafts };
}

// otherResumeDrafts is w's resume drafts for a task other than task (the lane's task now, "": none).
export function otherResumeDrafts(w: Writes, task: string): Draft[] {
  return Object.values(w.drafts).filter((d) => d.target.kind === "resume" && d.target.task !== task);
}

// endedLabel is what a resume draft whose task ended says of its delivery, from its target's last send: "" while the
// unedited draft went (the send's own outcome says it), otherwise the neutral "Draft for T-xx, which ended" (a
// dismissed receipt or an edit since then says nothing about whether the word landed).
export function endedLabel(w: Writes, d: Draft): string {
  const task = d.target.kind === "resume" ? d.target.task : "";
  const s = sentTo(w, d.target);
  if (s?.state === "done" && d.text === s.text) return "";
  return `Draft for ${task}, which ended`;
}

// answerDraftOf is agent's kept free-text answer (null: none): the answer target's draft, emptied only by a send serve
// took, so it outlasts the dialog it was typed for.
export const answerDraftOf = (w: Writes, agent: string): Draft | null =>
  w.drafts[targetKey({ kind: "answer", agent, keys: [] })] ?? null;

// answerDraftLabel is what a kept answer the Answer panel does not show says of its delivery, from its target's last
// send: "Answer may not have been sent" while that send may still land, otherwise the neutral "Answer not sent".
export const answerDraftLabel = (w: Writes, d: Draft): string =>
  unresolved(w, d.target) ? "Answer may not have been sent" : "Answer not sent";

export const sentTo = (w: Writes, t: Target): Sent | null => w.sent[targetKey(t)] ?? null;

// unresolved is whether t's last send may still land (pending or indeterminate): until it is answered, retried to an
// answer or dismissed, t takes no new send.
export function unresolved(w: Writes, t: Target): boolean {
  const s = sentTo(w, t);
  return s?.state === "pending" || s?.state === "indeterminate";
}

// begin is w with a pending send of text to t under call id id: it is t's last send now. While t's last send is
// unresolved under another call id it is w unchanged: a new send never overwrites a receipt that may have landed
// (Retry reuses its id; Dismiss drops it first).
export function begin(w: Writes, t: Target, text: string, id: string): Writes {
  if (unresolved(w, t) && sentTo(w, t)!.callId !== id) return w;
  const s: Sent = { target: t, text, callId: id, state: "pending", reply: "", code: "", why: "", at: 0 };
  return { ...w, sent: { ...w.sent, [targetKey(t)]: s } };
}

// finish is w with answer a to the send id to t, recorded at now. A send that is not t's last any more changes nothing;
// done clears t's draft only while it still equals the text submitted, so edits made since stay, and joins the
// settled list once, now: replacing, dismissing or settling the send later loses nothing. A re-ask's answer that is
// still indeterminate keeps the first indeterminate time, so the bounded re-ask has one window.
export function finish(w: Writes, t: Target, id: string, a: Answer, now = Date.now()): Writes {
  const k = targetKey(t);
  const s = w.sent[k];
  if (!s || s.callId !== id) return w;
  const at = a.state === "indeterminate" && s.state === "indeterminate" ? s.at || now : now;
  const sent: Sent = { ...s, ...a, at };
  let next: Writes = { ...w, sent: { ...w.sent, [k]: sent } };
  if (a.state !== "done") return next;
  if (!next.settled.some((o) => o.callId === id)) next = { ...next, settled: [sent, ...next.settled] };
  return draftOf(w, t) === s.text ? setDraft(next, t, "") : next;
}

// dismiss is w without t's last send; a pending one stays.
export function dismiss(w: Writes, t: Target): Writes {
  const k = targetKey(t);
  if (!w.sent[k] || w.sent[k].state === "pending") return w;
  const sent = { ...w.sent };
  delete sent[k];
  return { ...w, sent };
}

// The outcomes table (docs/ui/agent-control.md) as rules: one status line, newest wins; a message tied to the agent's
// state clears itself when that state ends; only a send that may have landed waits for the owner. The rules are pure:
// a send, the evidence the store has read (Evidence) and a clock; the store runs them after every change and at the
// next deadline (nextDeadline, nextAsk).
export const DONE_MS = 10_000; // a done line goes after this even if no status event arrives
export const BLOCKED_MS = 5_000; // a blocked refusal waits this long for the stream to report the dialog
export const REASK_EVERY_MS = 5_000; // an indeterminate send asks serve again this often
export const REASK_FOR_MS = 30_000; // and waits for the owner after this

// asking is whether an indeterminate send is still being asked: within REASK_FOR_MS of the first answer that did not
// come. After that it stays shown and waits for the owner (Ask again or Discard).
export function asking(s: Sent, now = Date.now()): boolean {
  return s.state === "indeterminate" && now - s.at < REASK_FOR_MS;
}

// nextAsk is when an indeterminate send is asked again after time after (ms): the next REASK_EVERY_MS step from its
// first indeterminate answer (s.at), at most REASK_FOR_MS after it; 0 when its window has no step left (or s is not
// indeterminate).
export function nextAsk(s: Sent, after: number): number {
  if (s.state !== "indeterminate") return 0;
  const t = s.at + (Math.floor(Math.max(0, after - s.at) / REASK_EVERY_MS) + 1) * REASK_EVERY_MS;
  return t <= s.at + REASK_FOR_MS ? t : 0;
}

// Seen is one agent's newest status row as the store read it: the row, when that row was first read fresh (ms), and
// why the status read is stale now ("": fresh).
export interface Seen {
  row: AgentRow;
  at: number;
  stale: string;
}

// Evidence is what the store has read of the project's agents: each agent's newest row, keyed by agent name, and when
// the project's newest fresh status row came (ms; 0: none).
export interface Evidence {
  rows: Record<string, Seen>;
  status: number;
}

export const noEvidence = (): Evidence => ({ rows: {}, status: 0 });

// observe is ev after one read of agent's status (a stream event: the session's row and its status staleness) at now.
// A fresh row becomes the agent's newest, read now, and the project's newest fresh status (the same row read again
// keeps its time: a screen event adds nothing); a stale read keeps the row but marks it stale, so it settles nothing
// until a fresh one comes.
export function observe(ev: Evidence, agent: string, row: AgentRow | null, stale: string, now: number): Evidence {
  const prev = ev.rows[agent];
  if (stale === "") {
    if (!row || (prev && prev.row === row && prev.stale === "")) return ev;
    return { rows: { ...ev.rows, [agent]: { row, at: now, stale: "" } }, status: now };
  }
  if (!prev || prev.stale === stale) return ev;
  return { ...ev, rows: { ...ev.rows, [agent]: { ...prev, stale } } };
}

// markStale is ev with agent's row marked stale (why), so it settles nothing until a fresh observation replaces it; a row
// already stale keeps its own reason. The store marks the last row of an agent no page subscribes to any more.
export function markStale(ev: Evidence, agent: string, why: string): Evidence {
  const prev = ev.rows[agent];
  if (!prev || prev.stale !== "") return ev;
  return { ...ev, rows: { ...ev.rows, [agent]: { ...prev, stale: why } } };
}

// interruptSeen is whether a status began after the interrupt's answer: the next status, which ends "Turn ended".
const interruptSeen = (s: Sent, row: AgentRow): boolean => row.since !== undefined && row.since * 1000 >= s.at;

export const isBlockedRefusal = (s: Sent): boolean => s.state === "refused" && s.code === "blocked";

// ownRow is whether row is the agent s went to: a prompt's or an interrupt's agent, a resume's task.
const ownRow = (s: Sent, row: AgentRow): boolean =>
  s.target.kind === "resume" ? row.task === s.target.task : row.name === s.target.agent;

// ownSeen is the newest fresh row of s's own target (null: none): another agent's row, or a row whose status read is
// stale now, is no evidence for s.
function ownSeen(ev: Evidence, s: Sent): Seen | null {
  let best: Seen | null = null;
  for (const e of Object.values(ev.rows)) {
    if (e.stale !== "" || !ownRow(s, e.row)) continue;
    if (!best || e.at > best.at) best = e;
  }
  return best;
}

// afterBlocked is a blocked refusal after one settle (null: gone). Only its own agent's fresh row moves it, whenever
// that row was read: a blocked row marks it blockedSeen (the Answer line takes over); a row that is not blocked drops
// it once the dialog was seen and ended, or once BLOCKED_MS has passed since the refusal without the stream reporting
// the dialog. With no fresh row of its own (none read, or the status read stale) it stays as it is.
export function afterBlocked(s: Sent, ev: Evidence, now = Date.now()): Sent | null {
  const seen = ownSeen(ev, s);
  if (!seen) return s;
  if (seen.row.status === "blocked") return s.blockedSeen ? s : { ...s, blockedSeen: true };
  return s.blockedSeen || now - s.at >= BLOCKED_MS ? null : s;
}

// anyVerb is whether c holds a write verb (prompt, interrupt, resume, answer or start): none is web control off, the
// one rule giving every role class a verb while it is on.
export const anyVerb = (c: Can): boolean => c.prompt || c.interrupt || c.resume || c.answer || c.start;

// gone is whether a send's outcome has gone away by now, by the outcomes table, on its own target's fresh row read
// since its answer: a done send once the agent works or after DONE_MS (an interrupt's on the next status); a refusal
// once its cause ended (a blocked one by afterBlocked, an answer's not_blocked once the row is not blocked, a pane again,
// web control on, and serve_down, project-wide, on any fresh status of the project since); never a pending or
// indeterminate one, nor a refusal that only Dismiss clears.
export function gone(s: Sent, ev: Evidence, now = Date.now()): boolean {
  const seen = ownSeen(ev, s);
  const row = seen && seen.at >= s.at ? seen.row : null;
  if (s.state === "done") {
    if (s.target.kind === "interrupt") return (!!seen && interruptSeen(s, seen.row)) || now - s.at >= DONE_MS;
    return row?.status === "working" || now - s.at >= DONE_MS;
  }
  if (s.state !== "refused") return false;
  switch (s.code) {
    case "blocked": return afterBlocked(s, ev, now) === null;
    case "not_blocked": return !!row && row.status !== "blocked";
    case "stopped":
    case "not_identified": return !!row?.status && row.status !== "stopped";
    case "disabled": return !!row && anyVerb(row.can);
    case "serve_down": return ev.status > 0 && ev.status >= s.at;
  }
  return false;
}

// settle is w without the sends whose outcomes have gone away by now, a blocked refusal marked as afterBlocked says.
export function settle(w: Writes, ev: Evidence, now = Date.now()): Writes {
  let next = w;
  for (const [k, s] of Object.entries(w.sent)) {
    if (isBlockedRefusal(s)) {
      const after = afterBlocked(s, ev, now);
      if (after === s) continue;
      if (after) {
        next = { ...next, sent: { ...next.sent, [k]: after } };
        continue;
      }
    } else if (!gone(s, ev, now)) continue;
    next = dismiss(next, s.target);
  }
  return next;
}

// nextDeadline is the next time after now (ms) a send's outcome may go by the clock alone (0: none): a done line's
// DONE_MS, a blocked refusal's BLOCKED_MS while the dialog was not seen. The store settles again then, with the
// evidence it holds.
export function nextDeadline(w: Writes, now: number): number {
  let due = 0;
  for (const s of Object.values(w.sent)) {
    let t = 0;
    if (s.state === "done") t = s.at + DONE_MS;
    else if (isBlockedRefusal(s) && !s.blockedSeen) t = s.at + BLOCKED_MS;
    if (t > now && (!due || t < due)) due = t;
  }
  return due;
}

const open = (s: Sent) => s.state === "pending" || s.state === "indeterminate";

// shownSend is the one send the status line shows on the console of the agent whose row is row: the newest (w.last)
// unless another may still land, which then waits in its place. Every target's send shows (the slot labels another
// target's), except a blocked refusal to this agent (or its task) while the row is blocked or the dialog was seen:
// the agent's Answer line speaks for it.
export function shownSend(w: Writes, row: AgentRow | null): Sent | null {
  const answered = (s: Sent) => isBlockedRefusal(s) && !!row && ownRow(s, row) && (!!s.blockedSeen || row.status === "blocked");
  const all = Object.values(w.sent).filter((s) => !answered(s));
  const newest = w.last ? all.find((s) => targetKey(s.target) === w.last) ?? null : null;
  const waiting = all.filter(open);
  if (newest && (open(newest) || !waiting.length)) return newest;
  return waiting[0] ?? newest;
}

// tooLong is whether text is past a prompt's byte limit (0: no limit): the prompt box says so while typing and never
// sends it.
export function tooLong(text: string, limit: number): boolean {
  return limit > 0 && new TextEncoder().encode(text).length > limit;
}

// An answer key's line (N1, docs/ui/agent-control.md): shown while the screen catches up, gone on the stream's next
// status or screen. noteGone compares the note's time (ms) with that event's time.
export const answerNote = (keys: string[]): string => `Pressed ${keys.join(" ")} · waiting for the screen`;
export const noteGone = (at: number, eventAt: number): boolean => eventAt > at;

// restoreWrites is saved writes as a page can use them: its drafts, sends and newest target come back (a save without
// one takes the target of its newest send by time), and a send saved as pending or indeterminate comes back
// indeterminate with its re-ask window over, because no request is behind it any more: it may have landed, so it waits
// for the owner: Ask again asks with its call id (serve's first answer) and Discard drops it. A value that is not
// saved writes is an empty set.
const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object";

function restoredTarget(v: unknown): Target | null {
  if (!isRecord(v)) return null;
  if (v.kind === "prompt" && typeof v.agent === "string" && v.agent) {
    return v.clear === true ? { kind: "prompt", agent: v.agent, clear: true } : { kind: "prompt", agent: v.agent };
  }
  if (v.kind === "interrupt" && typeof v.agent === "string" && v.agent) return { kind: "interrupt", agent: v.agent };
  if (v.kind === "answer" && typeof v.agent === "string" && v.agent && Array.isArray(v.keys) &&
    v.keys.every((k) => typeof k === "string")) {
    return { kind: "answer", agent: v.agent, keys: v.keys as string[] };
  }
  if (v.kind === "start" && typeof v.agent === "string" && v.agent) return { kind: "start", agent: v.agent, fresh: v.fresh === true };
  if (v.kind === "resume" && typeof v.task === "string" && v.task) return { kind: "resume", task: v.task };
  return null;
}

function restoredSent(v: unknown): Sent | null {
  if (!isRecord(v)) return null;
  const target = restoredTarget(v.target);
  const state = v.state;
  if (!target) return null;
  if (state !== "done" && state !== "refused" && state !== "pending" && state !== "indeterminate") return null;
  return {
    target,
    text: typeof v.text === "string" ? v.text : "",
    callId: typeof v.callId === "string" ? v.callId : "",
    state: state === "pending" ? "indeterminate" : state,
    reply: typeof v.reply === "string" ? v.reply : "",
    code: typeof v.code === "string" ? v.code : "",
    why: typeof v.why === "string" ? v.why : "",
    at: state !== "pending" && state !== "indeterminate" && typeof v.at === "number" && Number.isFinite(v.at) ? v.at : 0,
    ...(v.blockedSeen === true ? { blockedSeen: true } : {}),
  };
}

export function restoreWrites(data: unknown): Writes {
  const w = emptyWrites();
  if (!isRecord(data)) return w;
  if (isRecord(data.drafts)) {
    for (const v of Object.values(data.drafts)) {
      if (!isRecord(v)) continue;
      const target = restoredTarget(v.target);
      if (target && typeof v.text === "string" && v.text !== "") w.drafts[targetKey(target)] = { target, text: v.text };
    }
  }
  if (isRecord(data.sent)) {
    for (const v of Object.values(data.sent)) {
      const s = restoredSent(v);
      if (s) w.sent[targetKey(s.target)] = s;
    }
  }
  if (Array.isArray(data.settled)) {
    for (const v of data.settled) {
      const s = restoredSent(v);
      if (s?.state === "done") w.settled.push(s);
    }
  }
  if (typeof data.last === "string" && data.last) w.last = data.last;
  else {
    const newest = Object.values(w.sent).reduce<Sent | null>((n, s) => (!n || s.at > n.at ? s : n), null);
    if (newest) w.last = targetKey(newest.target);
  }
  return w;
}

// answerOf is a write's answer as a send's state: serve's reply is done; the indeterminate code, an answer that never
// came (network) or a failure that is no ApiError is indeterminate; any other refusal is refused, with its code's prose.
export async function answerOf(reply: Promise<Reply>): Promise<Answer> {
  try {
    const r = await reply;
    return { state: "done", reply: r.reply, code: "", why: "" };
  } catch (e) {
    if (!(e instanceof ApiError)) return { state: "indeterminate", reply: "", code: "", why: (e as Error).message };
    const state = e.network || e.code === INDETERMINATE ? "indeterminate" : "refused";
    return { state, reply: "", code: e.code, why: refusalText(e.code, e.message) };
  }
}

// Write sends text to t with call id (an answer: t's keys, then text when not ""): serve's reply, or the ApiError of a
// refusal or of an answer that never came.
export type Write = (t: Target, text: string, callId: string) => Promise<Reply>;

// writeTo is the Write of project's v1 write routes on client.
export function writeTo(client: Client, project: string): Write {
  return (t, text, call_id) => {
    switch (t.kind) {
      case "prompt": return client.prompt({ project, agent: t.agent, text, call_id, ...(t.clear ? { clear: true } : {}) });
      case "interrupt": return client.interrupt({ project, agent: t.agent, call_id });
      case "answer": return client.answer(project, t.agent, t.keys, text, call_id);
      case "start": return client.start({ project, agent: t.agent, fresh: t.fresh, call_id });
      case "resume": return client.resume({ project, task: t.task, text, call_id });
    }
  };
}

// sendWrite is one send of text to t under call id on the Writes get reads and set keeps: it is recorded pending, and
// its answer is recorded on the Writes as they are when it comes (a draft edited meanwhile stays as edited). A new
// send takes a fresh id (callId); a retry of an indeterminate send takes its own. A new send to a target whose last
// send is unresolved is not sent at all (begin keeps that receipt). It resolves to the send's answer, or null when
// nothing was sent.
export async function sendWrite(
  get: () => Writes, set: (w: Writes) => void, write: Write, t: Target, text: string, id: string,
): Promise<Answer | null> {
  const before = get();
  const next = begin(before, t, text, id);
  if (next === before) return null;
  set(next);
  const a = await answerOf(write(t, text, id));
  set(finish(get(), t, id, a));
  return a;
}
