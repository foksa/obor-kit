import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { createClient } from "../client/api";
import { applyEvent, emptySession, writeTo, type Session } from "../client/session";
import type { AgentRow, Can } from "../client/types";
import AgentSession from "./AgentSession.svelte";

// AgentSession in jsdom, its writes through the real client on a stubbed fetch: which controls a row's verbs show (a
// worker: Resume, never Prompt) and why none when there are none, drafts kept by their target, a send's outcome kept
// apart from the row until dismissed, Retry with the same call id only for an indeterminate send, and the screen's
// stale mark on unavailable.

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
  vi.unstubAllGlobals();
});

const can = (c: Partial<Can>): Can =>
  ({ screen: true, prompt: false, interrupt: false, resume: false, answer: false, messages: false, ...c });
const lead = (c: Partial<Can>): AgentRow => ({ name: "pj-lead", role: "lead", status: "idle", can: can(c), prompt_max: 100 });
// worker is a lane worker's row on task (null: an idle lane, no task).
const worker = (c: Partial<Can>, task: string | null = "T-01"): AgentRow =>
  ({ name: "pj-l1", role: "worker", task: task ?? undefined, status: task ? "working" : "idle", can: can(c) });
const workerOn = (task: string | null) => worker({ interrupt: true, resume: true }, task);

function sessionOf(row: AgentRow): Session {
  let s = applyEvent(emptySession(), { event: "status", data: row });
  s = applyEvent(s, { event: "screen", data: { agent: row.name, text: "$ ok" } });
  return s;
}

// Serve answers the writes in order: each answer is a Response, a promise of one, or a throw (no answer reached the
// page). Every write's URL and body are kept.
type Answer = () => Response | Promise<Response>;
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const ok = (reply: string): Answer => () => json(200, { reply });
const offline: Answer = () => { throw new TypeError("Failed to fetch"); };

function serve(...answers: Answer[]) {
  const writes: { url: string; body: { call_id: string; text?: string; task?: string } }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    writes.push({ url, body: JSON.parse(String(init.body)) });
    const a = answers.shift();
    if (!a) throw new Error("no answer for " + url);
    return a();
  }));
  return writes;
}

// later is an answer held until release.
function later() {
  let release!: (r: Response) => void;
  const held = new Promise<Response>((r) => (release = r));
  return { answer: (() => held) as Answer, release };
}

async function flush() {
  flushSync();
  await settle();
}

