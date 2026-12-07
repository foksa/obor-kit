// The client reads the obor web it was made for: its base URL prefixes every route and its token rides every request;
// made with neither, it reads the page's own origin with no Authorization header.
import { afterEach, describe, expect, it, vi } from "vitest";
import { createClient } from "./api";

function capture() {
  const calls: { url: string; init: RequestInit }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    calls.push({ url, init });
    return new Response("[]", { status: 200 });
  }));
  return calls;
}
const auth = (init: RequestInit) => (init.headers as Record<string, string> | undefined)?.Authorization;

// The answer route's {state, why} 200 bodies are one fixture (internal/web/testdata/question-reply.json) the Go route
// test reads too: the page must read each as the action's state, a partial's why shown as its reply.
const questionReplies = import.meta.glob("../../../internal/web/testdata/question-reply.json", {
  query: "?raw", import: "default", eager: true,
}) as Record<string, string>;

function questionReplyBodies() {
  const raw = questionReplies["../../../internal/web/testdata/question-reply.json"];
  expect(raw, "precondition: the shared fixture is there").toBeTypeOf("string");
  return JSON.parse(raw) as { done: unknown; partial: { state: string; why: string } };
}

afterEach(() => vi.unstubAllGlobals());

describe("the client", () => {
  it("sends its base URL and token on a read and on a write, and neither when made without them", async () => {
    const calls = capture();
    const c = createClient({ base: "http://127.0.0.1:8787/", token: "s3cret" });
    expect(await c.projects()).toEqual([]);
    await c.pause("my proj", { model: "" });
    expect(calls).toHaveLength(2);
    expect(calls[0].url).toBe("http://127.0.0.1:8787/api/projects");
    expect(auth(calls[0].init)).toBe("Bearer s3cret");
    expect(calls[1].url).toBe("http://127.0.0.1:8787/api/pause?project=my%20proj");
    expect(auth(calls[1].init)).toBe("Bearer s3cret");
    expect((calls[1].init.headers as Record<string, string>)["Content-Type"]).toBe("application/json");

    await createClient().projects();
    expect(calls).toHaveLength(3);
    expect(calls[2].url).toBe("/api/projects");
    expect(auth(calls[2].init)).toBeUndefined();
  });

  it("reads the shared answer bodies on an action: done's state, a partial's why as its reply, state before reply", async () => {
    const bodies = questionReplyBodies();
    const cases: [string, unknown, unknown][] = [
      ["done", bodies.done, { reply: "", state: "done" }],
      ["partial", bodies.partial, { reply: bodies.partial.why, state: "partial" }],
      // a body carrying both still reads as its state: state is tested first.
      ["state before reply", { reply: "ANSWERED", state: "partial", why: "keys went in" },
        { reply: "keys went in", state: "partial" }],
    ];
    for (const [name, body, want] of cases) {
      vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(body), { status: 200 })));
      expect(await createClient().answerAction("pj", "pj-lead", { name: "submit" }, "", "c-1"),
        name).toEqual(want);
    }
  });
});
