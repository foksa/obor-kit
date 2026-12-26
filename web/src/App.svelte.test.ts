import { mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import App from "./App.svelte";
import appSource from "./App.svelte?raw";
import type { AgentRow, Attention, ProjectsEntry, Shown, Waiting } from "./client/types";
import { api, HIDDEN_GRACE_MS } from "./lib/client";
import { feed } from "./lib/feed.svelte";
import { projects as projectsList } from "./lib/projects.svelte";
import { browserOffset } from "./lib/settings";
import { can, flush, ownCSS, stubBrowser, withCSS } from "./ui/testkit";

// The shell in jsdom, every read left unanswered: on an agent's console the shell is held to the viewport (it does not
// scroll), and under 700 px the console's header stands in for the top bar; every other page keeps it. jsdom runs no
// wasm terminal: the Terminal's emulator fails to load, and the view shows that in its box.
vi.mock("ghostty-web", () => ({ init: async () => { throw new Error("no terminal in jsdom"); } }));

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

describe("an empty projects list", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    projectsList.data = null;
  });

  async function emptyFleet() {
    projectsList.data = null;
    const t = await at("#/", false);
    const machine = vi.spyOn(api, "machine")
      .mockResolvedValueOnce({ running: 0, stopped: [] })
      .mockResolvedValue({ running: 0, stopped: ["pj"] });
    projectsList.data = [];
    await flush();
    expect(t.querySelector(".page.start")).not.toBeNull();
    return { t, machine };
  }

  test("registration keeps the steps until a stop, then restarting shows the list", async () => {
    const { t, machine } = await emptyFleet();
    projectsList.data = [project("pj", 0, [])];
    await flush();
    expect(t.querySelector(".page.start")).not.toBeNull();
    projectsList.data = [];
    await flush();
    expect(t.textContent).toContain("stopped: pj");
    projectsList.data = [project("pj", 0, [])];
    await flush();
    expect(t.querySelector(".proj-card")).not.toBeNull();
    expect(machine).toHaveBeenCalledTimes(2);
  });

  test("the sidebar distinguishes no projects from stopped projects", async () => {
    const { t } = await emptyFleet();
    expect(t.querySelector(".none")?.textContent).toBe("none yet");
    projectsList.data = [project("pj", 0, [])];
    await flush();
    projectsList.data = [];
    await flush();
    expect(t.querySelector(".none")?.textContent).toBe("none running");
  });
});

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

  test("a bookmarked …/chat or …/screen route opens the console on the Terminal", async () => {
    for (const old of ["chat", "screen"]) {
      const t = await at(`#/a/pj/pj-lead/${old}`, false);
      const selected = t.querySelector(".agent-console [data-slot='tabs-tab'][aria-selected='true']");
      expect(selected?.textContent?.trim(), old).toBe("Terminal");
      cleanup?.();
      cleanup = undefined;
    }
  });

  // jsdom resolves vh and dvh alike to its window's height: the minimum is what tells them apart here (a 100vh minimum
  // is Android's large viewport, its URL bar's room counted while the bar shows)
  test("on a phone the console's shell is the screen's height (the dynamic viewport's, --vvh while a box has focus) with no minimum taller than it", async () => {
    const t = await at("#/a/pj/pj-lead", true);
    const done = withCSS(ownCSS(appSource));
    const root = document.documentElement.style;
    try {
      const shell = t.querySelector<HTMLElement>(".shell")!;
      expect(getComputedStyle(shell).position, "precondition: the console's own rule applies").toBe("fixed");
      expect(getComputedStyle(shell).height, "no box focused: the dynamic viewport's height").toBe(`${innerHeight}px`);
      expect(getComputedStyle(shell).minHeight, "no minimum: not 100vh").toBe("0px");
      root.setProperty("--vvh", "500px");
      expect(getComputedStyle(shell).height, "a box focused: the visual viewport's height").toBe("500px");
      expect(getComputedStyle(shell).minHeight, "still no minimum above it").toBe("0px");
    } finally {
      root.removeProperty("--vvh");
      done();
    }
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
  name, root: "/x/" + name, up: true, busy: 0, working: 0, free: 1, needs_you, queue: 0, shown_new: 0, running: [], roles: [],
  waiting: [...blocked.map((agent) => ({ agent, role: "worker", blocked: true })),
    ...waits.map((agent) => ({ agent, role: "lead", waits: "owner", waits_why: "pick a layout" }))],
  background: 0, lanes: [], muted: false, mute_until: 0, zone: "CET", offset: 3600, events: [],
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
  const listed = () => t.querySelectorAll(".side a.item:not(.sub)[href^='#/p/']").length === projects.length;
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

  test("a project's lane count is in its row alone, beside the amber badge and beside the red one", async () => {
    const lanes = (p: ProjectsEntry): ProjectsEntry => ({ ...p, busy: 1, free: 3 });
    const t = await shell("#/p/pj", [lanes(project("pj", 0, [])), lanes(project("qx", 0, [], ["qx-lead"])), lanes(project("zz", 2, []))]);
    const end = (name: string) => [...t.querySelectorAll(`.side a[href='#/p/${name}'] :is(.meta, .badge)`)]
      .map((e) => [e.textContent, e.getAttribute("title")]);
    expect(end("pj")).toEqual([["1/4", null]]);
    expect(end("qx")).toEqual([["1/4", null], ["1", "waiting for you"]]);
    expect(end("zz")).toEqual([["1/4", null], ["2", "needs you"]]);
  });

  test("a blocked agent shows under the Lead item with its why and opens its console; another project lists its blocked lead; answered, it leaves", async () => {
    const blocked = (agent: string, role: string, since: number, at?: Waiting["at"]): Waiting =>
      ({ agent, role, blocked: true, since, note: "Which colour?", ...(at ? { at } : {}) });
    const pj = project("pj", 0, []);
    pj.waiting = [blocked("pj-lead", "lead", 50, "question"), blocked("pj-l2", "worker", 100, "question"),
      { agent: "pj-adv", role: "advisor", waits: "owner", waits_why: "pick a layout", since: 10 }];
    const qx = project("qx", 0, []);
    qx.waiting = [blocked("qx-lead", "lead", 70, "permission")];
    const list = [pj, qx];
    const t = await shell("#/p/pj", list);
    const needs = () => [...t.querySelectorAll<HTMLAnchorElement>(".side a.need")]
      .map((a) => [a.getAttribute("href"), a.querySelector(".nm")?.textContent, a.querySelector(".why")?.textContent]);
    expect(sidebarAgents(t)[0], "the Lead item first (its word from the list feed: idle there)").toEqual(["Lead", ""]);
    expect(needs(), "the shown project's blocked worker (its lead and the recorded wait left out), then qx's blocked lead")
      .toEqual([["#/a/pj/pj-l2", "pj-l2", "· question"], ["#/a/qx/qx-lead", "Lead", "· permission"]]);
    const l2 = t.querySelector<HTMLAnchorElement>(".side a.need[href='#/a/pj/pj-l2']")!;
    expect(l2.title).toBe("worker: its pane waits at a prompt: Which colour?");
    expect(l2.previousElementSibling?.getAttribute("href"), "under the Lead item").toBe("#/a/pj/pj-lead");
    const qxLead = t.querySelector(".side a.need[href='#/a/qx/qx-lead']")!;
    expect(qxLead.previousElementSibling?.getAttribute("href"), "straight under qx's row").toBe("#/p/qx");
    expect(t.querySelector(".side .more-needs")).toBeNull();

    l2.click();
    for (let i = 0; i < 5 && location.hash !== "#/a/pj/pj-l2"; i++) await flush();
    expect(location.hash, "a click opens its console").toBe("#/a/pj/pj-l2");
    await flush();
    expect(t.querySelector(".side a.need[href='#/a/pj/pj-l2']")?.classList.contains("on"), "on while its console shows").toBe(true);

    pj.waiting = [];
    await projectsList.read();
    await flush();
    expect(needs(), "answered: it leaves at the next projects read").toEqual([["#/a/qx/qx-lead", "Lead", "· permission"]]);
    expect(location.hash, "the page stays").toBe("#/a/pj/pj-l2");
  });

  test("more than five blocked agents: the first five, then + n more to the project page", async () => {
    const pj = project("pj", 0, []);
    pj.waiting = [1, 2, 3, 4, 5, 6, 7].map((i) => ({ agent: "pj-l" + i, role: "worker", blocked: true, since: 100 + i }));
    const t = await shell("#/p/pj", [pj]);
    expect([...t.querySelectorAll(".side a.need .nm")].map((n) => n.textContent)).toEqual(["pj-l1", "pj-l2", "pj-l3", "pj-l4", "pj-l5"]);
    const more = t.querySelector<HTMLAnchorElement>(".side .more-needs");
    expect(more?.textContent).toBe("+2 more");
    expect(more?.getAttribute("href")).toBe("#/p/pj");
    expect(t.querySelector(".side a.need .why")?.textContent, "no at from serve: dialog").toBe("· dialog");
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

describe("the sidebar's muted bell", () => {
  const muted = (offset: number): ProjectsEntry => {
    const p = project("pj", 0, []);
    p.muted = true;
    p.mute_until_text = "08:00";
    p.zone = "CET";
    p.offset = offset;
    return p;
  };
  const bellTitle = (t: Element) => t.querySelector(".side .bell")?.querySelector("title")?.textContent;

  test("where the browser's offset differs from the host's, the bell's title names the host zone", async () => {
    const t = await shell("#/p/pj", [muted(browserOffset() + 3600)]);
    expect(t.querySelector(".side .bell"), "precondition: the muted bell shows").not.toBeNull();
    expect(bellTitle(t)).toBe("notifications muted until 08:00 (host time, CET)");
    expect(t.querySelector(".side .bell")?.getAttribute("aria-label")).toBe("notifications muted until 08:00 (host time, CET)");
  });

  test("where the offsets agree, the bell's title names no zone", async () => {
    const t = await shell("#/p/pj", [muted(browserOffset())]);
    expect(t.querySelector(".side .bell"), "precondition: the muted bell shows").not.toBeNull();
    expect(bellTitle(t)).toBe("notifications muted until 08:00");
  });
});

// The page's long requests on a stubbed obor web: the page's reads (READS) answer at once, /api/cursor its seq and the
// others 404, and every other request (the two streams, and any request the page holds open) stays open until aborted.
// A browser keeps six connections per host: a page holds at most two, and leaving it ends them all.

const READS = ["/api/projects", "/api/agent?", "/api/view?", "/api/v1/agents?", "/api/shown?"];

interface Request { url: string; signal: AbortSignal; open: boolean }

async function counted(hash: string) {
  stubBrowser();
  const reqs: Request[] = [];
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit = {}) => {
    const r: Request = { url, signal: init.signal!, open: true };
    reqs.push(r);
    if (url.startsWith("/api/cursor?")) {
      r.open = false;
      return Promise.resolve(new Response(JSON.stringify({ seq: 1 }), { status: 200 }));
    }
    if (READS.some((p) => url.startsWith(p))) {
      r.open = false;
      return Promise.resolve(new Response(JSON.stringify({ error: "not here" }), { status: 404 }));
    }
    init.signal?.addEventListener("abort", () => (r.open = false));
    if (url === "/api/v1/feed/stream") return Promise.resolve(sse([["agents", []]], init.signal));
    if (url.startsWith("/api/v1/agent/stream?")) return Promise.resolve(sse([], init.signal));
    return new Promise((_, reject) => init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))));
  }));
  location.hash = hash;
  await new Promise((r) => setTimeout(r, 0));
  const t = document.body.appendChild(document.createElement("div"));
  const c = mount(App, { target: t });
  cleanup = () => {
    unmount(c);
    t.remove();
  };
  for (let i = 0; i < 10; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  return { reqs, open: () => reqs.filter((r) => r.open).map((r) => r.url.split("?")[0]).sort() };
}