async function render(session: Session) {
  let ids = 0;
  const props = $state({
    project: "pj",
    agent: session.row?.name || "pj-lead",
    session,
    write: writeTo(createClient(), "pj"),
    newId: () => `id-${++ids}`,
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(AgentSession, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return { target, props };
}

const labels = (t: HTMLElement) => [...t.querySelectorAll("label")].map((l) => l.textContent?.trim());
const buttons = (t: Element, name: string) =>
  [...t.querySelectorAll<HTMLButtonElement>("button")].filter((b) => b.textContent?.trim() === name);
const button = (t: Element, name: string) => buttons(t, name)[0];
const outcomes = (t: HTMLElement) => [...t.querySelectorAll(".out .otext")].map((o) => o.textContent);

function area(t: HTMLElement, label: string): HTMLTextAreaElement {
  const lbl = [...t.querySelectorAll("label")].find((l) => l.textContent?.trim() === label);
  expect(lbl, label).toBeDefined();
  return document.getElementById(lbl!.htmlFor) as HTMLTextAreaElement;
}

async function type(t: HTMLElement, label: string, text: string) {
  const a = area(t, label);
  a.value = text;
  a.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  await flush();
}

async function click(b: HTMLButtonElement | undefined, name: string) {
  expect(b, name).toBeDefined();
  b!.click();
  await flush();
}

async function typeAndSend(t: HTMLElement, label: string, action: string, text: string) {
  await type(t, label, text);
  await click(button(t, action), action);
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
    const sent = serve(ok("INTERRUPTED pj-lead"));
    const { target } = await render(sessionOf(lead({ prompt: true, interrupt: true })));
    expect(labels(target)).toEqual(["Prompt pj-lead"]);
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("0 / 100 bytes");
    expect(target.textContent).not.toContain("Web control is off");
    await click(button(target, "Interrupt"), "Interrupt");
    expect(sent.map((w) => w.url)).toEqual(["/api/v1/agent/interrupt"]);
    expect(outcomes(target)).toEqual(["INTERRUPTED pj-lead"]);
  });

  test("interrupt alone: Interrupt without a prompt box", async () => {
    const { target } = await render(sessionOf(lead({ interrupt: true })));
    expect(target.querySelector("textarea")).toBeNull();
    expect(button(target, "Interrupt")).toBeDefined();
  });

  test("a worker shows Resume on its task, not Prompt, and resume sends the task and the text", async () => {
    const sent = serve(ok("RESUMED T-01"));
    const { target } = await render(sessionOf(worker({ prompt: true, interrupt: true, resume: true })));
    expect(labels(target)).toEqual(["Resume T-01"]);
    expect(button(target, "Send")).toBeUndefined();
    expect(button(target, "Interrupt")).toBeDefined();
    await typeAndSend(target, "Resume T-01", "Resume", "go on");
    expect(sent).toEqual([{ url: "/api/v1/task/resume", body: { project: "pj", task: "T-01", text: "go on", call_id: "id-1" } }]);
    expect(area(target, "Resume T-01").value, "the draft that went is emptied").toBe("");
  });

  test("a disabled refusal shows its prose with a Setup link", async () => {
    serve(() => json(403, { error: "web.control is off", code: "disabled" }));
    const { target } = await render(sessionOf(lead({ interrupt: true })));
    await click(button(target, "Interrupt"), "Interrupt");
    const disabled = target.querySelector("[data-code='disabled']");
    expect(disabled?.textContent).toContain("turn web.control on under Setup → Web");
    expect(disabled?.querySelector("a")?.getAttribute("href")).toBe("#/s/pj");
  });

  test("a resume draft stays with its task: on T-02 (directly or after idle) the box is empty, and T-01's draft is shown as ended with Discard, never sent to T-02", async () => {
    const sent = serve(ok("RESUMED T-02"));
    const { target, props } = await render(sessionOf(workerOn("T-01")));
    await type(target, "Resume T-01", "for T-01");

    props.session = sessionOf(workerOn("T-02"));
    await flush();
    expect(labels(target)).toEqual(["Resume T-02"]);
    expect(area(target, "Resume T-02").value, "T-02 starts empty").toBe("");
    const ended = target.querySelector(".ended");
    expect(ended?.textContent).toContain("Draft for T-01, which ended");
    expect(ended?.querySelector(".etext")?.textContent).toBe("for T-01");
    expect([...ended!.querySelectorAll("button")].map((b) => b.textContent?.trim()), "no send on an ended draft").toEqual(["Discard"]);
    await typeAndSend(target, "Resume T-02", "Resume", "for T-02");
    expect(sent.map((w) => [w.body.task, w.body.text])).toEqual([["T-02", "for T-02"]]);
    await click(button(ended!, "Discard"), "Discard");
    expect(target.querySelector(".ended"), "discarded").toBeNull();

    await type(target, "Resume T-02", "second word");
    props.session = sessionOf(workerOn(null));
    await flush();
    expect(target.querySelector("textarea"), "an idle lane has no Resume box").toBeNull();
    expect(target.querySelector(".ended")?.textContent).toContain("Draft for T-02, which ended");
    props.session = sessionOf(workerOn("T-03"));
    await flush();
    expect(area(target, "Resume T-03").value, "T-03 starts empty").toBe("");
    expect(target.querySelector(".ended .etext")?.textContent).toBe("second word");
  });

  test("a send that failed (network) and is retried keeps the owner's edits made since", async () => {
    const sent = serve(offline, ok("PROMPTED pj-lead"));
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(target.querySelector("[data-state='indeterminate']")?.textContent).toContain("could not reach obor web");
    await type(target, "Prompt pj-lead", "hi, and more");
    await click(button(target, "Retry"), "Retry");
    expect(sent.map((w) => [w.body.call_id, w.body.text])).toEqual([["id-1", "hi"], ["id-1", "hi"]]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
    expect(area(target, "Prompt pj-lead").value).toBe("hi, and more");
  });

  test("an indeterminate answer offers Retry with the same call id, and its reply empties the unchanged box", async () => {
    const sent = serve(() => json(504, { error: "pj: no answer in 30s", code: "indeterminate" }), ok("PROMPTED pj-lead"));
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-state='indeterminate']");
    expect(out?.getAttribute("data-code")).toBe("indeterminate");
    expect(out?.textContent).toContain("it may still land");
    await click(button(target, "Retry"), "Retry");
    expect(sent.map((w) => w.body.call_id)).toEqual(["id-1", "id-1"]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
    expect(area(target, "Prompt pj-lead").value).toBe("");
  });

  test("a refusal (blocked) shows its prose, offers no Retry and keeps the text", async () => {
    serve(() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }));
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const blocked = target.querySelector("[data-code='blocked']");
    expect(blocked?.getAttribute("data-state")).toBe("refused");
    expect(blocked?.textContent).toContain("Waiting at a dialog: answer it in the terminal.");
    expect(button(target, "Retry"), "a refusal is not retried").toBeUndefined();
    expect(area(target, "Prompt pj-lead").value, "the refused text stays").toBe("hi");
  });

  test("a resume answered after its task ended shows its outcome, labelled, until dismissed", async () => {
    const held = later();
    serve(held.answer);
    const { target, props } = await render(sessionOf(workerOn("T-01")));
    await typeAndSend(target, "Resume T-01", "Resume", "go on");
    props.session = sessionOf(workerOn(null));
    await flush();
    expect(outcomes(target)).toEqual(["Resume T-01: sending…"]);
    held.release(json(200, { reply: "RESUMED T-01" }));
    await flush();
    expect(outcomes(target)).toEqual(["Resume T-01: RESUMED T-01"]);
    expect(target.querySelector(".ended"), "the draft that went is emptied").toBeNull();
    await click(button(target, "Dismiss"), "Dismiss");
    expect(outcomes(target)).toEqual([]);
  });

  test("a send pending when web control turns off shows its outcome once answered", async () => {
    const held = later();
    serve(held.answer);
    const { target, props } = await render(sessionOf(lead({ prompt: true, interrupt: true })));
    await click(button(target, "Interrupt"), "Interrupt");
    props.session = sessionOf(lead({}));
    await flush();
    expect(button(target, "Interrupt"), "the control is gone").toBeUndefined();
    expect(outcomes(target)).toEqual(["Interrupt pj-lead: sending…"]);
    held.release(json(200, { reply: "INTERRUPTED pj-lead" }));
    await flush();
    expect(outcomes(target)).toEqual(["Interrupt pj-lead: INTERRUPTED pj-lead"]);
  });

  test("a 200 whose body cannot be read is indeterminate: Retry, and the draft kept", async () => {
    const broken = () => new Response(new ReadableStream({ start(c) { c.error(new Error("connection reset")); } }), { status: 200 });
    serve(broken);
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-state='indeterminate']");
    expect(out?.getAttribute("data-code")).toBe("indeterminate");
    expect(button(target, "Retry")).toBeDefined();
    expect(target.querySelector("[data-state='done']"), "never a success").toBeNull();
    expect(area(target, "Prompt pj-lead").value).toBe("hi");
  });

  test("a 504 whose body cannot be read is indeterminate: Retry sends the same call id", async () => {
    const broken = () => new Response(new ReadableStream({ start(c) { c.error(new Error("connection reset")); } }), { status: 504 });
    const sent = serve(broken, ok("PROMPTED pj-lead"));
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector(".out[role='alert']");
    expect(out?.getAttribute("data-state"), "indeterminate, not refused").toBe("indeterminate");
    expect(out?.getAttribute("data-code")).toBe("indeterminate");
    await click(button(target, "Retry"), "Retry");
    expect(sent.map((w) => [w.body.call_id, w.body.text])).toEqual([["id-1", "hi"], ["id-1", "hi"]]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
  });

  test("a 400 with a readable refusal code is refused: no Retry", async () => {
    serve(() => json(400, { error: "pj-lead takes no prompt", code: "worker" }));
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-code='worker']");
    expect(out?.getAttribute("data-state")).toBe("refused");
    expect(out?.textContent).toContain("A lane worker takes no typed prompt");
    expect(button(target, "Retry"), "a refusal is not retried").toBeUndefined();
  });

  test("an indeterminate prompt disables Send with a line saying why; Dismiss then Send sends a new call id", async () => {
    const sent = serve(() => json(504, { error: "pj: no answer in 30s", code: "indeterminate" }), ok("PROMPTED pj-lead"));
    const { target } = await render(sessionOf(lead({ prompt: true })));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(target.querySelector("[data-state='indeterminate']")).not.toBeNull();
    expect(area(target, "Prompt pj-lead").value, "the draft stays to send anew").toBe("hi");
    expect(button(target, "Send").disabled, "Send is disabled").toBe(true);
    expect(target.querySelector(".held")?.textContent).toBe("the last send may have landed: Retry, or Dismiss to send anew");
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => w.body.call_id), "pressing Send sends nothing").toEqual(["id-1"]);

    await click(button(target, "Dismiss"), "Dismiss");
    expect(target.querySelector(".held"), "the line goes with the receipt").toBeNull();
    expect(button(target, "Send").disabled, "Send is enabled again").toBe(false);
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => [w.body.call_id, w.body.text])).toEqual([["id-1", "hi"], ["id-2", "hi"]]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
  });

  test("an indeterminate interrupt disables Interrupt until Retry answers it, or until Dismiss", async () => {
    const lost = () => json(504, { error: "pj: no answer in 30s", code: "indeterminate" });
    const sent = serve(lost, ok("INTERRUPTED pj-lead"), lost, ok("INTERRUPTED pj-lead"));
    const { target } = await render(sessionOf(lead({ interrupt: true })));
    await click(button(target, "Interrupt"), "Interrupt");
    expect(target.querySelector("[data-state='indeterminate']")).not.toBeNull();
    expect(button(target, "Interrupt").disabled, "disabled while indeterminate").toBe(true);
    await click(button(target, "Interrupt"), "Interrupt");
    expect(sent.map((w) => w.body.call_id), "pressing Interrupt sends nothing").toEqual(["id-1"]);
    await click(button(target, "Retry"), "Retry");
    expect(outcomes(target)).toEqual(["INTERRUPTED pj-lead"]);
    expect(button(target, "Interrupt").disabled, "enabled once Retry is answered").toBe(false);

    await click(button(target, "Interrupt"), "Interrupt");
    expect(button(target, "Interrupt").disabled, "disabled while indeterminate again").toBe(true);
    await click(button(target, "Dismiss"), "Dismiss");
    expect(button(target, "Interrupt").disabled, "enabled once dismissed").toBe(false);
    await click(button(target, "Interrupt"), "Interrupt");
    expect(sent.map((w) => w.body.call_id)).toEqual(["id-1", "id-1", "id-2", "id-3"]);
  });

  test("an indeterminate resume whose task changes is labelled as maybe sent, not as not sent", async () => {
    serve(offline);
    const { target, props } = await render(sessionOf(workerOn("T-01")));
    await typeAndSend(target, "Resume T-01", "Resume", "go on");
    expect(target.querySelector("[data-state='indeterminate']")).not.toBeNull();
    props.session = sessionOf(workerOn("T-02"));
    await flush();
    const ended = target.querySelector(".ended p")?.textContent;
    expect(ended).toBe("Draft for T-01, which ended: may have been sent (Retry or Dismiss).");
    expect(outcomes(target)[0]).toContain("Resume T-01: ");
    expect(button(target, "Retry"), "its Retry is still offered").toBeDefined();
  });

  test("a resume draft never sent whose task changes is labelled not sent", async () => {
    const { target, props } = await render(sessionOf(workerOn("T-01")));
    await type(target, "Resume T-01", "for T-01");
    props.session = sessionOf(workerOn("T-02"));
    await flush();
    expect(outcomes(target), "no send to T-01").toEqual([]);
    expect(target.querySelector(".ended p")?.textContent).toBe("Draft for T-01, which ended: not sent.");
  });

  test("the integrator's page, web control on, says it takes its work from serve, not that control is off", async () => {
    const { target } = await render(sessionOf({ name: "pj-integrator", role: "integrator", status: "idle", can: can({}) }));
    expect(target.querySelector("textarea")).toBeNull();
    expect(target.textContent).toContain("The integrator takes its work from serve: use obor resume in the terminal.");
    expect(target.textContent).not.toContain("Web control is off");
  });

  test("a worker's page, web control off, says web control is off: reads only", async () => {
    const { target } = await render(sessionOf(worker({})));
    expect(target.querySelector("textarea")).toBeNull();
    expect(button(target, "Interrupt")).toBeUndefined();
    expect(target.textContent).toContain("Web control is off: reads only");
    expect(target.textContent).toContain("to resume and interrupt");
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
