import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import NumberField from "./NumberField.svelte";

// NumberField on ui-sdk's number input, in jsdom: a named spinbutton between named − and + buttons, what keys,
// buttons and typing report, the bounds, an integer field's whole steps, the tab order, and disabled.

type Props = {
  label: string; value: number; decrementLabel: string; incrementLabel: string; suffix?: string; min?: number;
  max?: number; integer?: boolean; disabled?: boolean; class?: string;
};

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

const LANES = { label: "Lanes", decrementLabel: "Fewer lanes", incrementLabel: "More lanes", suffix: "lanes", integer: true };

async function render(props: Props) {
  const changes: number[] = [];
  const bound = { value: props.value };
  const target = document.body.appendChild(document.createElement("div"));
  // value as an accessor pair: what a parent's bind:value compiles to, so bound.value is the parent's variable
  const c = mount(NumberField, {
    target,
    props: {
      ...props,
      get value() { return bound.value; },
      set value(v: number) { bound.value = v; },
      onchange: (v: number) => changes.push(v),
    },
  });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const input = target.querySelector<HTMLInputElement>("input");
  expect(input, "the input").not.toBeNull();
  const dec = target.querySelector<HTMLButtonElement>('[data-slot="number-input-decrement"]');
  const inc = target.querySelector<HTMLButtonElement>('[data-slot="number-input-increment"]');
  expect(dec, "the decrement button").not.toBeNull();
  expect(inc, "the increment button").not.toBeNull();
  return { target, input: input!, dec: dec!, inc: inc!, changes, bound };
}

async function key(el: Element, k: string, mods: { altKey?: boolean } = {}) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...mods }));
  el.dispatchEvent(new KeyboardEvent("keyup", { key: k, bubbles: true, cancelable: true, ...mods }));
  flushSync();
  await settle();
}

// what Tab visits in order: jsdom has no Tab, so the focusable elements with tabIndex >= 0 in document order (no
// positive tabIndex here)
function tabOrder(root: Element): Element[] {
  return [...root.querySelectorAll<HTMLElement>("input:not([type=hidden]), button, [tabindex]")].filter(
    (el) => el.tabIndex >= 0 && !(el as HTMLInputElement | HTMLButtonElement).disabled,
  );
}

async function press(el: HTMLElement) {
  el.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, cancelable: true, button: 0, pointerType: "mouse" }));
  el.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, cancelable: true, button: 0, pointerType: "mouse" }));
  // detail 1 as a browser's click after a pointer press; jsdom's click() sends 0, which reads as a keyboard press
  el.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 1 }));
  flushSync();
  await settle();
}

async function type(input: HTMLInputElement, text: string) {
  input.focus();
  input.value = text;
  input.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  flushSync();
  await settle();
}

async function blur(input: HTMLInputElement) {
  input.blur();
  input.dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
  flushSync();
  await settle();
}

