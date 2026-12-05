import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import { rows, type Row, type ScreenFormat } from "../lib/sgr";
import AnswerPanel, { UNSEEN_STYLED, UNSEEN_TEXT } from "./AnswerPanel.svelte";
import { click, flush, stubBrowser } from "./testkit";

// AnswerPanel in jsdom on the screen probe's dialog samples: choice buttons press their digit, the keypad its keys,
// digits off leaves the keypad alone, the free-text box comes only with text, the two "can't be seen" lines, the
// pressed line until the next screen, and the desktop keys.

beforeAll(() => stubBrowser());

const samples = import.meta.glob("../lib/testdata/screens/*-dialog.{ansi,txt}", { query: "?raw", import: "default", eager: true }) as Record<
  string,
  string
>;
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
});

async function render(over: { rows: Row[]; digits?: boolean; text?: boolean; note?: string }) {
  const presses: [string[], string?][] = [];
  const props = $state({
    note: "question: Colour", digits: true, text: false, ...over,
    press: (keys: string[], text?: string) => void presses.push(text === undefined ? [keys] : [keys, text]),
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

  test("the keypad presses its keys, and says so until the next screen", async () => {
    const { target, props, presses } = await render({ rows: screen("hc-codex-dialog.txt") });
    expect(pressedLine(target)).toBe("");
    for (const name of ["Up", "Down", "Left", "Right", "Enter", "Esc"]) await click(key(target, name), name);
    expect(presses).toEqual([[["up"]], [["down"]], [["left"]], [["right"]], [["enter"]], [["esc"]]]);
    expect(pressedLine(target)).toBe("Pressed Esc · waiting for the screen");
    await click(key(target, "Down"), "Down");
    expect(pressedLine(target)).toBe("Pressed ↓ · waiting for the screen");
    props.rows = screen("hc-codex-dialog.txt"); // the next screen, even with the same text
    await flush();
    expect(pressedLine(target)).toBe("");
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
    const { target, presses } = await render({ rows: screen("herdr-opencode-dialog.ansi"), text: true });
    expect(target.querySelector("form.free")).toBeNull();
    await click(choice(target, "Type your own answer"), "Type your own answer");
    expect(presses).toEqual([]);
    const input = target.querySelector<HTMLInputElement>("form.free input");
    expect(input).not.toBeNull();
    input!.value = "Purple";
    input!.dispatchEvent(new InputEvent("input", { bubbles: true, data: "Purple", inputType: "insertText" }));
    await flush();
    await click(target.querySelector<HTMLButtonElement>("form.free button[type=submit]")!, "Send");
    expect(presses).toEqual([[[], "Purple"]]);
    expect(pressedLine(target)).toBe("Sent your answer · waiting for the screen");
    expect(target.querySelector("form.free")).toBeNull();
    await click(choice(target, "Blue"), "Blue");
    expect(presses).toEqual([[[], "Purple"], [["3"]]]);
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
    const { target, presses } = await render({ rows: screen("herdr-claude-dialog.txt"), text: true });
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
