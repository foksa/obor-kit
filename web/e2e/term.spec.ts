// The Terminal view on the scripted pane: obor web's socket paints the script's frame as the pane's screen, and what is
// typed in it reaches the pane (serve's record: a write of method term) and moves the script, whose next frame the
// socket paints.
import { expect, open, record, scripted, test, writesWhen } from "./kit";
import type { Page } from "@playwright/test";

// paints is the text of every binary message the page's terminal socket gets, in order (the pane's bytes).
function paints(page: Page): string[] {
  const got: string[] = [];
  const text = new TextDecoder();
  page.on("websocket", (ws) => {
    if (!ws.url().includes("/api/v1/agent/term")) return;
    ws.on("framereceived", (f) => {
      if (typeof f.payload !== "string") got.push(text.decode(f.payload));
    });
  });
  return got;
}

test("Terminal: the step's frame is painted; Down on the key bar is serve's term write {keys: [down]}, and the next step's frame is painted", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  const got = paints(page);
  await open(page, s);
  const view = page.locator(".term-view");
  await expect(view).toHaveAttribute("data-state", "live");
  await expect.poll(() => got.at(-1) ?? "", { message: "the first paint: the highlight on Red" }).toContain("❯ 1. Red");
  expect((await record(request, s)).writes, "nothing typed before the key").toEqual([]);

  await page.getByRole("button", { name: "Keys", exact: true }).click();
  await page.getByRole("toolbar", { name: "Keys" }).getByRole("button", { name: "Down", exact: true }).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.method).toBe("term");
  expect(w.req.keys).toEqual(["down"]);
  expect(w.step, "typed at the first step").toBe(0);
  await expect.poll(() => got.at(-1) ?? "", { message: "the repaint: the highlight on Green" }).toContain("❯ 2. Green");
  expect((await record(request, s)).step, "the script moved by the key").toBe(1);
});

test("Terminal with Fit off on a desktop window tall enough: the box holds the pane's rows with no scrollbar, the view all the height below the view switch", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  await open(page, s);
  const view = page.locator(".term-view");
  await expect(view).toHaveAttribute("data-state", "live");
  await expect(page.getByRole("button", { name: "Fit", exact: true })).toHaveAttribute("aria-pressed", "false");
  const box = view.locator(".scroll");
  await expect.poll(() => box.evaluate((el) => el.querySelector("canvas")!.getBoundingClientRect().height),
    { message: "the pane's rows painted" }).toBeGreaterThan(17 * 5);
  const m = await page.evaluate(() => {
    const at = (q: string) => document.querySelector(q)!.getBoundingClientRect();
    const box = document.querySelector<HTMLElement>(".term-view .scroll")!;
    const body = document.querySelector(".agent-console .body")!;
    return {
      pane: at(".term-view canvas").height, client: box.clientHeight, overflow: box.scrollHeight - box.clientHeight,
      boxBottom: at(".term-view .scroll").bottom, viewBottom: at(".term-view").bottom, viewTop: at(".term-view").top,
      bodyTop: at(".agent-console .body").top + parseFloat(getComputedStyle(body).paddingTop),
    };
  });
  expect(m.pane, "the pane's rows fit the box").toBeLessThanOrEqual(m.client);
  expect(m.overflow, "no vertical scroll in the box").toBe(0);
  expect(m.boxBottom, "no row under the box without the key bar").toBe(m.viewBottom);
  expect(m.viewTop, "the view starts where the body's content does").toBe(m.bodyTop);
});

test("Terminal with Fit off (a fresh browser): a box smaller than the pane scrolls inside, both ways, and the page does not", async ({ page, request }) => {
  await page.setViewportSize({ width: 320, height: 560 });
  const s = await scripted(request, "follow");
  await open(page, s);
  const view = page.locator(".term-view");
  await expect(view).toHaveAttribute("data-state", "live");
  await expect(page.getByRole("button", { name: "Fit", exact: true })).toHaveAttribute("aria-pressed", "false");
  const box = view.locator(".scroll");
  await expect.poll(() => box.evaluate((el) => ({ down: el.scrollHeight > el.clientHeight, across: el.scrollWidth > el.clientWidth })),
    { message: "the pane's own rows and columns overflow the box both ways" }).toEqual({ down: true, across: true });

  await box.evaluate((el) => {
    el.scrollTop = 120;
    el.scrollLeft = 120;
  });
  const inside = await box.evaluate((el) => ({ top: el.scrollTop, left: el.scrollLeft }));
  expect(inside.top, "the box scrolls down").toBeGreaterThan(0);
  expect(inside.left, "the box scrolls sideways").toBeGreaterThan(0);

  await page.evaluate(() => window.scrollTo(200, 200));
  const pageScroll = await page.evaluate(() => {
    const d = document.scrollingElement!;
    return { overflowDown: d.scrollHeight - d.clientHeight, overflowAcross: d.scrollWidth - d.clientWidth, x: scrollX, y: scrollY };
  });
  expect(pageScroll, "the page never scrolls").toEqual({ overflowDown: 0, overflowAcross: 0, x: 0, y: 0 });
});
