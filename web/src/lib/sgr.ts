// Rows of styled runs from a terminal screen (plan W10, decision 15; design docs/ui/agent-control.md "The screen drawn
// as the terminal draws it"; the subset is the probe's "What the page must parse", docs/research/console-probes-screen.md).
// A pure parser: herdr's `ansi` read, Rex's `vt` read or a text read in, rows of runs out. Nothing from the terminal
// becomes markup: a run's text is text, its colours are CSS values built from parsed numbers only, and a link is an
// http(s) URL parsed by URL.

/** The form of a screen read: herdr's `ansi`, Rex's `vt` (escapes) or a terminal's text read. */
export type ScreenFormat = "ansi" | "vt" | "text";

/** A link on the screen: an OSC 8 hyperlink the terminal kept (`terminal`), or a URL printed in a row's text. */
export interface Link {
  href: string;
  terminal: boolean;
  /** The OSC 8 `id=` parameter: runs (and rows) that share it are one link. */
  id?: string;
}

/**
 * A run of text in one style. `fg`/`bg` are the colours to draw, as CSS values: inverse already swapped, dim already
 * mixed into the foreground, the contrast guard already applied; absent, the surface's own (`--term-fg`, `--term-bg`).
 * The flags say what the terminal asked for (W4 reads them, e.g. Codex's bold and inverse selection).
 */
export interface Run {
  text: string;
  fg?: string;
  bg?: string;
  bold: boolean;
  dim: boolean;
  italic: boolean;
  underline: boolean;
  inverse: boolean;
  link?: Link;
}

/**
 * One screen row. Its trailing spaces are dropped; `painted` is the background they carried (the row is painted to the
 * block's edge in it) and `fill` how many cells they were, `rule` says the row holds only horizontal line glyphs and
 * spaces (drawn as a rule in the glyphs' colour, its runs' `fg`).
 */
export interface Row {
  runs: Run[];
  painted?: string;
  fill?: number;
  rule: boolean;
}

/**
 * The terminal surface, dark in both themes (owner 12-05): the one table of its colours. The 16 colours come from
 * obor's dark tokens; a run's colour among them is written as its palette name (`var(--term-1)`), so `termVars` is
 * what the screen's root sets.
 */
export const palette = {
  bg: "#121416",
  fg: "#c9ced6",
  link: "#6aa6f8",
  colors: [
    "#1f2226", "#f26d6d", "#4cc38a", "#f2b441", "#6aa6f8", "#b39dfa", "#4fc1d0", "#c9ced6",
    "#6b727c", "#ff8a8a", "#6fdca6", "#ffcf6b", "#8fbcff", "#cdb9ff", "#7fd8e3", "#e6e8eb",
  ],
} as const;

/** The `--term-*` custom properties of the surface: `--term-bg`, `--term-fg`, `--term-link` and `--term-0`…`--term-15`. */
export function termVars(): Record<string, string> {
  const vars: Record<string, string> = { "--term-bg": palette.bg, "--term-fg": palette.fg, "--term-link": palette.link };
  palette.colors.forEach((c, i) => (vars[`--term-${i}`] = c));
  return vars;
}

/** The lowest contrast a foreground with a letter or digit is drawn at (WCAG ratio). */
export const MIN_CONTRAST = 3;

type RGB = [number, number, number];
/** A colour as the parser holds it: the CSS value it is written as, and its sRGB value for mixing and contrast. */
interface Colour {
  css: string;
  rgb: RGB;
}

interface Pen {
  fg?: Colour;
  bg?: Colour;
  bold: boolean;
  dim: boolean;
  italic: boolean;
  underline: boolean;
  inverse: boolean;
  link?: Link;
}

/** A run as parsed, before colours resolve; `bare` is a Rex cursor-forward's spaces (no background, no style). */
interface Cell {
  text: string;
  pen: Pen;
  bare?: boolean;
}

const plainPen = (): Pen => ({ bold: false, dim: false, italic: false, underline: false, inverse: false });

/**
 * The rows of a screen read. Rows end at "\n" (a "\r" is dropped), so row i is row i of the read's text form. A text
 * read gives rows of plain runs. In a styled read, SGR sets the style, OSC 8 the link (kept for http and https only),
 * a CSI n C is n spaces with no background, and every other control sequence is dropped, never shown as text.
 */
