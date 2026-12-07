import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { flush, stubBrowser } from "./testkit";

// The terminal view in jsdom: ghostty-web replaced by a recording terminal (jsdom runs no wasm canvas) whose cells are
// 8×17 px, the WebSocket by a fake the test plays the server on, and the resize observer by one the test fires; the
// box's size is set by hand (jsdom has no layout).

const terms: FakeTerm[] = [];
class FakeTerm {
  did: string[] = [];
  data: ((d: string) => void) | null = null;
  keys: ((e: KeyboardEvent) => boolean) | null = null;
  renderer = { getMetrics: () => ({ width: 8, height: 17 }) };
  buffer = { active: { cursorY: 0 } };
  constructor(public opts: { cols: number; rows: number }) { terms.push(this); }
  // open takes its keys on a textarea inside the element, as ghostty-web does
  open(el: HTMLElement) { this.did.push("open"); el.append(document.createElement("textarea")); }
  write(d: string | Uint8Array) { this.did.push("write " + (typeof d === "string" ? d : new TextDecoder().decode(d))); }
  reset() { this.did.push("reset"); }
  resize(c: number, r: number) { this.did.push(`resize ${c}x${r}`); }
  focus() {}
  dispose() { this.did.push("dispose"); }
  onData(cb: (d: string) => void) { this.data = cb; }
  attachCustomKeyEventHandler(h: (e: KeyboardEvent) => boolean) { this.keys = h; }
}
vi.mock("ghostty-web", () => ({ init: async () => {}, Terminal: FakeTerm }));

const socks: FakeSocket[] = [];
class FakeSocket {
  static OPEN = 1;
  readyState = 0;
  binaryType = "";
  sent: (string | Uint8Array)[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: ArrayBuffer | string }) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(public url: string) { socks.push(this); }
  send(d: string | Uint8Array) { this.sent.push(d); }
  close() { this.readyState = 3; }
  open() { this.readyState = 1; this.onopen?.(); }
  serve(d: ArrayBuffer | string) { this.onmessage?.({ data: d }); }
  // typed is the binary messages' bytes as text; texts the text messages (the Fit messages)
  typed() { return this.sent.filter((s) => typeof s !== "string").map((s) => new TextDecoder().decode(s)); }
  texts() { return this.sent.filter((s): s is string => typeof s === "string"); }
}

const observers: ResizeObserverCallback[] = [];
class FakeObserver {
  constructor(cb: ResizeObserverCallback) { observers.push(cb); }
  observe() {}
  unobserve() {}
  disconnect() {}
}

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  terms.length = 0;
  socks.length = 0;
  observers.length = 0;
  vi.unstubAllGlobals();
});

async function mountView(touch: boolean) {
  stubBrowser((q) => touch && q.includes("coarse"));
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.stubGlobal("ResizeObserver", FakeObserver);
  const TermView = (await import("./TermView.svelte")).default;
  const target = document.createElement("div");
  document.body.append(target);
  const c = mount(TermView, { target, props: { project: "pj", agent: "pj-lead" } });
  cleanup = () => { unmount(c); target.remove(); };
  for (let i = 0; i < 20 && !socks.length; i++) await flush();
  return target;
}

