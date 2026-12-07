// Flow 3, the keys face: the Answer panel draws the dialog as serve reads it (the row's dialog.read): the step strip,
// the choices as buttons whose tap is the choose action, the free row as a field whose Send is the text action, and
// only the actions the read offers (Back, Next, Submit answers); "Chat about this" and the raw keys sit under More
// keys, closed while choices are read. A permission dialog and Codex's, which serve does not read, keep the page's
// read: a tap is one digit, no action bar. Nothing jumps: up and down move the highlight, a tick toggles, a frame
// with no dialog for under 2 s is ignored, and the panel and the screen keep their boxes.
import { clock, expect, moreKeys, open, panelOf, record, scripted, step, test, writesWhen, type Scripted } from "./kit";
import type { APIRequestContext, Locator, Page } from "@playwright/test";

const screenOf = (page: Page, s: Scripted) => page.getByRole("region", { name: `Screen of ${s.agent}` });
const ACTION_MISMATCH = "The dialog was not where that goes: nothing was sent. It shows here as serve reads it now.";

// keysOf opens s's console on its form and turns to the keys face (Keys), and is the face.
async function keysOf(page: Page, s: Scripted) {
  await open(page, s);
  await page.getByRole("region", { name: "Answer the questions" }).getByRole("button", { name: "Keys" }).click();
  await expect(panelOf(page)).toBeVisible();
  return panelOf(page);
}

// tapped clicks control, waits until serve got write n (1-based) and the panel takes a press again, and is that write.
async function tapped(page: Page, request: APIRequestContext, s: Scripted, control: Locator, n: number) {
  await control.click();
  const writes = await writesWhen(request, s, n);
  await expect(page.locator(".out[data-state=pending]"), "serve answered it").toHaveCount(0);
  return writes[n - 1];
}

const button = (panel: Locator, name: string | RegExp) => panel.getByRole("button", { name, exact: typeof name === "string" });
const strip = (panel: Locator) => panel.getByRole("list", { name: "Steps" });

