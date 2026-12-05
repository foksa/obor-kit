import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import ScreenView, { parts, type Mark } from "./ScreenView.svelte";

// ScreenView on ui-sdk's scroll area, in jsdom: the screen's text in a named region that follows its end, holds while
// the reader is scrolled up (counting the screens it does not show), and returns with the Live chip; wrap, the dialog
// mark and the stale chip. jsdom has no layout: each shown line is 20 px of a 50 px tall viewport, a scroll moves
// scrollTop and fires the scroll event, and the resize observer the scroll area follows the content with is fired by
// hand. Reduced motion is on, so a return to the end is instant.

const observers = new Set<{ cb: ResizeObserverCallback; els: Element[] }>();
const scrolls: Element[] = [];

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = vi.fn();
  window.scrollTo = vi.fn() as unknown as Window["scrollTo"];
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  Element.prototype.scrollTo = function (this: Element, o?: ScrollToOptions | number) {
    scrolls.push(this);
    if (typeof o === "object" && o.top !== undefined) this.scrollTop = o.top;
    this.dispatchEvent(new Event("scroll"));
  } as Element["scrollTo"];
  window.matchMedia = (query: string) => ({
    matches: query.includes("reduce"), media: query, onchange: null,
    addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false,
  }) as MediaQueryList;
  globalThis.ResizeObserver = class {
    els: Element[] = [];
    constructor(public cb: ResizeObserverCallback) { observers.add(this); }
    observe(el: Element) { this.els.push(el); }
    unobserve() {}
    disconnect() { observers.delete(this); }
  } as unknown as typeof ResizeObserver;
});

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  scrolls.length = 0;
});

const lines = (n: number, tag = "l") => Array.from({ length: n }, (_, i) => `${tag}${i}`).join("\n");

