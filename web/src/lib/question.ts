// The Answer panel's question form as rules: the question a blocked row carries (serve holds it and the screen shows
// one of its questions; start: the dialog is at its start) and how a question ended (asked), the owner's choices per
// question, when the form is complete, the answer verb's body, the panel's state per question id (which face, what
// serve's reply left), the Answered card's rows, and the panel's lines. Pure: the slot holds the state and the form
// draws it.
import type { AgentRow, DialogRead } from "../client/types";

// QuestionOption is one option the agent offers: its label and its description ("" for agy).
export interface QuestionOption {
  label: string;
  description: string;
}

// Question is one question of the agent's tool call: its header (the terminal tab's name; "" for agy), its text, its
// options in order, whether several may be chosen (multi), and whether an own answer can be sent (own: false for a lane
// worker, and where serve cannot type one).
export interface Question {
  header: string;
  question: string;
  options: QuestionOption[];
  multi: boolean;
  own: boolean;
}

// RowQuestion is a blocked row's question: the tool call's id, whether the dialog is at its start (start: its first
// question showing, nothing ticked, no own text, not a review step; the form's walk starts only there), and its
// questions in the agent's order.
export interface RowQuestion {
  id: string;
  start: boolean;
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
  return { header: str(v.header), question: v.question, options, multi: v.multi === true, own: v.own === true };
}

// questionOf is the question row carries while it is blocked (null: none, so the panel shows its keys face). A
// question that does not read as the contract's shape, or is past serve's caps, is none too; a start that is not true
// is false.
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
  return { id: v.id, start: v.start === true, questions };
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

// Choice is one question's answer as the form holds it: the chosen options' indices (0-based, ascending), the own
// answer's text and whether its row is selected (own). Text typed and then left (an option picked again in a single
// choice) stays, unselected.
export interface Choice {
  options: number[];
  text: string;
  own: boolean;
}

export const noChoices = (q: RowQuestion): Choice[] => q.questions.map(() => ({ options: [], text: "", own: false }));

// pick is c after a tap on option i: a single choice holds that option alone (the own row deselected, its text kept);
// a multi-select toggles it.
export function pick(q: Question, c: Choice, i: number): Choice {
  if (!q.multi) return { ...c, options: [i], own: false };
  const options = c.options.includes(i) ? c.options.filter((o) => o !== i) : [...c.options, i].sort((a, b) => a - b);
  return { ...c, options };
}

// pickOwn is c after a tap on the own row's radio or checkbox: a single choice selects it (no option then); a
// multi-select toggles it.
export function pickOwn(q: Question, c: Choice): Choice {
  if (!q.multi) return { ...c, options: [], own: true };
  return { ...c, own: !c.own };
}

// typeOwn is c with the own answer's text: typing selects its row (in a single choice the options go), and an empty
// text deselects it.
export function typeOwn(q: Question, c: Choice, text: string): Choice {
  if (text === "") return { ...c, text, own: false };
  return { options: q.multi ? c.options : [], text, own: true };
}

// ownAnswer is whether c's own answer counts: the question takes one, its row is selected, and its text is not blank.
const ownAnswer = (q: Question, c: Choice): boolean => q.own && c.own && c.text.trim() !== "";

// answered is whether c answers q: an option chosen (a multi-select: at least one) or an own answer.
export const answered = (q: Question, c: Choice): boolean => c.options.length > 0 || ownAnswer(q, c);

// firstUnanswered is the index of the first question choices leave unanswered (-1: every one has an answer).
export const firstUnanswered = (q: RowQuestion, choices: Choice[]): number =>
  q.questions.findIndex((item, i) => !answered(item, choices[i] ?? { options: [], text: "", own: false }));

// unansweredLine is the line before Submit while it waits ("": every question has an answer): the first question
// without one by its header, or, with no header, how many have none.
export function unansweredLine(q: RowQuestion, choices: Choice[]): string {
  const first = firstUnanswered(q, choices);
  if (first < 0) return "";
  const header = q.questions[first].header;
  if (header) return `${header} has no answer yet`;
  const n = q.questions.filter((item, i) => !answered(item, choices[i] ?? { options: [], text: "", own: false })).length;
  return n === 1 ? "1 question has no answer yet" : `${n} questions have no answer yet`;
}

// QuestionAnswers is the answer verb's question and answers: the question's id and, per question, the chosen options
// and the own answer's text ("": none).
export interface QuestionAnswers {
  id: string;
  answers: { options: number[]; text: string }[];
}

