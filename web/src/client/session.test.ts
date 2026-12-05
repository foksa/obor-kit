// An agent's session as the client follows it: the stream's events into status and screen with their stale marks, the
// stream read off the wire and opened again, each refusal code's prose, and the writes' call ids.
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, createClient, type StreamEvent } from "./api";
import {
  answerNote, applyEvent, asking, begin, BLOCKED_MS, dismiss, emptySession, emptyWrites, endedLabel, finish, followAgent,
  gone, lost, noteGone, refusalText, restoreWrites, sentTo, setDraft, settle, targetKey, tooLong, type Sent,
  type Session, type Target, type Writes,
} from "./session";
import type { AgentRow } from "./types";

const lead: AgentRow = {
  name: "pj-lead", role: "lead", status: "working",
  can: { screen: true, prompt: true, interrupt: true, resume: false, answer: false, messages: false }, prompt_max: 16384,
};

afterEach(() => vi.unstubAllGlobals());

describe("applyEvent", () => {
  it("a status and a screen are current; an unavailable makes only the read it names stale, until its own event", () => {
    let s = applyEvent(emptySession(), { event: "status", data: lead });
    s = applyEvent(s, { event: "screen", data: { agent: "pj-lead", text: "$ make\nok" } });
    expect(s.row).toEqual(lead);
    expect(s.screen).toBe("$ make\nok");
    expect(s.stale).toEqual({ status: "", screen: "" });

    s = applyEvent(s, { event: "unavailable", data: { code: "disabled", read: "screen", error: "herdr went away" } });
    expect(s.stale).toEqual({ status: "", screen: "herdr went away" });
    expect(s.screen, "the old screen stays shown, marked stale").toBe("$ make\nok");

    s = applyEvent(s, { event: "unavailable", data: { code: "serve_down", read: "status", error: "obor serve is not running" } });
    expect(s.stale).toEqual({ status: "obor serve is not running", screen: "herdr went away" });

    s = applyEvent(s, { event: "status", data: lead });
    expect(s.stale, "a status clears the status's mark only").toEqual({ status: "", screen: "herdr went away" });
    s = applyEvent(s, { event: "screen", data: { agent: "pj-lead", text: "fresh" } });
    expect(s.stale).toEqual({ status: "", screen: "" });
    expect(s.screen).toBe("fresh");
  });
});

// sse is a stream answer of the given events, then its end.
function sse(...events: [string, unknown][]) {
  const text = events.map(([e, d]) => `event: ${e}\ndata: ${JSON.stringify(d)}\n\n`).join("");
  return new Response(new ReadableStream({
    start(c) {
      // split mid-event: a chunk boundary is not an event boundary
      const enc = new TextEncoder();
      c.enqueue(enc.encode(text.slice(0, 17)));
      c.enqueue(enc.encode(text.slice(17)));
      c.close();
    },
  }), { status: 200, headers: { "Content-Type": "text/event-stream" } });
}

describe("followAgent", () => {
  it("reads the stream's events, marks both reads stale when it ends or is refused, and opens it again", async () => {
    const urls: string[] = [];
    let n = 0;
    vi.stubGlobal("fetch", vi.fn(async (url: string) => {
      urls.push(url);
      n++;
      if (n === 1) return sse(["status", lead], ["screen", { agent: "pj-lead", text: "a\nb" }]);
      return new Response(JSON.stringify({ error: "obor serve is not running", code: "serve_down" }), { status: 503 });
    }));
    const seen: Session[] = [];
    const ctl = new AbortController();
    const done = followAgent(createClient(), "my pj", "pj-lead", ctl.signal, (s) => {
      seen.push(s);
      if (seen.length === 4) ctl.abort();
    }, 1);
    await done;
    expect(urls[0]).toBe("/api/v1/agent/stream?project=my%20pj&agent=pj-lead");
    expect(seen[0].row).toEqual(lead);
    expect(seen[1].screen).toBe("a\nb");
    expect(seen[1].stale).toEqual({ status: "", screen: "" });
    expect(seen[2].stale, "the stream ended").toEqual({ status: "the stream ended", screen: "the stream ended" });
    expect(seen[2].screen, "the last screen stays shown").toBe("a\nb");
    expect(seen[3].stale.screen).toBe("obor serve is not running");
    expect(seen[3].refused).toEqual({ code: "serve_down", text: "obor serve is not running for this project." });
    expect(urls.length).toBe(2);
  });
});

