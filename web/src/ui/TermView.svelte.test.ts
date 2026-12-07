import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { flush, stubBrowser } from "./testkit";

// The terminal view in jsdom: ghostty-web replaced by a recording terminal (jsdom runs no wasm canvas) and the
// WebSocket by a fake the test plays the server on.

const terms: FakeTerm[] = [];
class FakeTerm {
  did: string[] = [];
  data: ((d: string) => void) | null = null;
  constructor(public opts: { cols: number; rows: number }) { terms.push(this); }
  open() { this.did.push("open"); }
  write(d: string | Uint8Array) { this.did.push("write " + (typeof d === "string" ? d : new TextDecoder().decode(d))); }
  reset() { this.did.push("reset"); }
  resize(c: number, r: number) { this.did.push(`resize ${c}x${r}`); }
  focus() {}
  dispose() { this.did.push("dispose"); }
  onData(cb: (d: string) => void) { this.data = cb; }
}
vi.mock("ghostty-web", () => ({ init: async () => {}, Terminal: FakeTerm }));

const socks: FakeSocket[] = [];
class FakeSocket {
  static OPEN = 1;
  readyState = 0;
  binaryType = "";
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: ArrayBuffer | string }) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(public url: string) { socks.push(this); }
  send(d: string) { this.sent.push(d); }
  close() { this.readyState = 3; }
  open() { this.readyState = 1; this.onopen?.(); }
  serve(d: ArrayBuffer | string) { this.onmessage?.({ data: d }); }
}

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  terms.length = 0;
  socks.length = 0;
  vi.unstubAllGlobals();
});

async function mountView(touch: boolean) {
  stubBrowser((q) => touch && q.includes("coarse"));
  vi.stubGlobal("WebSocket", FakeSocket);
  const TermView = (await import("./TermView.svelte")).default;
  const target = document.createElement("div");
  document.body.append(target);
  const c = mount(TermView, { target, props: { project: "pj", agent: "pj-lead" } });
  cleanup = () => { unmount(c); target.remove(); };
  for (let i = 0; i < 20 && !socks.length; i++) await flush();
  return target;
}

describe("TermView", () => {
  test("mounts a terminal, opens the pane's WebSocket and writes what it receives", async () => {
    const target = await mountView(false);
    expect(terms).toHaveLength(1);
    expect(socks).toHaveLength(1);
    expect(socks[0].url).toBe(`ws://${location.host}/api/v1/agent/term?project=pj&agent=pj-lead`);
    expect(socks[0].binaryType).toBe("arraybuffer");
    socks[0].open();
    socks[0].serve(JSON.stringify({ type: "paint", repaint: true, cols: 120, rows: 40 }));
    socks[0].serve(new TextEncoder().encode("\x1b[Hhello").buffer);
    expect(terms[0].did).toEqual(["open", "reset", "resize 120x40", "write \x1b[Hhello"]);
    terms[0].data?.("ls\r");
    expect(socks[0].sent).toEqual(["ls\r"]);
    socks[0].serve(JSON.stringify({ type: "end", error: "the observer ended" }));
    flushSync();
    expect(target.querySelector('[role="status"]')?.textContent).toContain("the observer ended");
  });

  test("the key bar shows on a touch screen and sends each key's bytes; the toggle hides it", async () => {
    const target = await mountView(true);
    socks[0].open();
    const key = (name: string) => target.querySelector<HTMLButtonElement>(`[role="toolbar"] button[aria-label="${name}"]`);
    expect(key("Up")).not.toBeNull();
    for (const name of ["Up", "Enter", "Esc", "3", "Space", "Ctrl-C"]) key(name)!.click();
    expect(socks[0].sent).toEqual(["\x1b[A", "\r", "\x1b", "3", " ", "\x03"]);
    const toggle = [...target.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Keys")!;
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    toggle.click();
    flushSync();
    expect(target.querySelector('[role="toolbar"]')).toBeNull();
  });

  test("off a touch screen the key bar starts hidden; a lost connection connects again with a new socket", async () => {
    const target = await mountView(false);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      expect(target.querySelector('[role="toolbar"]')).toBeNull();
      socks[0].open();
      socks[0].onclose?.();
      expect(socks).toHaveLength(1);
      vi.advanceTimersByTime(1000);
      expect(socks).toHaveLength(2);
    } finally {
      vi.useRealTimers();
    }
  });
});
