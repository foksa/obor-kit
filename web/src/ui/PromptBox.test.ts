import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import PromptBox from "./PromptBox.svelte";

// PromptBox on ui-sdk's textarea and button, in jsdom: what the button and Cmd/Ctrl+Enter send, that Enter alone does
// not, that an empty or too long text is never sent, and the count against the limit.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(props: { limit?: number; answer?: boolean } = {}) {
  const sent: string[] = [];
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(PromptBox, {
    target,
    props: { label: "Prompt pj-lead", limit: props.limit ?? 0, send: async (t: string) => { sent.push(t); return props.answer ?? true; } },
  });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const area = target.querySelector<HTMLTextAreaElement>("textarea");
  const button = [...target.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Send");
  expect(area, "the textarea").not.toBeNull();
  expect(button, "the Send button").toBeDefined();
  return { target, area: area!, button: button!, sent };
}

async function type(area: HTMLTextAreaElement, text: string) {
  area.focus();
  area.value += text;
  area.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  flushSync();
  await settle();
}

async function key(area: HTMLTextAreaElement, init: KeyboardEventInit) {
  area.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true, ...init }));
  flushSync();
  await settle();
}

describe("PromptBox", () => {
  test("a multi-line textarea named by its label", async () => {
    const { target, area } = await render();
    const lbl = target.querySelector("label");
    expect(lbl?.textContent?.trim()).toBe("Prompt pj-lead");
    expect(area.getAttribute("aria-labelledby")).toBe(lbl!.id);
  });

  test("the button sends the text and empties the box", async () => {
    const { area, button, sent } = await render();
    await type(area, "look at\nthe log");
    button.click();
    flushSync();
    await settle();
    expect(sent).toEqual(["look at\nthe log"]);
    expect(area.value).toBe("");
  });

  test("Cmd+Enter and Ctrl+Enter send; Enter alone does not", async () => {
    const { area, sent } = await render();
    await type(area, "first");
    await key(area, {});
    expect(sent, "Enter alone").toEqual([]);
    await key(area, { metaKey: true });
    expect(sent).toEqual(["first"]);
    await type(area, "second");
    await key(area, { ctrlKey: true });
    expect(sent).toEqual(["first", "second"]);
  });

  test("a send that did not go keeps the text", async () => {
    const { area, button, sent } = await render({ answer: false });
    await type(area, "keep me");
    button.click();
    flushSync();
    await settle();
    expect(sent).toEqual(["keep me"]);
    expect(area.value).toBe("keep me");
  });

  test("an empty or blank text is refused: the button is disabled and the shortcut sends nothing", async () => {
    const { area, button, sent } = await render();
    expect(button.disabled).toBe(true);
    await key(area, { metaKey: true });
    await type(area, "  \n ");
    expect(button.disabled).toBe(true);
    button.click();
    await key(area, { ctrlKey: true });
    flushSync();
    await settle();
    expect(sent).toEqual([]);
  });

  test("the count against the limit is shown, in bytes; past it the text is refused with why", async () => {
    const { target, area, button, sent } = await render({ limit: 10 });
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("0 / 10 bytes");
    await type(area, "héllo");
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("6 / 10 bytes");
    expect(button.disabled).toBe(false);
    expect(target.querySelector("[role='alert']")).toBeNull();
    await type(area, " world");
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("12 / 10 bytes");
    expect(button.disabled).toBe(true);
    expect(target.querySelector("[role='alert']")?.textContent).toContain("at most 10 bytes");
    button.click();
    await key(area, { metaKey: true });
    flushSync();
    await settle();
    expect(sent).toEqual([]);
  });
});
