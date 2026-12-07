// The terminal view's messages on ghostty itself: ghostty-web's wasm terminal (no canvas, so node runs it) under
// apply, as the view's Terminal holds it. What a mock cannot show: what reaches the scrollback.
import { beforeAll, describe, expect, test } from "vitest";
import { Ghostty, type GhosttyTerminal } from "ghostty-web";
import { apply, scrollbackBytes, type TermScreen } from "./term";

let ghostty: Ghostty;
beforeAll(async () => {
  // ghostty-web's loader names the page's global; node has none of that name
  (globalThis as { self?: unknown }).self ??= globalThis;
  ghostty = await Ghostty.load();
});

// Screen is the wasm terminal as the view's ghostty-web Terminal drives it: resize skips the size it has, write
// writes; reset is ghostty-web's own (free the terminal, make a new one of its size), which apply must never call.
class Screen implements TermScreen {
  t: GhosttyTerminal;
  constructor(public cols: number, public rows: number) {
    this.t = ghostty.createTerminal(cols, rows, { scrollbackLimit: scrollbackBytes });
  }
  write(d: string | Uint8Array) { this.t.write(d); }
  resize(cols: number, rows: number) {
    if (cols === this.cols && rows === this.rows) return;
    this.cols = cols;
    this.rows = rows;
    this.t.resize(cols, rows);
  }
  reset() {
    this.t.free();
    this.t = ghostty.createTerminal(this.cols, this.rows, { scrollbackLimit: scrollbackBytes });
  }
  // scrollback is the scrollback's lines, oldest first, as text
  scrollback(): string[] {
    const out: string[] = [];
    for (let i = 0; i < this.t.getScrollbackLength(); i++) {
      out.push((this.t.getScrollbackLine(i) ?? [])
        .map((c) => (c.codepoint > 31 && c.codepoint <= 0x10ffff ? String.fromCodePoint(c.codepoint) : " "))
        .join("").trimEnd());
    }
    return out;
  }
}

const bytes = (s: string) => new TextEncoder().encode(s).buffer as ArrayBuffer;
const paint = (cols: number, rows: number) => JSON.stringify({ type: "paint", repaint: true, cols, rows });

// firstPaint is a stream's first paint as obor web sends it (term.go's history): the pane's scrollback, each line
// ended by CR LF, the style reset, rows-1 line feeds, the cursor home, then herdr's full frame of the screen.
function firstPaint(history: string[], rows: number, screen: string[]): ArrayBuffer {
  const frame = "\x1b[2J" + screen.map((l, i) => `\x1b[${i + 1};1H${l}`).join("");
  return bytes(history.map((l) => l + "\r\n").join("") + "\x1b[0m" + "\n".repeat(rows - 1) + "\x1b[H" + frame);
}

const numbered = (n: number, tag: string) => Array.from({ length: n }, (_, i) => `${tag} ${i}`);

describe("the view's terminal on ghostty", () => {
  test("a long history, 3,000 lines, reaches the scrollback whole and in order", () => {
    const s = new Screen(80, 24);
    const history = numbered(3000, "history");
    apply(s, paint(120, 40));
    apply(s, firstPaint(history, 40, ["$ "]));
    expect(s.scrollback()).toEqual(history);
  });

  test("a repaint at another size after a screen of text: the scrollback is the replayed history alone, none of the old screen's rows", () => {
    const s = new Screen(80, 24);
    const old = Array.from({ length: 43 }, (_, i) => `old row ${i} ` + "x".repeat(170));
    apply(s, paint(193, 43));
    apply(s, firstPaint([], 43, old));
    expect(s.scrollback(), "the precondition: a full screen of old text, none of it scrolled back").toEqual([]);
    const history = numbered(50, "history");
    apply(s, paint(189, 41)); // the stream opened again at another view's Fit
    apply(s, firstPaint(history, 41, ["fitted"]));
    expect(s.scrollback()).toEqual(history);
  });

  test("a Claude-style repaint (cursor up and the rows written again) and herdr's later full frame add nothing to the scrollback", () => {
    const s = new Screen(80, 24);
    const history = numbered(30, "history");
    apply(s, paint(40, 5));
    apply(s, firstPaint(history, 5, ["a", "b", "c", "d", "e"]));
    expect(s.scrollback(), "the precondition: the history scrolled back").toEqual(history);
    for (let i = 0; i < 20; i++) {
      apply(s, bytes(`\x1b[5;1H\x1b[3A\r\x1b[2Kworking ${i}\r\n\x1b[2Kline\r\n\x1b[2Kprompt`));
      apply(s, bytes([1, 2, 3, 4, 5].map((r) => `\x1b[${r};1Hrow ${r} at ${i}`.padEnd(40)).join("")));
    }
    expect(s.scrollback()).toEqual(history);
  });

  test("the scrollback's budget keeps 10,000 lines of a 200-column pane", () => {
    const s = new Screen(200, 50);
    const line = "y".repeat(199) + "\r\n";
    for (let i = 0; i < 110; i++) s.write(line.repeat(100));
    expect(s.t.getScrollbackLength()).toBeGreaterThanOrEqual(10000);
  });
});
