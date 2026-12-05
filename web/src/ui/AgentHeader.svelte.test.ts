import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createClient } from "../client/api";
import { writeTo } from "../client/session";
import type { AgentRow } from "../client/types";
import { tick } from "../lib/clock.svelte";
import AgentHeader from "./AgentHeader.svelte";
import { reflowSaved, type Screen } from "./ScreenView.svelte";
import { button, can, click, flush, lead, ok, serve, stubBrowser, workerOn } from "./testkit";

// AgentHeader in jsdom: the status line in words (role, task chip, lane, status with its age, staleness), Interrupt
// only while the agent works or waits, one click with a mouse and two taps on a touch screen.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

async function render(row: AgentRow | null, extra: { lane?: string; stale?: string; screen?: Screen; reflow?: boolean } = {}) {
  let ids = 0;
  const props = $state({
    project: "pj", agent: row?.name || "pj-lead", row, write: writeTo(createClient(), "pj"), newId: () => `id-${++ids}`,
    ...extra,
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

describe("AgentHeader", () => {
  test("the status line: role, task chip and lane, the status in words with its age, and a stale status read", async () => {
    stubBrowser();
    tick.now = 1000;
    const { target, props } = await render({ ...workerOn("T-07"), since: 880 }, { lane: "L-02" });
    expect(target.querySelector("h1")?.textContent).toBe("pj-l1");
    expect(target.querySelector(".sline a.chip")?.getAttribute("href")).toBe("#/t/pj/T-07");
    expect(target.querySelector(".sline")?.textContent).toContain("worker");
    expect(target.querySelector(".sline")?.textContent).toContain("lane L-02");
    expect(words(target)).toBe("working 2m");
    props.row = { ...lead({}, "blocked"), since: 960 };
    await flush();
    expect(words(target)).toBe("waiting for you 40s");
    props.row = { ...lead({}), status: undefined };
    await flush();
    expect(words(target)).toBe("not running");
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
});
