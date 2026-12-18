// A fake Telegram Bot API on a local port (Bun.serve), for the tests: records every call, answers sendMessage with
// a new message id and editMessageText with ok, unless a scripted reply is queued or the message id is marked gone.
export type Call = { method: string; body: any };
export type Scripted = { status: number; body: object } | { hang: true };

export function fakeTelegram(token = "TEST-TOKEN") {
  const calls: Call[] = [];
  const script: Scripted[] = []; // replies given first, in order, to the next calls
  const gone = new Set<number>(); // message ids editMessageText answers "not found" for
  let nextId = 100;
  const server = Bun.serve({
    port: 0,
    async fetch(req) {
      const m = /^\/bot([^/]+)\/(\w+)$/.exec(new URL(req.url).pathname);
      if (!m || m[1] !== token) return Response.json({ ok: false, description: "Unauthorized" }, { status: 401 });
      const body = await req.json();
      calls.push({ method: m[2], body });
      const s = script.shift();
      if (s) {
        if ("hang" in s) return new Promise<Response>(() => {});
        return Response.json(s.body, { status: s.status });
      }
      if (m[2] === "sendMessage") return Response.json({ ok: true, result: { message_id: nextId++ } });
      if (gone.has(body.message_id)) {
        return Response.json({ ok: false, description: "Bad Request: message to edit not found" }, { status: 400 });
      }
      return Response.json({ ok: true, result: { message_id: body.message_id } });
    },
  });
  return {
    token,
    url: `http://127.0.0.1:${server.port}`,
    calls,
    script,
    gone,
    sends: () => calls.filter((c) => c.method === "sendMessage"),
    edits: () => calls.filter((c) => c.method === "editMessageText"),
    // reset forgets calls, scripted replies and gone ids, and numbers messages from 100 again
    reset: () => {
      calls.length = 0;
      script.length = 0;
      gone.clear();
      nextId = 100;
    },
    stop: () => server.stop(true),
  };
}

// until polls cond every 10 ms and fails the test after ms.
export async function until(cond: () => boolean, what: string, ms = 5000): Promise<void> {
  const end = Date.now() + ms;
  while (!cond()) {
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
    await Bun.sleep(10);
  }
}
