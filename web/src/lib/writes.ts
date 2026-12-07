// The page's writes apart from the stream, as rules: drafts and sends keyed by their target, with the client's call ids,
// the rules that settle them on the status the page has read, their storage form, and one send on a v1 write route.
// Pure but for the send: the store (writes.svelte.ts) holds the writes and runs these rules.
import { ApiError, INDETERMINATE, type AnswerAction, type Client, type Reply } from "../client/api";
import { refusalText } from "../client/session";
import type { AgentRow, Can } from "../client/types";
import type { QuestionAnswers } from "./question";

// callId is a fresh call id: one per send, so serve tells a new send from a retry of the same one.
export function callId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

// Target is what a write goes to: a prompt (clear: its input line replaced first) or an interrupt to an agent, a resume
// to a task, an answer's keys to the
// dialog an agent waits at, the question form's answers to the question it asked (question), or one keys-face action
// at that dialog (action; a text action's text is the send's text) (keyed by its agent alone: one answer at a time,
// whichever keys it pressed, question it answered or action it asked for; its draft is the free-text answer typed for
// that dialog), a start of a
// stopped agent (keyed by its agent alone too: a fresh start replaces a plain one's refusal). A draft and a send
// belong to their target, never to the row the stream shows now.
export type Target =
  | { kind: "prompt"; agent: string; clear?: boolean }
  | { kind: "interrupt"; agent: string }
  | { kind: "answer"; agent: string; keys: string[]; question?: QuestionAnswers; action?: AnswerAction }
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
// send: "Answer may not have been sent" while that send may still land, otherwise the neutral "Answer kept from a
// dialog" (a refusal, a dismissed receipt or an edit since then says nothing about whether an earlier send landed).
export const answerDraftLabel = (w: Writes, d: Draft): string =>
  unresolved(w, d.target) ? "Answer may not have been sent" : "Answer kept from a dialog";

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

// isUnansweredRefusal is whether s is a keys-face action serve refused because a question has no answer yet.
const isUnansweredRefusal = (s: Sent): boolean => s.state === "refused" && s.code === "unanswered";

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
// web control on, a question's gone, busy and mismatch once the row is not blocked, and serve_down, project-wide, on
// any fresh status of the project since); never a pending or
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
    case "not_blocked":
    case "gone":
    case "busy":
    case "mismatch": return !!row && row.status !== "blocked";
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
// the agent's Answer line speaks for it; and except an unanswered refusal (nothing was sent: the keys face's reason
// line names the question).
export function shownSend(w: Writes, row: AgentRow | null): Sent | null {
  const answered = (s: Sent) => isBlockedRefusal(s) && !!row && ownRow(s, row) && (!!s.blockedSeen || row.status === "blocked");
  const all = Object.values(w.sent).filter((s) => !answered(s) && !isUnansweredRefusal(s));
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

// restoreWrites is saved writes as a page can use them: its drafts, sends and newest target come back (a save without
// one takes the target of its newest send by time), and a send saved as pending or indeterminate comes back
// indeterminate with its re-ask window over, because no request is behind it any more: it may have landed, so it waits
// for the owner: Ask again asks with its call id (serve's first answer) and Discard drops it. A value that is not
// saved writes is an empty set.
const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object";

// restoredQuestion is a saved question form's answers (null: none, or not that shape).
function restoredQuestion(v: unknown): QuestionAnswers | null {
  if (!isRecord(v) || typeof v.id !== "string" || !v.id || !Array.isArray(v.answers)) return null;
  const answers: QuestionAnswers["answers"] = [];
  for (const a of v.answers) {
    if (!isRecord(a) || typeof a.text !== "string" || !Array.isArray(a.options)) return null;
    if (!a.options.every((o) => Number.isInteger(o) && o >= 0)) return null;
    answers.push({ options: a.options as number[], text: a.text });
  }
  return { id: v.id, answers };
}

// restoredAction is a saved keys-face action (null: none, or not that shape: choose needs its digit).
function restoredAction(v: unknown): AnswerAction | null {
  if (!isRecord(v)) return null;
  if (v.name === "choose") return Number.isInteger(v.digit) && (v.digit as number) > 0 ? { name: "choose", digit: v.digit as number } : null;
  return v.name === "text" || v.name === "next" || v.name === "back" || v.name === "submit" ? { name: v.name } : null;
}

function restoredTarget(v: unknown): Target | null {
  if (!isRecord(v)) return null;
  if (v.kind === "prompt" && typeof v.agent === "string" && v.agent) {
    return v.clear === true ? { kind: "prompt", agent: v.agent, clear: true } : { kind: "prompt", agent: v.agent };
  }
  if (v.kind === "interrupt" && typeof v.agent === "string" && v.agent) return { kind: "interrupt", agent: v.agent };
  if (v.kind === "answer" && typeof v.agent === "string" && v.agent && Array.isArray(v.keys) &&
    v.keys.every((k) => typeof k === "string")) {
    const question = restoredQuestion(v.question);
    const action = restoredAction(v.action);
    return question
      ? { kind: "answer", agent: v.agent, keys: v.keys as string[], question }
      : action
        ? { kind: "answer", agent: v.agent, keys: [], action }
        : { kind: "answer", agent: v.agent, keys: v.keys as string[] };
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

// answerOf is a write's answer as a send's state: serve's reply is done (a question form's or an action's partial reply too, its code
// partial: keys went in, so it is serve's stored answer, never a refusal); the indeterminate code, an answer that never
// came (network) or a failure that is no ApiError is indeterminate; any other refusal is refused, with its code's prose.
export async function answerOf(reply: Promise<Reply>): Promise<Answer> {
  try {
    const r = await reply;
    return { state: "done", reply: r.reply, code: r.state === "partial" ? "partial" : "", why: "" };
  } catch (e) {
    if (!(e instanceof ApiError)) return { state: "indeterminate", reply: "", code: "", why: (e as Error).message };
    const state = e.network || e.code === INDETERMINATE ? "indeterminate" : "refused";
    return { state, reply: "", code: e.code, why: refusalText(e.code, e.message) };
  }
}

// Write sends text to t with call id (an answer: t's keys, then text when not ""; its question's answers alone; or its
// action, with text for a text action): serve's reply, or the ApiError of a
// refusal or of an answer that never came.
export type Write = (t: Target, text: string, callId: string) => Promise<Reply>;

// writeTo is the Write of project's v1 write routes on client.
export function writeTo(client: Client, project: string): Write {
  return (t, text, call_id) => {
    switch (t.kind) {
      case "prompt": return client.prompt({ project, agent: t.agent, text, call_id, ...(t.clear ? { clear: true } : {}) });
      case "interrupt": return client.interrupt({ project, agent: t.agent, call_id });
      case "answer":
        if (t.question) return client.answerQuestion(project, t.agent, t.question.id, t.question.answers, call_id);
        if (t.action) return client.answerAction(project, t.agent, t.action, text, call_id);
        return client.answer(project, t.agent, t.keys, text, call_id);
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
