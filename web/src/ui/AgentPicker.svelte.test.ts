import { createRawSnippet, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import type { AgentRow, Attention } from "../client/types";
import { feed } from "../lib/feed.svelte";
import AgentPicker from "./AgentPicker.svelte";
import { can, click, flush, stubBrowser } from "./testkit";

// AgentPicker in jsdom on the list feed's rows: the shown project's agents grouped (waiting first with its word, then
// working, idle, stopped) and the other projects' waiting agents, a filter over name, role, task and project, picking
// opens the console URL; a Popover with a mouse on a wide screen, a Drawer on a phone.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
  feed.rows = null;
  feed.items = [];
  location.hash = "";
});

const row = (project: string, name: string, role: string, status: string, more: Partial<AgentRow> = {}): AgentRow =>
  ({ project, name, role, status, can: can({}), ...more });

const ROWS: AgentRow[] = [
  row("pj", "pj-lead", "lead", "idle"),
  row("pj", "pj-l1", "worker", "working", { task: "T-07" }),
  row("pj", "pj-l2", "worker", "blocked", { task: "T-08" }),
  row("pj", "pj-l3", "worker", ""),
  row("pj", "pj-advisor", "advisor", "idle", { waits: "owner", waits_why: "interrupted" }),
  row("qx", "qx-lead", "lead", "blocked"),
  row("qx", "qx-l1", "worker", "working", { task: "T-01" }),
  row("pj", "pj-l5", "worker", "blocked", { task: "T-09" }),
];

// Serve's attention items decide who waits: pj-l5's pane says blocked but serve names no wait for it, and a needs-you
// item names no agent.
const waitingItem = (project: string, agent: string): Attention =>
  ({ project, kind: "waiting", agent, why: "waiting for you", url: `#/a/${project}/${agent}` });
const ITEMS: Attention[] = [
  waitingItem("pj", "pj-l2"), waitingItem("pj", "pj-advisor"), waitingItem("qx", "qx-lead"),
  { project: "pj", kind: "needs_you", task: "T-07", why: "red gate", url: "#/t/pj/T-07" },
];

async function render(narrow = false) {
  stubBrowser((q) => narrow && q.includes("max-width: 700px"));
  feed.rows = ROWS;
  feed.items = ITEMS;
  const target = document.body.appendChild(document.createElement("div"));
  const children = createRawSnippet(() => ({ render: () => "<span>pj-l1</span>" }));
  const c = mount(AgentPicker, { target, props: { project: "pj", agent: "pj-l1", label: "Switch agent: pj-l1", children } });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  await click(target.querySelector<HTMLElement>("[aria-label='Switch agent: pj-l1']") ?? undefined, "the trigger");
  return target;
}

const panel = () => document.querySelector<HTMLElement>(".agent-picker");
// shown is each group of the open picker as [its title, the agent names, their words].
const shown = () =>
  [...panel()!.querySelectorAll("section")].map((s) => [
    s.querySelector("h3")?.textContent,
    [...s.querySelectorAll(".nm")].map((n) => n.textContent),
    [...s.querySelectorAll(".pick")].map((a) => a.querySelector(".word")?.textContent ?? ""),
  ]);

async function filter(text: string) {
  const input = panel()!.querySelector<HTMLInputElement>("input[aria-label='Filter agents']");
  expect(input, "the filter box").not.toBeNull();
  input!.value = text;
  input!.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  await flush();
}

describe("AgentPicker", () => {
  test("groups the project's agents serve says wait first with their word, then working, idle, stopped, then other projects' waiting", async () => {
    await render();
    expect(panel()?.getAttribute("data-slot")).toBe("popover-content");
    expect(shown()).toEqual([
      ["Waiting for you", ["pj-l2", "pj-advisor"], ["dialog", "waits"]],
      ["Working", ["pj-l1"], [""]],
      ["Idle", ["pj-lead", "pj-l5"], ["", ""]],
      ["Stopped", ["pj-l3"], [""]],
      ["Other projects", ["qx-lead"], ["dialog"]],
    ]);
    expect(panel()!.querySelector("[aria-current='page'] .nm")?.textContent).toBe("pj-l1");
  });

  test("the filter keeps the agents whose name, role or task holds it, and names another project's agents", async () => {
    await render();
    await filter("T-08");
    expect(shown()).toEqual([["Waiting for you", ["pj-l2"], ["dialog"]]]);
    await filter("qx");
    expect(shown()).toEqual([["Other projects", ["qx-lead", "qx-l1"], ["dialog", ""]]]);
    await filter("nobody");
    expect(shown()).toEqual([]);
    expect(panel()!.textContent).toContain("No agent matches.");
  });

  test("picking an agent opens its console URL and closes the picker; Enter in the filter opens the first shown", async () => {
    await render();
    const link = [...panel()!.querySelectorAll<HTMLAnchorElement>(".pick")].find((a) => a.textContent?.includes("qx-lead"));
    expect(link?.getAttribute("href")).toBe("#/a/qx/qx-lead");
    await click(link, "qx-lead");
    await new Promise((r) => setTimeout(r, 0));
    expect(location.hash).toBe("#/a/qx/qx-lead");
    expect(panel(), "the picker closed").toBeNull();

    await click(document.querySelector<HTMLElement>("[aria-label='Switch agent: pj-l1']") ?? undefined, "the trigger");
    await filter("lead");
    panel()!.querySelector("form")!.requestSubmit();
    await flush();
    expect(location.hash).toBe("#/a/pj/pj-lead");
  });

  test("on a phone the picker is a Drawer", async () => {
    await render(true);
    expect(panel()?.getAttribute("data-slot")).toBe("drawer-content");
    expect(shown()[0][1]).toEqual(["pj-l2", "pj-advisor"]);
  });
});
