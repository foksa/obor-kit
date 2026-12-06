import { mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import App from "./App.svelte";
import type { AgentRow, Attention, ProjectsEntry } from "./client/types";
import { feed } from "./lib/feed.svelte";
import { can, flush, stubBrowser } from "./ui/testkit";

// The shell in jsdom, every read left unanswered: on an agent's console the shell is held to the viewport (it does not
// scroll), and under 700 px the console's header stands in for the top bar; every other page keeps it.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
  location.hash = "";
  feed.rows = null;
  feed.items = [];
});

async function at(hash: string, narrow: boolean) {
  stubBrowser((q) => narrow && q.includes("max-width: 700px"));
  vi.stubGlobal("fetch", vi.fn(() => new Promise(() => {})));
  location.hash = hash;
  await new Promise((r) => setTimeout(r, 0));
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(App, { target });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return target;
}

describe("the shell on an agent's console", () => {
  test("under 700 px the agent route has no top bar, and its shell is held to the viewport", async () => {
    const t = await at("#/a/pj/pj-lead", true);
    expect(t.querySelector(".agent-console"), "the console is shown").not.toBeNull();
    expect(t.querySelector("header.top")).toBeNull();
    expect(t.querySelector(".shell")?.hasAttribute("data-console")).toBe(true);
  });

  test("under 700 px another page keeps the top bar and scrolls as a document", async () => {
    const t = await at("#/p/pj", true);
    expect(t.querySelector("header.top")).not.toBeNull();
    expect(t.querySelector(".shell")?.hasAttribute("data-console")).toBe(false);
  });

  test("wider, the agent route keeps the top bar (crumbs and the jump box), its shell still held", async () => {
    const t = await at("#/a/pj/pj-lead/history", false);
    expect(t.querySelector("header.top .crumbs")?.textContent).toContain("agent pj-lead");
    expect(t.querySelector(".shell")?.hasAttribute("data-console")).toBe(true);
  });
});

// The shell's way to an agent on a stubbed obor web: /api/projects answers the projects, the list feed sends its agents
// event and stays open, every other read is left unanswered.

// project is one /api/projects row: its needs-you facts, its agents blocked at a dialog and its agents with a recorded
// wait on the owner.
const project = (name: string, needs_you: number, blocked: string[], waits: string[] = []): ProjectsEntry => ({
  name, root: "/x/" + name, up: true, busy: 0, working: 0, free: 1, needs_you, queue: 0, running: [], roles: [],
  waiting: [...blocked.map((agent) => ({ agent, role: "worker", blocked: true })),
    ...waits.map((agent) => ({ agent, role: "lead", waits: "owner", waits_why: "pick a layout" }))],
  background: 0, lanes: [], events: [],
});
const row = (p: string, name: string, status: string, more: Partial<AgentRow> = {}): AgentRow =>
  ({ project: p, name, role: "worker", status, can: can({}), ...more });

const ROWS: AgentRow[] = [
  row("pj", "pj-lead", "idle", { role: "lead" }),
  row("pj", "pj-l1", "working"),
  row("pj", "pj-l2", "blocked"),
  row("pj", "pj-l3", ""),
  row("pj", "pj-adv", "idle", { role: "advisor", waits: "owner" }),
  row("pj", "pj-l4", "stopped"),
  row("qx", "qx-lead", "blocked", { role: "lead" }),
];
// ITEMS is serve's attention for ROWS: the agents it says wait.
const ITEMS: Attention[] = ([["pj", "pj-l2", true], ["pj", "pj-adv", false], ["qx", "qx-lead", true]] as const).map(([project, agent, blocked]) =>
  ({ project, kind: "waiting", agent, ...(blocked ? { blocked } : {}), why: blocked ? "needs you" : "waiting for you", url: `#/a/${project}/${agent}` }));

function sse(events: [string, unknown][], signal?: AbortSignal | null): Response {
  const enc = new TextEncoder();
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      for (const [e, d] of events) c.enqueue(enc.encode(`event: ${e}\ndata: ${JSON.stringify(d)}\n\n`));
      signal?.addEventListener("abort", () => c.error(new DOMException("aborted", "AbortError")));
    },
  });
  return new Response(body, { status: 200, headers: { "Content-Type": "text/event-stream" } });
}

