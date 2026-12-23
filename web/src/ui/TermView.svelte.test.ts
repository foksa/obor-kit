import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { scrollback, type Row } from "../lib/term";
import { flush, ownCSS, stubBrowser, withCSS } from "./testkit";
import viewSource from "./TermView.svelte?raw";

// The terminal view in jsdom: ghostty-web replaced by a recording terminal (jsdom runs no wasm canvas) whose cells are
// 8×17 px, the WebSocket by a fake the test plays the server on, and the resize observer by one the test fires; the
// box's size is set by hand (jsdom has no layout).

const terms: FakeTerm[] = [];
class FakeTerm {
  did: string[] = [];
  data: ((d: string) => void) | null = null;
  keys: ((e: KeyboardEvent) => boolean) | null = null;
  cols = 80;
  rows = 3;
  viewportY = 0;
  textarea?: HTMLTextAreaElement;
  // lines is the buffer, the scrollback's top first: 2 lines of scrollback over a 3-row screen
  lines = ["old", "older", "see https://example.com/x.", "", "$ "];
  renderer = { getMetrics: () => ({ width: 8, height: 17 }) };
  buffer = {
    active: {
      cursorX: 0,
      cursorY: 0,
      get length() { return terms[terms.length - 1].lines.length; },
      getLine: (y: number) => {
        const text = this.lines[y];
        if (text === undefined) return undefined;
        return { length: text.length, getCell: (x: number) => ({ getCode: () => text.codePointAt(x) ?? 0 }) };
      },
    },
  };
  constructor(public opts: { cols: number; rows: number; scrollback: number }) { terms.push(this); }
  // open takes its keys on a textarea inside the element (its textarea) and draws on a canvas, as ghostty-web does: the
  // wheel on the element (its capture) scrolls its viewport, a touch's end on the canvas focuses it, a left press on
  // the canvas starts its selection, every edit that reaches the element is cancelled, and it ends by focusing itself
  open(el: HTMLElement) {
    this.did.push("open");
    const canvas = document.createElement("canvas");
    canvas.addEventListener("touchend", () => this.did.push("focus by touch"));
    canvas.addEventListener("mousedown", (e) => {
      if (e.button === 0) this.did.push("select");
    });
    this.textarea = document.createElement("textarea");
    el.append(canvas, this.textarea);
    el.addEventListener("beforeinput", (e) => e.preventDefault());
    this.focus();
    el.addEventListener("wheel", (e) => this.scrollLines(Math.sign((e as WheelEvent).deltaY) * 3), { capture: true });
  }
  write(d: string | Uint8Array) {
    this.did.push("write " + (typeof d === "string" ? d : new TextDecoder().decode(d)));
  }
  scrollLines(n: number) { this.did.push(`scroll ${n}`); }
  resize(c: number, r: number) { this.did.push(`resize ${c}x${r}`); }
  focus() { this.did.push("focus"); }
  dispose() { this.did.push("dispose"); }
  onData(cb: (d: string) => void) { this.data = cb; }
  getViewportY() { return this.viewportY; }
  hasSelection() { return false; }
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
  // gone is the server closing the socket
  gone() { this.readyState = 3; this.onclose?.(); }
  // typed is the binary messages' bytes as text; texts the other text messages (Fit, scroll, mouse, newline, bottom,
  // restore); seen how many seen reports were sent
  typed() { return this.sent.filter((s) => typeof s !== "string").map((s) => new TextDecoder().decode(s)); }
  texts() { return this.sent.filter((s): s is string => typeof s === "string" && s !== '{"type":"seen"}'); }
  seen() { return this.sent.filter((s) => s === '{"type":"seen"}').length; }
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
  vi.useRealTimers();
  localStorage.clear();
});

type Props = { project: string; agent: string; row?: Row | null; full?: boolean };

async function mountView(touch: boolean, init: Partial<Props> = {}) {
  stubBrowser((q) => (touch && q.includes("coarse")) || q.includes("reduce")); // reduced motion: the drawer does not animate
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.stubGlobal("ResizeObserver", FakeObserver);
  const TermView = (await import("./TermView.svelte")).default;
  const target = document.createElement("div");
  document.body.append(target);
  const props: Props = $state({ project: "pj", agent: "pj-lead", full: false, ...init }); // full: the page's binding
  const c = mount(TermView, { target, props });
  cleanup = () => { unmount(c); target.remove(); };
  for (let i = 0; i < 20 && !terms.length; i++) await flush();
  await flush();
  return { target, props };
}

const step = async () => {
  flushSync();
  await settle();
};
const button = (target: Element, name: string) =>
  [...target.querySelectorAll("button")].find((b) => b.textContent?.trim() === name);
const key = (target: Element, name: string) => target.querySelector<HTMLButtonElement>(`[role="toolbar"] button[aria-label="${name}"]`);
const bar = (target: Element) => target.querySelector(".bar")?.textContent?.replace(/\s+/g, " ").trim();
const firstPaint = (s: FakeSocket) => s.serve(JSON.stringify({ type: "paint", repaint: true, cols: 80, rows: 24 }));

// fitView is a mounted view, its connection open, whose box is 44×20 cells of the fake terminal (the scrollbar's 15 px
// beside them) as laid out, less line px while Fit's line shows in the bar; resize gives the box another size in cells
// and fires the resize observer (a keyboard, a row above the box), rotate does that and fires the window's resize (a
// rotation).
async function fitView(touch = false, init: Partial<Props> = {}, line = 0) {
  const { target, props } = await mountView(touch, init);
  const box = target.querySelector<HTMLElement>(".scroll")!;
  const size = { w: 15 + 8 * 44, h: 17 * 20 };
  const high = () => size.h - (target.querySelector(".fit-note") ? line : 0);
  Object.defineProperty(box, "clientWidth", { configurable: true, get: () => size.w });
  Object.defineProperty(box, "clientHeight", { configurable: true, get: high });
  box.getBoundingClientRect = () => ({ width: size.w, height: high() }) as DOMRect;
  const resize = (cols: number, rows: number) => {
    Object.assign(size, { w: 15 + 8 * cols, h: 17 * rows });
    for (const cb of observers) cb([], {} as ResizeObserver);
  };
  const rotate = (cols: number, rows: number) => {
    resize(cols, rows);
    window.dispatchEvent(new Event("resize"));
  };
  socks[0].open();
  await step();
  return { target, props, box, sock: socks[0], resize, rotate, fit: () => button(target, "Fit")! };
}

// fitKey is where the view keeps the owner's Fit in this browser ("on" or "off"; none: off).
const fitKey = "obor.term.fit";

// fitOn is fitView (on a touch screen with touch) in a browser whose owner turned Fit on before, with obor web saying
// the terminal can and the first paint served: Fit on at 44×20.
async function fitOn(touch = false, init: Partial<Props> = {}) {
  localStorage.setItem(fitKey, "on");
  const v = await fitView(touch, init);
  v.sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
  firstPaint(v.sock);
  await step();
  expect(v.sock.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}']);
  expect(v.fit().getAttribute("aria-pressed")).toBe("true");
  return v;
}

// reopen closes the mounted view and opens a new one in the same browser (its storage kept): fitView again (line: its
// Fit line's px).
async function reopen(line = 0) {
  cleanup?.();
  cleanup = undefined;
  terms.length = 0;
  socks.length = 0;
  observers.length = 0;
  return fitView(false, {}, line);
}

