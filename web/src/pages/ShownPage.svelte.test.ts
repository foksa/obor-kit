import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import type { Shown } from "../client/types";
import { FRAME_POLICY } from "../lib/shown";
import { button, buttons, json, stubBrowser, withCSS } from "../ui/testkit";
import ShownPage from "./ShownPage.svelte";

// One shown page in jsdom on a stubbed obor web that answers its reads from `web` and keeps every request. The clock is
// the test's: poll is the page's next read of the list. jsdom loads no image: a made Image draws or fails as `draws` says
// (of several, the ones whose number is in `broken` fail).

const POLL_MS = 5000;
let web: { list: Shown[] | null; texts: Record<string, string>; writes: number; asks: string[] };
let draws: boolean;
let broken: number[];
let loads: string[]; // every address an Image was given
let visibility: DocumentVisibilityState;
let copied: string[];

beforeAll(() => stubBrowser());
beforeEach(() => {
  vi.useFakeTimers();
  web = { list: [], texts: {}, writes: 200, asks: [] };
  draws = true;
  broken = [];
  loads = [];
  visibility = "visible";
  copied = [];
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility });
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (t: string) => void copied.push(t) } });
  vi.stubGlobal("Image", class {
    onload?: () => void;
    onerror?: () => void;
    naturalWidth = 640;
    naturalHeight = 480;
    set src(s: string) { loads.push(s); const ok = draws && !broken.includes(Number(/&n=(\d+)/.exec(s)?.[1])); setTimeout(() => (ok ? this.onload : this.onerror)?.(), 0); }
  });
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
    const u = new URL(url, "http://x");
    const q = u.searchParams;
    if (init.method === "POST") {
      web.asks.push(`${u.pathname} ${init.body}`);
      return web.writes === 200 ? json(200, {}) : json(web.writes, { error: "disk full" });
    }
    if (u.pathname === "/api/shown") return web.list ? json(200, web.list) : json(500, { error: "no store" });
    if (u.pathname === "/api/docs") return json(200, { docs: [] });
    if (u.pathname === "/api/projects") return json(200, []);
    web.asks.push(`${init.method ?? "GET"} ${u.pathname} ${q.get("id")}@${q.get("rev")}`);
    if (u.pathname === "/api/shown/image") return new Response(null, { status: web.texts.image === "gone" ? 500 : 200 });
    const text = web.texts[q.get("rev")!];
    return text === undefined ? json(500, { error: "cannot read it" }) : json(200, { rev: Number(q.get("rev")), text });
  }));
});

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, "visibilityState");
  Reflect.deleteProperty(navigator, "clipboard");
  location.hash = "";
});

const shown = (over: Partial<Shown> = {}): Shown => ({
  id: "k7m2", kind: "text", title: "A page", path: "/w/pj/a.ts", agent: "pj-l1", task: "T-09", shown: 1000, updated: 1000, rev: 1,
  seen_rev: 0, bytes: 2048, stays: 0, ...over,
});

// pass lets ms go by, then what that led to: a read, the effect of its answer, the image that effect loads.
async function pass(ms = 0) {
  for (const step of [ms, 1, 1]) {
    flushSync();
    await vi.advanceTimersByTimeAsync(step);
  }
  flushSync();
}
const poll = () => pass(POLL_MS);

async function open(ontitle?: (t: string) => void) {
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(ShownPage, { target, props: { project: "pj", id: "k7m2", ontitle } });
  cleanup = () => { unmount(c); target.remove(); };
  await pass();
  return target;
}

const tap = async (el: HTMLElement | undefined, name: string) => {
  expect(el, name).toBeDefined();
  el!.click();
  await pass();
};
const asked = (what: string) => web.asks.filter((a) => a.includes(what));
const text = (t: Element, q: string) => t.querySelector(q)?.textContent?.replace(/\s+/g, " ").trim();

