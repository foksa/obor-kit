// Reflow on a narrow panel (decision 2026-12-05; design docs/ui/agent-control.md "Reflow on a narrow panel"): each row
// of the screen is one of four kinds, told from the row alone (blank, rule, grid, text), and a panel narrower than the
// screen wraps every text row at its own width under its text column, while a grid row keeps its columns. On top of
// that, the text rows a TUI broke at its pane's width are joined into paragraphs again. A pure function of the
// screen's rows (sgr.ts) and the rows that are held (the input area and the dialog: they wrap but never join): it
// knows no terminal and no kind of agent. When a join test cannot tell, the rows stay apart.

import { relink, type Run, type Row } from "./sgr";

/** A range of the screen's rows, [from, to), 0-based. */
export interface Range {
  from: number;
  to: number;
}

/**
 * Rows from..to (0-based, to exclusive) drawn as one paragraph: the first row's prefix (indent, gutter glyph, mark, each
 * in its own style), then one text of every row's runs from its text column, joined by one plain space (none after an
 * unfinished URL). `column` is the text column in cells (the hanging indent), `painted` the first row's background to
 * the block's edge (its band).
 */
export interface Paragraph {
  from: number;
  to: number;
  column: number;
  prefix: Run[];
  runs: Run[];
  painted?: string;
}

/**
 * A row's kind: blank (only spaces or a gutter glyph; adds no width), rule (line glyphs only; a 1 px line at the
 * panel's width), grid (box drawing, block glyphs, an aligned gap, paint: keeps its columns) or text (wraps at the
 * panel's width under its text column).
 */
export type Kind = "blank" | "rule" | "grid" | "text";

/** What a screen is drawn as when it reflows: a paragraph of text rows, or row `at` of another kind as the TUI drew it. */
export type Block = { paragraph: Paragraph } | { at: number; kind: Exclude<Kind, "text"> };

/** The right margin the TUIs keep, in cells (Codex's, the widest in the samples). */
const MARGIN = 4;

