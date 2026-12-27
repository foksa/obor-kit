// A shown image in a real browser, whose layout jsdom has not: the viewer a click opens over the window, its two sizes,
// the drag and the way back; and several images on one page. And the list: several pages deleted at once.
import { existsSync } from "node:fs";
import { backend, expect, scripted, show, shownURL, test } from "./kit";

const svg = (w: number, h: number) => `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}"><rect width="100%" height="100%" fill="teal"/></svg>`;

// partAt is the point of img under at, as parts of its size; under is how far that part of it lies from at now.
type Box = { x: number; y: number; width: number; height: number };
type Point = { x: number; y: number };
const partAt = (b: Box, at: Point) => ({ x: (at.x - b.x) / b.width, y: (at.y - b.y) / b.height });
const under = (b: Box, part: Point, at: Point) => Math.max(Math.abs(b.x + b.width * part.x - at.x), Math.abs(b.y + b.height * part.y - at.y));

test("a single image starts whole; a click opens it over the window, fitted, a click there draws it one to one with the clicked point still under the pointer, and a click again fits it", async ({ page, request }) => {
  const { project } = await scripted(request, "chat");
  const { id } = await show(request, { project, file: "large.svg", text: svg(3000, 2000), title: "Large" });
  let reads = 0;
  page.on("request", (r) => { if (r.method() === "GET" && r.url().includes("/api/shown/image")) reads++; });
  await page.goto(shownURL(project, id));
  const small = page.getByRole("button", { name: "Open Large larger" });
  const fit = (await small.boundingBox())!;
  expect(fit.width / fit.height).toBeCloseTo(1.5, 1);
  expect(fit.y + fit.height, "whole on the screen").toBeLessThanOrEqual(page.viewportSize()!.height);
  const readsBefore = reads;

  await small.click();
  const viewer = page.getByRole("dialog", { name: "Large" });
  const img = viewer.locator("img");
  const view = page.viewportSize()!;
  const whole = (await img.boundingBox())!;
  expect(whole.width, "larger than on the page").toBeGreaterThan(fit.width * 1.25);
  expect(whole.y + whole.height, "edge to edge").toBeCloseTo(view.height, 0);
  await expect(img, "the keyboard's place").toBeFocused();

  const at = { x: Math.round(whole.x + whole.width * 0.6), y: Math.round(whole.y + whole.height * 0.55) };
  await page.mouse.click(at.x, at.y);
  await expect(img).toHaveAttribute("aria-pressed", "true");
  const one = (await img.boundingBox())!;
  expect([one.width, one.height]).toEqual([3000, 2000]);
  expect(under(one, partAt(whole, at), at), "the clicked point").toBeLessThan(2);

  // a drag moves the image with the pointer and is no click
  await page.mouse.move(600, 500);
  await page.mouse.down();
  await page.mouse.move(500, 440, { steps: 4 });
  await page.mouse.up();
  const moved = (await img.boundingBox())!;
  expect([moved.x - one.x, moved.y - one.y]).toEqual([-100, -60]);
  await expect(img).toHaveAttribute("aria-pressed", "true");

  await page.mouse.click(at.x, at.y);
  await expect(img).toHaveAttribute("aria-pressed", "false");
  expect((await img.boundingBox())!.width).toBeCloseTo(whole.width, 0);
  expect(reads, "the viewer draws the bytes the page has").toBe(readsBefore);

  await page.mouse.click(4, view.height - 4); // beside it
  await expect(viewer).toHaveCount(0);
  await expect(small).toBeFocused();
});

test("an image that fits at its own size is drawn at that size and opens nothing", async ({ page, request }) => {
  const { project } = await scripted(request, "chat");
  const { id } = await show(request, { project, file: "small.svg", text: svg(200, 100), title: "Small" });
  await page.goto(shownURL(project, id));
  const img = page.getByRole("img", { name: "Small" });
  const box = (await img.boundingBox())!;
  expect([box.width, box.height]).toEqual([200, 100]);
  await img.click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /larger/ })).toHaveCount(0);
});

for (const [name, width, opensFull] of [["a phone", 390, true], ["a desktop", 1280, false]] as const) {
  test(`two wide images on ${name}: a click makes the image wider, at ${opensFull ? "full size at once" : "the window's size, then full size"}, the clicked point in view; closing keeps the page's place`, async ({ page, request }) => {
    await page.setViewportSize({ width, height: 844 });
    const { project } = await scripted(request, "chat");
    const { id } = await show(request, { project, file: "one.svg", text: svg(2700, 4000), title: "Two", more: [{ file: "two.svg", text: svg(2700, 1500) }] });
    await page.goto(shownURL(project, id));
    const small = page.getByRole("button", { name: "Open B: two.svg larger" });
    await small.scrollIntoViewIfNeeded();
    await page.evaluate(() => scrollBy(0, 60));
    const scrolled = await page.evaluate(() => scrollY);
    expect(scrolled, "precondition: the page is scrolled").toBeGreaterThan(0);
    const was = (await small.boundingBox())!;
    const at = { x: Math.round(was.x + was.width * 0.7), y: Math.round(was.y + was.height * 0.4) };
    const part = partAt(was, at);
    await page.mouse.click(at.x, at.y);

    const viewer = page.getByRole("dialog", { name: "B two.svg" });
    const img = viewer.locator("img");
    await expect(img).toHaveAttribute("aria-pressed", String(opensFull));
    let now = (await img.boundingBox())!;
    expect(now.width).toBeGreaterThan(was.width * 1.25);
    if (!opensFull) {
      const p = { x: now.x + now.width * part.x, y: now.y + now.height * part.y };
      await page.mouse.click(p.x, p.y);
      await expect(img).toHaveAttribute("aria-pressed", "true");
      now = (await img.boundingBox())!;
      expect(under(now, part, p), "the clicked point").toBeLessThan(2);
    }
    expect(now.width).toBe(2700);
    const stage = (await viewer.locator(".stage").boundingBox())!;
    const point = { x: now.x + now.width * part.x, y: now.y + now.height * part.y };
    expect(point.x >= stage.x && point.x <= stage.x + stage.width && point.y >= stage.y && point.y <= stage.y + stage.height, "the clicked point is in view").toBe(true);

    await viewer.getByRole("button", { name: "Close" }).click();
    await expect(viewer).toHaveCount(0);
    expect(await page.evaluate(() => scrollY)).toBe(scrolled);
    await expect(small).toBeFocused();
  });
}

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
    await expect(figures.locator("img")).toHaveCount(3);
    await expect(page.locator("figcaption")).toHaveText([/^A\s*title\.svg$/, /^B\s*broken\.png$/, /^C\s*tall\.svg$/, /^D\s*small\.svg$/]);
    await expect(figures.nth(1)).toContainText("This browser cannot draw this image.");
    await expect(page.locator(".shown-page .meta")).toContainText("4 images");

    const at = await figures.evaluateAll((all) => all.map((f) => { const r = f.getBoundingClientRect(); return { x: r.x, y: r.y }; }));
    expect(new Set(at.map((r) => r.x)).size, "columns").toBe(columns);
    for (let i = 1; i < at.length; i++) expect(at[i].y > at[i - 1].y || at[i].x > at[i - 1].x, `image ${i} after the one before`).toBe(true);

    const sizes = await figures.locator("img").evaluateAll((all) => all.map((i) => {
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
