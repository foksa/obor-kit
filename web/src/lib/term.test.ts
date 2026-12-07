import { describe, expect, test } from "vitest";
import { apply, framePaste, keyBar, termURL, type TermScreen } from "./term";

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

  test("the key bar sends a terminal's bytes for each key", () => {
    const bytes = Object.fromEntries(keyBar.map((k) => [k.name, k.bytes]));
    expect(bytes).toEqual({
      Up: "\x1b[A", Down: "\x1b[B", Left: "\x1b[D", Right: "\x1b[C", Tab: "\t", Enter: "\r", Esc: "\x1b",
      1: "1", 2: "2", 3: "3", 4: "4", 5: "5", 6: "6", 7: "7", 8: "8", 9: "9", Space: " ", "Ctrl-C": "\x03",
    });
  });
});
