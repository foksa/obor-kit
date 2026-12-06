// Flow 1, the question form: a lead blocked at Claude's question dialog whose question serve holds (the conformance
// capture's two questions: Colour, single choice; Fruits, multi-select) gets the form; a tap only selects, Submit
// waits for every question, and its one send carries the answers serve walks into the dialog; the line then says
// it was answered.
import { clock, expect, open, record, scripted, test, writesWhen } from "./kit";

const ID = "toolu_01XSzfkUDuMvWo2cE7tQvb7B";

test("a held question shows its form: each question with its options, Submit waits for every answer", async ({ page, request }) => {
  const s = await scripted(request, "question");
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  await expect(form).toBeVisible();
  await expect(form.getByText("Waiting at a question")).toBeVisible();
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

test("an own answer: typing selects it, and serve gets its text", async ({ page, request }) => {
  const s = await scripted(request, "question");
  await open(page, s);
  const form = page.getByRole("region", { name: "Answer the questions" });
  const own = form.getByRole("textbox", { name: "Colour: your own answer" });
  await own.fill("Teal");
  await expect(form.getByRole("radio", { name: "Colour: your own answer" })).toBeChecked();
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