describe("the body by kind", () => {
  test("the header names the agent, the task and the size; hostile words of a title, a path and a text stay text", async () => {
    const evil = `<img src=x onerror="alert(1)"><script>1</script>`;
    web.list = [shown({ title: evil, path: `/w/pj/${evil}.ts` })];
    web.texts = { 1: evil + "\nsecond\n" };
    const titles: string[] = [];
    const t = await open((x) => titles.push(x));
    expect(text(t, "h1")).toBe(evil);
    expect(t.querySelector("pre.body")!.textContent).toBe(evil + "\nsecond\n");
    expect(t.textContent).toContain(`/w/pj/${evil}.ts`);
    expect(t.querySelectorAll("img, script"), "nothing of it became an element").toHaveLength(0);
    expect(text(t, ".meta")).toMatch(/code shown by pj-l1 for T-09 .*2 lines · 2 KB/);
    expect(titles, "the crumbs get it").toEqual([evil]);
  });

  test("code has line numbers and starts unwrapped; Wrap lines drops them; a log starts wrapped; Copy text copies the file", async () => {
    web.list = [shown()];
    web.texts = { 1: "one\ntwo\n" };
    const t = await open();
    expect(t.querySelector("pre.nums")?.textContent).toBe("1\n2");
    await tap(button(t, "Copy text"), "Copy text");
    expect(copied).toEqual(["one\ntwo\n"]);
    await tap(button(t, "Wrap lines"), "Wrap lines");
    expect(t.querySelector("pre.nums")).toBeNull();
    cleanup!();
    web.list = [shown({ path: "/w/pj/serve.log" })];
    const log = await open();
    expect(log.querySelector("pre.body"), "precondition: the log is drawn").not.toBeNull();
    expect(log.querySelector("pre.nums")).toBeNull();
  });

  test("markdown goes through md: raw HTML is text, the title's heading is cut, two headings make On this page", async () => {
    web.list = [shown({ kind: "markdown", title: "The title", path: "/w/pj/a.md" })];
    web.texts = { 1: "# The title\r\n\r\n<script>1</script>\r\n\r\n## One\r\n\r\ntext\r\n\r\n## Two\r\n" };
    const t = await open();
    const prose = t.querySelector(".prose")!;
    expect(prose.textContent).toContain("<script>1</script>");
    expect(prose.querySelector("script")).toBeNull();
    expect([...prose.querySelectorAll("h1, h2, h3")].map((h) => h.textContent?.trim())).toEqual(["One", "Two"]);
    expect(text(t, "aside[aria-label='On this page'] h2")).toBe("On this page · 2");
    expect(button(t, "Sections · 2")).toBeDefined();
  });

  test("an image is an <img> at its revision, an SVG too, with its pixels in the header", async () => {
    web.list = [shown({ kind: "image", path: "/w/pj/a.svg", rev: 3 })];
    const t = await open();
    const img = t.querySelector<HTMLImageElement>(".box img")!;
    expect(img.getAttribute("src")).toBe("/api/shown/image?project=pj&id=k7m2&rev=3");
    expect(img.alt).toBe("A page");
    expect(t.querySelectorAll(".box svg, object, embed, iframe")).toHaveLength(0);
    expect(text(t, ".meta")).toContain("640 × 480 · 2 KB");
  });

  test("HTML runs only in a frame sandboxed to scripts, its policy first, under a bar outside it that names the agent", async () => {
    const page = `<!doctype html><title>x</title><script>top.x = 1</script>`;
    web.list = [shown({ kind: "html", path: "/w/pj/a.html" })];
    web.texts = { 1: page };
    const t = await open();
    const frame = t.querySelector("iframe")!;
    expect(frame.getAttribute("sandbox")).toBe("allow-scripts");
    expect(frame.getAttribute("srcdoc")).toBe(`<meta http-equiv="Content-Security-Policy" content="${FRAME_POLICY}">${page}`);
    expect(frame.hasAttribute("src")).toBe(false);
    expect(t.querySelectorAll("script")).toHaveLength(0);
    expect(text(t, ".sframe .bar")).toBe("Page made by pj-l1 not part of obor web · no network");
    window.dispatchEvent(new MessageEvent("message", { data: { type: "delete" }, source: frame.contentWindow }));
    await pass();
    expect(asked("/delete"), "a message from it does nothing").toEqual([]);
  });

  test("a page the owner's own shell showed names no agent", async () => {
    web.list = [shown({ kind: "html", path: "/w/pj/a.html", agent: "", task: "" })];
    web.texts = { 1: "x" };
    const t = await open();
    expect(text(t, ".sframe .bar")).toContain("Page shown with obor show");
    expect(t.textContent).not.toContain("shown by");
  });
});

