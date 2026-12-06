// Following a project's records: a feed of cursors (the list feed's cursor event, /api/v1/feed/stream) names the
// project's newest seq; a seq past the project's cursor calls the caller's read, and only a read that succeeded moves
// the cursor past it (a failed one is tried again). No framework: the caller keeps its own state and hands in the feed.
import type { Client } from "./api";

const RETRY_MS = 3000; // a failed cursor read or read is tried again after this
const BURST_MS = 1200; // a burst of records reads once

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

const cursors: Record<string, number> = {}; // project → the newest seq its pages are read past; only moves forward
function advance(project: string, seq: number) {
  if (cursors[project] === undefined || seq > cursors[project]) cursors[project] = seq;
}

// takeCursor reads the project's newest record's seq (/api/cursor), not its view.
export async function takeCursor(client: Client, project: string, signal: AbortSignal) {
  advance(project, (await client.cursor(project, signal)).seq || 0);
}

// CursorWatch is what a feed of cursors tells one project's follower: each newest seq it names for the project, and
// whether the feed is open (false: it broke and is opened again).
export interface CursorWatch {
  seq: (n: number) => void;
  open: (ok: boolean) => void;
}

// Cursors is a feed of cursors: it tells w about project until the function it returns is called.
export type Cursors = (project: string, w: CursorWatch) => () => void;

export interface Follower {
  // read reads the page again: true once its answer is the one shown, false when it was stopped.
  read: () => Promise<boolean>;
  // polling says whether the feed is open (false: it failed and is opened again).
  polling: (ok: boolean) => void;
}

// follow reads the page again each time the feed names a seq of project p past its cursor, until signal aborts.
export async function follow(client: Client, p: string, signal: AbortSignal, f: Follower, feed: Cursors) {
  let seen = 0; // the newest seq the feed named for p
  let wake = () => {};
  const off = feed(p, {
    seq: (n) => {
      if (n <= seen) return;
      seen = n;
      wake();
    },
    open: (ok) => f.polling(ok),
  });
  const onAbort = () => wake();
  signal.addEventListener("abort", onAbort, { once: true });
  let last = 0;
  let taken = false; // the cursor was taken here, after the page's read: the page is read once more
  try {
    while (!signal.aborted) {
      if (cursors[p] === undefined) {
        try { await takeCursor(client, p, signal); } catch {
          if (signal.aborted) return;
          await sleep(RETRY_MS);
          continue;
        }
        taken = true;
      }
      if (!taken && seen <= cursors[p]) {
        await new Promise<void>((r) => (wake = r));
        continue;
      }
      const target = Math.max(seen, cursors[p]);
      const wait = BURST_MS - (Date.now() - last);
      if (wait > 0) await sleep(wait);
      if (signal.aborted) return;
      last = Date.now();
      try {
        if (!(await f.read())) return;
        advance(p, target);
        taken = false;
      } catch {
        if (signal.aborted) return;
        await sleep(RETRY_MS);
      }
    }
  } finally {
    off();
    signal.removeEventListener("abort", onAbort);
  }
}
