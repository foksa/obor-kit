// The Answer panel's dialog as rules: the question a blocked row carries (serve holds it and the screen shows one of
// its questions) and how a question ended (asked), the panel's one record of the dialog it holds (its life: its key,
// how long it stays once it leaves the row, and whether a key went to it from this page), and the status lines when
// a question leaves the panel. Pure: the slot holds the life and the panel draws it.
import type { AgentRow, DialogRead } from "../client/types";

// QuestionOption is one option the agent offers: its label and its description ("" for agy).
export interface QuestionOption {
  label: string;
  description: string;
}

// Question is one question of the agent's tool call: its header (the terminal tab's name; "" for agy), its text and
// its options in order.
export interface Question {
  header: string;
  question: string;
  options: QuestionOption[];
}

// RowQuestion is a blocked row's question: the tool call's id and its questions in the agent's order.
export interface RowQuestion {
  id: string;
  questions: Question[];
}

// The caps serve applies at the hook's door: a question set past them is never on a row, so the page takes none.
export const MAX_QUESTIONS = 8;
export const MAX_OPTIONS = 8;

const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);
const str = (v: unknown): string => (typeof v === "string" ? v : "");

function optionOf(v: unknown): QuestionOption | null {
  if (!isRecord(v) || typeof v.label !== "string" || v.label === "") return null;
  return { label: v.label, description: str(v.description) };
}

function questionItem(v: unknown): Question | null {
  if (!isRecord(v) || typeof v.question !== "string" || v.question === "" || !Array.isArray(v.options)) return null;
  if (!v.options.length || v.options.length > MAX_OPTIONS) return null;
  const options: QuestionOption[] = [];
  for (const o of v.options) {
    const opt = optionOf(o);
    if (!opt) return null;
    options.push(opt);
  }
  return { header: str(v.header), question: v.question, options };
}

// questionOf is the question row carries while it is blocked (null: none). A question that does not read as the
// contract's shape, or is past serve's caps, is none too. Fields the page does not read are ignored.
export function questionOf(row: AgentRow | null): RowQuestion | null {
  if (row?.status !== "blocked") return null;
  const v = (row as { question?: unknown }).question;
  if (!isRecord(v) || typeof v.id !== "string" || v.id === "" || !Array.isArray(v.questions)) return null;
  if (!v.questions.length || v.questions.length > MAX_QUESTIONS) return null;
  const questions: Question[] = [];
  for (const q of v.questions) {
    const item = questionItem(q);
    if (!item) return null;
    questions.push(item);
  }
  return { id: v.id, questions };
}

// Asked is how a posted question ended, as a row carries it for a while after: its id and whether serve sent an answer
// into the pane just before (web) or not (terminal).
export interface Asked {
  id: string;
  how: "web" | "terminal";
}

// askedOf is row's word on how a question ended (null: none, or not that shape), whatever its status.
export function askedOf(row: AgentRow | null): Asked | null {
  const v = (row as { asked?: unknown } | null)?.asked;
  if (!isRecord(v) || typeof v.id !== "string" || v.id === "" || (v.how !== "web" && v.how !== "terminal")) return null;
  return { id: v.id, how: v.how };
}

// KEPT_MS is how long a question that leaves with no word on how it ended (a torn poll, a restart) stays on the panel.
export const KEPT_MS = 3000;

// statusEnds is whether a row's status ends the dialog it waited at: idle, or stopped (no status: no pane). working
// does not: a terminal may read an open dialog as working for a moment.
export const statusEnds = (status: string | undefined): boolean => !status || status === "idle" || status === "stopped";

// closes is whether the keys face's action named name ends the dialog read shows: one of the read's closing actions
// when it lists them, else submit.
export function closes(read: DialogRead | null, name: string): boolean {
  const c = (read as { closing?: unknown } | null)?.closing;
  return Array.isArray(c) ? c.includes(name) : name === "submit";
}

// keptFor is how long (ms) a question that just left the row stays on the panel: with a word on how it ended (asked
// for it, a closing action from this page answered done, or a status that ends it) none; with none, KEPT_MS (it may
// come back with its id: a torn poll, a working blink).
export const keptFor = (word: boolean): number => (word ? 0 : KEPT_MS);

