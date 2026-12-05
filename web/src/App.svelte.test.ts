import { mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import App from "./App.svelte";
import { flush, stubBrowser } from "./ui/testkit";

// The shell in jsdom, every read left unanswered: on an agent's console the shell is held to the viewport (it does not
// scroll), and under 700 px the console's header stands in for the top bar; every other page keeps it.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
  location.hash = "";
});

async function at(hash: string, narrow: boolean) {
  stubBrowser((q) => narrow && q.includes("max-width: 700px"));
  vi.stubGlobal("fetch", vi.fn(() => new Promise(() => {})));
  location.hash = hash;
  await new Promise((r) => setTimeout(r, 0));
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(App, { target });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return target;
}

describe("the shell on an agent's console", () => {
  test("under 700 px the agent route has no top bar, and its shell is held to the viewport", async () => {
    const t = await at("#/a/pj/pj-lead", true);
    expect(t.querySelector(".agent-console"), "the console is shown").not.toBeNull();
    expect(t.querySelector("header.top")).toBeNull();
    expect(t.querySelector(".shell")?.hasAttribute("data-console")).toBe(true);
  });

  test("under 700 px another page keeps the top bar and scrolls as a document", async () => {
    const t = await at("#/p/pj", true);
    expect(t.querySelector("header.top")).not.toBeNull();
    expect(t.querySelector(".shell")?.hasAttribute("data-console")).toBe(false);
  });

  test("wider, the agent route keeps the top bar (crumbs and the jump box), its shell still held", async () => {
    const t = await at("#/a/pj/pj-lead/history", false);
    expect(t.querySelector("header.top .crumbs")?.textContent).toContain("agent pj-lead");
    expect(t.querySelector(".shell")?.hasAttribute("data-console")).toBe(true);
  });
});
