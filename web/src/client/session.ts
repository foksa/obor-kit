// An agent's session as a client follows it (/api/v1): the stream's status and screen, each marked stale while its read
// is unavailable, the prose a refusal's code shows, and the page's writes apart from the stream: drafts and sends keyed
// by their target, with the client's call ids, the rule that settles them, and their storage. No framework: a page keeps
// the state it is handed.
import { ApiError, INDETERMINATE, type Client, type Reply, type StreamEvent } from "./api";
import type { AgentRow, ScreenText, Unavailable } from "./types";

// Session is what the stream says of one agent: its row (null: none read yet), its screen (null: none read yet), why
// each shown value is stale ("": current), and the stream's refusal at its start (null: none).
export interface Session {
  row: AgentRow | null;
  screen: string | null;
  stale: { status: string; screen: string };
  refused: { code: string; text: string } | null;
}

export const emptySession = (): Session => ({ row: null, screen: null, stale: { status: "", screen: "" }, refused: null });

// applyEvent is s after one stream event: a status or a screen is current again; an unavailable makes the read it
// names stale (the other keeps its state), as the route's contract says.
export function applyEvent(s: Session, e: StreamEvent): Session {
  switch (e.event) {
    case "status":
      return { ...s, row: e.data as AgentRow, stale: { ...s.stale, status: "" }, refused: null };
    case "screen":
      return { ...s, screen: (e.data as ScreenText).text, stale: { ...s.stale, screen: "" }, refused: null };
    case "unavailable": {
      const u = e.data as Unavailable;
      const why = u.error || u.code || "unavailable";
      if (u.read === "status") return { ...s, stale: { ...s.stale, status: why } };
      if (u.read === "screen") return { ...s, stale: { ...s.stale, screen: why } };
      return { ...s, stale: { status: why, screen: why } };
    }
  }
  return s;
}

// lost is s with the stream gone (why): both shown values are stale until their events arrive again.
export function lost(s: Session, why: string): Session {
  return { ...s, stale: { status: why, screen: why } };
}

const RETRY_MS = 3000; // a stream that ended or was refused is opened again after this

// followAgent keeps an agent's stream open until signal aborts, handing each new Session to onChange; a stream that
// ends, breaks or is refused marks both values stale (a refusal also as refused) and is opened again after retryMs.
export async function followAgent(
  client: Client, project: string, agent: string, signal: AbortSignal, onChange: (s: Session) => void,
  retryMs = RETRY_MS,
) {
  let s = emptySession();
  while (!signal.aborted) {
    try {
      await client.stream(project, agent, (e) => { s = applyEvent(s, e); onChange(s); }, signal);
      s = lost(s, "the stream ended");
    } catch (e) {
      if (signal.aborted) return;
      const err = e as ApiError;
      s = lost(s, err.message);
      if (err.code) s = { ...s, refused: { code: err.code, text: refusalText(err.code, err.message) } };
    }
    onChange(s);
    await new Promise<void>((r) => {
      const t = setTimeout(r, retryMs);
      signal.addEventListener("abort", () => { clearTimeout(t); r(); }, { once: true });
    });
  }
}

// refusalText is what a v1 refusal shows a person, by its code; a code it does not know (or none) shows the server's
// own prose.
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
    case "serve_down": return "obor serve is not running for this project.";
    case "indeterminate": return "No answer came: it may still land. Ask again sends the same call, never twice.";
  }
  return error;
}

// callId is a fresh call id: one per send, so serve tells a new send from a retry of the same one.
export function callId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

// Target is what a write goes to: a prompt or an interrupt to an agent, a resume to a task. A draft and a send belong
// to their target, never to the row the stream shows now.
export type Target =
  | { kind: "prompt"; agent: string }
  | { kind: "interrupt"; agent: string }
  | { kind: "resume"; task: string };

export const targetKey = (t: Target): string => (t.kind === "resume" ? `resume ${t.task}` : `${t.kind} ${t.agent}`);

