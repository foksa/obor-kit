import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { DialogRead } from "../client/types";
import { HOLD_MS, dialogChoices } from "../lib/dialog";
import { HELD, PARTIAL, newForm, type Form, type RowQuestion } from "../lib/question";
import { rows, type Row, type ScreenFormat } from "../lib/sgr";
import type { Answer } from "../lib/writes";
import AnswerPanel, {
  ACTION_MISMATCH, ACTION_PARTIAL, EXITS_LINE, NOT_SENT, SCREEN_WAIT_MS, UNCHANGED, UNSEEN_STYLED, UNSEEN_TEXT, WAITING,
  goTo, inTerminal, unansweredLine,
} from "./AnswerPanel.svelte";
import { click, flush, stubBrowser } from "./testkit";

// AnswerPanel in jsdom. Serve's read (dialog.read, on the conformance captures' reads): the head with the step, the
// step strip, the choices with the posted question's words, a tap as the choose action, the free row as a field whose
// Send is the text action (its digit only focuses it), Back, Next and Submit answers as the read offers them, the exits
// and the keypad under More keys, an action's reason line, and a frame that drops the dialog ignored for HOLD_MS. The
// page's read where serve has none (the screen probe's samples: Codex, permission): choices pressing their digit, the
// free row's text sent bare, digits off leaving the keypad alone. Both: the highlight or the two "can't be seen"
// lines, the pressed line (once serve took the press) until the next screen event, or the line that the screen has
// not changed, presses one at a time, and the desktop keys. The face: the form while the row carries a question at its
// start whose form is open, else the keys (with Form while the form can come back, held with its line past the start,
// or the reason it cannot).

beforeAll(() => stubBrowser());

const samples = import.meta.glob("../lib/testdata/screens/*-dialog.{ansi,txt}", { query: "?raw", import: "default", eager: true }) as Record<
  string,
  string