// fitView is a mounted view, its connection open, whose box is 44×20 cells of the fake terminal (the scrollbar's 15 px
// beside them); resize gives the box another size in cells and fires the resize observer, as a rotation does.
async function fitView() {
  const target = await mountView(false);
  const box = target.querySelector<HTMLElement>(".scroll")!;
  let w = 15 + 8 * 44, h = 17 * 20;
  Object.defineProperty(box, "clientWidth", { configurable: true, get: () => w });
  Object.defineProperty(box, "clientHeight", { configurable: true, get: () => h });
  const resize = (cols: number, rows: number) => {
    w = 15 + 8 * cols;
    h = 17 * rows;
    for (const cb of observers) cb([], {} as ResizeObserver);
  };
  const button = (name: string) => [...target.querySelectorAll("button")].find((b) => b.textContent?.trim() === name)!;
  const step = async () => {
    flushSync();
    await settle();
  };
  socks[0].open();
  return { target, sock: socks[0], resize, fit: () => button("Fit"), button, step };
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
    expect(socks[0].typed()).toEqual(["ls\r"]);
    expect(socks[0].texts(), "typed bytes go as binary messages").toEqual([]);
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
    expect(socks[0].typed()).toEqual(["\x1b[A", "\r", "\x1b", "3", " ", "\x03"]);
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

  test("Fit sends the size the box holds, refits when the box changes, and turns off when obor web ends it", async () => {
    const { target, sock, resize, fit, step } = await fitView();
    expect(fit().disabled, "before obor web says the terminal can").toBe(true);
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "herdr sizes this pane alone" }));
    await step();
    expect(fit().disabled).toBe(false);

    fit().click();
    await step();
    expect(sock.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}']);
    expect(fit().getAttribute("aria-pressed")).toBe("true");
    sock.serve(JSON.stringify({ type: "fit", can: true, on: true, cols: 44, rows: 20, note: "herdr sizes this pane alone" }));
    await step();
    expect(target.querySelector(".fit-note")?.textContent).toBe("herdr sizes this pane alone");

    resize(30, 40); // a rotation
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1]).toBe('{"type":"fit","cols":30,"rows":40}');

    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 50, rows: 22, error: "Fit is on in another view" }));
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    expect(target.querySelector('[role="status"]')?.textContent).toBe("Fit: Fit is on in another view");
    resize(20, 40);
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "a Fit that ended elsewhere refits nothing").toHaveLength(2);
  });

  test("a pane another screen fitted shows its size with Restore, which sends restore; the fitting view's toggle goes off with its line", async () => {
    const { target, sock, fit, button, step } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    expect(target.querySelector(".fit-held"), "no Fit holds the pane").toBeNull();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 44, rows: 30, note: "line" }));
    await step();
    expect(target.querySelector(".fit-held .muted")?.textContent).toBe("Fitted to another screen (44×30)");
    button("Restore").click();
    expect(sock.texts()).toEqual(['{"type":"restore"}']);
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    expect(target.querySelector(".fit-held"), "the pane has its own size back").toBeNull();

    fit().click();
    await step();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: true, cols: 44, rows: 20, note: "line" }));
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("true");
    expect(target.querySelector(".fit-held"), "this view's own Fit").toBeNull();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line", error: "Fit released from another screen" }));
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    expect(target.querySelector('[role="status"]')?.textContent).toBe("Fit: Fit released from another screen");
  });

  test("Fit off sends unfit", async () => {
    const { sock, fit, step } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    fit().click();
    await step();
    fit().click();
    await step();
    expect(sock.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}', '{"type":"unfit"}']);
    expect(fit().getAttribute("aria-pressed")).toBe("false");
  });

  test("a terminal that cannot size one pane alone keeps Fit disabled with its line; a lost connection ends a Fit", async () => {
    const { target, sock, fit, step } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: false, on: false, note: "This terminal cannot size one pane alone: Fit is off." }));
    await step();
    expect(fit().disabled).toBe(true);
    expect(target.querySelector(".fit-note")?.textContent).toBe("This terminal cannot size one pane alone: Fit is off.");

    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    fit().click();
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("true");
    sock.onclose?.();
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("false");
  });

  test("Shift+Enter sends the newline message, not Enter's byte; the key bar's newline key sends the same", async () => {
    const target = await mountView(true);
    socks[0].open();
    expect(terms[0].keys, "the view takes keys before ghostty's own handler").not.toBeNull();
    expect(terms[0].keys!(new KeyboardEvent("keydown", { key: "Enter", shiftKey: true })), "taken: ghostty sends nothing").toBe(true);
    expect(terms[0].keys!(new KeyboardEvent("keydown", { key: "Enter" })), "a bare Enter is ghostty's").toBe(false);
    expect(socks[0].texts()).toEqual(['{"type":"newline"}']);
    target.querySelector<HTMLButtonElement>('[role="toolbar"] button[aria-label="Newline"]')!.click();
    expect(socks[0].texts()).toEqual(['{"type":"newline"}', '{"type":"newline"}']);
    expect(socks[0].typed(), "no byte typed for either").toEqual([]);
  });

  test("a phone's keyboard shrinking the box keeps the cursor's row in view and refits once the box settles", async () => {
    const { target, sock, resize, fit, step } = await fitView();
    const box = target.querySelector<HTMLElement>(".scroll")!;
    let top = 0;
    Object.defineProperty(box, "scrollTop", { configurable: true, get: () => top, set: (v: number) => { top = v; } });
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    fit().click();
    await step();
    expect(sock.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}']);

    terms[0].buffer.active.cursorY = 19; // the prompt on the last row of the 20
    target.querySelector("textarea")!.focus();
    for (const rows of [17, 14, 11, 10]) resize(44, rows); // the keyboard's animation, frame by frame
    expect(top, "the cursor's row at the box's bottom").toBe(20 * 17 - 10 * 17);
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "one refit, at the settled size").toEqual(['{"type":"fit","cols":44,"rows":20}', '{"type":"fit","cols":44,"rows":10}']);
  });
});
