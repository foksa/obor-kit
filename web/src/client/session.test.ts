// An agent's session as the client follows it: the stream's events into status and screen with their stale marks, the
// stream read off the wire and opened again, each refusal code's prose, and the writes' call ids.
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, createClient } from "./api";
import { applyEvent, emptySession, followAgent, refusalText, send, type Session } from "./session";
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
    expect(refusalText("no_agent", "no lane worker holds T-02")).toBe("No such agent here: no lane worker holds T-02");
    expect(refusalText("", "resume: T-01 is working")).toBe("resume: T-01 is working");
    expect(refusalText("new_code", "its prose")).toBe("its prose");
  });
});

describe("send", () => {
  it("every send carries a fresh call id; a send whose answer never came retries with the same id", async () => {
    const bodies: { call_id: string; text: string }[] = [];
    let fail = true;
    vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit) => {
      bodies.push(JSON.parse(String(init.body)));
      if (fail) throw new TypeError("Failed to fetch");
      return new Response(JSON.stringify({ reply: "PROMPTED pj-lead" }), { status: 200 });
    }));
    const c = createClient();
    let ids = 0;
    const newId = () => `id-${++ids}`;
    const write = (text: string) => (id: string) => c.prompt({ project: "pj", agent: "pj-lead", text, call_id: id });

    const first = await send(write("hi"), newId);
    expect(first.ok).toBe(false);
    if (first.ok) return;
    expect(first.retry, "a network failure can be retried").toBeDefined();
    fail = false;
    const again = await first.retry!();
    expect(again).toEqual({ ok: true, reply: "PROMPTED pj-lead" });
    const next = await send(write("hi"), newId);
    expect(next.ok).toBe(true);
    expect(bodies.map((b) => b.call_id)).toEqual(["id-1", "id-1", "id-2"]);
  });

  it("a refusal shows its code's prose and offers no retry", async () => {
    vi.stubGlobal("fetch", vi.fn(async () =>
      new Response(JSON.stringify({ error: "prompt: pj-lead is blocked", code: "blocked" }), { status: 409 })));
    const out = await send((id) => createClient().prompt({ project: "pj", agent: "pj-lead", text: "hi", call_id: id }));
    expect(out).toEqual({ ok: false, code: "blocked", text: "Waiting at a dialog: answer it in the terminal." });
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
});