describe("a page of several images", () => {
  const several = (...paths: string[]) => shown({
    kind: "images", title: "Title screens", path: "", images: paths.map((path) => ({ type: "image/png", path, bytes: 512 })),
  });
  const labels = (t: Element) => [...t.querySelectorAll("figcaption")].map((c) => [...c.children].map((e) => e.textContent).join(" "));

  test("all of them in the order given, each under its letter and name, with no control but Copy link and Delete", async () => {
    web.list = [several("/w/pj/b.png", "/w/pj/one/a.png", "/w/pj/two/a.png")];
    const t = await open();
    expect(labels(t)).toEqual(["A b.png", "B one/a.png", "C two/a.png"]);
    expect([...t.querySelectorAll("figure img")].map((i) => i.getAttribute("src"))).toEqual(
      [1, 2, 3].map((n) => `/api/shown/image?project=pj&id=k7m2&rev=1&n=${n}`));
    expect([...t.querySelectorAll("figure img")].map((i) => i.getAttribute("width")), "its own size, no larger").toEqual(["640", "640", "640"]);
    expect(text(t, ".meta")).toMatch(/^3 images shown by pj-l1 for T-09 .*2 KB$/);
    expect([...t.querySelectorAll("button")].map((b) => b.textContent?.trim())).toEqual(["Copy link", "Delete"]);
    expect(t.querySelectorAll("[role=radio]")).toHaveLength(0);
    await poll();
    expect(asked("/seen"), "opened once").toEqual([`/api/shown/seen {"project":"pj","id":"k7m2","rev":1}`]);
    expect(asked("/text")).toEqual([]);
    expect(loads, "the list's next read loads none of them again").toHaveLength(3);
  });

  test("one that does not draw says so in its own place, with its path; the others are there and the page is opened", async () => {
    broken = [1];
    web.list = [several("/w/pj/a.png", "/w/pj/b.png")];
    const t = await open();
    const [a, b] = t.querySelectorAll("figure");
    expect(text(a, ".state strong")).toBe("This browser cannot draw this image.");
    expect(a.querySelector("img")).toBeNull();
    await tap(button(t, "Copy path"), "Copy path");
    expect(copied).toEqual(["/w/pj/a.png"]);
    expect(b.querySelector("img")).not.toBeNull();
    expect(b.querySelector(".state")).toBeNull();
    expect(labels(t)).toEqual(["A a.png", "B b.png"]);
    expect(asked("/seen")).toHaveLength(1);
  });

  test("one that obor web did not answer for is tried again alone; a page with none drawn is not opened", async () => {
    draws = false;
    web.texts = { image: "gone" };
    web.list = [several("/w/pj/a.png", "/w/pj/b.png")];
    const t = await open();
    expect([...t.querySelectorAll("figure .failed")].map((p) => p.textContent)).toEqual(Array(2).fill("Could not load this image; trying again."));
    expect(asked("/seen")).toEqual([]);
    draws = true;
    broken = [2];
    await poll();
    expect([...t.querySelectorAll("figure")].map((f) => !!f.querySelector("img"))).toEqual([true, false]);
    expect(asked("/seen")).toHaveLength(1);
  });
});

