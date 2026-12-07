// Flow 5, the form on the keys path: the terminal shows the dialog all along and serve's row says whether it is at its
// start. A press in the terminal puts the form aside (the keys face, Form held with its line) and it comes back at the
// start with its choices, unless the owner chose Keys or pressed a key here; on Claude an answered question keeps its
// ☒, so that form stays held. A question that ends says how (closed in the terminal, answered from another page); one
// that leaves for a poll with no word comes back to its form as it was. The form keeps still while the dialog under it
// repaints, and works on agy's and OpenCode's frames.
import { clock, expect, moreKeys, open, record, scripted, step, test, writesWhen, type Scripted } from "./kit";
import type { APIRequestContext, Page } from "@playwright/test";

const HELD = "You started this in its terminal. Finish here by keys or there; the form comes back if the dialog goes back to its start.";

const formOf = (page: Page) => page.getByRole("region", { name: "Answer the questions" });
const panelOf = (page: Page) => page.getByRole("region", { name: "Answer the dialog" });
const screenOf = (page: Page, s: Scripted) => page.getByRole("region", { name: `Screen of ${s.agent}` });
const formButton = (page: Page) => panelOf(page).getByRole("button", { name: "Form", exact: true });

// moved steps s's script on and waits until page drew the step's frame (text on its screen).
async function moved(page: Page, request: APIRequestContext, s: Scripted, text: string) {
  await step(request, s);
  await expect(screenOf(page, s)).toContainText(text);
}

// held is the keys face with Form held and its line.
async function held(page: Page) {
  await expect(formOf(page)).toBeHidden();
  await expect(panelOf(page)).toBeVisible();
  await expect(formButton(page)).toBeDisabled();
  await expect(panelOf(page).getByText(HELD)).toBeVisible();
}

test("put aside and back: a tick in the terminal holds the form on the keys face; the tick off brings it back with its choices", async ({ page, request }) => {
  const s = await scripted(request, "aside");
  await open(page, s);
  const fruits = formOf(page).getByRole("group", { name: /Which fruits do you like\?/ });
  await fruits.getByRole("checkbox", { name: /^Banana/ }).click();
  await moved(page, request, s, "[✔] Apple");
  await held(page);
  await moved(page, request, s, "[ ] Apple");
  await expect(formOf(page)).toBeVisible();
  await expect(fruits.getByRole("checkbox", { name: /^Banana/ })).toBeChecked();
  await expect(formOf(page).getByRole("button", { name: "Submit" })).toBeEnabled();
  expect((await record(request, s)).writes, "nothing sent").toEqual([]);
});

test("put aside and back: after Keys, or a key pressed here, the dialog back at its start leaves the keys face with Form live", async ({ page, request }) => {
  const chose = await scripted(request, "aside");
  await open(page, chose);
  await formOf(page).getByRole("button", { name: "Keys" }).click();
  await expect(formButton(page)).toBeEnabled();
  await moved(page, request, chose, "[✔] Apple");
  await held(page);
  await moved(page, request, chose, "[ ] Apple");
  await expect(formButton(page)).toBeEnabled();
  await expect(formOf(page)).toBeHidden();
  await expect(panelOf(page).getByText(HELD)).toBeHidden();

  const pressed = await scripted(request, "aside");
  await open(page, pressed);
  await expect(formOf(page)).toBeVisible();
  await moved(page, request, pressed, "[✔] Apple");
  await held(page);
  await (await moreKeys(page)).getByRole("button", { name: "Down", exact: true }).click();
  const [w] = await writesWhen(request, pressed, 1);
  expect(w.req.keys).toEqual(["down"]);
  await moved(page, request, pressed, "[ ] Apple");
  await expect(formButton(page)).toBeEnabled();
  await expect(formOf(page)).toBeHidden();
});

