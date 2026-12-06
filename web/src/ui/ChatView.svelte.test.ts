import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { applyMessage, applyPage, emptyChat, type Chat } from "../client/chat";
import type { MessageRow } from "../client/types";
import ChatView from "./ChatView.svelte";
import { browserScroll } from "./testkit";

// ChatView on ui-sdk's scroll area, in jsdom: rows by role, tool calls folded with their results, the hold while the
// reader is scrolled up (counting the rows that came on the Live chip), the page back at the top and the blocked line.
// jsdom has no layout: each row is 40 px of a 100 px tall viewport, a scroll moves scrollTop and fires the scroll event,
// and the resize observer the scroll area follows the content with is fired by hand. Reduced motion is on.

const observers = new Set<{ cb: ResizeObserverCallback; els: Element[] }>();

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = vi.fn();
  window.scrollTo = vi.fn() as unknown as Window["scrollTo"];
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  Element.prototype.scrollTo = function (this: Element, o?: ScrollToOptions | number) {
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
});

const AT = 1_765_000_000;
const msg = (off: number, role: string, text: string, more: Partial<MessageRow> = {}): MessageRow => ({ role, text, off, at: AT, ...more });

// chatOf is a chat whose stream said end and whose page back read rows from start.
function chatOf(rows: MessageRow[], start = 0, end = 1000): Chat {
  const c = applyMessage(emptyChat(), { agent: "pj-lead", session: "s1", messages: [], end });
  return applyPage(c, { session: "s1", messages: rows, start, end }, c.gen);
}

