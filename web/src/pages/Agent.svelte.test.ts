import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { AgentDetail, AgentRow } from "../client/types";
import { WARN_MS } from "../client/session";
import { answerDraftLabel, BLOCKED_MS, emptyWrites, REASK_EVERY_MS, type Target } from "../lib/writes";
import type { AgentView } from "../lib/route";
import Agent from "./Agent.svelte";
import agentSource from "./Agent.svelte?raw";
import promptSource from "../ui/Prompt.svelte?raw";
import foldedSource from "../ui/Folded.svelte?raw";
import sentRowSource from "../ui/SentRow.svelte?raw";
import { writesKey } from "../lib/writes.svelte";
import { BLOCKED, button, can, click, flush, json, lead, lost, ok, outcomes, stubBrowser, type Answer, typeAndSend, type, workerOn, area } from "../ui/testkit";

// The console page in jsdom on a stubbed obor web (the agent's detail, its v1 stream, the writes): its regions in
// order with only the view scrolling, the route's view selecting the panel without a remount, the header's Interrupt
// and the slot sharing one status line, a refused stream as a strip, and a resume draft whose task ended in History.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Object.defineProperty(window, "visualViewport", { value: undefined, configurable: true });
  location.hash = "";
});

const detail = (over: Partial<AgentDetail> = {}): AgentDetail => ({
  agent: "pj-lead", status: "idle", sessions: [], briefs: [], jobs: [], sent: [],
  lines: [{ seq: 1, ts: "2026-12-05T10:00:00Z", line: "a line for the lead" }] as AgentDetail["lines"], ...over,
});

const sse = (events: { event: string; data: unknown }[]) => events.map((e) => `event: ${e.event}\ndata: ${JSON.stringify(e.data)}\n\n`).join("");

// A visual viewport stand-in that counts the resize listeners a page adds and removes on it.
class FakeViewport extends EventTarget {
  height = 400;
  offsetTop = 0;
  adds = 0;
  removes = 0;
  override addEventListener(type: string, callback: EventListenerOrEventListenerObject | null, options?: boolean | AddEventListenerOptions) {
    if (type === "resize") this.adds++;
    super.addEventListener(type, callback, options);
  }
  override removeEventListener(type: string, callback: EventListenerOrEventListenerObject | null, options?: boolean | EventListenerOptions) {
    if (type === "resize") this.removes++;
    super.removeEventListener(type, callback, options);
  }
}

function countViewport() {
  const vv = new FakeViewport();
  Object.defineProperty(window, "visualViewport", { value: vv, configurable: true });
  return vv;
}

// obor web answers GETs by route (the stream stays open after its events until the page goes; streamCode refuses it)
// and the writes in order; push sends one more stream event.
function web(row: AgentRow | null, opts: { streamCode?: string; writes?: Answer[]; detail?: AgentDetail } = {}) {
  const sent: { url: string; body: Record<string, string> }[] = [];
  const pages: string[] = [];
  const answers = [...(opts.writes || [])];
  let ctl: ReadableStreamDefaultController<Uint8Array> | undefined;
  const enc = new TextEncoder();
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
    if (init.method === "POST") {
      sent.push({ url, body: JSON.parse(String(init.body)) });
      const a = answers.shift();
      if (!a) throw new Error("no answer for " + url);
      return a();
    }
    if (url.startsWith("/api/agent?")) return json(200, opts.detail || detail());
    if (url.startsWith("/api/v1/agent/messages")) {
      pages.push(url);
      return json(200, { session: "s1", messages: [{ role: "user", text: "hello lead", off: 0 }], start: 0, end: 100 });
    }
    if (url.startsWith("/api/v1/agent/stream")) {
      if (opts.streamCode) return json(503, { error: "serve is down", code: opts.streamCode });
      const body = new ReadableStream<Uint8Array>({
        start(c) {
          ctl = c;
          if (row) c.enqueue(enc.encode(sse([{ event: "status", data: row }, { event: "screen", data: { agent: row.name, text: "$ screen", styled: "", format: "text" } }])));
        },
      });
      init.signal?.addEventListener("abort", () => { try { ctl?.error(new DOMException("aborted", "AbortError")); } catch { /* closed */ } });
      return new Response(body, { status: 200 });
    }
    throw new Error("unexpected " + url);
  }));
  const push = async (event: string, data: unknown) => {
    ctl?.enqueue(enc.encode(sse([{ event, data }])));
    await settled();
  };
  return { sent, push, pages };
}

// claudeDialog is Claude's question dialog as a text screen: digits and a free-text choice ("Type something.").
const claudeDialog = Object.values(
  import.meta.glob("../lib/testdata/screens/herdr-claude-dialog.txt", { query: "?raw", import: "default", eager: true }),
)[0] as string;
// codexDialog is Codex's permission dialog as a text screen: digits, no free-text choice.
const codexDialog = Object.values(
  import.meta.glob("../lib/testdata/screens/herdr-codex-dialog.txt", { query: "?raw", import: "default", eager: true }),
)[0] as string;
// answerTo is the lead's answer target: its draft is the kept free-text answer.
const answerTo: Target = { kind: "answer", agent: "pj-lead", keys: [] };
// keptLabel is History's line for a kept answer with no send that may still land.
const keptLabel = answerDraftLabel(emptyWrites(), { target: answerTo, text: "teal" }) + ".";

// messages is the stream's first message event: the transcript's end, from which the page reads back.
const firstMessage = { agent: "pj-lead", session: "s1", messages: [], end: 100 };

