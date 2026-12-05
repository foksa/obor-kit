import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import PromptBox from "./PromptBox.svelte";

// PromptBox on ui-sdk's textarea and button, in jsdom: what the button and Cmd/Ctrl+Enter send, that Enter alone does
// not, that an empty or too long text is never sent, the count near the limit, the box's size and its button.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(props: { limit?: number } = {}) {
  const sent: string[] = [];
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(PromptBox, {
    target,
    props: { label: "Prompt pj-lead", limit: props.limit ?? 0, send: async (t: string) => { sent.push(t); } },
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

  test("the button sends the text and leaves it for the caller, which owns the draft, to empty", async () => {
    const { area, button, sent } = await render();
    await type(area, "look at\nthe log");
    button.click();
    flushSync();
    await settle();
    expect(sent).toEqual(["look at\nthe log"]);
    expect(area.value).toBe("look at\nthe log");
  });

  test("Cmd+Enter and Ctrl+Enter send; Enter alone does not", async () => {
    const { area, sent } = await render();
    await type(area, "first");
    await key(area, {});
    expect(sent, "Enter alone").toEqual([]);
    await key(area, { metaKey: true });
    expect(sent).toEqual(["first"]);
    area.value = "";
    await type(area, "second");
    await key(area, { ctrlKey: true });
    expect(sent).toEqual(["first", "second"]);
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

  test("the count shows only past 80 % of the limit, in bytes; past the limit the text is refused", async () => {
    const { target, area, button, sent } = await render({ limit: 10 });
    const count = () => target.querySelector(".pcount")?.textContent?.trim();
    expect(count(), "empty: no count").toBe("");
    await type(area, "héllo w");
    expect(count(), "8 bytes is 80 %, not past it").toBe("");
    expect(button.disabled).toBe(false);
    await type(area, "o");
    expect(count()).toBe("9 / 10 bytes");
    expect(button.disabled).toBe(false);
    await type(area, "rld");
    expect(count()).toBe("too long: 12 / 10 bytes");
    expect(target.querySelector(".pcount")?.classList.contains("bad")).toBe(true);
    expect(button.disabled).toBe(true);
    expect(target.querySelector("[role='alert']"), "no why under the box").toBeNull();
    button.click();
    await key(area, { metaKey: true });
    flushSync();
    await settle();
    expect(sent).toEqual([]);
  });

  test("with no limit there is no count", async () => {
    const { target, area } = await render();
    await type(area, "x".repeat(500));
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("");
  });

  test("the box is one line at rest, grows with its text up to five lines, then scrolls inside", async () => {
    const { area } = await render();
    // jsdom has no layout: what it shows is the box's sizing, the browser's to carry out
    expect(area.rows).toBe(1);
    await type(area, "one\ntwo\nthree\nfour\nfive\nsix\nseven");
    expect(area.style.getPropertyValue("field-sizing"), "it grows with its text").toBe("content");
    expect(area.style.maxHeight, "the bound: five of its lines").toBe("calc(5lh + 18px)");
    expect(area.style.overflowY, "past it the text scrolls").toBe("auto");
  });

  test("the send button is named by its action, with an icon for a narrow screen and the shortcut in its title", async () => {
    const { button } = await render();
    expect(button.getAttribute("aria-label")).toBe("Send");
    expect(button.querySelector("svg.picon")?.getAttribute("aria-hidden")).toBe("true");
    expect(button.title).toBe("Send (⌘/Ctrl+Enter)");
  });
});
