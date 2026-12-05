// A dialog's choices read from a screen's rows (plan W4; design docs/ui/agent-control.md "Answer panel"; probe
// docs/research/console-probes-dialogs.md). A pure function of the rows sgr.ts gives, styled or text: it knows no kind,
// no terminal and no status. The caller reads choices only while the agent is blocked: a numbered list in prose (pi's,
// Codex's printed question) reads as choices too.

import type { Range } from "./reflow";
import type { Row } from "./sgr";

/** A numbered choice: the digit that picks it, its label, its second line (the indented rows under it, joined),
 *  its row, and whether it is the dialog's free-text choice. */
export interface Choice {
  digit: number;
  label: string;
  second: string;
  row: number;
  free: boolean;
}

/** How the selected choice was read: a glyph before its number, its style alone, or not at all. */
export type SelectedBy = "glyph" | "style" | "none";

/**
 * The dialog on a screen: its choices in order, the selected one's digit (null: none read) and how, and its row range
 * (from the last paragraph before the first choice to the screen's end).
 */
export interface Dialog {
  choices: Choice[];
  selected: number | null;
  by: SelectedBy;
  range: Range;
}

/** A choice row once OpenCode's ┃ gutter is blanked: indent, an optional selection mark (Claude's ❯, Codex's ›, agy's
 *  >; OpenCode marks none), `N.` with N 1-9, a label. */
const CHOICE = /^( *)(?:([❯›>]) +)?([1-9])\. +(\S.*)$/;
/** The labels of a free-text choice: Claude's, OpenCode's, Codex's. */
const FREE = /^(Type something\.?|Type your own answer|Other)$/;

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
    digit: parsed.digit, label: parsed.label, second: seconds.join(" "), row, free: FREE.test(parsed.label),
  }));
  const marked = run.filter((c) => c.parsed.mark);
  let selected: number | null = null;
  let by: SelectedBy = "none";
  if (marked.length === 1) {
    selected = marked[0].parsed.digit;
    by = "glyph";
  } else if (marked.length === 0) {
    const odd = oddStyle(run.map(({ row, parsed }) => styleOf(rows[row], parsed.at)));
    if (odd !== null) {
      selected = choices[odd].digit;
      by = "style";
    }
  }
  return { choices, selected, by, range: rangeOf(rows, texts, choices[0].row) };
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
