// The agent's console on a phone (the android and iphone projects): what is typed on the soft keyboard reaches the
// pane, the keyboard resizes the page and covers neither the terminal's cursor row nor the prompt box (the header one line meanwhile), the
// prompt box is on screen and takes a tap, the Terminal's Full screen gives it the whole screen (kept when a tap opens the keyboard), and a repaint of the
// pane reads the terminal's cells once per frame. A soft keyboard's text comes as input events with no key event per
// letter (insertText); its opening is the viewport shrinking to the screen above it.
import { expect, insets, iosKeyboard, open, record, scripted, show, shownURL, step, test, writesWhen } from "./kit";
import type { Locator, Page } from "@playwright/test";

// keyboard is the height an iPhone's soft keyboard (its suggestion bar included) takes from the screen.
const keyboard = 336;

// openKeyboard shrinks the viewport to the screen above the keyboard; closeKeyboard gives the room back.
async function openKeyboard(page: Page) {
  const v = page.viewportSize()!;
  await page.setViewportSize({ width: v.width, height: v.height - keyboard });
}

// onScreen is whether all of el's box is inside what the screen shows (the visual viewport), with a height.
function onScreen(el: Locator) {
  return el.evaluate((e) => {
    const r = e.getBoundingClientRect();
    const v = window.visualViewport!;
    return r.height > 0 && r.top >= v.offsetTop - 0.5 && r.bottom <= v.offsetTop + v.height + 0.5
      && r.left >= v.offsetLeft - 0.5 && r.right <= v.offsetLeft + v.width + 0.5;
  });
}

// tappable is whether a tap at the middle of el lands on el (nothing covers it, it is not off the screen).
function tappable(el: Locator) {
  return el.evaluate((e) => {
    const r = e.getBoundingClientRect();
    const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    return !!at && (at === e || e.contains(at));
  });
}

// atFoot is how far el's bottom edge is above the bottom of what the screen shows, in px.
function atFoot(el: Locator) {
  return el.evaluate((e) => {
    const v = window.visualViewport!;
    return Math.round(v.offsetTop + v.height - e.getBoundingClientRect().bottom);
  });
}

// fontPx is el's computed font size in px (under 16 a focus zooms the page on iOS).
const fontPx = (el: Locator) => el.evaluate((e) => parseFloat(getComputedStyle(e).fontSize));

// openTerm opens s's Terminal view, live with its first paint, and is the terminal's input box.
async function openTerm(page: Page, s: Awaited<ReturnType<typeof scripted>>) {
  await open(page, s);
  await expect(page.locator(".term-view")).toHaveAttribute("data-state", "live");
  await expect(page.locator(".term-view canvas")).toBeVisible();
  return page.locator(".term-view .screen textarea");
}

test("Terminal: a tap focuses its input box (on screen, 16 px: no zoom) and the soft keyboard's text is serve's term write", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  const input = await openTerm(page, s);
  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input, "the tap focused the terminal's input box").toBeFocused();
  expect(await onScreen(input), "the input box is on screen").toBe(true);
  expect(await fontPx(input), "the input box's font is 16 px or more").toBeGreaterThanOrEqual(16);
  expect((await record(request, s)).writes, "nothing typed before the keyboard").toEqual([]);

  await page.keyboard.insertText("hi");
  const [w] = await writesWhen(request, s, 1);
  expect(w.method).toBe("term");
  expect(w.req.text, "the keyboard's text reached the pane").toBe("hi");
});

// cursorRow is where the terminal's cursor row is (the input box sits on its cell): below the box's first screenful,
// and inside the box now
const cursorRow = (page: Page) => page.evaluate(() => {
  const i = document.querySelector(".term-view .screen textarea") as HTMLElement;
  const b = document.querySelector(".term-view .scroll") as HTMLElement;
  const r = i.getBoundingClientRect(), k = b.getBoundingClientRect();
  return { below: i.offsetTop + i.offsetHeight > b.clientHeight, inside: r.top >= k.top - 0.5 && r.bottom <= k.bottom + 0.5 };
});

// cursorShown waits until, with the keyboard open, the terminal's box is on screen and the cursor's row inside it
async function cursorShown(page: Page, input: Locator) {
  await expect.poll(() => onScreen(page.locator(".term-view .scroll")), { message: "the box is on screen" }).toBe(true);
  await expect.poll(async () => (await cursorRow(page)).below, { message: "the precondition: the cursor's row is below the box's first screenful" }).toBe(true);
  await expect.poll(async () => (await cursorRow(page)).inside, { message: "the cursor's row is inside the box" }).toBe(true);
  expect(await onScreen(input), "the cursor's row is on screen").toBe(true);
}