describe("the page's long requests", () => {
  test("an agent page holds two, the list feed and the agent stream; a project page one, the feed", async () => {
    const agent = await counted("#/a/pj/pj-lead");
    expect(agent.reqs.some((r) => r.url.startsWith("/api/agent?")), "precondition: the agent page read its agent").toBe(true);
    expect(agent.open()).toEqual(["/api/v1/agent/stream", "/api/v1/feed/stream"]);
    cleanup?.();
    cleanup = undefined;

    const proj = await counted("#/p/pj");
    expect(proj.reqs.some((r) => r.url.startsWith("/api/view?")), "precondition: the project page read its view").toBe(true);
    expect(proj.open()).toEqual(["/api/v1/feed/stream"]);
  });

  // The tab's visibility, and the grace's clock (only timers are faked: the page's own waits stay real).
  function tab(state: "hidden" | "visible") {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
    document.dispatchEvent(new Event("visibilitychange"));
  }

  test("a page hidden past the grace lets both streams go; visible again, both reopen and send their first events", async () => {
    const { reqs, open } = await counted("#/a/pj/pj-lead");
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      expect(open(), "precondition: the two streams are open").toHaveLength(2);
      expect(feed.rows, "precondition: the feed's first event came").toEqual([]);
      const before = reqs.length;
      tab("hidden");
      await vi.advanceTimersByTimeAsync(HIDDEN_GRACE_MS - 1);
      await vi.advanceTimersByTimeAsync(0);
      expect(open(), "inside the grace nothing has ended").toHaveLength(2);
      await vi.advanceTimersByTimeAsync(1);
      await vi.advanceTimersByTimeAsync(0);
      expect(open(), "past the grace both streams are down").toEqual([]);
      await vi.advanceTimersByTimeAsync(60_000);
      await vi.advanceTimersByTimeAsync(0);
      expect(reqs.length, "a hidden page opens no new request").toBe(before);

      feed.rows = null;
      tab("visible");
      vi.useRealTimers();
      for (let i = 0; i < 5; i++) {
        await new Promise((r) => setTimeout(r, 0));
        await flush();
      }
      expect(open(), "both streams are open again").toEqual(["/api/v1/agent/stream", "/api/v1/feed/stream"]);
      expect(reqs.length, "one request each").toBe(before + 2);
      expect(feed.rows, "the reopened feed sent its first event").toEqual([]);
    } finally {
      vi.useRealTimers();
      tab("visible");
    }
  });

  test("a page hidden and visible again within the grace ends nothing", async () => {
    const { reqs, open } = await counted("#/a/pj/pj-lead");
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      expect(open(), "precondition: the two streams are open").toHaveLength(2);
      const before = reqs.length;
      tab("hidden");
      await vi.advanceTimersByTimeAsync(HIDDEN_GRACE_MS - 1);
      tab("visible");
      await vi.advanceTimersByTimeAsync(HIDDEN_GRACE_MS * 2);
      await vi.advanceTimersByTimeAsync(0);
      expect(open(), "both streams stayed open").toHaveLength(2);
      expect(reqs.length, "nothing was reopened").toBe(before);
      tab("hidden");
      await vi.advanceTimersByTimeAsync(HIDDEN_GRACE_MS - 1);
      await vi.advanceTimersByTimeAsync(0);
      expect(open(), "the grace starts over at each hide").toHaveLength(2);
    } finally {
      vi.useRealTimers();
      tab("visible");
    }
  });

  test("pagehide aborts every request the page opened, its streams with them", async () => {
    const { reqs, open } = await counted("#/a/pj/pj-lead");
    try {
      expect(open(), "precondition: the two streams are open").toHaveLength(2);
      window.dispatchEvent(new Event("pagehide"));
      await flush();
      expect(open(), "no request left open").toEqual([]);
      expect(reqs.filter((r) => !r.signal.aborted).map((r) => r.url), "every request's signal aborted").toEqual([]);
    } finally {
      window.dispatchEvent(new Event("pageshow")); // the next test's page lives again
    }
  });
});

