// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest";
import { api, HIDDEN_GRACE_MS } from "./client";

// A hidden page lets its streams go, never a write: a write that was sent before the tab hid finishes.

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "visible" });
  document.dispatchEvent(new Event("visibilitychange"));
});

test("a write started before the tab hid completes, while a stream of the same page is let go", async () => {
  let signals: Record<string, AbortSignal> = {};
  let answer: (r: Response) => void = () => {};
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit = {}) => {
    signals[url] = init.signal!;
    return new Promise<Response>((resolve, reject) => {
      if (url === "/api/v1/agent/prompt") answer = resolve;
      else init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
    });
  }));
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });

  const life = new AbortController();
  const hold = await api.held(life.signal);
  const feed = api.feed(() => {}, AbortSignal.any([life.signal, hold]));
  const ended = feed.then(() => "returned", (e) => (e as Error).name);
  const write = api.prompt({ project: "pj", agent: "pj-lead", text: "hi", call_id: "c1" });
  expect(Object.keys(signals).sort(), "precondition: the stream and the write are both in flight").toEqual([
    "/api/v1/agent/prompt", "/api/v1/feed/stream",
  ]);

  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "hidden" });
  document.dispatchEvent(new Event("visibilitychange"));
  await vi.advanceTimersByTimeAsync(HIDDEN_GRACE_MS);

  expect(await ended, "the hidden page let its stream go").toBe("AbortError");
  expect(signals["/api/v1/feed/stream"].aborted).toBe(true);
  expect(signals["/api/v1/agent/prompt"].aborted, "the write was not ended").toBe(false);
  answer(new Response(JSON.stringify({ reply: "typed" }), { status: 200 }));
  expect(await write, "the write finished").toEqual({ reply: "typed" });
  signals = {};
});
