// The terminal view's messages on ghostty itself: ghostty-web's wasm terminal (no canvas, so node runs it) under
// apply, as the view's Terminal holds it. What a mock cannot show: what reaches the scrollback.
import { beforeAll, describe, expect, test } from "vitest";
import { Ghostty, type GhosttyTerminal } from "ghostty-web";
import { apply, scrollback, type TermScreen } from "./term";

let ghostty: Ghostty;
beforeAll(async () => {
  // ghostty-web's loader names the page's global; node has none of that name
  (globalThis as { self?: unknown }).self ??= globalThis;
  ghostty = await Ghostty.load();
});

// Screen is the wasm terminal as the view's ghostty-web Terminal drives it, with the view's scrollback: resize skips
// the size it has, write writes.
class Screen implements TermScreen {
  t: GhosttyTerminal;
  constructor(public cols: number, public rows: number) {
    this.t = ghostty.createTerminal(cols, rows, { scrollbackLimit: scrollback });
  }
  write(d: string | Uint8Array) { this.t.write(d); }
  resize(cols: number, rows: number) {
    if (cols === this.cols && rows === this.rows) return;
    this.cols = cols;
    this.rows = rows;
    this.t.resize(cols, rows);
  }
}

const bytes = (s: string) => new TextEncoder().encode(s).buffer as ArrayBuffer;
const paint = (cols: number, rows: number) => JSON.stringify({ type: "paint", repaint: true, cols, rows });

describe("the view's terminal on ghostty", () => {
  test("keeps no scrollback: lines that scroll off the screen, a repaint's and a resize's, are gone", () => {
    const s = new Screen(80, 24);
    apply(s, paint(40, 5));
    const lines = Array.from({ length: 300 }, (_, i) => `line ${i}`).join("\r\n");
    apply(s, bytes(lines));
    expect(s.t.getLine(4)?.map((c) => String.fromCodePoint(c.codepoint || 32)).join("").trimEnd(),
      "the precondition: the last line is on the screen").toBe("line 299");
    expect(s.t.getScrollbackLength(), "300 lines on a 5-row screen").toBe(0);
    apply(s, paint(30, 3));
    apply(s, bytes(lines));
    expect(s.t.getScrollbackLength(), "after a repaint at another size").toBe(0);
  });
});
