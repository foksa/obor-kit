// The Terminal view on the scripted pane: obor web's socket paints the script's frame as the pane's screen, and what is
// typed in it reaches the pane (serve's record: a write of method term) and moves the script, whose next frame the
// socket paints.
import { backend, expect, insets, iosKeyboard, open, record, scripted, test, writesWhen } from "./kit";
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

// oborsIcon: the page's icon link is an SVG the server has, and the sidebar's mark, beside the word obor that names its
// link, shows that same file, loaded by the page under its own content security policy; the Home Screen icons (the
// 180 apple-touch-icon and the manifest's 512) answer as PNGs, the manifest's resolved against the manifest's own URL.
async function oborsIcon(page: Page) {
  const url = await page.locator('link[rel="icon"]').evaluate((l) => (l as HTMLLinkElement).href);
  const r = await page.request.get(url);
  expect(r.status(), url).toBe(200);
  expect(r.headers()["content-type"]).toContain("image/svg+xml");
  const mark = page.getByRole("navigation", { name: "obor" }).getByRole("link", { name: "obor", exact: true }).locator("img");
  await expect(mark).toBeVisible();
  await expect.poll(() => mark.evaluate((i) => (i as HTMLImageElement).naturalWidth), { message: "the mark loaded" }).toBeGreaterThan(0);
  expect(await mark.evaluate((i) => (i as HTMLImageElement).src), "the mark is the tab's icon").toBe(url);

  const touch = await page.locator('link[rel="apple-touch-icon"][sizes="180x180"]').evaluate((l) => (l as HTMLLinkElement).href);
  const touchR = await page.request.get(touch);
  expect(touchR.status(), touch).toBe(200);
  expect(touchR.headers()["content-type"], touch).toContain("image/png");

  const manifestUrl = await page.locator('link[rel="manifest"]').evaluate((l) => (l as HTMLLinkElement).href);
  const manifestR = await page.request.get(manifestUrl);
  expect(manifestR.status(), manifestUrl).toBe(200);
  const manifest = await manifestR.json() as { icons?: { src: string, sizes: string, type: string }[] };
  const icon = manifest.icons?.find((i) => i.sizes === "512x512");
  expect(icon, "the manifest names a 512x512 icon").toBeTruthy();
  expect(icon!.type, "the manifest's 512 icon is a PNG").toBe("image/png");
  const iconUrl = new URL(icon!.src, manifestUrl).href;
  const iconR = await page.request.get(iconUrl);
  expect(iconR.status(), iconUrl).toBe(200);
  expect(iconR.headers()["content-type"], iconUrl).toContain("image/png");
}

