// An agent's session as the client follows it: the stream's events into status and screen with their stale marks, the
// stream read off the wire and opened again, each refusal code's prose, and the writes' call ids.
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, createClient, type StreamEvent } from "./api";
import {
  answerDraftLabel, answerDraftOf, applyEvent, applyMessage, applyPage, asking, begin, BLOCKED_MS, chatReader, dismiss, DONE_MS, emptyChat,
  emptySession, emptyWrites, endedLabel, finish, followAgent, gone, lost, nextAsk, nextDeadline, nextPage, noEvidence,
  nextWarning, observe, pageFailed, refusalText, restoreWrites, resumeFrom, sentTo, setDraft, settle, shown,
  shownSend, statusStale, targetKey, tooLong, WARN_MS, type Chat, type Evidence, type Sent, type Session, type Target,
  type Writes,
} from "./session";
import type { AgentRow, MessageEvent, MessageRow, MessagesPage } from "./types";

const lead: AgentRow = {
  name: "pj-lead", role: "lead", status: "working",
  can: { screen: true, prompt: true, interrupt: true, resume: false, answer: false, start: false, messages: false }, prompt_max: 16384,
};

afterEach(() => vi.unstubAllGlobals());

// The warning rule: a scripted sequence of stream events and stream losses, each at a time (ms), and what the views
// show at that time (shown): the status's and the screen's warnings, the refusal, and when a waiting failure shows.
describe("the warning rule", () => {
  const make = { agent: "pj-lead", text: "$ make\nok", styled: "\x1b[1m$ make\x1b[0m\r\nok", format: "ansi" };
  const status: StreamEvent = { event: "status", data: lead };
  const screen: StreamEvent = { event: "screen", data: make };
  const down: StreamEvent = { event: "unavailable", data: { code: "serve_down", read: "status", error: "obor serve is not running" } };
  const restarting: StreamEvent = { event: "unavailable", data: { code: "serve_down", read: "status", error: "obor serve is restarting" } };
  const noPane: StreamEvent = { event: "unavailable", data: { code: "not_identified", read: "screen", error: "no pane labelled pj-lead" } };
  const off: StreamEvent = { event: "unavailable", data: { code: "disabled", read: "screen", error: "herdr went away" } };
  type Step = {
    at: number; ev?: StreamEvent; lost?: [string, string];
    status?: string; screen?: string; refused?: string | null; next?: number | null;
  };
  const cases: [string, Step[]][] = [
    ["a failure shorter than the delay shows nothing; healing clears it", [
      { at: 1000, ev: down, status: "", screen: "", next: WARN_MS },
      { at: 3000, ev: restarting, status: "", next: WARN_MS - 2000 },
      { at: 1000 + WARN_MS - 1, status: "" },
      { at: 5500, ev: status, status: "", next: null },
      { at: 20000, status: "" },
    ]],
    ["a failure longer than the delay shows its warning, on its own read only, until its read heals", [
      { at: 1000, ev: down, status: "" },
      { at: 3000, ev: restarting, status: "" },
      { at: 1000 + WARN_MS, status: "obor serve is restarting", screen: "", next: null },
      { at: 7000, ev: screen, status: "obor serve is restarting", screen: "" },
      { at: 8000, ev: status, status: "", screen: "" },
    ]],
    ["each view's warning follows its own read", [
      { at: 1000, ev: noPane, status: "", screen: "" },
      { at: 2000, ev: down, status: "", screen: "" },
      { at: 2000 + WARN_MS, status: "obor serve is not running", screen: "no pane labelled pj-lead" },
      { at: 8000, ev: status, status: "", screen: "no pane labelled pj-lead" },
      { at: 9000, ev: screen, status: "", screen: "" },
    ]],
    ["a disabled refusal shows at once", [
      { at: 1000, ev: off, status: "", screen: "herdr went away", next: null },
      { at: 1500, ev: screen, screen: "" },
    ]],
    ["the stream ending and coming back within the delay shows nothing", [
      { at: 1000, lost: ["the stream ended", ""], status: "", screen: "", refused: null, next: WARN_MS },
      { at: 4000, lost: ["obor serve is not running", "serve_down"], status: "", screen: "", refused: null },
      { at: 5500, ev: status, status: "", screen: "", refused: null, next: null },
      { at: 20000, status: "", screen: "", refused: null },
    ]],
    ["a stream gone longer than the delay shows on both values with its refusal; its first event clears them", [
      { at: 1000, lost: ["the stream ended", ""] },
      { at: 4000, lost: ["obor serve is not running", "serve_down"], status: "" },
      { at: 1000 + WARN_MS, status: "obor serve is not running", screen: "obor serve is not running",
        refused: "obor serve is not running" },
      { at: 7000, ev: status, status: "", screen: "", refused: null },
    ]],
    ["a stream refused disabled at its start shows at once", [
      { at: 1000, lost: ["config: cannot read the project", "disabled"], status: "config: cannot read the project",
        refused: refusalText("disabled", "") },
    ]],
  ];
  it.each(cases)("%s", (_, steps) => {
    let s: Session = { ...emptySession(), row: lead, screen: make };
    expect(shown(s, 0).stale, "precondition: nothing shown").toEqual({ status: "", screen: "" });
    for (const step of steps) {
      if (step.ev) s = applyEvent(s, step.ev, step.at);
      if (step.lost) s = lost(s, step.lost[0], step.lost[1], step.at);
      const v = shown(s, step.at);
      if (step.status !== undefined) expect(v.stale.status, `at ${step.at}: status`).toBe(step.status);
      if (step.screen !== undefined) expect(v.stale.screen, `at ${step.at}: screen`).toBe(step.screen);
      if (step.refused !== undefined) expect(v.refused?.text ?? null, `at ${step.at}: refused`).toBe(step.refused);
      if (step.next !== undefined) expect(nextWarning(s, step.at), `at ${step.at}: next`).toBe(step.next);
      expect(v.row, "the last row stays").toEqual(lead);
      expect(v.screen?.text, "the last screen text stays").toBe(make.text);
    }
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
    }, 1, undefined, 0);
    await done;
    expect(urls[0]).toBe("/api/v1/agent/stream?project=my%20pj&agent=pj-lead");
    expect(seen[0].row).toEqual(lead);
    expect(seen[1].screen?.text).toBe("a\nb");
    expect(seen[1].stale).toEqual({ status: "", screen: "" });
    expect(seen[2].stale, "the stream ended").toEqual({ status: "the stream ended", screen: "the stream ended" });
    expect(seen[2].screen?.text, "the last screen stays shown").toBe("a\nb");
    expect(seen[3].stale.screen).toBe("obor serve is not running");
    expect(seen[3].refused).toEqual({ code: "serve_down", text: "obor serve is not running" });
    expect(urls.length).toBe(2);
  });

  it("a stream gone shows nothing until it has lasted the delay, then shows it with no new event", async () => {
    let n = 0;
    vi.stubGlobal("fetch", vi.fn(async (_url: string, init?: RequestInit) => {
      n++;
      if (n === 1) return sse(["status", lead]);
      return new Promise<Response>((_, reject) => { // the second stream answers nothing until the page leaves
        init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")), { once: true });
      });
    }));
    const seen: Session[] = [];
    const ctl = new AbortController();
    const started = Date.now();
    let shownAt = 0;
    const done = followAgent(createClient(), "pj", "pj-lead", ctl.signal, (s) => {
      seen.push(s);
      if (s.stale.status) {
        shownAt = Date.now();
        ctl.abort();
      }
    }, 1, undefined, 40);
    await done;
    expect(seen[0].row, "precondition: the first stream's status").toEqual(lead);
    expect(seen[1].stale, "the stream ended: no warning yet").toEqual({ status: "", screen: "" });
    expect(seen[2].stale, "after the delay, with no event").toEqual({ status: "the stream ended", screen: "the stream ended" });
    expect(shownAt - started, "not before the delay").toBeGreaterThanOrEqual(40);
    expect(n, "opened again after the retry").toBe(2);
  });
});

