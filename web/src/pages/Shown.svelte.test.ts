import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import type { Shown } from "../client/types";
import { button, flush, json, shownPage as page, stubBrowser } from "../ui/testkit";
import ShownList from "./Shown.svelte";

// The Shown list in jsdom on a stubbed obor web.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
});

async function list(answer: () => Response) {
  vi.stubGlobal("fetch", vi.fn(async () => answer()));
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(ShownList, { target, props: { project: "pj" } });
  cleanup = () => { unmount(c); target.remove(); };
  for (let i = 0; i < 20 && target.querySelector(".loading"); i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  expect(target.querySelector(".loading"), "precondition: the list was read").toBeNull();
  return target;
}

describe("the Shown list", () => {
  test("a row per page in the list's order: its link, its agent, task and path, and a word on the ones not opened as they are", async () => {
    const evil = `<b onclick="x()">Bold</b>`;
    const t = await list(() => json(200, [
      page({ id: "aaaa", title: evil, rev: 2, seen_rev: 1, task: "T-09" }),
      page({ id: "bbbb", title: "Never opened", seen_rev: 0 }),
      page({ id: "cccc", title: "Opened" }),
    ]));
    const rows = [...t.querySelectorAll("ul > li")];
    expect(rows.map((r) => r.querySelector(".title")?.textContent)).toEqual([evil, "Never opened", "Opened"]);
    expect(rows.map((r) => r.querySelector(".title")?.getAttribute("href"))).toEqual(["#/x/pj/aaaa", "#/x/pj/bbbb", "#/x/pj/cccc"]);
    expect(rows.map((r) => r.querySelector(".news")?.textContent ?? "")).toEqual(["updated", "new", ""]);
    expect([...rows[0].querySelectorAll(".from a")].map((a) => a.getAttribute("href"))).toEqual(["#/a/pj/pj-l1", "#/t/pj/T-09"]);
    expect(rows[0].querySelector(".path")?.textContent).toBe("/w/other/a.png");
    expect(t.querySelector(".page-head")?.textContent).toContain("3 pages · 2 you have not opened");
  });

  test("a page of several images is one row that says how many, in the path's place", async () => {
    const im = { type: "image/png", path: "/w/pj/a.png", bytes: 5 };
    const t = await list(() => json(200, [page({ kind: "images", path: "", images: [im, im, im, im], title: "Title screens", seen_rev: 0 })]));
    expect(t.querySelectorAll("ul > li")).toHaveLength(1);
    expect(t.querySelector(".from")?.textContent).toContain("4 images");
    expect(t.querySelector(".path")).toBeNull();
    expect(t.querySelector(".page-head")?.textContent).toContain("1 page · 1 you have not opened");
  });

  test("an empty list names the command an agent runs", async () => {
    const t = await list(() => json(200, []));
    expect(t.querySelector(".empty strong")?.textContent).toBe("No agent has shown you anything here yet.");
    expect(t.querySelector(".empty code")?.textContent).toBe("obor show <file>");
    expect(t.querySelector(".bar"), "nothing to select").toBeNull();
  });

  test("a list that could not be read says why", async () => {
    const t = await list(() => json(500, { error: "no store" }));
    expect(t.querySelector(".failed")?.textContent).toBe("Could not load what was shown: no store");
    expect(t.querySelector(".empty")).toBeNull();
  });
});

describe("deleting several", () => {
  const MB = 1024 * 1024;
  let pages: Shown[];
  let refuse: string; // the delete's error ("": it deletes)
  let sent: string[];
  const row = (id: string) => page({ id, title: `Page ${id}`, bytes: MB });
  const pass = async (ms = 0) => { for (const step of [ms, 1, 1]) { flushSync(); await vi.advanceTimersByTimeAsync(step); } flushSync(); };
  const poll = () => pass(5000);

  beforeEach(() => {
    vi.useFakeTimers();
    pages = ["aaaa", "bbbb", "cccc", "dddd", "eeee"].map(row);
    pages[0].stays = 1;
    refuse = "";
    sent = [];
  });
  afterEach(() => void vi.useRealTimers());

  async function open() {
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      if (init.method !== "POST") return json(200, pages);
      sent.push(`${url} ${init.body}`);
      if (refuse) return json(500, { error: refuse });
      const { ids } = JSON.parse(String(init.body)) as { ids: string[] };
      pages = pages.filter((p) => !ids.includes(p.id));
      return json(200, {});
    }));
    const target = document.body.appendChild(document.createElement("div"));
    const c = mount(ShownList, { target, props: { project: "pj" } });
    cleanup = () => { unmount(c); target.remove(); };
    await pass();
    expect(boxes(target), "precondition: a checkbox per row, none ticked").toEqual(Object.fromEntries(pages.map((p) => [`Select ${p.title}`, "false"])));
    expect(bar(target)).toEqual(["false", "", "true"]);
    return target;
  }
  // boxes is each row's checkbox by its name; bar is Select all's state, the count and whether Delete is disabled.
  const boxes = (t: Element) => Object.fromEntries([...t.querySelectorAll("li [role=checkbox]")].map((b) => [b.getAttribute("aria-label"), b.getAttribute("aria-checked")]));
  const ticked = (t: Element) => Object.entries(boxes(t)).filter(([, on]) => on === "true").map(([name]) => name!.replace("Select Page ", ""));
  const all = (t: Element) => t.querySelector<HTMLElement>(".bar [role=checkbox]")!;
  const bar = (t: Element) => [all(t).getAttribute("aria-checked"), t.querySelector(".count")!.textContent!.trim(), button(t, "Delete").getAttribute("aria-disabled") ?? "false"];
  const click = async (el: HTMLElement, shiftKey = false) => { el.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, shiftKey })); await pass(); };
  const tick = (t: Element, id: string, shift = false) => click(t.querySelector<HTMLElement>(`li [aria-label="Select Page ${id}"]`)!, shift);
  const dialog = () => document.querySelector<HTMLElement>("[data-slot='alert-dialog-content']");

  test("ticking a row counts it and its size and opens nothing; Select all is mixed, then ticks all, then none", async () => {
    location.hash = "";
    const t = await open();
    await tick(t, "bbbb");
    expect(ticked(t)).toEqual(["bbbb"]);
    expect(bar(t)).toEqual(["mixed", "1 selected · 1.0 MB", "false"]);
    expect(location.hash).toBe("");
    await click(all(t));
    expect(ticked(t)).toHaveLength(5);
    expect(bar(t)).toEqual(["true", "5 selected · 5.0 MB", "false"]);
    await click(all(t));
    expect(ticked(t)).toEqual([]);
    expect(bar(t)).toEqual(["false", "", "true"]);
    await click(button(t, "Delete"));
    expect(dialog(), "a disabled Delete asks nothing").toBeNull();
    await click(t.querySelector<HTMLElement>("li .title")!);
    expect(location.hash, "the row's link still opens it").toBe("#/x/pj/aaaa");
    expect(ticked(t)).toEqual([]);
  });

  test("Shift+click gives the rows between it and the last one clicked its state, downwards and upwards", async () => {
    const t = await open();
    await tick(t, "bbbb");
    await tick(t, "dddd", true);
    expect(ticked(t)).toEqual(["bbbb", "cccc", "dddd"]);
    await tick(t, "cccc", true);
    expect(ticked(t), "upwards, unticking").toEqual(["bbbb"]);
    await tick(t, "eeee");
    await tick(t, "cccc", true);
    expect(ticked(t), "upwards, ticking").toEqual(["bbbb", "cccc", "dddd", "eeee"]);
  });

  test("a page that arrives after Select all is not ticked; one that goes leaves the count, and is not ticked if its id comes back", async () => {
    const t = await open();
    await click(all(t));
    pages = [row("ffff"), ...pages];
    await poll();
    expect(boxes(t)["Select Page ffff"]).toBe("false");
    expect(bar(t)).toEqual(["mixed", "5 selected · 5.0 MB", "false"]);
    const before = pages;
    pages = pages.filter((p) => p.id !== "aaaa");
    await poll();
    expect(bar(t)).toEqual(["mixed", "4 selected · 4.0 MB", "false"]);
    pages = before;
    await poll();
    expect(ticked(t)).toEqual(["bbbb", "cccc", "dddd", "eeee"]);
  });

  test("Cancel sends nothing; the answer sends the ids and number the question opened with, once, and the list is read at once", async () => {
    const t = await open();
    await click(all(t));
    await tick(t, "cccc");
    await click(button(t, "Delete"));
    expect(dialog()?.textContent).toContain("Delete 4 pages?");
    expect(dialog()?.textContent).toContain("obor deletes its copies and the agents' files. 1 file in a project or outside the temp folders stays. This cannot be undone.");
    await click(button(dialog()!, "Cancel"));
    await pass(500);
    expect(dialog()).toBeNull();
    expect(sent).toEqual([]);
    expect(ticked(t)).toHaveLength(4);

    await click(button(t, "Delete"));
    pages = [row("ffff"), ...pages.filter((p) => p.id !== "eeee")];
    await poll();
    expect(bar(t)[1], "precondition: the list behind the question changed").toBe("3 selected · 3.0 MB");
    expect(dialog()?.textContent).toContain("Delete 4 pages?");
    await click(button(dialog()!, "Delete"));
    await pass(500);
    expect(sent).toEqual([`/api/shown/delete {"project":"pj","ids":["aaaa","bbbb","dddd","eeee"]}`]);
    expect(dialog()).toBeNull();
    expect(Object.keys(boxes(t))).toEqual(["Select Page ffff", "Select Page cccc"]);
    expect(bar(t)).toEqual(["false", "", "true"]);
  });

  test("a delete that failed says why in the question; what is left stays ticked", async () => {
    const t = await open();
    await tick(t, "aaaa");
    await tick(t, "bbbb");
    refuse = "disk full";
    pages = pages.filter((p) => p.id !== "aaaa"); // it went before the failure
    await click(button(t, "Delete"));
    await click(button(dialog()!, "Delete"));
    await pass(500);
    expect(dialog()?.querySelector("[role=alert]")?.textContent).toBe("Could not delete them: disk full");
    expect(sent).toHaveLength(1);
    expect(ticked(t)).toEqual(["bbbb"]);
    expect(bar(t)).toEqual(["mixed", "1 selected · 1.0 MB", "false"]);
  });
});