// DIALOG_MS is how long a dialog with no question (a permission, a trust prompt) stays on the panel after it leaves
// the row with no word on how it ended (a working blink); a question, recorded or not, stays KEPT_MS.
export const DIALOG_MS = 2000;

// DialogId is a dialog as a row shows it: its question's id ("": none held), its type and its blocked spell's since.
export interface DialogId {
  q: string;
  type: string;
  since: number;
}

// Life is the Answer panel's one record of the dialog it holds, for agent: its key (the panel's {#key}: the question's
// id, else the dialog's type and the since it started at; "": no dialog), its question (null: none held), its type and
// latest since, the last row read at it (the panel draws it), and how it ends: until is 0 while the row is at it, else
// when its hold ends (ms), why what set the hold (a repeat of the same reason keeps it), blinked whether a read that
// was not blocked came during the hold (blocked back at its type is then the same dialog, its since anew). pressed: a
// key or action went to it from this page. ended is a dialog a closing action from this page ended (done; the status
// read stale or not) while its row may still read it: that row is stale and not shown, until a fresh status shows
// anything else. staleOut: the status read has failed for KEPT_MS of the page on view (the slot's timer says so), until
// a status is read again.
export interface Life {
  agent: string;
  key: string;
  q: RowQuestion | null;
  type: string;
  since: number;
  row: AgentRow | null;
  until: number;
  why: string;
  blinked: boolean;
  pressed: boolean;
  ended: DialogId | null;
  staleOut: boolean;
}

export const noLife = (agent: string): Life => ({
  agent, key: "", q: null, type: "", since: 0, row: null, until: 0, why: "", blinked: false, pressed: false, ended: null,
  staleOut: false,
});

// LifeRead is what the slot reads now: the agent, its row and whether the status read is stale (the row then is the
// last one read: no word on the dialog), the key of the dialog a closing action from this page was answered done at
// ("": none), at now (ms).
export interface LifeRead {
  agent: string;
  row: AgentRow | null;
  stale: boolean;
  closed: string;
  now: number;
}

const idOf = (row: AgentRow): DialogId =>
  ({ q: questionOf(row)?.id ?? "", type: row.dialog?.type ?? "", since: row.since ?? 0 });
// a since a second or two off, as the status's age rounds, is the same spell
const near = (a: number, b: number) => Math.abs(a - b) <= 2;
// isEnded is whether a blocked row shows the dialog ended: its question's id, else its type and spell.
const isEnded = (e: DialogId, row: AgentRow) => {
  const id = idOf(row);
  return id.q ? id.q === e.q : id.type === e.type && near(id.since, e.since);
};

// holdOf is life's hold, with a word on how its dialog ended (word) or none: none at all with a word (it ends at
// once); with none, a question (recorded or of a question's type) keptFor's KEPT_MS, a dialog with no question
// DIALOG_MS.
function holdOf(l: Life, i: LifeRead, word: boolean): Life {
  const question = !!l.q || l.type === "question";
  const ms = !word && !question ? DIALOG_MS : keptFor(word);
  const why = `${word}`;
  if (l.until !== 0 && l.why === why) return l; // held already, for the same reason
  if (ms <= 0) return { ...noLife(l.agent), ended: l.ended, staleOut: l.staleOut };
  return { ...l, until: i.now + ms, why };
}

