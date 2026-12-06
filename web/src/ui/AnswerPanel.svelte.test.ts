import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { dialogChoices } from "../lib/dialog";
import { HELD, PARTIAL, newForm, type Form, type RowQuestion } from "../lib/question";
import { rows, type Row, type ScreenFormat } from "../lib/sgr";
import AnswerPanel, { NOT_SENT, SCREEN_WAIT_MS, UNCHANGED, UNSEEN_STYLED, UNSEEN_TEXT, WAITING, inTerminal } from "./AnswerPanel.svelte";
import { click, flush, stubBrowser } from "./testkit";

// AnswerPanel in jsdom on the screen probe's dialog samples: choice buttons press their digit, the keypad its keys,
// digits off leaves the keypad alone, the free-text box comes only with text on the choice the row names free (serve's
// read: Claude's typed free row too, never its review tab), the two "can't be seen" lines, the
// pressed line (once serve took the press) until the next screen event, or the line that the screen has not changed,
// presses one at a time, and the desktop keys. The face: the form while the row carries a question at its start whose
// form is open, else the keys (with Form while the form can come back, held with its line past the start, or the
// reason it cannot).

beforeAll(() => stubBrowser());

const samples = import.meta.glob("../lib/testdata/screens/*-dialog.{ansi,txt}", { query: "?raw", import: "default", eager: true }) as Record<
  string,
  string
>;
// Claude's tabbed question (the Go rule's samples too): the free-text choice 3 empty, typed, and the review tab.
const claudeTabs = import.meta.glob("../lib/testdata/questions/claude-question-*.txt", {
  query: "?raw", import: "default", eager: true,
}) as Record<string, string>;
const claudeTab = (name: string): Row[] => {
  const s = claudeTabs[`../lib/testdata/questions/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  return rows(s, "text");
};
const screen = (name: string): Row[] => {
  const s = samples[`../lib/testdata/screens/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  const format: ScreenFormat = name.endsWith(".ansi") ? "ansi" : "text";
  return rows(s, format);
};

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.useRealTimers();
});

// held is a press answer the test settles: true once serve took it.
function held() {
  let settle!: (took: boolean) => void;
  const answer = new Promise<boolean>((r) => (settle = r));
  return { answer, settle };
}

// render mounts the panel; each press records its keys (and text) and takes the next of answers (none left: serve
// took it at once).
async function render(
  over: {
    rows: Row[]; digits?: boolean; text?: boolean; free?: number; typed?: boolean; note?: string; answer?: string;
    question?: RowQuestion | null; form?: Form | null; onform?: (f: Form) => void;
  },
  answers: Promise<boolean>[] = [],
) {
  const presses: [string[], string?][] = [];
  const props = $state({
    agent: "ob-lead", note: "question: Colour", digits: true, text: false, free: 0, typed: false, busy: false, answer: "", screens: 1, dialog: dialogChoices(over.rows), ...over,
    press: (keys: string[], text?: string) => {
      presses.push(text === undefined ? [keys] : [keys, text]);
      return answers.shift() ?? Promise.resolve(true);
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
const choice = (t: Element, label: string) => {
  const b = choiceButtons(t).find((x) => x.querySelector(".label")?.textContent === label);
  expect(b, label).toBeDefined();
  return b!;
};
const key = (t: Element, name: string) => t.querySelector<HTMLButtonElement>(`.keypad button[aria-label="${name}"]`)!;
const line = (t: Element, cls: string) => t.querySelector(`.${cls}`)?.textContent ?? null;
const pressedLine = (t: Element) => t.querySelector(".pressed")?.textContent;
async function keydown(el: Element, k: string, init: KeyboardEventInit = {}) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...init }));
  await flush();
}

