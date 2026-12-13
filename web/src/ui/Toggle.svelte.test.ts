import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import Toggle from "./Toggle.svelte";

// Toggle on ui-sdk's switch, in jsdom: the markup a person and a screen reader get, and what a press does (it asks;
// the switch moves only when its checked prop does).

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
});

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(props: { checked: boolean; label: string; disabled?: boolean }) {
  const asked: boolean[] = [];
  const state = $state({ checked: props.checked });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(Toggle, {
    target,
    props: {
      get checked() { return state.checked; },
      label: props.label,
      disabled: props.disabled,
      onchange: (on: boolean) => asked.push(on),
    },
  });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const sw = target.querySelector<HTMLElement>('[role="switch"]');
  expect(sw, "the switch").not.toBeNull();
  return { sw: sw!, asked, state };
}

async function press(el: HTMLElement) {
  el.click();
  flushSync();
  await settle();
}

describe("Toggle", () => {
  test("is a button with the switch role, named by its label, checked as given", async () => {
    const { sw } = await render({ checked: true, label: "A project is idle" });
    expect(sw.tagName).toBe("BUTTON");
    expect(sw.getAttribute("aria-label")).toBe("A project is idle");
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(sw.hasAttribute("data-checked")).toBe(true);
  });

  test("a press asks onchange for the other state and leaves the switch as given until checked changes", async () => {
    const { sw, asked, state } = await render({ checked: false, label: "Quiet hours" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    await press(sw);
    expect(asked).toEqual([true]);
    expect(sw.getAttribute("aria-checked")).toBe("false");
    state.checked = true;
    flushSync();
    await settle();
    expect(sw.getAttribute("aria-checked")).toBe("true");
    await press(sw);
    expect(asked).toEqual([true, false]);
  });

  test("disabled: the switch is disabled and a press asks nothing", async () => {
    const { sw, asked } = await render({ checked: true, label: "Something needs you", disabled: true });
    expect((sw as HTMLButtonElement).disabled || sw.getAttribute("aria-disabled") === "true").toBe(true);
    expect(sw.hasAttribute("data-disabled")).toBe(true);
    await press(sw);
    expect(asked).toEqual([]);
    expect(sw.getAttribute("aria-checked")).toBe("true");
  });
});