describe("refusalText", () => {
  it("words each refusal code for a person; an unknown code or none shows the server's prose", () => {
    expect(refusalText("blocked", "x")).toBe("Waiting at a dialog: answer it in the terminal.");
    expect(refusalText("disabled", "x")).toBe("Web control is off for this project: turn web.control on under Setup → Web.");
    expect(refusalText("worker", "x")).toBe("A lane worker takes no typed prompt: use Resume on its task.");
    expect(refusalText("too_long", "x")).toContain("shorten it");
    expect(refusalText("stopped", "x")).toBe("The agent is not running.");
    expect(refusalText("serve_down", "x")).toBe("obor serve is not running for this project.");
    expect(refusalText("indeterminate", "x")).toContain("Ask again sends the same call");
    expect(refusalText("no_agent", "no lane worker holds T-02")).toBe("No such agent here: no lane worker holds T-02");
    expect(refusalText("", "resume: T-01 is working")).toBe("resume: T-01 is working");
    expect(refusalText("new_code", "its prose")).toBe("its prose");
  });
});

describe("the writes", () => {
  const prompt: Target = { kind: "prompt", agent: "pj-lead" };
  const resume: Target = { kind: "resume", task: "T-01" };
  const interrupt: Target = { kind: "interrupt", agent: "pj-lead" };
  const row = (p: Partial<AgentRow> = {}): AgentRow => ({ ...lead, ...p });
  const answer = (p: Partial<Sent> = {}): Sent => ({
    target: prompt, text: "hi", callId: "call-1", state: "done", reply: "ok", code: "", why: "", at: 1000, ...p,
  });

  it("the writes post their bodies to their v1 routes", async () => {
    const calls: { url: string; body: unknown }[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, body: JSON.parse(String(init.body)) });
      return new Response(JSON.stringify({ reply: "ok" }), { status: 200 });
    }));
    const c = createClient();
    await c.interrupt({ project: "pj", agent: "pj-l1", call_id: "a" });
    await c.resume({ project: "pj", task: "T-01", text: "go on", call_id: "b" });
    expect(calls).toEqual([
      { url: "/api/v1/agent/interrupt", body: { project: "pj", agent: "pj-l1", call_id: "a" } },
      { url: "/api/v1/task/resume", body: { project: "pj", task: "T-01", text: "go on", call_id: "b" } },
    ]);
  });

  it("an ApiError carries the refusal's status and code", async () => {
    vi.stubGlobal("fetch", vi.fn(async () =>
      new Response(JSON.stringify({ error: "no such agent: x", code: "no_agent" }), { status: 404 })));
    const err = await createClient().agents("pj").catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect([err.status, err.code, err.message, err.network]).toEqual([404, "no_agent", "no such agent: x", false]);
  });

  // One test per row of docs/ui/agent-control.md's outcomes table: when its outcome goes away (the "Shown" texts
  // stay the page's).
  it("pending: serve's answer settles it; meanwhile it never goes", () => {
    const w = begin(emptyWrites(), prompt, "hi", "call-1");
    expect(sentTo(w, prompt)).toMatchObject({ state: "pending", at: 0 });
    expect(gone(sentTo(w, prompt)!, row(), "", 1000 + 60_000)).toBe(false);
    const done = finish(w, prompt, "call-1", { state: "done", reply: "ok", code: "", why: "" });
    expect(sentTo(done, prompt)?.state).toBe("done");
  });

  it("done: it goes when the status turns to working, or after 10 s", () => {
    const s = answer();
    expect(gone(s, row({ status: "idle" }), "", 1000 + 9_999)).toBe(false);
    expect(gone(s, row({ status: "working" }), "", 1000)).toBe(true);
    expect(gone(s, row({ status: "idle" }), "", 1000 + 10_000)).toBe(true);
  });

  it("indeterminate: it stays, asks again for 30 s, then waits for the owner", () => {
    const s = answer({ state: "indeterminate", reply: "", at: 1000 });
    expect(gone(s, row({ status: "working" }), "", 1000 + 60_000), "never auto-dropped").toBe(false);
    expect(asking(s, 1000 + 4_999)).toBe(true);
    expect(asking(s, 1000 + 30_000)).toBe(false);
  });

  it("refused stopped or not_identified: it goes when a status with a pane comes back", () => {
    for (const code of ["stopped", "not_identified"]) {
      const s = answer({ state: "refused", code });
      expect(gone(s, row({ status: "stopped" }), "", 1000)).toBe(false);
      expect(gone(s, row({ status: undefined }), "", 1000)).toBe(false);
      expect(gone(s, row({ status: "idle" }), "", 1000)).toBe(true);
    }
  });

  it("refused disabled: it goes when the row's can turns on", () => {
    const s = answer({ state: "refused", code: "disabled" });
    const off = row({ can: { ...lead.can, prompt: false, interrupt: false, resume: false } });
    expect(gone(s, off, "", 1000)).toBe(false);
    expect(gone(s, row(), "", 1000)).toBe(true);
  });

  it("refused serve_down: it goes when serve answers again", () => {
    const s = answer({ state: "refused", code: "serve_down" });
    expect(gone(s, row(), "obor serve is not running", 1000)).toBe(false);
    expect(gone(s, row(), "", 1000)).toBe(true);
  });

  it("too_long: shown while typing, never sent", () => {
    expect(tooLong("abcd", 3)).toBe(true);
    expect(tooLong("abc", 3)).toBe(false);
    expect(tooLong("anything", 0)).toBe(false);
  });

  it("refused worker, integrator or no_agent: only Dismiss clears it", () => {
    for (const code of ["worker", "integrator", "no_agent"]) {
      const s = answer({ state: "refused", code });
      const w = { ...emptyWrites(), sent: { [targetKey(prompt)]: s } };
      expect(gone(s, row({ status: "working" }), "", 1000 + 60_000)).toBe(false);
      expect(settle(w, row({ status: "working" }), "", 1000 + 60_000)).toBe(w);
      expect(dismiss(w, prompt).sent).toEqual({});
    }
  });

  it("interrupt: its done line goes on the next status, or after 10 s", () => {
    const s = answer({ target: interrupt, at: 10_000 });
    expect(gone(s, row({ status: "idle", since: 9 }), "", 10_000)).toBe(false);
    expect(gone(s, row({ status: "idle", since: 11 }), "", 10_000)).toBe(true);
    expect(gone(s, row({ status: "idle", since: 9 }), "", 20_000)).toBe(true);
  });

  it("an answer key: its line waits for the next status or screen", () => {
    expect(answerNote(["1"])).toBe("Pressed 1 · waiting for the screen");
    expect(noteGone(1000, 1000)).toBe(false);
    expect(noteGone(1000, 1001)).toBe(true);
  });
});

