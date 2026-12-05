// A screen as ScreenView draws it, as pure rules: the rows a screen event draws (sgr.ts), its facts line, the input area
// it hides, the dialog rows it marks, its rows keyed for a repaint, reflowed (reflow.ts) and copied as text, and the
// "Reflow paragraphs" choice this browser keeps.
import { rows, type Row, type ScreenFormat } from "./sgr";
import { reflow as paragraphs, screenWidth, type Kind, type Paragraph, type Range } from "./reflow";
import { dialogChoices } from "./dialog";
import type { ScreenText } from "../client/types";

// Screen is what the view draws: a screen event's text, and its styled form with that form's format (ansi, vt or
// text; a text read has no styled form), and the TUI's input area when its kind's rule found it.
export type Screen = Pick<ScreenText, "text" | "styled" | "format" | "chrome">;

// The ⋯ menu's "Reflow paragraphs" is on unless this browser kept it off (every access may throw: then it is on, and
// a choice lasts this page only).
const REFLOW_KEY = "obor-reflow";
export function reflowSaved(): boolean {
  try { return localStorage.getItem(REFLOW_KEY) !== "off"; } catch { return true; }
}
export function saveReflow(on: boolean) {
  try { localStorage.setItem(REFLOW_KEY, on ? "on" : "off"); } catch { /* kept for this page only */ }
}

// screenRows is the one drawing path: a styled read's rows from its styled form, any other's from its text.
export function screenRows(s: Screen): Row[] {
  const format = s.format === "ansi" || s.format === "vt" ? (s.format as ScreenFormat) : "text";
  return format !== "text" && s.styled ? rows(s.styled, format) : rows(s.text, "text");
}

// screenLine is the agent's facts line on how its screen is read ("": no screen read yet).
export function screenLine(s: Screen | null): string {
  if (!s) return "";
  return (s.format === "ansi" || s.format === "vt") && s.styled ? "Screen: styled" : "Screen: text (hc gives no colours)";
}

// hiddenFrom is the first row the view hides: the input area's top while the screen has one, it is not shown and the
// agent is not at a dialog (null: nothing is hidden).
export function hiddenFrom(s: Screen | null, show: boolean, blocked: boolean): number | null {
  return s?.chrome && !show && !blocked ? s.chrome.from : null;
}

// shownText is the screen's text by row: every row, or the rows above its hidden input area.
function shownText(s: Screen, show: boolean, blocked: boolean): string {
  const from = hiddenFrom(s, show, blocked);
  return from === null ? s.text : s.text.split("\n").slice(0, from).join("\n");
}

// markOf is the rows of a screen the dialog mark rules, [from, to) of rs, the screen's own rows: its dialog's range
// while the agent is blocked (null: not blocked, or no dialog read from rs). Each screen's mark is its own rows'.
export const markOf = (rs: Row[], blocked: boolean): Range | null => (blocked ? dialogChoices(rs)?.range ?? null : null);

// heldRows is the rows that never join when the screen reflows: its input area and the marked dialog.
export const heldRows = (s: Screen | null, mark: Range | null): Range[] => [s?.chrome, mark].filter((r): r is Range => !!r);

// reflows is whether the rows are drawn reflowed: reflow on, and the block (cells wide; 0: not measured) narrower
// than the screen's widest row.
export const reflows = (rs: Row[], on: boolean, cells: number) => on && cells > 0 && cells < screenWidth(rs);

// Drawn is how the view draws a screen: the input area shown or not, at a dialog (its dialog marked), the reflow
// switch and the block's width in cells (0: not measured).
export type Drawn = { show: boolean; blocked: boolean; reflow: boolean; cells: number };

// copyText is the screen as the view draws it, as text (the ⋯ menu's Copy screen): reflowed, a paragraph of rows that
// joined is one line (its prefix once, its rows' text joined as drawn) and every other row is its row; otherwise the
// rows. The hidden input area's rows are left out.
export function copyText(s: Screen, d: Drawn): string {
  const rs = screenRows(s);
  if (!reflows(rs, d.reflow, d.cells)) return shownText(s, d.show, d.blocked);
  const to = hiddenFrom(s, d.show, d.blocked) ?? rs.length;
  const lines = s.text.split("\n");
  const out: string[] = [];
  for (const b of paragraphs(rs, heldRows(s, markOf(rs, d.blocked)))) {
    if (!("paragraph" in b)) {
      if (b.at >= to) break;
      out.push(lines[b.at] ?? textOf(rs[b.at]));
      continue;
    }
    const p = b.paragraph;
    if (p.from >= to) break;
    const joined = [...p.prefix, ...p.runs].map((run) => run.text).join("");
    out.push(p.to - p.from > 1 ? joined : (lines[p.from] ?? joined));
  }
  return out.join("\n");
}

export const sameDrawing = (a: Screen, b: Screen) => a.text === b.text && a.styled === b.styled && a.format === b.format;
const sameChrome = (a: Screen["chrome"], b: Screen["chrome"]) =>
  a === b || (!!a && !!b && a.from === b.from && a.to === b.to && a.draft === b.draft);
export const same = (a: Screen | null, b: Screen | null) =>
  a === b || (!!a && !!b && sameDrawing(a, b) && sameChrome(a.chrome, b.chrome));

// keyed gives each row a key from its content (and its place among equal rows): a repaint keeps every unchanged
// row's element and replaces only the rows that changed.
export function keyed(rs: Row[]): { key: string; row: Row }[] {
  const seen = new Map<string, number>();
  return rs.map((row) => {
    const sig = JSON.stringify(row);
    const n = seen.get(sig) ?? 0;
    seen.set(sig, n + 1);
    return { key: `${n}:${sig}`, row };
  });
}

// Item is one drawn element of a reflowed screen: a paragraph of text rows (its prefix and text as one row of runs)
// starting at row i, or row i of another kind as the TUI drew it.
type Item = { key: string; row: Row; i: number; kind: Kind; para?: Paragraph };

// items is a screen reflowed: paragraphs keyed by their content, rows by keyed's keys (an unchanged row keeps its
// element), the input area's and the dialog's rows never joined.
export function items(rs: Row[], held: Range[]): Item[] {
  const keys = keyed(rs);
  const seen = new Map<string, number>();
  return paragraphs(rs, held).map((b) => {
    if (!("paragraph" in b)) return { ...keys[b.at], i: b.at, kind: b.kind };
    const p = b.paragraph;
    const sig = JSON.stringify(p);
    const n = seen.get(sig) ?? 0;
    seen.set(sig, n + 1);
    const row: Row = p.painted ? { runs: [...p.prefix, ...p.runs], painted: p.painted, rule: false } : { runs: [...p.prefix, ...p.runs], rule: false };
    return { key: `p${n}:${sig}`, row, i: p.from, kind: "text", para: p };
  });
}

// ruleColour is a rule row's colour: its glyphs' foreground (undefined: the surface's).
export const ruleColour = (r: Row) => r.runs.find((run) => run.fg && run.text.trim())?.fg;
export function textOf(r: Row): string {
  return r.runs.map((run) => run.text).join("");
}

// linkText is the text a link has in its row: run j and the runs beside it that carry the same link.
export function linkText(r: Row, j: number): string {
  const l = r.runs[j].link;
  const sameLink = (k: number) => {
    const o = r.runs[k]?.link;
    return !!l && !!o && o.href === l.href && o.terminal === l.terminal && o.id === l.id;
  };
  let from = j;
  let to = j;
  while (sameLink(from - 1)) from--;
  while (sameLink(to + 1)) to++;
  return r.runs.slice(from, to + 1).map((run) => run.text).join("");
}
