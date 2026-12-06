// Flow 2, a form's send that did not finish: a partial walk (serve's reply: the first question went in, the
// multi-select stopped it; the screen then shows the multi-select, not the first question untouched) turns the panel to
// its keys face with the reason and serve's why; refusals say why nothing was sent: gone and busy close the form,
// mismatch (the screen moved before the walk) says so on the line and turns to the keys face with its reason.
import { clock, expect, open, scripted, test, writesWhen, type Scripted } from "./kit";
import type { Page } from "@playwright/test";

const PARTIAL = "Not all answers went in: check the screen and finish by keys.";
const MISMATCH = "The screen doesn't show the question it asked: answer by keys.";

// submitted opens s's console, answers both questions and submits them; it is the write serve got.
async function submitted(page: Page, request: Parameters<typeof writesWhen>[0], s: Scripted) {
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  await form.getByRole("radio", { name: /^Green/ }).click();
  await form.getByRole("checkbox", { name: /^Cherry/ }).click();
  await form.getByRole("button", { name: "Submit" }).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.req.answers).toEqual([{ options: [1], text: "" }, { options: [2], text: "" }]);
  return form;
}

// keysFace is the panel's keys face, its keypad pressable.
async function keysFace(page: Page) {
  const panel = page.getByRole("region", { name: "Answer the dialog" });
  await expect(panel).toBeVisible();
  for (const k of ["Up", "Down", "Enter", "Esc"]) await expect(panel.getByRole("button", { name: k, exact: true })).toBeEnabled();
  return panel;
}

// afterWalk waits until the page drew the frame the walk left (the multi-select tab): its screen and the panel's
// choices read from it. The stream sends a poll's status before its screen, so the row the page shows is that poll's.
async function afterWalk(page: Page, agent: string) {
  await expect(page.getByRole("region", { name: `Screen of ${agent}` })).toContainText("Which fruits do you like?");
  await expect(page.getByRole("region", { name: "Answer the dialog" }).getByRole("button", { name: /^1 \[ \] Apple/ })).toBeVisible();
}

// shown is whether locator is visible now (no wait: a line that shows for a moment and goes does not count).
const shown = async (l: ReturnType<Page["getByText"]>) => await l.isVisible();

test.fail("a partial reply turns to the keys face with the reason and serve's why", async ({ page, request }) => {
  // Known bug (test.fail until it is fixed): the reason line shows only while the row carries the question, and the
  // row drops it once the screen no longer shows the first question untouched, which is what a partial walk leaves:
  // the panel says "Waiting at a dialog" with no reason.
  const s = await scripted(request, "partial");
  const form = await submitted(page, request, s);
  await expect(form).toBeHidden();
  await expect(page.getByRole("status").filter({ hasText: "the multi-select did not show Cherry ticked" })).toBeVisible();
  const panel = await keysFace(page);
  await afterWalk(page, s.agent);
  expect(await shown(panel.getByText("Waiting at a question")), "the head: a question").toBe(true);
  expect(await shown(panel.getByText(PARTIAL)), "the reason line").toBe(true);
  await expect(panel.getByRole("button", { name: "Form" })).toHaveCount(0);
});

test("gone: the question was answered in the terminal; the line says it closed", async ({ page, request }) => {
  const s = await scripted(request, "gone");
  const form = await submitted(page, request, s);
  await expect(page.getByRole("alert").filter({ hasText: new RegExp(`Closed in the terminal · ${clock}`) })).toBeVisible();
  await expect(form).toBeHidden();
});

test("busy: another answer walks the dialog; the line says it closed and the form gives way to the keys", async ({ page, request }) => {
  const s = await scripted(request, "busy");
  const form = await submitted(page, request, s);
  await expect(page.getByRole("alert").filter({ hasText: new RegExp(`Closed in the terminal · ${clock}`) })).toBeVisible();
  await expect(form).toBeHidden();
  await keysFace(page);
});

test.fail("mismatch: the screen moved before the walk; the line says nothing was sent and the keys face gives the reason", async ({ page, request }) => {
  // Known bug (test.fail until it is fixed), as with partial: the screen that refused the walk no longer shows the
  // first question untouched, so the row drops the question and the panel shows no reason.
  const s = await scripted(request, "mismatch");
  const form = await submitted(page, request, s);
  await expect(form).toBeHidden();
  await expect(page.getByRole("alert").filter({ hasText: "The screen doesn't show the question it asked: nothing was sent." })).toBeVisible();
  const panel = await keysFace(page);
  await afterWalk(page, s.agent);
  expect(await shown(panel.getByText(MISMATCH)), "the reason line").toBe(true);
});
