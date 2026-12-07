// The page's writes as rules: their v1 routes and call ids, drafts and sends by target, the outcomes that settle on the
// status read, the store's deadlines, the one send the status line shows, and the writes restored from storage.
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, createClient, type StreamEvent } from "../client/api";
import { applyEvent, emptySession, lost, refusalText, statusStale } from "../client/session";
import type { AgentRow } from "../client/types";
import {
  answerDraftLabel, answerDraftOf, asking, begin, BLOCKED_MS, dismiss, DONE_MS, emptyWrites, endedLabel, finish, gone,
  nextAsk, nextDeadline, noEvidence, observe, restoreWrites, sendWrite, sentTo, setDraft, settle, shownSend, targetKey,
  tooLong, writeTo, type Evidence, type Sent, type Target, type Writes,
} from "./writes";

const lead: AgentRow = {
  name: "pj-lead", role: "lead", status: "working",
  can: { screen: true, prompt: true, interrupt: true, resume: false, answer: false, start: false, messages: false }, prompt_max: 16384,
};

afterEach(() => vi.unstubAllGlobals());

describe("the writes", () => {
  const prompt: Target = { kind: "prompt", agent: "pj-lead" };
  const resume: Target = { kind: "resume", task: "T-01" };
  const interrupt: Target = { kind: "interrupt", agent: "pj-lead" };
  const row = (p: Partial<AgentRow> = {}): AgentRow => ({ ...lead, ...p });
  // ev is the evidence of r read fresh at time at (ms), after the sends' answers at 1000 unless said
  const ev = (r: AgentRow, at = 1000): Evidence => observe(noEvidence(), r.name, r, "", at);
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
    expect(gone(sentTo(w, prompt)!, ev(row()), 1000 + 60_000)).toBe(false);
    const done = finish(w, prompt, "call-1", { state: "done", reply: "ok", code: "", why: "" });
    expect(sentTo(done, prompt)?.state).toBe("done");
  });

  it("done: it goes when the status turns to working, or after 10 s", () => {
    const s = answer();
    expect(gone(s, ev(row({ status: "idle" })), 1000 + 9_999)).toBe(false);
    expect(gone(s, ev(row({ status: "working" })), 1000)).toBe(true);
    expect(gone(s, ev(row({ status: "working" }), 999), 1000), "a working row read before the answer").toBe(false);
    expect(gone(s, ev(row({ status: "idle" })), 1000 + 10_000)).toBe(true);
    expect(gone(s, noEvidence(), 1000 + 10_000), "no row at all: the clock alone").toBe(true);
  });

  it("indeterminate: it stays, asks again for 30 s, then waits for the owner", () => {
    const s = answer({ state: "indeterminate", reply: "", at: 1000 });
    expect(gone(s, ev(row({ status: "working" })), 1000 + 60_000), "never auto-dropped").toBe(false);
    expect(asking(s, 1000 + 4_999)).toBe(true);
    expect(asking(s, 1000 + 30_000)).toBe(false);
  });

  it("refused stopped or not_identified: it goes when a status with a pane comes back", () => {
    for (const code of ["stopped", "not_identified"]) {
      const s = answer({ state: "refused", code });
      expect(gone(s, ev(row({ status: "stopped" })), 1000)).toBe(false);
      expect(gone(s, ev(row({ status: undefined })), 1000)).toBe(false);
      expect(gone(s, ev(row({ status: "idle" })), 1000)).toBe(true);
    }
  });

  it("refused disabled: it goes when the row's can turns on, any verb (the integrator's answer alone too)", () => {
    const s = answer({ state: "refused", code: "disabled" });
    const off = row({ can: { ...lead.can, prompt: false, interrupt: false, resume: false } });
    expect(gone(s, ev(off), 1000)).toBe(false);
    expect(gone(s, ev(row()), 1000)).toBe(true);
    expect(gone(s, ev(row({ can: { ...off.can, answer: true } })), 1000), "answer alone").toBe(true);
  });

  it("refused serve_down: it goes when serve answers again", () => {
    const s = answer({ state: "refused", code: "serve_down" });
    expect(gone(s, observe(noEvidence(), "pj-lead", row(), "obor serve is not running", 1000), 1000)).toBe(false);
    expect(gone(s, ev(row(), 999), 1000), "a fresh status read before the refusal").toBe(false);
    expect(gone(s, ev(row()), 1000)).toBe(true);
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
      expect(gone(s, ev(row({ status: "working" })), 1000 + 60_000)).toBe(false);
      expect(settle(w, ev(row({ status: "working" })), 1000 + 60_000)).toBe(w);
      expect(dismiss(w, prompt).sent).toEqual({});
    }
  });

  it("interrupt: its done line goes on the next status, or after 10 s", () => {
    const s = answer({ target: interrupt, at: 10_000 });
    expect(gone(s, ev(row({ status: "idle", since: 9 })), 10_000)).toBe(false);
    expect(gone(s, ev(row({ status: "idle", since: 11 })), 10_000)).toBe(true);
    expect(gone(s, ev(row({ status: "idle", since: 9 })), 20_000)).toBe(true);
  });
});

