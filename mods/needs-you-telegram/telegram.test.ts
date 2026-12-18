import { afterAll, afterEach, beforeAll, describe, expect, test } from "bun:test";
import { fakeTelegram } from "./fake-telegram";
import { Telegram } from "./telegram";

const tg = fakeTelegram();
let raw: { stop: () => void } | null = null;
afterAll(() => tg.stop());
afterEach(() => {
  tg.reset();
  raw?.stop();
  raw = null;
});

function client(extra: { attempts?: number; baseUrl?: string; timeoutMs?: number } = {}) {
  const sleeps: number[] = [];
  const logs: string[] = [];
  const c = new Telegram({
    token: tg.token,
    chatId: "42",
    baseUrl: tg.url,
    sleep: async (ms) => void sleeps.push(ms),
    log: (m) => logs.push(m),
    ...extra,
  });
  return { c, sleeps, logs };
}

type Raw = { stall: true } | { status: number; body: string };

// A Telegram server that answers from a script of exact bodies or a body that stalls after its headers, then
// answers normally. One per test; afterEach stops it.
function rawTelegram(replies: Raw[]) {
  const calls: { method: string; body: any }[] = [];
  const server = Bun.serve({
    port: 0,
    async fetch(req) {
      const m = /^\/bot([^/]+)\/(\w+)$/.exec(new URL(req.url).pathname);
      if (!m) return new Response("not found", { status: 404 });
      const body = await req.json();
      calls.push({ method: m[2], body });
      const r = replies.shift();
      if (r && "stall" in r) {
        return new Response(
          new ReadableStream({
            start(c) {
              c.enqueue(new TextEncoder().encode('{"ok":'));
            },
          }),
          { status: 200, headers: { "content-type": "application/json" } },
        );
      }
      if (r) return new Response(r.body, { status: r.status });
      if (m[2] === "sendMessage") return Response.json({ ok: true, result: { message_id: 100 } });
      return Response.json({ ok: true, result: { message_id: body.message_id } });
    },
  });
  raw = { stop: () => server.stop(true) };
  return { url: `http://127.0.0.1:${server.port}`, calls };
}

describe("send", () => {
  test("posts the chat id and text and returns the message id", async () => {
    const { c } = client();
    const id = await c.send("hello");
    expect(tg.calls).toHaveLength(1);
    expect(tg.calls[0].method).toBe("sendMessage");
    expect(tg.calls[0].body).toMatchObject({ chat_id: "42", text: "hello" });
    expect(id).toBe(100);
  });

  test("429 with retry_after: waits that many seconds, then sends once more", async () => {
    tg.script.push({ status: 429, body: { ok: false, description: "Too Many Requests", parameters: { retry_after: 7 } } });
    const { c, sleeps } = client();
    const id = await c.send("hi");
    expect(tg.calls).toHaveLength(2); // the first call was the 429
    expect(sleeps).toEqual([7000]);
    expect(id).not.toBeNull();
  });

  test("5xx: retried with a doubling backoff until it works", async () => {
    tg.script.push({ status: 502, body: {} }, { status: 500, body: {} });
    const { c, sleeps } = client();
    expect(await c.send("hi")).not.toBeNull();
    expect(tg.calls).toHaveLength(3);
    expect(sleeps).toEqual([1000, 2000]);
  });

  test("gives up after the last attempt: null, logged, no further call", async () => {
    for (let i = 0; i < 5; i++) tg.script.push({ status: 500, body: { ok: false, description: "boom" } });
    const { c, logs } = client({ attempts: 3 });
    expect(await c.send("hi")).toBeNull();
    expect(tg.calls).toHaveLength(3);
    expect(logs.at(-1)).toContain("gave up");
    expect(logs.at(-1)).toContain("boom");
  });

  test("a 400 is not retried", async () => {
    tg.script.push({ status: 400, body: { ok: false, description: "Bad Request: chat not found" } });
    const { c, sleeps } = client();
    expect(await c.send("hi")).toBeNull();
    expect(tg.calls).toHaveLength(1);
    expect(sleeps).toEqual([]);
  });

  test("a call that never answers times out as a network error and is retried", async () => {
    tg.script.push({ hang: true });
    const { c, sleeps, logs } = client({ timeoutMs: 20 });
    expect(await c.send("hi")).toBe(100);
    expect(tg.calls).toHaveLength(2); // the stalled call, then the retry
    expect(sleeps).toEqual([1000]);
    expect(logs[0]).toContain("telegram sendMessage:");
  });

  test("a network error is retried and never logs the token", async () => {
    const dead = fakeTelegram();
    const url = dead.url;
    dead.stop(); // nothing listens there now
    const { c, logs } = client({ attempts: 2, baseUrl: url });
    expect(await c.send("hi")).toBeNull();
    expect(logs.length).toBeGreaterThanOrEqual(2); // the error, then the give-up
    for (const l of logs) expect(l).not.toContain(tg.token);
  });
});

