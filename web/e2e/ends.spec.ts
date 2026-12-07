// Flow 6, how a question ends on the keys face: Claude's two questions with Fruits showing on the
// Answer panel. Closed in the terminal, the panel goes at once with the line and the prompt box comes
// back with its draft; one page's Submit answers closes the dialog and the other page says it was answered from
// another page; a question that leaves for one poll with no word and comes back with its id never leaves the panel.
// An action's partial reply shows serve's why and the panel stays at the dialog as serve reads it; an action refused
// gone says the question closed, and the panel goes once the row is idle; one refused busy says another answer is
// going in, and the next press goes.
import { clock, expect, open, panelOf, record, scripted, step, test, writesWhen, type Scripted } from "./kit";
import type { APIRequestContext, Locator, Page } from "@playwright/test";

const screenOf = (page: Page, s: Scripted) => page.getByRole("region", { name: `Screen of ${s.agent}` });
const button = (panel: Locator, name: string) => panel.getByRole("button", { name, exact: true });
const current = (panel: Locator) => panel.getByRole("list", { name: "Steps" }).locator("[aria-current=step]");

// keysFace waits for the panel's keys face at Fruits, and is the face.
async function keysFace(page: Page) {
  const panel = panelOf(page);
  await expect(panel).toBeVisible();
  await expect(current(panel)).toHaveText("Fruits");
  return panel;
}

// pressed clicks control, waits until serve got write n (1-based) and the page has its answer, and is that write.
async function pressed(page: Page, request: APIRequestContext, s: Scripted, control: Locator, n: number) {
  await control.click();
  const writes = await writesWhen(request, s, n);
  await expect(page.locator(".out[data-state=pending]"), "serve answered it").toHaveCount(0);
  return writes[n - 1];
}

test("closed in the terminal: the panel goes at once, the line says so, the prompt box is back with its draft", async ({ page, request }) => {
  const s = await scripted(request, "endclosed");
  await open(page, s, "history");
  const prompt = page.getByRole("textbox", { name: `Prompt ${s.agent}` });
  await prompt.fill("my draft");
  await step(request, s);
  await keysFace(page);
  await expect(prompt).toBeHidden();
  const left = Date.now();
  await step(request, s);
  await expect(prompt).toBeVisible();
  expect(Date.now() - left, "at once, not after the 3 s a question with no word stays").toBeLessThan(2500);
  await expect(panelOf(page)).toBeHidden();
  await expect(prompt).toHaveValue("my draft");
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`^Closed in the terminal · ${clock}$`) })).toBeVisible();
  expect((await record(request, s)).writes, "nothing sent").toEqual([]);
});

test("answered from another page: one page's Submit answers closes the dialog; the other says Answered from another page", async ({ context, request }) => {
  const s = await scripted(request, "endother");
  const [a, b] = [await context.newPage(), await context.newPage()];
  for (const p of [a, b]) {
    await open(p, s, "history");
    await keysFace(p);
  }
  const w = await pressed(a, request, s, button(panelOf(a), "Submit answers"), 1);
  expect(w.req).toMatchObject({ action: "submit" });
  await expect(a.getByRole("status").filter({ hasText: new RegExp(`Submitted · ${clock}`) })).toBeVisible();
  await expect(b.getByRole("status").filter({ hasText: new RegExp(`^Answered from another page · ${clock}$`) })).toBeVisible();
  await expect(panelOf(b)).toBeHidden();
  await expect(b.getByRole("textbox", { name: `Prompt ${s.agent}` })).toBeVisible();
  expect((await record(request, s)).writes, "one write: the first page's").toHaveLength(1);
});

