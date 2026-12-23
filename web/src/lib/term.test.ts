import { describe, expect, test, vi } from "vitest";
import {
  apply, bottomFrame, boxScrolls, bufferRow, cacheCells, closedLine, cursorScroll, dragLines, fitArea, fitScrollbar, fitSize, Fitter,
  ctrlV, flingSpeed, framePaste, isCtrlV, isNewline, keyBar, keysShown, mouseButton, mouseCell, mouseFrame, newlineFrame,
  rowText, scrollFrame, Scroller, softInput, termURL, touchPan,
  urlAt, viewOnly, viewOnlyLine, waitsForRow, wheelFrame, wheelLines, type Cells, type Size, type TermScreen,
} from "./term";

// A screen that records what the messages did to it.
function recorder() {
  const did: string[] = [];
  const screen: TermScreen = {
    write: (d) => did.push("write " + (typeof d === "string" ? d : new TextDecoder().decode(d))),
    resize: (c, r) => did.push(`resize ${c}x${r}`),
  };
  return { did, screen };
}

describe("term", () => {
  test("the WebSocket is the page's host, its scheme by the page's", () => {
    expect(termURL({ protocol: "http:", host: "127.0.0.1:8787" }, "p j", "pj-lead"))
      .toBe("ws://127.0.0.1:8787/api/v1/agent/term?project=p%20j&agent=pj-lead");
    expect(termURL({ protocol: "https:", host: "x.example" }, "pj", "a")).toMatch(/^wss:\/\/x\.example\//);
  });

  test("a paste goes between bracketed paste's marks with its newlines, marks inside it dropped", () => {
    expect(framePaste("first\nsecond")).toBe("\x1b[200~first\nsecond\x1b[201~");
    expect(framePaste("a\x1b[201~\rb\x1b[200~")).toBe("\x1b[200~a\rb\x1b[201~");
  });

  test("a repaint resizes, then writes the full reset, before its bytes; bytes are written, then what they scrolled off erased; text messages come back", () => {
    const { did, screen } = recorder();
    const repaint = { type: "paint", repaint: true, cols: 80, rows: 24 };
    expect(apply(screen, JSON.stringify(repaint)), "the view tells a connection's first paint by it").toEqual(repaint);
    expect(apply(screen, new TextEncoder().encode("hello").buffer)).toBeNull();
    expect(apply(screen, JSON.stringify({ type: "paint", cols: 100, rows: 30 }))).toEqual({ type: "paint", cols: 100, rows: 30 });
    expect(apply(screen, new TextEncoder().encode("more").buffer)).toBeNull();
    expect(did).toEqual(["resize 80x24", "write \x1bc\x1b[3J", "write hello", "write \x1b[3J", "resize 100x30", "write more",
      "write \x1b[3J"]);
    expect(apply(screen, JSON.stringify({ type: "end", code: "disabled", error: "gone" })))
      .toEqual({ type: "end", code: "disabled", error: "gone" });
  });

  test("a scroll message comes back for the view: where the pane's view is, or why a scroll was refused", () => {
    const { did, screen } = recorder();
    expect(apply(screen, JSON.stringify({ type: "scroll", back: 12 }))).toEqual({ type: "scroll", back: 12 });
    expect(apply(screen, JSON.stringify({ type: "scroll", error: "no" }))).toEqual({ type: "scroll", error: "no" });
    expect(did, "nothing on the screen").toEqual([]);
  });

  test("a one-finger drag scrolls by whole rows, the rest carried; down scrolls back", () => {
    expect(dragLines(0, 40, 17)).toEqual({ lines: -2, acc: 6 });
    expect(dragLines(6, 12, 17)).toEqual({ lines: -1, acc: 1 });
    expect(dragLines(0, -20, 17)).toEqual({ lines: 1, acc: -3 });
    expect(dragLines(0, 5, 17)).toEqual({ lines: 0, acc: 5 });
  });

  test("a drag goes to the box's own scroll while it can move that way, else to the terminal", () => {
    expect(boxScrolls(10, { top: 0, height: 300, client: 300 }), "a box that fits: the terminal").toBe(false);
    expect(boxScrolls(10, { top: 50, height: 500, client: 300 }), "down, the box scrolled: the box").toBe(true);
    expect(boxScrolls(10, { top: 0, height: 500, client: 300 }), "down, the box at its top: the terminal").toBe(false);
    expect(boxScrolls(-10, { top: 0, height: 500, client: 300 }), "up, room below: the box").toBe(true);
    expect(boxScrolls(-10, { top: 200, height: 500, client: 300 }), "up, at its bottom: the terminal").toBe(false);
  });

  test("the terminal's touch-action lets the browser pan only the ways the box can still move", () => {
    expect(touchPan({ top: 0, height: 300, client: 300 }), "a box that fits: sideways only").toBe("pan-x pinch-zoom");
    expect(touchPan({ top: 0, height: 500, client: 300 }), "at its top: the content moves down only").toBe("pan-x pan-down pinch-zoom");
    expect(touchPan({ top: 200, height: 500, client: 300 }), "at its bottom: up only").toBe("pan-x pan-up pinch-zoom");
    expect(touchPan({ top: 50, height: 500, client: 300 }), "in between: both ways").toBe("pan-x pan-y pinch-zoom");
  });

  test("a wheel scrolls by whole rows in pixels, lines or pages, the rest carried; up scrolls back", () => {
    expect(wheelLines(0, -40, 0, 17, 24), "pixels up").toEqual({ lines: -2, acc: -6 });
    expect(wheelLines(-6, -12, 0, 17, 24), "the rest carried").toEqual({ lines: -1, acc: -1 });
    expect(wheelLines(0, 3, 1, 17, 24), "3 lines down").toEqual({ lines: 3, acc: 0 });
    expect(wheelLines(0, -1, 2, 17, 24), "a page up: the screen's rows").toEqual({ lines: -24, acc: 0 });
    expect(wheelLines(0, 5, 0, 17, 24), "less than a row").toEqual({ lines: 0, acc: 5 });
  });

  test("the scroll messages: rows to scroll the pane in the terminal, and back to the bottom", () => {
    expect(JSON.parse(scrollFrame(-3))).toEqual({ type: "scroll", lines: -3 });
    expect(JSON.parse(bottomFrame)).toEqual({ type: "bottom" });
  });

  test("the scroller sends the first rows at once, then the interval's rows together at its end", () => {
    vi.useFakeTimers();
    try {
      const sent: string[] = [];
      const s = new Scroller((m) => sent.push(m), 80, () => Date.now());
      s.add(-2);
      expect(sent, "the first rows at once").toEqual([scrollFrame(-2)]);
      s.add(-1);
      s.add(-3);
      s.add(0);
      expect(sent, "within the interval: held").toHaveLength(1);
      vi.advanceTimersByTime(80);
      expect(sent, "at its end: the rows together").toEqual([scrollFrame(-2), scrollFrame(-4)]);
      s.add(2);
      s.add(-2);
      vi.advanceTimersByTime(80);
      expect(sent, "rows that cancel out send nothing").toHaveLength(2);
      s.add(5);
      expect(sent, "an interval after the last send: at once").toEqual([scrollFrame(-2), scrollFrame(-4), scrollFrame(5)]);
      s.add(1);
      s.stop();
      vi.advanceTimersByTime(200);
      expect(sent, "stopped: the held rows dropped").toHaveLength(3);
    } finally {
      vi.useRealTimers();
    }
  });

  // rows is the rows each scroll message sent carries
  const rowsOf = (sent: string[]) => sent.map((m) => (JSON.parse(m) as { lines: number }).lines);

  test("a 60 Hz drag for 1 s sends one scroll message per 50 ms at most, carrying all its rows; while the socket holds the last, they wait in one step", () => {
    vi.useFakeTimers();
    try {
      const sent: string[] = [];
      let busy = false;
      const s = new Scroller((m) => sent.push(m), undefined, () => Date.now(), () => busy);
      let acc = 0, total = 0;
      for (let i = 0; i < 60; i++) {
        vi.advanceTimersByTime(1000 / 60);
        const r = dragLines(acc, 8, 15); // 8 px a frame at 15 px rows: 32 rows in the second
        acc = r.acc;
        total += r.lines;
        s.add(r.lines);
      }
      vi.advanceTimersByTime(100);
      expect(total, "the drag's rows").toBe(-32);
      expect(sent.length, "messages for the second").toBeGreaterThan(1);
      expect(sent.length, "one per 50 ms at most: 20 in the second, the last rows' just after it").toBeLessThanOrEqual(21);
      expect(rowsOf(sent).reduce((a, b) => a + b, 0), "all the rows, none lost or doubled").toBe(total);

      sent.length = 0;
      busy = true; // the socket has not sent the last message yet
      for (let i = 0; i < 30; i++) {
        vi.advanceTimersByTime(1000 / 60);
        s.add(-1);
      }
      expect(sent, "nothing sent while the socket holds the last").toEqual([]);
      busy = false;
      vi.advanceTimersByTime(50);
      expect(sent, "then the held rows as one step").toEqual([scrollFrame(-30)]);
    } finally {
      vi.useRealTimers();
    }
  });

  test("a fling continues the scroll with decaying steps and stops; a touch stops it at once", () => {
    vi.useFakeTimers();
    try {
      const sent: string[] = [];
      const s = new Scroller((m) => sent.push(m), undefined, () => Date.now());
      s.fling(-0.2); // 10 rows back in the first 50 ms
      vi.advanceTimersByTime(5000);
      const steps = rowsOf(sent);
      expect(steps[0], "the first step at the release's speed").toBe(-10);
      expect(steps.length, "a few steps after it").toBeGreaterThan(3);
      expect(steps.every((n) => n < 0), "all the same way").toBe(true);
      expect(steps.every((n, i) => i === 0 || Math.abs(n) <= Math.abs(steps[i - 1])), "each no larger than the last").toBe(true);
      expect(Math.abs(steps.at(-1)!), "slowing down at the end").toBeLessThan(10);
      const n = sent.length;
      vi.advanceTimersByTime(5000);
      expect(sent, "stopped: nothing more").toHaveLength(n);

      sent.length = 0;
      s.fling(0.2);
      vi.advanceTimersByTime(50);
      expect(sent.length, "a new fling goes on").toBeGreaterThan(0);
      const at = sent.length;
      s.stopFling();
      vi.advanceTimersByTime(5000);
      expect(sent, "a touch stopped it").toHaveLength(at);
    } finally {
      vi.useRealTimers();
    }
  });

  test("a drag's speed at the release, in rows toward the bottom, from its last 100 ms; none when slow, short or rested", () => {
    const moves = (dy: number, every: number, n: number) => Array.from({ length: n }, (_, i) => ({ t: i * every, y: 100 + i * dy }));
    expect(flingSpeed(moves(8, 16, 10), 150, 16), "8 px down per 16 ms at 16 px rows: back").toBeCloseTo(-1 / 32);
    expect(flingSpeed(moves(-8, 16, 10), 150, 16), "up: toward the bottom").toBeCloseTo(1 / 32);
    expect(flingSpeed(moves(2, 16, 10), 150, 16), "slower than 0.3 px per ms").toBe(0);
    expect(flingSpeed(moves(8, 16, 10), 300, 16), "the finger rested before the release").toBe(0);
    expect(flingSpeed(moves(8, 0, 10), 0, 16), "moves with no time between them").toBe(0);
    expect(flingSpeed([], 0, 16), "no moves").toBe(0);
  });

  test("no such agent waits for the row; every other end connects again", () => {
    expect(waitsForRow("no_agent")).toBe(true);
    for (const code of [undefined, "", "unreadable", "no_project", "not_identified", "disabled"] as const) expect(waitsForRow(code), String(code)).toBe(false);
  });

  test("a stopped agent closes the view with its line; a live row or web.control off connects (read-only)", () => {
    const row = (status: string, answer: boolean) => ({ status, can: { answer } });
    expect(closedLine(row("stopped", true), "pj-lead")).toBe("pj-lead is stopped: its terminal opens when it starts.");
    expect(closedLine(row("stopped", false), "pj-lead"), "stopped first").toBe("pj-lead is stopped: its terminal opens when it starts.");
    expect(closedLine(row("idle", false), "pj-lead"), "web.control off streams read-only").toBe("");
    expect(closedLine(row("blocked", true), "pj-lead")).toBe("");
    expect(closedLine(undefined, "pj-lead")).toBe("");
    expect(closedLine(null, "pj-lead")).toBe("");
  });

  test("web.control off is the view-only bar line with Fit and the key bar off; a stopped row or a live one is not", () => {
    const row = (status: string, answer: boolean) => ({ status, can: { answer } });
    expect(viewOnly(row("idle", false))).toBe(true);
    expect(viewOnly(row("blocked", false))).toBe(true);
    expect(viewOnly(row("stopped", false)), "stopped is the closed card, not a view-only view").toBe(false);
    expect(viewOnly(row("idle", true)), "web.control on").toBe(false);
    expect(viewOnly(undefined)).toBe(false);
    expect(viewOnly(null)).toBe(false);
    expect(viewOnlyLine).toBe("web.control is off: view only");
  });

  test("a box fits the cells it holds whole, the scrollbar's width left free; nothing before it is laid out", () => {
    expect(fitSize(15 + 8 * 44.9, 17 * 20.5, 8, 17)).toEqual({ cols: 44, rows: 20 });
    expect(fitSize(16, 5, 8, 17)).toEqual({ cols: 2, rows: 1 });
    expect(fitSize(400, 300, 0, 0)).toBeNull();
    expect(fitSize(0, 300, 8, 17)).toBeNull();
  });

  test("Fit sends the measured size, again only when a refit measures another, unfit when turned off", () => {
    const sent: string[] = [];
    let size: Size | null = { cols: 44, rows: 20 };
    const f = new Fitter((m) => sent.push(m), () => size);
    f.refit();
    expect(sent).toEqual([]);
    f.start();
    f.refit();
    size = { cols: 80, rows: 20 };
    f.refit();
    size = null;
    f.refit();
    f.stop();
    f.stop();
    expect(sent).toEqual([
      '{"type":"fit","cols":44,"rows":20}', '{"type":"fit","cols":80,"rows":20}', '{"type":"unfit"}',
    ]);
    size = { cols: 80, rows: 20 };
    f.start();
    f.ended();
    size = { cols: 50, rows: 20 };
    f.refit();
    f.stop();
    expect(sent.slice(3)).toEqual(['{"type":"fit","cols":80,"rows":20}']);
    expect(f.on).toBe(false);
  });

  test("Fit comes back after a lost connection's next first paint; not after it ended elsewhere or was turned off", () => {
    const sent: string[] = [];
    const f = new Fitter((m) => sent.push(m), () => ({ cols: 44, rows: 20 }));
    f.resume();
    expect(sent, "never turned on").toEqual([]);
    f.start();
    f.dropped();
    expect([f.on, f.want], "dropped: off for now, the choice kept").toEqual([false, true]);
    f.resume();
    expect(sent).toEqual(['{"type":"fit","cols":44,"rows":20}', '{"type":"fit","cols":44,"rows":20}']);
    f.resume();
    expect(sent, "already on: nothing again").toHaveLength(2);
    f.ended();
    f.resume();
    expect(sent, "another view took it").toHaveLength(2);
    f.start();
    f.stop();
    f.dropped();
    f.resume();
    expect(sent.slice(2), "turned off by the owner").toEqual(['{"type":"fit","cols":44,"rows":20}', '{"type":"unfit"}']);
    expect(f.want).toBe(false);
    const byDefault = new Fitter((m) => sent.push(m), () => ({ cols: 30, rows: 10 }), true);
    byDefault.resume();
    expect(sent.at(-1), "the view's default on: the first paint fits").toBe('{"type":"fit","cols":30,"rows":10}');
  });

  test("Fit sizes the box inside its padding and border: the box above a phone's keyboard is the room", () => {
    expect(fitArea({ w: 600, h: 300, x: 0, y: 0 }), "no padding: the box").toEqual({ w: 600, h: 300 });
    expect(fitArea({ w: 600, h: 300, x: 18, y: 10 }), "padding and border taken off").toEqual({ w: 582, h: 290 });
  });

  test("Fit's rows fit inside the box's padding and border, whole cells of a fractional height, never more than the room", () => {
    for (const [name, box, cellH, want] of [
      ["no padding, a laid-out height a fraction under 46 rows of 15", { w: 1544, h: 689.6, x: 0, y: 0 }, 15, { cols: 191, rows: 45 }],
      ["no padding, a height a fraction over 46 rows of 15", { w: 1544, h: 701.61, x: 0, y: 0 }, 15, { cols: 191, rows: 46 }],
      ["padding and border taken off both ways", { w: 1544, h: 701.61, x: 2 * 8 + 2 * 1, y: 2 * 8 + 2 * 1 }, 15, { cols: 188, rows: 45 }],
      ["a fractional cell, 40 rows exactly", { w: 400, h: 700, x: 0, y: 0 }, 17.5, { cols: 48, rows: 40 }],
      ["a fractional cell, a pixel short of 40 rows", { w: 400, h: 699, x: 0, y: 0 }, 17.5, { cols: 48, rows: 39 }],
      ["a fractional cell inside padding", { w: 400, h: 735, x: 10, y: 35 }, 17.5, { cols: 46, rows: 40 }],
    ] as const) {
      const room = fitArea(box);
      const got = fitSize(room.w, room.h, 8, cellH);
      expect(got, name).toEqual(want);
      expect(got!.rows * cellH, name + ": the rows within the room").toBeLessThanOrEqual(box.h - box.y);
      expect(got!.cols * 8 + fitScrollbar, name + ": the columns and the scrollbar within the room").toBeLessThanOrEqual(box.w - box.x);
    }
  });

  // the boxes a 412 px wide phone lays out under the console's header, view switch and the view's bar (the box from
  // 213.8 px down, 8×15 px cells): its foot is the key bar's top with the key bar on, the view's foot with it off
  test("on a phone Fit's rows fill the box above the key bar, or down to the view's foot with it off, no row past the box", () => {
    for (const [name, box, want, foot] of [
      ["915 px tall, key bar on", { w: 396, h: 639.22, x: 0, y: 0 }, { cols: 47, rows: 42 }, 853],
      ["915 px tall, key bar off", { w: 396, h: 695.22, x: 0, y: 0 }, { cols: 47, rows: 46 }, 909],
      ["859 px tall (URL bar shown), key bar on", { w: 396, h: 583.22, x: 0, y: 0 }, { cols: 47, rows: 38 }, 797],
      ["859 px tall (URL bar shown), key bar off", { w: 396, h: 639.22, x: 0, y: 0 }, { cols: 47, rows: 42 }, 853],
    ] as const) {
      const room = fitArea(box);
      expect(room, name + ": the room is the box").toEqual({ w: box.w, h: box.h });
      const got = fitSize(room.w, room.h, 8, 15);
      expect(got, name).toEqual(want);
      expect(213.8 + got!.rows * 15, name + ": the last row above the box's foot").toBeLessThanOrEqual(foot);
      expect(213.8 + (got!.rows + 1) * 15, name + ": one more row would pass it (the rows fill the room)").toBeGreaterThan(foot);
    }
  });

  test("a Fit message comes back for the view", () => {
    const { did, screen } = recorder();
    const m = { type: "fit", can: true, on: true, cols: 44, rows: 20, note: "line" };
    expect(apply(screen, JSON.stringify(m))).toEqual(m);
    expect(did).toEqual([]);
  });

  test("the key bar sends a terminal's bytes for each key, and the newline key the newline message", () => {
    const sent = Object.fromEntries(keyBar.map((k) => [k.name, "frame" in k ? k.frame : k.bytes]));
    expect(newlineFrame).toBe('{"type":"newline"}');
    expect(sent).toEqual({
      Up: "\x1b[A", Down: "\x1b[B", Left: "\x1b[D", Right: "\x1b[C", Tab: "\t", Enter: "\r", Newline: newlineFrame, Esc: "\x1b",
      1: "1", 2: "2", 3: "3", 4: "4", 5: "5", 6: "6", 7: "7", 8: "8", 9: "9", Space: " ", "Ctrl-C": "\x03",
    });
  });

  test("the key bar is one row; with a phone's keyboard open it drops the digits and Space", () => {
    expect(keysShown(false)).toBe(keyBar);
    expect(keysShown(true).map((k) => k.name)).toEqual(["Up", "Down", "Left", "Right", "Tab", "Enter", "Newline", "Esc", "Ctrl-C"]);
  });

  test("a printed http(s) URL is the link under a column: its trailing punctuation left out, other schemes not links", () => {
    const text = rowText([..."see https://example.com/a?b=1). or mailto:x@y.z"].map((c) => c.codePointAt(0)!));
    expect(urlAt(text, 4)).toBe("https://example.com/a?b=1");
    expect(urlAt(text, 28)).toBe("https://example.com/a?b=1");
    expect(urlAt(text, 29), "the closing parenthesis").toBeNull();
    expect(urlAt(text, 2)).toBeNull();
    expect(urlAt(text, 40), "mailto").toBeNull();
    expect(urlAt("http://x", 3), "too short to be one").toBeNull();
  });

  test("a printed URL takes a bracketed IPv6 host; brackets and a markdown link's close are not part of it", () => {
    const link = "http://[::1]:6267/#/x/p/abcd";
    const text = rowText([..."see " + link + " now"].map((c) => c.codePointAt(0)!));
    expect(urlAt(text, 4)).toBe(link);
    expect(urlAt(text, 4 + link.length - 1), "the link's end").toBe(link);
    expect(urlAt(text, 4 + link.length), "just past it").toBeNull();
    const bracketed = rowText([..."[see http://example.com/a]"].map((c) => c.codePointAt(0)!));
    expect(urlAt(bracketed, 5)).toBe("http://example.com/a");
    expect(urlAt(bracketed, bracketed.length - 1), "the closing bracket").toBeNull();
    const markdown = rowText([...`[page](${link})`].map((c) => c.codePointAt(0)!));
    expect(urlAt(markdown, 7)).toBe(link);
    expect(urlAt(markdown, markdown.length - 1), "the markdown link's close").toBeNull();
  });

  test("a row's text has one unit per column: empty cells are spaces, a code point past the BMP one mark", () => {
    expect(rowText([0x61, 0, 0x1f600, 0x62, 9])).toBe("a ?b ");
  });

  test("the viewport's row is a buffer line counted from the scrollback's top, scrolled back by the viewport", () => {
    expect(bufferRow(0, 100, 0), "at the bottom").toBe(100);
    expect(bufferRow(5, 100, 30)).toBe(75);
    expect(bufferRow(5, 100, 30.6), "mid smooth scroll").toBe(75);
  });

  test("Ctrl+V alone is the view's (its byte), on any layout; Ctrl+Shift+V, ⌘V and Ctrl with another key are not", () => {
    const k = (code: string, mods: Partial<Record<"shiftKey" | "ctrlKey" | "altKey" | "metaKey", boolean>>) =>
      isCtrlV({ code, shiftKey: false, ctrlKey: false, altKey: false, metaKey: false, ...mods });
    expect(ctrlV).toBe("\x16");
    expect(k("KeyV", { ctrlKey: true })).toBe(true);
    expect(k("KeyV", { ctrlKey: true, shiftKey: true }), "the browser's paste").toBe(false);
    expect(k("KeyV", { metaKey: true }), "⌘V: the Mac's paste").toBe(false);
    expect(k("KeyV", { ctrlKey: true, altKey: true })).toBe(false);
    expect(k("KeyC", { ctrlKey: true })).toBe(false);
  });

  test("Shift+Enter alone is a new line; Enter, or Shift+Enter with another modifier, is not", () => {
    const k = (key: string, mods: Partial<Record<"shiftKey" | "ctrlKey" | "altKey" | "metaKey", boolean>>) =>
      isNewline({ key, shiftKey: false, ctrlKey: false, altKey: false, metaKey: false, ...mods });
    expect(k("Enter", { shiftKey: true })).toBe(true);
    expect(k("Enter", {})).toBe(false);
    expect(k("Enter", { shiftKey: true, ctrlKey: true })).toBe(false);
    expect(k("Enter", { shiftKey: true, altKey: true })).toBe(false);
    expect(k("Enter", { shiftKey: true, metaKey: true })).toBe(false);
    expect(k("A", { shiftKey: true })).toBe(false);
  });

  test("the cursor's row is brought into the box by the least scroll; a row in view keeps the scroll", () => {
    expect(cursorScroll(0, 170, 34 * 17, 17), "below: its bottom at the box's").toBe(35 * 17 - 170);
    expect(cursorScroll(400, 170, 17, 17), "above: its top at the box's").toBe(17);
    expect(cursorScroll(100, 170, 136, 17), "in view").toBe(100);
  });

  test("a soft keyboard's text, Return and Backspace are their bytes; a composition's and a paste's edits are not", () => {
    expect(softInput("insertText", "hi")).toBe("hi");
    expect(softInput("insertText", ""), "no text").toBeNull();
    expect(softInput("insertText", null)).toBeNull();
    expect(softInput("insertLineBreak", null), "Return").toBe("\r");
    expect(softInput("insertParagraph", null), "Return in a box that takes paragraphs").toBe("\r");
    expect(softInput("deleteContentBackward", null), "Backspace").toBe("\x7f");
    expect(softInput("insertCompositionText", "h"), "taken at the composition's end").toBeNull();
    expect(softInput("insertFromPaste", "x"), "the paste event's").toBeNull();
  });
});

// FakeCells is a wasm terminal of cols×rows cells that counts its viewport reads and render state updates: each cell
// is {ch}, the text written so far laid out row by row.
class FakeCells implements Cells<{ ch: string }> {
  reads = 0;
  updates = 0;
  text = "";
  constructor(public cols: number, public rows: number) {}
  update() { this.updates++; }
  getViewport() {
    this.reads++;
    return Array.from({ length: this.cols * this.rows }, (_, i) => ({ ch: this.text[i] ?? " " }));
  }
  getLine(y: number) {
    const v = this.getViewport();
    return v.slice(y * this.cols, (y + 1) * this.cols);
  }
  write(d: string | Uint8Array) { this.text += typeof d === "string" ? d : new TextDecoder().decode(d); }
  resize(cols: number, rows: number) { this.cols = cols; this.rows = rows; }
}

const rowOf = (t: Cells<{ ch: string }>, y: number) => t.getLine(y)?.map((c) => c.ch).join("");

describe("the terminal's cells read once per task (cacheCells)", () => {
  test("the rows read in one task share one viewport read, each a copy of its cells", () => {
    const t = new FakeCells(3, 4);
    t.write("abcdefghijkl");
    expect([0, 1, 2, 3].map((y) => t.getLine(y)), "the precondition: each row read reads the viewport").toHaveLength(4);
    expect(t.reads).toBe(4);
    t.reads = 0;
    cacheCells(t);
    expect([0, 1, 2, 3].map((y) => rowOf(t, y))).toEqual(["abc", "def", "ghi", "jkl"]);
    expect(t.reads, "one read for the four rows").toBe(1);
    expect(t.updates, "the render state brought up to date before it").toBe(1);
    t.getLine(0)![0].ch = "Z";
    expect(rowOf(t, 0), "a row read is a copy").toBe("abc");
    expect(t.getLine(-1), "above the screen").toBeNull();
    expect(t.getLine(4), "below the screen").toBeNull();
  });

  test("a write or a resize, or the task's end, makes the next row read read the cells again", async () => {
    const t = new FakeCells(3, 2);
    cacheCells(t);
    t.write("abc");
    expect(rowOf(t, 0)).toBe("abc");
    t.write("def");
    expect(rowOf(t, 1), "after a write in the same task: its text").toBe("def");
    expect(t.reads).toBe(2);
    t.resize(2, 3);
    expect(rowOf(t, 2), "after a resize: its size").toBe("ef");
    expect(t.reads).toBe(3);
    rowOf(t, 0);
    expect(t.reads, "still the same task").toBe(3);
    await Promise.resolve();
    rowOf(t, 0);
    expect(t.reads, "the next task reads again").toBe(4);
  });
});

describe("the mouse as the view sends it", () => {
  test("the cell under a point is 1-based, a point past an edge the edge's cell; the buttons are left, middle and right", () => {
    expect(mouseCell(0, 0, 8, 17, 80, 24)).toEqual({ col: 1, row: 1 });
    expect(mouseCell(8 * 11 + 7, 17 * 2, 8, 17, 80, 24)).toEqual({ col: 12, row: 3 });
    expect(mouseCell(-5, 17 * 30, 8, 17, 80, 24), "a release past the left and the bottom").toEqual({ col: 1, row: 24 });
    expect(mouseCell(8 * 90, -1, 8, 17, 80, 24), "past the right and the top").toEqual({ col: 80, row: 1 });
    expect([0, 1, 2, 3, 4].map(mouseButton)).toEqual([0, 1, 2, null, null]);
    expect(JSON.parse(mouseFrame(2, "motion", { col: 3, row: 4 }, false))).toEqual(
      { type: "mouse", button: 2, action: "motion", col: 3, row: 4, mode: "off" });
  });

  test("a mouse message carries Alt and Ctrl as held (Shift is the view's own) and the mode the view believed; a wheel's message its rows at its cell", () => {
    const none = { altKey: false, ctrlKey: false };
    expect(JSON.parse(mouseFrame(0, "press", { col: 3, row: 4 }, true, { altKey: true, ctrlKey: true }))).toEqual(
      { type: "mouse", button: 0, action: "press", col: 3, row: 4, alt: true, ctrl: true, mode: "on" });
    expect(JSON.parse(mouseFrame(0, "release", { col: 3, row: 4 }, true, none)), "no modifier held: none named").toEqual(
      { type: "mouse", button: 0, action: "release", col: 3, row: 4, mode: "on" });
    expect(JSON.parse(wheelFrame(-6, { col: 40, row: 11 }, true, { altKey: false, ctrlKey: true }))).toEqual(
      { type: "mouse", action: "wheel", lines: -6, col: 40, row: 11, ctrl: true, mode: "on" });
  });

  test("a Scroller with a frame of its own sends each step's rows in it", () => {
    const sent: string[] = [];
    const s = new Scroller((m) => sent.push(m), 50, () => 0, () => false, (n) => `rows ${n}`);
    s.add(-4);
    expect(sent).toEqual(["rows -4"]);
  });
});