describe("edit", () => {
  test("posts the message id and the new text", async () => {
    const { c } = client();
    expect(await c.edit(55, "done")).toBe(true);
    expect(tg.calls[0]).toMatchObject({ method: "editMessageText", body: { chat_id: "42", message_id: 55, text: "done" } });
  });

  test("a message Telegram no longer has: false, one call, logged", async () => {
    tg.gone.add(55);
    const { c, logs } = client();
    expect(await c.edit(55, "done")).toBe(false);
    expect(tg.calls).toHaveLength(1);
    expect(logs.at(-1)).toContain("not found");
  });
});

describe("unreadable bodies", () => {
  test("a 200 whose body stalls on send is a network error, retried, then succeeds on a whole answer", async () => {
    const srv = rawTelegram([{ stall: true }]);
    const { c, sleeps, logs } = client({ baseUrl: srv.url, timeoutMs: 20 });
    expect(await c.send("hi")).toBe(100);
    expect(srv.calls.map((x) => x.method)).toEqual(["sendMessage", "sendMessage"]);
    expect(sleeps).toEqual([1000]);
    expect(logs[0]).toContain("telegram sendMessage:");
    expect(logs.some((l) => l.includes("http none"))).toBe(true);
  });

  test("a 200 whose body stalls on edit is a network error, retried, then succeeds on a whole answer", async () => {
    const srv = rawTelegram([{ stall: true }]);
    const { c, sleeps, logs } = client({ baseUrl: srv.url, timeoutMs: 20 });
    expect(await c.edit(55, "done")).toBe(true);
    expect(srv.calls.map((x) => x.method)).toEqual(["editMessageText", "editMessageText"]);
    expect(srv.calls[0].body).toMatchObject({ chat_id: "42", message_id: 55, text: "done" });
    expect(sleeps).toEqual([1000]);
    expect(logs[0]).toContain("telegram editMessageText:");
    expect(logs.some((l) => l.includes("http none"))).toBe(true);
  });

  test("every try stalls: send null, edit false", async () => {
    const srv = rawTelegram([{ stall: true }, { stall: true }, { stall: true }, { stall: true }]);
    const { c, sleeps, logs } = client({ baseUrl: srv.url, timeoutMs: 20, attempts: 2 });
    expect(await c.send("hi")).toBeNull();
    expect(srv.calls).toHaveLength(2);
    expect(await c.edit(55, "done")).toBe(false);
    expect(srv.calls).toHaveLength(4);
    expect(sleeps).toEqual([1000, 1000]);
    expect(logs.filter((l) => l.includes("gave up (http none"))).toHaveLength(2);
  });

  test("a 500 with a body that is not JSON is still retried by its status", async () => {
    const srv = rawTelegram([{ status: 500, body: "<html>oops</html>" }]);
    const { c, sleeps, logs } = client({ baseUrl: srv.url });
    expect(await c.send("hi")).toBe(100);
    expect(srv.calls).toHaveLength(2);
    expect(sleeps).toEqual([1000]);
    expect(logs[0]).toContain("http 500");
    expect(logs.some((l) => l.includes("http none"))).toBe(false);
  });
});