describe("the Shown pages in the shell", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    projectsList.data = null;
  });

  test("the project's Shown item counts the pages not opened; a shown page's crumbs hold its id, then its title", async () => {
    let answer!: (list: Shown[]) => void;
    vi.spyOn(api, "shown").mockReturnValue(new Promise((r) => (answer = r)));
    const t = await at("#/x/pj/k7m2", false);
    projectsList.data = [{ ...project("pj", 0, []), shown_new: 2 }];
    await flush();
    const item = t.querySelector<HTMLAnchorElement>("a.item.sub[href='#/shown/pj']");
    expect(item?.classList.contains("on"), "the item is the page's").toBe(true);
    expect(item?.querySelector(".meta")?.textContent).toBe("2 new");
    projectsList.data = [project("pj", 0, [])];
    await flush();
    expect(item?.querySelector(".meta"), "none new: no count").toBeNull();
    const crumbs = () => t.querySelector(".crumbs")?.textContent?.replace(/\s+/g, " ").trim();
    expect(crumbs()).toMatch(/pj ?\/ ?Shown ?\/ ?k7m2$/);
    answer([{ id: "k7m2", kind: "image", title: "Before and after", path: "/x/pj/a.png", agent: "pj-l1", task: "", shown: 1, updated: 1, rev: 1, seen_rev: 1, bytes: 1, stays: 0 }]);
    await vi.waitFor(async () => {
      await flush();
      expect(crumbs()).toMatch(/pj ?\/ ?Shown ?\/ ?Before and after$/);
    });
  });
});