// Skipped until the owner decides the keys face's fate after a phone check (docked to the terminal, or deleted): it
// reads the drawn screen, which the console does not have.
test.skip("blink: the question leaves for one poll with no word and comes back with its id; the panel never leaves and is not drawn anew", async ({ page, request }) => {
  const s = await scripted(request, "endblink");
  await open(page, s, "history");
  await keysFace(page);
  await page.evaluate(() => {
    const w = window as unknown as { left: boolean };
    const sel = 'section[aria-label="Answer the dialog"]';
    const first = document.querySelector(sel);
    w.left = !first;
    new MutationObserver(() => {
      if (document.querySelector(sel) !== first) w.left = true;
    }).observe(document.body, { childList: true, subtree: true });
  });
  await step(request, s);
  await expect(screenOf(page, s)).toContainText("❯ 2. [ ] Banana");
  await step(request, s);
  await expect(screenOf(page, s)).toContainText("❯ 1. [ ] Apple");
  const panel = panelOf(page);
  await expect(current(panel)).toHaveText("Fruits");
  expect(await page.evaluate(() => (window as unknown as { left: boolean }).left), "the panel never left").toBe(false);
  await expect(page.locator(".out[data-state=left]"), "no line on how it ended").toHaveCount(0);
  expect((await record(request, s)).writes, "nothing sent").toEqual([]);
});

// Skipped until the owner decides the keys face's fate after a phone check (docked to the terminal, or deleted): it
// reads the drawn screen, which the console does not have.
test.skip("an action's partial: the status line has serve's why; the panel stays at the dialog as serve reads it", async ({ page, request }) => {
  const s = await scripted(request, "endpartial");
  await open(page, s, "history");
  const panel = await keysFace(page);
  const w = await pressed(page, request, s, button(panel, "Submit answers"), 1);
  expect(w.req).toMatchObject({ action: "submit" });
  await expect(page.getByRole("status").filter({ hasText: "submit stopped: question 1 is still open" })).toBeVisible();
  await expect(page.getByRole("alert"), "keys went in: no refusal").toHaveCount(0);
  await expect(page.getByRole("status").filter({ hasText: "Submitted" }), "not submitted").toHaveCount(0);
  await expect(screenOf(page, s)).toContainText("☐ Colour  ☒ Fruits");
  await expect(panel).toBeVisible();
  await expect(current(panel)).toHaveText("Colour");
  await expect(button(panel, "Next")).toBeEnabled();
});

test("an action refused gone: the line says the question closed and nothing was sent; once the row is idle the panel goes", async ({ page, request }) => {
  const s = await scripted(request, "endgone");
  await open(page, s, "history");
  const panel = await keysFace(page);
  const w = await pressed(page, request, s, button(panel, "Next"), 1);
  expect(w.req).toMatchObject({ action: "next" });
  await expect(page.getByRole("alert").filter({ hasText: "The question closed before the first key: nothing was sent." })).toBeVisible();
  await step(request, s);
  await expect(panel).toBeHidden();
  await expect(page.getByRole("textbox", { name: `Prompt ${s.agent}` })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`^Closed in the terminal · ${clock}$`) })).toBeVisible();
  expect((await record(request, s)).writes, "one write").toHaveLength(1);
});

test("an action refused busy: the line says another answer is going in; the panel stays and its next press goes", async ({ page, request }) => {
  const s = await scripted(request, "endbusy");
  await open(page, s, "history");
  const panel = await keysFace(page);
  const first = await pressed(page, request, s, button(panel, "Next"), 1);
  expect(first.req).toMatchObject({ action: "next" });
  await expect(page.getByRole("alert").filter({ hasText: "Another answer is going into its pane: nothing was sent from here." })).toBeVisible();
  await expect(current(panel), "nothing moved").toHaveText("Fruits");
  await expect(button(panel, "Next"), "the panel takes a press again").toBeEnabled();
  const next = await pressed(page, request, s, button(panel, "Next"), 2);
  expect(next.req).toMatchObject({ action: "next" });
  expect(next.step, "taken once the other answer was done").toBe(1);
  await expect(current(panel)).toHaveText("Submit");
  await expect(page.getByRole("alert")).toHaveCount(0);
});