// A blocked refusal's one rule, as the page drives it: each step is a stream event folded into the session (or the
// stream lost, or the row and the status staleness given as such), then settle with the session's row and status
// staleness at the refusal's time plus dt; after each step agent A's send is kept, kept and marked blockedSeen, or
// gone. The store also holds blocked refusals for other targets (another agent, a task): no step changes them.
describe("settle: a blocked refusal", () => {
  const A: Target = { kind: "prompt", agent: "pj-lead" };
  const B: Target = { kind: "prompt", agent: "pj-other" };
  const T: Target = { kind: "resume", task: "T-01" };
  const AT = 1000;
  const W = BLOCKED_MS;
  const refusal = (target: Target, p: Partial<Sent> = {}): Sent => ({
    target, text: "hi", callId: targetKey(target), state: "refused", reply: "", code: "blocked",
    why: refusalText("blocked", ""), at: AT, ...p,
  });
  const status = (st: string): StreamEvent => ({ event: "status", data: { ...lead, status: st } });
  const screen: StreamEvent = { event: "screen", data: { agent: "pj-lead", text: "$ dialog" } };
  const down: StreamEvent = { event: "unavailable", data: { code: "serve_down", read: "status", error: "obor serve is not running" } };
  type Given = { row: AgentRow | null; stale: string };
  type Step = [StreamEvent | "lost" | Given, number, "kept" | "seen" | "gone"];

  it.each<[string, Partial<Sent>, Step[]]>([
    ["refusal, status fresh, row working, < BLOCKED_MS: kept", {}, [[status("working"), W - 1, "kept"]]],
    ["refusal, status fresh, row working, ≥ BLOCKED_MS, never blocked: gone", {}, [[status("working"), W, "gone"]]],
    ["refusal, status unavailable, ≥ BLOCKED_MS, a screen event: kept", {},
      [[status("working"), 0, "kept"], [down, 1, "kept"], [screen, W, "kept"], [screen, 10 * W, "kept"]]],
    ["refusal, no row, ≥ BLOCKED_MS: kept", {}, [[screen, W, "kept"], [down, 10 * W, "kept"]]],
    ["refusal, fresh blocked row: kept, blocked seen", {}, [[status("blocked"), 0, "seen"]]],
    ["blocked seen, fresh blocked row again: kept", { blockedSeen: true }, [[status("blocked"), W, "seen"], [status("blocked"), 10 * W, "seen"]]],
    ["blocked seen, fresh non-blocked row (any time): gone", { blockedSeen: true }, [[status("idle"), 1, "gone"]]],
    ["blocked seen, status unavailable, non-blocked retained row: kept", { blockedSeen: true },
      [[{ row: { ...lead, status: "working" }, stale: "obor serve is not running" }, 10 * W, "seen"]]],
    ["stream reconnect (unavailable then fresh working, ≥ BLOCKED_MS): gone only at the fresh event", {},
      [[status("working"), 0, "kept"], ["lost", W, "kept"], [screen, W + 1, "kept"], [status("working"), W + 2, "gone"]]],
    ["refusal for agent A, sends for other targets in the store: only A's send changes", {},
      [[status("blocked"), 0, "seen"], [status("working"), 1, "gone"]]],
  ])("%s", (_, p, steps) => {
    const others = { [targetKey(B)]: refusal(B), [targetKey(T)]: refusal(T) };
    let w: Writes = { ...emptyWrites(), sent: { [targetKey(A)]: refusal(A, p), ...others } };
    let s = emptySession();
    expect(sentTo(w, A)?.blockedSeen ?? false, "precondition").toBe(p.blockedSeen ?? false);
    for (const [ev, dt, want] of steps) {
      if (ev === "lost") s = lost(s, "the stream ended");
      else if ("event" in ev) s = applyEvent(s, ev);
      const given: Given = ev === "lost" || "event" in ev ? { row: s.row, stale: s.stale.status } : ev;
      w = settle(w, given.row, given.stale, AT + dt);
      const a = sentTo(w, A);
      if (want === "gone") expect(a, `step at +${dt}`).toBeNull();
      else expect(a?.blockedSeen ?? false, `step at +${dt}`).toBe(want === "seen");
      expect(sentTo(w, B), "another agent's refusal unchanged").toBe(others[targetKey(B)]);
      expect(sentTo(w, T), "a task's refusal unchanged").toBe(others[targetKey(T)]);
    }
  });

  it("restores blockedSeen with the send", () => {
    const w = restoreWrites({ sent: { a: refusal(A, { blockedSeen: true }), b: refusal(B) } });
    expect(sentTo(w, A)?.blockedSeen).toBe(true);
    expect(sentTo(w, B)?.blockedSeen).toBeUndefined();
  });
});