async function render(init: { text: string | null; stale?: string; wrap?: boolean; mark?: Mark | null }) {
  const props = $state({ label: "Screen of pj-lead", stale: "", ...init });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(ScreenView, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const viewport = target.querySelector<HTMLElement>("[data-slot='scroll-area-viewport']");
  expect(viewport, "the scroll area's viewport").not.toBeNull();
  const shown = () => target.querySelector("pre.screen-text")?.textContent ?? null;
  Object.defineProperty(viewport!, "scrollHeight", {
    configurable: true, get: () => 20 * (shown()?.split("\n").length ?? 1),
  });
  Object.defineProperty(viewport!, "clientHeight", { configurable: true, get: () => 50 });
  const resized = async () => {
    for (const o of observers) o.cb(o.els.map((t) => ({ target: t }) as ResizeObserverEntry), o as unknown as ResizeObserver);
    await settle();
  };
  // the heights are known now: the scroll area measures them, as a browser does at the first layout
  await resized();
  scrolls.length = 0;
  // screen is the stream sending a new screen: its text is given, and the scroll area hears the content resize.
  async function screen(next: string) {
    props.text = next;
    flushSync();
    await resized();
  }
  // up is the reader scrolling up to top.
  async function up(top: number) {
    viewport!.dispatchEvent(new WheelEvent("wheel", { deltaY: -120, bubbles: true }));
    viewport!.scrollTop = top;
    viewport!.dispatchEvent(new Event("scroll"));
    await settle();
  }
  const chip = () => target.querySelector<HTMLButtonElement>("[data-slot='scroll-area-scroll-to-end']")!;
  return { target, viewport: viewport!, props, shown, screen, up, resized, chip };
}

describe("ScreenView", () => {
  test("the text is in a monospace block inside a region named by its label", async () => {
    const { viewport, shown } = await render({ text: "$ make\nok" });
    expect(viewport.getAttribute("role")).toBe("region");
    expect(viewport.getAttribute("aria-label")).toBe("Screen of pj-lead");
    expect(shown()).toBe("$ make\nok");
  });

  test("at the end it follows: a new screen replaces the text in place and the viewport stays at the bottom", async () => {
    const { target, viewport, shown, screen } = await render({ text: lines(3) });
    const pre = target.querySelector("pre.screen-text");
    await screen(lines(10));
    expect(shown()).toBe(lines(10));
    expect(viewport.scrollTop).toBe(150);
    await screen(lines(12, "m"));
    expect(shown()).toBe(lines(12, "m"));
    expect(viewport.scrollTop).toBe(190);
    expect(target.querySelector("pre.screen-text"), "the same block, its text replaced").toBe(pre);
  });

  test("the same text again changes nothing on the page", async () => {
    const { target, props, screen } = await render({ text: lines(10) });
    const pre = target.querySelector("pre.screen-text")!;
    const changes: MutationRecord[] = [];
    const watch = new MutationObserver((r) => changes.push(...r));
    watch.observe(target, { subtree: true, childList: true, characterData: true, attributes: true });
    await screen(lines(10, "x"));
    watch.takeRecords();
    expect(pre.textContent, "precondition: a new text shows").toBe(lines(10, "x"));
    changes.length = 0;
    props.text = lines(10, "x");
    flushSync();
    await settle();
    expect([...changes, ...watch.takeRecords()]).toEqual([]);
    watch.disconnect();
  });

  test("scrolled up, it holds: new screens are counted on the Live chip, not shown, and the view stays put", async () => {
    const { viewport, shown, screen, up, chip } = await render({ text: lines(10) });
    expect(viewport.scrollTop, "precondition: following the end").toBe(150);
    expect(chip().hasAttribute("data-visible"), "no chip at the end").toBe(false);
    await up(40);
    expect(chip().hasAttribute("data-visible")).toBe(true);
    expect(chip().textContent?.trim()).toBe("Live ↓");
    await screen(lines(10, "a"));
    await screen(lines(12, "b"));
    await screen(lines(12, "b"));
    expect(shown()).toBe(lines(10));
    expect(viewport.scrollTop).toBe(40);
    expect(chip().textContent?.trim()).toBe("Live ↓ · 2 updates");
  });

  test("the Live chip returns to the end with the newest screen and clears the count", async () => {
    const { viewport, shown, screen, up, chip, resized } = await render({ text: lines(10) });
    await up(40);
    await screen(lines(14, "b"));
    expect(shown(), "precondition: held").toBe(lines(10));
    chip().click();
    flushSync();
    await resized();
    expect(shown()).toBe(lines(14, "b"));
    expect(viewport.scrollTop).toBe(230);
    expect(chip().textContent?.trim()).toBe("Live ↓");
    expect(chip().hasAttribute("data-visible")).toBe(false);
    await screen(lines(15, "c"));
    expect(shown(), "following again").toBe(lines(15, "c"));
  });

  test("scrolling back to the end by hand shows the newest screen too", async () => {
    const { viewport, shown, screen, up } = await render({ text: lines(10) });
    await up(40);
    await screen(lines(10, "b"));
    expect(shown(), "precondition: held").toBe(lines(10));
    viewport.scrollTop = 150;
    viewport.dispatchEvent(new Event("scroll"));
    await settle();
    expect(shown()).toBe(lines(10, "b"));
  });

  test("only the screen's own viewport scrolls: nothing scrolls the page or brings an element into view", async () => {
    const { viewport, screen, up, chip, resized } = await render({ text: lines(3) });
    await screen(lines(10));
    await up(40);
    await screen(lines(12));
    chip().click();
    await resized();
    expect(scrolls.length, "precondition: the viewport was scrolled").toBeGreaterThan(0);
    expect(scrolls.every((el) => el === viewport)).toBe(true);
    expect(Element.prototype.scrollIntoView).not.toHaveBeenCalled();
    expect(window.scrollTo).not.toHaveBeenCalled();
  });

  test("wrap: on or off when given, and the narrow-screen default when not", async () => {
    const a = await render({ text: "x", wrap: true });
    const block = () => a.target.querySelector(".screen")!;
    expect(block().getAttribute("data-wrap")).toBe("true");
    a.props.wrap = false;
    flushSync();
    expect(block().getAttribute("data-wrap")).toBe("false");
    a.props.wrap = undefined;
    flushSync();
    expect(block().hasAttribute("data-wrap")).toBe(false);
  });

  test("mark rules the dialog's lines and keeps the rest as it was", async () => {
    const { target, props } = await render({ text: "out\n? Pick\n1. Yes\n2. No", mark: { from: 1, to: 4 } });
    expect(target.querySelector(".screen-mark")?.textContent).toBe("? Pick\n1. Yes\n2. No");
    expect(target.querySelector(".screen-part:not(.screen-mark)")?.textContent).toBe("out");
    props.mark = null;
    flushSync();
    expect(target.querySelector(".screen-mark")).toBeNull();
    expect(target.querySelector("pre.screen-text")?.textContent).toBe("out\n? Pick\n1. Yes\n2. No");
  });

  test.each([
    ["no mark", null, null],
    ["the middle lines", { from: 1, to: 3 }, ["a", "b\nc", "d"]],
    ["to the end, past the last line", { from: 2, to: 99 }, ["a\nb", "c\nd", ""]],
    ["an empty range", { from: 2, to: 2 }, null],
    ["a range past the text", { from: 7, to: 9 }, null],
  ] as [string, Mark | null, string[] | null][])("parts: %s", (_, mark, want) => {
    expect(parts("a\nb\nc\nd", mark)).toEqual(want);
  });

  test("stale is a chip over the block saying the screen was not read, with why; current text has none", async () => {
    const a = await render({ text: "old text", stale: "obor serve is not running" });
    const area = a.target.querySelector("[data-slot='scroll-area']")!;
    expect(area.querySelector("[role='status']")?.textContent).toBe("screen not read: obor serve is not running");
    expect(a.target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(true);
    expect(a.shown()).toBe("old text");
    a.props.stale = "";
    flushSync();
    expect(a.target.querySelector("[role='status']")).toBeNull();
    expect(a.target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(false);
  });

  test("no text read yet shows that, not an empty block", async () => {
    const { target, shown } = await render({ text: null });
    expect(shown()).toBeNull();
    expect(target.textContent).toContain("nothing read yet");
  });
});
