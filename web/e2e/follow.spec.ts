// Flow 5, the screen follows its end: a working lead's screen grows each step (the script's next frame); at the end
// the view stays at the newest line; scrolled up by the reader it holds where it is until Live ↓ takes it back.
import { expect, open, scripted, step, test, type Scripted } from "./kit";
import type { Locator, Page } from "@playwright/test";

const screenOf = (page: Page, s: Scripted) => page.getByRole("region", { name: `Screen of ${s.agent}` });

// lastLine is step n's newest output line (internal/web's e2eScenario "follow": 70 + 4n lines).
const lastLine = (n: number) => `⏺ output line ${70 + 4 * n} of step ${n}`;

// scroll is the screen viewport's scroll: its top, and how far it is from its end.
const scroll = (screen: Locator) =>
  screen.evaluate((el) => ({ top: el.scrollTop, fromEnd: el.scrollHeight - el.clientHeight - el.scrollTop, scrolls: el.scrollHeight > el.clientHeight }));

test("at the end, the screen follows each new frame", async ({ page, request }) => {
  const s = await scripted(request, "follow");
  await open(page, s);
  const screen = screenOf(page, s);
  await expect(screen.getByText(lastLine(0))).toBeInViewport();
  const first = await scroll(screen);
  expect(first.scrolls, "the screen is taller than its view").toBe(true);
  expect(first.fromEnd).toBeLessThanOrEqual(1);
  for (let n = 1; n <= 3; n++) {
    expect(await step(request, s)).toBe(n);
    await expect(screen.getByText(lastLine(n))).toBeInViewport();
    expect((await scroll(screen)).fromEnd, `at the end after step ${n}`).toBeLessThanOrEqual(1);
  }
});

test("scrolled up, the screen holds; Live ↓ takes it to the newest", async ({ page, request }) => {
  const s = await scripted(request, "follow");
  await open(page, s);
  const screen = screenOf(page, s);
  await expect(screen.getByText(lastLine(0))).toBeInViewport();
  await screen.hover();
  await page.mouse.wheel(0, -600);
  await expect.poll(async () => (await scroll(screen)).fromEnd, { message: "scrolled up" }).toBeGreaterThan(100);
  const live = page.getByRole("button", { name: /Live/ });
  await expect(live).toBeVisible();
  const held = await scroll(screen);

  // each new frame reaches the page (the chip counts it) and is not drawn: the view holds
  for (let n = 1; n <= 2; n++) {
    expect(await step(request, s)).toBe(n);
    await expect(live).toHaveText(`Live ↓ · ${n} ${n === 1 ? "update" : "updates"}`);
  }
  await expect(screen.getByText(lastLine(2))).toHaveCount(0);
  expect((await scroll(screen)).top, "the view holds where the reader left it").toBe(held.top);
  await expect(screen.getByText(lastLine(0))).toBeAttached();

  await live.click();
  await expect(screen.getByText(lastLine(2))).toBeInViewport();
  expect((await scroll(screen)).fromEnd).toBeLessThanOrEqual(1);
});
