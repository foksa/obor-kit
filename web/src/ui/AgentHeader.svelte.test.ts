import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createClient } from "../client/api";
import { writeTo } from "../lib/writes";
import type { AgentRow } from "../client/types";
import { tick } from "../lib/clock.svelte";
import { feed } from "../lib/feed.svelte";
import AgentHeader from "./AgentHeader.svelte";
import { button, can, click, flush, lead, ok, serve, stubBrowser, workerOn } from "./testkit";

// AgentHeader in jsdom: the status line in words (role, task chip, lane, status with its age, staleness), Interrupt
// only while the agent works or waits, one click with a mouse and two taps on a touch screen, and no ⋯ menu.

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
  extra: { lane?: string; stale?: string } = {},
) {
  let ids = 0;
  const props = $state({
    project: "pj", agent: row?.name || "pj-lead", row, write: writeTo(createClient(), "pj"), newId: () => `id-${++ids}`, ...extra,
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

  test("the header has no ⋯ menu", async () => {
    stubBrowser();
    const { target } = await render(lead({ interrupt: true }, "working"));
    expect(button(target, "Interrupt"), "precondition: the header's actions are drawn").toBeDefined();
    expect(target.querySelector("[data-slot='menu-trigger'], [aria-label^='More for']")).toBeNull();
    expect([...target.querySelectorAll(".acts button")].map((b) => b.textContent?.trim())).toEqual(["Interrupt"]);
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