// bodyOf is the verb's body for choices: an own answer goes as text only while it counts (a single choice's then has
// no option).
export function bodyOf(q: RowQuestion, choices: Choice[]): QuestionAnswers {
  return {
    id: q.id,
    answers: q.questions.map((item, i) => {
      const c = choices[i] ?? { options: [], text: "", own: false };
      const own = ownAnswer(item, c);
      return { options: own && !item.multi ? [] : [...c.options], text: own ? c.text : "" };
    }),
  };
}

// AnsweredRow is one question of the Answered card: its name (its header, else its text) and its answer as sent (the
// chosen labels in order, then an own answer marked as the owner's).
export interface AnsweredRow {
  name: string;
  answer: string;
}

export const OWN_MARK = " (your own)";

// answeredRows is the Answered card's rows for choices as bodyOf sends them.
export function answeredRows(q: RowQuestion, choices: Choice[]): AnsweredRow[] {
  const body = bodyOf(q, choices);
  return q.questions.map((item, i) => {
    const a = body.answers[i];
    const parts = a.options.map((o) => item.options[o]?.label ?? "");
    if (a.text) parts.push(a.text + OWN_MARK);
    return { name: item.header || item.question, answer: parts.join(", ") };
  });
}

// Fallen is what a reply left on a question's form: the dialog changed before the first key (mismatch: nothing went
// in, so the form comes back at the start), not all answers went in (partial: keys went in from here, so the keys face
// finishes it, no form again), or the question closed before the first key or another send ran (closed: serve's gone
// or busy).
export type Fallen = "" | "mismatch" | "partial" | "closed";

// Form is the panel's state for one question id, held for the page's life: the choices, whether the face stays on the
// keys (keys: the owner chose Keys, or pressed a key from this page), whether a key went to the dialog from this page
// (pressed), what a reply left (fallen), and whether serve answered the form done (sent) and when (at, ms).
export interface Form {
  choices: Choice[];
  keys: boolean;
  pressed: boolean;
  fallen: Fallen;
  sent: boolean;
  at: number;
}

export const newForm = (q: RowQuestion): Form =>
  ({ choices: noChoices(q), keys: false, pressed: false, fallen: "", sent: false, at: 0 });

// faceOf is the face the panel shows: the form while its send runs or went in (sending; sent), and while the dialog is
// at its start unless the owner turned to the keys (chose Keys, or pressed a key here) or a reply left the keys face
// for good (partial, closed); else the keys. No question: the keys.
export function faceOf(q: RowQuestion | null, f: Form | null, sending = false): "form" | "keys" {
  if (!q) return "keys";
  if (f?.sent || sending) return "form";
  if (f?.keys || f?.fallen === "partial" || f?.fallen === "closed") return "keys";
  return q.start ? "form" : "keys";
}

// formOffered is whether the keys face shows Form: the row carries a question whose form has not gone in, not fallen
// for good (partial, closed); formLive is whether it takes a tap: the dialog is at its start (else Form is held).
export const formOffered = (q: RowQuestion | null, f: Form | null): boolean =>
  !!q && !f?.sent && (!f?.fallen || f.fallen === "mismatch");
export const formLive = (q: RowQuestion | null, f: Form | null): boolean => formOffered(q, f) && !!q?.start;

// toForm is f after a tap on the keys face's Form: the face turns back to the form (a mismatch's reason goes with it).
export const toForm = (f: Form): Form => ({ ...f, keys: false, fallen: f.fallen === "mismatch" ? "" : f.fallen });

// pressedOn is f after a key went to the dialog from this page: the face stays on the keys.
export const pressedOn = (f: Form): Form => ({ ...f, keys: true, pressed: true });

// Reply is the part of a settled send afterReply reads: its state, refusal code (a done send's partial is its code)
// and when it settled (ms).
export interface Reply {
  state: string;
  code: string;
  at: number;
}

// afterReply is f after serve's reply to its send: done marks it sent; partial leaves the keys face for good with its
// reason; mismatch gives the keys face its reason while the dialog is past its start (the form comes back at the start);
// gone and busy close it (its choices dropped). Any other answer leaves f as it is.
export function afterReply(f: Form, r: Reply): Form {
  if (r.state === "done") return r.code === "partial" ? { ...f, fallen: "partial" } : { ...f, sent: true, at: r.at };
  if (r.state !== "refused") return f;
  if (r.code === "mismatch") return { ...f, fallen: "mismatch" };
  if (r.code === "gone" || r.code === "busy") {
    return { ...f, fallen: "closed", choices: f.choices.map(() => ({ options: [], text: "", own: false })) };
  }
  return f;
}

