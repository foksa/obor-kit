import { mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import type { AgentRow } from "../client/types";
import AgentStrip from "./AgentStrip.svelte";
import { can, flush } from "./testkit";

// AgentStrip in jsdom: a project's running agents as one row of cards, waiting first, then working, then idle, each
// a link to its console with its status in words; stopped agents are not in it.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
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
  test("waiting first (at a dialog or on the owner), then working, then idle, each in serve's order; no stopped agent", async () => {
    const t = await render([
      row("pj-lead", "lead", "idle"),
      row("pj-l1", "worker", "working", { task: "T-01" }),
      row("pj-adv", "role", "stopped"),
      row("pj-l2", "worker", "blocked", { task: "T-02", since: now() - 40 }),
      row("pj-rev", "role", "working"),
      row("pj-l3", "worker", "idle", { task: "T-03", waits: "owner", waits_since: now() - 120 }),
      row("pj-gone", "role", ""),
    ]);
    expect(cards(t).map((c) => c.dataset.agent)).toEqual(["pj-l2", "pj-l3", "pj-l1", "pj-rev", "pj-lead"]);
    const words = cards(t).map((c) => c.querySelector(".st")?.textContent?.trim());
    expect(words).toEqual(["waiting for you 40s", "waiting for you 2m", "working", "working", "idle"]);
    expect(cards(t)[0].getAttribute("href"), "a card opens the console").toBe("#/a/pj/pj-l2");
    expect(cards(t)[0].textContent, "a worker's card names its task").toContain("T-02");
    expect(t.querySelector("ul.strip")?.children.length, "one list of cards").toBe(5);
  });

  test("no running agent: a line, no cards", async () => {
    const t = await render([row("pj-adv", "role", "stopped")]);
    expect(cards(t)).toEqual([]);
    expect(t.textContent).toContain("No agent runs now.");
  });
});
