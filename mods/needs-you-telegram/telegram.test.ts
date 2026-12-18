import { afterAll, afterEach, beforeAll, describe, expect, test } from "bun:test";
import { fakeTelegram } from "./fake-telegram";
import { Telegram } from "./telegram";

const tg = fakeTelegram();
afterAll(() => tg.stop());
afterEach(() => {
  tg.reset();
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
