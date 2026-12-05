// The writes above the page: one set per project (a switch of agent keeps both agents' drafts), the sessionStorage
// mirror (a restored pending send comes back indeterminate), a tab without storage, and the bounded re-ask.
import { afterEach, describe, expect, it, vi } from "vitest";
import { begin, draftOf, emptyWrites, finish, sentTo, setDraft, type Sent, type Target, type Writes } from "../client/session";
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
const row: AgentRow = {
  name: "pj-lead", role: "lead", status: "idle",
  can: { screen: true, prompt: true, interrupt: true, resume: false, answer: false, messages: false },
};

describe("PageWrites", () => {
  it("holds one set per project: switching agents keeps both agents' drafts", () => {
    const lead = prompt("pj-lead");
    const worker = prompt("pj-worker");
    const task = resume("T-01");
    const page = pageWrites("pj-switch");
    page.writes = setDraft(page.writes, lead, "for the lead");
    page.writes = setDraft(page.writes, worker, "for the worker");
    page.writes = begin(page.writes, task, "go on", "r");
    page.writes = finish(page.writes, task, "r", { state: "indeterminate", reply: "", code: "", why: "no answer" }, 1000);

    expect(pageWrites("pj-switch"), "one set per project").toBe(page);
    expect(draftOf(page.writes, lead)).toBe("for the lead");
    expect(draftOf(page.writes, worker)).toBe("for the worker");
    expect(sentTo(page.writes, task)?.state, "an unresolved send stays").toBe("indeterminate");
    page.stop();
  });

  it("mirrors the writes to this tab's storage: drafts kept, a saved pending send comes back indeterminate", async () => {
    vi.useFakeTimers();
    const storage = new FakeStorage();
    vi.stubGlobal("sessionStorage", storage);
    const lead = prompt("pj-lead");
    const task = resume("T-01");
    const saved: Writes = {
      drafts: { ["prompt pj-lead"]: { target: lead, text: "kept" } },
      sent: {
        ["resume T-01"]: {
          target: task, text: "go on", callId: "r", state: "pending", reply: "", code: "", why: "", at: 0,
        },
      },
      settled: [],
    };
    storage.setItem(writesKey("pj-restore"), JSON.stringify(saved));

    const write = vi.fn(async () => ({ reply: "ok" }));
    const page = new PageWrites("pj-restore", write);
    page.load();
    expect(draftOf(page.writes, lead)).toBe("kept");
    expect(sentTo(page.writes, task)).toMatchObject({ state: "indeterminate", callId: "r", text: "go on" });
    page.writes = setDraft(page.writes, lead, "kept, edited");
    await vi.advanceTimersByTimeAsync(60_000);
    expect(write, "a restored send waits for the owner").not.toHaveBeenCalled();
    page.stop();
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
    page.stop();

    vi.stubGlobal("sessionStorage", undefined);
    const none = new PageWrites("pj-none");
    expect(() => none.load()).not.toThrow();
    expect(() => (none.writes = setDraft(none.writes, prompt("b"), "there"))).not.toThrow();
    expect(draftOf(none.writes, prompt("b"))).toBe("there");
    none.stop();
  });

  it("asks an indeterminate send again with the same call id every 5 s for 30 s, then waits", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(1000);
    const calls: { t: Target; text: string; id: string }[] = [];
    const write = vi.fn(async (t: Target, text: string, id: string) => {
      calls.push({ t, text, id });
      throw new TypeError("Failed to fetch");
    });
    const page = new PageWrites("pj-reask", write);
    const lead = prompt("pj-lead");
    const sent: Sent = {
      target: lead, text: "hi", callId: "call-1", state: "indeterminate", reply: "", code: "", why: "no answer", at: 1000,
    };
    page.writes = { ...emptyWrites(), sent: { ["prompt pj-lead"]: sent } };

    await vi.advanceTimersByTimeAsync(5_000);
    expect(calls).toHaveLength(1);
    expect(calls[0]).toMatchObject({ text: "hi", id: "call-1" });
    await vi.advanceTimersByTimeAsync(25_000); // 30 s in: the last ask
    expect(calls).toHaveLength(6);
    expect(calls.every((c) => c.id === "call-1")).toBe(true);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(calls, "stopped after 30 s").toHaveLength(6);
    expect(sentTo(page.writes, lead)?.state).toBe("indeterminate");
    page.stop();
  });

  it("settles a done send into the list and stops its re-ask", () => {
    const page = new PageWrites("pj-settle");
    const lead = prompt("pj-lead");
    const sent: Sent = {
      target: lead, text: "hi", callId: "call-1", state: "done", reply: "ok", code: "", why: "", at: 1000,
    };
    page.writes = { ...emptyWrites(), sent: { ["prompt pj-lead"]: sent } };
    page.settle(row, "", 1000 + 10_000);
    expect(sentTo(page.writes, lead)).toBeNull();
    expect(page.writes.settled.map((s) => s.callId)).toEqual(["call-1"]);
    page.stop();
  });
});