// The chat reader's rule: a scripted sequence of stream events (ev) and pages (page, with the reset count it was asked
// in: "now" the chat's at that step), each step checked by the rows held, the next page's offset and the resume point.
const row = (off: number, text: string, role = "assistant"): MessageRow => ({ role, text, off });
type Step =
  | { ev: MessageEvent }
  | { page: MessagesPage; asked?: "now" | "before" };
type Want = { texts: string[]; next: number | null; paged?: boolean; from?: { from?: number; session?: string } };

describe("the chat reader's rule", () => {
  const first: Step = { ev: { agent: "a", session: "s1", messages: [], end: 300 } };
  const tail: Step = { page: { session: "s1", messages: [row(100, "A"), row(200, "B")], start: 100, end: 300 } };
  const cases: [string, [Step, Want][]][] = [
    ["first the stream's end, then the page back from it", [
      [first, { texts: [], next: 300, paged: false, from: { from: 300, session: "s1" } }],
      [tail, { texts: ["A", "B"], next: 100, paged: true }],
    ]],
    ["appended events add at the end and move the resume point; a page back still goes before the first row", [
      [first, { texts: [], next: 300 }],
      [{ ev: { agent: "a", session: "s1", messages: [row(300, "C", "user")], end: 350 } }, { texts: ["C"], next: 300 }],
      [tail, { texts: ["A", "B", "C"], next: 100, from: { from: 350, session: "s1" } }],
      [{ ev: { agent: "a", session: "s1", messages: [], end: 350 } }, { texts: ["A", "B", "C"], next: 100 }],
    ]],
    ["a reset clears the rows and starts again at its end; a page asked before it is dropped", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100 }],
      [{ ev: { agent: "a", session: "s1", messages: [], end: 80, reset: true } }, { texts: [], next: 80, paged: false, from: { from: 80, session: "s1" } }],
      [{ page: { session: "s1", messages: [row(0, "old")], start: 0, end: 80 }, asked: "before" }, { texts: [], next: 80, paged: false }],
      [{ page: { session: "s1", messages: [row(0, "new")], start: 0, end: 80 } }, { texts: ["new"], next: null, paged: true }],
    ]],
    ["another session is a reset: its page is read, the old session's is dropped", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100 }],
      [{ ev: { agent: "a", session: "s2", messages: [], end: 40 } }, { texts: [], next: 40, from: { from: 40, session: "s2" } }],
      [{ page: { session: "s1", messages: [row(0, "s1")], start: 0, end: 40 } }, { texts: [], next: 40, paged: false }],
      [{ page: { session: "s2", messages: [row(0, "s2")], start: 0, end: 40 } }, { texts: ["s2"], next: null }],
    ]],
    ["paging stops at start 0", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100 }],
      [{ page: { session: "s1", messages: [row(0, "Z", "user")], start: 0, end: 100 } }, { texts: ["Z", "A", "B"], next: null }],
    ]],
    ["a first event at end 0 is already paged: the rows that come append, nothing to page back", [
      [{ ev: { agent: "a", session: "s1", messages: [], end: 0 } }, { texts: [], next: null, paged: true, from: { from: 0, session: "s1" } }],
      [{ ev: { agent: "a", session: "s1", messages: [row(0, "hi", "user")], end: 30 } }, { texts: ["hi"], next: null, paged: true, from: { from: 30, session: "s1" } }],
    ]],
    ["a reset to an empty transcript is already paged: the rows that come append, nothing to page back", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100, paged: true }],
      [{ ev: { agent: "a", session: "s1", messages: [], end: 0, reset: true } }, { texts: [], next: null, paged: true, from: { from: 0, session: "s1" } }],
      [{ ev: { agent: "a", session: "s1", messages: [row(0, "again", "user")], end: 40 } }, { texts: ["again"], next: null, paged: true }],
    ]],
    ["a page that does not end where the rows start is dropped", [
      [first, { texts: [], next: 300 }],
      [{ page: { session: "s1", messages: [row(0, "X")], start: 0, end: 250 } }, { texts: [], next: 300, paged: false }],
    ]],
  ];
  it.each(cases)("%s", (_, steps) => {
    let c = emptyChat();
    expect(nextPage(c), "precondition: nothing to page before the stream's end").toBeNull();
    expect(resumeFrom(c), "precondition: no resume point").toEqual({});
    let gen = c.gen;
    for (const [i, [step, want]] of steps.entries()) {
      if ("ev" in step) c = applyMessage(c, step.ev);
      else c = applyPage(c, step.page, step.asked === "before" ? gen : c.gen);
      gen = "ev" in step && step.ev.reset ? gen : c.gen;
      expect(c.rows.map((r) => r.text), `step ${i}: rows`).toEqual(want.texts);
      expect(nextPage(c), `step ${i}: next page`).toBe(want.next);
      if (want.paged !== undefined) expect(c.paged, `step ${i}: paged`).toBe(want.paged);
      if (want.from) expect(resumeFrom(c), `step ${i}: resume point`).toEqual(want.from);
    }
  });

  it("pageFailed marks the chat's own reset only", () => {
    const c = applyMessage(emptyChat(), first.ev);
    expect(pageFailed(c, c.gen, "no answer").failed).toBe("no answer");
    expect(pageFailed(c, c.gen - 1, "no answer")).toBe(c);
  });
});

