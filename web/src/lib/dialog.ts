// A dialog's choices read from a screen's rows (design docs/ui/agent-control.md "Answer panel"). A pure function of
// the rows sgr.ts gives, styled or text: it knows no kind, no terminal and no status. The caller reads choices only while the agent is blocked: a numbered list in prose (pi's,
// Codex's printed question) reads as choices too. It gives the keys face its highlight on every dialog, and its whole
// read only where serve reads none (Codex, permission dialogs). The keys face's view of a dialog (keysViewOf: serve's
// read, else this parse) and the rule that keeps it still across a frame that drops it (steadyTakes) are here too.

import type { AnswerAction } from "../client/api";
import type { DialogRead, ReadAction } from "../client/types";
import type { RowQuestion } from "./question";
import type { Range } from "./reflow";
import type { Row } from "./sgr";

/** A numbered choice: the digit that picks it, its label, its second line (the indented rows under it, joined),
 *  and its row. Which one is the free-text choice is serve's word (the row's dialog.free, console.ts freeChoiceOf). */
export interface Choice {
  digit: number;
  label: string;
  second: string;
  row: number;
}

/**
 * The dialog on a screen: its choices in order, the selected one's digit (null: none read; a glyph before its number,
 * or its style alone), and its row range (from the last paragraph before the first choice to the screen's end).
 */
export interface Dialog {
  choices: Choice[];
  selected: number | null;
  range: Range;
}

/** A choice row once OpenCode's ┃ gutter is blanked: indent, an optional selection mark (Claude's ❯, Codex's ›, agy's
 *  >; OpenCode marks none), `N.` with N 1-9, a label. */
const CHOICE = /^( *)(?:([❯›>]) +)?([1-9])\. +(\S.*)$/;

const textOf = (row: Row) => row.runs.map((r) => r.text).join("");

/** A row's text with a leading ┃ gutter (OpenCode's) blanked, so columns stay those of the screen. */
function ungutter(text: string): string {
  return text.replace(/^( *)┃/, (_, indent: string) => indent + " ");
}

interface Parsed {
  /** the column of the digit */
  at: number;
  mark: boolean;
  digit: number;
  label: string;
}

function parse(text: string): Parsed | null {
  const m = CHOICE.exec(ungutter(text));
  if (!m) return null;
  const at = m[0].indexOf(m[3] + ".", m[1].length);
  return { at, mark: !!m[2], digit: Number(m[3]), label: m[4].trimEnd() };
}

/**
 * The dialog of a screen's tail: the last run of choices numbered 1, 2, 3… Between two choices a row may be the first
 * one's second line (text indented past its digit's column) or a rule; any other row ends the run. Null when the
 * screen has no numbered choice.
 */
export function dialogChoices(rows: Row[]): Dialog | null {
  const texts = rows.map(textOf);
  // the run so far: each choice's row, parsed, and its second line's rows; a later choice 1 starts a new run
  let run: { row: number; parsed: Parsed; seconds: string[] }[] = [];
  let open = false; // the run takes a next choice or second line
  let inSecond = true; // the row before was the last choice or its second line (no rule since)
  for (let i = 0; i < rows.length; i++) {
    const p = parse(texts[i]);
    if (p && p.digit === 1) {
      run = [{ row: i, parsed: p, seconds: [] }];
      open = inSecond = true;
      continue;
    }
    if (!open) continue;
    const prev = run[run.length - 1];
    if (p && p.digit === prev.parsed.digit + 1) {
      run.push({ row: i, parsed: p, seconds: [] });
      inSecond = true;
      continue;
    }
    if (rows[i].rule) {
      inSecond = false;
      continue;
    }
    const body = ungutter(texts[i]);
    const indent = body.length - body.trimStart().length;
    if (!p && inSecond && body.trim() && indent > prev.parsed.at) {
      prev.seconds.push(body.trim());
      continue;
    }
    open = false;
  }
  if (!run.length) return null;

  const choices: Choice[] = run.map(({ row, parsed, seconds }) => ({
    digit: parsed.digit, label: parsed.label, second: seconds.join(" "), row,
  }));
  const marked = run.filter((c) => c.parsed.mark);
  let selected: number | null = null;
  if (marked.length === 1) {
    selected = marked[0].parsed.digit;
  } else if (marked.length === 0) {
    const odd = oddStyle(run.map(({ row, parsed }) => styleOf(rows[row], parsed.at)));
    if (odd !== null) selected = choices[odd].digit;
  }
  return { choices, selected, range: rangeOf(rows, texts, choices[0].row) };
}

