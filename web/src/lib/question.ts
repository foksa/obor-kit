// The Answer panel's question form as rules: the question a blocked row carries (serve holds it, the screen shows its
// first question untouched), the owner's choices per question, when the form is complete, the answer verb's body, the
// panel's state per question id (which face, what serve's reply left), and the panel's lines. Pure: the slot holds the
// state and the form draws it.
import type { AgentRow } from "../client/types";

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
  return { header: str(v.header), question: v.question, options, multi: v.multi === true, own: v.own === true };
}

// questionOf is the question row carries while it is blocked (null: none, so the panel shows its keys face). A
// question that does not read as the contract's shape, or is past serve's caps, is none too.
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

// Fallen is why a question shows the keys face with no way back to its form: the screen did not show the question
// (mismatch), not all answers went in (partial), or the question closed before the first key or another send ran
// (closed: serve's gone or busy).
export type Fallen = "" | "mismatch" | "partial" | "closed";

// Form is the panel's state for one question id, held for the page's life: the choices, whether the owner chose the
// keys face (keys), what a reply left (fallen), and whether serve answered the form done (sent).
export interface Form {
  choices: Choice[];
  keys: boolean;
  fallen: Fallen;
  sent: boolean;
}

export const newForm = (q: RowQuestion): Form => ({ choices: noChoices(q), keys: false, fallen: "", sent: false });

// faceOf is the face the panel shows: the form while the row carries a question and its form has not given way to the
// keys (chosen, or fallen); else the keys.
export const faceOf = (q: RowQuestion | null, f: Form | null): "form" | "keys" =>
  q && !f?.keys && !f?.fallen ? "form" : "keys";

// formOffered is whether the keys face offers Form: the row carries a question whose form has not fallen.
export const formOffered = (q: RowQuestion | null, f: Form | null): boolean => !!q && !f?.fallen;

// Reply is the part of a settled send afterReply reads: its state and refusal code (a done send's partial is its code).
export interface Reply {
  state: string;
  code: string;
}

// afterReply is f after serve's reply to its send: done marks it sent; partial and mismatch leave the keys face with
// their reason; gone and busy close it (its choices dropped). Any other answer leaves f as it is.
export function afterReply(f: Form, r: Reply): Form {
  if (r.state === "done") return r.code === "partial" ? { ...f, fallen: "partial" } : { ...f, sent: true };
  if (r.state !== "refused") return f;
  if (r.code === "mismatch") return { ...f, fallen: "mismatch" };
  if (r.code === "gone" || r.code === "busy") {
    return { ...f, fallen: "closed", choices: f.choices.map(() => ({ options: [], text: "", own: false })) };
  }
  return f;
}

// The keys face's reason line for a fallen form ("" for closed: the question is not there to answer).
export const MISMATCH = "The screen doesn't show the question it asked: answer by keys.";
export const PARTIAL = "Not all answers went in: check the screen and finish by keys.";
export const reasonOf = (f: Form | null): string => (f?.fallen === "mismatch" ? MISMATCH : f?.fallen === "partial" ? PARTIAL : "");

// The form's foot while its send has no answer (pending), may have landed (unsure), or went in (sent).
export const SENDING = "Sending your answers: keys going into its pane";
export const UNSURE = "No answer yet: it may have landed.";
export const SENT = "Sent: waiting for the dialog to close";

const hhmm = (at: number): string => {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

// answeredLine is the status line once a form went in: "Answered · 14:43", "Answered 2 questions · 14:43" (at: ms).
export const answeredLine = (n: number, at: number): string =>
  n > 1 ? `Answered ${n} questions · ${hhmm(at)}` : `Answered · ${hhmm(at)}`;

// closedLine is the status line when the question went away with nothing sent from here.
export const closedLine = (at: number): string => `Closed in the terminal · ${hhmm(at)}`;

// leftLine is the status line when question id's row leaves blocked or carries another question (at: ms; "": none):
// answered once its form went in; closed when it fell closed, or when its form showed with no send from here that may
// still land (pending: one may); nothing after the owner turned to the keys or a reason line.
export function leftLine(f: Form | null, n: number, pending: boolean, at: number): string {
  if (f?.sent) return answeredLine(n, at);
  if (f?.fallen === "closed") return closedLine(at);
  if (f?.keys || f?.fallen || pending) return "";
  return closedLine(at);
}