// heights is the page's bar (App's sidebar, a phone's top bar) and the agent's header, 0 when hidden
const heights = (page: Page) => page.evaluate(() => {
  const h = (q: string) => (document.querySelector(q) as HTMLElement | null)?.getBoundingClientRect().height ?? 0;
  return { bar: Math.round(h(".shell > .side")), header: Math.round(h(".agent-console > .ahead")) };
});

test("Terminal with the keyboard open: the page lets the keyboard resize it, the header is one line, the page's bar gone, and the cursor's row is inside the box and on screen", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  const input = await openTerm(page, s);
  expect(await page.locator('meta[name="viewport"]').getAttribute("content"),
    "Android Chrome's keyboard resizes the page (the layout viewport and 100dvh), not only the visual viewport")
    .toContain("interactive-widget=resizes-content");
  const rest = await heights(page);
  expect(rest.bar, "the precondition: the page's bar shows with the keyboard closed").toBeGreaterThan(0);
  expect(rest.header, "the precondition: the full header with the keyboard closed").toBeGreaterThan(50);
  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input).toBeFocused();
  await openKeyboard(page);
  await expect.poll(() => heights(page), { message: "the header one line (name and status), the page's bar gone" })
    .toEqual({ bar: 0, header: expect.any(Number) });
  const open = await heights(page);
  expect(open.header, "one line (a touch target's height at most)").toBeLessThanOrEqual(44);
  await expect(page.locator(".agent-console > .ahead .words"), "its status shows").toBeVisible();
  await expect(page.locator(".agent-console > .ahead .name"), "its name shows").toContainText(s.agent);
  await cursorShown(page, input);
});

test("Terminal's Full screen: the header and the bars go and the terminal fills the screen (kept on a reload); the cursor's row shows with the keyboard open; Exit restores", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  let input = await openTerm(page, s);
  const view = page.locator(".term-view");
  // fills is whether the terminal's view takes all of what the screen shows, but a few px
  const fills = () => view.evaluate((e) => {
    const r = e.getBoundingClientRect();
    const v = window.visualViewport!;
    return r.top <= v.offsetTop + 8 && r.bottom >= v.offsetTop + v.height - 8 && r.left <= 8 && r.right >= v.width - 8;
  });
  expect(await fills(), "the precondition: the terminal does not fill the screen with the header").toBe(false);
  await page.getByRole("button", { name: "Full screen", exact: true }).tap();
  await expect(page.getByRole("button", { name: "Exit full screen" })).toBeVisible();
  await expect.poll(() => heights(page), { message: "the header and the page's bar are gone" }).toEqual({ bar: 0, header: 0 });
  await expect(page.getByRole("tab", { name: "Terminal" }), "the view switch is gone").toBeHidden();
  await expect.poll(fills, { message: "the terminal fills the screen" }).toBe(true);

  await page.reload();
  input = await openTerm(page, s);
  await expect(page.getByRole("button", { name: "Exit full screen" }), "kept on a reload").toBeVisible();
  await expect.poll(fills, { message: "still filling the screen" }).toBe(true);

  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input).toBeFocused();
  await openKeyboard(page);
  await expect.poll(fills, { message: "the terminal fills the screen above the keyboard" }).toBe(true);
  await cursorShown(page, input);

  await page.setViewportSize({ width: page.viewportSize()!.width, height: page.viewportSize()!.height + keyboard });
  await page.getByRole("button", { name: "Exit full screen" }).tap();
  await expect(page.getByRole("button", { name: "Full screen", exact: true })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Terminal" }), "the view switch is back").toBeVisible();
  await expect.poll(async () => (await heights(page)).header, { message: "the header is back" }).toBeGreaterThan(0);
  expect(await fills(), "the terminal no longer fills the screen").toBe(false);
});