describe("followAgent with a chat reader", () => {
  it("wants messages, hands the reader its events, pages back from the end and opens again from the reader's end", async () => {
    const urls: string[] = [];
    let streams = 0;
    vi.stubGlobal("fetch", vi.fn(async (url: string) => {
      urls.push(url);
      if (url.startsWith("/api/v1/agent/messages")) {
        return new Response(JSON.stringify({ session: "s1", messages: [row(0, "hello", "user")], start: 0, end: 120 }), { status: 200 });
      }
      streams++;
      if (streams === 1) {
        return sse(["status", lead], ["message", { agent: "pj-lead", session: "s1", messages: [], end: 120 }],
          ["message", { agent: "pj-lead", session: "s1", messages: [row(120, "hi there")], end: 200 }],
          ["unavailable", { code: "disabled", read: "messages", error: "transcript gone" }]);
      }
      return sse(["status", lead]);
    }));
    const ctl = new AbortController();
    const chats: Chat[] = [];
    const seen: Session[] = [];
    const reader = chatReader(createClient(), "pj", "pj-lead", ctl.signal, (c) => chats.push(c));
    let staleAtReopen: string | null = null;
    await followAgent(createClient(), "pj", "pj-lead", ctl.signal, (s) => {
      seen.push(s);
      if (streams === 2 && s.row && !s.stale.status) {
        staleAtReopen = reader.chat.stale;
        ctl.abort();
      }
    }, 1, reader, 0);
    expect(urls[0]).toBe("/api/v1/agent/stream?project=pj&agent=pj-lead&want=status,screen,messages");
    expect(urls[1], "the reader pages back from the stream's end").toBe("/api/v1/agent/messages?project=pj&agent=pj-lead&before=120");
    expect(urls[2], "opened again from the reader's end and session")
      .toBe("/api/v1/agent/stream?project=pj&agent=pj-lead&want=status,screen,messages&messages_from=200&messages_session=s1");
    expect(reader.chat.rows.map((r) => r.text)).toEqual(["hello", "hi there"]);
    expect(chats.some((c) => c.stale === "transcript gone"), "the messages read's unavailable is the chat's").toBe(true);
    expect(seen.every((s) => s.stale.screen !== "transcript gone"), "and never the screen's").toBe(true);
    expect(chats.some((c) => c.stale === "the stream ended"), "stale while the stream is gone").toBe(true);
    expect(staleAtReopen, "the next stream's first event makes the rows current").toBe("");
  });
});

describe("refusalText", () => {
  it("words each refusal code for a person; an unknown code or none shows the server's prose", () => {
    expect(refusalText("blocked", "x")).toBe("Waiting at a dialog: answer it in the terminal.");
    expect(refusalText("disabled", "x")).toBe("Web control is off for this project: turn web.control on under Setup → Web.");
    expect(refusalText("worker", "x")).toBe("A lane worker takes no typed prompt: use Resume on its task.");
    expect(refusalText("too_long", "x")).toContain("shorten it");
    expect(refusalText("stopped", "x")).toBe("The agent is not running.");
    expect(refusalText("serve_down", "obor serve is not connected to its terminal"), "serve_down: serve's own prose")
      .toBe("obor serve is not connected to its terminal");
    expect(refusalText("serve_down", ""), "serve_down with no prose").toBe("obor serve is not running for this project.");
    expect(refusalText("no_project", "no such project: pj")).toBe("No such project here: no such project: pj");
    expect(refusalText("bad_request", "lines is no positive number: x")).toBe("obor web cannot take this request: lines is no positive number: x");
    expect(refusalText("unreadable", "herdr went away")).toBe("obor cannot read this now: herdr went away");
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
