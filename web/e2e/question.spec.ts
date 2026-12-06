// Flow 1, the question form: a lead blocked at Claude's question dialog whose question serve holds, at its start (the
// conformance capture's two questions: Colour, single choice; Fruits, multi-select), gets the form over the dialog's
// frame; a tap only selects, Submit waits for every question, and its one send carries the answers serve walks into
// the dialog; the Answered card lists them, the line says it was answered, and the prompt box comes back with its draft.
import { clock, expect, open, record, scripted, step, test, writesWhen } from "./kit";

const ID = "toolu_01XSzfkUDuMvWo2cE7tQvb7B";

test("a held question shows its form: each question with its options, Submit waits for every answer", async ({ page, request }) => {
  const s = await scripted(request, "question");
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  await expect(form).toBeVisible();
  await expect(form.getByText(`${s.agent} asks you · 2 questions`)).toBeVisible();
  const colour = form.getByRole("radiogroup", { name: /Which colour do you prefer\?/ });
  for (const o of ["Red", "Green", "Blue"]) await expect(colour.getByRole("radio", { name: new RegExp(`^${o}`) })).toBeVisible();
  await expect(colour.getByRole("radio", { name: "Colour: your own answer" })).toBeVisible();
  const fruits = form.getByRole("group", { name: /Which fruits do you like\?/ });
  for (const o of ["Apple", "Banana", "Cherry"]) await expect(fruits.getByRole("checkbox", { name: new RegExp(`^${o}`) })).toBeVisible();
  const submit = form.getByRole("button", { name: "Submit" });
  await expect(submit).toBeDisabled();
  await expect(form.getByText("Colour has no answer yet")).toBeVisible();

  await colour.getByRole("radio", { name: /^Green/ }).click();
  await expect(colour.getByRole("radio", { name: /^Green/ })).toBeChecked();
  await expect(form.getByText("Fruits has no answer yet")).toBeVisible();
  await expect(submit).toBeDisabled();
  await fruits.getByRole("checkbox", { name: /^Apple/ }).click();
  await expect(submit).toBeEnabled();
  expect((await record(request, s)).writes, "a tap only selects: nothing is sent").toEqual([]);
});

test("choose one, tick two, Submit: serve gets the answers and the line says Answered", async ({ page, request }) => {
  const s = await scripted(request, "question");
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  await form.getByRole("radio", { name: /^Green/ }).click();
  await form.getByRole("checkbox", { name: /^Apple/ }).click();
  await form.getByRole("checkbox", { name: /^Cherry/ }).click();
  await form.getByRole("button", { name: "Submit" }).click();

  const [w] = await writesWhen(request, s, 1);
  expect(w.method).toBe("answer");
  expect(w.req.agent).toBe(s.agent);
  expect(w.req.question).toBe(ID);
  expect(w.req.answers).toEqual([{ options: [1], text: "" }, { options: [0, 2], text: "" }]);
  expect(w.req.keys ?? []).toEqual([]);
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Answered 2 questions · ${clock}`) })).toBeVisible();
  await expect(form).toBeHidden();
});

test("an own answer: typing selects it, Enter in its field sends nothing, and Submit sends its text", async ({ page, request }) => {
  const s = await scripted(request, "question");
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  const own = form.getByRole("textbox", { name: "Colour: your own answer" });
  await own.fill("Teal");
  await expect(form.getByRole("radio", { name: "Colour: your own answer" })).toBeChecked();
  await own.press("Enter");
  await page.waitForTimeout(300);
  expect((await record(request, s)).writes, "Enter in the field sends nothing").toEqual([]);
  await expect(form).toBeVisible();
  await form.getByRole("checkbox", { name: /^Banana/ }).click();
  await form.getByRole("textbox", { name: "Fruits: your own answer" }).fill("Kiwi");
  await expect(form.getByRole("checkbox", { name: "Fruits: your own answer" })).toBeChecked();
  await form.getByRole("button", { name: "Submit" }).click();

  const [w] = await writesWhen(request, s, 1);
  expect(w.req.question).toBe(ID);
  expect(w.req.answers).toEqual([{ options: [], text: "Teal" }, { options: [1], text: "Kiwi" }]);
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Answered 2 questions · ${clock}`) })).toBeVisible();
});

test("one question: Submit sends its choice and the line says Answered", async ({ page, request }) => {
  const s = await scripted(request, "single");
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  await expect(form.getByRole("radiogroup", { name: /Which colour do you prefer\?/ })).toBeVisible();
  await form.getByRole("radio", { name: /^Blue/ }).click();
  await form.getByRole("button", { name: "Submit" }).click();

  const [w] = await writesWhen(request, s, 1);
  expect(w.req.answers).toEqual([{ options: [2], text: "" }]);
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Answered · ${clock}`) })).toBeVisible();
});

test("at the start: the form over the dialog's frame says Submit types the answers; one write; the Answered card lists them; then the prompt box with the draft typed before the question", async ({ page, request }) => {
  const s = await scripted(request, "draft");
  await open(page, s);
  const prompt = page.getByRole("textbox", { name: `Prompt ${s.agent}` });
  await prompt.fill("my draft");
  await step(request, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  await expect(form).toBeVisible();
  await expect(page.getByRole("region", { name: `Screen of ${s.agent}` })).toContainText("Which colour do you prefer?");
  await expect(form.getByText("Submit types your answers into its dialog.")).toBeVisible();
  await form.getByRole("radio", { name: /^Green/ }).click();
  await form.getByRole("checkbox", { name: /^Apple/ }).click();
  await form.getByRole("checkbox", { name: /^Cherry/ }).click();
  await form.getByRole("textbox", { name: "Fruits: your own answer" }).fill("Kiwi");
  await form.getByRole("button", { name: "Submit" }).click();

  const [w] = await writesWhen(request, s, 1);
  expect(w.req.question).toBe(ID);
  expect(w.req.answers).toEqual([{ options: [1], text: "" }, { options: [0, 2], text: "Kiwi" }]);
  await expect(form.getByText(new RegExp(`Answered · ${clock}$`))).toBeVisible();
  await expect(form.locator(".arow")).toHaveText(["ColourGreen", "FruitsApple, Cherry, Kiwi (your own)"]);
  await expect(form.getByText(`${s.agent} has your answers and carries on.`)).toBeVisible();
  await expect(prompt).toBeVisible();
  await expect(prompt).toHaveValue("my draft");
  await expect(form).toBeHidden();
  await expect(page.getByRole("status").filter({ hasText: new RegExp(`Answered 2 questions · ${clock}`) })).toBeVisible();
  expect((await record(request, s)).writes, "one write").toHaveLength(1);
});
