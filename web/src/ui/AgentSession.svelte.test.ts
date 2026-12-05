import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import { ApiError, type Reply } from "../client/api";
import { applyEvent, emptySession, send, type Session } from "../client/session";
import type { AgentRow, Can } from "../client/types";
import AgentSession from "./AgentSession.svelte";

// AgentSession in jsdom: which controls a row's verbs show (a worker: Resume, never Prompt), a refusal's prose by its
// code inline, Retry on a send whose answer never came, and the screen's stale mark on unavailable.

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  Element.prototype.scrollTo = function () {} as Element["scrollTo"];
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
});

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

const can = (c: Partial<Can>): Can =>
  ({ screen: true, prompt: false, interrupt: false, resume: false, answer: false, messages: false, ...c });
const lead = (c: Partial<Can>): AgentRow => ({ name: "pj-lead", role: "lead", status: "idle", can: can(c), prompt_max: 100 });
const worker = (c: Partial<Can>): AgentRow => ({ name: "pj-l1", role: "worker", task: "T-01", status: "working", can: can(c) });

function sessionOf(row: AgentRow): Session {
  let s = applyEvent(emptySession(), { event: "status", data: row });
  s = applyEvent(s, { event: "screen", data: { agent: row.name, text: "$ ok" } });
  return s;
}

type Write = (id: string) => Promise<Reply>;
const replied: Write = async () => ({ reply: "PROMPTED pj-lead" });