describe("settle", () => {
  const prompt: Target = { kind: "prompt", agent: "pj-lead" };
  const resume: Target = { kind: "resume", task: "T-01" };
  const interrupt: Target = { kind: "interrupt", agent: "pj-lead" };
  const row: AgentRow = { ...lead, status: "idle" };
  const done = { state: "done", reply: "ok", code: "", why: "" } as const;

  it("drops the outcomes whose cause ended, keeps a done one once in the settled list, and leaves the rest", () => {
    let w = begin(emptyWrites(), prompt, "hi", "p");
    w = finish(w, prompt, "p", done, 1000);
    w = begin(w, resume, "go on", "r");
    w = finish(w, resume, "r", { state: "refused", code: "worker", reply: "", why: "no" }, 1000);
    w = begin(w, interrupt, "", "i");
    w = finish(w, interrupt, "i", { state: "indeterminate", reply: "", code: "", why: "no answer" }, 1000);

    const out = settle(w, row, "", 1000 + 10_000);
    expect(sentTo(out, prompt), "done: gone").toBeNull();
    expect(out.settled.map((s) => s.callId)).toEqual(["p"]);
    expect(sentTo(out, resume)?.code, "worker: only Dismiss").toBe("worker");
    expect(sentTo(out, interrupt)?.state, "indeterminate: not settled").toBe("indeterminate");
    expect(settle(out, row, "", 1000 + 20_000).settled, "not listed twice").toHaveLength(1);
  });
});