test("Terminal: the step's frame is painted; Down on the key bar is serve's term write {keys: [down]}, and the next step's frame is painted; the tab and the sidebar carry obor's icon, and the Home Screen icons (apple-touch-icon, the manifest's 512) answer as PNGs", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  const got = paints(page);
  await open(page, s);
  await oborsIcon(page);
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

// stripDelta is the largest difference of one colour channel between two same-sized screenshots (PNG), decoded in page.
async function stripDelta(page: Page, a: Buffer, b: Buffer): Promise<number> {
  return page.evaluate(async ([a, b]) => {
    const pixels = async (png: string) => {
      const img = new Image();
      img.src = `data:image/png;base64,${png}`;
      await img.decode();
      const c = document.createElement("canvas");
      c.width = img.width;
      c.height = img.height;
      const g = c.getContext("2d")!;
      g.drawImage(img, 0, 0);
      return g.getImageData(0, 0, c.width, c.height).data;
    };
    const [p, q] = [await pixels(a), await pixels(b)];
    let most = 0;
    for (let i = 0; i < p.length; i++) most = Math.max(most, Math.abs(p[i] - q[i]));
    return most;
  }, [a.toString("base64"), b.toString("base64")]);
}

// The Home Screen app on an iPad (an iPad viewport, the safe-area insets simulated on app.css's --sat/--sar/--sab/--sal,
// which Chrome's env(safe-area-inset-*) leaves 0): the system's status bar strip covers the top of the screen.
test.describe("an iPad's Home Screen app", () => {
  test.use({ viewport: { width: 1024, height: 768 }, hasTouch: true });

  test("Terminal's Full screen with safe-area insets: the bar starts at the top inset, the view inside every inset; with insets 0 it is edge to edge", async ({ page, request }) => {
    const s = await scripted(request, "keys");
    await open(page, s);
    const view = page.locator(".term-view");
    await expect(view).toHaveAttribute("data-state", "live");
    await page.getByRole("button", { name: "Full screen", exact: true }).click();
    await expect(page.getByRole("button", { name: "Exit full screen" })).toBeVisible();
    await expect(page.locator("header.top"), "App's top bar hidden").toBeHidden();
    // box is where the bar, the view and the terminal's box sit, and the window's size
    const box = () => page.evaluate(() => {
      const at = (q: string) => document.querySelector(q)!.getBoundingClientRect();
      const bar = at(".term-view .bar"), v = at(".term-view"), b = at(".term-view .scroll");
      return {
        barTop: Math.round(bar.top), viewLeft: Math.round(v.left), viewRight: Math.round(innerWidth - v.right),
        viewBottom: Math.round(innerHeight - v.bottom), boxTop: Math.round(b.top), boxBottom: Math.round(innerHeight - b.bottom),
      };
    });
    const flat = await box();
    expect(flat, "the precondition, insets 0: the view edge to edge, the bar at the very top")
      .toMatchObject({ barTop: 0, viewLeft: 0, viewRight: 0, viewBottom: 0 });

    const insets = { "--sat": "24px", "--sar": "10px", "--sab": "20px", "--sal": "30px" };
    await page.evaluate((i) => { for (const [k, v] of Object.entries(i)) document.documentElement.style.setProperty(k, v); }, insets);
    await expect.poll(box, { message: "the bar under the status bar, the view inside the side and bottom insets" })
      .toMatchObject({ barTop: 24, viewLeft: 30, viewRight: 10, viewBottom: 20 });
    const inset = await box();
    expect(inset.boxTop, "the terminal's box below the bar").toBeGreaterThan(24);
    expect(inset.boxBottom, "the terminal's box above the bottom inset").toBeGreaterThanOrEqual(20);

    await page.getByRole("button", { name: "Exit full screen" }).click();
    await expect(page.locator("header.top"), "App's top bar back").toBeVisible();
    const top = await page.locator("header.top .crumbs").evaluate((e) => Math.round(e.getBoundingClientRect().top));
    expect(top, "outside Full screen the top bar's crumbs are below the status bar too").toBeGreaterThanOrEqual(24);
  });

  // The top edge band WebKit samples (app.css's .edge): Chrome cannot emulate display-mode, so the test turns the
  // page's own (display-mode: standalone) rule on through the CSSOM.
  test("Home Screen app's top edge: from the first render, before any tap, a band WebKit takes as the top's fixed element (fixed, full width, over 10px, opaque, topmost, no taps) that paints nothing, still there in Full screen; in the browser none", async ({ page, request }) => {
    const s = await scripted(request, "keys");
    await open(page, s);
    await expect(page.locator(".term-view")).toHaveAttribute("data-state", "live");
    const band = page.locator("body > .edge");
    await expect(band, "the precondition: the band is in the page").toHaveCount(1);
    await expect(band, "in the browser (not the Home Screen app) the band is not shown").toBeHidden();
    const strip = { x: 0, y: 0, width: 1024, height: 12 };
    // before is the top strip once two shots in a row agree (the page's first paints have settled)
    let before = Buffer.alloc(0);
    await expect(async () => {
      const a = await page.screenshot({ clip: strip });
      before = await page.screenshot({ clip: strip });
      expect(before.equals(a), "the strip settled").toBe(true);
    }).toPass();

    const turned = await page.evaluate(() => {
      let n = 0;
      for (const sheet of Array.from(document.styleSheets)) {
        for (const rule of Array.from(sheet.cssRules)) {
          if (rule instanceof CSSMediaRule && rule.media.mediaText.includes("display-mode: standalone")) {
            rule.media.mediaText = "all";
            n++;
          }
        }
      }
      return n;
    });
    expect(turned, "the page has its standalone rule").toBeGreaterThan(0);
    // shown is the band's box and the style WebKit reads, and the page's background
    const shown = () => band.evaluate((e) => {
      const r = e.getBoundingClientRect(), cs = getComputedStyle(e);
      return {
        display: cs.display, position: cs.position, top: r.top, left: r.left, width: r.width, fullWidth: innerWidth,
        height: r.height, background: cs.backgroundColor, page: getComputedStyle(document.body).backgroundColor,
        clip: cs.backgroundClip, pointer: cs.pointerEvents, z: cs.zIndex,
      };
    });
    const first = await shown();
    expect(first, "fixed across the whole top edge, on the page's background colour (opaque rgb), clipped to no text, no taps, topmost")
      .toMatchObject({ display: "block", position: "fixed", top: 0, left: 0, width: first.fullWidth, background: first.page,
        clip: "text", pointer: "none", z: "2147483647" });
    expect(first.background, "opaque: rgb, no alpha").toMatch(/^rgb\(/);
    expect(first.height, "taller than WebKit's 10px").toBeGreaterThan(10);
    // its own layer may move a border's antialiasing by a level or two, a painted band moves the strip's borders and
    // text by far more (the control: the same band with its background painted)
    expect(await stripDelta(page, before, await page.screenshot({ clip: strip })), "the band paints nothing: the top strip looks the same")
      .toBeLessThanOrEqual(2);
    await band.evaluate((e) => { (e as HTMLElement).style.backgroundClip = "border-box"; });
    expect(await stripDelta(page, before, await page.screenshot({ clip: strip })), "the control: painted, the strip changes")
      .toBeGreaterThan(2);
    await band.evaluate((e) => { (e as HTMLElement).style.backgroundClip = ""; });

    await page.getByRole("button", { name: "Full screen", exact: true }).click();
    await expect(page.getByRole("button", { name: "Exit full screen" })).toBeVisible();
    expect(await shown(), "in Full screen the band is still there, unchanged").toEqual(first);
  });

  // footOf is how far the bottom of q's element is above the bottom of the page's window (the layout viewport), in px.
  const footOf = (page: Page, q: string) =>
    page.evaluate((q) => Math.round(innerHeight - document.querySelector(q)!.getBoundingClientRect().bottom), q);

  test("Home Screen app, Terminal outside Full screen with the slot hidden: the Keys row moves up by the bottom safe-area inset; with the keyboard over the page (the visual viewport shorter) no inset is added", async ({ page, request }) => {
    const s = await scripted(request, "keys");
    await open(page, s);
    await expect(page.locator(".term-view")).toHaveAttribute("data-state", "live");
    await expect(page.getByRole("button", { name: "Full screen", exact: true }), "the precondition: not Full screen").toBeVisible();
    await expect(page.locator(".agent-console > .slot"), "the precondition: the slot hidden, the view the console's last row").toBeHidden();
    await expect(page.getByRole("button", { name: "Keys", exact: true }), "the precondition: a touch screen opens the Keys row")
      .toHaveAttribute("aria-pressed", "true");
    await expect(page.getByRole("toolbar", { name: "Keys" })).toBeVisible();
    const keys = () => footOf(page, ".term-view .keys");
    const flat = await keys();
    expect(flat, "the precondition, insets 0: the Keys row at the foot but the body's padding").toBeLessThanOrEqual(16);

    await insets(page, { "--sat": "24px", "--sab": "20px" });
    await expect.poll(keys, { message: "the Keys row above the home indicator" }).toBe(flat + 20);

    await page.locator(".term-view canvas").click({ position: { x: 40, y: 40 } });
    await expect(page.locator(".term-view .screen textarea"), "the terminal focused").toBeFocused();
    await iosKeyboard(page, 300);
    await expect.poll(keys, { message: "the Keys row right above the keyboard: the inset not added" }).toBe(flat + 300);
    await expect(page.getByRole("toolbar", { name: "Keys" }), "the Keys row still open").toBeVisible();
  });

  test("Home Screen app, Terminal of a stopped agent outside Full screen: the slot with its Start ends at the bottom safe-area inset; with insets 0 at the foot", async ({ page, request }) => {
    const s = await scripted(request, "stopped");
    await open(page, s);
    await expect(page.getByRole("button", { name: "Start " + s.agent, exact: true }), "the precondition: the slot shows Start").toBeVisible();
    const slot = () => footOf(page, ".agent-console > .slot");
    expect(await slot(), "the precondition, insets 0: the slot at the screen's foot").toBe(0);

    await insets(page, { "--sat": "24px", "--sab": "20px" });
    await expect.poll(slot, { message: "the slot ends above the home indicator" }).toBe(20);
  });

  test("Home Screen app, Setup with a staged change: the dock of unsaved changes sticks 16px above the bottom safe-area inset; with insets 0 16px above the foot", async ({ page, request }) => {
    const s = await scripted(request, "keys");
    await page.goto(`${backend()}/#/s/${encodeURIComponent(s.project)}`);
    const web = page.getByRole("radiogroup", { name: "Web control" });
    await expect(web).toBeVisible();
    await web.getByRole("radio", { name: "off" }).click();
    const dock = page.getByRole("region", { name: "Unsaved changes" });
    await expect(dock, "the change staged: the dock shows").toBeVisible();
    expect(await page.evaluate(() => document.scrollingElement!.scrollHeight > innerHeight),
      "the precondition: the page is taller than the window (the dock is stuck, not in its place)").toBe(true);
    await page.evaluate(() => window.scrollTo(0, 0));
    const foot = () => footOf(page, ".dock");
    expect(await foot(), "the precondition, insets 0: 16px above the foot").toBe(16);

    await insets(page, { "--sat": "24px", "--sab": "20px" });
    await expect.poll(foot, { message: "16px above the home indicator" }).toBe(36);
  });
});
