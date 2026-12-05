import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { ProjectsEntry } from "../client/types";
import Fleet from "./Fleet.svelte";
import { flush, json, stubBrowser } from "../ui/testkit";

// The fleet page in jsdom on a stubbed /api/projects: a project card's waiting chip links to the agent's console and
// is labelled by its wait: Answer at a dialog, Resume for an interrupted worker, Reply for the lead's owner wait.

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
  test("waiting chips open the agent's console and say the wait's action: a dialog Answer, an interrupted worker Resume, the lead's owner wait Reply", async () => {
    const t = await render([entry({ waiting: [
      { agent: "pj-l1", role: "worker", lane: "L-01", blocked: true, note: "question: Layout" },
      { agent: "pj-l2", role: "worker", lane: "L-02", waits: "owner", waits_why: "you interrupted it" },
      { agent: "pj-lead", role: "lead", waits: "owner", waits_why: "pick a layout" },
    ] })]);
    const chips = [...t.querySelectorAll<HTMLAnchorElement>("[aria-label='Waiting for you'] a.wait")];
    expect(chips.length, "precondition: three chips").toBe(3);
    expect(chips.map((c) => c.getAttribute("href"))).toEqual(["#/a/pj/pj-l1", "#/a/pj/pj-l2", "#/a/pj/pj-lead"]);
    expect(chips.map((c) => c.querySelector(".act")?.textContent)).toEqual(["Answer", "Resume", "Reply"]);
    expect(chips[0].textContent).toContain("waiting for you: pj-l1");
  });
});