describe("restoreWrites", () => {
  const prompt: Target = { kind: "prompt", agent: "pj-lead" };
  const resume: Target = { kind: "resume", task: "T-01" };

  it("keeps drafts and settled sends, and a send saved pending comes back indeterminate", () => {
    const w = restoreWrites({
      drafts: { "prompt pj-lead": { target: prompt, text: "unsent" } },
      sent: {
        "resume T-01": { target: resume, text: "go on", callId: "r", state: "pending", reply: "", code: "", why: "", at: 0 },
      },
      settled: [
        { target: prompt, text: "hi", callId: "p", state: "done", reply: "ok", code: "", why: "", at: 5 },
      ],
    });
    expect(w.drafts["prompt pj-lead"].text).toBe("unsent");
    expect(sentTo(w, resume)).toMatchObject({ state: "indeterminate", callId: "r", text: "go on" });
    expect(w.settled.map((s) => s.callId)).toEqual(["p"]);
  });

  it("a value that is not saved writes is an empty set", () => {
    expect(restoreWrites(null)).toEqual(emptyWrites());
    expect(restoreWrites({ drafts: 3, sent: [], settled: "x" })).toEqual(emptyWrites());
  });
});

describe("endedLabel", () => {
  const resume: Target = { kind: "resume", task: "T-01" };

  it("an unedited draft that went is not shown; any other reads neutrally", () => {
    const done = { state: "done", reply: "ok", code: "", why: "" } as const;
    const w = finish(begin(emptyWrites(), resume, "go on", "r"), resume, "r", done, 1);
    expect(endedLabel(w, { target: resume, text: "go on" })).toBe("");
    const edited = setDraft(w, resume, "after the end");
    expect(endedLabel(edited, { target: resume, text: "after the end" })).toBe("Draft for T-01, which ended");
    const refused = finish(begin(emptyWrites(), resume, "go on", "r"), resume, "r",
      { state: "refused", code: "worker", reply: "", why: "no" }, 1);
    expect(endedLabel(refused, { target: resume, text: "go on" })).toBe("Draft for T-01, which ended");
    expect(endedLabel(emptyWrites(), { target: resume, text: "go on" })).toBe("Draft for T-01, which ended");
  });
});