/** The style of a choice row's number and label: the foreground, background, inverse and bold of each of their
 *  cells that is not a space, in order, deduplicated. */
function styleOf(row: Row, from: number): string {
  const seen: string[] = [];
  let at = 0;
  for (const run of row.runs) {
    for (const ch of run.text) {
      if (at >= from && ch !== " ") {
        const key = `${run.fg ?? ""}/${run.bg ?? ""}/${run.inverse ? "i" : ""}${run.bold ? "b" : ""}`;
        if (!seen.includes(key)) seen.push(key);
      }
      at += ch.length;
    }
  }
  return seen.join(" ");
}

/** The index of the one style that differs from the others' shared one: null unless all choices but one are alike
 *  (two or more of them, so of two choices that differ neither is the odd one). */
function oddStyle(styles: string[]): number | null {
  if (styles.length < 3) return null;
  const counts = new Map<string, number>();
  for (const s of styles) counts.set(s, (counts.get(s) ?? 0) + 1);
  if (counts.size !== 2) return null;
  const [[a, na], [b, nb]] = [...counts];
  const odd = na === 1 && nb > 1 ? a : nb === 1 && na > 1 ? b : null;
  return odd === null ? null : styles.indexOf(odd);
}

/** The dialog's rows: from the last paragraph before its first choice (rows of text after a blank row or a rule; the
 *  choice itself when none) to the screen's end. */
function rangeOf(rows: Row[], texts: string[], first: number): Range {
  const blank = (i: number) => ungutter(texts[i]).trim() === "" || rows[i].rule;
  let from = first;
  let i = first - 1;
  while (i >= 0 && blank(i)) i--;
  while (i >= 0 && !blank(i)) from = i--;
  return { from, to: rows.length };
}

/** Whether the rows came from a styled read: a run with a colour or a style flag, or a painted row. A text read has
 *  none, so a selection shown by style alone cannot be read from it. */
export function styled(rows: Row[]): boolean {
  return rows.some(
    (r) => !!r.painted || r.runs.some((x) => !!(x.fg || x.bg || x.bold || x.dim || x.italic || x.underline || x.inverse)),
  );
}

/** One row of the keys face: the digit that picks it, its words (label, second line), whether it is ticked, and
 *  whether it is the free row (a field that sends its text, never its digit). */
export interface FaceChoice {
  digit: number;
  label: string;
  second: string;
  ticked: boolean;
  free: boolean;
}

/** One step of the keys face's strip: its label and whether it has an answer (true, false; undefined: serve cannot
 *  tell, and it blocks nothing). */
export interface FaceStep {
  label: string;
  answered: boolean | undefined;
}

/**
 * The keys face's view of a dialog. served: serve read it (the row's dialog.read): a choice goes as the choose
 * action, the free row's text as the text action, and only the actions it lists are offered; else the page parsed the
 * screen (Codex, a permission dialog): a choice is its digit, the free row's text goes bare, and there are no actions.
 * steps and step (1-based; 0: not known) draw the strip; question is the shown step's question text from the posted
 * question ("": none matched); multi says the choices take ticks; closing is the actions that end the dialog now; exits
 * are the rows that leave the dialog (More keys presses each as its digit).
 */
