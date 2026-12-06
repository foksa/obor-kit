import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { termVars } from "../lib/sgr";
import appCSS from "../app.css?raw";
import screenSource from "./ScreenView.svelte?raw";
import uiCSS from "@ui-sdk/core/web.css?raw";
import type { Screen } from "../lib/screen";
import ScreenView from "./ScreenView.svelte";
import { browserScroll } from "./testkit";

// ScreenView on ui-sdk's scroll area, in jsdom: a screen's rows (sgr.ts) on the terminal surface in a named region that
// follows its end, holds while the reader is scrolled up (counting the screens it does not show), and returns with the
// Live chip; keyed rows, painted and rule rows, wrap, the dialog mark and the stale chip. jsdom has no layout: each
// shown row is 20 px of a 50 px tall viewport, a scroll moves scrollTop and fires the scroll event, and the resize
// observer the scroll area follows the content with is fired by hand. Reduced motion is on, so a return to the end is
// instant.

const observers = new Set<{ cb: ResizeObserverCallback; els: Element[] }>();
const scrolls: Element[] = [];
// phone makes the next render's screen a phone's (the design's 700 px breakpoint matches)
let phone = false;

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
    matches: query.includes("reduce") || (phone && query.includes("max-width: 700px")), media: query, onchange: null,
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
  phone = false;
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

// ownCSS is the component's own rules for jsdom, which loads no css (:global() unwrapped, @media blocks dropped)
const ownCSS = (screenSource.match(/<style>([\s\S]*)<\/style>/)?.[1] ?? "")
  .replace(/@media[^{]*\{(?:[^{}]*\{[^}]*\})*[^}]*\}/g, "")
  .replace(/:global\(((?:[^()]|\([^)]*\))*)\)/g, "$1");

