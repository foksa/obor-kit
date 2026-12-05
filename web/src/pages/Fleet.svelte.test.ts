import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { ProjectsEntry } from "../client/types";
import Fleet from "./Fleet.svelte";
import { flush, json, stubBrowser } from "../ui/testkit";

// The fleet page in jsdom on a stubbed /api/projects: a project card's waiting chip links to the agent's console and
// is labelled Answer.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
});

const entry = (over: Partial<ProjectsEntry>): ProjectsEntry => ({
  name: "pj", root: "/w/pj", up: true, busy: 0, working: 0, free: 2, needs_you: 0, queue: 0, running: [], roles: [],
  waiting: [], background: 0, lanes: [], events: [], ...over,
});

async function render(list: ProjectsEntry[]) {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url === "/api/projects") return json(200, list);
    throw new Error("unexpected " + url);
  }));
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(Fleet, { target, props: {} });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  for (let i = 0; i < 5 && !target.querySelector(".proj-card"); i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  return target;
}

describe("the fleet page", () => {
  test("a waiting chip: labelled Answer, opening the agent's console, its wait in words", async () => {
    const t = await render([entry({ waiting: [{ agent: "pj-l1", role: "worker", lane: "L-01", blocked: true, note: "question: Layout" }] })]);
    const chips = [...t.querySelectorAll<HTMLAnchorElement>("[aria-label='Waiting for you'] a.wait")];
    expect(chips.length, "precondition: one chip").toBe(1);
    expect(chips[0].querySelector(".act")?.textContent).toBe("Answer");
    expect(chips[0].getAttribute("href")).toBe("#/a/pj/pj-l1");
    expect(chips[0].textContent).toContain("waiting for you: pj-l1");
  });
});
