import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { AgentRow, ProjectView, ProjectsEntry } from "../client/types";
import Project from "./Project.svelte";
import { can, flush, json, stubBrowser } from "../ui/testkit";

// The project page in jsdom on a stubbed obor web: the projects list's blocked agents are rows of "Needs you" beside
// its records, counted with them, its recorded waits rows of "Waiting for you", and /api/v1/agents' running agents
// are the Agents strip under them.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
});

const view = (over: Partial<ProjectView> = {}): ProjectView => ({
  serve: { up: true, terminal: true, project: true, merging: true }, running: [], pending: [], lanes: [], tasks: {},
  agents: [], roles: [], needs_you: [], full_check: null, paused: null, messages: [],
  queue: { scratch: null, merge: [], waiting: [], review: [], outbox: [], pause: null, nightly: null }, events: [], ...over,
});

const entry = (over: Partial<ProjectsEntry>): ProjectsEntry => ({
  name: "pj", root: "/w/pj", up: true, busy: 0, working: 0, free: 2, needs_you: 0, queue: 0, shown_new: 0, running: [], roles: [],
  waiting: [], background: 0, lanes: [], muted: false, mute_until: 0, zone: "CET", offset: 3600, events: [], ...over,
});

// web answers the page's reads by route; the list feed stays open, sending nothing, until the page goes.
function web(v: ProjectView, list: ProjectsEntry[], agents: AgentRow[]) {
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit = {}) => {
    if (url.startsWith("/api/cursor?")) return Promise.resolve(json(200, { seq: 1 }));
    if (url === "/api/v1/feed/stream") {
      return new Promise((_, reject) => init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))));
    }
    if (url.startsWith("/api/view?")) return Promise.resolve(json(200, v));
    if (url === "/api/projects") return Promise.resolve(json(200, list));
    if (url === "/api/v1/agents?project=pj") return Promise.resolve(json(200, agents));
    return Promise.reject(new Error("unexpected " + url));
  }));
}

async function render() {
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(Project, { target, props: { project: "pj" } });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  for (let i = 0; i < 10 && !target.querySelector(".acard, .wrow"); i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  for (let i = 0; i < 3; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  return target;
}

const section = (t: Element, name: string) => t.querySelector<HTMLElement>(`section[aria-label='${name}']`);

describe("the project page", () => {
  test("Needs you: a record and a waiting agent's row, counted together; the Agents strip under it, the lead first", async () => {
    web(
      view({ needs_you: [{ task: "T-09", reason: "red gate", since: 1000 }] as ProjectView["needs_you"] }),
      [entry({ name: "other", waiting: [{ agent: "other-lead", role: "lead", blocked: true }] }),
        entry({ waiting: [{ agent: "pj-l1", role: "worker", lane: "L-01", blocked: true, note: "question: Layout" }] })],
      [{ name: "pj-lead", role: "lead", status: "idle", can: can({}) },
        { name: "pj-l1", role: "worker", task: "T-01", status: "blocked", can: can({}) }],
    );
    const t = await render();
    const needs = section(t, "Needs you");
    expect(needs, "precondition: the section").not.toBeNull();
    expect(needs!.querySelector(".count")?.textContent, "one record + one waiting agent").toBe("2");
    expect([...needs!.querySelectorAll(".wrow")].map((r) => (r as HTMLElement).dataset.agent), "this project's only").toEqual(["pj-l1"]);
    expect(needs!.querySelector(".wrow a.btn")?.textContent).toBe("Answer");
    const strip = section(t, "Agents");
    expect(strip, "the strip").not.toBeNull();
    expect(needs!.compareDocumentPosition(strip!) & Node.DOCUMENT_POSITION_FOLLOWING, "under Needs you").toBeTruthy();
    expect([...strip!.querySelectorAll<HTMLElement>(".acard")].map((c) => c.dataset.agent)).toEqual(["pj-lead", "pj-l1"]);
  });

  test("a lead's recorded wait alone: not in Needs you, its row under Waiting for you in the waiting tone; the empty state names questions and dialogs", async () => {
    web(view(), [entry({ waiting: [{ agent: "pj-lead", role: "lead", waits: "owner", waits_since: 1000, waits_why: "pick a layout" }] })], []);
    const t = await render();
    const waits = section(t, "Waiting for you");
    expect(waits, "precondition: the section").not.toBeNull();
    expect(section(t, "Needs you"), "no Needs you section").toBeNull();
    expect(waits!.querySelector(".count")?.textContent).toBe("1");
    expect([...waits!.querySelectorAll<HTMLElement>(".wrow")].map((r) => r.dataset.agent)).toEqual(["pj-lead"]);
    expect(waits!.querySelector(".wrow a.btn")?.textContent, "its action").toBe("Reply");
    expect(waits!.querySelector(".wrow .dot")?.getAttribute("title")).toBe("waiting for you");
    expect((waits!.querySelector(".wrow .dot") as HTMLElement).style.background, "the waiting tone").toContain("--wait");
    const banner = [...t.querySelectorAll(".banner.ok")].find((b) => b.textContent?.includes("Nothing needs you"));
    expect(banner, "the empty state").toBeDefined();
    expect(banner!.textContent).toContain("Questions, dialogs");
    expect(banner!.textContent).not.toContain("waiting for you");
    expect(banner!.compareDocumentPosition(waits!) & Node.DOCUMENT_POSITION_FOLLOWING, "Waiting for you below it").toBeTruthy();
  });

  test("an agent blocked at a dialog with a recorded wait too: listed once, in Needs you, in the needs-you colour", async () => {
    web(view(), [entry({ waiting: [
      { agent: "pj-lead", role: "lead", blocked: true, since: 1000, waits: "owner", waits_since: 900, waits_why: "pick a layout" },
    ] })], []);
    const t = await render();
    const needs = section(t, "Needs you");
    expect(needs, "precondition: the section").not.toBeNull();
    expect(needs!.querySelector(".count")?.textContent).toBe("1");
    expect([...t.querySelectorAll<HTMLElement>(".wrow")].map((r) => r.dataset.agent), "listed once").toEqual(["pj-lead"]);
    expect(section(t, "Waiting for you"), "no Waiting for you section").toBeNull();
    expect(needs!.querySelector(".wrow .dot")?.getAttribute("title")).toBe("needs you");
    expect((needs!.querySelector(".wrow .dot") as HTMLElement).style.background, "the needs-you colour").toContain("--bad");
    expect(needs!.querySelector(".wrow a.btn")?.textContent).toBe("Answer");
  });

  test("the Lead button beside the title: the lead's console, with its status dot", async () => {
    web(view({ lead: { role: "lead", agent: "pj-lead", status: "working", age: 30 } }), [entry({})], []);
    const t = await render();
    const btn = t.querySelector<HTMLAnchorElement>(".page-head a.lead-btn");
    expect(btn, "precondition: the button in the head").not.toBeNull();
    expect(btn!.previousElementSibling?.tagName, "beside the title").toBe("H1");
    expect(btn!.textContent?.trim()).toBe("Lead");
    expect(btn!.getAttribute("href"), "the lead's console").toBe("#/a/pj/pj-lead");
    expect(btn!.querySelector(".dot")?.getAttribute("title"), "its status dot").toBe("working");
  });
});