describe("an image opened large", () => {
  // jsdom lays nothing out: the page draws the 640 x 480 image `onPage` px wide, the viewer's stage is `stage` px wide and
  // 1000 high, and the viewer's image is 640 px wide at full size and as wide as it fits otherwise.
  let onPage: number;
  let stage: number;
  let uncss: () => void;
  const rect = (width: number, height: number) => ({ x: 0, y: 0, left: 0, top: 0, right: width, bottom: height, width, height }) as DOMRect;
  beforeEach(() => {
    onPage = 200;
    stage = 400;
    uncss = withCSS("[popover] { display: block !important }"); // jsdom keeps an open one hidden, and so out of the focus's reach
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
      if (this.matches(".shown-zoom")) return rect(onPage, onPage * 0.75);
      if (this.matches(".stage img")) { const w = this.matches(".full") ? 640 : Math.min(640, stage); return rect(w, w * 0.75); }
      return this.matches(".stage") ? rect(stage, 1000) : rect(0, 0);
    });
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(function (this: HTMLElement) { return this.matches(".stage") ? stage : 0; });
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (this: HTMLElement) { return this.matches(".stage") ? 1000 : 0; });
    vi.spyOn(Element.prototype, "clientWidth", "get").mockImplementation(function (this: Element) { return this.matches(".stage") ? stage : 0; });
    vi.spyOn(Element.prototype, "clientHeight", "get").mockImplementation(function (this: Element) { return this.matches(".stage") ? 1000 : 0; });
    Element.prototype.setPointerCapture = () => {};
  });
  afterEach(() => {
    vi.restoreAllMocks();
    uncss();
    Reflect.deleteProperty(Element.prototype, "setPointerCapture");
  });

  const one = (over: Partial<Shown> = {}) => shown({ kind: "image", title: "Title screen", path: "/w/pj/a.png", ...over });
  const pageImg = (t: Element) => t.querySelector<HTMLImageElement>("img.shown-zoom")!;
  const viewer = () => document.querySelector<HTMLElement>("[role=dialog]");
  const large = () => viewer()!.querySelector<HTMLImageElement>(".stage img")!;
  const isFull = () => large().classList.contains("full");
  const FRAMES_MS = 50; // the dialog moves the focus in and ends its opening on the next frames
  const send = async (el: Element, e: Event) => { el.dispatchEvent(e); await pass(FRAMES_MS); };
  const at = (x: number, y: number) => ({ bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y, detail: 1 });
  const clickAt = (el: Element, x = 50, y = 50) => send(el, new MouseEvent("click", at(x, y)));
  const pointer = (el: Element, type: string, x: number, y: number) =>
    send(el, Object.assign(new MouseEvent(type, at(x, y)), { pointerType: "mouse", pointerId: 1 }));
  const key = (el: Element, k: string) => send(el, new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));

  test("a click opens it fitted, under its title, from the bytes the page has; a click on it switches to full size and back", async () => {
    web.list = [one()];
    const t = await open();
    expect(viewer(), "precondition").toBeNull();
    await clickAt(pageImg(t));
    expect(text(viewer()!, "[data-slot=dialog-title]")).toBe("Title screen");
    expect(isFull()).toBe(false);
    expect(large().getAttribute("src")).toBe(pageImg(t).getAttribute("src"));
    expect(loads, "no second load").toHaveLength(1);
    await clickAt(large());
    expect(isFull()).toBe(true);
    expect(large().getAttribute("width")).toBe("640");
    await clickAt(large());
    expect(isFull()).toBe(false);
  });

  test("of several, the one clicked opens under its letter and name", async () => {
    web.list = [shown({ kind: "images", path: "", images: ["/w/pj/a.png", "/w/pj/b.png"].map((path) => ({ type: "image/png", path, bytes: 512 })) })];
    const t = await open();
    await clickAt(t.querySelectorAll("img.shown-zoom")[1]);
    expect(document.querySelectorAll("[role=dialog]")).toHaveLength(1);
    expect(text(viewer()!, "[data-slot=dialog-title]")).toBe("B b.png");
    expect(large().getAttribute("src")).toMatch(/&n=2$/);
  });

  test.each([[319, false], [320, false], [321, true]])("on the page %i px wide and fitted 400, it opens at full size: %s (under 1.25 times)", async (width, full) => {
    onPage = width;
    web.list = [one()];
    const t = await open();
    await clickAt(pageImg(t));
    expect(isFull()).toBe(full);
  });

  test("Enter and Space open it and switch it, each named for a screen reader; the focus is on the image", async () => {
    web.list = [one()];
    const t = await open();
    const img = pageImg(t);
    expect([img.getAttribute("role"), img.tabIndex, img.getAttribute("aria-label")]).toEqual(["button", 0, "Open Title screen larger"]);
    img.focus();
    await key(img, "Enter");
    expect(viewer()).not.toBeNull();
    expect(document.activeElement).toBe(large());
    expect([large().getAttribute("role"), large().getAttribute("aria-label"), large().getAttribute("aria-pressed")]).toEqual(["button", "Title screen, full size", "false"]);
    await key(large(), " ");
    expect(large().getAttribute("aria-pressed")).toBe("true");
    await key(large(), "Enter");
    expect(large().getAttribute("aria-pressed")).toBe("false");
    await tap(button(viewer()!, "Close"), "Close");
    await key(img, " ");
    expect(viewer()).not.toBeNull();
  });

  test("a drag with the mouse pans the full size and neither switches nor closes; the next click switches", async () => {
    web.list = [one()];
    const t = await open();
    await clickAt(pageImg(t));
    await clickAt(large());
    expect(isFull(), "precondition").toBe(true);
    const box = viewer()!.querySelector(".stage")!;
    box.scrollLeft = 100;
    box.scrollTop = 80;
    await pointer(large(), "pointerdown", 200, 200);
    await pointer(large(), "pointermove", 170, 150);
    await pointer(box, "pointerup", 170, 150);
    await clickAt(box, 170, 150);
    expect([box.scrollLeft, box.scrollTop]).toEqual([130, 130]);
    expect(viewer(), "still open").not.toBeNull();
    expect(isFull()).toBe(true);
    await pointer(large(), "pointerdown", 200, 200);
    await pointer(large(), "pointermove", 201, 200);
    await pointer(large(), "pointerup", 201, 200);
    await clickAt(large(), 201, 200);
    expect(isFull(), "a hand's tremble is a click").toBe(false);
  });

  test.each(["Escape", "Close", "a click beside it"])("%s closes it and gives the focus back to the image", async (how) => {
    web.list = [one()];
    const t = await open();
    await clickAt(pageImg(t));
    expect(document.activeElement, "precondition").toBe(large());
    if (how === "Escape") await key(large(), "Escape");
    else if (how === "Close") await tap(button(viewer()!, "Close"), "Close");
    else await clickAt(viewer()!.querySelector(".stage")!);
    expect(viewer()).toBeNull();
    expect(document.activeElement).toBe(pageImg(t));
  });

  test("an image drawn at its own size is no button and opens nothing", async () => {
    onPage = 640;
    web.list = [one()];
    const t = await open();
    const img = pageImg(t);
    expect([img.getAttribute("role"), img.getAttribute("tabindex"), img.getAttribute("aria-label")]).toEqual([null, null, null]);
    await clickAt(img);
    await key(img, "Enter");
    expect(viewer()).toBeNull();
  });

  test("a new revision while it is open is drawn in it once loaded, at the size it had", async () => {
    web.list = [one()];
    const t = await open();
    await clickAt(pageImg(t));
    await clickAt(large());
    const was = large();
    draws = false;
    web.texts.image = "gone";
    web.list = [one({ rev: 2 })];
    await poll();
    expect(loads.at(-1), "precondition: revision 2 was asked for").toMatch(/rev=2$/);
    expect(large().getAttribute("src")).toMatch(/rev=1$/);
    draws = true;
    await poll();
    expect(large()).toBe(was);
    expect(large().getAttribute("src")).toMatch(/rev=2$/);
    expect(isFull()).toBe(true);
  });
});