test("Terminal's Full screen, then a tap that focuses the terminal with the keyboard open: Full screen stays on; the browser's own full screen asked for on Android, never on an iPhone (iOS WebKit ends it at that focus)", async ({ page, request }, info) => {
  // every request for the browser's own full screen, counted on the page (the browser's own still runs where it has one)
  await page.addInitScript(() => {
    const w = window as unknown as { fullAsks: number };
    w.fullAsks = 0;
    const own = Element.prototype.requestFullscreen;
    Element.prototype.requestFullscreen = function (this: Element, o?: FullscreenOptions) {
      w.fullAsks++;
      return own ? own.call(this, o) : Promise.resolve();
    };
  });
  const asks = () => page.evaluate(() => (window as unknown as { fullAsks: number }).fullAsks);
  const s = await scripted(request, "keys");
  const input = await openTerm(page, s);
  await expect(page.getByRole("button", { name: "Full screen", exact: true }), "the precondition: not full").toBeVisible();
  expect(await asks(), "the precondition: nothing asked yet").toBe(0);
  await page.getByRole("button", { name: "Full screen", exact: true }).tap();
  await expect(page.getByRole("button", { name: "Exit full screen" })).toBeVisible();
  await expect.poll(() => heights(page), { message: "the header and the page's bar are gone" }).toEqual({ bar: 0, header: 0 });

  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input, "the tap focused the terminal's input box").toBeFocused();
  await openKeyboard(page);
  await cursorShown(page, input);
  await expect(page.getByRole("button", { name: "Exit full screen" }), "Full screen stays on").toBeVisible();
  expect(await heights(page), "the header and the page's bar stay gone").toEqual({ bar: 0, header: 0 });
  expect(await asks(), `${info.project.name}: the browser's own full screen asked for`).toBe(info.project.name === "iphone" ? 0 : 1);
});

test("History: the prompt box is on screen at its foot and takes a tap (16 px: no zoom), and stays at the foot above the keyboard", async ({ page, request }) => {
  const s = await scripted(request, "chat");
  await open(page, s, "history");
  await expect(page.getByRole("tab", { name: /^History/ })).toHaveAttribute("aria-selected", "true");
  const box = page.getByRole("textbox", { name: "Prompt " + s.agent });
  await expect(box).toBeVisible();
  expect(await onScreen(box), "the prompt box is on screen").toBe(true);
  expect(await atFoot(box), "the prompt box is at the screen's foot").toBeLessThanOrEqual(24);
  expect(await tappable(box), "a tap on the prompt box lands on it").toBe(true);
  expect(await fontPx(box), "the prompt box's font is 16 px or more").toBeGreaterThanOrEqual(16);

  await box.tap();
  await expect(box, "the tap focused the prompt box").toBeFocused();
  await openKeyboard(page);
  await expect.poll(() => onScreen(box), { message: "the prompt box is on screen above the keyboard" }).toBe(true);
  expect(await atFoot(box), "the prompt box stays at the foot, right above the keyboard").toBeLessThanOrEqual(24);
  expect(await tappable(box), "the prompt box still takes a tap").toBe(true);
});

// The Home Screen app (the safe-area insets simulated, kit's insets): the home indicator under the screen's foot, the
// status bar over its top.

// footOf is how far the bottom of q's element is above the bottom of the page's window (the layout viewport), in px.
const footOf = (page: Page, q: string) =>
  page.evaluate((q) => Math.round(innerHeight - document.querySelector(q)!.getBoundingClientRect().bottom), q);

test("Home Screen app, History: the docked prompt's slot ends at the bottom safe-area inset (the box takes a tap); with an iPhone's keyboard open it ends right above the keyboard, no inset added", async ({ page, request }) => {
  const s = await scripted(request, "chat");
  await open(page, s, "history");
  const box = page.getByRole("textbox", { name: "Prompt " + s.agent });
  await expect(box).toBeVisible();
  const slot = ".agent-console > .slot";
  expect(await footOf(page, slot), "the precondition, insets 0: the slot at the screen's foot").toBe(0);

  await insets(page, { "--sat": "47px", "--sab": "34px" });
  await expect.poll(() => footOf(page, slot), { message: "the slot ends above the home indicator" }).toBe(34);
  expect(await tappable(box), "a tap on the prompt box lands on it").toBe(true);

  await box.tap();
  await expect(box, "the tap focused the prompt box").toBeFocused();
  await iosKeyboard(page, keyboard);
  await expect.poll(() => footOf(page, slot), { message: "the slot right above the keyboard: the inset not added" }).toBe(keyboard);
});

test("Home Screen app, Terminal focused on a phone: the page's bar hidden, the one-line header is the top, its line below the top safe-area inset", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  const input = await openTerm(page, s);
  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input).toBeFocused();
  await openKeyboard(page);
  await expect.poll(() => heights(page), { message: "the precondition: the page's bar gone" }).toEqual({ bar: 0, header: expect.any(Number) });
  // header is where the header's box and its line (the name and status) start, below the console's shell's top
  const header = () => page.evaluate(() => {
    const top = (q: string) => document.querySelector(q)!.getBoundingClientRect().top;
    const shell = top(".shell");
    return { box: Math.round(top(".agent-console > .ahead") - shell), line: Math.round(top(".agent-console > .ahead .who") - shell) };
  });
  const flat = await header();
  expect(flat.box, "the precondition, insets 0: the header is the top").toBe(0);
  expect(flat.line, "the precondition, insets 0: its line near the top").toBeLessThan(47);

  await insets(page, { "--sat": "47px", "--sab": "34px" });
  await expect.poll(header, { message: "the header's box still the top, its line moved below the status bar" })
    .toEqual({ box: 0, line: flat.line + 47 });
  expect((await heights(page)).header, "still one line below the inset").toBeLessThanOrEqual(44 + 47);
  await expect(page.locator(".agent-console > .ahead .name"), "its name shows").toContainText(s.agent);
  await expect(input, "the terminal keeps the focus").toBeFocused();
});

