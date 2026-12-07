import { describe, expect, test } from "vitest";
import { apply, cursorScroll, fitSize, Fitter, framePaste, isNewline, keyBar, newlineFrame, termURL, type Size, type TermScreen } from "./term";

// A screen that records what the messages did to it.
function recorder() {
  const did: string[] = [];
  const screen: TermScreen = {
    write: (d) => did.push("write " + (typeof d === "string" ? d : new TextDecoder().decode(d))),
    reset: () => did.push("reset"),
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

  test("a repaint resets and resizes before its bytes; an increment is written alone; end comes back", () => {
    const { did, screen } = recorder();
    expect(apply(screen, JSON.stringify({ type: "paint", repaint: true, cols: 80, rows: 24 }))).toBeNull();
    expect(apply(screen, new TextEncoder().encode("hello").buffer)).toBeNull();
    expect(apply(screen, JSON.stringify({ type: "paint", cols: 100, rows: 30 }))).toBeNull();
    expect(apply(screen, new TextEncoder().encode("more").buffer)).toBeNull();
    expect(did).toEqual(["reset", "resize 80x24", "write hello", "resize 100x30", "write more"]);
    expect(apply(screen, JSON.stringify({ type: "end", error: "gone" }))).toEqual({ type: "end", error: "gone" });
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
});
