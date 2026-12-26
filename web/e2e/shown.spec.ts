// A shown image in a real browser, whose layout jsdom has not: Fit, Full size and the click that switches them; and
// several images on one page. And the list: several pages deleted at once.
import { existsSync } from "node:fs";
import { backend, expect, scripted, show, shownURL, test } from "./kit";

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

// four images of mixed sizes, B one that no browser can draw
const mixed = {
  file: "a/title.svg", text: svg(1920, 1080), title: "Title screens",
  more: [{ file: "broken.png", base64: btoa("\x89PNG\r\n\x1a\nno image") }, { file: "tall.svg", text: svg(600, 2400) }, { file: "small.svg", text: svg(120, 80) }],
};

for (const [name, width, columns] of [["a phone", 390, 1], ["a desktop", 1280, 2]] as const) {
  test(`several images on ${name}: in order under their letters, each whole and no larger than itself, ${columns} across, one that does not draw in its place`, async ({ page, request }) => {
    await page.setViewportSize({ width, height: 844 });
    const { project } = await scripted(request, "chat");
    const { id } = await show(request, { project, ...mixed });
    await page.goto(shownURL(project, id));
    const figures = page.getByRole("figure");
    await expect(figures.getByRole("img")).toHaveCount(3);
    await expect(page.locator("figcaption")).toHaveText([/^A\s*title\.svg$/, /^B\s*broken\.png$/, /^C\s*tall\.svg$/, /^D\s*small\.svg$/]);
    await expect(figures.nth(1)).toContainText("This browser cannot draw this image.");
    await expect(page.locator(".shown-page .meta")).toContainText("4 images");

    const at = await figures.evaluateAll((all) => all.map((f) => { const r = f.getBoundingClientRect(); return { x: r.x, y: r.y }; }));
    expect(new Set(at.map((r) => r.x)).size, "columns").toBe(columns);
    for (let i = 1; i < at.length; i++) expect(at[i].y > at[i - 1].y || at[i].x > at[i - 1].x, `image ${i} after the one before`).toBe(true);

    const sizes = await figures.getByRole("img").evaluateAll((all) => all.map((i) => {
      const r = i.getBoundingClientRect();
      const box = i.parentElement!.getBoundingClientRect();
      return { w: r.width, ratio: r.width / r.height, whole: r.left >= box.left && r.right <= box.right && r.top >= box.top && r.bottom <= box.bottom };
    }));
    expect(sizes.every((s) => s.whole), "never cropped").toBe(true);
    [1920 / 1080, 600 / 2400, 120 / 80].forEach((ratio, i) => expect(sizes[i].ratio).toBeCloseTo(ratio, 1));
    expect(sizes[2].w, "its own size").toBe(120);
    if (columns === 1) expect(sizes[0].w, "as wide as the screen").toBe(width);
    else expect(sizes[0].w).toBeGreaterThan(390);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll").toBe(true);
  });
}

test("the list: Select all, one unticked, Delete and its answer leave that one, and of the others' files the project's; the bar stays in view", async ({ page, request }) => {
  const { project } = await scripted(request, "chat");
  const paths: string[] = [];
  for (let i = 1; i <= 30; i++) paths.push((await show(request, { project, file: `n${i}.txt`, text: `${i}`, title: `Note ${i}`, ago: i, scratch: i > 1 })).path);
  expect(paths.filter((p) => existsSync(p)), "precondition: every file is there").toHaveLength(30);
  await page.goto(`${backend()}/#/shown/${encodeURIComponent(project)}`);
  const rows = page.locator("li.srow");
  await expect(rows).toHaveCount(30);
  await page.getByRole("checkbox", { name: "Select all" }).click();
  const last = page.getByRole("checkbox", { name: "Select Note 30", exact: true });
  await last.click();
  await expect(last).not.toBeChecked();
  expect(await page.evaluate(() => scrollY), "precondition: scrolled down to it").toBeGreaterThan(0);
  await expect(page.getByText("29 selected")).toBeInViewport();
  await page.getByRole("button", { name: "Delete" }).click();
  const question = page.getByRole("alertdialog", { name: "Delete 29 pages?" });
  await expect(question).toContainText("obor deletes its copies and the agents' files. 1 file in a project or outside the temp folders stays.");
  await question.getByRole("button", { name: "Delete" }).click();
  await expect(question).toHaveCount(0);
  await expect(rows).toHaveCount(1);
  expect(paths.filter((p) => existsSync(p)), "Note 1's file is the project's, Note 30 was not deleted").toEqual([paths[0], paths[29]]);
  await expect(rows).toContainText("Note 30");
  await rows.getByRole("link", { name: "Note 30" }).click();
  await expect(page).toHaveURL(/#\/x\//);
});
