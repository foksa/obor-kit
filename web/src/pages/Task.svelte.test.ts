import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { TaskDetail } from "../client/types";
import { flush, json, shownPage, stubBrowser } from "../ui/testkit";
import Task from "./Task.svelte";

// The task page's Shown card in jsdom on a stubbed obor web.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
});

const detail: TaskDetail = {
  task: "T-09", title: "The task", agent: "pj-l1", gate_line: "PASS check", gate_pass: true, needs_you: [], records: [], jobs: [],
};

// render is T-09's page with shown as /api/shown's answer, once both its reads were answered.
async function render(shown: () => Response) {
  const asked = vi.fn(shown);
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit = {}) => {
    if (url.startsWith("/api/cursor?")) return Promise.resolve(json(200, { seq: 1 }));
    if (url === "/api/v1/feed/stream") {
      return new Promise((_, reject) => init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))));
    }
    if (url.startsWith("/api/task?")) return Promise.resolve(json(200, detail));
    if (url === "/api/shown?project=pj") return Promise.resolve(asked());
    return Promise.reject(new Error("unexpected " + url));
  }));
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(Task, { target, props: { project: "pj", id: "T-09" } });
  cleanup = () => { unmount(c); target.remove(); };
  for (let i = 0; i < 20 && target.querySelector(".loading"); i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  for (let i = 0; i < 3; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  expect(target.querySelector("h1")?.textContent, "precondition: the task was read").toBe("The task");
  expect(asked, "precondition: the page read what was shown").toHaveBeenCalled();
  return target;
}

const card = (t: Element, name: string) => t.querySelector<HTMLElement>(`.rail section[aria-label='${name}']`);

describe("the task page's Shown card", () => {
  test("under Last gate, every page shown for the task, opened or not, without the task and the path", async () => {
    const t = await render(() => json(200, [
      shownPage({ id: "aaaa", task: "T-09", seen_rev: 0 }), shownPage({ id: "bbbb", task: "T-10" }), shownPage({ id: "cccc" }),
      ...["dddd", "eeee", "ffff"].map((id) => shownPage({ id, task: "T-09" })),
    ]));
    const shown = card(t, "Shown");
    expect(shown, "precondition: the card").not.toBeNull();
    expect(card(t, "Last gate")!.nextElementSibling, "right under Last gate").toBe(shown);
    expect([...shown!.querySelectorAll("li .title")].map((a) => a.getAttribute("href")))
      .toEqual(["#/x/pj/aaaa", "#/x/pj/dddd", "#/x/pj/eeee", "#/x/pj/ffff"]);
    expect([...shown!.querySelectorAll("li")[0].querySelectorAll(".from a")].map((a) => a.textContent)).toEqual(["pj-l1"]);
    expect(shown!.querySelector(".path")).toBeNull();
  });

  test.each<[string, () => Response]>([
    ["nothing was shown for the task", () => json(200, [shownPage({ task: "T-10" })])],
    ["the read of them failed", () => json(500, { error: "no store" })],
  ])("no card, the rest of the page as it is: %s", async (_, answer) => {
    const t = await render(answer);
    expect(card(t, "Shown")).toBeNull();
    expect(card(t, "Last gate")).not.toBeNull();
    expect(t.querySelector(".failed"), "no error on the page").toBeNull();
    expect(t.textContent).not.toContain("no store");
  });
});
