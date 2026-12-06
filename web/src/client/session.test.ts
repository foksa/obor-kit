// An agent's session as the client follows it: the stream's events into status and screen with their stale marks, the
// stream read off the wire and opened again (with a chat reader too), and each refusal code's prose.
import { afterEach, describe, expect, it, vi } from "vitest";
import { createClient, type StreamEvent } from "./api";
import { chatReader, type Chat } from "./chat";
import {
  applyEvent, emptySession, followAgent, lost, nextWarning, refusalText, shown, statusStale, WARN_MS, type Session,
} from "./session";
import type { AgentRow, MessageRow } from "./types";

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

describe("followAgent while the page is hidden", () => {
  it("the hold's end marks the status stale with no warning, the row kept; the next stream's first status clears it", async () => {
    const enc = new TextEncoder();
    let n = 0;
    vi.stubGlobal("fetch", vi.fn(async (_url: string, init?: RequestInit) => {
      n++;
      const first = n === 1;
      return new Response(new ReadableStream<Uint8Array>({
        start(c) {
          c.enqueue(enc.encode(`event: status\ndata: ${JSON.stringify(first ? lead : { ...lead, status: "idle" })}\n\n`));
          init?.signal?.addEventListener("abort", () => c.error(new DOMException("aborted", "AbortError")), { once: true });
        },
      }), { status: 200, headers: { "Content-Type": "text/event-stream" } });
    }));
    const hold1 = new AbortController();
    const holds = [hold1.signal, new AbortController().signal];
    let asked = 0;
    const client = createClient({
      held: async (signal) => {
        if (asked++ === 1) await new Promise<void>((r) => setTimeout(r, 20)); // hidden until visible again
        return signal.aborted ? new AbortController().signal : holds[Math.min(asked - 1, 1)];
      },
    });
    const seen: { row: string | undefined; stale: string; shown: string }[] = [];
    const ctl = new AbortController();
    const done = followAgent(client, "pj", "pj-lead", ctl.signal, (s) => {
      seen.push({ row: s.row?.status, stale: statusStale(s), shown: s.stale.status });
      if (s.row?.status === "working" && !seen.some((x) => x.stale)) hold1.abort();
      if (s.row?.status === "idle") ctl.abort();
    }, 1, undefined, 60_000);
    await done;
    expect(seen[0], "precondition: a fresh status reads current").toEqual({ row: "working", stale: "", shown: "" });
    const held = seen[1];
    expect(held.stale, "the hold's end: stale for the writes' evidence").not.toBe("");
    expect(held.row, "the last row stays").toBe("working");
    expect(held.shown, "no warning shown while held").toBe("");
    expect(seen[2], "the first status after reopening clears it").toEqual({ row: "idle", stale: "", shown: "" });
  });
});

// row is a transcript row at line offset off.
const row = (off: number, text: string, role = "assistant"): MessageRow => ({ role, text, off });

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
