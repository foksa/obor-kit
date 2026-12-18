// A minimal Telegram Bot API client: sendMessage and editMessageText over fetch, each call with a timeout (30 s by
// default; a call that long-polls gets a timeout longer than the poll). A 429 or 5xx (and a network error, a timeout
// included) is retried with backoff, a 429 after the `retry_after` Telegram names; any other answer, or the last
// failed try, is logged and given up: a lost push is better than a stuck feed. A 2xx whose body cannot be read (a
// timeout, a broken stream, not JSON) is a network error, not a success. The token is in the URL, so it is never
// logged.
export type TelegramOptions = {
  token: string;
  chatId: string;
  baseUrl?: string; // injected by tests
  sleep?: (ms: number) => Promise<void>;
  log?: (msg: string) => void;
  attempts?: number;
  backoffMs?: number; // the first backoff, doubled per try
  timeoutMs?: number; // per call, default 30 s
};

type Reply = { ok?: boolean; description?: string; parameters?: { retry_after?: number }; result?: { message_id?: number } };

function timedOut(e: unknown): boolean {
  return (e as { name?: string } | null)?.name === "TimeoutError";
}

export class Telegram {
  private base: string;
  private sleep: (ms: number) => Promise<void>;
  private log: (msg: string) => void;
  private attempts: number;
  private backoffMs: number;
  private timeoutMs: number;

  constructor(private o: TelegramOptions) {
    this.base = (o.baseUrl ?? "https://api.telegram.org").replace(/\/+$/, "");
    this.sleep = o.sleep ?? ((ms) => new Promise((r) => setTimeout(r, ms)));
    this.log = o.log ?? (() => {});
    this.attempts = o.attempts ?? 4;
    this.backoffMs = o.backoffMs ?? 1000;
    this.timeoutMs = o.timeoutMs ?? 30_000;
  }

  // send returns the new message's id, or null when it gave up.
  async send(text: string): Promise<number | null> {
    const r = await this.call("sendMessage", { chat_id: this.o.chatId, text, disable_web_page_preview: true });
    return r?.result?.message_id ?? null;
  }

  // edit reports whether the message was edited (false: gone, unchanged or given up; logged).
  async edit(messageId: number, text: string): Promise<boolean> {
    const r = await this.call("editMessageText", {
      chat_id: this.o.chatId,
      message_id: messageId,
      text,
      disable_web_page_preview: true,
    });
    return r !== null;
  }

  private scrub(s: string): string {
    return s.split(this.o.token).join("<token>");
  }

  private async call(method: string, body: object): Promise<Reply | null> {
    for (let i = 1; i <= this.attempts; i++) {
      let status = 0;
      let reply: Reply = {};
      try {
        const res = await fetch(`${this.base}/bot${this.o.token}/${method}`, {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify(body),
          signal: AbortSignal.timeout(this.timeoutMs),
        });
        status = res.status;
        try {
          reply = (await res.json()) as Reply;
        } catch (e) {
          // A 2xx whose body fails (timeout, broken stream, not JSON) is a network error: logged, status 0 and
          // retried as one. A 429, 5xx or 4xx with an unreadable body keeps its handling by status, except a
          // timeout, which is a network error too.
          if (res.ok || timedOut(e)) {
            status = 0;
            throw e;
          }
          reply = {};
        }
        if (res.ok && reply.ok !== false) return reply;
      } catch (e) {
        this.log(`telegram ${method}: ${this.scrub(String((e as Error)?.message ?? e))}`);
      }
      const retryable = status === 0 || status === 429 || status >= 500;
      if (!retryable || i === this.attempts) {
        this.log(`telegram ${method}: gave up (http ${status || "none"}: ${this.scrub(reply.description ?? "")})`);
        return null;
      }
      const wait = status === 429 && reply.parameters?.retry_after ? reply.parameters.retry_after * 1000 : this.backoffMs * 2 ** (i - 1);
      this.log(`telegram ${method}: http ${status || "none"}, retry in ${wait} ms`);
      await this.sleep(wait);
    }
    return null;
  }
}