// lifeStep is the panel's dialog after a read: a closing action from here answered done ends the dialog at once, the
// status stale or not (its blocked row, read after, stale until a fresh status shows anything else); else a stale
// status changes nothing; a blocked row
// (with can.answer) at the held dialog keeps it, at another starts a new one (a held dialog's row read with no dialog
// at all, or a held question's without its question, is a torn poll: the dialog is held); not at a dialog, a word ends
// it at once (the status idle or stopped, asked for its question, blocked with no can.answer), else it is held (a
// working blink).
// A read that changes nothing returns prev itself.
export function lifeStep(prev: Life, i: LifeRead): Life {
  let l = prev.agent === i.agent ? prev : noLife(i.agent);
  // the closing reply comes apart from the status read: a word even while the status is stale (a repeat of it changes
  // nothing)
  if (l.key && i.closed === l.key) {
    const held = holdOf(l, i, true);
    if (held !== l || !l.ended) l = { ...held, ended: { q: l.q?.id ?? "", type: l.type, since: l.since } };
  }
  if (i.stale) return l;
  if (l.staleOut) l = { ...l, staleOut: false };
  const r = i.row;
  const at = r?.status === "blocked" && r.can?.answer ? r : null;
  if (l.ended) {
    if (at && isEnded(l.ended, at)) return l;
    l = { ...l, ended: null };
  }
  if (at) {
    if (at === l.row && l.until === 0) return l;
    const id = idOf(at);
    const same = id.type === l.type && (l.blinked || near(id.since, l.since));
    if (l.key && (id.q ? l.q?.id === id.q : !l.q && same)) {
      return { ...l, q: questionOf(at), since: id.since, row: at, until: 0, why: "", blinked: false };
    }
    // a held dialog's row read with no dialog at all, or a held question's without its question, is a torn poll
    const torn = !id.q && (same || (id.type === "" && near(id.since, l.since)));
    if (l.key && torn) return { ...holdOf(l, i, false), row: at };
    const key = `${i.agent} ${id.q ? `q ${id.q}` : `d ${id.type} ${id.since}`}`;
    return { ...noLife(i.agent), key, q: questionOf(at), type: id.type, since: id.since, row: at };
  }
  if (!l.key) return l;
  // blocked with no can.answer: the panel cannot answer it, so it goes at once
  const word = statusEnds(r?.status) || r?.status === "blocked" || (!!l.q && askedOf(r)?.id === l.q.id);
  const held = holdOf(l, i, word);
  return held.key && !held.blinked ? { ...held, blinked: true } : held;
}

// lifePressed is the panel's dialog once a key or action went to it from this page.
export const lifePressed = (l: Life): Life => (!l.key || l.pressed ? l : { ...l, pressed: true });

// lifeStaleOut is the panel's dialog once the status read has failed for KEPT_MS of the page on view.
export const lifeStaleOut = (l: Life): Life => (l.staleOut ? l : { ...l, staleOut: true });

// lifeExpire is the panel's dialog once its hold ran out: none, then the read now (a blocked row with no question, its
// question's hold over, is its own dialog).
export function lifeExpire(prev: Life, i: LifeRead): Life {
  if (!prev.key || prev.until === 0) return prev;
  return lifeStep({ ...noLife(prev.agent), ended: prev.ended, staleOut: prev.staleOut }, i);
}

export const hhmm = (at: number): string => {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

// submittedLine is the status line once the keys face's Submit answers went in: "Submitted · 14:52" (at: ms).
export const submittedLine = (at: number): string => `Submitted · ${hhmm(at)}`;

// The status lines when a question ended with nothing sent from here: closed in the terminal (asked: terminal),
// answered from another page (asked: web), or closed with no word on how (at: ms).
export const closedLine = (at: number): string => `Closed in the terminal · ${hhmm(at)}`;
export const otherPageLine = (at: number): string => `Answered from another page · ${hhmm(at)}`;
export const endedLine = (at: number): string => `Closed · ${hhmm(at)}`;

// leftLine is the status line when a question leaves the panel (at: ms; "": none): nothing while a send from here may
// still land (pending); submitted once a closing action from here was answered done (closed); else by how it ended
// (asked for that id; null: no word): closed in the terminal; answered from another page unless a key went to it from
// here (pressed: then nothing); with no word, closed.
export function leftLine(pressed: boolean, pending: boolean, asked: Asked | null, at: number, closed: boolean): string {
  if (pending) return "";
  if (closed) return submittedLine(at);
  if (asked?.how === "terminal") return closedLine(at);
  if (asked?.how === "web") return pressed ? "" : otherPageLine(at);
  return endedLine(at);
}
