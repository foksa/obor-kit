// The list feed's open state across the hidden-tab hold: let go, it is not live; reopened, it is.
import { afterEach, describe, expect, it, vi } from "vitest";
import type { StreamEvent } from "../client/api";

describe("the feed while the page is hidden", () => {
  afterEach(() => vi.resetModules());

  it("let go with the hold it is not live and says why; the reopened stream's first event makes it live", async () => {
    const hold1 = new AbortController();
    let wake: (s: AbortSignal) => void = () => {};
    let asked = 0;
    let streams = 0;
    let send: (e: StreamEvent) => void = () => {};
    vi.doMock("./client", () => ({
      api: {
        held: (_s: AbortSignal) => (asked++ === 0 ? Promise.resolve(hold1.signal) : new Promise<AbortSignal>((r) => { wake = r; })),
        feed: (on: (e: StreamEvent) => void, signal: AbortSignal) => new Promise<void>((_, reject) => {
          streams++;
          send = on;
          signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")), { once: true });
        }),
      },
    }));
    const { feed, watchCursor } = await import("./feed.svelte");
    const opens: boolean[] = [];
    const stop = watchCursor("pj", { open: (ok) => opens.push(ok), seq: () => {} });
    await vi.waitFor(() => expect(streams).toBe(1));
    send({ event: "agents", data: [] });
    expect(opens, "precondition: open with the first event").toEqual([true]);
    hold1.abort();
    await vi.waitFor(() => expect(opens).toEqual([true, false]));
    expect(feed.error, "says why").not.toBe("");
    await vi.waitFor(() => expect(asked).toBe(2));
    wake(new AbortController().signal);
    await vi.waitFor(() => expect(streams).toBe(2));
    send({ event: "agents", data: [] });
    expect(opens).toEqual([true, false, true]);
    expect(feed.error, "cleared").toBe("");
    stop();
  });
});