describe("NumberField", () => {
  // ui-sdk keeps a native text input with the spinbutton's keys and no role; NumberField gives it the role and values.
  test("a numeric text input named by its label showing the value, between buttons named by their labels, and its suffix", async () => {
    const { target, input, dec, inc } = await render({ ...LANES, value: 3, min: 0 });
    expect(input.type).toBe("text");
    expect(input.inputMode).toBe("numeric");
    expect(input.getAttribute("aria-label")).toBe("Lanes");
    expect(input.value).toBe("3");
    expect(dec.getAttribute("aria-controls")).toBe(input.id);
    expect(inc.getAttribute("aria-controls")).toBe(input.id);
    expect(dec.getAttribute("aria-label")).toBe("Fewer lanes");
    expect(inc.getAttribute("aria-label")).toBe("More lanes");
    expect(target.querySelector(".ui-num-suffix")?.textContent).toBe("lanes");
    expect(input.disabled).toBe(false);
  });

  test("the input is a spinbutton with the value, min and max, and its value follows a change", async () => {
    const { input, inc } = await render({ ...LANES, value: 3, min: 0, max: 8 });
    expect(input.getAttribute("role")).toBe("spinbutton");
    expect(input.getAttribute("aria-valuenow")).toBe("3");
    expect(input.getAttribute("aria-valuemin")).toBe("0");
    expect(input.getAttribute("aria-valuemax")).toBe("8");
    await press(inc);
    expect(input.getAttribute("aria-valuenow")).toBe("4");
    cleanup?.();
    cleanup = undefined;
    const open = await render({ ...LANES, value: 3 });
    expect(open.input.getAttribute("role")).toBe("spinbutton");
    expect(open.input.hasAttribute("aria-valuemin")).toBe(false);
    expect(open.input.hasAttribute("aria-valuemax")).toBe(false);
  });

  test("Tab reaches −, the input and + in that order, and Enter or Space on a focused button steps", async () => {
    const { target, input, dec, inc, changes } = await render({ ...LANES, value: 3, min: 0 });
    expect(tabOrder(target)).toEqual([dec, input, inc]);
    inc.focus();
    expect(document.activeElement).toBe(inc);
    // a keyboard activation: the click a browser sends for Enter or Space on a button has detail 0
    inc.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 0 }));
    flushSync();
    await settle();
    dec.focus();
    dec.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 0 }));
    flushSync();
    await settle();
    expect(changes).toEqual([4, 3]);
  });

  test("no suffix: no suffix element", async () => {
    const { target } = await render({ ...LANES, suffix: undefined, value: 3 });
    expect(target.querySelector(".ui-num-suffix")).toBeNull();
  });

  test("+ and − step the value by one: the bound value and onchange follow", async () => {
    const { input, dec, inc, changes, bound } = await render({ ...LANES, value: 3, min: 0 });
    await press(inc);
    expect(bound.value).toBe(4);
    await press(dec);
    await press(dec);
    expect(changes).toEqual([4, 3, 2]);
    expect(bound.value).toBe(2);
    expect(input.value).toBe("2");
  });

  test("ArrowUp and ArrowDown step the focused field", async () => {
    const { input, changes, bound } = await render({ ...LANES, value: 3, min: 0 });
    input.focus();
    await key(input, "ArrowUp");
    await key(input, "ArrowUp");
    await key(input, "ArrowDown");
    expect(changes).toEqual([4, 5, 4]);
    expect(bound.value).toBe(4);
  });

  // natively disabled, a focused − would drop the focus of the press that reached min
  test("at min: − is aria-disabled yet focusable and neither it nor ArrowDown nor Home goes below", async () => {
    const { input, dec, inc, changes, bound } = await render({ ...LANES, value: 0, min: 0 });
    expect(dec.hasAttribute("data-disabled")).toBe(true);
    expect(dec.getAttribute("aria-disabled")).toBe("true");
    expect(dec.disabled).toBe(false);
    expect(inc.hasAttribute("data-disabled")).toBe(false);
    expect(inc.hasAttribute("aria-disabled")).toBe(false);
    await press(dec);
    input.focus();
    await key(input, "ArrowDown");
    await key(input, "Home");
    expect(changes).toEqual([]);
    expect(bound.value).toBe(0);
  });

  test("typing a number sets it; an emptied field reports nothing and goes back to the value when focus leaves", async () => {
    const { input, changes, bound } = await render({ ...LANES, value: 3, min: 0 });
    await type(input, "7");
    expect(changes).toEqual([7]);
    expect(bound.value).toBe(7);
    await type(input, "");
    expect(changes).toEqual([7]);
    expect(bound.value).toBe(7);
    await blur(input);
    expect(input.value).toBe("7");
  });

  test("integer: Alt with ArrowUp and ArrowDown steps by one and stops at max", async () => {
    const { input, changes, bound } = await render({ ...LANES, value: 3, min: 0, max: 5, integer: true });
    input.focus();
    await key(input, "ArrowUp", { altKey: true });
    await key(input, "ArrowUp", { altKey: true });
    await key(input, "ArrowUp", { altKey: true });
    await key(input, "ArrowDown", { altKey: true });
    expect(changes).toEqual([4, 5, 4]);
    expect(bound.value).toBe(4);
    expect(input.value).toBe("4");
  });

  test("not integer: Alt with ArrowUp keeps ui-sdk's small step, a tenth of the step", async () => {
    const { input, changes } = await render({ ...LANES, value: 3, min: 0, integer: false });
    input.focus();
    await key(input, "ArrowUp", { altKey: true });
    expect(changes).toEqual([3.1]);
  });

  test("integer: typed 2.5 never reports a fraction", async () => {
    const { input, changes, bound } = await render({ ...LANES, value: 3, min: 0, integer: true });
    await type(input, "2");
    await type(input, "2.");
    await type(input, "2.5");
    expect(changes).toEqual([2]);
    expect(bound.value).toBe(2);
  });

  test("integer: leaving the field after 2.5 commits a whole number and shows it", async () => {
    // from 7, so that 2.5 snapped either way is a change
    const { input, changes, bound } = await render({ ...LANES, value: 7, min: 0, integer: true });
    await type(input, "2.5");
    expect(changes).toEqual([]);
    await blur(input);
    expect(changes.length).toBe(1);
    expect(Number.isInteger(changes[0])).toBe(true);
    expect(bound.value).toBe(changes[0]);
    expect(input.value).toBe(String(changes[0]));
  });

  test("disabled: the input and both buttons are disabled; presses and keys change nothing", async () => {
    const { input, dec, inc, changes, bound } = await render({ ...LANES, value: 3, min: 0, disabled: true });
    expect(input.disabled).toBe(true);
    expect(dec.hasAttribute("data-disabled")).toBe(true);
    expect(inc.hasAttribute("data-disabled")).toBe(true);
    expect(dec.disabled).toBe(true);
    expect(inc.disabled).toBe(true);
    await press(inc);
    await press(dec);
    await key(input, "ArrowUp");
    expect(changes).toEqual([]);
    expect(bound.value).toBe(3);
  });

  test("class adds to the group's ui-num class", async () => {
    const a = await render({ ...LANES, value: 1, class: "st" });
    expect(a.target.querySelector('[data-slot="number-input-group"]')!.className).toBe("ui-num st");
    cleanup?.();
    cleanup = undefined;
    const b = await render({ ...LANES, value: 1 });
    expect(b.target.querySelector('[data-slot="number-input-group"]')!.className).toBe("ui-num");
  });
});
