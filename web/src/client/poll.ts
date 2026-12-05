// The long poll: /api/events past a project's cursor. A record past it calls the caller's read, and only a read that
// succeeded moves the cursor past it (a failed one is tried again). No framework: the caller keeps its own state.
import type { Client } from "./api";

const RETRY_MS = 3000; // a failed poll or read is tried again after this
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

export interface Follower {
  // read reads the page again: true once its answer is the one shown, false when it was stopped.
  read: () => Promise<boolean>;
  // polling says whether the poll is connected (false: it failed and is tried again).
  polling: (ok: boolean) => void;
}

// follow polls the project's records until signal aborts.
export async function follow(client: Client, p: string, signal: AbortSignal, f: Follower) {
  let last = 0;
  let target = 0; // the seq a pending read moves the cursor to (0: none pending)
  while (!signal.aborted) {
    if (cursors[p] === undefined) {
      try { await takeCursor(client, p, signal); } catch {
        if (signal.aborted) return;
        f.polling(false);
        await sleep(RETRY_MS);
        continue;
      }
      target = cursors[p];
    }
    if (!target) {
      let page;
      try { page = await client.events(p, cursors[p], signal); } catch {
        if (signal.aborted) return;
        f.polling(false);
        await sleep(RETRY_MS);
        continue;
      }
      if (signal.aborted) return;
      f.polling(true);
      if ((page.seq || 0) <= cursors[p]) continue;
      target = page.seq;
    }
    const wait = BURST_MS - (Date.now() - last);
    if (wait > 0) await sleep(wait);
    if (signal.aborted) return;
    last = Date.now();
    try {
      if (!(await f.read())) return;
      advance(p, target);
      target = 0;
    } catch {
      if (signal.aborted) return;
      await sleep(RETRY_MS);
    }
  }
}