export interface KeysView {
  served: boolean;
  steps: FaceStep[];
  step: number;
  question: string;
  choices: FaceChoice[];
  multi: boolean;
  actions: ReadAction[];
  closing: ReadAction[];
  exits: { digit: number; label: string }[];
}

/**
 * keysViewOf is the keys face's view (null: nothing is read, so the panel is the keypad): serve's read when the row
 * has one, its words as serve gives them (the posted question's labels while the step is one of its questions); when
 * the step's labels are the posted question's of the same number, each option's second line is that question's
 * description and question its text; multi the read's (a multi-select with no tick reads as one), else (a read that
 * does not say) a tick's; else the page's parse of the screen (page) while the dialog takes a digit (digits), its free row the choice serve
 * names free (free) while the dialog takes text (text).
 */
export function keysViewOf(
  read: DialogRead | null | undefined, question: RowQuestion | null, page: Dialog | null, digits: boolean, text: boolean,
  free: number,
): KeysView | null {
  if (read) {
    const step = read.step ?? 0;
    const choices = (read.choices ?? []).map((c): FaceChoice => ({
      digit: c.digit, label: c.label, second: "", ticked: !!c.ticked, free: !!c.free,
    }));
    const asked = question && step >= 1 ? question.questions[step - 1] : undefined;
    const options = choices.filter((c) => !c.free);
    const ours = !!asked && options.length > 0 && options.every((c) => asked.options[c.digit - 1]?.label === c.label);
    if (ours) for (const c of options) c.second = asked.options[c.digit - 1].description;
    return {
      served: true,
      steps: (read.steps ?? []).map((s) => ({ label: s.label, answered: s.answered })),
      step,
      question: ours ? asked.question : "",
      choices,
      multi: read.multi ?? choices.some((c) => c.ticked),
      actions: read.actions ?? [],
      closing: read.closing ?? [],
      exits: (read.exits ?? []).map((e) => ({ digit: e.digit, label: e.label })),
    };
  }
  if (!digits || !page?.choices.length) return null;
  return {
    served: false,
    steps: [],
    step: 0,
    question: "",
    choices: page.choices.map((c) => ({
      digit: c.digit, label: c.label, second: c.second, ticked: false, free: text && free > 0 && c.digit === free,
    })),
    multi: false,
    actions: [],
    closing: [],
    exits: [],
  };
}

/** lastStep is whether a view of serve's shows the dialog's last step (Claude's Review, OpenCode's Submit page): the
 *  last of its steps, with no option row to choose. */
export function lastStep(v: KeysView): boolean {
  return v.served && v.step >= 1 && v.step === v.steps.length && !v.choices.some((c) => !c.free);
}

/** stepLabel is step i's (0-based) words on the strip and in the keys face's lines: its label, else "Question N". */
export const stepLabel = (v: KeysView, i: number) => v.steps[i]?.label || `Question ${i + 1}`;

/** unansweredSteps is the steps (0-based) serve reads as having no answer (answered false; an unknown one is none). */
export const unansweredSteps = (v: KeysView): number[] =>
  v.steps.flatMap((s, i) => (s.answered === false ? [i] : []));

/** boxOpen is whether a view of serve's offers Send but neither way off its step that is not an end (Back past the
 *  first step, Next before the last): the free row's answer box is open in the terminal. */
export function boxOpen(v: KeysView): boolean {
  if (!v.served || v.step < 1 || v.steps.length < 2 || !v.actions.includes("text") || !v.choices.some((c) => c.free)) return false;
  return (v.step > 1 && !v.actions.includes("back")) || (v.step < v.steps.length && !v.actions.includes("next"));
}

/** A page key on the keys face: a digit 1-9, Space, Enter, ← or →. */
export type PageKey = "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9" | "space" | "enter" | "left" | "right";

/** What a page key does on a view of serve's: an action (act), the caret into the free row's field (focus), the line
 *  that the highlight can't be seen (unseen), or nothing. */
export type KeyMove =
  | { do: "act"; action: AnswerAction }
  | { do: "focus" }
  | { do: "unseen" }
  | { do: "none" };

