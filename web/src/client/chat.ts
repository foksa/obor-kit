// An agent's chat as a client follows it (/api/v1): the transcript's rows the stream hands over (message events) and the
// pages read back before them, the rule that keeps the rows of one session and reset, and the reader a page holds.
import type { Client, StreamEvent } from "./api";
import type { MessageEvent, MessageRow, MessagesPage, Unavailable } from "./types";

// Chat is an agent's transcript as the client holds it: the session its rows are of ("": none read yet), the rows of
// the lines from start to end (file offsets; end -1: the stream has not said where the file ends yet), whether the
// page that ends at the stream's first end was read (paged), a count of the resets (gen: a page asked before the
// last one is dropped), why the rows are stale ("": current) and why the last page back failed ("": none).
export interface Chat {
  session: string;
  rows: MessageRow[];
  start: number;
  end: number;
  paged: boolean;
  gen: number;
  stale: string;
  failed: string;
}

export const emptyChat = (): Chat =>
  ({ session: "", rows: [], start: -1, end: -1, paged: false, gen: 0, stale: "", failed: "" });

// applyMessage is c after one message event. The first event, a reset or another session starts the chat over at the
// event's end with no rows (the page back from there reads them, nextPage; at end 0 the history is empty, so already
// paged); any other event appends its rows and moves the end.
export function applyMessage(c: Chat, ev: MessageEvent): Chat {
  if (ev.reset || c.end < 0 || ev.session !== c.session) {
    return { ...emptyChat(), session: ev.session, start: ev.end, end: ev.end, paged: ev.end === 0, gen: c.gen + 1 };
  }
  const rows = ev.messages?.length ? [...c.rows, ...ev.messages] : c.rows;
  return { ...c, rows, end: ev.end, stale: "" };
}

// applyPage is c with page p before its rows, p asked in reset count gen: dropped (c unchanged) unless it is of c's
// reset and session and ends where c's rows start.
export function applyPage(c: Chat, p: MessagesPage, gen: number): Chat {
  if (gen !== c.gen || p.session !== c.session || p.end !== c.start) return c;
  return { ...c, rows: [...p.messages, ...c.rows], start: p.start, paged: true, failed: "" };
}

// pageFailed is c with why its page back, asked in reset count gen, failed (c unchanged for an older reset's page).
export function pageFailed(c: Chat, gen: number, why: string): Chat {
  return gen === c.gen ? { ...c, failed: why } : c;
}

// nextPage is the offset the page before c's rows ends at (before=), null when there is none to ask: no end known
// yet, or the rows start at the file's first line.
export function nextPage(c: Chat): number | null {
  return c.end < 0 || c.start <= 0 ? null : c.start;
}

// resumeFrom is what a stream opened again asks to follow from: c's end and session once the stream gave them.
export function resumeFrom(c: Chat): { from?: number; session?: string } {
  return c.end < 0 ? {} : { from: c.end, session: c.session };
}

// ChatReader is one agent's chat as a page follows it: followAgent hands it the stream's events (event: true for a
// message event and an unavailable of the messages read, which are its own) and the stream's state (stale), and the
// view asks for the page before its rows (more: one at a time per reset; a reset asks for its first page itself).
// onChange gets each new Chat.
export interface ChatReader {
  readonly chat: Chat;
  event(e: StreamEvent): boolean;
  stale(why: string): void;
  more(): Promise<void>;
}

export function chatReader(
  client: Client, project: string, agent: string, signal: AbortSignal, onChange: (c: Chat) => void,
): ChatReader {
  let c = emptyChat();
  let asking = -1; // the reset count of the page asked now (-1: none)
  const set = (next: Chat) => {
    if (next === c) return;
    c = next;
    onChange(c);
  };
  async function more() {
    const before = nextPage(c);
    if (before === null || asking === c.gen) return;
    const gen = c.gen;
    asking = gen;
    try {
      const p = await client.messages(project, agent, { before }, signal);
      set(applyPage(c, p, gen));
    } catch (e) {
      if (signal.aborted) return;
      set(pageFailed(c, gen, (e as Error).message));
    } finally {
      if (asking === gen) asking = -1;
    }
  }
  return {
    get chat() { return c; },
    event(e) {
      if (e.event === "unavailable" && (e.data as Unavailable).read === "messages") {
        const u = e.data as Unavailable;
        set({ ...c, stale: u.error || u.code || "unavailable" });
        return true;
      }
      if (e.event !== "message") return false;
      set(applyMessage(c, e.data as MessageEvent));
      if (!c.paged) void more();
      return true;
    },
    stale(why) {
      if (why !== c.stale) set({ ...c, stale: why });
    },
    more,
  };
}