describe("the states", () => {
  test("a first read that failed says so; a later one that failed keeps the page, marked stale", async () => {
    web.list = null;
    const t = await open();
    expect(text(t, ".failed")).toBe("Could not load this page: no store");
    web.list = [shown()];
    web.texts = { 1: "body" };
    await poll();
    expect(text(t, "pre.body")).toBe("body");
    web.list = null;
    await poll();
    expect(text(t, "pre.body")).toBe("body");
    expect(text(t, ".stale")).toBe("refresh failed: no store");
  });

  test("a text that failed to load says so and is asked for again after the list's next read", async () => {
    web.list = [shown()];
    const t = await open();
    expect(text(t, ".failed")).toBe("Could not load this page: cannot read it");
    expect(asked("/seen"), "not opened").toEqual([]);
    web.texts = { 1: "body" };
    await poll();
    expect(text(t, "pre.body")).toBe("body");
    expect(t.querySelector(".failed")).toBeNull();
  });

  test("an id the list lacks is no such page, with the way to the list and no Delete", async () => {
    web.list = [shown({ id: "zzzz" })];
    const t = await open();
    expect(text(t, ".state strong")).toBe("There is no page k7m2 in pj.");
    expect(t.querySelector(".state a")?.getAttribute("href")).toBe("#/shown/pj");
    expect(button(t, "Delete")).toBeUndefined();
  });

  test("a page deleted while it is open keeps its title, says it was deleted, and is not marked stale", async () => {
    web.list = [shown()];
    web.texts = { 1: "body" };
    const t = await open();
    expect(t.querySelector("pre.body"), "precondition: it is drawn").not.toBeNull();
    web.list = [];
    await poll();
    expect(text(t, "h1")).toBe("A page");
    expect(text(t, ".state strong")).toBe("This page was deleted.");
    expect(text(t, ".state p")).toBe("obor's copy is gone, and so is the agent's file if it was a temporary one.");
    expect(t.querySelectorAll("pre.body, .stale")).toHaveLength(0);
    expect(button(t, "Delete")).toBeUndefined();
  });

  test("an image the browser cannot draw shows its path and Copy path; it was not opened", async () => {
    draws = false;
    web.list = [shown({ kind: "image", path: "/w/pj/a.avif" })];
    const t = await open();
    expect(text(t, ".state strong")).toBe("This browser cannot draw this image.");
    await tap(button(t, "Copy path"), "Copy path");
    expect(copied).toEqual(["/w/pj/a.avif"]);
    expect(asked("/seen")).toEqual([]);
  });

  test("an image that obor web did not answer for is tried again", async () => {
    draws = false;
    web.texts = { image: "gone" };
    web.list = [shown({ kind: "image", path: "/w/pj/a.png" })];
    const t = await open();
    expect(text(t, ".failed")).toBe("Could not load this image; trying again.");
    draws = true;
    await poll();
    expect(t.querySelector(".box img")).not.toBeNull();
  });
});

