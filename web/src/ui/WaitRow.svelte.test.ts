import { mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import type { Waiting } from "../client/types";
import WaitRow from "./WaitRow.svelte";
import { flush } from "./testkit";

// WaitRow in jsdom: a waiting agent's row in "Needs you" (agent, role, lane, since, note) and its one action, a link
// to the agent's console: Answer at a dialog, Resume for an interrupted worker, Reply for the lead's owner wait.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(w: Waiting) {
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(WaitRow, { target, props: { project: "pj", w } });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return target;
}

const action = (t: Element) => t.querySelector<HTMLAnchorElement>("a.btn");
const now = () => Math.floor(Date.now() / 1000);

describe("WaitRow", () => {
  test("an agent at a dialog: its role, lane, since and note, and Answer opening its console", async () => {
    const t = await render({ agent: "pj-l1", role: "worker", lane: "L-01", blocked: true, since: now() - 125, note: "question: Layout" });
    const text = t.textContent || "";
    expect(t.querySelector("a.mono")?.textContent, "the agent").toBe("pj-l1");
    expect(text, "the role").toContain("worker");
    expect(text, "the lane").toContain("L-01");
    expect(t.querySelector("time")?.textContent, "since").toBe("2m");
    expect(t.querySelector(".note")?.textContent, "the note").toBe("question: Layout");
    expect(action(t)?.textContent, "Answer").toBe("Answer");
    expect(action(t)?.getAttribute("href"), "opens the console").toBe("#/a/pj/pj-l1");
  });

  test("an interrupted worker (waits on the owner, no dialog): Resume opening its console, serve's why as the note", async () => {
    const t = await render({ agent: "pj-l2", role: "worker", lane: "L-02", waits: "owner", waits_since: now() - 30, waits_why: "you interrupted it" });
    expect(action(t)?.textContent).toBe("Resume");
    expect(action(t)?.getAttribute("href")).toBe("#/a/pj/pj-l2");
    expect(t.querySelector(".note")?.textContent, "serve's why").toBe("you interrupted it");
    expect(t.querySelector("time")?.textContent, "since its wait").toBe("30s");
  });

  test("a lead waiting on the owner (no dialog): Reply opening its console, serve's why as the note", async () => {
    const t = await render({ agent: "pj-lead", role: "lead", waits: "owner", waits_since: now() - 30, waits_why: "pick a layout" });
    expect(action(t)?.textContent).toBe("Reply");
    expect(action(t)?.getAttribute("href")).toBe("#/a/pj/pj-lead");
    expect(t.querySelector(".note")?.textContent, "serve's why").toBe("pick a layout");
  });

  test("a worker both interrupted and at a dialog: Answer, the dialog first", async () => {
    const t = await render({ agent: "pj-l2", role: "worker", lane: "L-02", blocked: true, waits: "owner", since: now() - 30 });
    expect(action(t)?.textContent).toBe("Answer");
  });
});
