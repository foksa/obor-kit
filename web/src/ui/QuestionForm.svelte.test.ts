import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import { SENDING, noChoices, type Choice, type Question, type RowQuestion } from "../lib/question";
import QuestionForm from "./QuestionForm.svelte";
import { click, flush, stubBrowser } from "./testkit";

// QuestionForm in jsdom: one question, several (headers over the legends), a multi-select's checkboxes, no own-answer
// row where the question takes none, Enter in the own answer's field never submits (⌘/Ctrl+Enter does), and Submit
// held until every question has an answer, while another answer to the agent may still land, and while its send has
// no answer.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

const release: Question = {
  header: "Release", question: "Which release gets the question form?", multi: false, own: true,
  options: [{ label: "v0.51.0 (Recommended)", description: "Ships inside the console's scope cap" }, { label: "v0.52.0", description: "After the trial" }],
};
const kinds: Question = {
  header: "Kinds", question: "Which kinds get the form?", multi: true, own: true,
  options: [{ label: "Claude", description: "" }, { label: "OpenCode", description: "" }, { label: "agy", description: "" }],
};

// render mounts the form; a change of choices is kept as the slot keeps it, and each Submit and Keys counted.
async function render(question: RowQuestion, state: "open" | "sending" | "unsure" | "sent" = "open") {
  const calls = { submit: 0, keys: 0 };
  const props = $state({
    question, state, held: false, choices: noChoices(question) as Choice[],
    onchoices: (c: Choice[]) => (props.choices = c),
    onkeys: () => calls.keys++,
    onsubmit: () => calls.submit++,
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(QuestionForm, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return { target, props, calls };
}

const sections = (t: Element) => [...t.querySelectorAll("fieldset")];
const legend = (f: Element) => ({
  head: f.querySelector("legend .qhead")?.textContent ?? null,
  text: f.querySelector("legend .qtext")?.textContent ?? null,
});
const rowsOf = (f: Element) => [...f.querySelectorAll("label.opt")].map((l) => [l.querySelector(".label")?.textContent, l.querySelector(".desc")?.textContent ?? ""]);
const radio = (f: Element, i: number) => f.querySelectorAll<HTMLElement>('[data-slot="radio"]')[i];
const box = (f: Element, i: number) => f.querySelectorAll<HTMLElement>('[data-slot="checkbox"]')[i];
const ownField = (f: Element) => f.querySelector<HTMLInputElement>("input.ownbox");
const submitButton = (t: Element) => t.querySelector<HTMLButtonElement>("button.submit");
const waiting = (t: Element) => t.querySelector(".waiting")?.textContent ?? "";

async function typeOwn(f: Element, text: string) {
  const input = ownField(f)!;
  input.value = text;
  input.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  await flush();
}

function key(el: Element, init: KeyboardEventInit) {
  const e = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
  el.dispatchEvent(e);
  return e;
}

describe("QuestionForm", () => {
  test("one question: its legend without a header, each option with its description, the own-answer row, a tap that only selects", async () => {
    const { target, props, calls } = await render({ id: "q-one", questions: [release] });
    const [f] = sections(target);
    expect(sections(target)).toHaveLength(1);
    expect(legend(f)).toEqual({ head: null, text: "Which release gets the question form?" });
    expect(rowsOf(f)).toEqual([["v0.51.0 (Recommended)", "Ships inside the console's scope cap"], ["v0.52.0", "After the trial"]]);
    expect(ownField(f)?.placeholder).toBe("Your own answer");
    expect(f.querySelectorAll('[role="radio"]'), "the SDK's radios: two options and the own row").toHaveLength(3);

    await click(radio(f, 1), "v0.52.0");
    expect(props.choices).toEqual([{ options: [1], text: "", own: false }]);
    expect(radio(f, 1).hasAttribute("data-checked"), "the tapped option is checked").toBe(true);
    expect(calls.submit, "a tap sends nothing").toBe(0);

    await typeOwn(f, "v0.51.0, Claude only first");
    expect(props.choices, "typing selects the own row and drops the option").toEqual([{ options: [], text: "v0.51.0, Claude only first", own: true }]);
    expect(radio(f, 2).hasAttribute("data-checked")).toBe(true);
    expect(radio(f, 1).hasAttribute("data-checked")).toBe(false);
  });

  test("several questions: a fieldset each in order, the header over each legend, Submit once every one has an answer", async () => {
    const { target, calls } = await render({ id: "q-two", questions: [release, kinds] });
    const fs = sections(target);
    expect(fs.map(legend)).toEqual([
      { head: "Release", text: "Which release gets the question form?" },
      { head: "Kinds", text: "Which kinds get the form?" },
    ]);
    expect(waiting(target)).toBe("Release has no answer yet");
    await click(radio(fs[0], 0), "v0.51.0");
    expect(waiting(target), "the line names the first without an answer").toBe("Kinds has no answer yet");
    expect(submitButton(target)?.disabled).toBe(true);
    await click(box(fs[1], 1), "OpenCode");
    expect(waiting(target)).toBe("");
    expect(submitButton(target)?.disabled).toBe(false);
    await click(submitButton(target)!, "Submit");
    expect(calls.submit).toBe(1);
  });

  test("a multi-select: the SDK's checkboxes toggle each option, and typing checks the own row", async () => {
    const { target, props } = await render({ id: "q-multi", questions: [kinds] });
    const [f] = sections(target);
    expect(f.querySelectorAll('[role="checkbox"]'), "three options and the own row").toHaveLength(4);
    expect(f.querySelectorAll('[role="radio"]')).toHaveLength(0);
    await click(box(f, 2), "agy");
    await click(box(f, 0), "Claude");
    expect(props.choices[0].options).toEqual([0, 2]);
    await click(box(f, 2), "agy again");
    expect(props.choices[0].options, "a second tap unchecks").toEqual([0]);
    await typeOwn(f, "Codex later");
    expect(props.choices[0]).toEqual({ options: [0], text: "Codex later", own: true });
    expect(box(f, 3).getAttribute("aria-checked")).toBe("true");
  });

  test("own false: no own-answer row for that question", async () => {
    const { target } = await render({ id: "q-noown", questions: [{ ...release, own: false }, kinds] });
    const [first, second] = sections(target);
    expect(ownField(second), "precondition: the other question keeps its row").not.toBeNull();
    expect(ownField(first)).toBeNull();
    expect(first.querySelectorAll('[role="radio"]'), "the two options alone").toHaveLength(2);
  });

  test("Enter in the own answer's field never submits a complete form; ⌘/Ctrl+Enter does", async () => {
    const { target, calls } = await render({ id: "q-enter", questions: [release] });
    const [f] = sections(target);
    await typeOwn(f, "mine");
    expect(submitButton(target)?.disabled, "precondition: the form is complete").toBe(false);
    const enter = key(ownField(f)!, { key: "Enter" });
    await flush();
    expect(enter.defaultPrevented, "Enter's default is stopped in the field").toBe(true);
    expect(calls.submit).toBe(0);
    key(ownField(f)!, { key: "Enter", ctrlKey: true });
    await flush();
    expect(calls.submit).toBe(1);
    key(ownField(f)!, { key: "Enter", metaKey: true });
    await flush();
    expect(calls.submit).toBe(2);
  });

  test("Submit held: until every question has an answer, or while another answer may still land, neither the button nor ⌘/Ctrl+Enter sends; while sending, the choices stay disabled under one status line", async () => {
    const { target, props, calls } = await render({ id: "q-held", questions: [release, kinds] });
    const fs = sections(target);
    await click(radio(fs[0], 1), "v0.52.0");
    expect(submitButton(target)?.disabled).toBe(true);
    submitButton(target)!.click();
    key(fs[0], { key: "Enter", ctrlKey: true });
    await flush();
    expect(calls.submit).toBe(0);
    await click(box(fs[1], 0), "Claude");
    expect(submitButton(target)?.disabled, "precondition: complete").toBe(false);
    props.held = true;
    await flush();
    expect(submitButton(target)?.disabled).toBe(true);
    key(fs[0], { key: "Enter", ctrlKey: true });
    await flush();
    expect(calls.submit).toBe(0);

    cleanup?.();
    const sending = await render({ id: "q-held", questions: [release, kinds] }, "sending");
    expect(sections(sending.target).every((f) => (f as HTMLFieldSetElement).disabled)).toBe(true);
    expect(submitButton(sending.target), "no Submit while sending").toBeNull();
    expect(sending.target.querySelector(".foot [role=status]")?.textContent).toBe(SENDING);
    key(sections(sending.target)[0], { key: "Enter", ctrlKey: true });
    await flush();
    expect(sending.calls.submit).toBe(0);
  });

  test("Keys asks for the keys face", async () => {
    const { target, calls } = await render({ id: "q-keys", questions: [release] });
    await click([...target.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Keys"), "Keys");
    expect(calls.keys).toBe(1);
  });
});
