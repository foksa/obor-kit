import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import NumberField from "./NumberField.svelte";

// NumberField on ui-sdk's number input, in jsdom: a named spinbutton between named − and + buttons, what keys,
// buttons and typing report, the bounds, and disabled.

type Props = {
  label: string; value: number; decrementLabel: string; incrementLabel: string; suffix?: string; min?: number;
  max?: number; disabled?: boolean; class?: string;
};

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

const LANES = { label: "Lanes", decrementLabel: "Fewer lanes", incrementLabel: "More lanes", suffix: "lanes" };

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

async function key(el: Element, k: string) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  el.dispatchEvent(new KeyboardEvent("keyup", { key: k, bubbles: true, cancelable: true }));
  flushSync();
  await settle();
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
  // ui-sdk keeps the native text input (no spinbutton role) and gives it the spinbutton's keys.
  test("a numeric text input named by its label showing the value, between named buttons out of the tab order, and its suffix", async () => {
    const { target, input, dec, inc } = await render({ ...LANES, value: 3, min: 0 });
    expect(input.type).toBe("text");
    expect(input.inputMode).toBe("numeric");
    expect(input.getAttribute("aria-label")).toBe("Lanes");
    expect(input.value).toBe("3");
    expect(dec.getAttribute("aria-controls")).toBe(input.id);
    expect(inc.getAttribute("aria-controls")).toBe(input.id);
    expect(dec.getAttribute("aria-label")).toBe("Fewer lanes");
    expect(inc.getAttribute("aria-label")).toBe("More lanes");
    expect(dec.tabIndex).toBe(-1);
    expect(inc.tabIndex).toBe(-1);
    expect(target.querySelector(".ui-num-suffix")?.textContent).toBe("lanes");
    expect(input.disabled).toBe(false);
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

  test("at min: − is disabled and neither it nor ArrowDown nor Home goes below", async () => {
    const { input, dec, inc, changes, bound } = await render({ ...LANES, value: 0, min: 0 });
    expect(dec.hasAttribute("data-disabled")).toBe(true);
    expect(inc.hasAttribute("data-disabled")).toBe(false);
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

  test("disabled: the input and both buttons are disabled; presses and keys change nothing", async () => {
    const { input, dec, inc, changes, bound } = await render({ ...LANES, value: 3, min: 0, disabled: true });
    expect(input.disabled).toBe(true);
    expect(dec.hasAttribute("data-disabled")).toBe(true);
    expect(inc.hasAttribute("data-disabled")).toBe(true);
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
