import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import Select, { type SelectOption } from "./Select.svelte";

// Select on ui-sdk's select, in jsdom: a combobox trigger that opens a listbox, what clicks and keys choose, and what
// the bound value and onchange get.

beforeAll(() => {
  // jsdom gaps the testing kit lists (references/testing.md "jsdom").
  HTMLElement.prototype.showPopover = function () {};
  HTMLElement.prototype.hidePopover = function () {};
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
  Element.prototype.checkVisibility = () => true;
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  document.elementFromPoint = () => null;
  document.elementsFromPoint = () => [];
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
  document.head.append(Object.assign(document.createElement("style"), { textContent: "[popover] { display: block !important }" }));
});

type Props = { label: string; value: string; options: SelectOption[]; placeholder?: string; disabled?: boolean; class?: string };

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

const EFFORT: SelectOption[] = [{ value: "", label: "kind's effort" }, "low", "medium", "high"];

async function render(props: Props) {
  const changes: string[] = [];
  const bound = { value: props.value };
  const target = document.body.appendChild(document.createElement("div"));
  // value as an accessor pair: what a parent's bind:value compiles to, so bound.value is the parent's variable
  const c = mount(Select, {
    target,
    props: {
      ...props,
      get value() { return bound.value; },
      set value(v: string) { bound.value = v; },
      onchange: (v: string) => changes.push(v),
    },
  });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const trigger = target.querySelector<HTMLElement>('[role="combobox"]');
  expect(trigger, "the combobox trigger").not.toBeNull();
  const list = () => document.querySelector<HTMLElement>('[role="listbox"]');
  const opts = () => [...(list()?.querySelectorAll<HTMLElement>('[role="option"]') ?? [])];
  const shown = () => target.querySelector<HTMLElement>('[data-slot="select-value"]')!.textContent;
  return { target, trigger: trigger!, list, opts, shown, changes, bound };
}

async function key(el: Element, k: string) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  flushSync();
  await settle();
}

async function click(el: HTMLElement) {
  el.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, cancelable: true, button: 0, pointerType: "mouse" }));
  el.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true, button: 0 }));
  el.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, cancelable: true, button: 0, pointerType: "mouse" }));
  el.dispatchEvent(new MouseEvent("mouseup", { bubbles: true, cancelable: true, button: 0 }));
  el.click();
  flushSync();
  await settle();
}

const open = (trigger: HTMLElement) => trigger.getAttribute("aria-expanded") === "true";
const label = (o: HTMLElement) => o.firstChild?.textContent?.trim();

