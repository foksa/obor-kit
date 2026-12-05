import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { termVars } from "../lib/sgr";
import appCSS from "../app.css?raw";
import screenSource from "./ScreenView.svelte?raw";
import uiCSS from "@ui-sdk/core/web.css?raw";
import ScreenView, { screenLine, type Mark, type Screen } from "./ScreenView.svelte";

// ScreenView on ui-sdk's scroll area, in jsdom: a screen's rows (sgr.ts) on the terminal surface in a named region that
// follows its end, holds while the reader is scrolled up (counting the screens it does not show), and returns with the
// Live chip; keyed rows, painted and rule rows, wrap, the dialog mark and the stale chip. jsdom has no layout: each
// shown row is 20 px of a 50 px tall viewport, a scroll moves scrollTop and fires the scroll event, and the resize
// observer the scroll area follows the content with is fired by hand. Reduced motion is on, so a return to the end is
// instant.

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

// The probe's saved reads (as sgr.test.ts): a terminal's styled form beside its text form.
const samples = import.meta.glob("../lib/testdata/screens/*.{ansi,txt}", { query: "?raw", import: "default", eager: true }) as Record<
  string,
  string
>;
const sample = (name: string): string => {
  const s = samples[`../lib/testdata/screens/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  return s;
};

const text = (t: string): Screen => ({ text: t, styled: "", format: "text" });
const ansi = (styled: string): Screen => ({ text: styled.replace(/\x1b\[[0-9;]*m/g, "").replaceAll("\r", ""), styled, format: "ansi" });
const lines = (n: number, tag = "l") => Array.from({ length: n }, (_, i) => `${tag}${i}`).join("\n");

async function render(init: { screen: Screen | null; stale?: string; wrap?: boolean; mark?: Mark | null }) {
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
  const rowEls = () => [...target.querySelectorAll<HTMLElement>(".screen-rows > .row")];
  // shown is the drawn rows' text, a line per row (null: no rows block)
  const shown = () => (target.querySelector(".screen-rows") ? rowEls().map((r) => r.textContent).join("\n") : null);
  Object.defineProperty(viewport!, "scrollHeight", { configurable: true, get: () => 20 * Math.max(1, rowEls().length) });
  Object.defineProperty(viewport!, "clientHeight", { configurable: true, get: () => 50 });
  const resized = async () => {
    for (const o of observers) o.cb(o.els.map((t) => ({ target: t }) as ResizeObserverEntry), o as unknown as ResizeObserver);
    await settle();
  };
  // the heights are known now: the scroll area measures them, as a browser does at the first layout
  await resized();
  scrolls.length = 0;
  // screen is the stream sending a new screen event, and the scroll area hearing the content resize.
  async function screen(next: Screen) {
    props.screen = next;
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
  return { target, viewport: viewport!, props, shown, rowEls, screen, up, resized, chip };
}

describe("ScreenView", () => {
  test("the screen is its rows, on the terminal surface, inside a region named by its label", async () => {
    const { target, viewport, shown, rowEls } = await render({ screen: text("$ make\n\nok") });
    expect(viewport.getAttribute("role")).toBe("region");
    expect(viewport.getAttribute("aria-label")).toBe("Screen of pj-lead");
    expect(rowEls()).toHaveLength(3);
    expect(shown()).toBe("$ make\n\nok");
    const between = [...target.querySelector(".screen-rows")!.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE).map((n) => n.textContent);
    expect(between.join(""), "no text between rows (white-space: pre would draw it)").toBe("");
    expect(target.querySelector("[data-slot='scroll-area']")?.classList.contains("term")).toBe(true);
  });

  test("a styled sample draws its rows: their text is the text sample's, row for row, in the colours sent", async () => {
    const { target, rowEls } = await render({ screen: { text: sample("herdr-claude-idle.txt"), styled: sample("herdr-claude-idle.ansi"), format: "ansi" } });
    const got = rowEls().map((r) => r.textContent);
    while (got.length && got[got.length - 1] === "") got.pop();
    const want = sample("herdr-claude-idle.txt").replace(/\n+$/, "").split("\n");
    expect(got).toEqual(want);
    expect(sample("herdr-claude-idle.ansi"), "precondition: the read is styled").toContain("\x1b[38;2;215;119;87m");
    const claude = [...target.querySelectorAll<HTMLElement>(".row span")].find((s) => s.textContent?.includes("▐"));
    expect(claude?.style.color).toBe("rgb(215, 119, 87)");
    expect(target.querySelectorAll(".row[data-rule]").length, "its two rules").toBe(2);
  });

  test("a text sample takes the same path: its rows, plain runs with the surface's colours", async () => {
    const { target, rowEls } = await render({ screen: text(sample("hc-claude-idle.txt")) });
    const want = sample("hc-claude-idle.txt").split("\n").map((r) => r.replace(/ +$/, ""));
    expect(rowEls().map((r) => r.textContent)).toEqual(want);
    const spans = [...target.querySelectorAll<HTMLElement>(".row span:not(.rule-text)")];
    expect(spans.length, "precondition: rows with runs").toBeGreaterThan(0);
    expect(spans.every((s) => s.style.color === "" && s.style.backgroundColor === "")).toBe(true);
  });

  test("a colour-only change replaces that row alone; every other row keeps its element", async () => {
    const { target, rowEls, screen } = await render({ screen: ansi("a\r\n\x1b[31mb\x1b[0m\r\nc") });
    const before = rowEls();
    expect(before[1].querySelector("span")?.style.color, "precondition: red").toBe("var(--term-1)");
    const changes: MutationRecord[] = [];
    const watch = new MutationObserver((r) => changes.push(...r));
    watch.observe(target, { subtree: true, childList: true, characterData: true, attributes: true });
    await screen(ansi("a\r\n\x1b[32mb\x1b[0m\r\nc"));
    changes.push(...watch.takeRecords());
    watch.disconnect();
    const after = rowEls();
    expect(after[1].querySelector("span")?.style.color).toBe("var(--term-2)");
    expect(after[0]).toBe(before[0]);
    expect(after[2]).toBe(before[2]);
    expect(after[1]).not.toBe(before[1]);
    const block = target.querySelector(".screen-rows")!;
    const inRows = changes.filter((m) => block.contains(m.target));
    expect(inRows.length, "precondition: the rows changed").toBeGreaterThan(0);
    expect(inRows.every((m) => m.target === block || after[1].contains(m.target)), "nothing inside another row").toBe(true);
    const elements = (key: "addedNodes" | "removedNodes") => inRows.flatMap((m) => [...m[key]]).filter((n) => n.nodeType === 1);
    expect(elements("addedNodes")).toEqual([after[1]]);
    expect(elements("removedNodes")).toEqual([before[1]]);
  });

  test("a row's trailing background paints it to the edge; a row of line glyphs is a rule in their colour, its text kept", async () => {
    const { rowEls } = await render({ screen: ansi("\x1b[48;2;55;55;55m> hi     \x1b[0m\r\n\x1b[90m────────\x1b[0m\r\nplain") });
    const [band, rule, plain] = rowEls();
    expect(band.hasAttribute("data-painted")).toBe(true);
    expect(band.style.backgroundColor).toBe("rgb(55, 55, 55)");
    expect(rule.hasAttribute("data-rule")).toBe(true);
    expect(rule.style.getPropertyValue("--rule")).toBe("var(--term-8)");
    expect(rule.textContent).toBe("────────");
    expect(plain.hasAttribute("data-painted") || plain.hasAttribute("data-rule")).toBe(false);
  });

  test("the outer border owns the edge: the scroll area's content has no inset and its root no border or radius; a painted row's background spans the row", async () => {
    const { target, rowEls } = await render({ screen: ansi("\x1b[48;2;55;55;55m> hi     \x1b[0m") });
    const root = target.querySelector<HTMLElement>(".screen [data-slot='scroll-area']");
    const content = target.querySelector<HTMLElement>(".screen [data-slot='scroll-area-content']");
    expect(root, "the scroll area's root in the screen block").not.toBeNull();
    expect(content, "the scroll area's content in the screen block").not.toBeNull();
    expect(root!.classList.contains("screen-area") && content!.classList.contains("screen-content"), "the override's targets").toBe(true);
    // jsdom loads no css: ui-sdk's own scroll-area rules (web.css, with app.css's --ui-* map and .term tokens), then the
    // component's rules (:global() unwrapped, @media blocks dropped) go in by hand, in the page's order
    const uiRule = (slot: string) => uiCSS.match(new RegExp(`\\[data-slot="${slot}"\\] \\{[^}]*\\}`))?.[0] ?? "";
    const tokens = appCSS.match(/\n:root \{[^}]*\}/)?.[0] ?? "";
    const term = appCSS.match(/\n\.term \{[^}]*\}/)?.[0] ?? "";
    const gutter = term.match(/--term-gutter: ([^;]+);/)?.[1];
    expect(gutter, "precondition: app.css's .term has the gutter token").toMatch(/^[1-9]\d*px$/);
    const own = (screenSource.match(/<style>([\s\S]*)<\/style>/)?.[1] ?? "")
      .replace(/@media[^{]*\{(?:[^{}]*\{[^}]*\})*[^}]*\}/g, "")
      .replace(/:global\(((?:[^()]|\([^)]*\))*)\)/g, "$1");
    const sdk = document.head.appendChild(document.createElement("style"));
    // (jsdom drops a border shorthand that holds a var(): the root's border colour goes in as currentcolor)
    sdk.textContent = tokens + term + uiRule("scroll-area").replace("var(--ui-border)", "currentcolor") + uiRule("scroll-area-content");
    const sheet = document.head.appendChild(document.createElement("style"));
    try {
      const c = getComputedStyle(content!);
      const r = getComputedStyle(root!);
      expect(c.paddingRight, "precondition: ui-sdk insets the content").toBe("16px");
      expect(c.paddingTop, "precondition: ui-sdk insets the content").toBe("12px");
      expect(r.borderTopWidth, "precondition: ui-sdk borders the root").toBe("1px");
      expect(r.borderRadius, "precondition: ui-sdk rounds the root").toBe("8px");
      sheet.textContent = own;
      const viewport = getComputedStyle(target.querySelector("[data-slot='scroll-area-viewport']")!);
      expect(viewport.overflow, "precondition: the component's rules apply").toBe("auto");
      expect([c.paddingTop, c.paddingRight, c.paddingBottom, c.paddingLeft]).toEqual(["0px", "0px", "0px", "0px"]);
      expect([r.borderTopWidth, r.borderRightWidth, r.borderBottomWidth, r.borderLeftWidth]).toEqual(["0px", "0px", "0px", "0px"]);
      expect(r.borderRadius).toBe("0px");
      const [band] = rowEls();
      expect(band.hasAttribute("data-painted")).toBe(true);
      expect(band.style.backgroundColor, "the row element itself carries the band").toBe("rgb(55, 55, 55)");
      expect(getComputedStyle(band).paddingRight, "the gutter is the row's own padding, under its background").toBe(gutter);
      expect(getComputedStyle(band).paddingLeft).toBe(gutter);
    } finally {
      sheet.remove();
      sdk.remove();
    }
  });

  test("the surface's --term-* tokens in app.css's .term are sgr.ts's palette", () => {
    const scope = appCSS.match(/\n\.term \{([^}]*)\}/)?.[1] ?? "";
    expect(scope, "precondition: app.css has the .term scope").toContain("--term-bg");
    for (const [name, value] of Object.entries(termVars())) expect(scope, name).toContain(`${name}: ${value};`);
  });

  test("at the end it follows: a new screen replaces the rows in place and the viewport stays at the bottom", async () => {
    const { target, viewport, shown, screen } = await render({ screen: text(lines(3)) });
    const block = target.querySelector(".screen-rows");
    await screen(text(lines(10)));
    expect(shown()).toBe(lines(10));
    expect(viewport.scrollTop).toBe(150);
    await screen(text(lines(12, "m")));
    expect(shown()).toBe(lines(12, "m"));
    expect(viewport.scrollTop).toBe(190);
    expect(target.querySelector(".screen-rows"), "the same block, its rows replaced").toBe(block);
  });

  test("the same screen again changes nothing on the page", async () => {
    const { target, props, shown, screen } = await render({ screen: text(lines(10)) });
    const changes: MutationRecord[] = [];
    const watch = new MutationObserver((r) => changes.push(...r));
    watch.observe(target, { subtree: true, childList: true, characterData: true, attributes: true });
    await screen(text(lines(10, "x")));
    watch.takeRecords();
    expect(shown(), "precondition: a new screen shows").toBe(lines(10, "x"));
    changes.length = 0;
    props.screen = text(lines(10, "x"));
    flushSync();
    await settle();
    expect([...changes, ...watch.takeRecords()]).toEqual([]);
    watch.disconnect();
  });

  test("scrolled up, it holds: new screens are counted on the Live chip, not shown, and the view stays put", async () => {
    const { viewport, shown, screen, up, chip } = await render({ screen: text(lines(10)) });
    expect(viewport.scrollTop, "precondition: following the end").toBe(150);
    expect(chip().hasAttribute("data-visible"), "no chip at the end").toBe(false);
    await up(40);
    expect(chip().hasAttribute("data-visible")).toBe(true);
    expect(chip().textContent?.trim()).toBe("Live ↓");
    await screen(text(lines(10, "a")));
    await screen(text(lines(12, "b")));
    await screen(text(lines(12, "b")));
    expect(shown()).toBe(lines(10));
    expect(viewport.scrollTop).toBe(40);
    expect(chip().textContent?.trim()).toBe("Live ↓ · 2 updates");
  });

  test("the Live chip returns to the end with the newest screen and clears the count", async () => {
    const { viewport, shown, screen, up, chip, resized } = await render({ screen: text(lines(10)) });
    await up(40);
    await screen(text(lines(14, "b")));
    expect(shown(), "precondition: held").toBe(lines(10));
    chip().click();
    flushSync();
    await resized();
    expect(shown()).toBe(lines(14, "b"));
    expect(viewport.scrollTop).toBe(230);
    expect(chip().textContent?.trim()).toBe("Live ↓");
    expect(chip().hasAttribute("data-visible")).toBe(false);
    await screen(text(lines(15, "c")));
    expect(shown(), "following again").toBe(lines(15, "c"));
  });

  test("scrolling back to the end by hand shows the newest screen too", async () => {
    const { viewport, shown, screen, up } = await render({ screen: text(lines(10)) });
    await up(40);
    await screen(text(lines(10, "b")));
    expect(shown(), "precondition: held").toBe(lines(10));
    viewport.scrollTop = 150;
    viewport.dispatchEvent(new Event("scroll"));
    await settle();
    expect(shown()).toBe(lines(10, "b"));
  });

  test("only the screen's own viewport scrolls: nothing scrolls the page or brings an element into view", async () => {
    const { viewport, screen, up, chip, resized } = await render({ screen: text(lines(3)) });
    await screen(text(lines(10)));
    await up(40);
    await screen(text(lines(12)));
    chip().click();
    await resized();
    expect(scrolls.length, "precondition: the viewport was scrolled").toBeGreaterThan(0);
    expect(scrolls.every((el) => el === viewport)).toBe(true);
    expect(Element.prototype.scrollIntoView).not.toHaveBeenCalled();
    expect(window.scrollTo).not.toHaveBeenCalled();
  });

  test("wrap: on or off when given, and the narrow-screen default when not", async () => {
    const a = await render({ screen: text("x"), wrap: true });
    const block = () => a.target.querySelector(".screen")!;
    expect(block().getAttribute("data-wrap")).toBe("true");
    a.props.wrap = false;
    flushSync();
    expect(block().getAttribute("data-wrap")).toBe("false");
    a.props.wrap = undefined;
    flushSync();
    expect(block().hasAttribute("data-wrap")).toBe(false);
  });

  test("mark rules the dialog's rows in the gutter and keeps every row's text as it was", async () => {
    const { props, shown, rowEls } = await render({ screen: text("out\n? Pick\n1. Yes\n2. No\nafter"), mark: { from: 1, to: 4 } });
    const marked = () => rowEls().map((r) => r.hasAttribute("data-mark"));
    expect(marked()).toEqual([false, true, true, true, false]);
    expect(shown()).toBe("out\n? Pick\n1. Yes\n2. No\nafter");
    const kept = rowEls();
    props.mark = null;
    flushSync();
    expect(marked()).toEqual([false, false, false, false, false]);
    expect(rowEls(), "the same rows, unmarked").toEqual(kept);
  });

  test("stale is a chip over the block saying the screen was not read, with why; a current screen has none", async () => {
    const a = await render({ screen: text("old text"), stale: "obor serve is not running" });
    const area = a.target.querySelector("[data-slot='scroll-area']")!;
    expect(area.querySelector("[role='status']")?.textContent).toBe("screen not read: obor serve is not running");
    expect(a.target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(true);
    expect(a.shown()).toBe("old text");
    a.props.stale = "";
    flushSync();
    expect(a.target.querySelector("[role='status']")).toBeNull();
    expect(a.target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(false);
  });

  test("no screen read yet shows that, not an empty block", async () => {
    const { target, shown } = await render({ screen: null });
    expect(shown()).toBeNull();
    expect(target.textContent).toContain("nothing read yet");
  });

  test.each([
    ["herdr's ansi", { text: "a", styled: "\x1b[1ma", format: "ansi" }, "Screen: styled"],
    ["Rex's vt", { text: "a", styled: "\x1b[1ma", format: "vt" }, "Screen: styled"],
    ["a text read", { text: "a", styled: "", format: "text" }, "Screen: text (hc gives no colours)"],
    ["none read yet", null, ""],
  ] as [string, Screen | null, string][])("the facts line: %s", (_, s, want) => {
    expect(screenLine(s)).toBe(want);
  });
});