describe("an update while it is open", () => {
  test("a text is asked for once per revision; the old one stays until the new one is there, the reader's wrap with it", async () => {
    web.list = [shown()];
    web.texts = { 1: "first" };
    const t = await open();
    await tap(button(t, "Wrap lines"), "Wrap lines");
    await poll();
    await poll();
    expect(asked("/text"), "two more reads of the list asked for no text").toEqual(["GET /api/shown/text k7m2@1"]);
    const h1 = t.querySelector("h1");
    const pre = t.querySelector("pre.body");
    web.list = [shown({ rev: 2, updated: 2000, title: "A new title" })];
    await poll();
    expect(text(t, "pre.body"), "its read failed: the old one stays").toBe("first");
    expect(text(t, ".stale")).toBe("refresh failed: cannot read it");
    web.texts[2] = "second";
    await poll();
    expect(text(t, "pre.body")).toBe("second");
    expect(text(t, "h1")).toBe("A new title");
    expect(text(t, ".meta")).toContain("updated");
    expect(t.querySelector("h1"), "the same page, still mounted").toBe(h1);
    expect(t.querySelector("pre.body")).toBe(pre);
    expect(t.querySelector("pre.nums"), "still wrapped").toBeNull();
  });

  test("an HTML page's new revision is a new frame, an image's is drawn in the same box", async () => {
    web.list = [shown({ kind: "html", path: "/w/pj/a.html" })];
    web.texts = { 1: "one", 2: "two" };
    const t = await open();
    const frame = t.querySelector("iframe")!;
    web.list = [shown({ kind: "html", path: "/w/pj/a.html", rev: 2 })];
    await poll();
    expect(t.querySelector("iframe")).not.toBe(frame);
    expect(t.querySelector("iframe")!.getAttribute("srcdoc")).toMatch(/>two$/);
    cleanup!();
    web.list = [shown({ kind: "image", path: "/w/pj/a.png" })];
    const i = await open();
    const box = i.querySelector(".box");
    expect(box, "precondition: the image is drawn").not.toBeNull();
    web.list = [shown({ kind: "image", path: "/w/pj/a.png", rev: 2 })];
    await poll();
    expect(i.querySelector(".box")).toBe(box);
    expect(i.querySelector(".box img")!.getAttribute("src")).toMatch(/rev=2$/);
  });

  test("an image whose new revision failed to load stays, marked stale, until a retry draws the new one", async () => {
    web.list = [shown({ kind: "image", path: "/w/pj/a.png" })];
    const t = await open();
    const src = () => t.querySelector(".box img")?.getAttribute("src");
    expect(src(), "precondition: revision 1 is drawn").toMatch(/rev=1$/);
    expect(t.querySelector(".stale")).toBeNull();
    draws = false;
    web.texts.image = "gone";
    web.list = [shown({ kind: "image", path: "/w/pj/a.png", rev: 2, title: "A new title" })];
    await poll();
    expect(asked("HEAD"), "precondition: revision 2 was asked for").toContain("HEAD /api/shown/image k7m2@2");
    expect(text(t, "h1")).toBe("A new title");
    expect(src()).toMatch(/rev=1$/);
    expect(text(t, ".stale")).toMatch(/^refresh failed: 500/);
    draws = true;
    await poll();
    expect(src()).toMatch(/rev=2$/);
    expect(t.querySelector(".stale")).toBeNull();
  });
});

