import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { flush, json, shownPage as page, stubBrowser } from "../ui/testkit";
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
  });

  test("a list that could not be read says why", async () => {
    const t = await list(() => json(500, { error: "no store" }));
    expect(t.querySelector(".failed")?.textContent).toBe("Could not load what was shown: no store");
    expect(t.querySelector(".empty")).toBeNull();
  });
});
