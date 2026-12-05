import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import Segmented from "./Segmented.svelte";

// Segmented on ui-sdk's segmented control, in jsdom: the markup a person and a screen reader get, and what clicks and
// keys do to it (a radio group: one tab stop, arrows move and check, Space checks).

beforeAll(() => {
  // jsdom gaps the testing kit lists (references/testing.md "jsdom"); the indicator measures with these.
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
});

type Props = { label: string; value: string; options: (string | [string, string])[]; disabled?: boolean; compact?: boolean };

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

const ORDER: [string, string][] = [["", "Default"], ["new", "Newest"], ["az", "A–Z"]];

async function render(props: Props) {
  const changes: string[] = [];
  const bound = { value: props.value };
  const target = document.body.appendChild(document.createElement("div"));
  // value as an accessor pair: what a parent's bind:value compiles to, so bound.value is the parent's variable
  const c = mount(Segmented, {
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
  const group = target.querySelector<HTMLElement>('[role="radiogroup"]');
  expect(group, "the radio group").not.toBeNull();
  const radios = () => [...target.querySelectorAll<HTMLElement>('[role="radio"]')];
  return { target, group: group!, radios, changes, bound };
}

async function key(el: Element, k: string) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  flushSync();
  await settle();
}

async function click(el: HTMLElement) {
  el.click();
  flushSync();
  await settle();
}

const checked = (radios: HTMLElement[]) => radios.map((r) => r.getAttribute("aria-checked"));
const tabStops = (radios: HTMLElement[]) => radios.filter((r) => r.tabIndex === 0).map((r) => r.textContent);

describe("Segmented", () => {
  test("is a radio group named by its label, one radio per option named by its text", async () => {
    const { group, radios } = await render({ label: "Order in a folder", value: "", options: ORDER });
    expect(group.getAttribute("aria-label")).toBe("Order in a folder");
    expect(radios().map((r) => r.textContent)).toEqual(["Default", "Newest", "A–Z"]);
    for (const r of radios()) {
      expect(r.tagName).toBe("BUTTON");
      expect(r.hasAttribute("aria-pressed")).toBe(false);
      expect(r.hasAttribute("aria-disabled")).toBe(false);
    }
    expect(group.hasAttribute("aria-disabled")).toBe(false);
  });

  test("a plain string option is its own value and text", async () => {
    const { radios } = await render({ label: "Show", value: "Flow", options: ["All", "Flow"] });
    expect(radios().map((r) => r.textContent)).toEqual(["All", "Flow"]);
    expect(checked(radios())).toEqual(["false", "true"]);
  });

  test("checks only the value's item, the empty value too, and its item is the one tab stop", async () => {
    for (const [value, want] of [["", "Default"], ["az", "A–Z"]] as const) {
      const { radios } = await render({ label: "Order", value, options: ORDER });
      expect(radios().filter((r) => r.getAttribute("aria-checked") === "true").map((r) => r.textContent)).toEqual([want]);
      expect(tabStops(radios())).toEqual([want]);
      cleanup?.();
      cleanup = undefined;
    }
  });

  test("a click checks the item, moves the tab stop, sets the bound value and calls onchange with it", async () => {
    const { radios, changes, bound } = await render({ label: "Order", value: "", options: ORDER });
    await click(radios()[2]);
    expect(bound.value).toBe("az");
    expect(changes).toEqual(["az"]);
    expect(checked(radios())).toEqual(["false", "false", "true"]);
    expect(tabStops(radios())).toEqual(["A–Z"]);
  });

  test("ArrowRight and ArrowDown check the next item, ArrowLeft and ArrowUp the previous, focus and the bound value follow", async () => {
    const { radios, changes, bound } = await render({ label: "Order", value: "", options: ORDER });
    radios()[0].focus();
    expect(document.activeElement).toBe(radios()[0]);
    await key(radios()[0], "ArrowRight");
    expect(checked(radios())).toEqual(["false", "true", "false"]);
    expect(bound.value).toBe("new");
    expect(document.activeElement).toBe(radios()[1]);
    await key(radios()[1], "ArrowDown");
    expect(document.activeElement).toBe(radios()[2]);
    await key(radios()[2], "ArrowLeft");
    expect(document.activeElement).toBe(radios()[1]);
    await key(radios()[1], "ArrowUp");
    expect(document.activeElement).toBe(radios()[0]);
    expect(changes).toEqual(["new", "az", "new", ""]);
    expect(bound.value).toBe("");
    expect(checked(radios())).toEqual(["true", "false", "false"]);
    expect(tabStops(radios())).toEqual(["Default"]);
  });

  test("arrows wrap from the last item to the first and back", async () => {
    const { radios, changes } = await render({ label: "Order", value: "az", options: ORDER });
    radios()[2].focus();
    await key(radios()[2], "ArrowRight");
    expect(document.activeElement).toBe(radios()[0]);
    await key(radios()[0], "ArrowLeft");
    expect(document.activeElement).toBe(radios()[2]);
    expect(changes).toEqual(["", "az"]);
  });

  // jsdom does not turn Space on a button into its click as a browser does, so the test sends all three.
  test("Space checks the focused item", async () => {
    const { radios, changes } = await render({ label: "Order", value: "", options: ORDER });
    radios()[1].focus();
    expect(checked(radios())).toEqual(["true", "false", "false"]);
    await key(radios()[1], " ");
    radios()[1].dispatchEvent(new KeyboardEvent("keyup", { key: " ", bubbles: true, cancelable: true }));
    await click(radios()[1]);
    expect(changes).toEqual(["new"]);
    expect(checked(radios())).toEqual(["false", "true", "false"]);
  });

  test("disabled: every item is disabled, none is a tab stop, clicks and keys change nothing", async () => {
    const { group, radios, changes, bound } = await render({ label: "Pause for", value: "new", options: ORDER, disabled: true });
    expect(group.getAttribute("aria-disabled")).toBe("true");
    for (const r of radios()) expect(r.getAttribute("aria-disabled")).toBe("true");
    expect(tabStops(radios())).toEqual([]);
    await click(radios()[0]);
    await key(radios()[1], "ArrowRight");
    expect(changes).toEqual([]);
    expect(bound.value).toBe("new");
    expect(checked(radios())).toEqual(["false", "true", "false"]);
  });

  test("compact adds the compact class, which is absent otherwise", async () => {
    const a = await render({ label: "Range", value: "", options: ORDER, compact: true });
    expect(a.group.className).toBe("ui-seg compact");
    cleanup?.();
    cleanup = undefined;
    const b = await render({ label: "Range", value: "", options: ORDER });
    expect(b.group.className).toBe("ui-seg");
  });
});
