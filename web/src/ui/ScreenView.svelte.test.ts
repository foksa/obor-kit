import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import ScreenView from "./ScreenView.svelte";

// ScreenView on ui-sdk's scroll area, in jsdom: the screen's text in a named region that follows its end as lines
// arrive (until the reader scrolls up), and the stale mark. jsdom has no layout: the viewport's heights are given, and
// the resize observer the scroll area follows the content with is fired by hand.

const observers = new Set<{ cb: ResizeObserverCallback; els: Element[] }>();

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  Element.prototype.scrollTo = function (this: Element, o?: ScrollToOptions | number) {
    if (typeof o === "object" && o.top !== undefined) this.scrollTop = o.top;
  } as Element["scrollTo"];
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
});

async function render(text: string | null, stale = "") {
  const props = $state({ text, label: "Screen of pj-lead", stale });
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
  let height = 100;
  Object.defineProperty(viewport!, "scrollHeight", { configurable: true, get: () => height });
  Object.defineProperty(viewport!, "clientHeight", { configurable: true, get: () => 50 });
  // grow is new lines arriving: the content is taller, and the scroll area hears it resize.
  async function grow(next: string, to: number) {
    height = to;
    props.text = next;
    flushSync();
    for (const o of observers) o.cb(o.els.map((t) => ({ target: t }) as ResizeObserverEntry), o as unknown as ResizeObserver);
    await settle();
  }
  return { target, viewport: viewport!, props, grow };
}

describe("ScreenView", () => {
  test("the text is in a monospace block inside a region named by its label", async () => {
    const { target, viewport } = await render("$ make\nok");
    expect(viewport.getAttribute("role")).toBe("region");
    expect(viewport.getAttribute("aria-label")).toBe("Screen of pj-lead");
    expect(target.querySelector("pre.screen-text")?.textContent).toBe("$ make\nok");
  });

  test("new lines keep the end in view: the viewport scrolls to the bottom as the text grows", async () => {
    const { viewport, grow } = await render("one");
    expect(viewport.scrollTop).toBe(0);
    await grow("one\ntwo\nthree", 300);
    expect(viewport.scrollTop).toBe(250);
    await grow("one\ntwo\nthree\nfour", 400);
    expect(viewport.scrollTop).toBe(350);
  });

  test("scrolled up, the reader keeps the place: new lines do not move the view", async () => {
    const { viewport, grow } = await render("one");
    await grow("one\ntwo\nthree", 300);
    expect(viewport.scrollTop, "precondition: following the end").toBe(250);
    viewport.dispatchEvent(new WheelEvent("wheel", { deltaY: -120, bubbles: true }));
    viewport.scrollTop = 40;
    viewport.dispatchEvent(new Event("scroll"));
    await settle();
    await grow("one\ntwo\nthree\nfour", 400);
    expect(viewport.scrollTop).toBe(40);
  });

  test("stale marks the text old with why; current text has no mark", async () => {
    const a = await render("old text", "obor serve is not running");
    expect(a.target.querySelector("[role='status']")?.textContent).toContain("stale: obor serve is not running");
    expect(a.target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(true);
    expect(a.target.querySelector("pre.screen-text")?.textContent).toBe("old text");
    a.props.stale = "";
    flushSync();
    expect(a.target.querySelector("[role='status']")).toBeNull();
    expect(a.target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(false);
  });

  test("no text read yet shows that, not an empty block", async () => {
    const { target } = await render(null);
    expect(target.querySelector("pre.screen-text")).toBeNull();
    expect(target.textContent).toContain("nothing read yet");
  });
});