test("held for good: Colour answered in the terminal keeps its ☒, so back at Colour the form stays held", async ({ page, request }) => {
  const s = await scripted(request, "answered");
  await open(page, s);
  await expect(formOf(page)).toBeVisible();
  await moved(page, request, s, "Which fruits do you like?");
  await held(page);
  await moved(page, request, s, "☒ Colour");
  await expect(screenOf(page, s)).toContainText("Which colour do you prefer?");
  await held(page);
});

test("closed in the terminal: the panel goes at once, the line says so, the prompt box is back with its draft", async ({ page, request }) => {
  const s = await scripted(request, "closed");
  await open(page, s);
  const prompt = page.getByRole("textbox", { name: `Prompt ${s.agent}` });
  await prompt.fill("my draft");
  await step(request, s);
  await formOf(page).getByRole("radio", { name: /^Red/ }).click();
  const left = Date.now();
  await step(request, s);
  await expect(prompt).toBeVisible();
  expect(Date.now() - left, "at once, not after the 3 s a question with no word stays").toBeLessThan(2500);
  await expect(formOf(page)).toBeHidden();
  await expect(prompt).toHaveValue("my draft");
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Closed in the terminal · ${clock}`) })).toBeVisible();
  expect((await record(request, s)).writes, "nothing sent").toEqual([]);
});

test("second page: one page submits; the other's Submit is refused busy, and once the dialog closes it says Answered from another page", async ({ context, request }) => {
  const s = await scripted(request, "twopages");
  const [a, b] = [await context.newPage(), await context.newPage()];
  for (const p of [a, b]) {
    await open(p, s);
    await formOf(p).getByRole("radio", { name: /^Green/ }).click();
    await formOf(p).getByRole("checkbox", { name: /^Apple/ }).click();
  }
  await formOf(a).getByRole("button", { name: "Submit" }).click();
  await writesWhen(request, s, 1);
  await expect(formOf(a).getByText(new RegExp(`Answered · ${clock}$`))).toBeVisible();
  await formOf(b).getByRole("button", { name: "Submit" }).click();
  const writes = await writesWhen(request, s, 2);
  expect(writes[1].req.answers, "the second page's own send").toEqual([{ options: [1], text: "" }, { options: [0], text: "" }]);
  await expect(formOf(b)).toBeHidden();

  await step(request, s);
  await expect(b.getByRole("status").filter({ hasText: new RegExp(`^Answered from another page · ${clock}$`) })).toBeVisible();
  await expect(a.getByRole("status").filter({ hasText: new RegExp(`^Answered 2 questions · ${clock}$`) })).toBeVisible();
  await expect(b.getByRole("textbox", { name: `Prompt ${s.agent}` })).toBeVisible();
});

test("blink: the question leaves for one poll with no word and comes back with its id; the form never leaves and keeps its choices", async ({ page, request }) => {
  const s = await scripted(request, "blink");
  await open(page, s);
  await formOf(page).getByRole("radio", { name: /^Green/ }).click();
  await page.evaluate(() => {
    const w = window as unknown as { left: boolean };
    w.left = false;
    new MutationObserver(() => {
      if (!document.querySelector(".qform")) w.left = true;
    }).observe(document.body, { childList: true, subtree: true });
  });
  await moved(page, request, s, "❯ 2. Green");
  await moved(page, request, s, "❯ 1. Red");
  await expect(formOf(page).getByRole("radio", { name: /^Green/ })).toBeChecked();
  expect(await page.evaluate(() => (window as unknown as { left: boolean }).left), "the form never left").toBe(false);
  await expect(panelOf(page)).toHaveCount(0);
});

const desktop = { width: 1280, height: 800 };
const phone = { width: 390, height: 844 };
for (const [name, viewport] of [["desktop", desktop], ["phone", phone]] as const) {
  test(`still: the form's boxes stay put while the dialog under it repaints (${name})`, async ({ page, request }) => {
    await page.setViewportSize(viewport);
    await page.addInitScript(() => {
      const w = window as unknown as { shifts: number[] };
      w.shifts = [];
      new PerformanceObserver((list) => {
        for (const e of list.getEntries() as unknown as { value: number }[]) w.shifts.push(e.value);
      }).observe({ type: "layout-shift", buffered: true });
    });
    const s = await scripted(request, "still");
    await open(page, s);
    const form = formOf(page);
    await form.getByRole("radio", { name: /^Green/ }).click();
    await expect(screenOf(page, s)).toContainText("❯ 1. Red");
    await page.waitForTimeout(500);
    await page.evaluate(() => ((window as unknown as { shifts: number[] }).shifts = []));
    const boxes = async () => ({
      form: await form.boundingBox(),
      first: await form.getByRole("radiogroup", { name: /Which colour/ }).boundingBox(),
      submit: await form.getByRole("button", { name: "Submit" }).boundingBox(),
      scroll: await form.evaluate((el) => el.querySelector(".scroll")?.scrollTop ?? -1),
    });
    const before = await boxes();
    expect(before.form && before.submit, "the form is drawn").toBeTruthy();
    for (const [n, label] of [[2, "Green"], [3, "Blue"], [4, "Type something."], [5, "Chat about this"]] as const) {
      await moved(page, request, s, `❯ ${n}. ${label}`);
      expect(await boxes(), `after the highlight moved to ${n}`).toEqual(before);
    }
    await expect(form.getByRole("radio", { name: /^Green/ })).toBeChecked();
    expect(await page.evaluate(() => (window as unknown as { shifts: number[] }).shifts), "layout shifts").toEqual([]);
  });
}

