import { mount, unmount } from "svelte";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { AgentRow } from "../client/types";
import AgentStrip from "./AgentStrip.svelte";
import { can, flush } from "./testkit";

// AgentStrip in jsdom: a project's running agents as one row of cards, the lead first, then waiting, working and
// idle, each a link to its console with its status in words; stopped agents are not in it.

// The clock stands still (Date alone: the render's timers run), half a second into a second a minute after the real
// one, so it is past the page's tick (clock.svelte, read at import) and a card's age is the test's own, never a second
// later.
beforeEach(() => {
  const at = Math.floor(Date.now() / 1000) * 1000 + 60_500;
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(at);
});

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.useRealTimers();
});

async function render(rows: AgentRow[]) {
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(AgentStrip, { target, props: { project: "pj", rows } });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return target;
}

const row = (name: string, role: string, status: string, over: Partial<AgentRow> = {}): AgentRow =>
  ({ name, role, status, can: can({}), ...over });
const cards = (t: Element) => [...t.querySelectorAll<HTMLAnchorElement>("a.acard")];
const now = () => Math.floor(Date.now() / 1000);

describe("AgentStrip", () => {
  test("an idle lead first, then waiting, working, idle, each in serve's order; no stopped agent", async () => {
    const t = await render([
      row("pj-lead", "lead", "idle"),
      row("pj-l1", "worker", "working", { task: "T-01" }),
      row("pj-adv", "role", "stopped"),
      row("pj-l2", "worker", "blocked", { task: "T-02", since: now() - 40 }),
      row("pj-rev", "role", "working"),
      row("pj-l3", "worker", "idle", { task: "T-03", waits: "owner", waits_since: now() - 120 }),
      row("pj-gone", "role", ""),
    ]);
    expect(cards(t).map((c) => c.dataset.agent)).toEqual(["pj-lead", "pj-l2", "pj-l3", "pj-l1", "pj-rev"]);
    expect(cards(t)[1].querySelector(".st")?.textContent?.trim(), "a card's status in words: agentWords").toBe("needs you 40s");
    expect(cards(t)[1].getAttribute("href"), "a card opens the console").toBe("#/a/pj/pj-l2");
    expect(cards(t)[1].textContent, "a worker's card names its task").toContain("T-02");
    expect(t.querySelector("ul.strip")?.children.length, "one list of cards").toBe(5);
  });

  test("a waiting lead is first too", async () => {
    const t = await render([
      row("pj-l1", "worker", "working", { task: "T-01" }),
      row("pj-lead", "lead", "idle", { waits: "owner", waits_since: now() - 10 }),
    ]);
    expect(cards(t).map((c) => c.dataset.agent)).toEqual(["pj-lead", "pj-l1"]);
  });

  test("no lead row: waiting, working, idle, each in serve's order", async () => {
    const t = await render([
      row("pj-l1", "worker", "idle"),
      row("pj-l2", "worker", "working"),
      row("pj-l3", "worker", "blocked"),
    ]);
    expect(cards(t).map((c) => c.dataset.agent)).toEqual(["pj-l3", "pj-l2", "pj-l1"]);
  });

  test("no running agent: a line, no cards", async () => {
    const t = await render([row("pj-adv", "role", "stopped")]);
    expect(cards(t)).toEqual([]);
    expect(t.textContent).toContain("No agent runs now.");
  });
});