describe("AnswerPanel", () => {
  test("the head, and choices as buttons that press their digit, the selected one marked", async () => {
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.ansi") });
    expect(target.querySelector(".head")?.textContent).toBe("Waiting at a dialog" + "question: Colour");
    const bs = choiceButtons(target);
    expect(bs.map((b) => b.querySelector(".label")?.textContent)).toEqual(["Red", "Green", "Blue", "Type something.", "Chat about this"]);
    expect(choice(target, "Red").querySelector(".second")?.textContent).toBe("Choose red.");
    expect(bs.filter((b) => b.hasAttribute("data-selected"))).toEqual([choice(target, "Red")]);
    expect(choice(target, "Red").querySelector(".sel")?.textContent).toBe("selected");
    expect(target.querySelectorAll(".sel")).toHaveLength(1);
    expect(line(target, "unseen")).toBeNull();
    await click(choice(target, "Green"), "Green");
    await click(choice(target, "Type something."), "Type something.");
    expect(presses).toEqual([[["2"]], [["4"]]]);
    expect(target.querySelector("form.free")).toBeNull();
  });

  test("the keypad presses its keys, and says so until the next screen event", async () => {
    const { target, props, presses } = await render({ rows: screen("hc-codex-dialog.txt") });
    expect(pressedLine(target)).toBe("");
    for (const name of ["Up", "Down", "Left", "Right", "Enter", "Esc"]) await click(key(target, name), name);
    expect(presses).toEqual([[["up"]], [["down"]], [["left"]], [["right"]], [["enter"]], [["esc"]]]);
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
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    key(target, "Down").click();
    await micro();
    props.screens++; // the forced screen, on the stream's own connection, ahead of the POST's reply
    flushSync();
    expect(pressedLine(target), "no reply yet: nothing said").toBe("");
    first.settle(true);
    await micro();
    expect(pressedLine(target), "the screen came after the press started: nothing to wait for").toBe("");
    at(SCREEN_WAIT_MS);
    expect(pressedLine(target), "and no late line either").toBe("");
  });

  test("a screen event after serve's reply clears the line on it", async () => {
    const first = held();
    const { target, props } = await render({ rows: screen("hc-codex-dialog.txt") }, [first.answer]);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    key(target, "Down").click();
    await micro();
    first.settle(true);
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
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    key(target, "Up").click();
    await micro();
    at(SCREEN_WAIT_MS); // the wait counts from the reply, not the press
    expect(pressedLine(target), "no reply yet: nothing said").toBe("");
    first.settle(true);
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

  test("digits off: the keypad alone", async () => {
    const { target } = await render({ rows: screen("hc-opencode-dialog.txt"), digits: false, text: true });
    expect(choiceButtons(target)).toHaveLength(0);
    expect(line(target, "unseen")).toBeNull();
    expect(line(target, "hint")).toBeNull();
    expect([...target.querySelectorAll(".keypad button")].map((b) => b.textContent?.trim())).toEqual(["↑", "↓", "←", "→", "Enter", "Esc"]);
  });

  test("a screen with no numbered choice: the keypad alone", async () => {
    const { target } = await render({ rows: rows("Accessing workspace:\n❯ No, exit\n  Yes, I trust this folder\n", "text") });
    expect(choiceButtons(target)).toHaveLength(0);
    expect(target.querySelectorAll(".keypad button")).toHaveLength(6);
  });

  test("with text, a free-text choice opens a box sent as the answer's text; other choices still press digits", async () => {
    const { target, props, presses } = await render({ rows: screen("herdr-opencode-dialog.ansi"), text: true, free: 4 });
    expect(target.querySelector("form.free")).toBeNull();
    await click(choice(target, "Type your own answer"), "Type your own answer");
    expect(presses).toEqual([]);
    const input = target.querySelector<HTMLInputElement>("form.free input");
    expect(input).not.toBeNull();
    input!.value = "Purple";
    input!.dispatchEvent(new InputEvent("input", { bubbles: true, data: "Purple", inputType: "insertText" }));
    await flush();
    expect(props.answer, "the typed text is the bound answer").toBe("Purple");
    await click(target.querySelector<HTMLButtonElement>("form.free button[type=submit]")!, "Send");
    expect(presses).toEqual([[[], "Purple"]]);
    expect(pressedLine(target)).toBe("Sent your answer · waiting for the screen");
    expect(input!.value, "the panel never empties it: its owner does").toBe("Purple");
    props.answer = "";
    await flush();
    expect(target.querySelector("form.free"), "emptied after the send serve took: the box closes").toBeNull();
    await click(choice(target, "Blue"), "Blue");
    expect(presses).toEqual([[[], "Purple"], [["3"]]]);
  });

  test("the free-text choice is the row's: with free 0 a label like `Type something.` presses its digit; a free digit the frame lacks opens nothing", async () => {
    const { target, props, presses } = await render({ rows: screen("herdr-claude-dialog.txt"), text: true });
    expect(choice(target, "Type something.").hasAttribute("aria-expanded"), "free 0: no choice opens a box").toBe(false);
    await click(choice(target, "Type something."), "Type something.");
    expect(presses).toEqual([[["4"]]]);
    expect(target.querySelector("form.free")).toBeNull();
    props.free = 7; // an older frame: no choice 7 on it
    props.answer = "kept";
    await flush();
    expect(choiceButtons(target).some((b) => b.hasAttribute("aria-expanded")), "no choice opens a box").toBe(false);
    expect(target.querySelector("form.free"), "even a held text opens no box").toBeNull();
  });

  test("Claude's empty free choice: free 3 opens its box", async () => {
    const { target, presses } = await render({ rows: claudeTab("claude-question-tabs.txt"), text: true, free: 3 });
    expect(choice(target, "Type something.").getAttribute("aria-expanded")).toBe("false");
    await click(choice(target, "Type something."), "Type something.");
    expect(presses).toEqual([]);
    expect(target.querySelector("form.free"), "the box opens").not.toBeNull();
    expect(target.querySelector(".typed"), "nothing typed in the terminal: no line").toBeNull();
  });

  test("Claude's typed free row: its button and its desktop digit open the box, which says what the terminal holds; 3 is never sent", async () => {
    const { target, presses } = await render({ rows: claudeTab("claude-question-typing.txt"), text: true, free: 3, typed: true });
    const typedRow = choice(target, "Keep them for now, not");
    expect(typedRow.getAttribute("aria-expanded"), "precondition: closed, and it opens a box").toBe("false");
    await keydown(document.body, "3");
    expect(presses, "the digit sends nothing").toEqual([]);
    expect(target.querySelector("form.free"), "the digit opened the box").not.toBeNull();
    expect(typedRow.getAttribute("aria-expanded")).toBe("true");
    expect(line(target, "typed")).toBe(inTerminal("Keep them for now, not"));
    expect(inTerminal("Keep them for now, not")).toBe("In the terminal: Keep them for now, not — a text you send is added after it.");
    await click(typedRow, "Keep them for now, not");
    expect(target.querySelector("form.free"), "its button closes it").toBeNull();
    await click(typedRow, "Keep them for now, not");
    expect(target.querySelector("form.free"), "and opens it").not.toBeNull();
    expect(presses).toEqual([]);
  });

  test("Claude's review tab: free 0, digit buttons only, no box", async () => {
    const { target, presses } = await render({ rows: claudeTab("claude-question-last.txt"), text: true });
    expect(choiceButtons(target).map((b) => b.querySelector(".label")?.textContent)).toEqual(["Submit answers", "Cancel"]);
    expect(choiceButtons(target).some((b) => b.hasAttribute("aria-expanded")), "no choice opens a box").toBe(false);
    await click(choice(target, "Cancel"), "Cancel");
    await keydown(document.body, "1");
    expect(presses).toEqual([[["2"]], [["1"]]]);
    expect(target.querySelector("form.free")).toBeNull();
  });

  test("the keypad: a press is said only once serve took it; a second press while it has no answer is not sent", async () => {
    const first = held();
    const { target, presses } = await render({ rows: screen("hc-codex-dialog.txt") }, [first.answer]);
    expect(key(target, "Right").disabled, "precondition: the keys are live").toBe(false);
    await click(key(target, "Right"), "Right");
    expect(presses).toEqual([[["right"]]]);
    expect(pressedLine(target), "no answer yet: nothing said").toBe("");
    expect(key(target, "Enter").disabled, "the keys are held").toBe(true);
    await click(key(target, "Enter"), "Enter");
    expect(presses, "the second press is not sent").toEqual([[["right"]]]);
    expect(pressedLine(target)).toBe("");
    first.settle(true);
    await flush();
    expect(pressedLine(target)).toBe("Pressed → · waiting for the screen");
    expect(key(target, "Enter").disabled).toBe(false);
    await click(key(target, "Enter"), "Enter");
    expect(presses, "after the first, the next press goes").toEqual([[["right"]], [["enter"]]]);
    expect(pressedLine(target)).toBe("Pressed Enter · waiting for the screen");
  });

  test("desktop keys: a key while a press has no answer sends nothing and says it was not sent", async () => {
    const first = held();
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.txt") }, [first.answer]);
    await keydown(document.body, "ArrowRight");
    await keydown(document.body, "Enter");
    expect(presses, "only the first went").toEqual([[["right"]]]);
    expect(pressedLine(target)).toBe(NOT_SENT);
    expect(NOT_SENT).toBe("Not sent: the last press has no answer yet.");
    first.settle(true);
    await flush();
    expect(pressedLine(target)).toBe("Pressed → · waiting for the screen");
    await keydown(document.body, "Enter");
    expect(presses).toEqual([[["right"]], [["enter"]]]);
  });

  test("numbered choices: held while a press has no answer (the free-text choice still opens its box); a refused press says nothing", async () => {
    const first = held();
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.txt"), text: true, free: 4 }, [first.answer]);
    await click(choice(target, "Green"), "Green");
    expect(choice(target, "Red").disabled, "the choices are held").toBe(true);
    await click(choice(target, "Red"), "Red");
    expect(presses, "the second choice is not sent").toEqual([[["2"]]]);
    expect(pressedLine(target)).toBe("");
    expect(choice(target, "Type something.").disabled, "the free-text choice presses nothing: it stays live").toBe(false);
    await click(choice(target, "Type something."), "Type something.");
    expect(target.querySelector("form.free"), "its box opens").not.toBeNull();
    first.settle(false);
    await flush();
    expect(pressedLine(target), "refused: nothing said pressed").toBe("");
    expect(choice(target, "Red").disabled).toBe(false);
  });

  test("free-text Send: held while its send has no answer, and while busy says the last answer may still land", async () => {
    const first = held();
    const { target, props, presses } = await render({ rows: screen("herdr-opencode-dialog.ansi"), text: true, free: 4, answer: "Purple" },
      [first.answer]);
    const send = () => target.querySelector<HTMLButtonElement>("form.free button[type=submit]")!;
    expect(target.querySelector("form.free"), "a held text opens the box").not.toBeNull();
    expect(send().disabled, "precondition: Send is live").toBe(false);
    await click(send(), "Send");
    expect(presses).toEqual([[[], "Purple"]]);
    expect(send().disabled, "Send is held").toBe(true);
    target.querySelector("form.free")!.dispatchEvent(new SubmitEvent("submit", { bubbles: true, cancelable: true }));
    await flush();
    expect(presses, "a second submit is not sent").toEqual([[[], "Purple"]]);
    expect(pressedLine(target)).toBe(NOT_SENT);
    first.settle(false);
    await flush();
    expect(target.querySelector<HTMLInputElement>("form.free input")!.value, "refused: the text stays").toBe("Purple");
    expect(send().disabled).toBe(false);
    props.busy = true;
    await flush();
    expect([send().disabled, key(target, "Esc").disabled], "busy holds Send and the keys").toEqual([true, true]);
  });

  test("a styled screen marks the choice its style selects; no line", async () => {
    const { target } = await render({ rows: screen("herdr-opencode-dialog.ansi") });
    expect(choiceButtons(target).filter((b) => b.hasAttribute("data-selected"))).toEqual([choice(target, "Red")]);
    expect(line(target, "unseen")).toBeNull();
  });

  test("a text screen with no glyph: nothing marked, the no-colours line", async () => {
    const { target } = await render({ rows: screen("hc-opencode-dialog.txt") });
    expect(choiceButtons(target)).toHaveLength(4);
    expect(target.querySelectorAll("[data-selected]")).toHaveLength(0);
    expect(line(target, "unseen")).toBe(UNSEEN_TEXT);
    expect(UNSEEN_TEXT).toBe(
      "This terminal's screen has no colours, so the highlighted choice can't be seen. Tap a number: Enter would pick whichever is highlighted.",
    );
  });

  test("a styled screen where no rule finds it: nothing marked, the can't-be-told line", async () => {
    const styledNoRule = rows("\x1b[1mWhich one?\x1b[0m\n\n  1. A\n  2. B\n  3. C\n", "ansi");
    const { target } = await render({ rows: styledNoRule });
    expect(choiceButtons(target)).toHaveLength(3);
    expect(target.querySelectorAll("[data-selected]")).toHaveLength(0);
    expect(line(target, "unseen")).toBe(UNSEEN_STYLED);
    expect(UNSEEN_STYLED).toBe("The highlighted choice can't be told from its screen. Tap a number: Enter would pick whichever is highlighted.");
  });

  test("desktop keys outside a box press: 1-9 for a choice on screen, the arrows, Enter and Esc", async () => {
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
    await click(choice(target, "Type something."), "Type something.");
    const input = target.querySelector("form.free input")!;
    expect(input).not.toBeNull();
    await keydown(input, "3");
    await keydown(input, "Enter");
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
    expect(target.querySelector(".keypad"), "no keypad under it").toBeNull();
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