const NONE: KeyMove = { do: "none" };

/**
 * keyMove is the key table of the keys face (design "Keys on the page") on a view of serve's, lit the highlighted
 * row's digit (null: none read). Each key is an action the read offers, never a raw key:
 *   - 1-9: choose that option (a multi-select toggles it); the free row's digit focuses its field; nothing on the last
 *     step (its confirm is submit, its exits sit under More keys);
 *   - Space: on a multi-select, choose the highlighted row (it toggles); else nothing;
 *   - Enter: on the last step submit; on a multi-select next (submit where the dialog has no next); on a single choice
 *     with an answer next, else choose the highlighted row;
 *   - →: next (nothing on the last step); ←: back.
 * Space and Enter act on the highlighted row only when it is one of the step's choices: on the free row they focus its
 * field, with none read they say so, on another row (an exit) they do nothing.
 */
export function keyMove(v: KeysView, key: PageKey, lit: number | null): KeyMove {
  const act = (a: AnswerAction): KeyMove => (v.actions.includes(a.name) ? { do: "act", action: a } : NONE);
  const last = lastStep(v);
  const row = (digit: number): KeyMove => {
    const c = v.choices.find((x) => x.digit === digit);
    if (!c) return NONE;
    return c.free ? { do: "focus" } : act({ name: "choose", digit });
  };
  const highlighted = (): KeyMove => (lit === null ? { do: "unseen" } : row(lit));
  switch (key) {
    case "space":
      return last || !v.multi ? NONE : highlighted();
    case "enter":
      if (last) return act({ name: "submit" });
      if (v.multi) return act({ name: v.actions.includes("next") ? "next" : "submit" });
      return v.steps[v.step - 1]?.answered === true ? act({ name: "next" }) : highlighted();
    case "right":
      return last ? NONE : act({ name: "next" });
    case "left":
      return act({ name: "back" });
  }
  return last ? NONE : row(Number(key));
}

/** The keys face's marks from the page's parse of the screen: the highlighted choice's digit (null: none read), and
 *  blind: the parse found the choices but no highlight (the "can't be seen" line). */
export interface Marks {
  lit: number | null;
  blind: boolean;
}

export const NO_MARKS: Marks = { lit: null, blind: false };

/**
 * marksOf is the marks the keys face draws, from page (the page's parse of the current screen): a frame it parsed no
 * choices on keeps the last marks prev while the face shows the same step (same: serve's read and the screen reach
 * the page as separate events, and a frame read mid-repaint shows none), else has none.
 */
export function marksOf(prev: Marks, same: boolean, page: Dialog | null): Marks {
  if (!page?.choices.length) return same ? prev : NO_MARKS;
  return { lit: page.selected, blind: page.selected === null };
}

/** HOLD_MS is how long the keys face ignores a frame that drops the dialog while the agent still waits. */
export const HOLD_MS = 2000;

/**
 * steadyTakes is whether the keys face, showing shown (null: nothing), draws cur at once: a first view, serve's read
 * after the page's, another step (sameStep), or the same step with at least as many choices does; a frame with no
 * dialog (cur null), one serve no longer reads, or fewer choices on the same step does not (the face keeps shown, and
 * takes cur only once it has lasted HOLD_MS: a repaint, a frame read between two draws).
 */
export function steadyTakes(shown: KeysView | null, cur: KeysView | null): boolean {
  if (!shown) return true;
  if (!cur || (shown.served && !cur.served)) return false;
  return !sameStep(shown, cur) || cur.choices.length >= shown.choices.length;
}

/** sameStep is whether two views show the same step of a dialog: serve's reads of one step number, or the page's
 *  reads whose first choices have the same words (another dialog reads otherwise). */
export function sameStep(a: KeysView, b: KeysView): boolean {
  if (a.served !== b.served || a.step !== b.step) return false;
  return a.served || a.choices[0]?.label === b.choices[0]?.label;
}
