// The writes above the page: one set per project for the tab's life (a switch of agent keeps both agents' drafts and
// the re-asks), the sessionStorage mirror (a restored unresolved send waits for the owner, the newest target comes
// back), a tab without storage, and the store's own scheduler on fake timers: the bounded re-ask from the first
// indeterminate answer, and the done line and the blocked refusal going at their deadlines with no further event. An
// agent's evidence is fresh only while a page subscribes to it: the last unsubscribe keeps its late blocked refusal.
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../client/api";
import { refusalText } from "../client/session";
import {
  BLOCKED_MS, DONE_MS, REASK_FOR_MS, begin, draftOf, finish, sendWrite, sentTo, setDraft, type Target, type Writes,
} from "./writes";
import type { AgentRow } from "../client/types";
import { PageWrites, pageWrites, writesKey } from "./writes.svelte";

class FakeStorage {
  #m = new Map<string, string>();
  get length() { return this.#m.size; }
  clear() { this.#m.clear(); }
  getItem(k: string) { return this.#m.get(k) ?? null; }
  key(i: number) { return [...this.#m.keys()][i] ?? null; }
  removeItem(k: string) { this.#m.delete(k); }
  setItem(k: string, v: string) { this.#m.set(k, v); }
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const prompt = (agent: string): Target => ({ kind: "prompt", agent });
const resume = (task: string): Target => ({ kind: "resume", task });
const lead = prompt("pj-lead");
const rowOf = (status: string): AgentRow => ({
  name: "pj-lead", role: "lead", status,
  can: { screen: true, prompt: true, interrupt: true, resume: false, answer: false, start: false, messages: false },
});
const offline = () => Promise.reject(new TypeError("Failed to fetch"));

// send is one console send through the store, as the slot makes it.
const send = (page: PageWrites, t: Target, text: string, id: string) =>
  sendWrite(() => page.writes, (w) => (page.writes = w), page.write, t, text, id);

// held is a write answer the test releases.
function held() {
  let release!: (e: Error) => void;
  const p = new Promise<never>((_, reject) => (release = reject));
  return { p, release };
}

describe("PageWrites", () => {
  it("holds one set per project: switching agents keeps both agents' drafts", () => {
    const worker = prompt("pj-worker");
    const task = resume("T-01");
    const page = pageWrites("pj-switch");
    page.writes = setDraft(page.writes, lead, "for the lead");
    page.writes = setDraft(page.writes, worker, "for the worker");
    page.writes = begin(page.writes, task, "go on", "r");
    page.writes = finish(page.writes, task, "r", { state: "indeterminate", reply: "", code: "", why: "no answer" }, 0);

    expect(pageWrites("pj-switch"), "one set per project").toBe(page);
    expect(draftOf(page.writes, lead)).toBe("for the lead");
    expect(draftOf(page.writes, worker)).toBe("for the worker");
    expect(sentTo(page.writes, task)?.state, "an unresolved send stays").toBe("indeterminate");
  });

  it("mirrors the writes and the newest target to this tab's storage: drafts kept, a saved pending send comes back indeterminate", () => {
    const storage = new FakeStorage();
    vi.stubGlobal("sessionStorage", storage);
    const task = resume("T-01");
    const saved: Writes = {
      drafts: { ["prompt pj-lead"]: { target: lead, text: "kept" } },
      sent: {
        ["resume T-01"]: { target: task, text: "go on", callId: "r", state: "pending", reply: "", code: "", why: "", at: 0 },
      },
      settled: [],
      last: "resume T-01",
    };
    storage.setItem(writesKey("pj-restore"), JSON.stringify(saved));

    const page = new PageWrites("pj-restore", vi.fn(offline));
    page.load();
    expect(draftOf(page.writes, lead)).toBe("kept");
    expect(sentTo(page.writes, task)).toMatchObject({ state: "indeterminate", callId: "r", text: "go on" });
    expect(page.writes.last).toBe("resume T-01");
    page.writes = setDraft(page.writes, lead, "kept, edited");
    expect(JSON.parse(storage.getItem(writesKey("pj-restore"))!)).toMatchObject({
      drafts: { "prompt pj-lead": { text: "kept, edited" } }, last: "resume T-01",
    });
  });

  it("restored indeterminate after a reload: waits for the owner, no automatic ask", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(100_000);
    const storage = new FakeStorage();
    vi.stubGlobal("sessionStorage", storage);
    const saved: Writes = {
      drafts: {},
      sent: { ["prompt pj-lead"]: { target: lead, text: "hi", callId: "c", state: "indeterminate", reply: "", code: "", why: "", at: 99_000 } },
      settled: [],
    };
    storage.setItem(writesKey("pj-reload"), JSON.stringify(saved));
    const write = vi.fn(offline);
    const page = new PageWrites("pj-reload", write);
    page.load();
    expect(sentTo(page.writes, lead)?.state, "precondition: restored").toBe("indeterminate");
    page.writes = setDraft(page.writes, lead, "edited");
    await vi.advanceTimersByTimeAsync(60_000);
    expect(write, "it waits for the owner").not.toHaveBeenCalled();
  });

  it("works where storage throws, and where there is none", () => {
    vi.stubGlobal("sessionStorage", {
      getItem() { throw new Error("denied"); },
      setItem() { throw new Error("denied"); },
    } as unknown as Storage);
    const page = new PageWrites("pj-throw");
    expect(() => page.load()).not.toThrow();
    expect(() => (page.writes = setDraft(page.writes, prompt("a"), "hi"))).not.toThrow();
    expect(draftOf(page.writes, prompt("a"))).toBe("hi");

    vi.stubGlobal("sessionStorage", undefined);
    const none = new PageWrites("pj-none");
    expect(() => none.load()).not.toThrow();
    expect(() => (none.writes = setDraft(none.writes, prompt("b"), "there"))).not.toThrow();
    expect(draftOf(none.writes, prompt("b"))).toBe("there");
  });
});

describe("PageWrites: the re-ask", () => {
  it("an indeterminate send, the page switched away, an answer in flight: applied, and re-asks continue to the window's end", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const first = held();
    const calls: string[] = [];
    let n = 0;
    const write = vi.fn((_t: Target, _text: string, id: string) => {
      calls.push(id);
      n++;
      return n === 2 ? first.p : offline();
    });
    const page = new PageWrites("pj-ask-switch", write);
    await send(page, lead, "hi", "call-1");
    expect(sentTo(page.writes, lead)).toMatchObject({ state: "indeterminate", at: 1000, why: "Failed to fetch" });

    await vi.advanceTimersByTimeAsync(5_000);
    expect(calls, "the first re-ask is on its way").toHaveLength(2);
    // the page is destroyed and another agent's opens: nothing stops the store
    await vi.advanceTimersByTimeAsync(2_000);
    first.release(new ApiError("no answer in 30s", 504, "indeterminate"));
    await vi.advanceTimersByTimeAsync(0);
    expect(sentTo(page.writes, lead), "its answer is applied, the window kept").toMatchObject({
      state: "indeterminate", at: 1000, why: refusalText("indeterminate", ""),
    });

    await vi.advanceTimersByTimeAsync(REASK_FOR_MS - 7_000); // 30 s after the first indeterminate answer
    expect(calls, "asked at 5, 10, 15, 20, 25 and 30 s").toHaveLength(7);
    expect(calls.every((c) => c === "call-1"), "always its own call id").toBe(true);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(calls, "the window is over").toHaveLength(7);
  });

  it("an indeterminate send whose window is over, its draft edited: no new request; it waits for the owner", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const write = vi.fn(offline);
    const page = new PageWrites("pj-ask-over", write);
    await send(page, lead, "hi", "call-1");
    await vi.advanceTimersByTimeAsync(REASK_FOR_MS + 5_000);
    const asked = write.mock.calls.length;
    expect(asked, "precondition: the window asked").toBe(7);
    page.writes = setDraft(page.writes, lead, "hi, edited");
    page.writes = setDraft(page.writes, prompt("pj-other"), "another write");
    await vi.advanceTimersByTimeAsync(60_000);
    expect(write.mock.calls.length, "no new request").toBe(asked);
    expect(sentTo(page.writes, lead)?.state).toBe("indeterminate");
  });

  it("Ask again after the window opens one new window from now", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const write = vi.fn((_t: Target, _text: string, _id: string) => offline());
    const page = new PageWrites("pj-ask-again", write);
    await send(page, lead, "hi", "call-1");
    await vi.advanceTimersByTimeAsync(REASK_FOR_MS + 10_000);
    expect(write.mock.calls.length, "precondition: the first window asked").toBe(7);

    const again = Date.now();
    await send(page, lead, "hi", "call-1"); // Ask again: the same call
    expect(write.mock.calls.length).toBe(8);
    expect(sentTo(page.writes, lead)?.at, "the new window starts now").toBe(again);
    await vi.advanceTimersByTimeAsync(REASK_FOR_MS);
    expect(write.mock.calls.length, "one new window: six more asks").toBe(14);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(write.mock.calls.length, "then it waits again").toBe(14);
    expect(write.mock.calls.every((c) => c[2] === "call-1")).toBe(true);
  });
});

describe("PageWrites: the deadlines", () => {
  it("a done send with no further stream event goes at DONE_MS by the store's timer, and stays in the settled list", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-quiet", vi.fn(async () => ({ reply: "PROMPTED pj-lead" })));
    page.subscribe("pj-lead");
    page.observe("pj-lead", rowOf("idle"), "");
    await send(page, lead, "hi", "call-1");
    expect(sentTo(page.writes, lead)?.state, "precondition: done").toBe("done");
    expect(page.writes.settled.map((s) => s.callId), "listed when done").toEqual(["call-1"]);
    await vi.advanceTimersByTimeAsync(DONE_MS - 1);
    expect(sentTo(page.writes, lead), "kept until its deadline").not.toBeNull();
    await vi.advanceTimersByTimeAsync(1);
    expect(sentTo(page.writes, lead), "gone at DONE_MS").toBeNull();
    expect(page.writes.settled.map((s) => s.callId)).toEqual(["call-1"]);
  });

  it("a blocked refusal, its agent's fresh row steady working, no event: gone at BLOCKED_MS", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-steady", vi.fn(() => Promise.reject(new ApiError("pj-lead is blocked", 409, "blocked"))));
    page.subscribe("pj-lead");
    page.observe("pj-lead", rowOf("working"), "");
    await send(page, lead, "hi", "call-1");
    expect(sentTo(page.writes, lead)?.code, "precondition: refused blocked").toBe("blocked");
    await vi.advanceTimersByTimeAsync(BLOCKED_MS - 1);
    expect(sentTo(page.writes, lead), "kept within the window").not.toBeNull();
    await vi.advanceTimersByTimeAsync(1);
    expect(sentTo(page.writes, lead), "gone at BLOCKED_MS").toBeNull();
  });

  it("a blocked refusal whose agent's status read went stale stays past BLOCKED_MS, and goes on the next fresh read", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-stale", vi.fn(() => Promise.reject(new ApiError("pj-lead is blocked", 409, "blocked"))));
    page.subscribe("pj-lead");
    const working = rowOf("working");
    page.observe("pj-lead", working, "");
    await send(page, lead, "hi", "call-1");
    page.observe("pj-lead", working, "the stream ended");
    await vi.advanceTimersByTimeAsync(BLOCKED_MS * 4);
    expect(sentTo(page.writes, lead), "a cached row settles nothing").not.toBeNull();
    page.observe("pj-lead", rowOf("working"), "");
    expect(sentTo(page.writes, lead), "a fresh read drops it").toBeNull();
  });
});

describe("PageWrites: a subscription", () => {
  it("a blocked refusal arriving after its agent's page is gone keeps at BLOCKED_MS: nobody reads its last working row", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-gone", vi.fn(() => Promise.reject(new ApiError("pj-lead is blocked", 409, "blocked"))));
    page.subscribe("pj-lead");
    page.observe("pj-lead", rowOf("working"), "");
    page.unsubscribe("pj-lead"); // the page is destroyed: its stream aborted, its evidence no page's
    await send(page, lead, "hi", "call-1"); // the refusal arrives after the page is gone
    expect(sentTo(page.writes, lead)?.code, "precondition: refused blocked").toBe("blocked");
    await vi.advanceTimersByTimeAsync(BLOCKED_MS * 2);
    expect(sentTo(page.writes, lead), "a row no page observes settles nothing").not.toBeNull();
  });

  it("a fresh working row from a new subscription settles the kept refusal by the rule", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-back", vi.fn(() => Promise.reject(new ApiError("pj-lead is blocked", 409, "blocked"))));
    page.subscribe("pj-lead");
    page.observe("pj-lead", rowOf("working"), "");
    page.unsubscribe("pj-lead");
    await send(page, lead, "hi", "call-1");
    await vi.advanceTimersByTimeAsync(BLOCKED_MS * 2);
    expect(sentTo(page.writes, lead), "precondition: kept while unobserved").not.toBeNull();
    page.subscribe("pj-lead");
    page.observe("pj-lead", rowOf("working"), "");
    expect(sentTo(page.writes, lead), "a fresh read drops it at the window").toBeNull();
  });