describe("seen", () => {
  const seen = (rev: number) => `/api/shown/seen {"project":"pj","id":"k7m2","rev":${rev}}`;

  test("sent once per revision when the content is on a visible page, never from a hidden tab", async () => {
    visibility = "hidden";
    web.list = [shown()];
    web.texts = { 1: "first", 2: "second" };
    const t = await open();
    expect(text(t, "pre.body"), "precondition: the content is there").toBe("first");
    await poll();
    expect(asked("/seen")).toEqual([]);
    visibility = "visible";
    document.dispatchEvent(new Event("visibilitychange"));
    await pass();
    await poll();
    expect(asked("/seen")).toEqual([seen(1)]);
    web.list = [shown({ rev: 2, seen_rev: 1 })];
    await poll();
    expect(asked("/seen")).toEqual([seen(1), seen(2)]);
  });

  test("a revision already seen is not sent; one whose write failed is sent again", async () => {
    web.list = [shown({ seen_rev: 1 })];
    web.texts = { 1: "first", 2: "second" };
    await open();
    expect(asked("/text"), "precondition: the content was read").toHaveLength(1);
    expect(asked("/seen")).toEqual([]);
    web.writes = 500;
    web.list = [shown({ rev: 2, seen_rev: 1 })];
    await poll();
    expect(asked("/seen")).toEqual([seen(2)]);
    web.writes = 200;
    web.list = [shown({ rev: 2, seen_rev: 1 })];
    await poll();
    expect(asked("/seen")).toEqual([seen(2), seen(2)]);
  });
});

describe("delete and copy", () => {
  const dialog = () => document.querySelector<HTMLElement>("[data-slot='alert-dialog-content']");

  async function question() {
    web.list = [shown()];
    web.texts = { 1: "body" };
    location.hash = "#/x/pj/k7m2";
    const t = await open();
    await tap(button(t, "Delete"), "Delete");
    expect(dialog()?.textContent).toContain("Delete this page?");
    expect(dialog()?.textContent).toContain("obor deletes its copy and the agent's file. This cannot be undone.");
    return t;
  }

  test("Delete asks first: Cancel sends nothing; the answer deletes the page and opens the list", async () => {
    const t = await question();
    await tap(button(dialog()!, "Cancel"), "Cancel");
    await pass(500);
    expect(asked("/delete")).toEqual([]);
    expect(location.hash).toBe("#/x/pj/k7m2");
    await tap(button(t, "Delete"), "Delete");
    await tap(button(dialog()!, "Delete"), "the dialog's Delete");
    await pass(500);
    expect(asked("/delete")).toEqual([`/api/shown/delete {"project":"pj","ids":["k7m2"]}`]);
    expect(location.hash).toBe("#/shown/pj");
  });

  test("a delete that failed says why in the question and leaves the page", async () => {
    const t = await question();
    web.writes = 500;
    await tap(button(dialog()!, "Delete"), "the dialog's Delete");
    await pass(500);
    expect(dialog()?.querySelector("[role=alert]")?.textContent).toBe("Could not delete it: disk full");
    expect(location.hash).toBe("#/x/pj/k7m2");
    expect(text(t, "pre.body")).toBe("body");
  });

  test("Copy link copies the address the browser is using; with no clipboard the link is there to copy by hand", async () => {
    web.list = [shown()];
    web.texts = { 1: "body" };
    const t = await open();
    const link = `${location.origin}${location.pathname}#/x/pj/k7m2`;
    await tap(button(t, "Copy link"), "Copy link");
    expect(copied).toEqual([link]);
    expect(buttons(t, "Copied")).toHaveLength(1);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined });
    await tap(button(t, "Copied"), "Copied");
    expect(text(t, ".manual .mono")).toBe(link);
  });
});
