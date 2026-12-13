import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import TimeField from "./TimeField.svelte";

// TimeField on ui-sdk's time input, in jsdom: a group of an hour and a minute spinbutton on a 24-hour clock, and what
// is typed committed only when focus leaves the field or on Enter.

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
});

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(value: string, answer = "") {
  const commits: (string | null)[] = [];
  const state = $state({ value, disabled: false });
  const target = document.body.appendChild(document.createElement("div"));
  const after = document.body.appendChild(document.createElement("button"));
  const c = mount(TimeField, {
    target,
    props: {
      get value() { return state.value; },
      get disabled() { return state.disabled; },
      label: "Quiet from",
      commit: (v: string | null) => { commits.push(v); return answer; },
    },
  });
  cleanup = () => {
    unmount(c);
    target.remove();
    after.remove();
  };
  flushSync();
  await settle();
  const group = target.querySelector<HTMLElement>('[role="group"]');
  expect(group, "the time input's group").not.toBeNull();
  const spins = () => [...target.querySelectorAll<HTMLInputElement>('[role="spinbutton"]')];
  return { target, group: group!, spins, commits, state, after };
}

const flush = async () => { flushSync(); await settle(); };

async function key(el: Element, k: string) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  await flush();
}

async function leave(from: HTMLElement, to: HTMLElement) {
  from.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: to }));
  await flush();
}

const shown = (spins: HTMLInputElement[]) => spins.map((s) => s.getAttribute("aria-valuenow"));

describe("TimeField", () => {
  test("is a group named by its label with an hour and a minute spinbutton showing the value, no AM/PM", async () => {
    const { group, spins } = await render("22:05");
    expect(group.getAttribute("aria-label")).toBe("Quiet from");
    expect(spins().length).toBe(2);
    expect(shown(spins())).toEqual(["22", "5"]);
  });

  test("a step commits nothing until focus leaves the field, then commits the new time once, a second blur too", async () => {
    const { spins, commits, after } = await render("22:00");
    spins()[0].focus();
    await key(spins()[0], "ArrowUp");
    expect(shown(spins())).toEqual(["23", "0"]);
    expect(commits).toEqual([]);
    await leave(spins()[0], spins()[1]); // within the field: still nothing
    expect(commits).toEqual([]);
    await leave(spins()[1], after);
    expect(commits).toEqual(["23:00"]);
    await leave(spins()[1], after); // a second blur before the new value is back: still once
    expect(commits).toEqual(["23:00"]);
  });

  test("Enter commits what is typed", async () => {
    const { spins, commits } = await render("22:00");
    spins()[1].focus();
    await key(spins()[1], "ArrowDown");
    expect(commits).toEqual([]);
    await key(spins()[1], "Enter");
    expect(commits).toEqual(["22:59"]);
  });

  test("leaving the field with its value unchanged commits nothing", async () => {
    const { spins, commits, after } = await render("22:00");
    spins()[0].focus();
    await leave(spins()[0], after);
    await key(spins()[0], "Enter");
    expect(commits).toEqual([]);
  });

  test("a refused time stays in the field with the commit's message; a later value from outside replaces both", async () => {
    const { target, spins, commits, state } = await render("22:00", "From and To must differ");
    spins()[0].focus();
    await key(spins()[0], "ArrowUp");
    await key(spins()[0], "Enter");
    expect(commits).toEqual(["23:00"]);
    expect(target.querySelector('[role="status"]')?.textContent).toBe("From and To must differ");
    expect(shown(spins())).toEqual(["23", "0"]);
    state.value = "21:30";
    await flush();
    expect(shown(spins())).toEqual(["21", "30"]);
    expect(target.querySelector('[role="status"]')).toBeNull();
  });

  test("a partly emptied time commits null", async () => {
    const { spins, commits } = await render("22:00");
    spins()[1].focus();
    await key(spins()[1], "Backspace");
    await key(spins()[1], "Backspace");
    await key(spins()[1], "Enter");
    expect(commits).toEqual([null]);
  });

  test("disabled: its spinbuttons are disabled", async () => {
    const { spins, state } = await render("22:00");
    state.disabled = true;
    await flush();
    for (const s of spins()) expect(s.disabled || s.getAttribute("aria-disabled") === "true").toBe(true);
  });
});