describe("TermView", () => {
  test("mounts a terminal that keeps no scrollback, opens the pane's WebSocket and writes what it receives alone", async () => {
    const { target } = await mountView(false);
    expect(terms).toHaveLength(1);
    expect(terms[0].opts.scrollback).toBe(scrollback);
    expect(socks).toHaveLength(1);
    expect(socks[0].url).toBe(`ws://${location.host}/api/v1/agent/term?project=pj&agent=pj-lead`);
    expect(socks[0].binaryType).toBe("arraybuffer");
    socks[0].open();
    socks[0].serve(JSON.stringify({ type: "paint", repaint: true, cols: 120, rows: 40 }));
    socks[0].serve(new TextEncoder().encode("\x1b[Hhello").buffer);
    expect(terms[0].did, "the first paint's bytes alone: no history before them, what they scrolled off erased")
      .toEqual(["open", "focus", "resize 120x40", "write \x1bc\x1b[3J", "write \x1b[Hhello", "write \x1b[3J"]);
    terms[0].data?.("ls\r");
    expect(socks[0].typed()).toEqual(["ls\r"]);
    expect(socks[0].texts(), "typed bytes go as binary messages").toEqual([]);
  });

  test("the key bar shows on a touch screen as one row and sends each key's bytes; the toggle hides it", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    await step();
    expect(key(target, "Up")).not.toBeNull();
    for (const name of ["Up", "Enter", "Esc", "3", "Space", "Ctrl-C"]) key(target, name)!.click();
    expect(socks[0].typed()).toEqual(["\x1b[A", "\r", "\x1b", "3", " ", "\x03"]);
    const toggle = button(target, "Keys")!;
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    toggle.click();
    flushSync();
    expect(target.querySelector('[role="toolbar"]')).toBeNull();
  });

  test("with a phone's keyboard open the key bar drops the digits and Space", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    await step();
    target.querySelector("textarea")!.focus();
    await step();
    expect(key(target, "3"), "the keyboard has the digits").toBeNull();
    expect(key(target, "Space")).toBeNull();
    expect(key(target, "Up")).not.toBeNull();
    target.querySelector("textarea")!.blur();
    await step();
    expect(key(target, "3")).not.toBeNull();
  });

  test("a soft keyboard's edits in the input box are typed as their bytes, before the terminal's host cancels them; a composition's are not", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    await step();
    const box = target.querySelector("textarea")!;
    const edit = (inputType: string, data: string | null = null) =>
      box.dispatchEvent(new InputEvent("beforeinput", { inputType, data, bubbles: true, cancelable: true }));
    expect(socks[0].typed(), "nothing typed yet").toEqual([]);
    edit("insertText", "hi");
    edit("insertLineBreak");
    edit("deleteContentBackward");
    expect(socks[0].typed(), "the text, Return and Backspace").toEqual(["hi", "\r", "\x7f"]);
    edit("insertCompositionText", "h");
    expect(socks[0].typed(), "a composition's edit is the terminal's (at its end)").toEqual(["hi", "\r", "\x7f"]);
  });

  test("the input box sits on the cursor's cell, a cell's size, invisible, at 16 px, and taps go through it", async () => {
    await mountView(true);
    socks[0].open();
    const box = terms[0].textarea!;
    expect([box.style.fontSize, box.style.opacity, box.style.pointerEvents, box.style.clipPath]).toEqual(["16px", "0", "none", "none"]);
    expect([box.style.left, box.style.top], "at the first cell before any byte").toEqual(["0px", "0px"]);
    terms[0].buffer.active.cursorX = 3;
    terms[0].buffer.active.cursorY = 2;
    socks[0].serve(new TextEncoder().encode("abc").buffer);
    expect([box.style.position, box.style.left, box.style.top, box.style.width, box.style.height],
      "on the cursor's cell after the pane's bytes").toEqual(["absolute", "24px", "34px", "8px", "17px"]);
  });

  test("while not live a key typed says Not typed: reconnecting, and the key bar is disabled", async () => {
    const { target } = await mountView(true);
    expect(key(target, "Up")!.disabled, "connecting").toBe(true);
    socks[0].open();
    await step();
    expect(key(target, "Up")!.disabled).toBe(false);
    socks[0].gone();
    await step();
    expect(key(target, "Up")!.disabled, "reconnecting").toBe(true);
    terms[0].data?.("x");
    await step();
    expect(target.querySelector(".note")?.textContent).toBe("Not typed: reconnecting.");
    expect(socks[0].typed()).toEqual([]);
  });

  test("the bar's red line clears on the next key typed (the key bar's newline too), and after 5 s", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    await step();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const line = () => target.querySelector(".note")?.textContent;
    const refuse = () => {
      socks[0].serve(JSON.stringify({ type: "error", error: "Not typed: a walk runs" }));
      flushSync();
      expect(line(), "precondition: the refusal is on the line").toBe("Not typed: a walk runs.");
    };
    refuse();
    terms[0].data?.("x");
    flushSync();
    expect(line(), "the next key typed clears it").toBeUndefined();
    expect(socks[0].typed(), "and is typed").toEqual(["x"]);
    refuse();
    key(target, "Newline")!.click();
    flushSync();
    expect(line(), "the newline key clears it").toBeUndefined();
    refuse();
    vi.advanceTimersByTime(4900);
    flushSync();
    expect(line(), "under 5 s it stays").toBe("Not typed: a walk runs.");
    vi.advanceTimersByTime(100);
    flushSync();
    expect(line(), "after 5 s it clears").toBeUndefined();
  });

  test("off a touch screen the key bar starts hidden; a lost connection connects again with a new socket", async () => {
    const { target } = await mountView(false);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    expect(target.querySelector('[role="toolbar"]')).toBeNull();
    socks[0].open();
    socks[0].gone();
    expect(socks).toHaveLength(1);
    vi.advanceTimersByTime(1000);
    expect(socks).toHaveLength(2);
  });

  test("a refusal's end message says why in the bar: a stream's end connects again, no such agent waits for the row", async () => {
    const { target, props } = await mountView(false, { row: { status: "idle", can: { answer: true } } });
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    socks[0].open();
    socks[0].serve(JSON.stringify({ type: "end", error: "the observer ended" }));
    socks[0].gone();
    flushSync();
    expect(bar(target)).toContain("Reconnecting…: the observer ended");
    vi.advanceTimersByTime(1000);
    expect(socks, "the stream's end connects again").toHaveLength(2);

    socks[1].open();
    socks[1].serve(JSON.stringify({ type: "end", code: "no_agent", error: "no agent of that name" }));
    socks[1].gone();
    flushSync();
    expect(bar(target)).toContain("Not connected: no agent of that name");
    vi.advanceTimersByTime(60000);
    expect(socks, "no agent waits for the row").toHaveLength(2);
    props.row = { status: "working", can: { answer: true } };
    flushSync();
    expect(socks, "the row changed: connects again").toHaveLength(3);
  });

  test("a stopped agent opens no socket, its line in the box's place; a live row opens it", async () => {
    const { target, props } = await mountView(false, { row: { status: "stopped", can: { answer: true } } });
    expect(socks, "stopped: no socket").toHaveLength(0);
    expect(target.querySelector(".closed")?.textContent).toBe("pj-lead is stopped: its terminal opens when it starts.");
    expect(target.querySelector<HTMLElement>(".scroll")!.hidden).toBe(true);
    props.row = { status: "idle", can: { answer: true } };
    await step();
    expect(socks).toHaveLength(1);
    expect(target.querySelector(".closed")).toBeNull();
    socks[0].open();
    props.row = { status: "stopped", can: { answer: true } };
    await step();
    expect(socks[0].readyState, "the open socket closed").toBe(3);
    expect(target.querySelector(".closed")).not.toBeNull();
  });

  test("web.control off streams the pane read-only: the bar says view only, Fit and the key bar are off", async () => {
    const { target, props } = await mountView(true, { row: { status: "idle", can: { answer: false } } });
    expect(socks, "the view-only socket opens").toHaveLength(1);
    expect(target.querySelector<HTMLElement>(".scroll")!.hidden, "the box is the terminal's").toBe(false);
    expect(target.querySelector(".view-only")?.textContent).toBe("web.control is off: view only");
    expect(target.querySelector(".closed"), "no closed card for web.control off").toBeNull();
    expect(button(target, "Fit")!.disabled, "Fit resizes the real pane").toBe(true);
    expect(key(target, "Up")!.disabled, "the key bar types into the pane").toBe(true);
    socks[0].open();
    await step();
    expect(button(target, "Fit")!.disabled, "live, and still off").toBe(true);
    expect(key(target, "Up")!.disabled, "live, and still off").toBe(true);

    props.row = { status: "idle", can: { answer: true } };
    await step();
    expect(target.querySelector(".view-only"), "web.control on: no view-only line").toBeNull();
    expect(key(target, "Up")!.disabled).toBe(false);
  });

  test("back after 5 s hidden it connects again at once; after a shorter hide it keeps the socket", async () => {
    await mountView(false);
    socks[0].open();
    let hidden = false;
    Object.defineProperty(document, "hidden", { configurable: true, get: () => hidden });
    const now = vi.spyOn(Date, "now");
    try {
      now.mockReturnValue(1000);
      hidden = true;
      document.dispatchEvent(new Event("visibilitychange"));
      now.mockReturnValue(4000);
      hidden = false;
      document.dispatchEvent(new Event("visibilitychange"));
      expect(socks, "3 s hidden").toHaveLength(1);
      hidden = true;
      document.dispatchEvent(new Event("visibilitychange"));
      now.mockReturnValue(9500);
      hidden = false;
      document.dispatchEvent(new Event("visibilitychange"));
      expect(socks, "5.5 s hidden").toHaveLength(2);
      expect(socks[0].readyState).toBe(3);
    } finally {
      now.mockRestore();
      Reflect.deleteProperty(document, "hidden");
    }
  });

  test("seen goes out at once while visible and focused and every 10 s, and stops while blurred or hidden", async () => {
    await mountView(false);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    let visibility = "visible";
    let focused = true;
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility });
    Object.defineProperty(document, "hidden", { configurable: true, get: () => visibility !== "visible" });
    const hasFocus = vi.spyOn(document, "hasFocus").mockImplementation(() => focused);
    const seen = () => socks[0].seen();
    try {
      expect(seen(), "nothing before the socket opens").toBe(0);
      socks[0].open();
      expect(seen(), "open while visible and focused: seen at once").toBe(1);
      vi.advanceTimersByTime(9999);
      expect(seen(), "under 10 s: none yet").toBe(1);
      vi.advanceTimersByTime(1);
      expect(seen(), "every 10 s").toBe(2);
      focused = false;
      window.dispatchEvent(new Event("blur"));
      vi.advanceTimersByTime(30000);
      expect(seen(), "blurred: nothing").toBe(2);
      focused = true;
      window.dispatchEvent(new Event("focus"));
      expect(seen(), "focused again: seen at once").toBe(3);
      visibility = "hidden";
      document.dispatchEvent(new Event("visibilitychange"));
      vi.advanceTimersByTime(30000);
      expect(seen(), "hidden: nothing").toBe(3);
      visibility = "visible";
      document.dispatchEvent(new Event("visibilitychange"));
      expect(seen(), "visible again: seen at once").toBe(4);
    } finally {
      hasFocus.mockRestore();
      Reflect.deleteProperty(document, "visibilityState");
      Reflect.deleteProperty(document, "hidden");
    }
  });

  test("a tap on a printed URL opens the link sheet; a click opens a new tab; elsewhere a click focuses", async () => {
    // a pointer that is no touch screen's: the drawer's phone sheet animates by Web Animations, which jsdom lacks
    const { target } = await mountView(false);
    const canvas = target.querySelector("canvas")!;
    canvas.getBoundingClientRect = () => ({ left: 0, top: 0 }) as DOMRect;
    const screen = target.querySelector<HTMLElement>(".screen")!;
    // the screen's first row is buffer line 2 ("see https://example.com/x."): the URL from column 4
    const at = { clientX: 8 * 6 + 1, clientY: 2 } as Touch;
    screen.dispatchEvent(new TouchEvent("touchstart", { touches: [at], bubbles: true }));
    const end = new TouchEvent("touchend", { changedTouches: [at], bubbles: true, cancelable: true });
    screen.dispatchEvent(end);
    await flush();
    expect(end.defaultPrevented, "a link's tap does not focus").toBe(true);
    expect(document.querySelector(".link-sheet [data-url]")?.textContent).toBe("https://example.com/x");

    const open = vi.spyOn(window, "open").mockReturnValue(null);
    try {
      target.querySelector<HTMLElement>(".scroll")!.dispatchEvent(new MouseEvent("click", { clientX: 8 * 10, clientY: 2, bubbles: true }));
      expect(open).toHaveBeenCalledWith("https://example.com/x", "_blank", "noopener,noreferrer");
      expect(document.activeElement, "a link's click does not focus").not.toBe(terms[0].textarea);
      target.querySelector<HTMLElement>(".scroll")!.dispatchEvent(new MouseEvent("click", { clientX: 8, clientY: 2, bubbles: true }));
      expect(open, "no link there").toHaveBeenCalledTimes(1);
      expect(document.activeElement, "elsewhere a click focuses the input box").toBe(terms[0].textarea);
      terms[0].viewportY = 2; // scrolled back 2 lines: the first row is "old"
      target.querySelector<HTMLElement>(".scroll")!.dispatchEvent(new MouseEvent("click", { clientX: 8 * 10, clientY: 2, bubbles: true }));
      expect(open, "the row scrolled back is no link").toHaveBeenCalledTimes(1);
    } finally {
      open.mockRestore();
    }
  });

  test("a link to obor web opens at the browser's own address: a tap's sheet opens it in this tab, a click in a new one, the title names it", async () => {
    const { target } = await mountView(false);
    const own = `${location.origin}/#/t/pj/T-1`;
    expect(location.port, "the precondition: the browser is not at the printed port").not.toBe("6267");
    terms[0].lines[2] = "see http://127.0.0.1:6267/#/t/pj/T-1.";
    target.querySelector("canvas")!.getBoundingClientRect = () => ({ left: 0, top: 0 }) as DOMRect;
    const screen = target.querySelector<HTMLElement>(".screen")!;
    const at = { clientX: 8 * 6 + 1, clientY: 2 } as Touch;
    screen.dispatchEvent(new TouchEvent("touchstart", { touches: [at], bubbles: true }));
    screen.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at], bubbles: true, cancelable: true }));
    await flush();
    const sheet = document.querySelector(".link-sheet")!;
    expect(sheet.querySelector('[data-slot="drawer-title"]')?.textContent).toBe("Open in obor web?");
    expect(sheet.querySelector("[data-url]")?.textContent).toBe(own);
    const go = sheet.querySelector("a")!;
    expect([go.textContent, go.href, go.target], "Open, in this tab").toEqual(["Open", own, ""]);
    const writeText = vi.fn(async () => {});
    vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: { writeText } } }));
    button(sheet, "Copy link")!.click();
    expect(writeText).toHaveBeenCalledWith(own);
    expect(button(sheet, "Cancel")).toBeDefined();

    const open = vi.spyOn(window, "open").mockReturnValue(null);
    try {
      const box = target.querySelector<HTMLElement>(".scroll")!;
      box.dispatchEvent(new MouseEvent("click", { clientX: 8 * 10, clientY: 2, bubbles: true }));
      expect(open).toHaveBeenCalledExactlyOnceWith(own, "_blank", "noopener,noreferrer");
      box.dispatchEvent(new MouseEvent("mousemove", { clientX: 8 * 10, clientY: 2, bubbles: true }));
      expect(screen.title).toBe(own);
    } finally {
      open.mockRestore();
    }
  });

  test("a tap on a link opens the link sheet again after Cancel closed it", async () => {
    const { target } = await mountView(false);
    target.querySelector("canvas")!.getBoundingClientRect = () => ({ left: 0, top: 0 }) as DOMRect;
    const screen = target.querySelector<HTMLElement>(".screen")!;
    const at = { clientX: 8 * 6 + 1, clientY: 2 } as Touch;
    const tap = async () => {
      screen.dispatchEvent(new TouchEvent("touchstart", { touches: [at], bubbles: true }));
      screen.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at], bubbles: true, cancelable: true }));
      await flush();
    };
    const shown = () => document.querySelector(".link-sheet [data-url]")?.textContent;
    await tap();
    expect(shown()).toBe("https://example.com/x");
    button(document.querySelector(".link-sheet")!, "Cancel")!.click();
    await flush();
    expect(shown(), "Cancel closed it").toBeUndefined();
    await tap();
    expect(shown(), "the second tap").toBe("https://example.com/x");
  });

  // mouseView is a mounted view, its connection open, whose pane's program takes the mouse as obor web says (mode: the
  // mouse message's), and its canvas; mice is the mouse messages sent
  async function mouseView(mode: { on: boolean; motion?: boolean }, touch = false) {
    const { target } = await mountView(touch);
    socks[0].open();
    socks[0].serve(JSON.stringify({ type: "mouse", ...mode }));
    await step();
    const canvas = target.querySelector("canvas")!;
    canvas.getBoundingClientRect = () => ({ left: 0, top: 0 }) as DOMRect;
    const mice = () => socks[0].texts().filter((t) => t.includes('"mouse"')).map((t) => JSON.parse(t));
    return { target, canvas, mice };
  }
  const press = (el: Element, x: number, y: number, init: MouseEventInit = {}) => {
    el.dispatchEvent(new MouseEvent("mousedown", { clientX: x, clientY: y, bubbles: true, cancelable: true, ...init }));
    el.dispatchEvent(new MouseEvent("mouseup", { clientX: x, clientY: y, bubbles: true, cancelable: true, ...init }));
    el.dispatchEvent(new MouseEvent("click", { clientX: x, clientY: y, bubbles: true, cancelable: true, ...init }));
  };

  test("a click on a pane whose program takes the mouse sends its press and release at the cell: no selection, no link opened, the input box focused", async () => {
    const { canvas, mice } = await mouseView({ on: true });
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    try {
      // row 1 is "see https://example.com/x.": the URL from column 5 (1-based); x 8*10+1 is column 11
      press(canvas, 8 * 10 + 1, 2);
      expect(mice()).toEqual([
        { type: "mouse", button: 0, action: "press", col: 11, row: 1, mode: "on" },
        { type: "mouse", button: 0, action: "release", col: 11, row: 1, mode: "on" },
      ]);
      expect(open, "the click on the link was the program's").not.toHaveBeenCalled();
    } finally {
      open.mockRestore();
    }
    expect(terms[0].did, "no selection of the view's own").not.toContain("select");
    expect(document.activeElement, "the input box takes the focus").toBe(terms[0].textarea);
    press(canvas, 8 * 2 + 1, 17 * 2 + 3, { button: 2 });
    expect(mice().slice(2), "a right click at row 3, column 3").toEqual([
      { type: "mouse", button: 2, action: "press", col: 3, row: 3, mode: "on" },
      { type: "mouse", button: 2, action: "release", col: 3, row: 3, mode: "on" },
    ]);
  });

  test("a drag on a pane whose program takes motion sends its moves at each new cell; without motion only its press and release", async () => {
    const { canvas, mice } = await mouseView({ on: true, motion: true });
    const drag = () => {
      canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: 1, clientY: 2, bubbles: true, cancelable: true }));
      for (const x of [3, 9, 12, 8 * 5]) document.dispatchEvent(new MouseEvent("mousemove", { clientX: x, clientY: 2 }));
      document.dispatchEvent(new MouseEvent("mouseup", { clientX: 8 * 5, clientY: 2 }));
    };
    drag();
    expect(mice().map((m) => `${m.action} ${m.col}`)).toEqual(["press 1", "motion 2", "motion 6", "release 6"]);
    socks[0].serve(JSON.stringify({ type: "mouse", on: true, motion: false }));
    drag();
    expect(mice().slice(4).map((m) => `${m.action} ${m.col}`)).toEqual(["press 1", "release 6"]);
  });

  test("a tap on a pane whose program takes the mouse sends a press and release at the tapped cell, no link sheet; the terminal still takes the focus", async () => {
    const { target, mice } = await mouseView({ on: true });
    const screen = target.querySelector<HTMLElement>(".screen")!;
    const canvas = target.querySelector("canvas")!;
    const at = { clientX: 8 * 6 + 1, clientY: 2 } as Touch; // on the URL
    screen.dispatchEvent(new TouchEvent("touchstart", { touches: [at], bubbles: true }));
    const end = new TouchEvent("touchend", { changedTouches: [at], bubbles: true, cancelable: true });
    canvas.dispatchEvent(end);
    await flush();
    expect(mice()).toEqual([
      { type: "mouse", button: 0, action: "press", col: 7, row: 1, mode: "on" },
      { type: "mouse", button: 0, action: "release", col: 7, row: 1, mode: "on" },
    ]);
    expect(document.querySelector(".link-sheet [data-url]"), "no link sheet").toBeNull();
    expect(terms[0].did, "the terminal's own tap handler focuses it").toContain("focus by touch");
    // the touch's own mouse events after it are no second click
    press(canvas, 8 * 6 + 1, 2);
    expect(mice()).toHaveLength(2);
  });

  test("a press whose release never comes (the window loses the focus, a menu of the page's opens) ends with its release, so the next press goes", async () => {
    const { canvas, mice } = await mouseView({ on: true });
    const at = (button: number, action: string, col: number, mode = "on") => ({ type: "mouse", button, action, col, row: 1, mode });
    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: 1, clientY: 2, bubbles: true, cancelable: true }));
    expect(mice(), "precondition: the press went").toEqual([at(0, "press", 1)]);
    window.dispatchEvent(new Event("blur"));
    expect(mice(), "the window's blur ends it").toEqual([at(0, "press", 1), at(0, "release", 1)]);
    press(canvas, 9, 2);
    expect(mice().slice(2), "the next press goes").toEqual([at(0, "press", 2), at(0, "release", 2)]);
    // a program that takes no mouse: a right press opens the page's menu, which takes the release
    socks[0].serve(JSON.stringify({ type: "mouse", on: false }));
    canvas.dispatchEvent(new MouseEvent("mousedown", { button: 2, clientX: 1, clientY: 2, bubbles: true, cancelable: true }));
    const menu = new MouseEvent("contextmenu", { button: 2, clientX: 1, clientY: 2, bubbles: true, cancelable: true });
    canvas.dispatchEvent(menu);
    expect(menu.defaultPrevented, "precondition: the page's menu opens").toBe(false);
    expect(mice().slice(4), "the menu ends it").toEqual([at(2, "press", 1, "off"), at(2, "release", 1, "off")]);
    press(canvas, 9, 2);
    expect(mice().slice(6), "the next press goes").toEqual([at(0, "press", 2, "off"), at(0, "release", 2, "off")]);
  });

  test("a press, a drag's move and the release carry Alt and Ctrl as held", async () => {
    const { canvas, mice } = await mouseView({ on: true, motion: true });
    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: 1, clientY: 2, altKey: true, bubbles: true, cancelable: true }));
    document.dispatchEvent(new MouseEvent("mousemove", { clientX: 9, clientY: 2, ctrlKey: true }));
    document.dispatchEvent(new MouseEvent("mouseup", { clientX: 9, clientY: 2 }));
    expect(mice()).toEqual([
      { type: "mouse", button: 0, action: "press", col: 1, row: 1, alt: true, mode: "on" },
      { type: "mouse", button: 0, action: "motion", col: 2, row: 1, ctrl: true, mode: "on" },
      { type: "mouse", button: 0, action: "release", col: 2, row: 1, mode: "on" },
    ]);
  });

  test("a wheel over a pane whose program takes the mouse is its wheel at the pointer's cell, with Ctrl too; no scroll of the pane in the terminal", async () => {
    const { canvas, mice } = await mouseView({ on: true, motion: true });
    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: 1, clientY: 2, bubbles: true, cancelable: true }));
    const wheel = new WheelEvent("wheel", { deltaY: 40, clientX: 8 * 4 + 1, clientY: 17 + 2, ctrlKey: true, bubbles: true, cancelable: true });
    canvas.dispatchEvent(wheel);
    expect(wheel.defaultPrevented, "the wheel is the program's, not the page's").toBe(true);
    expect(mice().slice(1), "40 px down at 17 px rows: 2 rows, over column 5 of row 2, while the press is held").toEqual([
      { type: "mouse", action: "wheel", lines: 2, col: 5, row: 2, ctrl: true, mode: "on" },
    ]);
    expect(socks[0].texts().filter((t) => t.includes('"scroll"')), "no scroll message").toEqual([]);
    expect(terms[0].did.filter((d) => d.startsWith("scroll")), "ghostty's handler").toEqual([]);
  });

  test("Shift+click keeps the view's own selection and sends nothing", async () => {
    const { canvas, mice } = await mouseView({ on: true });
    press(canvas, 9, 2, { shiftKey: true });
    expect(terms[0].did, "the terminal's selection starts").toContain("select");
    expect(mice()).toEqual([]);
  });

  test("on a pane whose program takes no mouse reports a click keeps the view's selection and opens the link", async () => {
    const { canvas, mice } = await mouseView({ on: false });
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    try {
      press(canvas, 8 * 10 + 1, 2);
      expect(open).toHaveBeenCalledWith("https://example.com/x", "_blank", "noopener,noreferrer");
    } finally {
      open.mockRestore();
    }
    expect(terms[0].did, "the terminal's selection starts").toContain("select");
    // obor web hands the press on only where the program asked for it: here it drops it
    expect(mice().map((m) => m.action)).toEqual(["press", "release"]);
  });

  test("a press under the mode off starts the view's selection and goes as mode off; after obor web's mode on the next press is the program's; a mode arriving on its own sets it", async () => {
    const { canvas, mice } = await mouseView({ on: false });
    const at = (action: string, mode: string) => ({ type: "mouse", button: 0, action, col: 2, row: 1, mode });
    const selects = () => terms[0].did.filter((d) => d === "select").length;
    press(canvas, 9, 2);
    expect(selects(), "the view's selection starts").toBe(1);
    expect(mice(), "the press and its release as mode off").toEqual([at("press", "off"), at("release", "off")]);
    // obor web answers with the mode on: the next press is the program's, no selection of the view's own
    socks[0].serve(JSON.stringify({ type: "mouse", on: true, motion: false }));
    await step();
    press(canvas, 9, 2);
    expect(mice().slice(2)).toEqual([at("press", "on"), at("release", "on")]);
    expect(selects(), "no selection of the view's own").toBe(1);
    // the mode off arriving on its own (no click asked for it): the next press is the view's selection again
    socks[0].serve(JSON.stringify({ type: "mouse", on: false, motion: false }));
    await step();
    press(canvas, 9, 2);
    expect(mice().slice(4)).toEqual([at("press", "off"), at("release", "off")]);
    expect(selects(), "the view's selection again").toBe(2);
  });

  test("a tap under the mode off goes as mode off; after obor web's mode on the next tap goes as mode on", async () => {
    const { target, mice } = await mouseView({ on: false }, true);
    const screen = target.querySelector<HTMLElement>(".screen")!;
    const canvas = target.querySelector("canvas")!;
    const at = { clientX: 9, clientY: 2 } as Touch; // no link under it
    const tap = async () => {
      screen.dispatchEvent(new TouchEvent("touchstart", { touches: [at], bubbles: true }));
      canvas.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at], bubbles: true, cancelable: true }));
      await flush();
    };
    await tap();
    expect(mice().map((m) => `${m.action} ${m.mode}`)).toEqual(["press off", "release off"]);
    socks[0].serve(JSON.stringify({ type: "mouse", on: true, motion: false }));
    await step();
    await tap();
    expect(mice().slice(2).map((m) => `${m.action} ${m.mode}`)).toEqual(["press on", "release on"]);
  });

  test("while the terminal says the pane is scrolled back, ↓ Live shows and sends bottom; back at the bottom it hides", async () => {
    const { target } = await mountView(false);
    socks[0].open();
    socks[0].serve(JSON.stringify({ type: "scroll", back: 0 }));
    await step();
    expect(button(target, "↓ Live"), "at the bottom").toBeUndefined();
    socks[0].serve(JSON.stringify({ type: "scroll", back: 12 }));
    await step();
    button(target, "↓ Live")!.click();
    await step();
    expect(socks[0].texts()).toEqual(['{"type":"bottom"}']);
    expect(button(target, "↓ Live"), "until the terminal says the pane is back").toBeDefined();
    firstPaint(socks[0]);
    await step();
    expect(button(target, "↓ Live"), "a repaint says nothing of where the pane's view is").toBeDefined();
    socks[0].serve(JSON.stringify({ type: "scroll", back: 0 }));
    await step();
    expect(button(target, "↓ Live")).toBeUndefined();
    socks[0].serve(JSON.stringify({ type: "scroll", error: "scrolling is not available on this terminal" }));
    await step();
    expect(target.querySelector('[role="status"]')?.textContent).toBe("Scroll: scrolling is not available on this terminal");
  });

  test("Fit sends the room's size, refits on a rotation, and turns off when obor web ends it", async () => {
    const { target, sock, rotate, fit } = await fitView();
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

    rotate(30, 40);
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1]).toBe('{"type":"fit","cols":30,"rows":40}');

    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 50, rows: 22, error: "Fit is on in another view" }));
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    expect(target.querySelector('[role="status"]')?.textContent).toBe("Fit: Fit is on in another view");
    rotate(20, 40);
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "a Fit that ended elsewhere refits nothing").toHaveLength(2);
  });

  test("a phone's keyboard keeps the cursor's row in view as keys are typed, and refits once to the box above it: at the window's resize (Android) or the visual viewport's (iOS)", async () => {
    const vv = Object.assign(new EventTarget(), { height: window.innerHeight, offsetTop: 0 });
    vi.stubGlobal("visualViewport", vv);
    const { target, sock, resize, box } = await fitOn(true);
    let top = 0;
    Object.defineProperty(box, "scrollTop", { configurable: true, get: () => top, set: (v: number) => { top = v; } });
    terms[0].buffer.active.cursorY = 19; // the prompt on the last row of the 20
    target.querySelector("textarea")!.focus();
    await step();
    vv.height = window.innerHeight - 340; // the screen above the keyboard
    for (const rows of [17, 14, 11, 10]) resize(44, rows); // the keyboard's animation: the box shrinks above it
    expect(top, "the cursor's row at the box's bottom").toBe(20 * 17 - 10 * 17);
    top = 0; // the box moved off the cursor's row
    terms[0].data!("x");
    expect(sock.typed(), "the key typed").toEqual(["x"]);
    expect(top, "a key typed brings the cursor's row back into the box").toBe(20 * 17 - 10 * 17);

    window.dispatchEvent(new Event("resize")); // Android: the keyboard resized the page
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1], "one refit to the box above the keyboard").toBe('{"type":"fit","cols":44,"rows":10}');
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "once").toHaveLength(2);

    vv.height = window.innerHeight;
    resize(44, 20);
    vv.dispatchEvent(new Event("resize")); // iOS: the keyboard closed, the visual viewport alone says so
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(3), { timeout: 2000 });
    expect(sock.texts()[2], "one refit to the whole box again").toBe('{"type":"fit","cols":44,"rows":20}');
  });

  // keyboardOpen is fitOn on a touch screen with the terminal's input focused (a phone's keyboard open), the box still
  // 44×20 with Fit at that size, and nothing sent since
  async function keyboardOpen() {
    const vv = Object.assign(new EventTarget(), { height: window.innerHeight, offsetTop: 0 });
    vi.stubGlobal("visualViewport", vv);
    const v = await fitOn(true);
    v.target.querySelector("textarea")!.focus();
    await step();
    expect(document.activeElement, "the terminal's input has focus").toBe(v.target.querySelector("textarea"));
    expect(key(v.target, "3"), "the view reads the keyboard as open (the key bar drops the digits)").toBeNull();
    await new Promise((r) => setTimeout(r, 300));
    expect(v.sock.texts(), "nothing sent since the Fit at 44×20").toEqual(['{"type":"fit","cols":44,"rows":20}']);
    return { ...v, vv };
  }

  test("with a phone's keyboard open a row added beside the box (no viewport resize) refits once to the rows left", async () => {
    const { sock, resize } = await keyboardOpen();
    resize(44, 18); // the slot's Resume appears under the box: the box loses its rows, no window or viewport event
    resize(44, 18);
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1], "one Fit at the new rows").toBe('{"type":"fit","cols":44,"rows":18}');
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "once").toHaveLength(2);
  });

  test("with a phone's keyboard open its animation and the viewport's resize send one Fit, and a viewport resize that leaves the box's size sends none", async () => {
    const { sock, resize, vv } = await keyboardOpen();
    vv.height = window.innerHeight - 340; // the keyboard opening: the viewport and the box together, frame by frame
    for (const rows of [17, 14, 11, 10]) {
      resize(44, rows);
      vv.dispatchEvent(new Event("resize"));
    }
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1], "one Fit, to the box above the keyboard, no frame's own").toBe('{"type":"fit","cols":44,"rows":10}');
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "once").toHaveLength(2);

    resize(44, 10); // the keyboard's suggestion row settling: the viewport and the box fire, the box's size as it was
    vv.dispatchEvent(new Event("resize"));
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "no new Fit: the size already sent").toHaveLength(2);
  });

  test("with a phone's keyboard open a row going from beside the box refits once to the rows back", async () => {
    const { sock, resize } = await keyboardOpen();
    resize(44, 18); // a row appears
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1]).toBe('{"type":"fit","cols":44,"rows":18}');
    resize(44, 20); // it goes: the box has its rows back, no window or viewport event
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(3), { timeout: 2000 });
    expect(sock.texts()[2], "one Fit back at the rows the row gave back").toBe('{"type":"fit","cols":44,"rows":20}');
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "once").toHaveLength(3);
  });

  test("Fit the owner left on comes back after a lost connection's first paint, not when another view holds the pane", async () => {
    const { sock, fit } = await fitOn();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    sock.gone();
    flushSync();
    expect(fit().getAttribute("aria-pressed"), "the connection's Fit ended with it").toBe("false");
    vi.advanceTimersByTime(1000);
    const again = socks[1];
    again.open();
    again.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    expect(again.texts(), "not before the first paint").toEqual([]);
    firstPaint(again);
    flushSync();
    expect(again.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}']);
    expect(fit().getAttribute("aria-pressed")).toBe("true");

    again.gone();
    vi.advanceTimersByTime(1000);
    const third = socks[2];
    third.open();
    third.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 50, rows: 22, note: "line" }));
    firstPaint(third);
    flushSync();
    expect(third.texts(), "another view took the Fit meanwhile").toEqual([]);
    expect(fit().getAttribute("aria-pressed")).toBe("false");
  });

  test("a fresh browser opens with Fit off and sends no fit, not at the first paint nor on a rotation", async () => {
    expect(localStorage.getItem(fitKey), "a browser that never turned Fit on").toBeNull();
    const { sock, fit, rotate } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    firstPaint(sock);
    await step();
    expect(fit().disabled, "the terminal can: Fit is the owner's to turn on").toBe(false);
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    rotate(30, 40);
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "no fit sent").toEqual([]);
  });

  test("Fit measures the box under its line in the bar: turned on, and back at a first paint, it sends the rows that fit under it; a row above the box changing its height later refits once", async () => {
    const { sock, fit, resize } = await fitView(false, {}, 21);
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "herdr sizes this pane alone" }));
    firstPaint(sock);
    await step();
    expect(sock.texts(), "off before the owner's toggle").toEqual([]);
    fit().click();
    await step();
    expect(sock.texts(), "20 rows of 17 px less the line's 21 px: 18 rows").toEqual(['{"type":"fit","cols":44,"rows":18}']);
    for (const rows of [19, 17, 16]) resize(44, rows); // a row above the box grows, frame by frame (no window resize)
    await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
    expect(sock.texts()[1], "16 rows of 17 px less the line: 14 rows").toBe('{"type":"fit","cols":44,"rows":14}');
    await new Promise((r) => setTimeout(r, 300));
    expect(sock.texts(), "once, settled").toHaveLength(2);
    const again = await reopen(21);
    again.sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "herdr sizes this pane alone" }));
    firstPaint(again.sock);
    await step();
    expect(again.sock.texts(), "the next view's first paint: 18 rows too").toEqual(['{"type":"fit","cols":44,"rows":18}']);
    expect(again.fit().getAttribute("aria-pressed")).toBe("true");
  });

  test("Fit turned on is kept in this browser: the next view fits the pane at its first paint", async () => {
    const { sock, fit } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    firstPaint(sock);
    await step();
    expect(sock.texts(), "off before the owner's toggle").toEqual([]);
    fit().click();
    await step();
    expect(sock.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}']);
    const again = await reopen();
    again.sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    expect(again.sock.texts(), "not before the first paint").toEqual([]);
    firstPaint(again.sock);
    await step();
    expect(again.sock.texts(), "the owner's on is restored").toEqual(['{"type":"fit","cols":44,"rows":20}']);
    expect(again.fit().getAttribute("aria-pressed")).toBe("true");
  });

  test("a Fit released elsewhere (obor fit off, Restore) turns this browser's choice off: the next view sends no fit", async () => {
    const { sock, fit } = await fitOn();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: true, cols: 44, rows: 20, note: "line" }));
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line", error: "released by obor fit off" }));
    await step();
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    expect(localStorage.getItem(fitKey)).toBe("off");
    const again = await reopen();
    again.sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    firstPaint(again.sock);
    await step();
    expect(again.sock.texts(), "no fit at the next first paint").toEqual([]);
    expect(again.fit().getAttribute("aria-pressed")).toBe("false");
  });

  test("Fit turned off is kept in this browser: the next view sends no fit", async () => {
    const { sock, fit } = await fitOn();
    fit().click();
    await step();
    expect(sock.texts().at(-1)).toBe('{"type":"unfit"}');
    const again = await reopen();
    again.sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    firstPaint(again.sock);
    await step();
    expect(again.sock.texts(), "the owner's off is kept").toEqual([]);
    expect(again.fit().getAttribute("aria-pressed")).toBe("false");
  });

  test("a wheel on the terminal scrolls the pane in the terminal: its rows sent, up back; ghostty's own handler sees none", async () => {
    const { target } = await mountView(false);
    socks[0].open();
    const wheel = new WheelEvent("wheel", { deltaY: -40, bubbles: true, cancelable: true });
    target.querySelector("canvas")!.dispatchEvent(wheel);
    expect(wheel.defaultPrevented, "the wheel is the terminal's, not the page's").toBe(true);
    expect(socks[0].texts(), "40 px up at 17 px rows: 2 rows back").toEqual(['{"type":"scroll","lines":-2}']);
    expect(terms[0].did.filter((d) => d.startsWith("scroll")), "ghostty's handler").toEqual([]);
    const sideways = new WheelEvent("wheel", { deltaX: 50, deltaY: 5, bubbles: true, cancelable: true });
    target.querySelector("canvas")!.dispatchEvent(sideways);
    expect(sideways.defaultPrevented, "sideways: the box's own scroll").toBe(false);
    expect(terms[0].did.filter((d) => d.startsWith("scroll")), "ghostty's handler, sideways too").toEqual([]);
  });

  test("a wheel goes to the box's own scroll while the box can move that way, then to the terminal", async () => {
    const { target } = await mountView(false);
    socks[0].open();
    const box = target.querySelector<HTMLElement>(".scroll")!;
    let top = 100;
    Object.defineProperty(box, "scrollTop", { configurable: true, get: () => top });
    Object.defineProperty(box, "scrollHeight", { configurable: true, get: () => 600 });
    Object.defineProperty(box, "clientHeight", { configurable: true, get: () => 300 });
    const up = () => {
      const e = new WheelEvent("wheel", { deltaY: -51, bubbles: true, cancelable: true });
      target.querySelector("canvas")!.dispatchEvent(e);
      return e.defaultPrevented;
    };
    expect(up(), "the box scrolled down: it scrolls up first").toBe(false);
    expect(socks[0].texts()).toEqual([]);
    top = 0;
    expect(up(), "the box at its top: the terminal").toBe(true);
    expect(socks[0].texts()).toEqual(['{"type":"scroll","lines":-3}']);
  });

  test("a one-finger drag scrolls the pane in the terminal by rows and does not focus it", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    const canvas = target.querySelector("canvas")!;
    const at = (y: number) => ({ clientX: 100, clientY: y }) as Touch;
    canvas.dispatchEvent(new TouchEvent("touchstart", { touches: [at(100)], bubbles: true }));
    const move = new TouchEvent("touchmove", { touches: [at(140)], bubbles: true, cancelable: true });
    canvas.dispatchEvent(move);
    expect(move.defaultPrevented, "the drag is the terminal's, not the page's").toBe(true);
    canvas.dispatchEvent(new TouchEvent("touchmove", { touches: [at(152)], bubbles: true, cancelable: true }));
    canvas.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at(152)], bubbles: true, cancelable: true }));
    vi.advanceTimersByTime(100);
    expect(socks[0].texts(), "52 px down at 17 px rows: 2 back at once, then 1 more at the interval's end")
      .toEqual(['{"type":"scroll","lines":-2}', '{"type":"scroll","lines":-1}']);
    expect(terms[0].did, "a drag never focuses").not.toContain("focus by touch");
    canvas.dispatchEvent(new TouchEvent("touchstart", { touches: [at(100)], bubbles: true }));
    canvas.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at(100)], bubbles: true, cancelable: true }));
    expect(terms[0].did, "a tap is the terminal's own").toContain("focus by touch");
  });

  test("on a touch screen the box has no overscroll effect and the browser pans no way the box cannot move: a first swipe, a reversal and a reversed swipe scroll", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    const done = withCSS(ownCSS(viewSource));
    try {
      const box = target.querySelector<HTMLElement>(".scroll")!;
      const host = target.querySelector<HTMLElement>(".screen")!;
      const canvas = target.querySelector("canvas")!;
      const at = (y: number) => ({ clientX: 100, clientY: y }) as Touch;
      const start = (y: number) => canvas.dispatchEvent(new TouchEvent("touchstart", { touches: [at(y)], bubbles: true }));
      const end = (y: number) => canvas.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at(y)], bubbles: true, cancelable: true }));
      const move = (y: number) => {
        const e = new TouchEvent("touchmove", { touches: [at(y)], bubbles: true, cancelable: true });
        canvas.dispatchEvent(e);
        return e.defaultPrevented;
      };
      // the rows each move sent at once, the gathered rest flushed (the interval's end)
      const sentNow = () => {
        const n = linesOf(socks[0].texts()).reduce((a, b) => a + b, 0);
        socks[0].sent.length = 0;
        return n;
      };
      expect(getComputedStyle(box).overflow, "precondition: the view's own style applies").toBe("auto");
      expect(getComputedStyle(box).getPropertyValue("overscroll-behavior"), "no stretch or glow at the box's edge").toBe("none");
      expect(host.style.getPropertyValue("touch-action"), "a box that fits: the browser pans sideways only").toBe("pan-x pinch-zoom");

      // the first swipe down: its first move is the view's and scrolls the pane back
      start(100);
      expect(socks[0].texts(), "precondition: nothing scrolled yet").toEqual([]);
      expect(move(140), "the first move is the view's, not the browser's").toBe(true);
      expect(socks[0].texts(), "40 px at 17 px rows: 2 back at the first move").toEqual(['{"type":"scroll","lines":-2}']);
      sentNow();
      // reversed mid-swipe: still the view's, the pane scrolls forward
      vi.advanceTimersByTime(100);
      expect(move(90), "the reversal's first move is the view's").toBe(true);
      expect(move(72), "and the next").toBe(true);
      vi.advanceTimersByTime(100);
      expect(sentNow(), "68 px up from 140 (6 px carried from the swipe down): 3 rows forward").toBe(3);
      end(72);
      vi.advanceTimersByTime(1000); // any fling done
      sentNow();
      // a new swipe up, after the last ended: its first move is the view's too
      start(200);
      expect(move(160), "the reversed swipe's first move is the view's").toBe(true);
      vi.advanceTimersByTime(100);
      expect(sentNow(), "40 px up: 2 rows forward").toBe(2);
      end(160);

      // the box taller than it shows, at its top: the browser may move it down (a drag up), not back; a swipe down
      // there (the box's edge) is the view's from its first move
      Object.defineProperty(box, "scrollHeight", { configurable: true, get: () => 600 });
      Object.defineProperty(box, "clientHeight", { configurable: true, get: () => 300 });
      box.dispatchEvent(new Event("scroll"));
      flushSync();
      expect(host.style.getPropertyValue("touch-action"), "at its top: the box's own way only").toBe("pan-x pan-down pinch-zoom");
      vi.advanceTimersByTime(1000);
      sentNow();
      start(100);
      expect(move(140), "a swipe down at the box's top: its first move is the view's").toBe(true);
      vi.advanceTimersByTime(100);
      expect(sentNow(), "2 rows back").toBe(-2);
      end(140);
    } finally {
      done();
    }
  });

  // linesOf is the rows of each scroll message the socket sent
  const linesOf = (texts: string[]) => texts.map((m) => (JSON.parse(m) as { lines: number }).lines);

  test("a burst of wheel events sends all its rows, one message per 50 ms at most", async () => {
    const { target } = await mountView(false);
    socks[0].open();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    const canvas = target.querySelector("canvas")!;
    for (let i = 0; i < 24; i++) {
      canvas.dispatchEvent(new WheelEvent("wheel", { deltaY: -17, bubbles: true, cancelable: true })); // a row up each
      vi.advanceTimersByTime(8);
    }
    vi.advanceTimersByTime(200);
    const sent = linesOf(socks[0].texts());
    expect(sent.reduce((a, b) => a + b, 0), "24 rows back in total").toBe(-24);
    expect(sent.length, "192 ms of wheel: one message per 50 ms at most").toBeLessThanOrEqual(5);
  });

  test("a drag released at speed flings on in decaying steps; a touch stops the fling", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    const canvas = target.querySelector("canvas")!;
    const at = (y: number) => ({ clientX: 100, clientY: y }) as Touch;
    const flick = () => {
      canvas.dispatchEvent(new TouchEvent("touchstart", { touches: [at(100)], bubbles: true }));
      for (let i = 1; i <= 6; i++) {
        vi.advanceTimersByTime(16);
        canvas.dispatchEvent(new TouchEvent("touchmove", { touches: [at(100 + 17 * i)], bubbles: true, cancelable: true }));
      }
      canvas.dispatchEvent(new TouchEvent("touchend", { changedTouches: [at(202)], bubbles: true, cancelable: true }));
    };
    flick(); // 17 px rows, a row per 16 ms down: 6 rows back under the finger
    vi.advanceTimersByTime(60);
    const lifted = linesOf(socks[0].texts()).reduce((a, b) => a + b, 0);
    vi.advanceTimersByTime(2000);
    const all = linesOf(socks[0].texts());
    expect(all.reduce((a, b) => a + b, 0), "the fling went on back past the finger's 6 rows").toBeLessThan(lifted);
    expect(all.every((n) => n < 0), "all back").toBe(true);
    const n = socks[0].texts().length;
    vi.advanceTimersByTime(2000);
    expect(socks[0].texts(), "the fling ended").toHaveLength(n);

    flick();
    vi.advanceTimersByTime(60);
    canvas.dispatchEvent(new TouchEvent("touchstart", { touches: [at(300)], bubbles: true }));
    vi.advanceTimersByTime(50); // the step the fling had gathered before the touch goes at the interval's end
    const held = socks[0].texts().length;
    vi.advanceTimersByTime(2000);
    expect(socks[0].texts(), "a touch stopped the fling").toHaveLength(held);
  });

  test("a pane another screen fitted shows its size with Restore, which sends restore; the fitting view's toggle goes off with its line", async () => {
    const { target, sock, fit } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    expect(target.querySelector(".fit-held"), "no Fit holds the pane").toBeNull();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 44, rows: 30, note: "line" }));
    await step();
    expect(target.querySelector(".fit-held .muted")?.textContent).toBe("Fitted to another screen (44×30)");
    button(target, "Restore")!.click();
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

  test("a view opened on a pane another screen already fitted shows Restore from its first message and fits nothing", async () => {
    localStorage.setItem(fitKey, "on");
    const { target, sock, fit } = await fitView();
    expect(target.querySelector(".fit-held"), "before obor web's first message").toBeNull();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 44, rows: 30, note: "line" }));
    firstPaint(sock);
    await step();
    expect(sock.texts(), "the Fit the owner left on does not take the pane over").toEqual([]);
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    expect(target.querySelector(".fit-held .muted")?.textContent).toBe("Fitted to another screen (44×30)");
    button(target, "Restore")!.click();
    expect(sock.texts()).toEqual(['{"type":"restore"}']);
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    expect(target.querySelector(".fit-held"), "the pane has its own size back").toBeNull();
  });

  test("on a touch screen the terminal opens without ghostty's focus (no keyboard opens for it); on a desktop with it", async () => {
    await mountView(true);
    expect(terms[0].did, "the precondition: opened").toContain("open");
    expect(terms[0].did, "touch: not focused").not.toContain("focus");
    cleanup?.();
    cleanup = undefined;
    await mountView(false);
    expect(terms[1].did, "desktop: ghostty's own focus at its open").toEqual(["open", "focus"]);
  });

  test("Full screen: the page's full on, the browser's full screen asked for, the choice kept; with Fit on one refit to the new box; Exit ends both", async () => {
    const want = vi.fn(async () => {});
    const leave = vi.fn(async () => {});
    let shown: Element | null = null;
    Object.defineProperty(document.documentElement, "requestFullscreen", { configurable: true, value: want });
    Object.defineProperty(document, "exitFullscreen", { configurable: true, value: leave });
    Object.defineProperty(document, "fullscreenElement", { configurable: true, get: () => shown });
    try {
      const { target, props, sock, resize } = await fitOn();
      expect(props.full, "the precondition: not full").toBe(false);
      button(target, "Full screen")!.click();
      resize(60, 30); // the box the page gives the view now (jsdom lays nothing out)
      await vi.waitFor(() => expect(sock.texts()).toHaveLength(2), { timeout: 2000 });
      expect(sock.texts()[1], "one refit to the new box").toBe('{"type":"fit","cols":60,"rows":30}');
      expect(props.full, "the page's full screen").toBe(true);
      expect(want, "the browser's full screen asked for").toHaveBeenCalledTimes(1);
      expect(localStorage.getItem("obor.term.full"), "kept in this browser").toBe("on");
      expect(button(target, "Exit full screen"), "the button exits now").toBeTruthy();
      await new Promise((r) => setTimeout(r, 300));
      expect(sock.texts(), "once").toHaveLength(2);

      shown = document.documentElement;
      button(target, "Exit full screen")!.click();
      await step();
      expect(props.full).toBe(false);
      expect(leave, "the browser's full screen left").toHaveBeenCalledTimes(1);
      expect(localStorage.getItem("obor.term.full")).toBe("off");
      expect(button(target, "Full screen")).toBeTruthy();
    } finally {
      delete (document.documentElement as { requestFullscreen?: unknown }).requestFullscreen;
      delete (document as { exitFullscreen?: unknown }).exitFullscreen;
      delete (document as { fullscreenElement?: unknown }).fullscreenElement;
    }
  });

  test("Full screen on WebKit on an iPad or iPhone: the page's full on, no browser full screen asked for; a Mac's Safari (no touch) asks for it", async () => {
    const want = vi.fn(async () => {});
    Object.defineProperty(document.documentElement, "requestFullscreen", { configurable: true, value: want });
    let ua = "";
    let points = 0;
    const agent = vi.spyOn(navigator, "userAgent", "get").mockImplementation(() => ua);
    Object.defineProperty(navigator, "maxTouchPoints", { configurable: true, get: () => points });
    const safari = "AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1";
    // an iPad's Safari sends a Mac's user agent; the touch points tell it apart
    const browsers = [
      { name: "iPad", ua: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " + safari, points: 5, asks: false },
      { name: "iPhone", ua: "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) " + safari, points: 5, asks: false },
      { name: "Mac", ua: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " + safari, points: 0, asks: true },
    ];
    try {
      for (const b of browsers) {
        ua = b.ua;
        points = b.points;
        want.mockClear();
        const { target, props } = await mountView(b.points > 0);
        expect(props.full, `${b.name}: the precondition: not full`).toBe(false);
        button(target, "Full screen")!.click();
        await step();
        expect(props.full, `${b.name}: the page's full screen`).toBe(true);
        expect(button(target, "Exit full screen"), `${b.name}: the button exits now`).toBeTruthy();
        expect(want, `${b.name}: the browser's full screen asked for or not`).toHaveBeenCalledTimes(b.asks ? 1 : 0);
        cleanup?.();
        cleanup = undefined;
        localStorage.clear();
      }
    } finally {
      agent.mockRestore();
      delete (navigator as { maxTouchPoints?: unknown }).maxTouchPoints;
      delete (document.documentElement as { requestFullscreen?: unknown }).requestFullscreen;
    }
  });

  test("Full screen the owner left on comes back with the next view", async () => {
    localStorage.setItem("obor.term.full", "on");
    const { target, props } = await mountView(false);
    expect(props.full, "the page's full screen at the view's start").toBe(true);
    expect(button(target, "Exit full screen")).toBeTruthy();
  });

  test("Fit off sends unfit", async () => {
    const { sock, fit } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, note: "line" }));
    await step();
    fit().click();
    await step();
    fit().click();
    await step();
    expect(sock.texts()).toEqual(['{"type":"fit","cols":44,"rows":20}', '{"type":"unfit"}']);
    expect(fit().getAttribute("aria-pressed")).toBe("false");
  });

  test("view only, a Fit on still turns off and Restore still releases; Fit cannot be turned on", async () => {
    const { target, props, sock, fit } = await fitOn(false, { row: { status: "idle", can: { answer: true } } });
    props.row = { status: "idle", can: { answer: false } };
    await step();
    expect(target.querySelector(".view-only"), "precondition: view only").not.toBeNull();
    expect(fit().getAttribute("aria-pressed"), "precondition: Fit on").toBe("true");
    expect(fit().disabled, "turning Fit off stays enabled").toBe(false);
    fit().click();
    await step();
    expect(sock.texts().slice(1), "Fit off sends unfit").toEqual(['{"type":"unfit"}']);
    expect(fit().getAttribute("aria-pressed")).toBe("false");
    expect(fit().disabled, "turning Fit on is disabled").toBe(true);
    sock.serve(JSON.stringify({ type: "fit", can: true, on: false, cols: 44, rows: 30, note: "line" }));
    await step();
    expect(button(target, "Restore")!.disabled, "Restore stays enabled").toBe(false);
    button(target, "Restore")!.click();
    expect(sock.texts().slice(2), "Restore sends restore").toEqual(['{"type":"restore"}']);
  });

  test("a terminal that cannot size one pane alone keeps Fit disabled with its line", async () => {
    const { target, sock, fit } = await fitView();
    sock.serve(JSON.stringify({ type: "fit", can: false, on: false, note: "This terminal cannot size one pane alone: Fit is off." }));
    await step();
    expect(fit().disabled).toBe(true);
    expect(target.querySelector(".fit-note")?.textContent).toBe("This terminal cannot size one pane alone: Fit is off.");
  });

  test("Shift+Enter sends the newline message, not Enter's byte; the key bar's newline key sends the same", async () => {
    const { target } = await mountView(true);
    socks[0].open();
    await step();
    expect(terms[0].keys, "the view takes keys before ghostty's own handler").not.toBeNull();
    expect(terms[0].keys!(new KeyboardEvent("keydown", { key: "Enter", shiftKey: true })), "taken: ghostty sends nothing").toBe(true);
    expect(terms[0].keys!(new KeyboardEvent("keydown", { key: "Enter" })), "a bare Enter is ghostty's").toBe(false);
    expect(socks[0].texts()).toEqual(['{"type":"newline"}']);
    key(target, "Newline")!.click();
    expect(socks[0].texts()).toEqual(['{"type":"newline"}', '{"type":"newline"}']);
    expect(socks[0].typed(), "no byte typed for either").toEqual([]);
  });

  test("Ctrl+V is typed as its byte, taken before ghostty's own handler (which leaves it to the browser); Ctrl+Shift+V is not", async () => {
    await mountView(false);
    socks[0].open();
    await step();
    const ctrlV = new KeyboardEvent("keydown", { key: "v", code: "KeyV", ctrlKey: true });
    expect(terms[0].keys!(ctrlV), "taken").toBe(true);
    expect(terms[0].keys!(new KeyboardEvent("keydown", { key: "V", code: "KeyV", ctrlKey: true, shiftKey: true })), "the browser's paste").toBe(false);
    expect(socks[0].typed()).toEqual(["\x16"]);
  });
});