// The keys face's reason line: a reply's (partial; mismatch while the dialog is past its start), else the held form's
// while the dialog is past its start: KEYED once a key went to this question's dialog from this page (pressed), else
// HELD (it was moved in the terminal).
export const MISMATCH = "The dialog changed before the first key: answer by keys.";
export const PARTIAL = "Not all answers went in: check the screen and finish by keys.";
export const HELD = "You started this in its terminal. Finish here by keys or there; the form comes back if the dialog goes back to its start.";
export const KEYED = "Answering by keys. The form comes back if the dialog goes back to its start.";
export function reasonOf(q: RowQuestion | null, f: Form | null): string {
  if (!q) return "";
  if (f?.fallen === "partial") return PARTIAL;
  if (f?.fallen === "mismatch" && !q.start) return MISMATCH;
  if (!formOffered(q, f) || q.start) return "";
  return f?.pressed ? KEYED : HELD;
}

// formHead is the form's head: who asks, and how many questions when more than one.
export const formHead = (agent: string, n: number): string => (n > 1 ? `${agent} asks you · ${n} questions` : `${agent} asks you`);

// The form's line under its head, and its foot while its send has no answer (pending) or may have landed (unsure).
export const FORM_LINE = "Submit types your answers into its dialog.";
export const SENDING = "Typing your answers into its dialog…";
export const UNSURE = "No answer yet: it may have landed.";

// The Answered card's last line.
export const carriesOn = (agent: string): string => `${agent} has your answers and carries on.`;

// ANSWERED_MS is how long the Answered card stays at least once serve answered the form done; KEPT_MS how long a
// question that leaves with no word on how it ended (a torn poll, a restart) stays on the panel.
export const ANSWERED_MS = 2000;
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

// keptFor is how long (ms) a question that just left the row stays on the panel, its form f (null: none) at now (ms):
// while its form's send has no answer (sending: the dialog closes on the walk's last key, before serve's reply),
// until that answer (Infinity); with a word on how it ended (word: asked for it, a closing action from this page
// answered done, or a status that ends it), only what is left of the Answered card's ANSWERED_MS once its form went
// in; with none, KEPT_MS (it may come back with its id: a torn poll, a working blink).
export function keptFor(f: Form | null, word: boolean, sending: boolean, now: number): number {
  if (sending) return Infinity;
  if (!word) return KEPT_MS;
  return f?.sent ? Math.max(0, f.at + ANSWERED_MS - now) : 0;
}

export const hhmm = (at: number): string => {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

// answeredLine is the status line once a form went in: "Answered · 14:43", "Answered 2 questions · 14:43" (at: ms).
export const answeredLine = (n: number, at: number): string =>
  n > 1 ? `Answered ${n} questions · ${hhmm(at)}` : `Answered · ${hhmm(at)}`;

// submittedLine is the status line once the keys face's Submit answers went in: "Submitted · 14:52" (at: ms).
export const submittedLine = (at: number): string => `Submitted · ${hhmm(at)}`;

// The status lines when a question ended with nothing sent from here: closed in the terminal (asked: terminal),
// answered from another page (asked: web), or closed with no word on how (at: ms).
export const closedLine = (at: number): string => `Closed in the terminal · ${hhmm(at)}`;
export const otherPageLine = (at: number): string => `Answered from another page · ${hhmm(at)}`;
export const endedLine = (at: number): string => `Closed · ${hhmm(at)}`;

// leftLine is the status line when question id leaves the panel (at: ms; "": none): answered once its form went in;
// nothing while a send from here may still land (pending); submitted once a closing action from here was answered
// done (closed); else by how it ended (asked for that id; null: no word): closed in the terminal; answered from another
// page unless a key went from here (then nothing); with no word, closed.
export function leftLine(f: Form | null, n: number, pending: boolean, asked: Asked | null, at: number, closed: boolean): string {
  if (f?.sent) return answeredLine(n, at);
  if (pending) return "";
  if (closed) return submittedLine(at);
  if (asked?.how === "terminal") return closedLine(at);
  if (asked?.how === "web") return f?.pressed ? "" : otherPageLine(at);
  return endedLine(at);
}

// refusedLine is the status line for a form's send refused gone or busy (the question ended before it): as the row
// says the question ended (asked for its id: another page answered it), else closed in the terminal (at: ms).
export const refusedLine = (asked: Asked | null, at: number): string =>
  asked?.how === "web" ? otherPageLine(at) : closedLine(at);