async function render(init: { chat: Chat; blocked?: boolean }) {
  const more = vi.fn(async () => {});
  const answer = vi.fn();
  const props = $state({ project: "pj", label: "Chat of pj-lead", more, answer, blocked: false, ...init });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(ChatView, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const viewport = target.querySelector<HTMLElement>("[data-slot='scroll-area-viewport']")!;
  expect(viewport, "the scroll area's viewport").not.toBeNull();
  const items = () => [...target.querySelectorAll<HTMLElement>(".rows > li")];
  Object.defineProperty(viewport, "scrollHeight", { configurable: true, get: () => 40 * Math.max(1, items().length) });
  Object.defineProperty(viewport, "clientHeight", { configurable: true, get: () => 100 });
  const resized = async () => {
    for (const o of observers) o.cb(o.els.map((t) => ({ target: t }) as ResizeObserverEntry), o as unknown as ResizeObserver);
    await settle();
  };
  await resized();
  // before the heights above were set, jsdom's viewport measured 0 and read as one the rows do not fill
  more.mockClear();
  async function up(top: number) {
    viewport.dispatchEvent(new WheelEvent("wheel", { deltaY: -120, bubbles: true }));
    viewport.scrollTop = top;
    viewport.dispatchEvent(new Event("scroll"));
    await settle();
  }
  async function append(rows: MessageRow[], end: number) {
    props.chat = applyMessage(props.chat, { agent: "pj-lead", session: "s1", messages: rows, end });
    flushSync();
    await resized();
  }
  const chip = () => target.querySelector<HTMLButtonElement>(".chat-end")!;
  return { target, viewport, props, items, up, append, chip, more, answer, resized };
}

describe("ChatView", () => {
  test("rows render by role: the owner's as bubbles, the assistant's as markdown, times muted, in a named region", async () => {
    const { target, viewport, items } = await render({ chat: chatOf([msg(0, "user", "fix **the** build"), msg(100, "assistant", "Done: **green** on T-12.")]) });
    expect(viewport.getAttribute("role")).toBe("region");
    expect(viewport.getAttribute("aria-label")).toBe("Chat of pj-lead");
    expect(items().map((i) => i.dataset.role)).toEqual(["user", "assistant"]);
    const [user, assistant] = items();
    expect(user.querySelector(".text")?.textContent, "the owner's text as typed").toBe("fix **the** build");
    expect(assistant.querySelector(".prose strong")?.textContent, "the assistant's markdown").toBe("green");
    expect(assistant.querySelector(".prose a")?.getAttribute("href"), "a task id is linked").toBe("#/t/pj/T-12");
    const time = user.querySelector("time.at");
    expect(time?.getAttribute("datetime")).toBe(new Date(AT * 1000).toISOString());
    expect(target.querySelector(".top")?.textContent?.trim(), "the rows start at the file's first").toBe("Start of the session");
  });

  test("a tool call and its result fold into one line (name, failed mark) that opens to their text, cut marked", async () => {
    const { target, items } = await render({ chat: chatOf([
      msg(0, "tool", "go test ./...", { id: "t1", name: "Bash" }),
      msg(50, "assistant", "running the tests"),
      msg(100, "result", "FAIL internal/x", { id: "t1", error: true, cut: true }),
      msg(200, "tool", "README.md", { id: "t2", name: "Read" }),
    ]) });
    expect(items().map((i) => i.dataset.role), "the result is folded into its call's line").toEqual(["tool", "assistant", "tool"]);
    const [bash, , read] = items();
    expect(bash.querySelector(".name")?.textContent).toBe("Bash");
    expect(bash.querySelector(".mark")?.textContent, "the failed mark").toBe("failed");
    expect(read.querySelector(".mark"), "no mark on a call that did not fail").toBeNull();
    expect(read.textContent).toContain("no result yet");
    expect(bash.querySelector(".io"), "folded: no text shown").toBeNull();
    bash.querySelector<HTMLButtonElement>(".fold-head")!.click();
    await settle();
    expect([...bash.querySelectorAll(".io")].map((p) => p.textContent)).toEqual(["go test ./...", "FAIL internal/x"]);
    expect(bash.textContent).toContain("cut: the output is longer than shown");
    expect(target.querySelectorAll(".io").length, "only the opened line shows text").toBe(2);
  });

  test("scrolled up it holds: new rows add at the end, the Live chip counts them, and the end follows again", async () => {
    const rows = Array.from({ length: 6 }, (_, i) => msg(i * 10, "assistant", `line ${i}`));
    const { viewport, items, up, append, chip } = await render({ chat: chatOf(rows, 0, 60) });
    expect(viewport.scrollTop, "precondition: it starts at the end").toBe(140);
    await append([msg(60, "assistant", "while at the end")], 70);
    expect(chip().textContent, "following: nothing counted").toBe("Live ↓");
    await up(60);
    await append([msg(70, "user", "a"), msg(80, "assistant", "b")], 90);
    expect(items().length, "the rows are added").toBe(9);
    expect(viewport.scrollTop, "held: the view stays").toBe(60);
    expect(chip().textContent).toBe("Live ↓ · 2 new");
    expect(chip().hasAttribute("data-visible")).toBe(true);
    chip().click();
    await settle();
    expect(viewport.scrollTop, "the chip returns to the end").toBe(260);
    expect(chip().textContent).toBe("Live ↓");
  });

  // Following on a browser's scroll position (testkit's browserScroll): an opened tool call's text is 60 px more, the
  // blocked line takes 30 px off the viewport, and a shrink clamps scrollTop with a scroll event no gesture came with.
  describe("following", () => {
    async function browser(rows: MessageRow[], client: () => number = () => 100) {
      const r = await render({ chat: chatOf(rows, 0, rows.length * 10) });
      const b = browserScroll(r.viewport, () => 40 * r.items().length + 60 * r.target.querySelectorAll(".io").length, client);
      const relayout = async () => {
        flushSync();
        b.clamp();
        await r.resized();
      };
      const at = (what: string) => {
        expect(r.viewport.scrollTop, `${what}: at the end`).toBe(r.viewport.scrollHeight - r.viewport.clientHeight);
        expect(r.chip().hasAttribute("data-visible"), `${what}: no chip`).toBe(false);
        expect(r.chip().textContent, `${what}: nothing counted`).toBe("Live ↓");
      };
      return { ...r, relayout, at };
    }
    const lines = (from: number, n: number) => Array.from({ length: n }, (_, i) => msg((from + i) * 10, "assistant", `line ${from + i}`));

    test("rows added, a tool call's text opened and closed, the blocked line shown and gone: at the end, each row shown", async () => {
      const r = await browser([...lines(0, 5), msg(50, "tool", "go test ./...", { id: "t1", name: "Bash" })], () => (r.props.blocked ? 70 : 100));
      r.at("precondition");
      await r.append(lines(6, 2), 80);
      expect(r.items()).toHaveLength(8);
      r.at("rows added");
      const fold = r.items()[5].querySelector<HTMLButtonElement>(".fold-head")!;
      fold.click();
      await r.relayout();
      expect(r.target.querySelector(".io"), "precondition: opened").not.toBeNull();
      r.at("opened");
      fold.click();
      await r.relayout();
      expect(r.target.querySelector(".io"), "precondition: closed").toBeNull();
      r.at("closed");
      r.props.blocked = true;
      await r.relayout();
      r.at("the blocked line shown");
      r.props.blocked = false;
      await r.relayout();
      r.at("the blocked line gone");
      await r.append(lines(8, 1), 90);
      expect(r.items().at(-1)?.textContent).toContain("line 8");
      r.at("a row after");
    });

    test("a sideways swipe keeps it following", async () => {
      const r = await browser(lines(0, 6));
      r.at("precondition");
      r.viewport.dispatchEvent(new WheelEvent("wheel", { deltaX: 40, deltaY: -2, bubbles: true }));
      r.viewport.dispatchEvent(new Event("scroll"));
      await settle();
      await r.append(lines(6, 1), 70);
      r.at("a row");
      await r.append(lines(7, 2), 90);
      expect(r.items()).toHaveLength(9);
      r.at("two rows");
    });

    test("the viewport resized shorter, then taller: it follows", async () => {
      let client = 100;
      const r = await browser(lines(0, 6), () => client);
      r.at("precondition");
      client = 60;
      await r.relayout();
      r.at("shorter");
      client = 180;
      await r.relayout();
      r.at("taller");
      await r.append(lines(6, 1), 70);
      r.at("a row");
    });
  });

  test("reaching the top asks for the page before; the rows read back keep the view in place; none past the file's first", async () => {
    const rows = Array.from({ length: 5 }, (_, i) => msg(500 + i * 10, "assistant", `line ${i}`));
    const { props, viewport, items, up, more, resized } = await render({ chat: chatOf(rows, 500, 550) });
    expect(more, "precondition: the rows fill the view, nothing asked").not.toHaveBeenCalled();
    await up(100);
    expect(more).not.toHaveBeenCalled();
    await up(0);
    expect(more, "the top asks the page before").toHaveBeenCalledTimes(1);
    props.chat = applyPage(props.chat, { session: "s1", messages: [msg(0, "user", "first"), msg(100, "assistant", "second")], start: 0, end: 500 }, props.chat.gen);
    flushSync();
    await resized();
    expect(items()[0].textContent).toContain("first");
    expect(viewport.scrollTop, "the rows on view stay where they were: two rows' height down").toBe(80);
    more.mockClear();
    await up(0);
    expect(more, "start 0: nothing before it").not.toHaveBeenCalled();
  });

  test("rows that do not fill the view ask for the page before without a scroll", async () => {
    const { append, more } = await render({ chat: chatOf([msg(500, "assistant", "only line")], 500, 510) });
    expect(more, "precondition: nothing asked yet").not.toHaveBeenCalled();
    await append([msg(510, "assistant", "another")], 520);
    expect(more).toHaveBeenCalledTimes(1);
  });

  test("a session that starts with an empty transcript shows no loading: no messages yet, then the start marker over the rows that come", async () => {
    const empty = applyMessage(emptyChat(), { agent: "pj-lead", session: "s1", messages: [], end: 0 });
    const { target, items, append, more } = await render({ chat: empty });
    expect(target.querySelector(".empty")?.textContent, "the empty history is complete").toBe("No messages yet.");
    await append([msg(0, "user", "hello"), msg(30, "assistant", "hi")], 60);
    expect(items().map((i) => i.dataset.role), "the rows arrived").toEqual(["user", "assistant"]);
    expect(target.querySelector(".empty"), "no loading… or empty line once rows arrive").toBeNull();
    expect(target.querySelector(".top")?.textContent?.trim(), "the start marker over the rows").toBe("Start of the session");
    expect(more, "nothing to page back from offset 0").not.toHaveBeenCalled();
  });

  test("while blocked a line says it waits at a dialog and takes the owner to the Screen; Chat answers nothing itself", async () => {
    const { target, props, answer } = await render({ chat: chatOf([msg(0, "assistant", "may I run it?")]) });
    const line = () => [...target.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Waiting at a dialog — answer it");
    expect(line(), "precondition: no line while not blocked").toBeUndefined();
    props.blocked = true;
    flushSync();
    await settle();
    expect(line()).toBeDefined();
    line()!.click();
    expect(answer).toHaveBeenCalledTimes(1);
    expect(target.querySelector("[data-slot='answer-panel'], .answer"), "no answer control in Chat").toBeNull();
  });
});