const SPACE = /[ \u00a0]/;
const GUTTERS = "┃│▌";
const BOX = /[│┌┐└┘├┤╭╮╰╯]/;
const BLOCKS = /[▀-▟]/;
const ALIGNED = /[^ \u00a0][ \u00a0]{3,}[^ \u00a0]/;
const MARKER = /^(?:[0-9]+[.)]|[A-Za-z][.)]|[-*+])(?=[ \u00a0]|$)|^[☐☑☒✓✗]/;
const UNFINISHED_URL = /https?:\/\/(?:\S*[/.\-?=&#])?$/i;

/** The cells a character takes on a terminal: 2 for a wide (East Asian wide or fullwidth, emoji) one, else 1. */
export function cellWidth(ch: string): number {
  const c = ch.codePointAt(0)!;
  const wide =
    (c >= 0x1100 && c <= 0x115f) ||
    (c >= 0x2e80 && c <= 0x303e) ||
    (c >= 0x3041 && c <= 0x33ff) ||
    (c >= 0x3400 && c <= 0x4dbf) ||
    (c >= 0x4e00 && c <= 0x9fff) ||
    (c >= 0xa000 && c <= 0xa4cf) ||
    (c >= 0xac00 && c <= 0xd7a3) ||
    (c >= 0xf900 && c <= 0xfaff) ||
    (c >= 0xfe30 && c <= 0xfe4f) ||
    (c >= 0xff00 && c <= 0xff60) ||
    (c >= 0xffe0 && c <= 0xffe6) ||
    (c >= 0x1f300 && c <= 0x1f64f) ||
    (c >= 0x1f900 && c <= 0x1f9ff) ||
    (c >= 0x20000 && c <= 0x3fffd);
  return wide ? 2 : 1;
}

/** One character of a row, at its cell column, in its run. */
interface Char {
  ch: string;
  col: number;
  run: Run;
}

/** A row as the join tests read it. */
interface Line {
  chars: Char[];
  /** the cell after the row's last character */
  end: number;
  /** index in chars where the text starts (after indent, gutter, mark and list marker) */
  at: number;
  /** the text column in cells */
  column: number;
  gutter?: Char;
  /** the row's text starts with a mark or a list marker: its paragraph starts here */
  mark: boolean;
  text: string;
  kind: Kind;
  /** a text row that may join: not cut with … and short of the screen's last column */
  joinable: boolean;
}

/** The screen's width W in cells: its widest row up to its last non-space cell, painted trailing cells counted. */
export function screenWidth(rows: Row[]): number {
  let w = 0;
  for (const r of rows) w = Math.max(w, cellsOf(r) + (r.fill ?? 0));
  return w;
}

function cellsOf(r: Row): number {
  let n = 0;
  for (const run of r.runs) for (const ch of run.text) n += cellWidth(ch);
  return n;
}

/**
 * The screen as paragraphs and rows: every text row is in a paragraph (each run of text rows that join is one, a text
 * row that joins nothing is a paragraph of one row with its hanging indent), and every row of another kind is a row.
 * Rows in `held` (the input area, the dialog) never join: each text row there is a paragraph of its own.
 */
export function reflow(rows: Row[], held: Range[] = []): Block[] {
  const w = screenWidth(rows);
  const lines = rows.map((r) => line(r, w));
  const isHeld = (i: number) => held.some((h) => i >= h.from && i < h.to);
  const blocks: Block[] = [];
  for (let i = 0; i < rows.length; ) {
    const kind = lines[i].kind;
    if (kind !== "text") {
      blocks.push({ at: i, kind });
      i++;
      continue;
    }
    let j = i;
    if (!isHeld(i)) while (j + 1 < rows.length && !isHeld(j + 1) && joins(lines[j], lines[j + 1], w)) j++;
    blocks.push({ paragraph: paragraph(rows, lines, i, j + 1) });
    i = j + 1;
  }
  return blocks;
}

/** Each row's kind, told from the row alone. */
export function kinds(rows: Row[]): Kind[] {
  const w = screenWidth(rows);
  return rows.map((r) => line(r, w).kind);
}

function line(r: Row, w: number): Line {
  const chars: Char[] = [];
  let col = 0;
  for (const run of r.runs) {
    for (const ch of run.text) {
      chars.push({ ch, col, run });
      col += cellWidth(ch);
    }
  }
  let at = 0;
  const skipSpaces = () => {
    while (at < chars.length && SPACE.test(chars[at].ch)) at++;
  };
  skipSpaces();
  let gutter: Char | undefined;
  if (at < chars.length && GUTTERS.includes(chars[at].ch)) {
    gutter = chars[at++];
    skipSpaces();
  }
  const afterGutter = at;
  let mark = false;
  const c = chars[at]?.ch;
  if (c && isSymbol(c) && !MARKER.test(c) && at + 1 < chars.length && SPACE.test(chars[at + 1].ch)) {
    mark = true;
    at++;
    skipSpaces();
  }
  // a list marker is a prefix like a mark: the text column is after it and its spaces
  const marker = MARKER.exec(chars.slice(at).map((x) => x.ch).join(""));
  if (marker) {
    mark = true;
    at += [...marker[0]].length;
    skipSpaces();
  }
  const text = chars.slice(at).map((x) => x.ch).join("");
  const body = chars.slice(afterGutter).map((x) => x.ch).join("");
  const column = at < chars.length ? chars[at].col : col;
  const kind: Kind =
    body === "" ? "blank"
    : r.rule ? "rule"
    : BOX.test(body) || BLOCKS.test(body) || ALIGNED.test(text) || painted(chars, at) ? "grid"
    : "text";
  const joinable = kind === "text" && text !== "" && !text.endsWith("…") && col < w;
  return { chars, end: col, at, column, gutter, mark, text, kind, joinable };
}

/** A non-ASCII symbol: a mark when one starts a row's text followed by spaces (Claude's ❯ ⏺ ⎿, Codex's › •). */
const isSymbol = (ch: string) => ch.codePointAt(0)! > 0x7f && !/[\p{L}\p{N}\s]/u.test(ch);

/** The row's paint is its drawing: its background changes within its text, or a run is inverse. A space with no
 *  background is no change: Rex sends the gaps between a band's words as cursor moves, which carry none. */
function painted(chars: Char[], at: number): boolean {
  if (chars.some((c) => c.run.inverse)) return true;
  const bgs = new Set(chars.slice(at).filter((c) => c.run.bg || !SPACE.test(c.ch)).map((c) => c.run.bg));
  return bgs.size > 1;
}

/** Whether row b continues row a's paragraph (the design's tests 1-5; test 6, the held rows, is the caller's). A may
 *  carry a mark or a list marker, B never. */
function joins(a: Line, b: Line, w: number): boolean {
  if (!a.joinable || !b.joinable || b.mark) return false;
  if (b.column !== a.column || !sameGutter(a.gutter, b.gutter)) return false;
  const word = b.chars.slice(b.at).findIndex((c) => SPACE.test(c.ch));
  const first = b.chars.slice(b.at, word < 0 ? undefined : b.at + word);
  const wordCells = first.reduce((n, c) => n + cellWidth(c.ch), 0);
  if (a.end + 1 + wordCells <= w - MARGIN || a.end * 4 <= w * 3) return false;
  const lastA = a.chars[a.chars.length - 1].run;
  const firstB = b.chars[b.at].run;
  return lastA.bg === firstB.bg && body(a) === body(b);
}

function sameGutter(x: Char | undefined, y: Char | undefined): boolean {
  if (!x || !y) return !x && !y;
  return x.ch === y.ch && x.col === y.col && x.run.fg === y.run.fg && x.run.bg === y.run.bg;
}

/** The row's body style: the style that holds most of its text's letters (a link, code span or bold word aside). */
function body(l: Line): string {
  const counts = new Map<string, number>();
  for (const c of l.chars.slice(l.at)) {
    if (!/[\p{L}\p{N}]/u.test(c.ch)) continue;
    const r = c.run;
    const key = [r.fg ?? "", r.bg ?? "", r.bold, r.dim, r.italic, r.inverse].join("|");
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  let best = "";
  let most = 0;
  for (const [key, n] of counts) {
    if (n > most) [best, most] = [key, n];
  }
  return best;
}

/** Rows from..to as one paragraph: the first row's prefix, then each row's runs from its text column. */
function paragraph(rows: Row[], lines: Line[], from: number, to: number): Paragraph {
  const first = lines[from];
  const runs: Run[] = [];
  for (let i = from; i < to; i++) {
    const l = lines[i];
    if (i > from) {
      const prev = lines[i - 1];
      // no space after an unfinished URL: A's last word ends in a URL that ends in / . - ? = & #
      const lastWord = prev.text.split(/[ \u00a0]/).pop() ?? "";
      if (!UNFINISHED_URL.test(lastWord)) runs.push(space(prev.chars[prev.chars.length - 1].run.bg));
    }
    runs.push(...slice(l.chars, l.at, l.chars.length));
  }
  const p: Paragraph = { from, to, column: first.column, prefix: slice(first.chars, 0, first.at), runs: relink(runs) };
  if (rows[from].painted) p.painted = rows[from].painted;
  return p;
}

/** The joining space: plain, on the background of the row before it, in no link. */
function space(bg: string | undefined): Run {
  const r: Run = { text: " ", bold: false, dim: false, italic: false, underline: false, inverse: false };
  if (bg) r.bg = bg;
  return r;
}

/** chars[from, to) as runs, each in its own run's style. */
function slice(chars: Char[], from: number, to: number): Run[] {
  const out: Run[] = [];
  for (let k = from; k < to; k++) {
    const { ch, run } = chars[k];
    const prev = out[out.length - 1];
    if (prev && chars[k - 1]?.run === run) prev.text += ch;
    else out.push({ ...run, text: ch });
  }
  return out;
}
