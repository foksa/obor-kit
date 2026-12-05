import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import TextField from "./TextField.svelte";

// TextField on ui-sdk's input, in jsdom: how it is named, what typing and committing report, and disabled.

type Props = { label: string; value: string; showLabel?: boolean; placeholder?: string; title?: string; required?: boolean; disabled?: boolean; class?: string };

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(props: Props) {
  const inputs: string[] = [];
  const changes: string[] = [];
  const bound = { value: props.value };
  const target = document.body.appendChild(document.createElement("div"));
  // value as an accessor pair: what a parent's bind:value compiles to, so bound.value is the parent's variable
  const c = mount(TextField, {
    target,
    props: {
      ...props,
      get value() { return bound.value; },
      set value(v: string) { bound.value = v; },
      oninput: (v: string) => inputs.push(v),
      onchange: (v: string) => changes.push(v),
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
  return { target, input: input!, inputs, changes, bound };
}

async function type(input: HTMLInputElement, text: string) {
  input.focus();
  for (const ch of text) {
    input.value += ch;
    input.dispatchEvent(new InputEvent("input", { bubbles: true, data: ch, inputType: "insertText" }));
    flushSync();
  }
  await settle();
}

async function commit(input: HTMLInputElement) {
  input.dispatchEvent(new Event("change", { bubbles: true }));
  flushSync();
  await settle();
}

describe("TextField", () => {
  test("without showLabel: a text input named by its label through aria-label, showing its value and native attributes", async () => {
    const { target, input } = await render({ label: "Reason to pause opus", value: "quota", placeholder: "reason", title: "why", required: true });
    expect(input.getAttribute("aria-label")).toBe("Reason to pause opus");
    expect(input.value).toBe("quota");
    expect(input.placeholder).toBe("reason");
    expect(input.title).toBe("why");
    expect(input.required).toBe(true);
    expect(input.disabled).toBe(false);
    expect(target.querySelector("label")).toBeNull();
  });

  // jsdom does not focus a control on its label's click; for and aria-labelledby are what a browser follows.
  test("with showLabel: a visible label names the input (for and aria-labelledby point at each other)", async () => {
    const { target, input } = await render({ label: "Reason", value: "", showLabel: true });
    const lbl = target.querySelector<HTMLLabelElement>("label");
    expect(lbl?.textContent?.trim()).toBe("Reason");
    expect(input.hasAttribute("aria-label")).toBe(false);
    expect(input.id).not.toBe("");
    expect(lbl!.htmlFor).toBe(input.id);
    expect(input.getAttribute("aria-labelledby")).toBe(lbl!.id);
  });

  test("typing reports each edit to oninput and the bound value, not to onchange", async () => {
    const { input, inputs, changes, bound } = await render({ label: "Effort", value: "" });
    await type(input, "max");
    expect(inputs).toEqual(["m", "ma", "max"]);
    expect(bound.value).toBe("max");
    expect(changes).toEqual([]);
  });

  test("a commit (Enter or leaving the field) reports the text to onchange", async () => {
    const { input, changes } = await render({ label: "Effort", value: "" });
    await type(input, "hi");
    await commit(input);
    expect(changes).toEqual(["hi"]);
  });

  test("disabled: the input is disabled", async () => {
    const { input } = await render({ label: "Effort", value: "x", disabled: true });
    expect(input.disabled).toBe(true);
  });

  test("class adds to the input's ui-input class", async () => {
    const a = await render({ label: "Effort", value: "", class: "effort st" });
    expect(a.input.className).toContain("ui-input effort st");
    cleanup?.();
    cleanup = undefined;
    const b = await render({ label: "Effort", value: "" });
    expect(b.input.className.split(" ")).toContain("ui-input");
    expect(b.input.className).not.toContain("effort");
  });
});