describe("Select", () => {
  test("is a combobox named by its label that shows the value's option label, closed", async () => {
    const { trigger, shown } = await render({ label: "Effort of lead", value: "high", options: EFFORT });
    expect(trigger.getAttribute("aria-label")).toBe("Effort of lead");
    expect(trigger.tagName).toBe("BUTTON");
    expect(open(trigger)).toBe(false);
    expect(shown()).toBe("high");
    expect(trigger.hasAttribute("aria-disabled")).toBe(false);
    expect(trigger.hasAttribute("disabled")).toBe(false);
  });

  test("the empty string is a value: its option's label shows", async () => {
    const { shown } = await render({ label: "Effort", value: "", options: EFFORT });
    expect(shown()).toBe("kind's effort");
  });

  test("a value no option holds shows the placeholder", async () => {
    const { shown, target } = await render({ label: "Model", value: "gone", options: ["opus", "sonnet"], placeholder: "pick one" });
    expect(shown()).toBe("pick one");
    expect(target.querySelector('[data-slot="select-value"]')!.hasAttribute("data-placeholder")).toBe(true);
  });

  test("a click opens a listbox with one option per item, labelled, the value's option selected", async () => {
    const { trigger, opts } = await render({ label: "Effort", value: "medium", options: EFFORT });
    await click(trigger);
    expect(open(trigger)).toBe(true);
    expect(opts().map(label)).toEqual(["kind's effort", "low", "medium", "high"]);
    expect(opts().map((o) => o.getAttribute("aria-selected"))).toEqual(["false", "false", "true", "false"]);
  });

  test("a click on an option chooses it: the list closes, the bound value and onchange get its value", async () => {
    const { trigger, opts, changes, bound, shown } = await render({ label: "Effort", value: "", options: EFFORT });
    await click(trigger);
    await click(opts()[3]);
    expect(changes).toEqual(["high"]);
    expect(bound.value).toBe("high");
    expect(open(trigger)).toBe(false);
    expect(shown()).toBe("high");
  });

  test("choosing the empty-string option reports the empty string", async () => {
    const { trigger, opts, changes, bound } = await render({ label: "Effort", value: "low", options: EFFORT });
    await click(trigger);
    await click(opts()[0]);
    expect(changes).toEqual([""]);
    expect(bound.value).toBe("");
  });

  test("ArrowDown opens the list on the selected option, arrows move, Enter chooses, closes and refocuses the trigger", async () => {
    const { trigger, opts, changes, bound } = await render({ label: "Effort", value: "low", options: EFFORT });
    trigger.focus();
    await key(trigger, "ArrowDown");
    expect(open(trigger)).toBe(true);
    expect(document.activeElement).toBe(opts()[1]);
    await key(opts()[1], "ArrowDown");
    expect(document.activeElement).toBe(opts()[2]);
    await key(opts()[2], "ArrowUp");
    await key(opts()[1], "ArrowUp");
    expect(document.activeElement).toBe(opts()[0]);
    await key(opts()[0], "End");
    expect(document.activeElement).toBe(opts()[3]);
    await key(opts()[3], "Enter");
    expect(changes).toEqual(["high"]);
    expect(bound.value).toBe("high");
    expect(open(trigger)).toBe(false);
    expect(document.activeElement).toBe(trigger);
  });

  test("Escape closes without choosing and refocuses the trigger", async () => {
    const { trigger, opts, changes, bound } = await render({ label: "Effort", value: "low", options: EFFORT });
    trigger.focus();
    await key(trigger, "ArrowDown");
    await key(opts()[1], "ArrowDown");
    expect(open(trigger)).toBe(true);
    await key(opts()[2], "Escape");
    expect(open(trigger)).toBe(false);
    expect(changes).toEqual([]);
    expect(bound.value).toBe("low");
    expect(document.activeElement).toBe(trigger);
  });

  test("a disabled option is marked, skipped by arrows and not chosen by a click", async () => {
    const options: SelectOption[] = [{ value: "", label: "no model", disabled: true }, "opus", "sonnet"];
    const { trigger, opts, changes, bound, shown } = await render({ label: "Model of lead", value: "", options });
    expect(shown()).toBe("no model");
    await click(trigger);
    expect(opts()[0].getAttribute("aria-disabled")).toBe("true");
    expect(opts()[1].hasAttribute("aria-disabled")).toBe(false);
    await click(opts()[0]);
    expect(changes).toEqual([]);
    expect(bound.value).toBe("");
    await key(document.activeElement!, "End");
    await key(document.activeElement!, "Home");
    expect(document.activeElement).toBe(opts()[1]);
  });

  test("disabled: the trigger is disabled, a click and keys open nothing and change nothing", async () => {
    const { trigger, changes, bound } = await render({ label: "Effort", value: "low", options: EFFORT, disabled: true });
    expect(trigger.hasAttribute("disabled") || trigger.getAttribute("aria-disabled") === "true").toBe(true);
    await click(trigger);
    await key(trigger, "ArrowDown");
    expect(open(trigger)).toBe(false);
    expect(changes).toEqual([]);
    expect(bound.value).toBe("low");
  });

  test("class adds to the trigger's ui-sel class", async () => {
    const a = await render({ label: "Effort", value: "", options: EFFORT, class: "st" });
    expect(a.trigger.className).toBe("ui-sel st");
    cleanup?.();
    cleanup = undefined;
    const b = await render({ label: "Effort", value: "", options: EFFORT });
    expect(b.trigger.className).toBe("ui-sel");
  });
});