export function rows(screen: string, format: ScreenFormat): Row[] {
  const lines = format === "text" ? textLines(screen) : styledLines(screen);
  const trailing = format === "ansi" ? /\s/ : / /;
  return lines.map((cells) => finish(cells, trailing));
}

function textLines(screen: string): Cell[][] {
  return screen.split("\n").map((line) => {
    const text = line.replaceAll("\r", "");
    return text ? [{ text, pen: plainPen() }] : [];
  });
}

function styledLines(screen: string): Cell[][] {
  const lines: Cell[][] = [[]];
  let pen = plainPen();
  let text = "";
  const flush = () => {
    if (text) lines[lines.length - 1].push({ text, pen: { ...pen } });
    text = "";
  };
  for (let i = 0; i < screen.length; ) {
    const c = screen[i];
    if (c === "\r") {
      i++;
    } else if (c === "\n") {
      flush();
      lines.push([]);
      i++;
    } else if (c === "\x1b") {
      flush();
      const n = escapeLength(screen, i);
      const seq = screen.slice(i, i + n);
      i += n;
      if (seq[1] === "[") {
        const final = seq[seq.length - 1];
        const params = seq.slice(2, -1);
        if (final === "m" && /^[0-9;:]*$/.test(params)) pen = applySGR(pen, params);
        else if (final === "C" && /^[0-9]*$/.test(params)) {
          lines[lines.length - 1].push({ text: " ".repeat(Math.max(1, Number(params) || 1)), pen: plainPen(), bare: true });
        }
      } else if (seq.startsWith("\x1b]8;")) {
        pen = { ...pen, link: osc8(seq) };
      }
    } else {
      text += c;
      i++;
    }
  }
  flush();
  return lines;
}

/** The length of the escape sequence at s[i] (an ESC): CSI to its final byte, OSC/DCS/SOS/PM/APC to BEL or ST, a
 *  charset selection's three bytes, else two. An unterminated sequence runs to the end. */
function escapeLength(s: string, i: number): number {
  const kind = s[i + 1];
  if (kind === undefined) return 1;
  if (kind === "[") {
    let j = i + 2;
    while (j < s.length && s.charCodeAt(j) >= 0x20 && s.charCodeAt(j) <= 0x3f) j++;
    return Math.min(j + 1, s.length) - i;
  }
  if ("]PX^_".includes(kind)) {
    for (let j = i + 2; j < s.length; j++) {
      if (s[j] === "\x07") return j + 1 - i;
      if (s[j] === "\x1b" && s[j + 1] === "\\") return j + 2 - i;
    }
    return s.length - i;
  }
  if ("()*+".includes(kind)) return Math.min(3, s.length - i);
  return 2;
}

/** The link an OSC 8 sequence opens: undefined when it closes one, or when its URI is not http or https (a file:// URI
 *  names a path on the agent's machine, not the viewer's). */
function osc8(seq: string): Link | undefined {
  const body = seq.slice(4).replace(/(\x07|\x1b\\)$/, "");
  const cut = body.indexOf(";");
  if (cut < 0) return undefined;
  const href = webURL(body.slice(cut + 1));
  if (!href) return undefined;
  const id = body
    .slice(0, cut)
    .split(":")
    .find((p) => p.startsWith("id="))
    ?.slice(3);
  return id ? { href, terminal: true, id } : { href, terminal: true };
}

