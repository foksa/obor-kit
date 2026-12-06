// Flow 3, the keys face: a lead blocked at Claude's question dialog with no question held gets the Answer panel's
// choices (read from the screen) and keypad. Each key is one write; ↑ and ↓ move the terminal's highlight (the
// script's next frame) and neither the panel nor the screen moves; the free-text choice opens a box whose Send is the
// text; with the terminal's highlight on the free-text row, a digit tap must not type the digit into it.
import { expect, open, record, scripted, test, writesWhen, type Scripted } from "./kit";
import type { APIRequestContext, Page } from "@playwright/test";

const panelOf = (page: Page) => page.getByRole("region", { name: "Answer the dialog" });
const screenOf = (page: Page, s: Scripted) => page.getByRole("region", { name: `Screen of ${s.agent}` });

// pressed clicks button, waits until serve got write n (1-based) and the keypad takes a press again, and is that write.
async function pressed(page: Page, request: APIRequestContext, s: Scripted, button: ReturnType<Page["getByRole"]>, n: number) {
  await button.click();
  const writes = await writesWhen(request, s, n);
  await expect(panelOf(page).getByRole("button", { name: "Down", exact: true })).toBeEnabled();
  return writes[n - 1];
}

test("each key and each choice is one write of that key", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  await open(page, s);
  const panel = panelOf(page);
  await expect(panel.getByText("Waiting at a dialog")).toBeVisible();
  await expect(panel.getByRole("button", { name: /^1 Red/ })).toBeVisible();
  const keys = ["Down", "Down", "Up", "Right", "Left", "Enter", "Esc"];
  const sent = ["down", "down", "up", "right", "left", "enter", "esc"];
  for (const [i, k] of keys.entries()) {
    const w = await pressed(page, request, s, panel.getByRole("button", { name: k, exact: true }), i + 1);
    expect(w.method, k).toBe("answer");
    expect(w.req.keys, k).toEqual([sent[i]]);
    expect(w.req.text ?? "", k).toBe("");
  }
  const w = await pressed(page, request, s, panel.getByRole("button", { name: /^3 Blue/ }), keys.length + 1);
  expect(w.req.keys).toEqual(["3"]);
  expect((await record(request, s)).writes).toHaveLength(keys.length + 1);
});

test("the free-text choice opens a box and sends nothing; its Send is the text", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  await open(page, s);
  const panel = panelOf(page);
  const free = panel.getByRole("button", { name: /^4 Type something/ });
  await free.click();
  await expect(free).toHaveAttribute("aria-expanded", "true");
  const box = panel.getByRole("textbox", { name: "Your answer" });
  await expect(box).toBeVisible();
  expect((await record(request, s)).writes, "opening the box sends nothing").toEqual([]);
  await box.fill("Teal");
  await panel.getByRole("button", { name: "Send" }).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.req.keys ?? []).toEqual([]);
  expect(w.req.text).toBe("Teal");
});

const desktop = { width: 1280, height: 800 };
const phone = { width: 390, height: 844 };
const jumps = [
  { name: "no question, desktop", scenario: "keys", viewport: desktop },
  { name: "a question held, the owner on Keys, desktop", scenario: "keysq", viewport: desktop },
  { name: "a question held, the owner on Keys, phone", scenario: "keysq", viewport: phone },
];

for (const c of jumps) test(`up and down move the highlight, not the panel or the screen (${c.name})`, async ({ page, request }) => {
  await page.setViewportSize(c.viewport);
  await page.addInitScript(() => {
    const w = window as unknown as { shifts: { value: number; nodes: string[] }[] };
    w.shifts = [];
    new PerformanceObserver((list) => {
      for (const e of list.getEntries() as unknown as { value: number; sources?: { node?: Node }[] }[]) {
        w.shifts.push({ value: e.value, nodes: (e.sources ?? []).map((x) => (x.node instanceof Element ? x.node.outerHTML.slice(0, 80) : String(x.node?.nodeName))) });
      }
    }).observe({ type: "layout-shift", buffered: true });
  });
  const s = await scripted(request, c.scenario);
  await open(page, s);
  if (c.scenario === "keysq") await page.getByRole("region", { name: "Answer the questions" }).getByRole("button", { name: "Keys" }).click();
  const panel = panelOf(page);
  const screen = screenOf(page, s);
  await expect(screen).toContainText("❯ 1. Red");
  await expect(panel.getByRole("button", { name: /^1 Red.*selected$/ })).toBeVisible();
  // the first draw's shifts are not the keys'
  await page.waitForTimeout(500);
  await page.evaluate(() => ((window as unknown as { shifts: unknown[] }).shifts = []));
  const boxes = async () => ({
    panel: await panel.boundingBox(),
    keypad: await panel.getByRole("group", { name: "Keys" }).boundingBox(),
    first: await panel.getByRole("button", { name: /^1 Red/ }).boundingBox(),
    screen: await screen.boundingBox(),
    // the screen's own scroll: its rows stay where they are
    scroll: await screen.evaluate((el) => ({ top: el.scrollTop, height: el.scrollHeight })),
  });
  const before = await boxes();
  expect(before.panel && before.screen, "the panel and the screen are drawn").toBeTruthy();
  // over every row: the colours, the free-text row and Chat about this, and back
  const moves: [string, number][] = [["Down", 2], ["Down", 3], ["Up", 2], ["Down", 3], ["Down", 4], ["Down", 5], ["Up", 4],
    ["Up", 3], ["Up", 2], ["Up", 1]];
  const labels = ["Red", "Green", "Blue", "Type something.", "Chat about this"];
  for (const [i, [k, at]] of moves.entries()) {
    await pressed(page, request, s, panel.getByRole("button", { name: k, exact: true }), i + 1);
    await expect(screen).toContainText(`❯ ${at}. ${labels[at - 1]}`);
    await expect(panel.getByRole("button", { name: new RegExp(`^${at} ${labels[at - 1]}.*selected$`) })).toBeVisible();
    expect(await boxes(), `after ${k} to ${at}`).toEqual(before);
  }
  const shifts = await page.evaluate(() => (window as unknown as { shifts: { value: number; nodes: string[] }[] }).shifts);
  expect(shifts, "layout shifts while pressing up and down").toEqual([]);
});

test.fail("a digit tap with the highlight on the free-text row chooses, not types into the row", async ({ page, request }) => {
  // Known bug (test.fail until it is fixed): the tap sends the bare digit, which Claude types into its free-text row
  // when the highlight is there (the capture's "2Tone").
  const s = await scripted(request, "freerow");
  await open(page, s);
  const panel = panelOf(page);
  const screen = screenOf(page, s);
  await expect(screen).toContainText("❯ 4. Type something.");
  await expect(panel.getByRole("button", { name: /^4 Type something.*selected$/ })).toBeVisible();
  await panel.getByRole("button", { name: /^2 Green/ }).click();
  const [w] = await writesWhen(request, s, 1);
  test.info().annotations.push({ type: "sent", description: JSON.stringify(w.req.keys) });
  expect(w.req.keys, "the tap sends Green's digit").toContain("2");
  await expect(screen).toContainText("Which colour do you prefer? → Green");
  await expect(screen).not.toContainText("❯ 4. 2");
});