const text = (t: string): Screen => ({ text: t, styled: "", format: "text" });
const ansi = (styled: string): Screen => ({ text: styled.replace(/\x1b\[[0-9;]*m/g, "").replaceAll("\r", ""), styled, format: "ansi" });
const lines = (n: number, tag = "l") => Array.from({ length: n }, (_, i) => `${tag}${i}`).join("\n");

async function render(init: {
  screen: Screen | null; stale?: string; wrap?: boolean; reflow?: boolean; show?: boolean; blocked?: boolean;
}) {
  const props = $state({ label: "Screen of pj-lead", stale: "", copy: null as (() => string) | null, ...init });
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
  const chip = () => target.querySelector<HTMLButtonElement>(".screen-end")!;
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
    const own = ownCSS;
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

  test("the wheel back to the end shows the newest screen too, and it follows again", async () => {
    const { viewport, shown, screen, up, chip } = await render({ screen: text(lines(10)) });
    await up(40);
    await screen(text(lines(10, "b")));
    expect(shown(), "precondition: held").toBe(lines(10));
    viewport.dispatchEvent(new WheelEvent("wheel", { deltaY: 120, bubbles: true }));
    viewport.scrollTop = 150;
    viewport.dispatchEvent(new Event("scroll"));
    await settle();
    expect(shown()).toBe(lines(10, "b"));
    expect(chip().hasAttribute("data-visible")).toBe(false);
    await screen(text(lines(12, "c")));
    expect(shown(), "following again").toBe(lines(12, "c"));
    expect(viewport.scrollTop).toBe(190);
  });

  // Following on a browser's scroll position (testkit's browserScroll): a shrink clamps scrollTop and fires a scroll
  // event no gesture came with, as a browser does. at checks the view is at the end, every screen shown, no chip.
  describe("following", () => {
    async function browser(init: Parameters<typeof render>[0], client: () => number = () => 50) {
      const r = await render(init);
      const b = browserScroll(r.viewport, () => 20 * Math.max(1, r.rowEls().length), client);
      // relayout is the browser laying out a change: the clamp, then the resize observers
      const relayout = async () => {
        flushSync();
        b.clamp();
        await r.resized();
      };
      const at = (what: string) => {
        expect(r.viewport.scrollTop, `${what}: at the end`).toBe(r.viewport.scrollHeight - r.viewport.clientHeight);
        expect(r.chip().hasAttribute("data-visible"), `${what}: no chip`).toBe(false);
        expect(r.chip().textContent?.trim(), `${what}: nothing counted`).toBe("Live ↓");
      };
      return { ...r, relayout, at };
    }

    test("screens that grow, shrink by several rows, reflow a paragraph and show or hide the foot bar: at the end, each shown", async () => {
      let bar = true; // the foot bar is under the screen shown or hidden, while it has an input area
      const r = await browser({ screen: opencode(), show: true }, () => (bar ? 22 : 50));
      expect(r.viewport.scrollTop, "precondition: following").toBeGreaterThan(0);
      await r.relayout();
      r.at("the first screen");
      await narrow(r, 50);
      await r.relayout();
      expect(r.target.querySelector(".row.para"), "precondition: a paragraph reflowed").not.toBeNull();
      r.at("reflowed");
      r.props.show = false;
      await r.relayout();
      expect(r.target.querySelector(".foot-text")?.textContent, "precondition: the foot bar hides").toContain("hidden");
      r.at("the foot bar hiding");
      r.props.show = true;
      await r.relayout();
      expect(r.target.querySelector(".foot-text")?.textContent, "precondition: the foot bar shows").toBe("its input box · shown");
      r.at("the foot bar shown");
      bar = false;
      for (const [n, tag] of [[60, "g"], [45, "s"], [46, "t"], [12, "u"]] as const) {
        r.props.screen = text(lines(n, tag));
        await r.relayout();
        expect(r.shown()).toBe(lines(n, tag));
        r.at(`${n} rows`);
      }
    });

    test("with a grid row wider than the panel, a sideways swipe keeps it following", async () => {
      const wide = (tag: string, n: number) => `${lines(n, tag)}\n${"col | ".repeat(40)}end`;
      const r = await browser({ screen: text(wide("l", 10)) });
      let left = 0;
      Object.defineProperty(r.viewport, "scrollWidth", { configurable: true, get: () => 1000 });
      Object.defineProperty(r.viewport, "clientWidth", { configurable: true, get: () => 500 });
      Object.defineProperty(r.viewport, "scrollLeft", { configurable: true, get: () => left, set: (v: number) => (left = v) });
      await r.relayout();
      r.at("precondition");
      // a trackpad's sideways swipe: mostly x, a little y up, and the viewport moved sideways only
      r.viewport.dispatchEvent(new WheelEvent("wheel", { deltaX: 40, deltaY: -2, bubbles: true }));
      left = 40;
      r.viewport.dispatchEvent(new Event("scroll"));
      await settle();
      for (const [n, tag] of [[11, "a"], [12, "b"], [12, "c"]] as const) {
        r.props.screen = text(wide(tag, n));
        await r.relayout();
        expect(r.shown()).toBe(wide(tag, n));
        r.at(`${n} rows`);
      }
    });

    test("the viewport resized shorter, then narrower and taller: it follows", async () => {
      let client = 50;
      const r = await browser({ screen: text(lines(10)) }, () => client);
      r.at("precondition");
      client = 30;
      await r.relayout();
      r.at("shorter");
      await narrow(r, 20);
      client = 90;
      await r.relayout();
      r.at("narrower and taller");
      r.props.screen = text(lines(11, "a"));
      await r.relayout();
      expect(r.shown()).toBe(lines(11, "a"));
      r.at("the next screen");
    });

    test("held, then the held screen shrinks under the view so it is at its end: it catches up with no scroll event", async () => {
      const at = (tag: string): Screen => ({ ...text(lines(10, tag)), chrome: { from: 4, to: 10, draft: "" } });
      const r = await render({ screen: at("l"), blocked: true });
      await r.up(40);
      await r.screen(at("a"));
      await r.screen(at("b"));
      expect(r.shown(), "precondition: held, every row drawn at the dialog").toBe(lines(10, "l"));
      expect(r.chip().textContent?.trim(), "precondition: counted").toBe("Live ↓ · 2 updates");
      let scrolled = 0;
      r.viewport.addEventListener("scroll", () => scrolled++);
      // the dialog ends: the input area hides, the held screen draws 4 rows (80 px) under scrollTop 40 of a 50 px view
      r.props.blocked = false;
      await r.resized();
      expect(scrolled, "precondition: no scroll event came").toBe(0);
      expect(r.shown()).toBe(lines(4, "b"));
      expect(r.chip().hasAttribute("data-visible")).toBe(false);
      expect(r.chip().textContent?.trim()).toBe("Live ↓");
    });
  });

  // copied is what Copy screen gets: the text the view's bound-out copy gives.
  const copied = (props: { copy: (() => string) | null }) => {
    expect(props.copy, "the view binds out its copy").toBeTypeOf("function");
    return props.copy!();
  };

  test("at the end, copy gives the newest screen: it is the shown one", async () => {
    const { shown, screen, props } = await render({ screen: text(lines(10)) });
    await screen(text(lines(12, "b")));
    expect(shown(), "precondition: following, the newest is shown").toBe(lines(12, "b"));
    expect(copied(props)).toBe(lines(12, "b"));
  });

  test("scrolled up, copy gives the held screen as drawn, its input area hidden, and no line of the newer screen", async () => {
    const held: Screen = { text: `${lines(10)}\n❯ draft`, styled: "", format: "text", chrome: { from: 10, to: 11, draft: "draft" } };
    const { shown, screen, up, props, chip, resized } = await render({ screen: held });
    await up(40);
    await screen(text(lines(12, "b")));
    expect(shown(), "precondition: held").toBe(lines(10));
    expect(chip().textContent?.trim(), "precondition: the newer screen is counted").toBe("Live ↓ · 1 update");
    expect(copied(props)).toBe(lines(10));
    props.show = true;
    flushSync();
    expect(copied(props), "the held screen's input area, once shown").toBe(held.text);
    chip().click();
    flushSync();
    await resized();
    expect(shown(), "precondition: back at the end").toBe(lines(12, "b"));
    expect(copied(props)).toBe(lines(12, "b"));
  });

  test("copy leaves out the hidden input area: every row once shown or at a dialog", async () => {
    const s: Screen = { text: "out\nmore\n───\n❯ draft\n───\nstatus", styled: "", format: "text", chrome: { from: 2, to: 6, draft: "draft" } };
    const { props } = await render({ screen: s });
    expect(copied(props)).toBe("out\nmore");
    props.show = true;
    flushSync();
    expect(copied(props)).toBe(s.text);
    props.show = false;
    props.blocked = true;
    flushSync();
    expect(copied(props)).toBe(s.text);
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

  // narrow gives the viewport a width of `cells` cells of 7 px (jsdom has no layout: the viewport's width without its
  // scrollbar and the measured cell are set by hand, then the resize the viewport's observer hears)
  async function narrow(r: Awaited<ReturnType<typeof render>>, cells: number) {
    const probe = r.target.querySelector<HTMLElement>(".cell-probe");
    expect(probe, "the cell probe").not.toBeNull();
    Object.defineProperty(r.viewport, "clientWidth", { configurable: true, get: () => cells * 7 });
    probe!.getBoundingClientRect = () => ({ width: 70 }) as DOMRect;
    await r.resized();
  }
  const opencode = (): Screen => ({
    text: sample("herdr-opencode-working.txt"), styled: sample("herdr-opencode-working.ansi"), format: "ansi",
    chrome: { from: 33, to: 40, draft: "" },
  });

  test("on a block narrower than the screen, a broken paragraph is drawn joined, its styles and links kept across the join", async () => {
    const r = await render({ screen: opencode(), show: true });
    expect(r.target.querySelector(".row.para"), "precondition: as wide as the screen, rows").toBeNull();
    await narrow(r, 50);
    const block = r.target.querySelector(".screen")!;
    expect(block.hasAttribute("data-reflow")).toBe(true);
    const paras = [...r.target.querySelectorAll<HTMLElement>(".row.para")];
    const prompt = paras.find((p) => p.textContent?.includes("Reply with only this"))!;
    expect(prompt.textContent).toBe(
      "  ┃  Reply with only this, as Markdown: the letters SCL followed by the result of 2+3, then the link " +
        "[probe](https://example.com/sc-probe), then the file path .obor/config.json",
    );
    expect(prompt.style.getPropertyValue("--col"), "its hanging indent: the text column").toBe("5ch");
    expect(prompt.style.backgroundColor, "the band to the edge").toBe("rgb(40, 44, 52)");
    const links = [...prompt.querySelectorAll<HTMLAnchorElement>("a")];
    expect(links.map((a) => [a.textContent, a.getAttribute("href")])).toEqual([["https://example.com/sc-probe", "https://example.com/sc-probe"]]);
    const spanWith = (t: string) => [...prompt.querySelectorAll<HTMLElement>("span")].find((s) => s.textContent?.includes(t))!;
    for (const t of ["Reply with only", "then the file path"]) {
      expect(spanWith(t).style.color, t).toBe("rgb(171, 178, 191)");
      expect(spanWith(t).style.backgroundColor, t).toBe("rgb(33, 37, 43)");
    }
    expect(spanWith("┃").style.color, "the gutter keeps its colour").toBe("rgb(198, 120, 221)");
    // a row that is not text is drawn as the TUI drew it: the input area's box edge (shown), a grid row
    const edge = [...r.target.querySelectorAll<HTMLElement>(".row[data-kind='grid']")].find((e) => e.textContent?.includes("╹▀▀▀"));
    expect(edge, "the box edge, a grid row").toBeDefined();
  });

  // the owner's case: a Claude answer with list items on herdr's 119-column pane, its rules and status rows the input area
  const answer = (): Screen => ({
    text: sample("herdr-claude-answer-list.txt"), styled: sample("herdr-claude-answer-list.ansi"), format: "ansi",
    chrome: { from: 30, to: 35, draft: "" },
  });

  test("reflowed with wrap off: one scroller, and no row wider than the viewport unless it is a grid row", async () => {
    const r = await render({ screen: answer(), show: true, wrap: false });
    await narrow(r, 50);
    expect(r.target.querySelector(".screen")!.hasAttribute("data-reflow"), "precondition: it reflows").toBe(true);
    const sheet = document.head.appendChild(document.createElement("style"));
    try {
      sheet.textContent = ownCSS;
      const scrolling = [...r.target.querySelectorAll<HTMLElement>(".screen *")].filter((el) => {
        const c = getComputedStyle(el);
        return [c.overflow, c.overflowX].some((o) => o === "auto" || o === "scroll");
      });
      expect(scrolling, "the viewport alone scrolls").toEqual([r.viewport]);
      const rows = r.rowEls();
      const kinds = new Set(rows.map((e) => e.getAttribute("data-kind")));
      expect([...kinds].sort(), "precondition: every kind on the screen").toEqual(["blank", "grid", "rule", "text"]);
      for (const e of rows) {
        const c = getComputedStyle(e);
        const pinned = [c.position, c.left, c.width, c.boxSizing];
        if (e.getAttribute("data-kind") === "grid") expect(c.position, `grid row ${e.textContent}`).not.toBe("sticky");
        else expect(pinned, `${e.getAttribute("data-kind")} row ${e.textContent}`).toEqual(["sticky", "0px", "350px", "border-box"]);
      }
      const rule = rows.find((e) => e.getAttribute("data-kind") === "rule")!;
      expect(rule.textContent!.length, "precondition: the rule's glyphs are wider than the viewport").toBeGreaterThan(50);
      expect([getComputedStyle(rule).overflow, getComputedStyle(rule).width], "a rule row adds no width").toEqual(["hidden", "350px"]);
    } finally {
      sheet.remove();
    }
  });

  test("a list item on a narrow block wraps under its own text and joins its continuation (the owner's 119-column case)", async () => {
    const r = await render({ screen: answer(), wrap: false });
    await narrow(r, 50);
    const item = [...r.target.querySelectorAll<HTMLElement>(".row.para")].find((e) => e.textContent?.includes("Links:"));
    expect(item?.textContent).toBe(
      "  - Links: on desktop a link opens a new tab; on a phone it opens a sheet with the URL, Open and Copy, and Cancel closes it.",
    );
    expect(item!.style.getPropertyValue("--col"), "its hanging indent: after the marker").toBe("4ch");
    const sheet = document.head.appendChild(document.createElement("style"));
    try {
      sheet.textContent = ownCSS;
      const c = getComputedStyle(item!);
      expect([c.whiteSpace, c.width], "it wraps at the viewport's width").toEqual(["pre-wrap", "350px"]);
      expect(parseFloat(c.textIndent), "under its text: the first line hangs out by the text column").toBeLessThan(0);
    } finally {
      sheet.remove();
    }
  });

  test("with reflow off, a narrow block draws the screen's rows as the TUI drew them", async () => {
    const r = await render({ screen: opencode(), reflow: false, show: true });
    await narrow(r, 50);
    expect(r.target.querySelector(".row.para")).toBeNull();
    expect(r.target.querySelector(".screen")!.hasAttribute("data-reflow")).toBe(false);
    const want = sample("herdr-opencode-working.txt").replace(/\n+$/, "").split("\n");
    expect(r.rowEls().map((e) => e.textContent).slice(0, want.length)).toEqual(want);
    r.props.reflow = true;
    flushSync();
    expect(r.target.querySelector(".row.para"), "on again: paragraphs").not.toBeNull();
  });

  test("copy with reflow on and a narrow block gives a paragraph as one line: the broken URL whole, its gutter once", async () => {
    const s = opencode();
    expect(s.text, "precondition: the sample breaks the URL over two rows").toContain("[probe](https://\n  ┃  example.com/sc-probe)");
    const r = await render({ screen: s });
    await narrow(r, 50);
    expect(r.target.querySelector(".row.para"), "precondition: it reflows").not.toBeNull();
    const got = copied(r.props).split("\n");
    expect(got).toContain(
      "  ┃  Reply with only this, as Markdown: the letters SCL followed by the result of 2+3, then the link " +
        "[probe](https://example.com/sc-probe), then the file path .obor/config.json",
    );
    expect(got.join("\n")).not.toContain("https://\n");
    expect(got.join("\n"), "the hidden input area is left out").not.toContain("OpenCode Go");
    const rows = s.text.split("\n");
    expect(rows[6].trim(), "precondition: row 6 is a gutter-only row").toBe("┃");
    expect(got[4], "rows 4-5 are line 4").toContain("[probe](https://example.com/sc-probe)");
    expect(got[4].split("┃"), "its gutter once").toHaveLength(2);
    expect(got[5], "a row that stays a row is its row: the gutter-only row after the prompt").toBe(rows[6]);
  });

  test.each([
    ["reflow off on a narrow block", false, 50],
    ["reflow on, a block as wide as the screen", true, 300],
    ["reflow on, the block not measured", true, 0],
  ])("copy gives the rows: %s", async (_, reflow, cells) => {
    const s = opencode();
    const r = await render({ screen: s, reflow });
    if (cells) await narrow(r, cells);
    expect(r.target.querySelector(".row.para"), "precondition: drawn by row").toBeNull();
    expect(copied(r.props)).toBe(s.text.split("\n").slice(0, 33).join("\n"));
  });

  test("a dialog sample on a narrow block: the marked dialog's rows are drawn one each, with the mark; its text rows wrap", async () => {
    const screen: Screen = { text: sample("herdr-claude-dialog.txt"), styled: sample("herdr-claude-dialog.ansi"), format: "ansi" };
    const r = await render({ screen, blocked: true });
    await narrow(r, 50);
    expect(r.target.querySelector(".row.para"), "precondition: it reflows").not.toBeNull();
    const marked = [...r.target.querySelectorAll<HTMLElement>(".row[data-mark]")];
    expect(marked.map((e) => e.textContent)).toEqual(sample("herdr-claude-dialog.txt").split("\n").slice(27, 40));
    const red = marked.find((e) => e.textContent?.startsWith("❯ 1. Red"));
    expect(red?.classList.contains("para"), "the ❯ 1. Red row wraps on its own").toBe(true);
    expect(red!.style.getPropertyValue("--col")).toBe("5ch");
    expect(marked.filter((e) => e.getAttribute("data-kind") === "rule"), "its rules stay rules").toHaveLength(1);
  });

  test("blocked, the mark rules the dialog's rows in the gutter and keeps every row's text as it was; unblocked, none", async () => {
    const { props, shown, rowEls } = await render({ screen: text("out\n\n? Pick\n1. Yes\n2. No"), blocked: true });
    const marked = () => rowEls().map((r) => r.hasAttribute("data-mark"));
    expect(marked()).toEqual([false, false, true, true, true]);
    expect(shown()).toBe("out\n\n? Pick\n1. Yes\n2. No");
    const kept = rowEls();
    props.blocked = false;
    flushSync();
    expect(marked()).toEqual([false, false, false, false, false]);
    expect(rowEls(), "the same rows, unmarked").toEqual(kept);
  });

  test("blocked and scrolled up, the held screen keeps its own dialog's rows marked; the newest takes its own once shown", async () => {
    const held = text(lines(4) + "\n\n? Pick\n1. Yes\n2. No");
    const newer = text(lines(2, "b") + "\n\n? Pick\n1. Yes\n2. No\n3. Maybe");
    const { shown, rowEls, screen, up, chip, resized } = await render({ screen: held, blocked: true });
    const marked = () => rowEls().map((r) => r.hasAttribute("data-mark"));
    expect(marked(), "precondition: the dialog's rows").toEqual([false, false, false, false, false, true, true, true]);
    await up(40);
    await screen(newer);
    expect(shown(), "precondition: held").toBe(held.text);
    expect(marked(), "the held screen's own rows").toEqual([false, false, false, false, false, true, true, true]);
    chip().click();
    flushSync();
    await resized();
    expect(shown(), "precondition: the newest shows").toBe(newer.text);
    expect(marked(), "the newest screen's own rows").toEqual([false, false, false, true, true, true, true]);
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

  describe("links", () => {
    const vt = (styled: string): Screen => ({ text: "", styled, format: "vt" });
    const osc8 = (params: string, uri: string, body: string) => `\x1b]8;${params};${uri}\x1b\\${body}\x1b]8;;\x1b\\`;
    const sheet = () => document.querySelector<HTMLElement>("[data-slot='drawer-content']");
    const sheetButton = (name: string) =>
      [...(sheet()?.querySelectorAll<HTMLElement>("button, a") ?? [])].find((b) => b.textContent?.trim() === name);
    // press is a press and release on el, then its click
    async function press(el: HTMLElement | undefined, name: string) {
      expect(el, name).toBeDefined();
      el!.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, pointerType: "mouse" }));
      el!.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, button: 0, pointerType: "mouse" }));
      el!.click();
      flushSync();
      await settle();
    }
    // prevented records whether the page kept each click from following its link, then keeps jsdom from navigating
    const prevented: boolean[] = [];
    const record = (e: Event) => {
      prevented.push(e.defaultPrevented);
      e.preventDefault();
    };
    beforeAll(() => window.addEventListener("click", record));
    afterEach(() => {
      prevented.length = 0;
    });

    test("on desktop a link run is a link to its URL in a new tab with the URL as its title; a click opens no sheet; file:// stays text", async () => {
      const { target, shown } = await render({
        screen: vt(`see https://example.com/a.\r\n${osc8("", "file:///Users/me/notes.md", "notes.md")} here`),
      });
      expect(shown(), "precondition: both rows drawn").toBe("see https://example.com/a.\nnotes.md here");
      const links = [...target.querySelectorAll<HTMLAnchorElement>(".row a")];
      expect(links).toHaveLength(1);
      const [a] = links;
      expect(a.textContent).toBe("https://example.com/a");
      expect(a.getAttribute("href")).toBe("https://example.com/a");
      expect(a.getAttribute("title")).toBe("https://example.com/a");
      expect(a.getAttribute("target")).toBe("_blank");
      expect(a.getAttribute("rel")).toBe("noopener noreferrer");
      a.click();
      flushSync();
      await settle();
      expect(prevented, "the click follows the link").toEqual([false]);
      expect(sheet()).toBeNull();
      expect(target.querySelector(".row:nth-child(2)")?.textContent, "the file link's text is plain text").toBe("notes.md here");
    });

    test("on a phone a tap opens the sheet with the full URL and outlines the run; Copy writes the URL; Cancel closes it", async () => {
      phone = true;
      const writeText = vi.fn(async () => {});
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
      const { target } = await render({ screen: text("open https://example.com/sc-probe?x=1 now") });
      const a = target.querySelector<HTMLAnchorElement>(".row a");
      expect(a?.textContent, "precondition: the printed URL is a link").toBe("https://example.com/sc-probe?x=1");
      await press(a!, "the link");
      expect(prevented, "the tap does not follow the link").toEqual([true]);
      expect(sheet(), "the sheet").not.toBeNull();
      expect(sheet()!.querySelector("[data-slot='drawer-title']")?.textContent).toBe("Open this link?");
      expect(sheet()!.querySelector("[data-url]")?.textContent).toBe("https://example.com/sc-probe?x=1");
      expect(sheet()!.querySelector("[data-url] .host")?.textContent).toBe("example.com");
      expect(sheet()!.querySelector(".said-kind")?.textContent).toBe("a printed URL");
      expect(a!.hasAttribute("data-tapped"), "the tapped run is outlined").toBe(true);
      const open = sheetButton("Open in a new tab") as HTMLAnchorElement | undefined;
      expect(open?.getAttribute("href")).toBe("https://example.com/sc-probe?x=1");
      expect(open?.getAttribute("target")).toBe("_blank");
      expect(open?.getAttribute("rel")).toBe("noopener noreferrer");
      await press(sheetButton("Copy link"), "Copy link");
      expect(writeText).toHaveBeenCalledWith("https://example.com/sc-probe?x=1");
      expect(sheetButton("Copied"), "Copy says it copied").toBeDefined();
      await press(sheetButton("Cancel"), "Cancel");
      expect(sheet()).toBeNull();
      expect(a!.hasAttribute("data-tapped")).toBe(false);
    });

    test("an OSC 8 link whose text differs from its URL shows both in the sheet, the link's whole text, as a terminal link", async () => {
      phone = true;
      const { target } = await render({
        screen: vt(`read ${osc8("id=d", "https://example.com/docs", "the \x1b[1mdocs\x1b[22m")} first`),
      });
      const links = [...target.querySelectorAll<HTMLAnchorElement>(".row a")];
      expect(links.map((l) => l.textContent), "precondition: the link is two runs").toEqual(["the ", "docs"]);
      await press(links[1], "the link's bold run");
      expect(sheet()!.querySelector(".said-text")?.textContent).toBe("the docs");
      expect(sheet()!.querySelector(".said-kind")?.textContent).toBe("a terminal link");
      expect(sheet()!.querySelector("[data-url]")?.textContent).toBe("https://example.com/docs");
    });

    test("a tap while scrolled up keeps the hold: the view stays put and new screens are counted, with the sheet open and after it closes", async () => {
      phone = true;
      const rowsWith = (tag: string) => lines(10, tag).replace(`${tag}2`, `${tag}2 https://example.com/x`);
      const { viewport, shown, screen, up, chip, target } = await render({ screen: text(rowsWith("l")) });
      await up(40);
      await press(target.querySelector<HTMLElement>(".row a")!, "the link");
      expect(sheet(), "precondition: the sheet is open").not.toBeNull();
      await screen(text(rowsWith("b")));
      expect(shown()).toBe(rowsWith("l"));
      expect(viewport.scrollTop).toBe(40);
      expect(chip().textContent?.trim()).toBe("Live ↓ · 1 update");
      await press(sheetButton("Cancel"), "Cancel");
      expect(sheet(), "precondition: the sheet is closed").toBeNull();
      await screen(text(rowsWith("c")));
      expect(shown()).toBe(rowsWith("l"));
      expect(viewport.scrollTop).toBe(40);
      expect(chip().textContent?.trim()).toBe("Live ↓ · 2 updates");
    });
  });

  describe("the input area", () => {
    // herdr's Claude with a draft in its box: its rule, the ❯ row, the closing rule and two status rows are rows 35-39
    const draft = (over: Partial<Screen> = {}): Screen => ({
      text: sample("herdr-claude-draft-1.txt"), styled: sample("herdr-claude-draft-1.ansi"), format: "ansi",
      chrome: { from: 35, to: 40, draft: "SCD draft one" }, ...over,
    });
    const textRows = (s: Screen) => s.text.replace(/\n+$/, "").split("\n").map((r) => r.replace(/ +$/, ""));
    const drawnRows = (r: Awaited<ReturnType<typeof render>>) => {
      const got = r.rowEls().map((e) => e.textContent);
      while (got.length && got[got.length - 1] === "") got.pop();
      return got;
    };
    const bar = (t: Element) => t.querySelector<HTMLElement>(".screen > .foot");
    const show = (t: Element) => [...t.querySelectorAll<HTMLButtonElement>(".foot button")].find((b) => b.textContent?.trim() === "Show");

    test("a sample with chrome draws its rows above the input area and, in its place, the foot bar with Show", async () => {
      const r = await render({ screen: draft({ chrome: { from: 35, to: 40, draft: "" } }) });
      expect(textRows(draft())[36], "precondition: row 36 is the box's ❯ row").toMatch(/^❯.SCD draft one$/);
      expect(drawnRows(r)).toEqual(textRows(draft()).slice(0, 35));
      expect(r.target.textContent, "no input box row drawn").not.toContain("SCD draft one");
      expect(bar(r.target)?.querySelector(".foot-text")?.textContent).toBe("its input box and status rows · hidden");
      expect(bar(r.target)?.hasAttribute("data-draft")).toBe(false);
      expect(show(r.target), "Show").toBeDefined();
    });

    test("with a draft the bar quotes it on one line, a long one cut with an ellipsis", async () => {
      const long = "Run the tests and then commit the result to the branch, then post a line to the lead about it";
      const r = await render({ screen: draft() });
      expect(bar(r.target)?.hasAttribute("data-draft")).toBe(true);
      expect(bar(r.target)?.querySelector(".foot-text")?.textContent).toBe("its input box: “SCD draft one” ·");
      await r.screen(draft({ text: sample("herdr-claude-draft-1.txt").replace("SCD draft one", long), chrome: { from: 35, to: 40, draft: long } }));
      const quoted = bar(r.target)?.querySelector<HTMLElement>(".draft");
      expect(quoted?.textContent).toBe(long);
      // jsdom loads no css: the component's own rules go in by hand (:global() unwrapped, @media blocks dropped)
      const own = ownCSS;
      const sheet = document.head.appendChild(document.createElement("style"));
      try {
        expect(getComputedStyle(quoted!).textOverflow, "precondition: no rule yet").not.toBe("ellipsis");
        sheet.textContent = own;
        const q = getComputedStyle(quoted!);
        expect([q.textOverflow, q.overflow, q.whiteSpace]).toEqual(["ellipsis", "hidden", "nowrap"]);
        expect(getComputedStyle(bar(r.target)!).height, "the 28 px bar").toBe("28px");
        expect(getComputedStyle(bar(r.target)!.querySelector(".foot-text")!).whiteSpace, "one line").toBe("nowrap");
      } finally {
        sheet.remove();
      }
    });

    const hide = (t: Element) => [...t.querySelectorAll<HTMLButtonElement>(".foot button")].find((b) => b.textContent?.trim() === "Hide");
    const click = async (b: HTMLElement | undefined) => {
      expect(b, "the bar's button").toBeDefined();
      b!.click();
      flushSync();
      await settle();
    };

    test("Show draws the input area's rows and the bar reads shown with Hide; Hide hides them and the bar is Show again", async () => {
      const r = await render({ screen: draft(), show: false });
      expect(drawnRows(r), "precondition: hidden").toHaveLength(35);
      expect(hide(r.target), "precondition: no Hide while hidden").toBeUndefined();
      await click(show(r.target));
      expect(r.props.show).toBe(true);
      expect(drawnRows(r)).toEqual(textRows(draft()));
      expect(bar(r.target)?.querySelector(".foot-text")?.textContent).toBe("its input box · shown");
      expect(show(r.target), "no Show while shown").toBeUndefined();
      await click(hide(r.target));
      expect(r.props.show).toBe(false);
      expect(drawnRows(r)).toHaveLength(35);
      expect(bar(r.target)?.querySelector(".foot-text")?.textContent).toBe("its input box: “SCD draft one” ·");
      expect(show(r.target), "Show again").toBeDefined();
    });

    test("shown by the ⋯ menu's switch (show set from outside), the bar reads shown and Hide hides the area", async () => {
      const r = await render({ screen: draft(), show: false });
      expect(bar(r.target)?.hasAttribute("data-shown"), "precondition: hidden").toBe(false);
      r.props.show = true;
      flushSync();
      await settle();
      expect(drawnRows(r)).toEqual(textRows(draft()));
      expect(bar(r.target)?.querySelector(".foot-text")?.textContent).toBe("its input box · shown");
      await click(hide(r.target));
      expect(r.props.show).toBe(false);
      expect(drawnRows(r)).toHaveLength(35);
      expect(bar(r.target)?.hasAttribute("data-shown")).toBe(false);
    });

    test("blocked draws every row, whatever chrome says, with no bar, shown by the owner's choice or not", async () => {
      const r = await render({ screen: draft(), blocked: true, show: true });
      expect(drawnRows(r)).toEqual(textRows(draft()));
      expect(bar(r.target)).toBeNull();
      r.props.show = false;
      flushSync();
      expect(bar(r.target)).toBeNull();
      r.props.blocked = false;
      flushSync();
      expect(drawnRows(r), "the dialog ended: hidden again").toHaveLength(35);
      expect(bar(r.target)).not.toBeNull();
    });

    test("no chrome: every row, no bar", async () => {
      const r = await render({ screen: draft({ chrome: undefined }) });
      expect(drawnRows(r)).toEqual(textRows(draft()));
      expect(bar(r.target)).toBeNull();
    });

    test("held, a change only in the hidden rows adds no update; a change in the drawn rows adds one", async () => {
      const at = (status: string, out = "") => {
        const t = sample("herdr-claude-draft-1.txt").replace("auto mode on", status).replace("● high", out || "● high");
        return draft({ text: t, styled: "", format: "text" });
      };
      const r = await render({ screen: at("auto mode on") });
      await r.up(40);
      expect(r.chip().hasAttribute("data-visible"), "precondition: held").toBe(true);
      await r.screen(at("auto mode off"));
      await r.screen(at("auto mode tick"));
      expect(r.target.textContent, "precondition: the status row is hidden").not.toContain("auto mode");
      expect(r.chip().textContent?.trim()).toBe("Live ↓");
      await r.screen(at("auto mode tick", "● low"));
      expect(r.chip().textContent?.trim()).toBe("Live ↓ · 1 update");
      expect(drawnRows(r)[34], "still held").toContain("● high");
    });

    test("held, the same text again with chrome: its input rows wrap each on its own, the bar comes, no update counted", async () => {
      const r = await render({ screen: draft({ chrome: undefined }), show: true });
      await narrow(r, 50);
      const paraWith = (t: string) => [...r.target.querySelectorAll<HTMLElement>(".row.para")].find((p) => p.textContent?.includes(t));
      const rowsOf = (s: Screen) => s.text.split("\n").map((t) => t.replace(/ +$/, ""));
      expect(paraWith("SCD draft one"), "precondition: no chrome, the ❯ row is drawn as a paragraph").toBeDefined();
      await r.up(40);
      expect(r.chip().hasAttribute("data-visible"), "precondition: held").toBe(true);
      await r.screen(draft());
      expect(paraWith("SCD draft one")?.textContent, "the ❯ row: a paragraph of its own row").toBe(rowsOf(draft())[36]);
      expect(paraWith("auto mode on")?.textContent, "the status row: a paragraph of its own row").toBe(rowsOf(draft())[39]);
      expect(r.chip().textContent?.trim(), "no update counted").toBe("Live ↓");
      r.props.show = false;
      flushSync();
      expect(bar(r.target), "hidden again: the bar, from the new chrome").not.toBeNull();
    });

    test("held, chrome removed with the text unchanged: every row is drawn, no bar, no update counted", async () => {
      const r = await render({ screen: draft() });
      await r.up(40);
      expect(r.chip().hasAttribute("data-visible"), "precondition: held").toBe(true);
      expect(drawnRows(r), "precondition: the input area hidden").toHaveLength(35);
      await r.screen(draft({ chrome: undefined }));
      expect(drawnRows(r)).toEqual(textRows(draft()));
      expect(bar(r.target)).toBeNull();
      expect(r.chip().textContent?.trim(), "no update counted").toBe("Live ↓");
    });
  });
});