async function shell(hash: string, projects: ProjectsEntry[], rows = ROWS) {
  stubBrowser();
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit) => {
    if (url === "/api/projects") return Promise.resolve(new Response(JSON.stringify(projects), { status: 200 }));
    if (url === "/api/v1/feed/stream") return Promise.resolve(sse([["agents", rows], ["attention", ITEMS]], init.signal));
    return new Promise(() => {});
  }));
  location.hash = hash;
  await new Promise((r) => setTimeout(r, 0));
  const t = document.body.appendChild(document.createElement("div"));
  const c = mount(App, { target: t });
  cleanup = () => {
    unmount(c);
    t.remove();
  };
  const listed = () => t.querySelectorAll(".side a[href^='#/p/']").length === projects.length;
  for (let i = 0; i < 10 && !(feed.rows && listed()); i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  expect(feed.rows, "the feed's agents arrived").toEqual(rows);
  expect(feed.items, "the feed's attention arrived").toEqual(ITEMS);
  expect(listed(), "the projects list arrived").toBe(true);
  return t;
}

// sidebarAgents is the Agents group's rows (its Lead item only): each name and its word.
const sidebarAgents = (t: Element) =>
  [...t.querySelectorAll<HTMLAnchorElement>(".side a.item.sub")].filter((a) => a.getAttribute("href")?.startsWith("#/a/"))
    .map((a) => [a.querySelector(".nm")?.textContent, a.querySelector(".word")?.textContent ?? ""]);

describe("the shell's way to an agent", () => {
  test("the sidebar's Agents group holds only the Lead item, opening its console: no other agent, no + n stopped", async () => {
    const t = await shell("#/p/pj", [project("pj", 0, []), project("qx", 0, [])]);
    expect(feed.rows!.filter((r) => r.project === "pj").length, "the shown project has other agents").toBeGreaterThan(1);
    expect(sidebarAgents(t)).toEqual([["Lead", ""]]);
    const item = t.querySelector<HTMLAnchorElement>(".side a.item.sub[href^='#/a/']");
    expect(item?.getAttribute("href")).toBe("#/a/pj/pj-lead");
    expect(item?.previousElementSibling?.textContent).toBe("Agents");
    expect(t.querySelector(".side .more")).toBeNull();
    expect(t.querySelector(".side")?.textContent).not.toContain("stopped");
    expect(document.title).toBe("pj · obor");
  });

  test("the Lead item stays while the lead is stopped", async () => {
    const rows = [row("pj", "pj-lead", "", { role: "lead" }), ...ROWS.slice(1)];
    const t = await shell("#/p/pj", [project("pj", 0, []), project("qx", 0, [])], rows);
    expect(sidebarAgents(t)).toEqual([["Lead", ""]]);
    expect(t.querySelector(".side a.item.sub[href='#/a/pj/pj-lead'] .dot")?.getAttribute("title")).toBe("stopped");
  });

  test("the Lead item says its waiting word while the lead waits", async () => {
    const t = await shell("#/p/qx", [project("pj", 0, []), project("qx", 0, [])]);
    expect(sidebarAgents(t)).toEqual([["Lead", "dialog"]]);
  });

  test("a project's badge counts needs-you plus blocked agents in red; a lead's recorded wait alone is an amber badge, a waiting dot, and not in the tab title's count", async () => {
    const t = await shell("#/p/pj", [project("pj", 1, ["pj-l2"], ["pj-lead"]), project("qx", 0, [], ["qx-lead"]), project("zz", 0, [])]);
    const badge = (name: string) => t.querySelector(`.side a[href='#/p/${name}'] .badge`);
    const dot = (name: string) => t.querySelector(`.side a[href='#/p/${name}'] .dot`);
    expect(badge("pj")?.textContent, "the fact and the blocked worker, not the lead's wait").toBe("2");
    expect(badge("pj")?.classList.contains("bad")).toBe(true);
    expect(dot("pj")?.getAttribute("title")).toBe("needs-you");
    expect(badge("qx")?.textContent).toBe("1");
    expect(badge("qx")?.classList.contains("wait")).toBe(true);
    expect(badge("qx")?.classList.contains("bad")).toBe(false);
    expect(dot("qx")?.getAttribute("title")).toBe("waiting");
    expect(badge("zz")).toBeNull();
    expect(document.title, "the global count: needs you only").toBe("(2) pj · obor");
  });

  test("⌘K then an agent's name opens its console, in another project too", async () => {
    const t = await shell("#/p/pj", [project("pj", 0, []), project("qx", 0, [])]);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true }));
    const box = t.querySelector<HTMLInputElement>(".jump input");
    expect(document.activeElement, "⌘K focuses the jump box").toBe(box);
    box!.value = "qx-lead";
    box!.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await flush();
    box!.form!.requestSubmit();
    await flush();
    expect(location.hash).toBe("#/a/qx/qx-lead");
  });
});