/** s as an http(s) URL with a host, normalised by URL; undefined otherwise. */
function webURL(s: string): string | undefined {
  if (!/^https?:\/\//i.test(s)) return undefined;
  try {
    const u = new URL(s);
    return (u.protocol === "http:" || u.protocol === "https:") && u.hostname ? u.href : undefined;
  } catch {
    return undefined;
  }
}

function applySGR(pen: Pen, params: string): Pen {
  const p: Pen = { ...pen };
  const list = params === "" ? ["0"] : params.split(";");
  for (let k = 0; k < list.length; k++) {
    const param = list[k];
    if (param.includes(":")) {
      // ITU form: 38:5:n, 38:2:[colourspace:]r:g:b, 4:n
      const sub = param.split(":").map((x) => (x === "" ? 0 : Number(x)));
      if (sub[0] === 38 || sub[0] === 48) {
        const rest = sub[1] === 2 && sub.length >= 6 ? [2, ...sub.slice(-3)] : sub.slice(1);
        const colour = extended(rest, 0);
        if (colour) p[sub[0] === 38 ? "fg" : "bg"] = colour.colour;
      } else if (sub[0] === 4) {
        p.underline = sub[1] !== 0;
      }
      continue;
    }
    const n = param === "" ? 0 : Number(param);
    if (n === 38 || n === 48) {
      const colour = extended(list.map((x) => (x === "" ? 0 : Number(x))), k + 1);
      if (!colour) break; // a broken extended colour leaves the rest unread
      p[n === 38 ? "fg" : "bg"] = colour.colour;
      k += colour.used;
      continue;
    }
    if (n === 0) Object.assign(p, plainPen(), { fg: undefined, bg: undefined, link: p.link });
    else if (n === 1) p.bold = true;
    else if (n === 2) p.dim = true;
    else if (n === 3) p.italic = true;
    else if (n === 4) p.underline = true;
    else if (n === 7) p.inverse = true;
    else if (n === 22) p.bold = p.dim = false;
    else if (n === 23) p.italic = false;
    else if (n === 24) p.underline = false;
    else if (n === 27) p.inverse = false;
    else if (n >= 30 && n <= 37) p.fg = indexed(n - 30);
    else if (n >= 90 && n <= 97) p.fg = indexed(n - 90 + 8);
    else if (n >= 40 && n <= 47) p.bg = indexed(n - 40);
    else if (n >= 100 && n <= 107) p.bg = indexed(n - 100 + 8);
    else if (n === 39) p.fg = undefined;
    else if (n === 49) p.bg = undefined;
    // anything else (blink 5, conceal 8, strike 9, fonts, …) is ignored
  }
  return p;
}

/** The colour of an extended SGR's arguments at nums[k] (5;n or 2;r;g;b) and how many it used. */
function extended(nums: number[], k: number): { colour: Colour; used: number } | undefined {
  if (nums[k] === 5 && k + 1 < nums.length && isByte(nums[k + 1])) return { colour: indexed(nums[k + 1]), used: 2 };
  if (nums[k] === 2 && k + 3 < nums.length && [1, 2, 3].every((d) => isByte(nums[k + d]))) {
    const rgb: RGB = [nums[k + 1], nums[k + 2], nums[k + 3]];
    return { colour: { css: hex(rgb), rgb }, used: 4 };
  }
  return undefined;
}

const isByte = (n: number) => Number.isInteger(n) && n >= 0 && n <= 255;

/** Colour n of the 256: 0-15 the palette's (by name), 16-231 the 6×6×6 cube, 232-255 the greys. */
function indexed(n: number): Colour {
  if (n < 16) return { css: `var(--term-${n})`, rgb: rgbOf(palette.colors[n]) };
  let rgb: RGB;
  if (n < 232) {
    const level = (v: number) => (v === 0 ? 0 : 55 + 40 * v);
    const m = n - 16;
    rgb = [level(Math.floor(m / 36)), level(Math.floor(m / 6) % 6), level(m % 6)];
  } else {
    const g = 8 + 10 * (n - 232);
    rgb = [g, g, g];
  }
  return { css: hex(rgb), rgb };
}

const surfaceFg: Colour = { css: "var(--term-fg)", rgb: rgbOf(palette.fg) };
const surfaceBg: Colour = { css: "var(--term-bg)", rgb: rgbOf(palette.bg) };

/** A row's runs: colours resolved, the guard applied, trailing spaces dropped, printed URLs linked, like runs merged. */
function finish(cells: Cell[], trailing: RegExp): Row {
  let runs: Run[] = cells.flatMap(resolve);
  let painted: string | undefined;
  let trimmed = false;
  let fill = 0;
  while (runs.length) {
    const last = runs[runs.length - 1];
    let end = last.text.length;
    while (end > 0 && trailing.test(last.text[end - 1])) end--;
    if (end === last.text.length) break;
    if (!trimmed) painted = last.bg;
    trimmed = true;
    fill += last.text.length - end;
    if (end === 0) runs.pop();
    else {
      runs[runs.length - 1] = { ...last, text: last.text.slice(0, end) };
      break;
    }
  }
  runs = merge(linkify(runs));
  const text = runs.map((r) => r.text).join("");
  return painted ? { runs, painted, fill, rule: isRule(text) } : { runs, rule: isRule(text) };
}

const RULE_GLYPHS = "─━═▀▄╌";
function isRule(text: string): boolean {
  return /[─━═▀▄╌]/.test(text) && [...text].every((ch) => ch === " " || RULE_GLYPHS.includes(ch));
}

/** A cell as drawn: inverse swapped after defaults resolve, dim mixed 60 % into its background, then the 3:1 guard on a
 *  run with a letter or digit, leaving box-drawing and block glyphs (U+2500-U+259F) as sent. */
function resolve(cell: Cell): Run[] {
  const { pen } = cell;
  const flags = { bold: pen.bold, dim: pen.dim, italic: pen.italic, underline: pen.underline, inverse: pen.inverse };
  if (cell.bare) return [{ text: cell.text, bold: false, dim: false, italic: false, underline: false, inverse: false }];
  let fg = pen.fg;
  let bg = pen.bg;
  if (pen.inverse) [fg, bg] = [bg ?? surfaceBg, fg ?? surfaceFg];
  const under = bg ?? surfaceBg;
  if (pen.dim) {
    const rgb = mix(fg?.rgb ?? surfaceFg.rgb, under.rgb, 0.6);
    fg = { css: hex(rgb), rgb };
  }
  const base = (text: string, colour: Colour | undefined): Run => {
    const run: Run = { text, ...flags };
    if (colour) run.fg = colour.css;
    if (bg) run.bg = bg.css;
    if (pen.link) run.link = pen.link;
    return run;
  };
  const shown = fg?.rgb ?? surfaceFg.rgb;
  if (!/[\p{L}\p{N}]/u.test(cell.text) || contrast(shown, under.rgb) >= MIN_CONTRAST) return [base(cell.text, fg)];
  const liftedRGB = lift(shown, under.rgb);
  const lifted: Colour = { css: hex(liftedRGB), rgb: liftedRGB };
  // box and block glyphs keep the colour as sent; the rest of the run is lifted
  return cell.text
    .split(/([─-▟]+)/u)
    .filter(Boolean)
    .map((part) => base(part, /^[─-▟]/u.test(part) ? fg : lifted));
}

/** Runs put together from rows (a reflowed paragraph) with their printed URLs found again on the whole text, so a URL
 *  the TUI broke across rows links whole; OSC 8 links stay as sent. */
export function relink(runs: Run[]): Run[] {
  const bare = runs.map((r) => {
    if (!r.link || r.link.terminal) return r;
    const { link: _, ...rest } = r;
    return rest;
  });
  return merge(linkify(merge(bare)));
}

/** Printed http(s) URLs in a row's text linked, outside OSC 8 links. A URL runs to whitespace, less trailing
 *  . , ; : ! ? and an unmatched ) ] > ' ". It may span runs; they are split at its ends. */
function linkify(runs: Run[]): Run[] {
  const spans: { from: number; to: number; href: string }[] = [];
  let offset = 0;
  let segment = "";
  let segmentStart = 0;
  const scan = () => {
    for (const m of segment.matchAll(/https?:\/\/\S+/gi)) {
      const url = trimURL(m[0]);
      const href = webURL(url);
      if (href) spans.push({ from: segmentStart + m.index, to: segmentStart + m.index + url.length, href });
    }
  };
  for (const r of runs) {
    if (r.link) {
      scan();
      segment = "";
      segmentStart = offset + r.text.length;
    } else segment += r.text;
    offset += r.text.length;
  }
  scan();
  if (!spans.length) return runs;
  const out: Run[] = [];
  let at = 0;
  for (const r of runs) {
    const start = at;
    const end = at + r.text.length;
    at = end;
    if (r.link) {
      out.push(r);
      continue;
    }
    const cuts = new Set([start, end]);
    for (const s of spans) {
      if (s.from > start && s.from < end) cuts.add(s.from);
      if (s.to > start && s.to < end) cuts.add(s.to);
    }
    const points = [...cuts].sort((a, b) => a - b);
    for (let k = 0; k + 1 < points.length; k++) {
      const piece: Run = { ...r, text: r.text.slice(points[k] - start, points[k + 1] - start) };
      const span = spans.find((s) => s.from <= points[k] && points[k] < s.to);
      if (span) piece.link = { href: span.href, terminal: false };
      out.push(piece);
    }
  }
  return out;
}

const PAIRS: Record<string, string> = { ")": "(", "]": "[", ">": "<" };
function trimURL(url: string): string {
  const count = (s: string, ch: string) => s.split(ch).length - 1;
  for (;;) {
    const last = url[url.length - 1];
    if (".,;:!?".includes(last)) url = url.slice(0, -1);
    else if (last in PAIRS && count(url, last) > count(url, PAIRS[last])) url = url.slice(0, -1);
    else if ((last === "'" || last === '"') && count(url, last) % 2 === 1) url = url.slice(0, -1);
    else return url;
  }
}

/** Adjacent runs of one style (and one link) as one run. */
function merge(runs: Run[]): Run[] {
  const out: Run[] = [];
  for (const r of runs) {
    const prev = out[out.length - 1];
    if (prev && sameStyle(prev, r)) out[out.length - 1] = { ...prev, text: prev.text + r.text };
    else out.push(r);
  }
  return out;
}

function sameStyle(a: Run, b: Run): boolean {
  return (
    a.fg === b.fg &&
    a.bg === b.bg &&
    a.bold === b.bold &&
    a.dim === b.dim &&
    a.italic === b.italic &&
    a.underline === b.underline &&
    a.inverse === b.inverse &&
    a.link?.href === b.link?.href &&
    a.link?.terminal === b.link?.terminal &&
    a.link?.id === b.link?.id
  );
}

// Colour arithmetic: sRGB, WCAG relative luminance and contrast, OKLCH for the guard's lightness-only lift.

function rgbOf(hexColour: string): RGB {
  const v = parseInt(hexColour.slice(1), 16);
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255];
}