test("several questions: the step strip with the record's words; Next and Back are action writes, disabled at the ends; Submit answers is {action: submit}; the line after it", async ({ page, request }) => {
  const s = await scripted(request, "act");
  const panel = await keysOf(page, s);
  await expect(panel.getByText("Waiting at a question · 1 of 3")).toBeVisible();
  await expect(strip(panel).getByRole("listitem")).toHaveText(["Colour", "Fruits", "Submit"]);
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText("Colour");
  await expect(button(panel, /^1 Red/)).toBeVisible();
  await expect(button(panel, "Back"), "Back at the first step").toBeDisabled();
  await expect(button(panel, "Submit answers"), "no Submit before the last question").toHaveCount(0);

  const next = await tapped(page, request, s, button(panel, "Next"), 1);
  expect(next.method).toBe("answer");
  expect(next.req).toMatchObject({ action: "next" });
  expect(next.req.keys ?? []).toEqual([]);
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText("Fruits");
  await expect(button(panel, /^1 Apple/)).toBeVisible();
  await expect(button(panel, "Back")).toBeEnabled();
  await expect(button(panel, "Submit answers")).toBeVisible();

  expect((await tapped(page, request, s, button(panel, "Next"), 2)).req).toMatchObject({ action: "next" });
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText("Submit");
  await expect(button(panel, "Next"), "Next at the last step").toBeDisabled();
  await expect(button(panel, "Back")).toBeEnabled();

  expect((await tapped(page, request, s, button(panel, "Back"), 3)).req).toMatchObject({ action: "back" });
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText("Fruits");

  await button(panel, "Submit answers").click();
  const [, , , submit] = await writesWhen(request, s, 4);
  expect(submit.req).toMatchObject({ action: "submit" });
  expect(submit.req.keys ?? []).toEqual([]);
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Submitted · ${clock}`) })).toBeVisible();
  for (const w of (await record(request, s)).writes) expect(w.req.digit, "no write carries a digit").toBeUndefined();
});

test("free row: a tap focuses the field and sends nothing; Send is {action: text}; no write carries the free row's digit", async ({ page, request }) => {
  const s = await scripted(request, "act");
  const panel = await keysOf(page, s);
  const field = panel.getByRole("textbox", { name: "Your answer" });
  await expect(field).toHaveAttribute("placeholder", "Type something.");
  await field.click();
  await expect(field).toBeFocused();
  await page.waitForTimeout(300);
  expect((await record(request, s)).writes, "the tap sends nothing").toEqual([]);
  await field.fill("Teal");
  await button(panel, "Send").click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.req).toMatchObject({ action: "text", text: "Teal" });
  expect(w.req.keys ?? []).toEqual([]);
  expect(w.req.digit).toBeUndefined();
  await expect(button(panel, /^4 /), "the free row is no button").toHaveCount(0);
});

test("freerow: a choice tapped with the highlight on the free row is {action: choose} and ends at → Green, never 4. 2", async ({ page, request }) => {
  const s = await scripted(request, "freerow");
  await open(page, s);
  const panel = panelOf(page);
  const screen = screenOf(page, s);
  await expect(screen).toContainText("❯ 4. Type something.");
  await expect(panel.locator("form.free"), "the highlight on the free row").toHaveAttribute("data-highlighted", "");
  await button(panel, /^2 Green/).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.req).toMatchObject({ action: "choose", digit: 2 });
  expect(w.req.keys ?? []).toEqual([]);
  await expect(screen).toContainText("Which colour do you prefer? → Green");
  await expect(screen).not.toContainText("❯ 4. 2");
});

const desktop = { width: 1280, height: 800 };
const phone = { width: 390, height: 844 };
const jumps = [
  { name: "no question, desktop", scenario: "keys", viewport: desktop },
  { name: "a question held, the owner on Keys, desktop", scenario: "keysq", viewport: desktop },
  { name: "a question held, the owner on Keys, phone", scenario: "keysq", viewport: phone },
];

// watchShifts records the page's layout shifts from its first load (window.shifts); clearShifts empties the record.
async function watchShifts(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { shifts: { value: number; nodes: string[] }[] };
    w.shifts = [];
    new PerformanceObserver((list) => {
      for (const e of list.getEntries() as unknown as { value: number; sources?: { node?: Node }[] }[]) {
        w.shifts.push({ value: e.value, nodes: (e.sources ?? []).map((x) => (x.node instanceof Element ? x.node.outerHTML.slice(0, 80) : String(x.node?.nodeName))) });
      }
    }).observe({ type: "layout-shift", buffered: true });
  });
}
const clearShifts = (page: Page) => page.evaluate(() => ((window as unknown as { shifts: unknown[] }).shifts = []));
const shifts = (page: Page) => page.evaluate(() => (window as unknown as { shifts: { value: number; nodes: string[] }[] }).shifts);

// boxesOf is what must not move: the panel, its first choice and its More keys, the screen and the screen's scroll.
function boxesOf(panel: Locator, screen: Locator, first: Locator) {
  return async () => ({
    panel: await panel.boundingBox(),
    first: await first.boundingBox(),
    more: await panel.getByRole("button", { name: "More keys" }).boundingBox(),
    screen: await screen.boundingBox(),
    scroll: await screen.evaluate((el) => ({ top: el.scrollTop, height: el.scrollHeight })),
  });
}

for (const c of jumps) test(`up and down move the highlight, not the panel or the screen (${c.name})`, async ({ page, request }) => {
  await page.setViewportSize(c.viewport);
  await watchShifts(page);
  const s = await scripted(request, c.scenario);
  if (c.scenario === "keysq") await keysOf(page, s);
  else await open(page, s);
  const panel = await moreKeys(page);
  const screen = screenOf(page, s);
  await expect(screen).toContainText("❯ 1. Red");
  await expect(button(panel, /^1 Red.*highlighted$/)).toBeVisible();
  // the first draw's shifts, and More keys opening, are not the keys'
  await page.waitForTimeout(500);
  await clearShifts(page);
  const boxes = boxesOf(panel, screen, button(panel, /^1 Red/));
  const before = await boxes();
  expect(before.panel && before.screen, "the panel and the screen are drawn").toBeTruthy();
  // over every row: the colours, the free row and Chat about this (an exit: no choice is highlighted), and back
  const moves: [string, number][] = [["Down", 2], ["Down", 3], ["Up", 2], ["Down", 3], ["Down", 4], ["Down", 5], ["Up", 4],
    ["Up", 3], ["Up", 2], ["Up", 1]];
  const labels = ["Red", "Green", "Blue", "Type something.", "Chat about this"];
  for (const [i, [k, at]] of moves.entries()) {
    await tapped(page, request, s, button(panel, k), i + 1);
    await expect(screen).toContainText(`❯ ${at}. ${labels[at - 1]}`);
    if (at <= 3) await expect(button(panel, new RegExp(`^${at} ${labels[at - 1]}.*highlighted$`))).toBeVisible();
    else if (at === 4) await expect(panel.locator("form.free")).toHaveAttribute("data-highlighted", "");
    else await expect(panel.locator("[data-highlighted]")).toHaveCount(0);
    expect(await boxes(), `after ${k} to ${at}`).toEqual(before);
  }
  expect(await shifts(page), "layout shifts while pressing up and down").toEqual([]);
});

test("a tick that toggles and a frame with no dialog for under 2 s: the boxes stay equal, no shift", async ({ page, request }) => {
  await watchShifts(page);
  const s = await scripted(request, "flicker");
  await open(page, s);
  const panel = panelOf(page);
  const screen = screenOf(page, s);
  const apple = button(panel, /^1 Apple/);
  await expect(apple).toHaveAttribute("aria-pressed", "false");
  await page.waitForTimeout(500);
  await clearShifts(page);
  const boxes = boxesOf(panel, screen, apple);
  const before = await boxes();
  expect(before.panel && before.first, "the panel and its first choice are drawn").toBeTruthy();

  await step(request, s);
  await expect(screen).toContainText("[✔] Apple");
  await expect(apple, "the tick").toHaveAttribute("aria-pressed", "true");
  expect(await boxes(), "after the tick").toEqual(before);

  const dropped = Date.now();
  await step(request, s);
  await expect(screen).not.toContainText("Which fruits do you like?");
  await expect(apple, "the frame with no dialog is ignored").toHaveAttribute("aria-pressed", "true");
  expect(await boxes(), "on the frame with no dialog").toEqual(before);
  await step(request, s);
  await expect(screen).toContainText("[✔] Apple");
  expect(Date.now() - dropped, "the frame with no dialog lasted under 2 s").toBeLessThan(2000);
  expect(await boxes(), "the dialog back").toEqual(before);

  await step(request, s);
  await expect(screen).toContainText("[ ] Apple");
  await expect(apple, "the tick off").toHaveAttribute("aria-pressed", "false");
  expect(await boxes(), "after the tick off").toEqual(before);
  expect(await shifts(page), "layout shifts").toEqual([]);
});

test("More keys: closed by default; Chat about this only there; a dialog with nothing read opens the keypad", async ({ page, request }) => {
  const s = await scripted(request, "act");
  const panel = await keysOf(page, s);
  const toggle = button(panel, "More keys");
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(panel.getByRole("group", { name: "Keys" })).toHaveCount(0);
  await expect(button(panel, /Chat about this/), "not among the choices").toHaveCount(0);
  await moreKeys(page);
  for (const k of ["Up", "Down", "Left", "Right", "Tab", "Enter", "Esc"]) await expect(button(panel, k)).toBeVisible();
  const chat = panel.getByRole("group", { name: "Leave the questions" }).getByRole("button", { name: /^5 Chat about this/ });
  await expect(chat).toBeVisible();
  const w = await tapped(page, request, s, chat, 1);
  expect(w.req.keys).toEqual(["5"]);
  expect(w.req.action).toBeUndefined();

  const none = await scripted(request, "nothing");
  await open(page, none);
  await expect(panelOf(page).getByText("Waiting at a dialog")).toBeVisible();
  await expect(button(panelOf(page), "More keys")).toHaveAttribute("aria-expanded", "true");
  await expect(button(panelOf(page), "Down")).toBeVisible();
  await expect(panelOf(page).locator("button.choice")).toHaveCount(0);
});

for (const kind of ["agy", "opencode"]) test(`actions offered: only the row's actions draw (${kind})`, async ({ page, request }) => {
  const s = await scripted(request, `${kind}act`);
  const panel = await keysOf(page, s);
  await expect(panel.getByText("Waiting at a question · 1 of")).toBeVisible();
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText(kind === "agy" ? "Which colour do you prefer?" : "Colour");
  await expect(button(panel, "Back")).toBeDisabled();
  await expect(button(panel, "Submit answers"), "a single choice before the last question has no Submit").toHaveCount(0);
  const chose = await tapped(page, request, s, button(panel, /^2 Green/), 1);
  expect(chose.req).toMatchObject({ action: "choose", digit: 2 });
  expect((await tapped(page, request, s, button(panel, "Next"), 2)).req).toMatchObject({ action: "next" });
  await expect(button(panel, /^1 Apple/)).toBeVisible();
  await expect(button(panel, "Back")).toBeEnabled();
  await button(panel, "Submit answers").click();
  const [, , submit] = await writesWhen(request, s, 3);
  expect(submit.req).toMatchObject({ action: "submit" });
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Submitted · ${clock}`) })).toBeVisible();
});

test("an action refused mismatch: the dialog as serve reads it now, with the reason line", async ({ page, request }) => {
  const s = await scripted(request, "actmismatch");
  await open(page, s);
  const panel = panelOf(page);
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText("Fruits");
  await button(panel, "Next").click();
  await writesWhen(request, s, 1);
  await expect(page.getByRole("alert").filter({ hasText: "The dialog changed before the first key: nothing was sent." })).toBeVisible();
  await expect(panel.getByText(ACTION_MISMATCH)).toBeVisible();
  await expect(strip(panel).locator("[aria-current=step]")).toHaveText("Colour");
  await expect(button(panel, /^1 Red/)).toBeVisible();
});

for (const c of [
  { name: "permission", scenario: "permission", first: /^1 Yes/ },
  { name: "Codex", scenario: "codex", first: /^1 Yes, proceed \(y\)/ },
]) test(`${c.name}: choices as buttons, a digit is one write, no action bar`, async ({ page, request }) => {
  const s = await scripted(request, c.scenario);
  await open(page, s);
  const panel = panelOf(page);
  await expect(panel.getByText("Waiting at a dialog")).toBeVisible();
  await expect(button(panel, c.first)).toBeVisible();
  await expect(panel.getByRole("group", { name: "Actions" })).toHaveCount(0);
  await expect(strip(panel)).toHaveCount(0);
  const w = await tapped(page, request, s, button(panel, c.first), 1);
  expect(w.req.keys).toEqual(["1"]);
  expect(w.req.action).toBeUndefined();
  expect((await record(request, s)).writes).toHaveLength(1);
});