test("Terminal: a repaint of the pane reads the terminal's cells a few times, not once per row", async ({ page, request }) => {
  // every read of the terminal's cells (the wasm's viewport copy), counted on the page
  await page.addInitScript(() => {
    const w = window as unknown as { cellReads: number };
    w.cellReads = 0;
    const instantiate = WebAssembly.instantiate.bind(WebAssembly);
    (WebAssembly as { instantiate: unknown }).instantiate = async (m: WebAssembly.Module, imports: WebAssembly.Imports) => {
      const got = await instantiate(m, imports) as unknown as WebAssembly.Instance;
      const ex = got.exports as Record<string, unknown>;
      const read = ex.ghostty_render_state_get_viewport as ((...a: number[]) => number) | undefined;
      if (!read) return got;
      return { exports: { ...ex, ghostty_render_state_get_viewport: (...a: number[]) => (w.cellReads++, read(...a)) } };
    };
  });
  let rows = 0;
  const painted: string[] = [];
  page.on("websocket", (ws) => {
    if (!ws.url().includes("/api/v1/agent/term")) return;
    ws.on("framereceived", (f) => {
      if (typeof f.payload === "string") rows = Math.max(rows, (JSON.parse(f.payload) as { rows?: number }).rows ?? 0);
      else painted.push(new TextDecoder().decode(f.payload));
    });
  });
  const s = await scripted(request, "follow");
  await openTerm(page, s);
  await expect.poll(() => painted.at(-1) ?? "").toContain("output line 70 of step 0");
  await expect.poll(() => page.evaluate(() => (window as unknown as { cellReads: number }).cellReads),
    { message: "the counter sees the terminal's reads" }).toBeGreaterThan(0);
  expect(rows, "the precondition: the pane has many rows").toBeGreaterThan(50);

  await page.waitForTimeout(300);
  const before = await page.evaluate(() => (window as unknown as { cellReads: number }).cellReads);
  await step(request, s);
  await expect.poll(() => painted.at(-1) ?? "").toContain("output line 74 of step 1");
  await page.waitForTimeout(300);
  const reads = await page.evaluate(() => (window as unknown as { cellReads: number }).cellReads) - before;
  expect(reads, "the repaint was drawn").toBeGreaterThan(0);
  expect(reads, `a repaint of ${rows} rows reads the cells once per frame drawn`).toBeLessThanOrEqual(6);
});

test("Terminal whose program takes the mouse: a tap on it opens the keyboard and no link; the agent's unseen page stays a link above it, on screen, that a tap opens", async ({ page, request }) => {
  const s = await scripted(request, "chat");
  const title = "A long title that the row of a phone cannot hold whole";
  const { id } = await show(request, { project: s.project, agent: s.agent, file: "notes.txt", text: "what the agent wrote", title });
  // the scripted terminal reports no mouse mode: the socket's own message says the program takes the mouse
  await page.routeWebSocket(/.*/, (ws) => {
    const server = ws.connectToServer();
    server.onMessage((m) => ws.send(m));
    ws.onMessage((m) => {
      server.send(m);
      ws.send(JSON.stringify({ type: "mouse", on: true, motion: false }));
    });
  });
  const input = await openTerm(page, s);
  const link = page.getByRole("link", { name: "Shown: " + title });
  await expect(link).toBeVisible();
  expect(await onScreen(link), "on screen before the keyboard").toBe(true);
  expect(await tappable(link), "tappable before the keyboard").toBe(true);

  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input, "the precondition: the tap focused the terminal").toBeFocused();
  await openKeyboard(page);
  await expect(page.getByRole("tab", { name: "History" }), "the view switch gives its row to the view").toBeHidden();
  expect(await onScreen(link), "on screen above the keyboard").toBe(true);
  expect(await tappable(link), "tappable above the keyboard").toBe(true);
  await link.tap();
  await expect(page).toHaveURL(shownURL(s.project, id));
  await expect(page.getByText("what the agent wrote")).toBeVisible();
});