function hex(rgb: RGB): string {
  return "#" + rgb.map((v) => Math.round(Math.min(255, Math.max(0, v))).toString(16).padStart(2, "0")).join("");
}

function mix(a: RGB, b: RGB, weightA: number): RGB {
  return [0, 1, 2].map((i) => Math.round(a[i] * weightA + b[i] * (1 - weightA))) as RGB;
}

const toLinear = (v: number) => {
  const c = v / 255;
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
};
const fromLinear = (c: number) => 255 * (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);

function luminance(rgb: RGB): number {
  const [r, g, b] = rgb.map(toLinear);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The WCAG contrast ratio of two colours. */
export function contrast(a: RGB, b: RGB): number {
  const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

/** fg moved in OKLCH lightness alone (hue and chroma kept, clipped to sRGB) until it reaches 3:1 on bg: lighter on a
 *  background that white contrasts more with, darker otherwise; the least change that gets there. */
function lift(fg: RGB, bg: RGB): RGB {
  const [l, c, h] = toOklch(fg);
  const lighter = contrast([255, 255, 255], bg) >= contrast([0, 0, 0], bg);
  const at = (L: number) => fromOklch(L, c, h).map(Math.round) as RGB;
  let lo = l;
  let hi = lighter ? 1 : 0;
  for (let k = 0; k < 30; k++) {
    const mid = (lo + hi) / 2;
    if (contrast(at(mid), bg) >= MIN_CONTRAST) hi = mid;
    else lo = mid;
  }
  return at(hi);
}

function toOklch(rgb: RGB): [number, number, number] {
  const [r, g, b] = rgb.map(toLinear);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s;
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return [L, Math.hypot(A, B), Math.atan2(B, A)];
}

function fromOklch(L: number, C: number, H: number): RGB {
  const A = C * Math.cos(H);
  const B = C * Math.sin(H);
  const l = (L + 0.3963377774 * A + 0.2158037573 * B) ** 3;
  const m = (L - 0.1055613458 * A - 0.0638541728 * B) ** 3;
  const s = (L - 0.0894841775 * A - 1.291485548 * B) ** 3;
  const r = 4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s;
  const g = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s;
  const b = -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s;
  return [r, g, b].map((v) => Math.min(255, Math.max(0, fromLinear(Math.min(1, Math.max(0, v)))))) as RGB;
}