// A blocked refusal's one rule, as the store takes it: each step is a stream event folded into the session (or the
// stream lost, or the row and the status staleness given as such), observed as A's evidence at the refusal's time plus
// dt, then settle on that evidence then; after each step agent A's send is kept, kept and marked blockedSeen, or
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
    ["tab hidden past the grace (stale idle row, the pre-dialog one), refusal after it, ≥ BLOCKED_MS: kept until a fresh status", {},
      [[status("idle"), 0, "kept"], [{ row: { ...lead, status: "idle" }, stale: "the page is hidden" }, W + 1, "kept"],
        [status("idle"), W + 2, "gone"]]],
    ["refusal for agent A, sends for other targets in the store: only A's send changes", {},
      [[status("blocked"), 0, "seen"], [status("working"), 1, "gone"]]],
  ])("%s", (_, p, steps) => {
    const others = { [targetKey(B)]: refusal(B), [targetKey(T)]: refusal(T) };
    let w: Writes = { ...emptyWrites(), sent: { [targetKey(A)]: refusal(A, p), ...others } };
    let s = emptySession();
    let ev = noEvidence();
    expect(sentTo(w, A)?.blockedSeen ?? false, "precondition").toBe(p.blockedSeen ?? false);
    for (const [e, dt, want] of steps) {
      if (e === "lost") s = lost(s, "the stream ended", "", AT + dt);
      else if ("event" in e) s = applyEvent(s, e, AT + dt);
      const given: Given = e === "lost" || "event" in e ? { row: s.row, stale: statusStale(s) } : e;
      ev = observe(ev, "pj-lead", given.row, given.stale, AT + dt);
      w = settle(w, ev, AT + dt);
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

  it("drops the outcomes whose cause ended and leaves the rest; a done one is in the settled list once, from its answer", () => {
    let w = begin(emptyWrites(), prompt, "hi", "p");
    w = finish(w, prompt, "p", done, 1000);
    w = begin(w, resume, "go on", "r");
    w = finish(w, resume, "r", { state: "refused", code: "worker", reply: "", why: "no" }, 1000);
    w = begin(w, interrupt, "", "i");
    w = finish(w, interrupt, "i", { state: "indeterminate", reply: "", code: "", why: "no answer" }, 1000);

    expect(w.settled.map((s) => s.callId), "listed when it became done").toEqual(["p"]);
    const ev = observe(noEvidence(), row.name, row, "", 1000);
    const out = settle(w, ev, 1000 + 10_000);
    expect(sentTo(out, prompt), "done: gone").toBeNull();
    expect(out.settled.map((s) => s.callId)).toEqual(["p"]);
    expect(sentTo(out, resume)?.code, "worker: only Dismiss").toBe("worker");
    expect(sentTo(out, interrupt)?.state, "indeterminate: not settled").toBe("indeterminate");
    expect(settle(out, ev, 1000 + 20_000).settled, "not listed twice").toHaveLength(1);
  });
});

// The store's evidence is per target and fresh: a send settles on state only from its own target's row read fresh
// since its answer (serve_down: any fresh status of the project), and the clock alone (DONE_MS) otherwise.
describe("settle: per-target, fresh evidence", () => {
  const A: Target = { kind: "prompt", agent: "pj-a" };
  const AT = 1000;
  const rowOf = (name: string, status: string): AgentRow => ({ ...lead, name, status });
  const sent = (p: Partial<Sent>): Sent => ({
    target: A, text: "hi", callId: "a", state: "done", reply: "ok", code: "", why: "", at: AT, ...p,
  });
  const only = (s: Sent): Writes => ({ ...emptyWrites(), sent: { [targetKey(s.target)]: s } });
  const read = (ev: Evidence, r: AgentRow, at: number, stale = "") => observe(ev, r.name, r, stale, at);

  it("A done, B's fresh row working: A unchanged until its own evidence or DONE_MS", () => {
    const w = only(sent({}));
    let ev = read(noEvidence(), rowOf("pj-b", "working"), AT + 1);
    expect(settle(w, ev, AT + 2), "B's row settles nothing").toBe(w);
    expect(sentTo(settle(w, ev, AT + DONE_MS), A), "DONE_MS").toBeNull();
    ev = read(ev, rowOf("pj-a", "working"), AT + 3);
    expect(sentTo(settle(w, ev, AT + 3), A), "A's own working row").toBeNull();
  });

  it("A refused stopped: B's row running keeps it, A's fresh row running drops it", () => {
    const w = only(sent({ state: "refused", code: "stopped", reply: "" }));
    let ev = read(noEvidence(), rowOf("pj-b", "working"), AT + 1);
    expect(settle(w, ev, AT + 60_000), "B running: kept").toBe(w);
    ev = read(ev, rowOf("pj-a", "working"), AT + 2);
    expect(sentTo(settle(w, ev, AT + 2), A), "A running: gone").toBeNull();
  });

  it("any send, a cached row after the stream is lost: nothing settles", () => {
    const working = rowOf("pj-a", "working");
    let ev = read(noEvidence(), rowOf("pj-a", "stopped"), AT + 1);
    ev = read(ev, working, AT + 2);
    ev = read(ev, working, AT + 3, "the stream ended");
    const sends = [
      sent({}), sent({ state: "refused", code: "stopped", reply: "" }), sent({ state: "refused", code: "disabled", reply: "" }),
      sent({ state: "refused", code: "blocked", reply: "" }), sent({ target: { kind: "interrupt", agent: "pj-a" }, text: "" }),
    ];
    for (const s of sends) {
      const w = only(s);
      expect(settle(w, ev, AT + 1), `${s.target.kind} ${s.state} ${s.code}: precondition, nothing due by the clock`).toBe(w);
      expect(settle(w, ev, AT + BLOCKED_MS + 1), `${s.target.kind} ${s.state} ${s.code}`).toBe(w);
    }
    expect(sentTo(settle(only(sends[0]), read(ev, { ...working }, AT + 4), AT + 4), A), "a fresh read settles again").toBeNull();
  });

  it("serve_down: a fresh status of any agent of the project since the refusal drops it", () => {
    const w = only(sent({ state: "refused", code: "serve_down", reply: "" }));
    let ev = read(noEvidence(), rowOf("pj-c", "idle"), AT - 1);
    expect(settle(w, ev, AT + 60_000), "a status read before the refusal").toBe(w);
    ev = read(ev, rowOf("pj-c", "idle"), AT + 1, "obor serve is not running");
    expect(settle(w, ev, AT + 60_000), "a stale read").toBe(w);
    ev = read(ev, rowOf("pj-c", "idle"), AT + 2);
    expect(sentTo(settle(w, ev, AT + 2), A), "another agent's fresh status").toBeNull();
  });

  it("a done send replaced by a new send to its target, or dismissed, is in the settled list once", () => {
    let w = finish(begin(emptyWrites(), A, "one", "a"), A, "a", { state: "done", reply: "ok", code: "", why: "" }, AT);
    w = begin(w, A, "two", "b");
    expect(sentTo(w, A)?.callId, "precondition: replaced").toBe("b");
    w = finish(w, A, "b", { state: "done", reply: "ok", code: "", why: "" }, AT + 1);
    w = dismiss(w, A);
    expect(sentTo(w, A), "precondition: dismissed").toBeNull();
    expect(w.settled.map((s) => s.callId)).toEqual(["b", "a"]);
    w = finish(w, A, "b", { state: "done", reply: "ok", code: "", why: "" }, AT + 2);
    expect(w.settled.map((s) => s.callId), "an answer to a send that is gone adds nothing").toEqual(["b", "a"]);
  });
});

describe("the store's deadlines", () => {
  const A: Target = { kind: "prompt", agent: "pj-a" };
  const sent = (p: Partial<Sent>): Sent => ({
    target: A, text: "hi", callId: "a", state: "done", reply: "ok", code: "", why: "", at: 1000, ...p,
  });
  const only = (s: Sent): Writes => ({ ...emptyWrites(), sent: { [targetKey(s.target)]: s } });

  it("a done line at DONE_MS, an unseen blocked refusal at BLOCKED_MS, nothing for the rest", () => {
    expect(nextDeadline(only(sent({})), 1000)).toBe(1000 + DONE_MS);
    expect(nextDeadline(only(sent({})), 1000 + DONE_MS), "past it").toBe(0);
    expect(nextDeadline(only(sent({ state: "refused", code: "blocked" })), 1000)).toBe(1000 + BLOCKED_MS);
    expect(nextDeadline(only(sent({ state: "refused", code: "blocked", blockedSeen: true })), 1000)).toBe(0);
    expect(nextDeadline(only(sent({ state: "refused", code: "worker" })), 1000)).toBe(0);
    expect(nextDeadline(only(sent({ state: "indeterminate" })), 1000), "re-asks are the store's").toBe(0);
  });

  it("re-asks step every 5 s from the first indeterminate answer, up to 30 s after it", () => {
    const s = sent({ state: "indeterminate", reply: "" });
    expect(nextAsk(s, 1000)).toBe(6000);
    expect(nextAsk(s, 6000)).toBe(11_000);
    expect(nextAsk(s, 7500), "a late ask keeps the steps").toBe(11_000);
    expect(nextAsk(s, 26_000)).toBe(31_000);
    expect(nextAsk(s, 31_000), "the window is over").toBe(0);
    expect(nextAsk(sent({}), 1000), "only an indeterminate send").toBe(0);
  });
});

// One display rule: on the console of agent X, every target's send shows (the slot labels another's), except X's own
// blocked refusal while X is blocked or the dialog was seen.
describe("shownSend", () => {
  const refusal = (agent: string, p: Partial<Sent> = {}): Sent => ({
    target: { kind: "prompt", agent }, text: "hi", callId: agent, state: "refused", reply: "", code: "blocked",
    why: refusalText("blocked", ""), at: 1000, ...p,
  });
  const writes = (s: Sent): Writes => ({ ...emptyWrites(), sent: { [targetKey(s.target)]: s }, last: targetKey(s.target) });
  const rowOf = (name: string, status: string): AgentRow => ({ ...lead, name, status });

  it("on B's page, B blocked, A's late blocked refusal: shows", () => {
    const s = refusal("pj-a");
    expect(shownSend(writes(s), rowOf("pj-b", "blocked"))).toBe(s);
  });

  it("on A's page, A blocked, A's blocked refusal: hidden (the Answer line speaks)", () => {
    const s = refusal("pj-a");
    expect(shownSend(writes(s), rowOf("pj-a", "working")), "precondition: shown while A works").toBe(s);
    expect(shownSend(writes(s), rowOf("pj-a", "blocked"))).toBeNull();
  });

  it("a blockedSeen refusal for A on C's page (C not blocked): shows; on A's page: hidden", () => {
    const s = refusal("pj-a", { blockedSeen: true });
    expect(shownSend(writes(s), rowOf("pj-c", "idle"))).toBe(s);
    expect(shownSend(writes(s), rowOf("pj-a", "idle"))).toBeNull();
  });

  it("a keys-face action refused unanswered: hidden (nothing was sent; the keys face's reason line names the question)", () => {
    const action = refusal("pj-a", { target: { kind: "answer", agent: "pj-a", keys: [], action: { name: "submit" } } });
    const mismatch = { ...action, code: "mismatch", why: refusalText("mismatch", "") };
    expect(shownSend(writes(mismatch), rowOf("pj-a", "blocked")), "precondition: another refused action shows").toBe(mismatch);
    expect(shownSend(writes({ ...action, code: "unanswered", why: refusalText("unanswered", "") }), rowOf("pj-a", "blocked"))).toBeNull();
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

  it("an indeterminate send comes back waiting for the owner: its re-ask window is over", () => {
    const now = 100_000;
    const w = restoreWrites({
      sent: { "resume T-01": { target: resume, text: "go on", callId: "r", state: "indeterminate", reply: "", code: "", why: "", at: now - 1000 } },
    });
    const s = sentTo(w, resume)!;
    expect(s.state).toBe("indeterminate");
    expect(asking(s, now), "not asking").toBe(false);
    expect(nextAsk(s, now), "no automatic ask").toBe(0);
  });

  it("the newest target comes back with the writes, or is the newest send's by time", () => {
    const refused = (task: string, at: number) =>
      ({ target: { kind: "resume", task }, text: "x", callId: task, state: "refused", reply: "", code: "worker", why: "no", at });
    const sent = { "resume T-01": refused("T-01", 5), "resume T-02": refused("T-02", 9) };
    expect(restoreWrites({ sent, last: "resume T-01" }).last).toBe("resume T-01");
    expect(restoreWrites({ sent }).last, "a save without last").toBe("resume T-02");
  });

  it("a send saved with a question (the answer route takes none) is dropped, well-formed or not, as its draft is; a keys send beside it comes back", () => {
    const answer = (q: unknown, agent = "pj-lead") =>
      ({ target: { kind: "answer", agent, keys: [], question: q }, text: "", callId: "q", state: "pending", reply: "", code: "", why: "", at: 0 });
    const keys = { target: { kind: "answer", agent: "pj-l1", keys: ["1"] }, text: "", callId: "k", state: "pending", reply: "", code: "", why: "", at: 0 };
    const question = { id: "toolu_1", answers: [{ options: [1], text: "" }, { options: [], text: "mine" }] };
    const w = restoreWrites({
      sent: { "answer pj-lead": answer(question), "answer pj-l2": answer({ id: "x", answers: [{ options: [-1], text: "" }] }, "pj-l2"), "answer pj-l1": keys },
      drafts: { "answer pj-lead": { target: { kind: "answer", agent: "pj-lead", keys: [], question }, text: "mine" } },
    });
    expect(w.sent["answer pj-l1"]?.target, "precondition: a keys send restores").toEqual({ kind: "answer", agent: "pj-l1", keys: ["1"] });
    expect(w.sent["answer pj-lead"], "a well-formed question send: dropped").toBeUndefined();
    expect(w.sent["answer pj-l2"], "a malformed one: dropped").toBeUndefined();
    expect(w.drafts["answer pj-lead"], "a draft whose target carries a question: dropped").toBeUndefined();
    expect(Object.keys(w.sent)).toEqual(["answer pj-l1"]);
  });

  it("a keys-face action's send comes back with its action, so Ask again sends the same; a malformed one comes back as keys alone", () => {
    const saved = (action: unknown) => ({
      sent: { "answer pj-lead": { target: { kind: "answer", agent: "pj-lead", keys: [], action }, text: "teal", callId: "a", state: "pending", reply: "", code: "", why: "", at: 0 } },
    });
    for (const action of [{ name: "choose", digit: 2 }, { name: "text" }, { name: "next" }, { name: "back" }, { name: "submit" }]) {
      const s = restoreWrites(saved(action)).sent["answer pj-lead"];
      expect(s?.state, action.name).toBe("indeterminate");
      expect(s?.target, action.name).toEqual({ kind: "answer", agent: "pj-lead", keys: [], action });
      expect(s?.text, action.name).toBe("teal");
    }
    for (const bad of [{ name: "choose" }, { name: "choose", digit: 0 }, { name: "jump" }, "next"]) {
      expect(restoreWrites(saved(bad)).sent["answer pj-lead"]?.target, JSON.stringify(bad)).toEqual({ kind: "answer", agent: "pj-lead", keys: [] });
    }
  });

  describe("a go action's send", () => {
    const goTarget = { kind: "answer", agent: "pj-lead", keys: [], action: { name: "go", step: 3 } };
    const saved = (p: Record<string, unknown> = {}) => ({
      sent: { "answer pj-lead": { target: goTarget, text: "", callId: "g", state: "pending", reply: "", code: "", why: "", at: 0, ...p } },
    });
    // retried is the restored send of p retried on the v1 routes, serve answering body: the bodies posted and the
    // writes after the answer.
    async function retried(p: Record<string, unknown>, body: unknown) {
      const posted: unknown[] = [];
      vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit) => {
        posted.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify(body), { status: 200 });
      }));
      let w = restoreWrites(saved(p));
      const s = w.sent["answer pj-lead"];
      expect(s?.state, "precondition: it comes back indeterminate").toBe("indeterminate");
      await sendWrite(() => w, (n) => (w = n), writeTo(createClient(), "pj"), s!.target, s!.text, s!.callId);
      return { posted, w };
    }

    it("saved pending: comes back indeterminate with its action and step", () => {
      const s = restoreWrites(saved()).sent["answer pj-lead"];
      expect(s?.state).toBe("indeterminate");
      expect(s?.target).toEqual(goTarget);
    });

    it("saved indeterminate: Ask again goes through answerAction with the step and the same call id", async () => {
      const { posted, w } = await retried({ state: "indeterminate", code: "indeterminate" }, { state: "done", why: "" });
      expect(posted).toEqual([{ project: "pj", agent: "pj-lead", call_id: "g", action: "go", step: 3 }]);
      expect(w.sent["answer pj-lead"]?.state).toBe("done");
      expect(w.sent["answer pj-lead"]?.target).toEqual(goTarget);
    });

    it("saved done: comes back done with its action and step", () => {
      const s = restoreWrites(saved({ state: "done", at: 5000 })).sent["answer pj-lead"];
      expect(s?.state).toBe("done");
      expect(s?.at).toBe(5000);
      expect(s?.target).toEqual(goTarget);
    });

    it("a partial reply after the retry keeps partial: serve's why as the reply, code partial, the action kept", async () => {
      const { posted, w } = await retried({}, { state: "partial", why: "the dialog changed after 1 key" });
      expect(posted, "precondition: the retry went as the go action").toEqual([{ project: "pj", agent: "pj-lead", call_id: "g", action: "go", step: 3 }]);
      const s = w.sent["answer pj-lead"];
      expect(s?.state).toBe("done");
      expect(s?.code).toBe("partial");
      expect(s?.reply).toBe("the dialog changed after 1 key");
      expect(s?.target).toEqual(goTarget);
    });

    it("a step that is no positive integer: the send and its draft are dropped, never kept as keys alone", () => {
      const keys = { target: { kind: "answer", agent: "pj-l1", keys: ["1"] }, text: "", callId: "k", state: "pending", reply: "", code: "", why: "", at: 0 };
      for (const action of [{ name: "go" }, { name: "go", step: 0 }, { name: "go", step: -2 }, { name: "go", step: 1.5 }, { name: "go", step: "3" }]) {
        const target = { ...goTarget, action };
        const w = restoreWrites({
          sent: { ...saved({ target }).sent, "answer pj-l1": keys },
          drafts: { "answer pj-lead": { target, text: "mine" } },
        });
        expect(w.sent["answer pj-l1"], `precondition: a keys send beside it restores (${JSON.stringify(action)})`).toBeDefined();
        expect(w.sent["answer pj-lead"], JSON.stringify(action)).toBeUndefined();
        expect(w.drafts["answer pj-lead"], JSON.stringify(action)).toBeUndefined();
      }
      expect(restoreWrites(saved({ target: { ...goTarget, action: { name: "go", step: 1 } } })).sent["answer pj-lead"]?.target,
        "step 1 is valid").toEqual({ ...goTarget, action: { name: "go", step: 1 } });
    });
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


describe("answerDraftLabel", () => {
  const answer: Target = { kind: "answer", agent: "pj-lead", keys: [] };

  it("a kept answer reads kept from a dialog, or may not have been sent while its last send may still land", () => {
    const w = setDraft(emptyWrites(), answer, "teal");
    const d = answerDraftOf(w, "pj-lead")!;
    expect(d?.text, "precondition: the agent's kept answer").toBe("teal");
    expect(answerDraftOf(w, "pj-l1"), "another agent's: none").toBeNull();
    expect(answerDraftLabel(w, d)).toBe("Answer kept from a dialog");
    const refused = finish(begin(w, answer, "teal", "a"), answer, "a", { state: "refused", code: "not_blocked", reply: "", why: "no" }, 1);
    expect(answerDraftLabel(refused, d)).toBe("Answer kept from a dialog");
    const lost = finish(begin(w, answer, "teal", "a"), answer, "a", { state: "indeterminate", code: "indeterminate", reply: "", why: "?" }, 1);
    expect(answerDraftLabel(lost, d)).toBe("Answer may not have been sent");
  });

  it("a kept answer whose indeterminate receipt was discarded reads neutral, never not sent", () => {
    const w = setDraft(emptyWrites(), answer, "teal");
    const lost = finish(begin(w, answer, "teal", "a"), answer, "a", { state: "indeterminate", code: "indeterminate", reply: "", why: "?" }, 1);
    const d = answerDraftOf(lost, "pj-lead")!;
    expect(answerDraftLabel(lost, d), "precondition: the receipt may still land").toBe("Answer may not have been sent");
    const discarded = dismiss(lost, answer);
    expect(sentTo(discarded, answer), "precondition: the receipt is gone").toBeNull();
    expect(answerDraftLabel(discarded, d)).toBe("Answer kept from a dialog");
  });
});
