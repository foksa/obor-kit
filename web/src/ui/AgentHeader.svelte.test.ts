import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createClient } from "../client/api";
import { writeTo } from "../lib/writes";
import type { AgentRow } from "../client/types";
import { tick } from "../lib/clock.svelte";
import { feed } from "../lib/feed.svelte";
import { reflowSaved, type Screen } from "../lib/screen";
import AgentHeader from "./AgentHeader.svelte";
import { button, can, click, flush, lead, ok, serve, stubBrowser, workerOn } from "./testkit";

// AgentHeader in jsdom: the status line in words (role, task chip, lane, status with its age, staleness), Interrupt
// only while the agent works or waits, one click with a mouse and two taps on a touch screen.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
  vi.useRealTimers();
  feed.rows = null;
  feed.items = [];
});

async function render(
  row: AgentRow | null,
  extra: { lane?: string; stale?: string; screen?: Screen; reflow?: boolean; show?: boolean } = {},
) {
  let ids = 0;
  const props = $state({
    project: "pj", agent: row?.name || "pj-lead", row, write: writeTo(createClient(), "pj"), newId: () => `id-${++ids}`,
    copy: null as (() => string) | null, ...extra,
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(AgentHeader, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return { target, props };
}

const words = (t: Element) => t.querySelector(".words")?.textContent;

// copied opens the ⋯ menu and takes Copy screen, giving what the clipboard got.
async function copied(target: Element, writeText: ReturnType<typeof vi.fn>): Promise<string> {
  await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
  await click([...document.querySelectorAll<HTMLElement>("[data-slot='menu-item']")].find((e) => e.textContent?.trim() === "Copy screen"), "Copy screen");
  return writeText.mock.lastCall?.[0] as string;
}

describe("AgentHeader", () => {
  test("the status line: role, task chip and lane, the status in words with its age, and a stale status read", async () => {
    stubBrowser();
    tick.now = 1000;
    const { target, props } = await render({ ...workerOn("T-07"), since: 880 }, { lane: "L-02" });
    expect(target.querySelector("h1")?.textContent).toBe("pj-l1");
    expect(target.querySelector(".sline a.chip")?.getAttribute("href")).toBe("#/t/pj/T-07");
    expect(target.querySelector(".sline")?.textContent).toContain("worker");
    expect(target.querySelector(".sline")?.textContent).toContain("lane L-02");
    expect(words(target), "agentWords at the clock's now").toBe("working 2m");
    expect(target.textContent).not.toContain("status stale");
    props.stale = "serve went away";
    await flush();
    expect(target.textContent).toContain("status stale: serve went away");
  });

  test.each([
    ["idle", lead({ interrupt: true }), false],
    ["working", lead({ interrupt: true }, "working"), true],
    ["blocked at a dialog", lead({ interrupt: true }, "blocked"), true],
    ["working, no interrupt verb", lead({ prompt: true }, "working"), false],
    ["a worker on its task", workerOn("T-01"), true],
    ["the integrator", { name: "pj-integrator", role: "integrator", status: "working", can: can({}) }, false],
  ] as [string, AgentRow, boolean][])("Interrupt shows while it can and the agent works or waits: %s", async (_, row, shown) => {
    stubBrowser();
    const { target } = await render(row);
    expect(!!button(target, "Interrupt")).toBe(shown);
  });

  test("the ⋯ menu says how the screen is read, above Copy screen", async () => {
    stubBrowser();
    const { target } = await render(lead({}), { screen: { text: "a", styled: "\x1b[1ma", format: "vt" } });
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    const label = document.querySelector("[data-slot='menu-group-label']");
    expect(label?.textContent).toBe("Screen: styled");
    expect(label?.parentElement?.textContent).toContain("Copy screen");
  });

  test("Copy screen writes what the screen view's copy gives, never the newest screen; with no view to copy it is off", async () => {
    stubBrowser();
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const { target, props } = await render(lead({}), { screen: { text: "newest", styled: "", format: "text" } });
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    const item = [...document.querySelectorAll<HTMLElement>("[data-slot='menu-item']")].find((e) => e.textContent?.trim() === "Copy screen");
    expect(item, "precondition: the menu is open").toBeDefined();
    expect(item?.getAttribute("aria-disabled"), "no view to copy: off").toBe("true");
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    props.copy = () => "held";
    await flush();
    expect(await copied(target, writeText)).toBe("held");
    expect(writeText).toHaveBeenCalledTimes(1);
  });

  test("Copy last 200 lines reads the pane's last 200 lines as text when taken and copies them", async () => {
    stubBrowser();
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const asked: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: string) => {
      asked.push(url);
      return new Response(JSON.stringify({ agent: "pj-lead", text: "line 1\nline 200", styled: "", format: "text" }),
        { status: 200, headers: { "content-type": "application/json" } });
    }));
    const { target } = await render(lead({}));
    expect(asked, "nothing read before it is taken").toEqual([]);
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    await click([...document.querySelectorAll<HTMLElement>("[data-slot='menu-item']")].find((e) => e.textContent?.trim() === "Copy last 200 lines"), "Copy last 200 lines");
    await vi.waitFor(() => expect(writeText).toHaveBeenCalledWith("line 1\nline 200"));
    expect(asked).toEqual(["/api/v1/agent/screen?project=pj&agent=pj-lead&lines=200"]);
  });

  test("the ⋯ menu's Show its input box switch is there while the screen has one, and binds show", async () => {
    stubBrowser();
    const switchItem = () =>
      [...document.querySelectorAll<HTMLElement>("[data-slot='menu-checkbox-item']")].find((e) => e.textContent?.includes("Show its input box"));
    const { target, props } = await render(lead({}), { screen: { text: "a\nb", styled: "", format: "text" }, show: false });
    const trigger = () => target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined;
    await click(trigger(), "the ⋯ trigger");
    expect(document.querySelector("[data-slot='menu-checkbox-item']"), "precondition: the menu is open").not.toBeNull();
    expect(switchItem(), "no input box: no switch").toBeUndefined();
    await click(trigger(), "the ⋯ trigger");
    expect(document.querySelector("[data-slot='menu-checkbox-item']"), "precondition: the menu is closed").toBeNull();
    props.screen = { text: "a\nb", styled: "", format: "text", chrome: { from: 1, to: 2, draft: "" } };
    await flush();
    await click(trigger(), "the ⋯ trigger");
    expect(switchItem()?.getAttribute("aria-checked")).toBe("false");
    await click(switchItem(), "Show its input box");
    expect(props.show).toBe(true);
  });

  test("the ⋯ menu's Reflow paragraphs switch, on by default, turns reflow off and this browser keeps the choice", async () => {
    stubBrowser();
    localStorage.removeItem("obor-reflow");
    expect(reflowSaved(), "nothing kept: on").toBe(true);
    const { target, props } = await render(lead({}), { reflow: true });
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    const item = [...document.querySelectorAll<HTMLElement>("[data-slot='menu-checkbox-item']")].find((e) =>
      e.textContent?.includes("Reflow paragraphs"),
    );
    expect(item?.getAttribute("aria-checked")).toBe("true");
    await click(item, "Reflow paragraphs");
    try {
      expect(props.reflow).toBe(false);
      expect(localStorage.getItem("obor-reflow")).toBe("off");
      expect(reflowSaved()).toBe(false);
    } finally {
      localStorage.removeItem("obor-reflow");
    }
  });

  test("with a mouse one click interrupts", async () => {
    stubBrowser();
    const sent = serve(ok("INTERRUPTED pj-lead"));
    const { target } = await render(lead({ interrupt: true }, "working"));
    await click(button(target, "Interrupt"), "Interrupt");
    expect(sent).toEqual([{ url: "/api/v1/agent/interrupt", body: { project: "pj", agent: "pj-lead", call_id: "id-1" } }]);
  });

  test("on a touch screen the first tap arms Interrupt for 3 s, the second sends; an armed one lapses", async () => {
    stubBrowser((q) => q.includes("pointer: coarse"));
    const sent = serve(ok("INTERRUPTED pj-lead"));
    const { target } = await render(lead({ interrupt: true }, "working"));
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    button(target, "Interrupt").click();
    flushSync();
    expect(sent, "the first tap sends nothing").toEqual([]);
    expect(button(target, "Tap again to interrupt")?.hasAttribute("data-armed")).toBe(true);
    vi.advanceTimersByTime(3000);
    flushSync();
    expect(button(target, "Interrupt"), "lapsed").toBeDefined();
    button(target, "Interrupt").click();
    flushSync();
    button(target, "Tap again to interrupt").click();
    vi.useRealTimers();
    await flush();
    expect(sent.map((w) => w.url)).toEqual(["/api/v1/agent/interrupt"]);
    expect(button(target, "Interrupt"), "disarmed after sending").toBeDefined();
  });
  test("the name is the button that opens the switcher, its badge counting the other agents waiting in every project", async () => {
    stubBrowser();
    const { target, props } = await render(lead({}));
    const name = () => target.querySelector<HTMLElement>("h1 button");
    expect(name()?.getAttribute("aria-label")).toBe("Switch agent: pj-lead");
    expect(target.querySelector("h1 .waiting"), "no badge while none waits").toBeNull();
    feed.rows = [
      { ...lead({}, "blocked"), project: "pj" },
      { ...workerOn("T-01"), project: "pj", status: "blocked" },
      { ...lead({}), project: "qx", name: "qx-lead", waits: "owner" },
      { ...lead({}, "working"), project: "qx", name: "qx-l1" },
    ];
    const waits = (project: string, agent: string) =>
      ({ project, kind: "waiting" as const, agent, why: "waiting for you", url: `#/a/${project}/${agent}` });
    feed.items = [waits("pj", "pj-lead"), waits("pj", "pj-l1"), waits("qx", "qx-lead")];
    props.row = lead({}, "blocked");
    await flush();
    expect(target.querySelector("h1 .waiting")?.textContent).toBe("2");
    expect(name()?.getAttribute("aria-label")).toBe("Switch agent: pj-lead, 2 others waiting");
    expect(document.querySelector(".agent-picker"), "closed before the click").toBeNull();
    await click(name() ?? undefined, "the name");
    const picker = document.querySelector(".agent-picker");
    expect(picker, "the switcher opened").not.toBeNull();
    expect(picker!.closest("h1"), "its panel is outside the heading").toBeNull();
    expect(picker?.querySelector("[aria-current='page'] .nm")?.textContent).toBe("pj-lead");
    expect([...picker!.querySelectorAll("section h3")].map((h) => h.textContent)).toEqual(["Waiting for you", "Other projects"]);
  });
});
