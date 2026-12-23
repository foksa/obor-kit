// The tasks page and the segmented controls at 390 and 1280 px: a very long model name is cut inside its filter segment
// and never widens the page, and Fleet, Settings (its plugin rows too) and Setup keep their segmented controls as they
// were.
import { backend, expect, scripted, test } from "./kit";
import type { APIRequestContext, Locator, Page } from "@playwright/test";

const LONG_MODEL = "a-very-long-model-name-that-somebody-thought-was-a-good-idea-for-a-dispatcher-and-it-keeps-going";

const ROWS = [
  { task: "T-2", title: "another task", difficulty: "simple", ran: LONG_MODEL, state: "running" },
  { task: "T-1", title: "a task with a long model name", difficulty: "simple", state: "merged" },
];

// sideways is how far the page scrolls past the window's width, in px (0: not at all).
const sideways = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - innerWidth);

// segments is each segmented control's box and items: its accessible name, whether it fits the window, and for each
// item its text, box height and whether its text is cut.
const segments = (page: Page) => page.evaluate(() =>
  [...document.querySelectorAll<HTMLElement>("[data-slot=\"segmented-control\"]")].map((c) => {
    const box = c.getBoundingClientRect();
    return {
      label: c.getAttribute("aria-label"),
      right: Math.round(box.right),
      items: [...c.querySelectorAll<HTMLElement>("[data-slot=\"segmented-control-item\"]")].map((e) => {
        const r = e.getBoundingClientRect();
        const t = e.querySelector<HTMLElement>(".txt")!;
        return { text: e.textContent, height: Math.round(r.height), width: Math.round(r.width), right: Math.round(r.right),
          cut: t.scrollWidth > t.clientWidth };
      }),
    };
  }));

async function plugins(request: APIRequestContext, set: string) {
  const r = await request.post(`${backend()}/e2e/plugins`, { data: { set } });
  expect(r.ok(), await r.text()).toBe(true);
}

test.afterEach(async ({ request }) => {
  await plugins(request, "none");
});

test("Tasks at 390 px: a very long model name is cut inside its filter segment and the page is 390 px wide", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const s = await scripted(request, "chat");
  await page.route("**/api/tasks?*", (r) => r.fulfill({ json: ROWS }));
  await page.goto(`${backend()}/#/tasks/${encodeURIComponent(s.project)}`);
  await expect(page.getByRole("heading", { level: 1, name: "Tasks" })).toBeVisible();
  await expect(page.getByRole("radio", { name: `${LONG_MODEL} 1` })).toBeVisible();

  expect(await sideways(page), "the page does not widen").toBe(0);
  const model = (await segments(page)).find((c) => c.label === "Model");
  expect(model, "the Model filter's segmented control").toBeTruthy();
  const item = model!.items.find((i) => i.text === `${LONG_MODEL} 1`);
  expect(item, "the long model's segment").toBeTruthy();
  expect(item!.right, "the segment stays inside the window").toBeLessThanOrEqual(390);
  expect(item!.cut, "the long text is cut with an ellipsis inside the segment").toBe(true);
  expect(await page.getByRole("radio", { name: `${LONG_MODEL} 1` }).locator(".txt").evaluate((e) => getComputedStyle(e).textOverflow)).toBe("ellipsis");
});

test("Segmented controls on Fleet, Settings and Setup keep their look at 390 and 1280 px", async ({ page, request }) => {
  const s = await scripted(request, "chat");
  await plugins(request, "form");
  const routes: { name: string; hash: string; wait: () => Locator; labels: Record<string, Record<number, number>> }[] = [
    { name: "Fleet", hash: "#/", wait: () => page.getByRole("heading", { level: 1, name: "Fleet" }),
      labels: { "Show": { 390: 26, 1280: 26 } } },
    { name: "Settings", hash: "#/settings/plugin/form", wait: () => page.getByRole("button", { name: "Done, form" }),
      labels: {
        "Wait before a waits-on-you note": { 390: 40, 1280: 26 }, "A click on a note opens": { 390: 40, 1280: 26 },
        "What to show of form": { 390: 40, 1280: 26 },
      } },
    { name: "Setup", hash: `#/s/${encodeURIComponent(s.project)}`, wait: () => page.getByRole("heading", { level: 1, name: "Setup" }),
      labels: { "Pause for": { 390: 26, 1280: 26 }, "Web control": { 390: 26, 1280: 26 }, "Range": { 390: 26, 1280: 26 } } },
  ];
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 844 });
    for (const r of routes) {
      await page.goto(`${backend()}/${r.hash}`);
      await expect(r.wait(), `${r.name} at ${width} px`).toBeVisible();
      await expect(page.locator("[data-slot=\"segmented-control\"]").first(), `${r.name}'s first segmented control`).toBeVisible();
      const got = await segments(page);
      for (const [label, heights] of Object.entries(r.labels)) {
        const c = got.find((x) => x.label === label);
        expect(c, `${r.name} at ${width} px: the ${label} control`).toBeTruthy();
        expect(c!.right, `${r.name} at ${width} px: ${label} stays inside the window`).toBeLessThanOrEqual(width);
        for (const item of c!.items) {
          expect(item.height, `${r.name} at ${width} px: ${label}'s ${item.text} keeps its height`).toBe(heights[width]);
          expect(item.right, `${r.name} at ${width} px: ${label}'s ${item.text} stays inside the window`).toBeLessThanOrEqual(width);
          expect(item.cut, `${r.name} at ${width} px: ${label}'s ${item.text} is not cut`).toBe(false);
        }
      }
    }
  }
});
