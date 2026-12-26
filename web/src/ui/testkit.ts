// The console's component tests share this: jsdom's missing browser parts, a serve stub answering the v1 writes in
// order on a stubbed fetch, rows by role, and the clicks and typing a person does.
import { settle } from "@ui-sdk/core/testing";
import { flushSync } from "svelte";
import { expect, vi } from "vitest";
import { applyEvent, emptySession, refusalText, type Session } from "../client/session";
import type { AgentRow, Can, Shown } from "../client/types";

// jsdom loads no css: ownCSS is a component's own rules from its source, to put in by hand (:global() unwrapped; an
// @media block dropped, or its rules kept when media names its query), and withCSS puts css on the page until the
// returned call.
export function ownCSS(source: string, media = ""): string {
  const css = source.match(/<style>([\s\S]*)<\/style>/)?.[1] ?? "";
  return css
    .replace(/@media([^{]*)\{((?:[^{}]*\{[^}]*\})*[^}]*)\}/g, (_, q: string, body: string) => (q.trim() === media ? body : ""))
    .replace(/:global\(((?:[^()]|\([^)]*\))*)\)/g, "$1");
}

export function withCSS(css: string) {
  const sheet = document.head.appendChild(document.createElement("style"));
  sheet.textContent = css;
  return () => sheet.remove();
}

// stubBrowser fills in what jsdom lacks for ui-sdk's parts and svelte's MediaQuery; matches answers a media query
// (none matches by default: a wide screen with a mouse).
export function stubBrowser(matches: (query: string) => boolean = () => false) {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
  Element.prototype.getClientRects = () => [] as unknown as DOMRectList;
  Element.prototype.scrollTo = function () {} as Element["scrollTo"];
  window.scrollTo = (() => {}) as Window["scrollTo"];
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
  window.matchMedia = (query: string) => ({
    matches: matches(query), media: query, onchange: null,
    addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false,
  }) as MediaQueryList;
}

// browserScroll makes a viewport's scroll position a browser's: scrollHeight and clientHeight are content() and
// client(), scrollTop is clamped to [0, scrollHeight - clientHeight] and a change of it fires the scroll event, no
// gesture with it. clamp is the browser laying out a change: the position clamped to the new sizes.
export function browserScroll(vp: HTMLElement, content: () => number, client: () => number) {
  let top = vp.scrollTop;
  const max = () => Math.max(0, content() - client());
  Object.defineProperty(vp, "scrollHeight", { configurable: true, get: content });
  Object.defineProperty(vp, "clientHeight", { configurable: true, get: client });
  Object.defineProperty(vp, "scrollTop", {
    configurable: true,
    get: () => top,
    set: (v: number) => {
      const n = Math.min(Math.max(0, v), max());
      if (n === top) return;
      top = n;
      vp.dispatchEvent(new Event("scroll"));
    },
  });
  return { clamp: () => (vp.scrollTop = top) };
}

export const can = (c: Partial<Can>): Can =>
  ({ prompt: false, interrupt: false, resume: false, answer: false, start: false, ...c });
export const lead = (c: Partial<Can>, status = "idle"): AgentRow =>
  ({ name: "pj-lead", role: "lead", status, can: can(c), prompt_max: 100 });
// worker is a lane worker's row on task (null: an idle lane, no task).
export const worker = (c: Partial<Can>, task: string | null = "T-01"): AgentRow =>
  ({ name: "pj-l1", role: "worker", task: task ?? undefined, status: task ? "working" : "idle", can: can(c) });
export const workerOn = (task: string | null) => worker({ interrupt: true, resume: true }, task);

// shownPage is a page an agent showed the owner, opened as it is unless over says otherwise.
export const shownPage = (over: Partial<Shown>): Shown => ({
  id: "k7m2", kind: "image", title: "A page", path: "/w/other/a.png", agent: "pj-l1", task: "", shown: 1000, updated: 1000, rev: 1,
  seen_rev: 1, bytes: 10, stays: 0, ...over,
});

export function sessionOf(row: AgentRow): Session {
  let s = applyEvent(emptySession(), { event: "status", data: row }, 0);
  s = applyEvent(s, { event: "screen", data: { agent: row.name, text: "$ ok" } }, 0);
  return s;
}

// Serve answers the writes in order: each answer is a Response, a promise of one, or a throw (no answer reached the
// page). Every write's URL and body are kept.
export type Answer = () => Response | Promise<Response>;
export const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
export const ok = (reply: string): Answer => () => json(200, { reply });
export const offline: Answer = () => { throw new TypeError("Failed to fetch"); };
export const lost: Answer = () => json(504, { error: "pj: no answer in 30s", code: "indeterminate" });
// BLOCKED is the status line of a blocked refusal (its words are refusalText's, pinned by its own test).
export const BLOCKED = refusalText("blocked", "");

export function serve(...answers: Answer[]) {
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
export function later() {
  let release!: (r: Response) => void;
  const held = new Promise<Response>((r) => (release = r));
  return { answer: (() => held) as Answer, release };
}

export async function flush() {
  flushSync();
  await settle();
}

export const labels = (t: Element) => [...t.querySelectorAll("label")].map((l) => l.textContent?.trim());
export const buttons = (t: Element, name: string) =>
  [...t.querySelectorAll<HTMLButtonElement>("button")].filter((b) => b.textContent?.trim() === name);
export const button = (t: Element, name: string) => buttons(t, name)[0];
// outcomes is every outcome on screen: the status line holds at most one
export const outcomes = (t: Element) => [...t.querySelectorAll(".out .otext")].map((o) => o.textContent);

export function area(t: Element, label: string): HTMLTextAreaElement {
  const lbl = [...t.querySelectorAll("label")].find((l) => l.textContent?.trim() === label);
  expect(lbl, label).toBeDefined();
  return document.getElementById(lbl!.htmlFor) as HTMLTextAreaElement;
}

export async function type(t: Element, label: string, text: string) {
  const a = area(t, label);
  a.value = text;
  a.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" }));
  await flush();
}

export async function click(b: HTMLElement | undefined, name: string) {
  expect(b, name).toBeDefined();
  b!.click();
  await flush();
}

export async function typeAndSend(t: Element, label: string, action: string, text: string) {
  await type(t, label, text);
  await click(button(t, action), action);
}
