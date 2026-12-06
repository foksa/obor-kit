// The top bar's live mark is the worst of the running Lives' states: the sidebar's healthy reads never hide
// the shown page's failed refresh or lost feed, and a page navigated away from does not count. A project's Live reads
// itself again from the list feed's cursor event, with no request of its own left open.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { StreamEvent } from "../client/api";

const view = vi.fn();
const cursor = vi.fn();
const feedStream = vi.fn();
vi.mock("./client", () => ({
  api: {
    view: (...a: unknown[]) => view(...a), cursor: (...a: unknown[]) => cursor(...a),
    feed: (...a: unknown[]) => feedStream(...a),
    held: () => Promise.resolve(new AbortController().signal),
  },
}));

const { Live, mark } = await import("./live.svelte");

const flush = () => vi.advanceTimersByTimeAsync(0);
const started: { stop(): void }[] = [];
function live<T>(load: () => Promise<T>, project = "") {
  const l = new Live<T>(() => load(), project);
  started.push(l);
  l.start();
  return l;
}
// page is a Live whose read fails while fail is set; reads counts its reads.
function page(project = "") {
  const st = { fail: false, reads: 0 };
  const l = live(() => {
    st.reads++;
    return st.fail ? Promise.reject(new Error("serve gone")) : Promise.resolve({ ok: 1 });
  }, project);
  return { l, st };
}

// open is the feed stream as it stays open until aborted; send hands its listener one event.
let send: (e: StreamEvent) => void = () => {};
function open(on: (e: StreamEvent) => void, signal: AbortSignal) {
  send = on;
  return new Promise<void>((_, reject) => signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))));
}

beforeEach(() => {
  vi.useFakeTimers();
  view.mockReset();
  cursor.mockReset();
  feedStream.mockReset();
  cursor.mockResolvedValue({ seq: 0 });
  feedStream.mockImplementation(open);
});
afterEach(async () => {
  while (started.length) started.pop()!.stop();
  await flush();
  vi.useRealTimers();
});

describe("the live mark", () => {
  it("stays stale when the page's refresh failed and the sidebar then reads fine", async () => {
    const side = live(() => Promise.resolve([]));
    const { l, st } = page();
    await flush();
    expect(mark).toEqual({ state: "on", text: "live" });
    st.fail = true;
    await expect(l.read()).rejects.toThrow("serve gone");
    expect(mark).toEqual({ state: "stale", text: "refresh failed" });
    expect(l.data).not.toBeNull(); // the page keeps its old data, its error beside it
    expect(l.error).toBe("serve gone");
    expect(await side.read()).toBe(true);
    expect(mark).toEqual({ state: "stale", text: "refresh failed" });
  });

  it("stays stale when the page's feed disconnected and the sidebar then reads fine", async () => {
    const side = live(() => Promise.resolve([]));
    feedStream.mockRejectedValue(new Error("no serve"));
    page("pj");
    await flush();
    expect(feedStream).toHaveBeenCalled();
    expect(mark).toEqual({ state: "stale", text: "reconnecting" });
    expect(await side.read()).toBe(true);
    expect(mark).toEqual({ state: "stale", text: "reconnecting" });
  });

  it("goes live again once the page recovers", async () => {
    live(() => Promise.resolve([]));
    const { l, st } = page();
    await flush();
    st.fail = true;
    await expect(l.read()).rejects.toThrow();
    expect(mark.state).toBe("stale");
    st.fail = false;
    expect(await l.read()).toBe(true);
    expect(mark).toEqual({ state: "on", text: "live" });
    expect(l.error).toBe("");
  });

  it("goes live again once the feed reconnects", async () => {
    live(() => Promise.resolve([]));
    feedStream.mockRejectedValueOnce(new Error("no serve"));
    page("pj");
    await flush();
    expect(mark.text).toBe("reconnecting");
    await vi.advanceTimersByTimeAsync(3000);
    expect(feedStream, "the feed opened again").toHaveBeenCalledTimes(2);
    send({ event: "cursor", data: { project: "pj", seq: 0 } });
    expect(mark).toEqual({ state: "on", text: "live" });
  });

  it("goes live when the failed page is navigated away from", async () => {
    live(() => Promise.resolve([]));
    const { l, st } = page();
    await flush();
    st.fail = true;
    await expect(l.read()).rejects.toThrow();
    expect(mark.state).toBe("stale");
    l.stop();
    expect(mark).toEqual({ state: "on", text: "live" });
  });
});

describe("a project's records", () => {
  it("start past /api/cursor's seq, not the view's, and a feed cursor past it reads the page again, with no long poll", async () => {
    cursor.mockResolvedValue({ seq: 41 });
    const { st } = page("cur");
    await flush();
    expect(cursor).toHaveBeenCalledTimes(1);
    expect(cursor.mock.calls[0][0]).toBe("cur");
    expect(view).not.toHaveBeenCalled();
    expect(st.reads, "precondition: the first read").toBe(1);
    expect(feedStream, "the page's one stream: the list feed").toHaveBeenCalledTimes(1);

    send({ event: "cursor", data: { project: "cur", seq: 41 } });
    send({ event: "cursor", data: { project: "other", seq: 99 } });
    await vi.advanceTimersByTimeAsync(2000);
    expect(st.reads, "the cursor it read past, or another project's: no read").toBe(1);

    send({ event: "cursor", data: { project: "cur", seq: 42 } });
    await vi.advanceTimersByTimeAsync(1300);
    expect(st.reads, "a record past the cursor: read again").toBe(2);
    send({ event: "cursor", data: { project: "cur", seq: 42 } });
    await vi.advanceTimersByTimeAsync(1300);
    expect(st.reads, "the same seq again: no read").toBe(2);
    expect(feedStream, "still the one stream").toHaveBeenCalledTimes(1);
  });

  it("are read again until a read succeeds", async () => {
    cursor.mockResolvedValue({ seq: 7 });
    const { st } = page("retry");
    await flush();
    st.fail = true;
    send({ event: "cursor", data: { project: "retry", seq: 8 } });
    await vi.advanceTimersByTimeAsync(1300);
    expect(st.reads, "precondition: the record's read, failed").toBe(2);
    st.fail = false;
    await vi.advanceTimersByTimeAsync(3000);
    expect(st.reads, "tried again after the failure").toBe(3);
    await vi.advanceTimersByTimeAsync(600); // still before the page's own refresh at 5 s
    expect(st.reads, "a read that succeeded moved the cursor: no more reads").toBe(3);
  });
});