async function render(session: Session, writes: { prompt?: Write; interrupt?: Write; resume?: Write } = {}) {
  const calls: string[] = [];
  const props = $state({
    project: "pj",
    agent: session.row?.name || "pj-lead",
    session,
    prompt: (t: string) => { calls.push("prompt " + t); return send(writes.prompt || replied); },
    interrupt: () => { calls.push("interrupt"); return send(writes.interrupt || replied); },
    resume: (task: string, t: string) => { calls.push(`resume ${task} ${t}`); return send(writes.resume || replied); },
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(AgentSession, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  return { target, props, calls };
}

const labels = (t: HTMLElement) => [...t.querySelectorAll("label")].map((l) => l.textContent?.trim());
const button = (t: HTMLElement, name: string) =>
  [...t.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === name);

async function typeAndSend(t: HTMLElement, label: string, action: string, text: string) {
  const lbl = [...t.querySelectorAll("label")].find((l) => l.textContent?.trim() === label);
  expect(lbl, label).toBeDefined();
  const area = document.getElementById(lbl!.htmlFor) as HTMLTextAreaElement;
  area.value = text;
  area.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  flushSync();
  await settle();
  button(t, action)!.click();
  flushSync();
  await settle();
}

describe("AgentSession", () => {
  test("can flags hide controls: screen only shows no prompt box and no Interrupt, and says web control is off", async () => {
    const { target } = await render(sessionOf(lead({})));
    expect(target.querySelector("textarea")).toBeNull();
    expect(button(target, "Interrupt")).toBeUndefined();
    expect(target.textContent).toContain("Web control is off");
    expect(target.querySelector("pre.screen-text")?.textContent).toBe("$ ok");
  });

  test("prompt and interrupt open: the prompt box (with the row's limit) and Interrupt", async () => {
    const { target, calls } = await render(sessionOf(lead({ prompt: true, interrupt: true })));
    expect(labels(target)).toEqual(["Prompt pj-lead"]);
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("0 / 100 bytes");
    expect(target.textContent).not.toContain("Web control is off");
    button(target, "Interrupt")!.click();
    flushSync();
    await settle();
    expect(calls).toEqual(["interrupt"]);
    expect(target.querySelector("[role='status'].out")?.textContent).toBe("PROMPTED pj-lead");
  });

  test("interrupt alone: Interrupt without a prompt box", async () => {
    const { target } = await render(sessionOf(lead({ interrupt: true })));
    expect(target.querySelector("textarea")).toBeNull();
    expect(button(target, "Interrupt")).toBeDefined();
  });

  test("a worker shows Resume on its task, not Prompt, and resume sends the task and the text", async () => {
    const { target, calls } = await render(sessionOf(worker({ prompt: true, interrupt: true, resume: true })));
    expect(labels(target)).toEqual(["Resume T-01"]);
    expect(button(target, "Send")).toBeUndefined();
    expect(button(target, "Interrupt")).toBeDefined();
    await typeAndSend(target, "Resume T-01", "Resume", "go on");
    expect(calls).toEqual(["resume T-01 go on"]);
  });

  test("can.resume false hides a worker's Resume box (web.control off): reads only, and says so", async () => {
    const { target } = await render(sessionOf(worker({})));
    expect(target.querySelector("textarea")).toBeNull();
    expect(labels(target)).toEqual([]);
    expect(button(target, "Interrupt")).toBeUndefined();
    expect(target.textContent).toContain("to resume and interrupt");
  });

  test("a refusal's prose shows inline by its code: blocked and disabled (with a Setup link)", async () => {
    const refuse = (code: string): Write => async () => { throw new ApiError("serve's prose", 409, code); };
    const a = await render(sessionOf(lead({ prompt: true, interrupt: true })), { prompt: refuse("blocked"), interrupt: refuse("disabled") });
    await typeAndSend(a.target, "Prompt pj-lead", "Send", "hi");
    const blocked = a.target.querySelector("[data-code='blocked']");
    expect(blocked?.textContent).toContain("Waiting at a dialog: answer it in the terminal.");
    expect(a.target.querySelector("textarea")?.value, "the refused text stays").toBe("hi");
    expect(button(a.target, "Retry"), "a refusal is not retried").toBeUndefined();
    button(a.target, "Interrupt")!.click();
    flushSync();
    await settle();
    const disabled = a.target.querySelector("[data-code='disabled']");
    expect(disabled?.textContent).toContain("turn web.control on under Setup → Web");
    expect(disabled?.querySelector("a")?.getAttribute("href")).toBe("#/s/pj");
  });

  test("a send whose answer never came offers Retry, and the retry that goes empties the box", async () => {
    let n = 0;
    const flaky: Write = async () => {
      if (++n === 1) throw new ApiError("could not reach obor web: Failed to fetch", 0, "", true);
      return { reply: "PROMPTED pj-lead" };
    };
    const { target } = await render(sessionOf(lead({ prompt: true })), { prompt: flaky });
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(target.querySelector("[role='alert'].out")?.textContent).toContain("could not reach obor web");
    expect(target.querySelector("textarea")?.value).toBe("hi");
    button(target, "Retry")!.click();
    flushSync();
    await settle();
    expect(n).toBe(2);
    expect(target.querySelector("[role='status'].out")?.textContent).toBe("PROMPTED pj-lead");
    expect(target.querySelector("textarea")?.value).toBe("");
  });

  test("an unavailable screen read marks the screen stale until the next screen event", async () => {
    const s = sessionOf(lead({}));
    const { target, props } = await render(s);
    expect(target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(false);
    props.session = applyEvent(s, { event: "unavailable", data: { code: "disabled", read: "screen", error: "herdr went away" } });
    flushSync();
    expect(target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(true);
    expect(target.textContent).toContain("stale: herdr went away");
    props.session = applyEvent(props.session, { event: "screen", data: { agent: "pj-lead", text: "new" } });
    flushSync();
    expect(target.querySelector(".screen")?.hasAttribute("data-stale")).toBe(false);
    expect(target.querySelector("pre.screen-text")?.textContent).toBe("new");
  });

  test("a stream refused before any status shows its prose and no controls", async () => {
    const s: Session = { ...emptySession(), refused: { code: "no_agent", text: "No such agent here: no such agent: x" } };
    const { target } = await render(s);
    expect(target.querySelector("[data-code='no_agent']")?.textContent).toBe("No such agent here: no such agent: x");
    expect(target.querySelector(".controls")).toBeNull();
  });
});
