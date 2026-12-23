// A shown image in a real browser, whose layout jsdom has not: Fit, Full size and the click that switches them.
import { expect, scripted, show, shownURL, test } from "./kit";

const svg = (w: number, h: number) => `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}"><rect width="100%" height="100%" fill="teal"/></svg>`;

test("an image starts whole; a click draws it one to one with the clicked point still under the pointer, and a click again fits it", async ({ page, request }) => {
  const { project } = await scripted(request, "chat");
  const { id } = await show(request, { project, file: "large.svg", text: svg(3000, 2000), title: "Large" });
  await page.goto(shownURL(project, id));
  const img = page.getByRole("img", { name: "Large" });
  const full = page.getByRole("radio", { name: "Full size" });
  await expect(full).not.toBeChecked();
  const fit = (await img.boundingBox())!;
  expect(fit.width, "whole, so smaller than its own size").toBeLessThan(3000);
  expect(fit.width / fit.height).toBeCloseTo(1.5, 1);
  expect(fit.y + fit.height, "whole on the screen").toBeLessThanOrEqual(page.viewportSize()!.height);

  // a click is on a whole pixel: the point of the image under it, as a part of its size
  const at = { x: Math.round(fit.x + fit.width * 0.6), y: Math.round(fit.y + fit.height * 0.55) };
  const part = { x: (at.x - fit.x) / fit.width, y: (at.y - fit.y) / fit.height };
  await page.mouse.click(at.x, at.y);
  await expect(full).toBeChecked();
  const one = (await img.boundingBox())!;
  expect([one.width, one.height]).toEqual([3000, 2000]);
  expect(Math.abs(one.x + one.width * part.x - at.x), "the clicked point, across").toBeLessThan(2);
  expect(Math.abs(one.y + one.height * part.y - at.y), "the clicked point, down").toBeLessThan(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the box scrolls, not the page").toBe(true);

  await page.mouse.click(at.x, at.y);
  await expect(full).not.toBeChecked();
  expect((await img.boundingBox())!.width).toBeCloseTo(fit.width, 0);
});

test("an image that fits at its own size is drawn at that size and has no control", async ({ page, request }) => {
  const { project } = await scripted(request, "chat");
  const { id } = await show(request, { project, file: "small.svg", text: svg(200, 100), title: "Small" });
  await page.goto(shownURL(project, id));
  const box = (await page.getByRole("img", { name: "Small" }).boundingBox())!;
  expect([box.width, box.height]).toEqual([200, 100]);
  await expect(page.getByRole("button", { name: "Copy link" })).toBeVisible();
  await expect(page.getByRole("radio", { name: "Full size" })).toHaveCount(0);
});