test("agy's form: its questions with no headers, no own answer where its walk cannot type one; Submit sends the answers", async ({ page, request }) => {
  const s = await scripted(request, "agy");
  await open(page, s);
  await expect(screenOf(page, s)).toContainText("Question 1/2: Which fruits do you like?");
  const form = formOf(page);
  const fruits = form.getByRole("group", { name: /Which fruits do you like\?/ });
  const colour = form.getByRole("radiogroup", { name: /Which colour do you prefer\?/ });
  await expect(fruits.getByRole("checkbox", { name: /^Apple/ })).toBeVisible();
  await expect(fruits.getByRole("checkbox", { name: /your own answer/ }), "a multi-select before the last: no own answer").toHaveCount(0);
  await expect(colour.getByRole("radio", { name: /your own answer/ })).toBeVisible();
  await fruits.getByRole("checkbox", { name: /^Apple/ }).click();
  await fruits.getByRole("checkbox", { name: /^Cherry/ }).click();
  await colour.getByRole("radio", { name: /^Green/ }).click();
  await form.getByRole("button", { name: "Submit" }).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.req.question).toBe("call_6886979248335091160");
  expect(w.req.answers).toEqual([{ options: [0, 2], text: "" }, { options: [1], text: "" }]);
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Answered 2 questions · ${clock}`) })).toBeVisible();
});

test("OpenCode's form: its questions with headers and descriptions; Submit sends the answers", async ({ page, request }) => {
  const s = await scripted(request, "opencode");
  await open(page, s);
  await expect(screenOf(page, s)).toContainText("Colour  Fruits  Submit");
  const form = formOf(page);
  const colour = form.getByRole("radiogroup", { name: /Which colour do you prefer\?/ });
  const fruits = form.getByRole("group", { name: /Which fruits do you like\?/ });
  await expect(form.getByText("Colour", { exact: true })).toBeVisible();
  await colour.getByRole("radio", { name: /^Blue/ }).click();
  await fruits.getByRole("checkbox", { name: /^Banana/ }).click();
  await form.getByRole("button", { name: "Submit" }).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.req.question).toBe("call_e0e59ed6f2a64dc7ad05fcd9");
  expect(w.req.answers).toEqual([{ options: [2], text: "" }, { options: [1], text: "" }]);
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Answered 2 questions · ${clock}`) })).toBeVisible();
});