// settled waits for the stream's and the detail's reads to reach the page.
async function settled() {
  for (let i = 0; i < 5; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
}

async function render(id: string, view?: AgentView, project = "pj") {
  const props = $state<{ project: string; id: string; view?: AgentView }>({ project, id, view });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(Agent, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await settled();
  return { target, props };
}

const panel = (t: Element, name: string) =>
  [...t.querySelectorAll<HTMLElement>("[data-slot='tabs-panel']")].find((p) => p.classList.contains(name + "-pane"));
const visible = (el: HTMLElement | undefined) => !!el && !el.hidden && el.childElementCount > 0;

describe("the agent console", () => {
  test("the page never scrolls: one grid of header, view switch, strips, the view and the docked slot, History inside the view", async () => {
    web(lead({ prompt: true, interrupt: true }));
    const { target } = await render("pj-lead", "history");
    const grid = target.querySelector(".agent-console");
    expect(grid, "the console grid is the page's root").toBe(target.firstElementChild);
    const names = ["ahead", "switch", "strips", "body", "slot"];
    const regions = [...grid!.children].map((c) => names.find((n) => c.classList.contains(n)) || c.tagName);
    expect(regions).toEqual(names);
    const history = panel(target, "history")!;
    expect(history.closest(".body"), "History scrolls inside the view region").not.toBeNull();
    expect(history.textContent).toContain("a line for the lead");
    expect(grid!.querySelector(".slot textarea"), "the box is in the docked slot").not.toBeNull();
  });

  test("routes select the view: none is the screen (its rows), history its panel, chat the screen until the agent has messages", async () => {
    web(lead({ prompt: true }));
    const { target, props } = await render("pj-lead");
    expect(visible(panel(target, "screen"))).toBe(true);
    expect(target.querySelector(".screen-rows")?.textContent).toBe("$ screen");
    expect(visible(panel(target, "history"))).toBe(false);

    props.view = "history";
    await settled();
    expect(visible(panel(target, "history"))).toBe(true);
    expect(visible(panel(target, "screen"))).toBe(false);

    props.view = "chat";
    await settled();
    expect(visible(panel(target, "screen"))).toBe(true);
    expect(button(target, "Chat"), "no Chat tab while the agent has no messages").toBeUndefined();
  });

  test("with can.messages a Chat tab shows: the route's chat selects it, its rows read back and then streamed; a desktop opens on the Screen", async () => {
    const { push, pages } = web(lead({ prompt: true, messages: true }));
    const { target, props } = await render("pj-lead");
    expect(visible(panel(target, "screen")), "a desktop's default view").toBe(true);
    const tabs = () => [...target.querySelectorAll("[data-slot='tabs-tab']")].map((t) => t.textContent?.trim());
    expect(tabs()).toEqual(["Screen", "Chat", "History1"]);
    await push("message", firstMessage);
    expect(pages, "the page back from the stream's end").toEqual(["/api/v1/agent/messages?project=pj&agent=pj-lead&before=100"]);
    await push("message", { agent: "pj-lead", session: "s1", messages: [{ role: "assistant", text: "on it", off: 100 }], end: 160 });
    props.view = "chat";
    await settled();
    expect(visible(panel(target, "chat"))).toBe(true);
    expect(visible(panel(target, "screen"))).toBe(false);
    const rows = [...panel(target, "chat")!.querySelectorAll(".rows > li")].map((li) => li.textContent?.trim());
    expect(rows).toEqual(["hello lead", "on it"]);
    expect(target.querySelector(".slot textarea"), "the prompt box stays below the view").not.toBeNull();
    await push("status", lead({ prompt: true }));
    expect(button(target, "Chat"), "the tab goes when the agent has no messages to read").toBeUndefined();
    expect(visible(panel(target, "screen")), "and its route shows the screen").toBe(true);
  });

  test("on a phone Chat is the default view when the agent has messages, else the Screen; picking Screen puts it in the route", async () => {
    stubBrowser((q) => q.includes("max-width: 700px"));
    try {
      const { push } = web(lead({ prompt: true }));
      const { target } = await render("pj-lead");
      expect(visible(panel(target, "screen")), "no messages: the Screen").toBe(true);
      await push("status", lead({ prompt: true, messages: true }));
      expect(visible(panel(target, "chat")), "messages: Chat").toBe(true);
      expect(visible(panel(target, "screen"))).toBe(false);
      await click([...target.querySelectorAll<HTMLElement>("[data-slot='tabs-tab']")].find((t) => t.textContent?.trim() === "Screen"), "Screen");
      expect(location.hash).toBe("#/a/pj/pj-lead/screen");
    } finally {
      stubBrowser();
    }
  });

  test("blocked, Chat's line takes the owner to the Screen, the Answer panel in the slot below", async () => {
    const { push } = web(lead({ prompt: true, answer: true, messages: true }));
    const { target } = await render("pj-lead", "chat");
    await push("message", firstMessage);
    expect(visible(panel(target, "chat")), "precondition: on Chat").toBe(true);
    await push("status", { ...lead({ prompt: true, answer: true, messages: true }, "blocked"), dialog: { type: "", digits: false, text: false } });
    expect(target.querySelector(".slot .answer"), "the Answer panel is in the slot").not.toBeNull();
    expect(panel(target, "chat")!.querySelector(".answer"), "not in Chat").toBeNull();
    await click(button(target, "Waiting at a dialog — answer it"), "the blocked line");
    expect(location.hash, "the Screen: a desktop's default view").toBe("#/a/pj/pj-lead");
  });

  test("two presses in a row: the second goes once the first has its reply, with no screen event between", async () => {
    const atDialog = { ...lead({ answer: true }, "blocked"), dialog: { type: "" as const, digits: false, text: false } };
    const { sent } = web(atDialog, { writes: [ok("ANSWERED pj-lead (down)"), ok("ANSWERED pj-lead (down)")] });
    const { target } = await render("pj-lead", undefined, "pj-twice");
    const down = () => target.querySelector<HTMLButtonElement>(".answer .keypad button[aria-label='Down']")!;
    expect(down()?.disabled, "precondition: the keypad is live").toBe(false);
    await click(down(), "Down");
    expect(sent.map((w) => w.url)).toEqual(["/api/v1/agent/answer"]);
    expect(target.querySelector(".answer .pressed")?.textContent, "no screen event since the reply").toBe("Pressed ↓ · waiting for the screen");
    expect(down().disabled, "the reply came: the keys are live").toBe(false);
    await click(down(), "Down");
    expect(sent.map((w) => w.body.keys)).toEqual([["down"], ["down"]]);
  });

  test("a press while the Screen is held (scrolled up): the Answer panel's line ends on the newest screen event", async () => {
    const atDialog = { ...lead({ answer: true }, "blocked"), dialog: { type: "" as const, digits: false, text: false } };
    const { push } = web(atDialog, { writes: [ok("ANSWERED pj-lead (down)")] });
    const { target } = await render("pj-lead", undefined, "pj-held");
    const rows = () => [...target.querySelectorAll(".screen-rows > .row")].map((r) => r.textContent).join("\n");
    const pressed = () => target.querySelector(".answer .pressed")?.textContent;
    const old = "out 1\nout 2\n❯ 1. Red\n  2. Green";
    await push("screen", { agent: "pj-lead", text: old, styled: "", format: "text" });
    // the reader, at the end, scrolls up (jsdom has no layout: the viewport's heights are set by hand)
    const viewport = target.querySelector<HTMLElement>(".screen-viewport")!;
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, get: () => 600 });
    Object.defineProperty(viewport, "clientHeight", { configurable: true, get: () => 50 });
    viewport.scrollTop = 550;
    viewport.dispatchEvent(new Event("scroll"));
    await settled();
    viewport.dispatchEvent(new WheelEvent("wheel", { deltaY: -120, bubbles: true }));
    viewport.scrollTop = 0;
    viewport.dispatchEvent(new Event("scroll"));
    await settled();
    await click(target.querySelector<HTMLButtonElement>(".answer .keypad button[aria-label='Down']")!, "Down");
    expect(pressed()).toBe("Pressed ↓ · waiting for the screen");
    await push("screen", { agent: "pj-lead", text: "out 1\nout 2\n  1. Red\n❯ 2. Green", styled: "", format: "text" });
    expect(rows(), "precondition: the Screen is held on the old screen").toBe(old);
    expect(pressed(), "the newest screen event ends the line").toBe("");
  });

  test("the screen's Show and the ⋯ menu's Show its input box are one switch; at a dialog every row shows", async () => {
    const { push } = web(lead({ prompt: true }));
    const { target } = await render("pj-lead");
    await push("screen", { agent: "pj-lead", text: "out\n───\n❯ hi\n───\nstatus", styled: "", format: "text", chrome: { from: 1, to: 5, draft: "hi" } });
    const rows = () => [...target.querySelectorAll(".screen-rows > .row")].map((r) => r.textContent);
    expect(rows(), "the input area hidden").toEqual(["out"]);
    expect(target.querySelector(".foot .foot-text")?.textContent).toBe("its input box: “hi” ·");
    await push("status", lead({ prompt: true }, "blocked"));
    expect(rows(), "blocked: every row").toEqual(["out", "───", "❯ hi", "───", "status"]);
    expect(target.querySelector(".foot")).toBeNull();
    await push("status", lead({ prompt: true }));
    expect(rows(), "precondition: hidden again").toEqual(["out"]);
    await click(button(target.querySelector<HTMLElement>(".foot")!, "Show"), "Show");
    expect(rows()).toEqual(["out", "───", "❯ hi", "───", "status"]);
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    const item = [...document.querySelectorAll<HTMLElement>("[data-slot='menu-checkbox-item']")].find((e) => e.textContent?.includes("Show its input box"));
    expect(item?.getAttribute("aria-checked"), "the menu's switch says so").toBe("true");
    await click(item, "Show its input box");
    expect(rows(), "the switch hides it again").toEqual(["out"]);
  });

  test("Copy screen copies the screen on view: scrolled up, the held one, not a newer screen; at the end the newest; off on History", async () => {
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const { push } = web(lead({ prompt: true }));
    const { target, props } = await render("pj-lead");
    const rows = () => [...target.querySelectorAll(".screen-rows > .row")].map((r) => r.textContent).join("\n");
    const copy = async () => {
      await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
      const item = [...document.querySelectorAll<HTMLElement>("[data-slot='menu-item']")].find((e) => e.textContent?.trim() === "Copy screen");
      expect(item, "precondition: the menu is open").toBeDefined();
      if (item?.getAttribute("aria-disabled") === "true") {
        await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
        return null;
      }
      await click(item, "Copy screen");
      return writeText.mock.lastCall?.[0] as string;
    };
    const old = "out 1\nout 2\nout 3";
    await push("screen", { agent: "pj-lead", text: old, styled: "", format: "text" });
    expect(await copy(), "at the end: the newest").toBe(old);
    // the reader, at the end, scrolls up (jsdom has no layout: the viewport's heights are set by hand)
    const viewport = target.querySelector<HTMLElement>(".screen-viewport")!;
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, get: () => 600 });
    Object.defineProperty(viewport, "clientHeight", { configurable: true, get: () => 50 });
    viewport.scrollTop = 550;
    viewport.dispatchEvent(new Event("scroll"));
    await settled();
    viewport.dispatchEvent(new WheelEvent("wheel", { deltaY: -120, bubbles: true }));
    viewport.scrollTop = 0;
    viewport.dispatchEvent(new Event("scroll"));
    await settled();
    await push("screen", { agent: "pj-lead", text: "newer 1\nnewer 2", styled: "", format: "text" });
    expect(rows(), "precondition: held").toBe(old);
    const got = await copy();
    expect(got).toBe(old);
    expect(got).not.toContain("newer");
    props.view = "history";
    await settled();
    expect(await copy(), "History: no screen on view to copy").toBeNull();
  });

  test("picking a tab puts its view in the route, and the console keeps its draft across views", async () => {
    web(lead({ prompt: true }));
    const { target, props } = await render("pj-lead");
    const box = target.querySelector<HTMLTextAreaElement>(".slot textarea")!;
    box.value = "kept";
    box.dispatchEvent(new InputEvent("input", { bubbles: true, data: "kept", inputType: "insertText" }));
    await flush();
    const tab = [...target.querySelectorAll<HTMLElement>("[data-slot='tabs-tab']")].find((t) => t.textContent?.startsWith("History"));
    await click(tab, "History");
    expect(location.hash).toBe("#/a/pj/pj-lead/history");
    props.view = "history";
    await settled();
    expect(target.querySelector<HTMLTextAreaElement>(".slot textarea")?.value, "same console, same draft").toBe("kept");
  });

  test("the header's Interrupt and the slot share the one status line; an indeterminate interrupt holds Interrupt until Ask again or Discard", async () => {
    const { sent } = web(lead({ prompt: true, interrupt: true }, "working"), {
      writes: [lost, ok("INTERRUPTED pj-lead"), lost, ok("PROMPTED pj-lead")],
    });
    const { target } = await render("pj-lead");
    await click(button(target, "Interrupt"), "Interrupt");
    expect(target.querySelector(".slot [data-state='indeterminate']"), "on the slot's status line").not.toBeNull();
    expect(button(target, "Interrupt").disabled, "held while it may have landed").toBe(true);
    await click(button(target, "Ask again"), "Ask again");
    expect(outcomes(target)).toEqual(["INTERRUPTED pj-lead"]);
    expect(button(target, "Interrupt").disabled).toBe(false);
    await click(button(target, "Interrupt"), "Interrupt");
    await click(button(target, "Discard"), "Discard");
    expect(button(target, "Interrupt").disabled, "free once discarded").toBe(false);
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target), "the newest wins").toEqual(["PROMPTED pj-lead"]);
    const ids = sent.map((w) => w.body.call_id);
    expect(sent.map((w) => w.url)).toEqual(["/api/v1/agent/interrupt", "/api/v1/agent/interrupt", "/api/v1/agent/interrupt", "/api/v1/agent/prompt"]);
    expect(ids[1], "Retry sends the same call").toBe(ids[0]);
    expect(new Set([ids[0], ids[2], ids[3]]).size, "each new send is a new call").toBe(3);
  });

  test("a stream refused before any status is a strip with its prose once it has lasted the delay, and the slot holds no control", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    web(null, { streamCode: "serve_down" });
    const { target } = await render("pj-lead");
    expect(target.querySelector(".strips [data-code]"), "no strip before the delay").toBeNull();
    await vi.advanceTimersByTimeAsync(WARN_MS);
    await settled();
    const strip = target.querySelector(".strips [data-code='serve_down']");
    expect(strip?.textContent).toBe("serve is down");
    expect(target.querySelector(".slot")?.hasAttribute("data-control")).toBe(false);
    expect(target.querySelector("textarea")).toBeNull();
  });

  test("a resume draft whose task ended moves to History, worded neutrally, with Discard", async () => {
    const { push } = web(workerOn("T-01"), { detail: detail({ agent: "pj-l1", lane: "L-01" }) });
    const { target, props } = await render("pj-l1");
    await click(button(target, "Resume T-01…"), "Resume T-01…");
    const box = target.querySelector<HTMLTextAreaElement>(".slot textarea")!;
    box.value = "for T-01";
    box.dispatchEvent(new InputEvent("input", { bubbles: true, data: "for T-01", inputType: "insertText" }));
    await flush();
    await push("status", workerOn("T-02"));
    expect(target.querySelector(".slot textarea"), "T-02's box is closed at rest").toBeNull();
    expect(target.querySelector(".slot")?.textContent, "no stacked draft under the slot").not.toContain("for T-01");
    props.view = "history";
    await settled();
    const ended = panel(target, "history")!.querySelector(".ended");
    expect(ended?.querySelector("p")?.textContent).toBe("Draft for T-01, which ended.");
    expect(ended?.querySelector(".etext")?.textContent).toBe("for T-01");
    await click(button(ended!, "Discard"), "Discard");
    expect(panel(target, "history")!.querySelector(".ended")).toBeNull();
  });

  test("a free-text answer refused not_blocked as the dialog ends shows in History with Copy and Discard; Discard drops it from the store", async () => {
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const project = "pj-answer";
    const blockedLead = { ...lead({ prompt: true, interrupt: true, answer: true }, "blocked"), dialog: { type: "question" as const, free: 4, digits: true, text: true } };
    const { push } = web(blockedLead, {
      writes: [() => json(409, { error: "answer: pj-lead is at no dialog; nothing is sent", code: "not_blocked" })],
    });
    const { target, props } = await render("pj-lead", undefined, project);
    await push("screen", { agent: "pj-lead", text: claudeDialog, styled: "", format: "text" });
    const free = [...target.querySelectorAll<HTMLButtonElement>("button.choice")].find((b) => b.textContent?.includes("Type something."));
    await click(free, "Type something.");
    const input = target.querySelector<HTMLInputElement>("form.free input")!;
    expect(input, "precondition: the free-text box opened").not.toBeNull();
    input.value = "teal";
    input.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await flush();
    await click(button(target, "Send"), "Send");
    expect(target.querySelector(".out")?.getAttribute("data-code"), "precondition: refused not_blocked").toBe("not_blocked");
    const history = () => panel(target, "history")!;
    props.view = "history";
    await settled();
    expect(target.querySelector<HTMLInputElement>("form.free input")?.value, "precondition: still in the panel's box").toBe("teal");
    expect(history().querySelector(".ended"), "the panel shows it in its box: not in History").toBeNull();
    await push("status", lead({ prompt: true, interrupt: true, answer: true }, "working"));
    expect(target.querySelector(".answer"), "precondition: the Answer panel is gone").toBeNull();
    const row = history().querySelector(".ended");
    expect(row?.querySelector("p")?.textContent).toBe(keptLabel);
    expect(row?.querySelector(".etext")?.textContent).toBe("teal");
    await click(button(row!, "Copy"), "Copy");
    expect(writeText).toHaveBeenCalledWith("teal");
    expect(JSON.parse(sessionStorage.getItem(writesKey(project))!).drafts["answer pj-lead"]?.text, "precondition: kept in the store").toBe("teal");
    await click(button(row!, "Discard"), "Discard");
    expect(history().querySelector(".ended")).toBeNull();
    expect(JSON.parse(sessionStorage.getItem(writesKey(project))!).drafts["answer pj-lead"], "gone from the store").toBeUndefined();
  });

  test("at a dialog the Answer panel, History and the Screen's mark go by the one dialog of the current screen", async () => {
    const project = "pj-one";
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: { "answer pj-lead": { target: { kind: "answer", agent: "pj-lead", keys: [] }, text: "teal" } }, sent: {}, settled: [],
    }));
    const { push } = web({ ...lead({ prompt: true, answer: true }, "blocked"), dialog: { type: "question", free: 4, digits: true, text: true } });
    const { target, props } = await render("pj-lead", undefined, project);
    const screenRows = () => [...panel(target, "screen")!.querySelectorAll<HTMLElement>(".screen-rows > .row")];
    const marked = () => screenRows().filter((r) => r.hasAttribute("data-mark")).map((r) => r.textContent);
    const labels = () => [...target.querySelectorAll(".slot button.choice .label")].map((l) => l.textContent);
    const kept = () => panel(target, "history")!.querySelector(".ended");

    // Claude's question: a free-text choice, so the panel holds the kept answer in its box and History does not
    await push("screen", { agent: "pj-lead", text: claudeDialog, styled: "", format: "text" });
    expect(labels()).toEqual(["Red", "Green", "Blue", "Type something.", "Chat about this"]);
    expect(target.querySelector<HTMLInputElement>(".slot form.free input")?.value, "the panel's box holds it").toBe("teal");
    expect(marked(), "the Screen marks the dialog's rows").toEqual(screenRows().map((r) => r.textContent).slice(27));
    expect(marked().slice(0, 3)).toEqual(["Which colour do you want?", "", "❯ 1. Red"]);
    props.view = "history";
    await settled();
    expect(kept(), "not in History").toBeNull();

    // Codex's permission: no free-text choice, so History shows it and the panel has no box
    props.view = undefined;
    await settled();
    await push("screen", { agent: "pj-lead", text: codexDialog, styled: "", format: "text" });
    expect(labels()).toEqual(["Yes, proceed (y)", "Yes, and don't ask again for commands that start with `touch sc-probe-file` (p)",
      "No, and tell Codex what to do differently (esc)"]);
    expect(target.querySelector(".slot form.free"), "no box").toBeNull();
    expect(marked(), "the Screen marks the new dialog's rows").toEqual(screenRows().map((r) => r.textContent).slice(32));
    props.view = "history";
    await settled();
    expect(kept()?.querySelector("p")?.textContent).toBe(keptLabel);
  });

  test.each([
    ["the agent stopped", "pj-stopped", { ...lead({}), status: "stopped" }],
    ["web control off", "pj-off", lead({})],
  ])("with %s a kept answer draft shows in History with Copy and Discard", async (_, project, row) => {
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: { "answer pj-lead": { target: { kind: "answer", agent: "pj-lead", keys: [] }, text: "teal" } }, sent: {}, settled: [],
    }));
    web(row);
    const { target } = await render("pj-lead", "history", project);
    expect(target.querySelector(".slot")?.getAttribute("data-control"), "precondition: no Answer panel").toBe(row.status === "stopped" ? "stopped" : "off");
    const ended = panel(target, "history")!.querySelector(".ended");
    expect(ended?.querySelector("p")?.textContent).toBe(keptLabel);
    expect(ended?.querySelector(".etext")?.textContent).toBe("teal");
    expect(button(ended!, "Copy"), "Copy").toBeDefined();
    await click(button(ended!, "Discard"), "Discard");
    expect(panel(target, "history")!.querySelector(".ended")).toBeNull();
    expect(JSON.parse(sessionStorage.getItem(writesKey(project))!).drafts).toEqual({});
  });

  test("History lists this page's settled sends to this agent only, newest first, then the owner's sends, a send in both once", async () => {
    const project = "pj-sent";
    const done = (target: unknown, text: string, callId: string, at: number, reply: string) =>
      ({ target, text, callId, state: "done", reply, code: "", why: "", at });
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: {}, sent: {},
      settled: [
        done({ kind: "prompt", agent: "pj-lead" }, "first prompt", "c-old", 1_000, "PROMPTED pj-lead"),
        done({ kind: "prompt", agent: "pj-l2" }, "to another agent", "c-other", 4_000, "PROMPTED pj-l2"),
        done({ kind: "interrupt", agent: "pj-lead" }, "", "c-new", 3_000, "INTERRUPTED pj-lead"),
        done({ kind: "answer", agent: "pj-lead", keys: ["1"] }, "", "c-dup", 2_000, "PRESSED 1"),
      ],
    }));
    web(lead({ prompt: true }), { detail: detail({ sent: [
      { ts: "2026-12-05T10:02:00Z", verb: "prompt", len: 12, source: "cli", call: "cli-1", reply: "PROMPTED pj-lead" },
      { ts: "2026-12-05T10:01:00Z", verb: "prompt", len: 5, source: "web", call: "c-dup", reply: "PROMPTED pj-lead", text: "dup!!" },
      { ts: "2026-12-05T10:00:00Z", verb: "interrupt", source: "web", call: "web-9", reply: "INTERRUPTED pj-lead" },
    ] }) });
    const { target } = await render("pj-lead", "history", project);
    const history = panel(target, "history")!;
    const section = (title: string) => history.querySelector<HTMLElement>(`section[aria-label="${title}"]`);
    const calls = (title: string) => [...section(title)?.querySelectorAll<HTMLElement>(".sent") ?? []].map((r) => r.dataset.call);
    expect(section("Sent from this page"), "precondition: the page's sends are listed").not.toBeNull();
    expect(calls("Sent from this page"), "this agent's only, newest first").toEqual(["c-new", "c-dup", "c-old"]);
    const rows = section("Sent from this page")!.querySelectorAll<HTMLElement>(".sent");
    expect(rows[0].querySelector(".verb")?.textContent).toBe("interrupt");
    expect(rows[0].querySelector(".outcome")?.textContent).toBe("INTERRUPTED pj-lead");
    expect(rows[0].querySelector("time"), "its time").not.toBeNull();
    expect(rows[1].querySelector(".verb")?.textContent, "an answer's keys in its verb line").toBe("answered: 1");
    expect(rows[1].querySelector(".stext"), "never its keys as text").toBeNull();
    expect(rows[2].querySelector(".stext")?.textContent).toBe("first prompt");
    expect(section("Sent from this page")!.textContent).not.toContain("to another agent");
    expect(calls("Sent by the owner"), "the detail's sends less the one listed above").toEqual(["cli-1", "web-9"]);
    const cli = section("Sent by the owner")!.querySelector<HTMLElement>(".sent")!;
    expect(cli.querySelector(".verb")?.textContent).toBe("prompt");
    expect(cli.querySelector(".source")?.textContent, "its source").toBe("from cli");
    expect(cli.textContent, "spaced as a person reads it").toContain("prompt from cli · PROMPTED pj-lead");
    expect(cli.querySelector(".len")?.textContent, "a send without its text shows its length").toBe("12 bytes");
    expect(cli.querySelector(".outcome")?.textContent).toBe("PROMPTED pj-lead");
    expect(cli.querySelector("time")).not.toBeNull();
    expect(history.querySelectorAll('[data-call="c-dup"]').length, "a send in both shows once").toBe(1);
  });

  test("History words this page's starts and answers as serve's: started fresh, the keys in the verb line, only typed text below, each once", async () => {
    const project = "pj-sent-words";
    const done = (target: unknown, text: string, callId: string, at: number, reply: string) =>
      ({ target, text, callId, state: "done", reply, code: "", why: "", at });
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: {}, sent: {},
      settled: [
        done({ kind: "start", agent: "pj-lead", fresh: true }, "", "c-fresh", 5_000, "STARTED pj-lead"),
        done({ kind: "start", agent: "pj-lead", fresh: false }, "", "c-plain", 4_000, "STARTED pj-lead"),
        done({ kind: "answer", agent: "pj-lead", keys: ["down", "enter"] }, "", "c-keys", 3_000, "ANSWERED pj-lead"),
        done({ kind: "answer", agent: "pj-lead", keys: ["4"] }, "teal, not blue", "c-text", 2_000, "ANSWERED pj-lead"),
      ],
    }));
    web(lead({ prompt: true }), { detail: detail({ sent: [
      { ts: "2026-12-05T10:03:00Z", verb: "start", source: "web", call: "c-fresh", reply: "STARTED pj-lead", fresh: true },
      { ts: "2026-12-05T10:02:00Z", verb: "answer", len: 0, source: "web", call: "c-keys", reply: "ANSWERED pj-lead", keys: ["down", "enter"] },
      { ts: "2026-12-05T10:01:00Z", verb: "answer", len: 14, source: "web", call: "c-text", reply: "ANSWERED pj-lead", keys: ["4"] },
    ] }) });
    const { target } = await render("pj-lead", "history", project);
    const history = panel(target, "history")!;
    const mine = history.querySelector<HTMLElement>('section[aria-label="Sent from this page"]');
    expect(mine, "precondition: the page's sends are listed").not.toBeNull();
    const row = (call: string) => mine!.querySelector<HTMLElement>(`.sent[data-call="${call}"]`)!;
    expect(row("c-fresh").querySelector(".verb")?.textContent, "a fresh start").toBe("started fresh");
    expect(row("c-plain").querySelector(".verb")?.textContent, "a plain start").toBe("started");
    expect(row("c-keys").querySelector(".verb")?.textContent, "a key-only answer").toBe("answered: ↓ Enter");
    expect(row("c-keys").querySelector(".stext"), "a key-only answer has no text area").toBeNull();
    expect(row("c-text").querySelector(".verb")?.textContent, "a free-text answer's keys").toBe("answered: 4");
    expect(row("c-text").querySelector(".stext")?.textContent, "only the typed text below").toBe("teal, not blue");
    expect(history.querySelector('section[aria-label="Sent by the owner"]'), "serve's matching facts are not listed again").toBeNull();
    for (const call of ["c-fresh", "c-keys", "c-text"]) expect(history.querySelectorAll(`[data-call="${call}"]`).length, call).toBe(1);
  });

  test("History hides the sent sections while there are no sends", async () => {
    web(lead({ prompt: true }));
    const { target } = await render("pj-lead", "history", "pj-nosent");
    const history = panel(target, "history")!;
    expect(history.textContent, "precondition: History is drawn").toContain("a line for the lead");
    expect(history.querySelector('section[aria-label="Sent from this page"]')).toBeNull();
    expect(history.querySelector('section[aria-label="Sent by the owner"]')).toBeNull();
    expect(history.querySelector(".sent")).toBeNull();
  });

  test("a worker's switch row links its task's spec", async () => {
    web({ ...workerOn("T-09"), can: can({ resume: true, interrupt: true }) });
    const { target } = await render("pj-l1");
    expect(target.querySelector(".switch a.spec")?.getAttribute("href")).toBe("#/t/pj/T-09");
  });

  test("a draft survives a remount and a switch of agent", async () => {
    web(lead({ prompt: true }));
    const project = "pj-draft";
    // A page opened again finds its drafts in this tab's sessionStorage.
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: { "prompt pj-lead": { target: { kind: "prompt", agent: "pj-lead" }, text: "half typed" } },
      sent: {},
      settled: [],
    }));
    const first = await render("pj-lead", undefined, project);
    expect(area(first.target, "Prompt pj-lead").value, "restored from this tab's sessionStorage").toBe("half typed");
    await type(first.target, "Prompt pj-lead", "half typed, edited");
    cleanup?.();
    const other = await render("pj-l2", undefined, project);
    expect(area(other.target, "Prompt pj-l2").value, "the other agent's box is empty").toBe("");
    await type(other.target, "Prompt pj-l2", "for the other");
    cleanup?.();
    const back = await render("pj-lead", undefined, project);
    expect(area(back.target, "Prompt pj-lead").value, "the first agent's draft is back, as edited").toBe("half typed, edited");
    const saved = JSON.parse(sessionStorage.getItem(writesKey(project)) || "{}");
    expect(saved.drafts?.["prompt pj-l2"]?.text, "the switch saved the other draft too").toBe("for the other");
    await type(back.target, "Prompt pj-lead", "");
  });

  test("a done line clears when the row turns working", async () => {
    const { push } = web(lead({ prompt: true }), { writes: [ok("PROMPTED pj-lead")] });
    const { target } = await render("pj-lead", undefined, "pj-done");
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
    await push("status", lead({ prompt: true }, "working"));
    expect(outcomes(target), "the state it reports ended").toEqual([]);
  });

  test("a blocked refusal clears when the dialog ends", async () => {
    const { push } = web(lead({ prompt: true }, "working"), {
      writes: [() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" })],
    });
    const { target } = await render("pj-lead", undefined, "pj-blocked");
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target)).toEqual([BLOCKED]);
    await push("status", lead({ prompt: true }, "blocked"));
    expect(target.querySelector(".slot")?.getAttribute("data-control"), "the Answer line takes over").toBe("answer");
    expect(outcomes(target), "the refusal leaves the status line").toEqual([]);
    await push("status", lead({ prompt: true }, "working"));
    expect(outcomes(target), "the dialog ended: cleared").toEqual([]);
    expect(area(target, "Prompt pj-lead").value, "the draft stays").toBe("hi");
    expect(button(target, "Send").disabled, "Send is live").toBe(false);
  });

  test("a blocked refusal stays through the status lag and goes once the window and the dialog end", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-05T10:00:00Z"));
    const blocked = [BLOCKED];
    const { push } = web(lead({ prompt: true }, "working"), {
      writes: [() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" })],
    });
    const { target } = await render("pj-lead", undefined, "pj-lag");
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target)).toEqual(blocked);
    // the stream's status read still lags at working: a screen repaint and another working status keep the line
    await push("screen", { agent: "pj-lead", text: "$ dialog" });
    expect(outcomes(target), "a screen event within the window").toEqual(blocked);
    await push("status", lead({ prompt: true }, "working"));
    expect(outcomes(target), "a working status within the window").toEqual(blocked);
    // the dialog is reported, then ends after the window: the line goes
    await push("status", lead({ prompt: true }, "blocked"));
    expect(target.querySelector(".slot")?.getAttribute("data-control"), "the Answer line takes over").toBe("answer");
    expect(outcomes(target)).toEqual([]);
    vi.setSystemTime(new Date(Date.now() + BLOCKED_MS));
    await push("status", lead({ prompt: true }, "working"));
    expect(outcomes(target), "the window and the dialog have ended").toEqual([]);
    const saved = JSON.parse(sessionStorage.getItem(writesKey("pj-lag")) || "{}");
    expect(saved.sent?.["prompt pj-lead"], "the store dropped it once the window passed").toBeUndefined();
  });
  test("an indeterminate send's re-ask outlasts its page: after a switch of agent the store asks again, its answer labelled on the other console", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const project = "pj-reask-switch";
    const first = web(lead({ prompt: true }), { writes: [lost] });
    const a = await render("pj-lead", undefined, project);
    await typeAndSend(a.target, "Prompt pj-lead", "Send", "hi");
    expect(a.target.querySelector(".slot [data-state='indeterminate']"), "precondition: indeterminate").not.toBeNull();
    cleanup?.();
    cleanup = undefined;
    const other = web({ ...lead({ prompt: true }), name: "pj-l2" }, { writes: [ok("PROMPTED pj-lead")] });
    const b = await render("pj-l2", undefined, project);
    await vi.advanceTimersByTimeAsync(REASK_EVERY_MS);
    await settled();
    expect(other.sent.map((w) => [w.url, w.body.call_id]), "asked again with its own call id")
      .toEqual([["/api/v1/agent/prompt", first.sent[0].body.call_id]]);
    expect(outcomes(b.target)).toEqual(["Prompt pj-lead: PROMPTED pj-lead"]);
  });

  test("a refusal only Dismiss clears comes back with a reload: shown, and dismissable", async () => {
    web(lead({ prompt: true }));
    const project = "pj-reload-refusal";
    const why = "A lane worker takes no typed prompt: use Resume on its task.";
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: {},
      sent: {
        "prompt pj-lead": {
          target: { kind: "prompt", agent: "pj-lead" }, text: "hi", callId: "c", state: "refused", reply: "", code: "worker", why, at: 5,
        },
      },
      settled: [],
      last: "prompt pj-lead",
    }));
    const { target } = await render("pj-lead", undefined, project);
    expect(outcomes(target)).toEqual([why]);
    await click(button(target, "Dismiss"), "Dismiss");
    expect(outcomes(target)).toEqual([]);
  });

  test("unmount removes the resize listener it registered on the visual viewport", async () => {
    const vv = countViewport();
    web(lead({ prompt: true }));
    await render("pj-lead");
    expect(vv.adds, "registered on mount").toBe(1);
    cleanup?.();
    cleanup = undefined;
    expect(vv.removes, "removed when the console goes").toBe(1);
  });

  test("after unmount a focus elsewhere leaves the viewport height unset", async () => {
    const vv = countViewport();
    web(lead({ prompt: true }));
    await render("pj-lead");
    cleanup?.();
    cleanup = undefined;
    expect(document.documentElement.style.getPropertyValue("--vvh"), "cleared with the console").toBe("");
    const box = document.body.appendChild(document.createElement("textarea"));
    box.focus();
    vv.dispatchEvent(new Event("resize"));
    expect(document.documentElement.style.getPropertyValue("--vvh"), "another page's box is none of its business").toBe("");
  });
});