// targetLabel is a target as a person reads it: "Prompt pj-lead", "Interrupt pj-lead", "Resume T-01".
export function targetLabel(t: Target): string {
  if (t.kind === "resume") return "Resume " + t.task;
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

// Writes is a page's drafts and the last send to each target, both keyed by targetKey, and the sends that settled
// during this page's life ("Sent from this page", newest first).
export interface Writes {
  drafts: Record<string, Draft>;
  sent: Record<string, Sent>;
  settled: Sent[];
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
// done clears t's draft only while it still equals the text submitted, so edits made since stay. A re-ask's answer
// that is still indeterminate keeps the first indeterminate time, so the bounded re-ask has one window.
export function finish(w: Writes, t: Target, id: string, a: Answer, now = Date.now()): Writes {
  const k = targetKey(t);
  const s = w.sent[k];
  if (!s || s.callId !== id) return w;
  const at = a.state === "indeterminate" && s.state === "indeterminate" ? s.at || now : now;
  const next = { ...w, sent: { ...w.sent, [k]: { ...s, ...a, at } } };
  return a.state === "done" && draftOf(w, t) === s.text ? setDraft(next, t, "") : next;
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
// state clears itself when that state ends; only a send that may have landed waits for the owner.
export const DONE_MS = 10_000; // a done line goes after this even if no status event arrives
export const BLOCKED_MS = 5_000; // a blocked refusal waits this long for the stream to report the dialog
export const REASK_EVERY_MS = 5_000; // an indeterminate send asks serve again this often
export const REASK_FOR_MS = 30_000; // and waits for the owner after this

// asking is whether an indeterminate send is still being asked: within REASK_FOR_MS of the first answer that did not
// come. After that it stays shown and waits for the owner (Ask again or Discard).
export function asking(s: Sent, now = Date.now()): boolean {
  return s.state === "indeterminate" && now - s.at < REASK_FOR_MS;
}

// interruptSeen is whether a status began after the interrupt's answer: the next status, which ends "Turn ended".
const interruptSeen = (s: Sent, row: AgentRow | null): boolean =>
  !!row && row.since !== undefined && row.since * 1000 >= s.at;

export const isBlockedRefusal = (s: Sent): boolean => s.state === "refused" && s.code === "blocked";

// ownRow is whether row is the agent s went to: a prompt's or an interrupt's agent, a resume's task.
const ownRow = (s: Sent, row: AgentRow): boolean =>
  s.target.kind === "resume" ? row.task === s.target.task : row.name === s.target.agent;

// afterBlocked is a blocked refusal after one settle (null: gone). Only fresh status evidence moves it: the status read
// current (stale "") and a row of its own agent. A blocked row marks it blockedSeen (the Answer line takes over); a row
// that is not blocked drops it once the dialog was seen and ended, or once BLOCKED_MS has passed since the refusal
// without the stream reporting the dialog. With the status unavailable it stays as it is, whatever event came.
export function afterBlocked(s: Sent, row: AgentRow | null, stale: string, now = Date.now()): Sent | null {
  if (stale !== "" || !row || !ownRow(s, row)) return s;
  if (row.status === "blocked") return s.blockedSeen ? s : { ...s, blockedSeen: true };
  return s.blockedSeen || now - s.at >= BLOCKED_MS ? null : s;
}

// gone is whether a send's outcome has gone away by now, by the outcomes table: a done send once the agent works or
// after DONE_MS (an interrupt's on the next status); a refusal once its cause ended (a blocked one by afterBlocked, a
// pane again, web control on, serve answering again); never a pending or indeterminate one, nor a refusal that only
// Dismiss clears.
export function gone(s: Sent, row: AgentRow | null, stale: string, now = Date.now()): boolean {
  if (s.state === "done") {
    if (s.target.kind === "interrupt") return interruptSeen(s, row) || now - s.at >= DONE_MS;
    return row?.status === "working" || now - s.at >= DONE_MS;
  }
  if (s.state !== "refused") return false;
  switch (s.code) {
    case "blocked": return afterBlocked(s, row, stale, now) === null;
    case "stopped":
    case "not_identified": return !!row?.status && row.status !== "stopped";
    case "disabled": return !!(row?.can.prompt || row?.can.interrupt || row?.can.resume);
    case "serve_down": return stale === "";
  }
  return false;
}

// settle is w without the sends whose outcomes have gone away, a blocked refusal marked as afterBlocked says; a done one
// joins the settled-sends list ("Sent from this page"), newest first, once.
export function settle(w: Writes, row: AgentRow | null, stale: string, now = Date.now()): Writes {
  let next = w;
  for (const [k, s] of Object.entries(w.sent)) {
    if (isBlockedRefusal(s)) {
      const after = afterBlocked(s, row, stale, now);
      if (after === s) continue;
      if (after) {
        next = { ...next, sent: { ...next.sent, [k]: after } };
        continue;
      }
    } else if (!gone(s, row, stale, now)) continue;
    next = dismiss(next, s.target);
    if (s.state === "done" && !next.settled.some((o) => o.callId === s.callId)) {
      next = { ...next, settled: [s, ...next.settled] };
    }
  }
  return next;
}

// tooLong is whether text is past a prompt's byte limit (0: no limit): the status line says so while typing and the
// text is never sent.
export function tooLong(text: string, limit: number): boolean {
  return limit > 0 && new TextEncoder().encode(text).length > limit;
}

// An answer key's line (N1, docs/ui/agent-control.md): shown while the screen catches up, gone on the stream's next
// status or screen. noteGone compares the note's time (ms) with that event's time.
export const answerNote = (keys: string[]): string => `Pressed ${keys.join(" ")} · waiting for the screen`;
export const noteGone = (at: number, eventAt: number): boolean => eventAt > at;

// restoreWrites is saved writes as a page can use them: its drafts and sends come back, and a send saved as pending
// comes back indeterminate, because no request is behind it any more: it may have landed, so Ask again asks with its
// call id (serve's first answer) and Discard drops it. A value that is not saved writes is an empty set.
const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object";

function restoredTarget(v: unknown): Target | null {
  if (!isRecord(v)) return null;
  if ((v.kind === "prompt" || v.kind === "interrupt") && typeof v.agent === "string" && v.agent) {
    return { kind: v.kind, agent: v.agent };
  }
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
    at: typeof v.at === "number" && Number.isFinite(v.at) ? v.at : 0,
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

// Write sends text to t with call id: serve's reply, or the ApiError of a refusal or of an answer that never came.
export type Write = (t: Target, text: string, callId: string) => Promise<Reply>;

// writeTo is the Write of project's v1 write routes on client.
export function writeTo(client: Client, project: string): Write {
  return (t, text, call_id) => {
    switch (t.kind) {
      case "prompt": return client.prompt({ project, agent: t.agent, text, call_id });
      case "interrupt": return client.interrupt({ project, agent: t.agent, call_id });
      case "resume": return client.resume({ project, task: t.task, text, call_id });
    }
  };
}

// sendWrite is one send of text to t under call id on the Writes get reads and set keeps: it is recorded pending, and
// its answer is recorded on the Writes as they are when it comes (a draft edited meanwhile stays as edited). A new
// send takes a fresh id (callId); a retry of an indeterminate send takes its own. A new send to a target whose last
// send is unresolved is not sent at all (begin keeps that receipt).
export async function sendWrite(
  get: () => Writes, set: (w: Writes) => void, write: Write, t: Target, text: string, id: string,
): Promise<void> {
  const before = get();
  const next = begin(before, t, text, id);
  if (next === before) return;
  set(next);
  const a = await answerOf(write(t, text, id));
  set(finish(get(), t, id, a));
}