>;
const captures = import.meta.glob("../lib/testdata/questions/claude-act-*.txt", {
  query: "?raw", import: "default", eager: true,
}) as Record<string, string>;
const screen = (name: string): Row[] => {
  const s = samples[`../lib/testdata/screens/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  const format: ScreenFormat = name.endsWith(".ansi") ? "ansi" : "text";
  return rows(s, format);
};
const capture = (name: string): Row[] => {
  const s = captures[`../lib/testdata/questions/${name}`];
  if (s === undefined) throw new Error(`no capture ${name}`);
  return rows(s, "text");
};

// The reads serve gives on the claude-act captures (agents.QuestionRead, with the capture's question held): Colour at
// its start, Fruits with Apple ticked, and the Submit tab.
const colourRead: DialogRead = {
  steps: [{ label: "Colour" }, { label: "Fruits" }, { label: "Submit" }], step: 1,
  choices: [{ digit: 1, label: "Red", row: 19 }, { digit: 2, label: "Green", row: 21 }, { digit: 3, label: "Blue", row: 23 },
    { digit: 4, label: "Type something.", free: true, row: 25 }],
  actions: ["choose", "text", "next"], exits: [{ digit: 5, label: "Chat about this", row: 27 }],
};
const fruitsRead: DialogRead = {
  steps: [{ label: "Colour" }, { label: "Fruits", answered: true }, { label: "Submit" }], step: 2,
  choices: [{ digit: 1, label: "Apple", ticked: true, row: 18 }, { digit: 2, label: "Banana", row: 20 },
    { digit: 3, label: "Cherry", row: 22 }, { digit: 4, label: "Type something", free: true, row: 24 }],
  actions: ["choose", "text", "next", "back", "submit"], exits: [{ digit: 5, label: "Chat about this", row: 27 }],
};
const submitRead: DialogRead = {
  steps: [{ label: "Colour", answered: true }, { label: "Fruits", answered: true }, { label: "Submit" }], step: 3,
  actions: ["back", "submit"], exits: [{ digit: 2, label: "Cancel", row: 29 }],
};
const act: RowQuestion = {
  id: "toolu_act", start: false,
  questions: [
    { header: "Colour", question: "Which colour do you prefer?", multi: false, own: true,
      options: [{ label: "Red", description: "Warm" }, { label: "Green", description: "Calm" }, { label: "Blue", description: "Cool" }] },
    { header: "Fruits", question: "Which fruits do you like?", multi: true, own: true,
      options: [{ label: "Apple", description: "" }, { label: "Banana", description: "" }, { label: "Cherry", description: "" }] },
  ],
};

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.useRealTimers();
});

const took = (code = "", reply = ""): Answer => ({ state: "done", reply, code, why: "" });
const refused = (code = ""): Answer => ({ state: "refused", reply: "", code, why: "" });

// held is a press answer the test settles: serve's answer, or null (not sent).
function held() {
  let settle!: (a: Answer | null) => void;
  const answer = new Promise<Answer | null>((r) => (settle = r));
  return { answer, settle };
}

// render mounts the panel; each press records its keys (then its text, then its action) and takes the next of answers
// (none left: serve took it at once).
async function render(
  over: {
    rows: Row[]; read?: DialogRead | null; digits?: boolean; text?: boolean; free?: number; typed?: boolean; note?: string;
    answer?: string; question?: RowQuestion | null; form?: Form | null; onform?: (f: Form) => void;
  },
  answers: Promise<Answer | null>[] = [],
) {
  const presses: unknown[][] = [];
  const props = $state({
    agent: "ob-lead", note: "question: Colour", digits: true, text: false, free: 0, typed: false, busy: false, answer: "",
    screens: 1, read: null as DialogRead | null, dialog: dialogChoices(over.rows), ...over,
    press: (...args: unknown[]) => {
      presses.push(args);
      return answers.shift() ?? Promise.resolve(took());
    },
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(AnswerPanel, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return { target, props, presses };
}

const choiceButtons = (t: Element) => [...t.querySelectorAll<HTMLButtonElement>("button.choice")];
const labelsOf = (t: Element) => choiceButtons(t).map((b) => b.querySelector(".label")?.textContent);
const choice = (t: Element, label: string) => {
  const b = choiceButtons(t).find((x) => x.querySelector(".label")?.textContent === label);
  expect(b, label).toBeDefined();
  return b!;
};
const named = (t: Element, name: string) =>
  [...t.querySelectorAll<HTMLButtonElement>("button")].find((b) => (b.getAttribute("aria-label") ?? b.textContent?.trim()) === name);
const more = (t: Element) => named(t, "More keys")!;
async function openMore(t: Element) {
  if (more(t).getAttribute("aria-expanded") !== "true") await click(more(t), "More keys");
  expect(more(t).getAttribute("aria-expanded")).toBe("true");
}
const key = (t: Element, name: string) => t.querySelector<HTMLButtonElement>(`.keypad button[aria-label="${name}"]`)!;
const line = (t: Element, cls: string) => t.querySelector(`.${cls}`)?.textContent ?? null;
const pressedLine = (t: Element) => t.querySelector(".pressed")?.textContent;
const freeInput = (t: Element) => t.querySelector<HTMLInputElement>("form.free input");
const sendButton = (t: Element) => t.querySelector<HTMLButtonElement>("form.free button[type=submit]")!;
async function typeFree(t: Element, text: string) {
  const input = freeInput(t)!;
  input.value = text;
  input.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  await flush();
}
async function keydown(el: Element, k: string, init: KeyboardEventInit = {}) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...init }));
  await flush();
}

describe("AnswerPanel: serve's read", () => {
  test("the head with its step, the strip, the choices with the question's words, the highlight; a tap is the choose action", async () => {
    const { target, presses } = await render({ rows: capture("claude-act-0-open.txt"), read: colourRead, question: act, form: { ...newForm(act), keys: true } });
    expect(target.querySelector(".head strong")?.textContent).toBe("Waiting at a question · 1 of 3");
    const steps = [...target.querySelectorAll(".steps li")];
    expect(steps.map((s) => s.textContent?.trim())).toEqual(["Colour", "Fruits", "Submit"]);
    expect(steps.map((s) => s.getAttribute("aria-current"))).toEqual(["step", null, null]);
    expect(labelsOf(target), "the free row and the exit are no choice buttons").toEqual(["Red", "Green", "Blue"]);
    expect(choice(target, "Red").querySelector(".second")?.textContent, "the posted question's description").toBe("Warm");
    expect(choiceButtons(target).filter((b) => b.hasAttribute("data-highlighted"))).toEqual([choice(target, "Red")]);
    expect(choice(target, "Red").querySelector(".sel")?.textContent).toBe("highlighted");
    expect(choice(target, "Green").querySelector(".sel")?.textContent, "the slot is kept on every row").toBe("");
    expect(choice(target, "Red").hasAttribute("aria-pressed"), "a single choice takes no ticks").toBe(false);
    expect(line(target, "unseen")).toBeNull();
    await click(choice(target, "Green"), "Green");
    expect(presses).toEqual([[[], undefined, { name: "choose", digit: 2 }]]);
    expect(pressedLine(target)).toBe("Chose 2" + WAITING);
  });

  test("a multi-select's ticks from the read; the strip's answered step", async () => {
    const { target } = await render({ rows: capture("claude-act-2-choose1-1.txt"), read: fruitsRead, question: act });
    expect(choiceButtons(target).map((b) => b.getAttribute("aria-pressed"))).toEqual(["true", "false", "false"]);
    expect(target.querySelector(".steps li[data-answered]")?.textContent?.trim()).toBe("✓Fruits");
    expect(target.querySelector(".head strong")?.textContent).toBe("Waiting at a question · 2 of 3");
  });

  test("the action bar: Back and Next live only while offered (disabled at the ends), Submit answers only while offered; each is one action", async () => {
    const { target, props, presses } = await render({ rows: capture("claude-act-0-open.txt"), read: colourRead });
    expect(target.querySelector(".head strong")?.textContent, "no question held: serve's read still heads it").toBe("Waiting at a question · 1 of 3");
    expect([named(target, "Back")?.disabled, named(target, "Next")?.disabled]).toEqual([true, false]);
    expect(named(target, "Submit answers"), "not offered on Colour").toBeUndefined();
    await click(named(target, "Next"), "Next");
    expect(presses).toEqual([[[], undefined, { name: "next" }]]);
    expect(pressedLine(target)).toBe("Next" + WAITING);

    props.read = fruitsRead;
    props.rows = capture("claude-act-2-choose1-1.txt");
    props.dialog = dialogChoices(props.rows);
    await flush();
    expect([named(target, "Back")?.disabled, named(target, "Next")?.disabled]).toEqual([false, false]);
    await click(named(target, "Back"), "Back");
    await click(named(target, "Submit answers"), "Submit answers");
    expect(presses.slice(1)).toEqual([[[], undefined, { name: "back" }], [[], undefined, { name: "submit" }]]);
    expect(pressedLine(target)).toBe("Submitting" + WAITING);

    props.read = submitRead;
    props.rows = capture("claude-act-10-submit-enter.txt");
    props.dialog = dialogChoices(props.rows);
    await flush();
    expect(choiceButtons(target), "the Submit tab has no choices").toHaveLength(0);
    expect([named(target, "Back")?.disabled, named(target, "Next")?.disabled, named(target, "Submit answers")?.disabled])
      .toEqual([false, true, false]);
  });

  test("a one-step single choice has no bar; the bar's actions are held while a press has no answer", async () => {
    const one: DialogRead = { steps: [{ label: "Colour" }], step: 1, choices: colourRead.choices, actions: ["choose", "text"] };
    const { target } = await render({ rows: capture("claude-act-0-open.txt"), read: one });
    expect(target.querySelector(".actions")).toBeNull();
    expect(target.querySelector(".steps"), "one step: no strip").toBeNull();
    expect(target.querySelector(".head strong")?.textContent).toBe("Waiting at a question");
    cleanup?.();

    const first = held();
    const r = await render({ rows: capture("claude-act-2-choose1-1.txt"), read: fruitsRead }, [first.answer]);
    await click(named(r.target, "Next"), "Next");
    expect([named(r.target, "Back")?.disabled, named(r.target, "Submit answers")?.disabled, choice(r.target, "Banana").disabled])
      .toEqual([true, true, true]);
    await click(named(r.target, "Submit answers"), "Submit answers");
    expect(r.presses, "nothing more goes").toHaveLength(1);
    first.settle(took());
    await flush();
    expect(named(r.target, "Submit answers")?.disabled).toBe(false);
  });

  test("choices not offered (the read takes no choose now) are held", async () => {
    const { target, presses } = await render({ rows: capture("claude-act-0-open.txt"), read: { ...colourRead, actions: ["text"] } });
    expect(choice(target, "Red").disabled).toBe(true);
    await keydown(document.body, "1");
    expect(presses).toEqual([]);
  });

  test("the free row is a field: a tap or its digit only focuses it; Send and Enter are the text action; the terminal's text is said", async () => {
    const { target, props, presses } = await render({ rows: capture("claude-act-0-open.txt"), read: colourRead, typed: true });
    const input = freeInput(target)!;
    expect(input.placeholder).toBe("Type something.");
    expect(input.getAttribute("aria-label")).toBe("Your answer");
    await keydown(document.body, "4");
    expect(document.activeElement, "its digit focuses the field").toBe(input);
    expect(presses, "and sends nothing").toEqual([]);
    expect(sendButton(target).disabled, "nothing typed: Send is held").toBe(true);
    await typeFree(target, "Teal");
    expect(props.answer, "the typed text is the bound answer").toBe("Teal");
    await click(sendButton(target), "Send");
    expect(presses).toEqual([[[], "Teal", { name: "text" }]]);
    expect(pressedLine(target)).toBe("Sent your answer" + WAITING);
    expect(input.value, "the panel never empties it: its owner does").toBe("Teal");
    target.querySelector("form.free")!.dispatchEvent(new SubmitEvent("submit", { bubbles: true, cancelable: true }));
    await flush();
    expect(presses.at(-1), "Enter in the field sends it too").toEqual([[], "Teal", { name: "text" }]);
    expect(line(target, "typed")).toBe(inTerminal("Type something."));
    expect(inTerminal("Ki")).toBe("In the terminal: “Ki”. What you send is added after it.");

    props.read = { ...colourRead, actions: ["choose", "next"] };
    await flush();
    expect(sendButton(target).disabled, "the read takes no text now").toBe(true);
  });

  test("More keys: closed while choices are read, the keypad and the exits inside, each one key", async () => {
    const { target, presses } = await render({ rows: capture("claude-act-0-open.txt"), read: colourRead });
    expect(more(target).getAttribute("aria-expanded")).toBe("false");
    expect(target.querySelector(".keypad")).toBeNull();
    expect(target.querySelector(".exits")).toBeNull();
    await openMore(target);
    expect([...target.querySelectorAll(".keypad button")].map((b) => b.textContent?.trim())).toEqual(["↑", "↓", "←", "→", "Tab", "Enter", "Esc"]);
    const chat = target.querySelector<HTMLButtonElement>(".exits button")!;
    expect(chat.textContent?.trim()).toBe("5Chat about this");
    expect(line(target, "hint")).toBe(EXITS_LINE);
    await click(chat, "Chat about this");
    await click(key(target, "Tab"), "Tab");
    expect(presses).toEqual([[["5"]], [["tab"]]]);
    await click(more(target), "More keys");
    expect(target.querySelector(".keypad"), "closed again").toBeNull();
  });

  test("a submit refused unanswered: Go to the first step with no answer, none when that step is the one shown", async () => {
    const steps = (colour: boolean) => [{ label: "Colour", answered: colour }, { label: "Fruits", answered: false }, { label: "Submit" }];
    const emptyFruits = (colour: boolean): DialogRead => ({
      ...fruitsRead, steps: steps(colour), choices: fruitsRead.choices!.map((c) => ({ ...c, ticked: false })),
      actions: ["choose", "text", "next", "back", "submit", "go"],
    });
    const goButtons = (t: Element) => t.querySelectorAll(".reason button.goto");
    for (const [colour, want, go] of [[true, unansweredLine("Fruits", 0), null], [false, unansweredLine("Colour", 1), goTo("Colour")]] as const) {
      const { target } = await render({ rows: capture("claude-act-2-choose1-1.txt"), read: emptyFruits(colour), question: act },
        [Promise.resolve(refused("unanswered"))]);
      expect(goButtons(target), "precondition: no reason line before the refusal").toHaveLength(0);
      await click(named(target, "Submit answers"), "Submit answers");
      expect(line(target, "reason")?.startsWith(want), `colour answered ${colour}: ${line(target, "reason")}`).toBe(true);
      expect([...goButtons(target)].map((b) => b.textContent?.trim()), `colour answered ${colour}`).toEqual(go ? [go] : []);
      cleanup?.();
      cleanup = undefined;
    }
  });

  test("an action refused mismatch, or that stopped part way, gives the reason line until the next send", async () => {
    const { target } = await render({ rows: capture("claude-act-2-choose1-1.txt"), read: fruitsRead, question: act },
      [Promise.resolve(refused("mismatch")), Promise.resolve(took("partial", "Question 1 is still open")), Promise.resolve(took("partial"))]);
    expect(line(target, "reason"), "past its start, the held form's line").toBe(HELD);
    await click(named(target, "Next"), "Next");
    expect(line(target, "reason")).toBe(ACTION_MISMATCH);
    expect(pressedLine(target), "refused: nothing said pressed").toBe("");
    await click(named(target, "Submit answers"), "Submit answers");
    expect(line(target, "reason"), "serve's why").toBe("Question 1 is still open");
    await click(named(target, "Submit answers"), "Submit answers");
    expect(line(target, "reason")).toBe(ACTION_PARTIAL);
    await openMore(target);
    await click(key(target, "Down"), "Down");
    expect(line(target, "reason"), "the next send ends it").toBe(HELD);
  });

  test("a frame that drops the dialog is ignored for HOLD_MS, its marks kept; then it is taken", async () => {
    const { target, props } = await render({ rows: capture("claude-act-2-choose1-1.txt"), read: fruitsRead });
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    expect(choice(target, "Apple").hasAttribute("data-highlighted"), "precondition: the highlight").toBe(true);
    props.read = null;
    props.dialog = null;
    flushSync();
    expect(labelsOf(target), "the frame with no dialog is ignored").toEqual(["Apple", "Banana", "Cherry"]);
    expect(choice(target, "Apple").hasAttribute("data-highlighted")).toBe(true);
    vi.advanceTimersByTime(HOLD_MS - 1);
    flushSync();
    expect(labelsOf(target), "still inside the hold").toEqual(["Apple", "Banana", "Cherry"]);
    props.read = fruitsRead; // the dialog back inside the hold
    flushSync();
    vi.advanceTimersByTime(HOLD_MS);
    flushSync();
    expect(labelsOf(target), "back: no hold left to run out").toEqual(["Apple", "Banana", "Cherry"]);
    expect(choice(target, "Apple").hasAttribute("data-highlighted"), "a read with no screen parse yet keeps the highlight").toBe(true);
    props.read = null;
    flushSync();
    vi.advanceTimersByTime(HOLD_MS);
    flushSync();
    expect(choiceButtons(target), "past the hold: the frame is taken").toHaveLength(0);
    expect(more(target).getAttribute("aria-expanded"), "nothing read: More keys open").toBe("true");
  });
});

describe("AnswerPanel: the page's read", () => {
  test("the head, and choices as buttons that press their digit, the highlighted one marked", async () => {
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.ansi") });
    expect(target.querySelector(".head")?.textContent).toBe("Waiting at a dialog" + "question: Colour");
    expect(labelsOf(target)).toEqual(["Red", "Green", "Blue", "Type something.", "Chat about this"]);
    expect(choice(target, "Red").querySelector(".second")?.textContent).toBe("Choose red.");
    expect(choiceButtons(target).filter((b) => b.hasAttribute("data-highlighted"))).toEqual([choice(target, "Red")]);
    expect(choice(target, "Red").querySelector(".sel")?.textContent).toBe("highlighted");
    expect(line(target, "unseen")).toBeNull();
    expect(target.querySelector(".actions"), "no action bar").toBeNull();
    expect(target.querySelector(".steps"), "no strip").toBeNull();
    await click(choice(target, "Green"), "Green");
    await click(choice(target, "Type something."), "Type something.");
    expect(presses, "free 0: the row presses its digit").toEqual([[["2"]], [["4"]]]);
    expect(target.querySelector("form.free")).toBeNull();
  });

  test("the keypad presses its keys, and says so until the next screen event", async () => {
    const { target, props, presses } = await render({ rows: screen("hc-codex-dialog.txt") });
    await openMore(target);
    expect(pressedLine(target)).toBe("");
    for (const name of ["Up", "Down", "Left", "Right", "Tab", "Enter", "Esc"]) await click(key(target, name), name);
    expect(presses).toEqual([[["up"]], [["down"]], [["left"]], [["right"]], [["tab"]], [["enter"]], [["esc"]]]);
    expect(pressedLine(target)).toBe("Pressed Esc · waiting for the screen");
    await click(key(target, "Down"), "Down");
    expect(pressedLine(target)).toBe("Pressed ↓ · waiting for the screen");
    props.screens++; // the next screen event, even with the same text
    await flush();
    expect(pressedLine(target)).toBe("");
  });

  // The screen-event timing of one press, on fake timers: micro lets the press's promise chain run, at moves the clock.
  const micro = async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
    flushSync();
  };
  const at = (ms: number) => {
    vi.advanceTimersByTime(ms);
    flushSync();
  };

  test("a screen event that reaches the page before serve's reply clears the line at the reply: no waiting", async () => {
    const first = held();
    const { target, props } = await render({ rows: screen("hc-codex-dialog.txt") }, [first.answer]);
    await openMore(target);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    key(target, "Down").click();
    await micro();
    props.screens++; // the forced screen, on the stream's own connection, ahead of the POST's reply
    flushSync();
    expect(pressedLine(target), "no reply yet: nothing said").toBe("");
    first.settle(took());
    await micro();
    expect(pressedLine(target), "the screen came after the press started: nothing to wait for").toBe("");
    at(SCREEN_WAIT_MS);
    expect(pressedLine(target), "and no late line either").toBe("");
  });

  test("a screen event after serve's reply clears the line on it", async () => {
    const first = held();
    const { target, props } = await render({ rows: screen("hc-codex-dialog.txt") }, [first.answer]);
    await openMore(target);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    key(target, "Down").click();
    await micro();
    first.settle(took());
    await micro();
    expect(pressedLine(target)).toBe("Pressed ↓" + WAITING);
    expect(WAITING).toBe(" · waiting for the screen");
    at(SCREEN_WAIT_MS - 1);
    expect(pressedLine(target), "just inside the wait").toBe("Pressed ↓" + WAITING);
    props.screens++; // the first screen event after the press, whatever its text
    flushSync();
    expect(pressedLine(target)).toBe("");
    at(SCREEN_WAIT_MS);
    expect(pressedLine(target), "the screen came: no late line").toBe("");
  });

  test("no screen event in SCREEN_WAIT_MS from the reply: sent, the screen has not changed, until the next screen event", async () => {
    const first = held();
    const { target, props } = await render({ rows: screen("hc-codex-dialog.txt") }, [first.answer]);
    await openMore(target);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    key(target, "Up").click();
    await micro();
    at(SCREEN_WAIT_MS); // the wait counts from the reply, not the press
    expect(pressedLine(target), "no reply yet: nothing said").toBe("");
    first.settle(took());
    await micro();
    expect(pressedLine(target)).toBe("Pressed ↑" + WAITING);
    at(SCREEN_WAIT_MS - 1);
    expect(pressedLine(target)).toBe("Pressed ↑" + WAITING);
    at(1);
    expect(pressedLine(target), "no screen event in SCREEN_WAIT_MS").toBe("Pressed ↑" + UNCHANGED);
    expect(UNCHANGED).toBe(" · sent; the screen has not changed");
    expect(SCREEN_WAIT_MS).toBe(3000);
    props.screens++;
    flushSync();
    expect(pressedLine(target), "a screen event ends it too").toBe("");
  });

  test("digits off: the keypad alone, open", async () => {
    const { target } = await render({ rows: screen("hc-opencode-dialog.txt"), digits: false, text: true });
    expect(choiceButtons(target)).toHaveLength(0);
    expect(line(target, "unseen")).toBeNull();
    expect(more(target).getAttribute("aria-expanded"), "nothing read: More keys open").toBe("true");
    expect([...target.querySelectorAll(".keypad button")].map((b) => b.textContent?.trim())).toEqual(["↑", "↓", "←", "→", "Tab", "Enter", "Esc"]);
  });

  test("a screen with no numbered choice: the keypad alone, open", async () => {
    const { target } = await render({ rows: rows("Accessing workspace:\n❯ No, exit\n  Yes, I trust this folder\n", "text") });
    expect(choiceButtons(target)).toHaveLength(0);
    expect(target.querySelectorAll(".keypad button")).toHaveLength(7);
  });

  test("with text, the free choice serve names is a field whose Send is the bare text; other choices press digits", async () => {
    const { target, props, presses } = await render({ rows: screen("herdr-opencode-dialog.ansi"), text: true, free: 4 });
    expect(labelsOf(target)).toEqual(["Red", "Green", "Blue"]);
    expect(freeInput(target)?.placeholder).toBe("Type your own answer");
    await typeFree(target, "Purple");
    expect(props.answer).toBe("Purple");
    await click(sendButton(target), "Send");
    expect(presses).toEqual([[[], "Purple"]]);
    expect(pressedLine(target)).toBe("Sent your answer · waiting for the screen");
    await click(choice(target, "Blue"), "Blue");
    expect(presses).toEqual([[[], "Purple"], [["3"]]]);
  });

  test("the free choice is the row's: a free digit the frame lacks draws no field", async () => {
    const { target, props } = await render({ rows: screen("herdr-claude-dialog.txt"), text: true, free: 4 });
    expect(freeInput(target), "free 4: a field").not.toBeNull();
    props.free = 7; // an older frame: no choice 7 on it
    props.dialog = dialogChoices(screen("herdr-claude-dialog.txt"));
    await flush();
    expect(freeInput(target)).toBeNull();
    expect(labelsOf(target)).toContain("Type something.");
  });

  test("the keys: a press is said only once serve took it; a second press while it has no answer is not sent", async () => {
    const first = held();
    const { target, presses } = await render({ rows: screen("hc-codex-dialog.txt") }, [first.answer]);
    await openMore(target);
    expect(key(target, "Right").disabled, "precondition: the keys are live").toBe(false);
    await click(key(target, "Right"), "Right");
    expect(presses).toEqual([[["right"]]]);
    expect(pressedLine(target), "no answer yet: nothing said").toBe("");
    expect(key(target, "Enter").disabled, "the keys are held").toBe(true);
    await click(key(target, "Enter"), "Enter");
    expect(presses, "the second press is not sent").toEqual([[["right"]]]);
    first.settle(took());
    await flush();
    expect(pressedLine(target)).toBe("Pressed → · waiting for the screen");
    await click(key(target, "Enter"), "Enter");
    expect(presses, "after the first, the next press goes").toEqual([[["right"]], [["enter"]]]);
  });

  test("desktop keys: a key while a press has no answer sends nothing and says it was not sent", async () => {
    const first = held();
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.txt") }, [first.answer]);
    await keydown(document.body, "ArrowRight");
    await keydown(document.body, "Enter");
    expect(presses, "only the first went").toEqual([[["right"]]]);
    expect(pressedLine(target)).toBe(NOT_SENT);
    expect(NOT_SENT).toBe("Not sent: the last press has no answer yet.");
    first.settle(took());
    await flush();
    expect(pressedLine(target)).toBe("Pressed → · waiting for the screen");
    await keydown(document.body, "Enter");
    expect(presses).toEqual([[["right"]], [["enter"]]]);
  });

  test("choices and Send: held while a press has no answer, and while busy; a refused press says nothing", async () => {
    const first = held();
    const { target, props, presses } = await render({ rows: screen("herdr-opencode-dialog.ansi"), text: true, free: 4, answer: "Purple" },
      [first.answer]);
    await click(choice(target, "Green"), "Green");
    expect([choice(target, "Red").disabled, sendButton(target).disabled], "held").toEqual([true, true]);
    target.querySelector("form.free")!.dispatchEvent(new SubmitEvent("submit", { bubbles: true, cancelable: true }));
    await flush();
    expect(presses, "nothing more is sent").toEqual([[["2"]]]);
    expect(pressedLine(target)).toBe(NOT_SENT);
    first.settle(refused());
    await flush();
    expect(pressedLine(target), "refused: nothing said pressed").toBe("");
    expect(freeInput(target)!.value, "the text stays").toBe("Purple");
    expect(sendButton(target).disabled).toBe(false);
    props.busy = true;
    await flush();
    expect([sendButton(target).disabled, choice(target, "Red").disabled], "busy holds Send and the choices").toEqual([true, true]);
  });

  test("a styled screen marks the choice its style selects; no line", async () => {
    const { target } = await render({ rows: screen("herdr-opencode-dialog.ansi") });
    expect(choiceButtons(target).filter((b) => b.hasAttribute("data-highlighted"))).toEqual([choice(target, "Red")]);
    expect(line(target, "unseen")).toBeNull();
  });

  test("a text screen with no glyph: nothing marked, the no-colours line", async () => {
    const { target } = await render({ rows: screen("hc-opencode-dialog.txt") });
    expect(choiceButtons(target)).toHaveLength(4);
    expect(target.querySelectorAll("[data-highlighted]")).toHaveLength(0);
    expect(line(target, "unseen")).toBe(UNSEEN_TEXT);
    expect(UNSEEN_TEXT).toBe(
      "This terminal's screen has no colours, so the highlighted choice can't be seen. Tap a number: Enter would pick whichever is highlighted.",
    );
  });

  test("a styled screen where no rule finds it: nothing marked, the can't-be-told line", async () => {
    const styledNoRule = rows("\x1b[1mWhich one?\x1b[0m\n\n  1. A\n  2. B\n  3. C\n", "ansi");
    const { target } = await render({ rows: styledNoRule });
    expect(choiceButtons(target)).toHaveLength(3);
    expect(target.querySelectorAll("[data-highlighted]")).toHaveLength(0);
    expect(line(target, "unseen")).toBe(UNSEEN_STYLED);
    expect(UNSEEN_STYLED).toBe("The highlighted choice can't be told from its screen. Tap a number: Enter would pick whichever is highlighted.");
  });

  test("desktop keys outside a box press: 1-9 for a choice on screen (the free row's focuses its field), the arrows, Enter and Esc", async () => {
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.txt"), text: true, free: 4 });
    await keydown(document.body, "2");
    await keydown(document.body, "ArrowDown");
    await keydown(document.body, "ArrowUp");
    await keydown(document.body, "ArrowLeft");
    await keydown(document.body, "ArrowRight");
    await keydown(document.body, "Enter");
    await keydown(document.body, "Escape");
    expect(presses).toEqual([[["2"]], [["down"]], [["up"]], [["left"]], [["right"]], [["enter"]], [["esc"]]]);
    await keydown(document.body, "9"); // no choice 9
    await keydown(document.body, "a");
    await keydown(document.body, "1", { ctrlKey: true });
    await keydown(choice(target, "Red"), "Enter"); // the button's own click
    await keydown(document.body, "4");
    expect(document.activeElement, "the free row's digit focuses its field").toBe(freeInput(target));
    await keydown(freeInput(target)!, "3");
    await keydown(freeInput(target)!, "Enter");
    expect(presses).toHaveLength(7);
  });

  test("desktop digits press nothing while digits is off", async () => {
    const { presses } = await render({ rows: screen("herdr-claude-dialog.txt"), digits: false });
    await keydown(document.body, "1");
    await keydown(document.body, "ArrowDown");
    expect(presses).toEqual([[["down"]]]);
  });
});

describe("AnswerPanel: the face", () => {
  const colour: RowQuestion = {
    id: "face-1",
    start: true,
    questions: [{ header: "Colour", question: "Which colour?", multi: false, own: true, options: [{ label: "Red", description: "" }, { label: "Green", description: "" }] }],
  };
  const head = (t: Element) => t.querySelector(".head strong, .qform .head")?.textContent;
  const formButton = (t: Element) => [...t.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Form");

  test("a question at its start with an open form shows the form and no key goes to the dialog; Keys, Form, a fallen form's reason and a dialog past its start (Form held, its line) pick the keys face", async () => {
    const asked: Form[] = [];
    const { target, props, presses } = await render({
      rows: screen("herdr-claude-dialog.txt"), question: colour, onform: (f) => asked.push(f),
    });
    expect(target.querySelector(".qform"), "the form").not.toBeNull();
    expect(target.querySelector(".answer"), "no keys face under it").toBeNull();
    expect(head(target)).toBe("ob-lead asks you");
    await keydown(document.body, "2");
    await keydown(document.body, "ArrowDown");
    expect(presses, "no key goes to the dialog while the form shows").toEqual([]);

    await click([...target.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Keys"), "Keys");
    expect(asked.at(-1)?.keys, "Keys asks for the keys face").toBe(true);
    props.form = { ...newForm(colour), keys: true };
    await flush();
    expect(target.querySelector(".qform")).toBeNull();
    expect(head(target), "the keys face says it waits at a question").toBe("Waiting at a question");
    expect(target.querySelector(".answer .note"), "no terminal note with a question").toBeNull();
    expect(choiceButtons(target).length, "the screen's choices").toBeGreaterThan(0);
    await keydown(document.body, "2");
    expect(presses, "the keys face presses again").toEqual([[["2"]]]);
    await click(formButton(target), "Form");
    expect(asked.at(-1)?.keys, "Form goes back").toBe(false);

    props.form = newForm(colour);
    props.question = { ...colour, start: false };
    await flush();
    expect(target.querySelector(".qform"), "past its start: the keys face").toBeNull();
    expect(formButton(target)?.disabled, "Form held").toBe(true);
    expect(target.querySelector(".reason")?.textContent).toBe(HELD);
    await keydown(document.body, "1");
    expect(presses.at(-1), "the keys face presses").toEqual([["1"]]);
    props.question = colour;
    await flush();
    expect(target.querySelector(".qform"), "back at its start: the form").not.toBeNull();

    props.form = { ...newForm(colour), fallen: "partial" };
    await flush();
    expect(target.querySelector(".qform")).toBeNull();
    expect(target.querySelector(".reason")?.textContent).toBe(PARTIAL);
    expect(formButton(target), "no way back to the form").toBeUndefined();

    props.question = null;
    props.form = null;
    await flush();
    expect(head(target), "no question: a dialog").toBe("Waiting at a dialog");
    expect(target.querySelector(".answer .note")?.textContent).toBe("question: Colour");
    expect(target.querySelector(".reason")).toBeNull();
  });
});