// jsdom loads no css: a component's own rules go in by hand (:global() unwrapped; an @media block dropped, or its
// rules kept when media names its query).
function ownCSS(source: string, media = ""): string {
  const css = source.match(/<style>([\s\S]*)<\/style>/)?.[1] ?? "";
  return css
    .replace(/@media([^{]*)\{((?:[^{}]*\{[^}]*\})*[^}]*)\}/g, (_, q: string, body: string) => (q.trim() === media ? body : ""))
    .replace(/:global\(((?:[^()]|\([^)]*\))*)\)/g, "$1");
}

function withCSS(css: string) {
  const sheet = document.head.appendChild(document.createElement("style"));
  sheet.textContent = css;
  return () => sheet.remove();
}

// scrolls is whether an element is a scroll container a person can scroll (auto or scroll on either axis).
const scrolls = (el: Element) => {
  const s = getComputedStyle(el);
  return [s.overflow, s.overflowX, s.overflowY].some((v) => v === "auto" || v === "scroll");
};
const scrollers = (root: Element) => [root, ...root.querySelectorAll("*")].filter(scrolls);

const WIDE = "(min-width: 1100px)";
const long = (n: number, word: string) => Array.from({ length: n }, (_, i) => `${word} ${i + 1}`).join("\n");

describe("the console's scroll areas: one per region", () => {
  test("on a desktop width there is no rail: the screen is the body's one column, spanning the console", async () => {
    web(lead({ prompt: true }), { detail: detail({ background: [{ pid: 100, command: "make watch", background: true, age: 60 }] } as Partial<AgentDetail>) });
    const { target } = await render("pj-lead");
    const done = withCSS(ownCSS(agentSource, WIDE));
    try {
      const body = target.querySelector<HTMLElement>(".agent-console > .body")!;
      const screen = panel(target, "screen")!;
      expect(visible(screen), "precondition: the screen view is on").toBe(true);
      expect(target.querySelector(".screen-rows")?.textContent, "precondition: the screen is drawn").toBe("$ screen");
      expect(target.querySelector("aside, .rail, [data-rail]"), "no rail").toBeNull();
      expect(getComputedStyle(body).gridTemplateColumns, "one column at the desktop width").toBe("minmax(0px, 1fr)");
      const shown = [...body.children].filter((c) => getComputedStyle(c).display !== "none");
      expect(shown, "the screen is the body's only shown child: it spans the console").toEqual([screen]);
    } finally {
      done();
    }
  });

  test("History is its tab's one scroller: a long prompt folds with Show all and its text does not scroll", async () => {
    const job = { seq: 1, kind: "job", job: "T-01/1/work", task: "T-01", agent: "pj-lead", ts: "2026-12-05T10:00:00Z", text: long(80, "step") };
    web(lead({ prompt: true }), { detail: detail({ jobs: [job] }) });
    const { target } = await render("pj-lead", "history");
    const done = withCSS(ownCSS(agentSource) + ownCSS(promptSource) + ownCSS(foldedSource));
    try {
      const history = panel(target, "history")!;
      expect(getComputedStyle(history).overflowY, "precondition: the History pane scrolls").toBe("auto");
      const pre = history.querySelector("pre.text")!;
      expect(pre.textContent, "precondition: the job's text is open").toBe(job.text);
      expect(scrollers(history), "the pane is the only scroll area").toEqual([history]);
      expect(getComputedStyle(pre).maxHeight, "no height cap on the text").not.toBe("520px");
      expect(pre.closest(".fold"), "the long text folds").not.toBeNull();
      await click(button(history, "Show all"), "Show all");
      expect(pre.closest(".fold"), "Show all unfolds it").toBeNull();
      expect(button(history, "Show less")).toBeDefined();
      expect(scrollers(history)).toEqual([history]);
    } finally {
      done();
    }
  });

  test("a long sent text folds with Show all in both sent sections, and does not scroll", async () => {
    const project = "pj-sentlong";
    const text = long(80, "sent line");
    sessionStorage.setItem(writesKey(project), JSON.stringify({
      drafts: {}, sent: {},
      settled: [{ target: { kind: "prompt", agent: "pj-lead" }, text, callId: "c1", state: "done", reply: "PROMPTED pj-lead", code: "", why: "", at: 1_000 }],
    }));
    web(lead({ prompt: true }), { detail: detail({ sent: [
      { ts: "2026-12-05T10:00:00Z", verb: "prompt", len: text.length, source: "cli", call: "cli-1", reply: "PROMPTED pj-lead", text },
    ] }) });
    const { target } = await render("pj-lead", "history", project);
    const done = withCSS(ownCSS(agentSource) + ownCSS(sentRowSource) + ownCSS(foldedSource));
    try {
      const history = panel(target, "history")!;
      expect(getComputedStyle(history).overflowY, "precondition: the History pane scrolls").toBe("auto");
      for (const title of ["Sent from this page", "Sent by the owner"]) {
        const section = history.querySelector<HTMLElement>(`section[aria-label="${title}"]`)!;
        const pre = section.querySelector<HTMLElement>("pre.stext")!;
        expect(pre.textContent, `precondition: ${title} shows the text`).toBe(text);
        expect(pre.closest(".fold"), `${title}: the long text folds`).not.toBeNull();
        expect(getComputedStyle(pre).whiteSpace, "precondition: the row's rules apply").toBe("pre-wrap");
        expect(scrollers(history), "the pane is the only scroll area").toEqual([history]);
        await click(button(section, "Show all"), "Show all");
        expect(pre.closest(".fold"), `${title}: Show all unfolds it`).toBeNull();
        expect(scrollers(history)).toEqual([history]);
      }
    } finally {
      done();
    }
  });

  test("a long unsent draft in History shows whole: no height cap, no scroll of its own", async () => {
    const { push } = web(workerOn("T-01"), { detail: detail({ agent: "pj-l1", lane: "L-01" }) });
    const { target, props } = await render("pj-l1");
    await click(button(target, "Resume T-01…"), "Resume T-01…");
    const text = long(60, "draft line");
    const box = target.querySelector<HTMLTextAreaElement>(".slot textarea")!;
    box.value = text;
    box.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
    await flush();
    await push("status", workerOn("T-02"));
    props.view = "history";
    await settled();
    const done = withCSS(ownCSS(agentSource));
    try {
      const history = panel(target, "history")!;
      expect(getComputedStyle(history).overflowY, "precondition: the History pane scrolls").toBe("auto");
      const draft = history.querySelector<HTMLElement>(".ended .etext")!;
      expect(draft.textContent, "the whole draft").toBe(text);
      expect(getComputedStyle(draft).whiteSpace, "precondition: the draft's rules apply").toBe("pre-wrap");
      expect(getComputedStyle(draft).maxHeight, "no height cap").toBe("none");
      expect(scrolls(draft), "no scroll of its own").toBe(false);
      expect(scrollers(history), "the pane is the only scroll area").toEqual([history]);
    } finally {
      done();
    }
  });
});