  it("a remount before the old page's unsubscribe keeps the agent fresh: the later unsubscribe is the one that stales", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-remount", vi.fn(() => Promise.reject(new ApiError("pj-lead is blocked", 409, "blocked"))));
    page.subscribe("pj-lead"); // the page that is being replaced
    page.observe("pj-lead", rowOf("working"), "");
    await send(page, lead, "hi", "call-1");
    page.subscribe("pj-lead"); // the new page is mounted before the old one's destroy
    page.unsubscribe("pj-lead"); // the old page's destroy leaves one subscriber
    await vi.advanceTimersByTimeAsync(BLOCKED_MS);
    expect(sentTo(page.writes, lead), "still observed: the rule drops it at the window").toBeNull();
  });

  it("a done line goes at DONE_MS with no page subscribed: the clock needs no agent state", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const page = new PageWrites("pj-done-gone", vi.fn(async () => ({ reply: "PROMPTED pj-lead" })));
    page.subscribe("pj-lead");
    page.observe("pj-lead", rowOf("idle"), "");
    await send(page, lead, "hi", "call-1");
    page.unsubscribe("pj-lead");
    await vi.advanceTimersByTimeAsync(DONE_MS - 1);
    expect(sentTo(page.writes, lead), "kept until its deadline").not.toBeNull();
    await vi.advanceTimersByTimeAsync(1);
    expect(sentTo(page.writes, lead), "gone at DONE_MS").toBeNull();
  });
});
