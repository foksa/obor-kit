// The list feed (/api/v1/feed/stream) as the shell reads it: every project's agent rows and the attention items, one
// stream for the sidebar's Agents group, the console header's waiting badge, the agent picker and the jump box, and
// each project's newest record seq (its cursor event), which tells a project's Live read when to read again
// (watchCursor). It is the page's one stream besides an agent page's own. The first hold opens the stream, the last
// release closes it; a stream that ends, breaks or is refused is opened again after RETRY_MS, and the rows it showed
// stay until the next agents event.
import { api } from "./client";
import type { StreamEvent } from "../client/api";
import type { CursorWatch } from "../client/poll";
import type { AgentRow, Attention, FeedCursor } from "../client/types";

const RETRY_MS = 3000;

// feed is the stream's last agents and attention events (rows null: none read yet) and why it is not open now ("":
// open, or not started).
export const feed = $state<{ rows: AgentRow[] | null; items: Attention[]; error: string }>({
  rows: null, items: [], error: "",
});

// seqs is each project's last cursor event while the stream is held; open is whether the stream answers (null: not
// known yet); watchers are watchCursor's.
const seqs: Record<string, number> = {};
let open: boolean | null = null;
const watchers = new Set<{ project: string; w: CursorWatch }>();

function setOpen(ok: boolean) {
  if (open === ok) return;
  open = ok;
  for (const x of watchers) x.w.open(ok);
}

// applyFeed is one feed event into the store: agents and attention replace their list; cursor is told to its
// project's watchers; unavailable names a project whose state could not be read (its rows come without status), which
// the rows already show.
export function applyFeed(e: StreamEvent): void {
  if (e.event === "cursor") {
    const c = e.data as FeedCursor;
    seqs[c.project] = c.seq;
    for (const x of watchers) if (x.project === c.project) x.w.seq(c.seq);
    return;
  }
  if (e.event === "agents") feed.rows = (e.data as AgentRow[]) || [];
  else if (e.event === "attention") feed.items = (e.data as Attention[]) || [];
  else return;
  feed.error = "";
}

let holders = 0;
let ctl: AbortController | null = null;

async function run(signal: AbortSignal) {
  while (!signal.aborted) {
    // A hidden page lets the stream go: it waits here, its rows as they were and its open state closed, until the page is
    // visible again; the stream then sends every value anew.
    const hold = await api.held(signal);
    if (signal.aborted) return;
    try {
      await api.feed((e) => {
        setOpen(true);
        applyFeed(e);
      }, AbortSignal.any([signal, hold]));
      if (!hold.aborted) feed.error = "the agents feed ended";
    } catch (e) {
      if (signal.aborted) return;
      if (!hold.aborted) feed.error = (e as Error).message;
    }
    if (hold.aborted) {
      // The rows stay as they were, but the feed answers no more: not live until the stream sends again.
      feed.error = "the page is hidden: the feed is let go";
      setOpen(false);
      continue;
    }
    setOpen(false);
    await new Promise<void>((r) => {
      const t = setTimeout(r, RETRY_MS);
      signal.addEventListener("abort", () => { clearTimeout(t); r(); }, { once: true });
    });
  }
}

// holdFeed keeps the feed open until the function it returns is called (a second call does nothing).
export function holdFeed(): () => void {
  if (holders++ === 0) {
    ctl = new AbortController();
    void run(ctl.signal);
  }
  let held = true;
  return () => {
    if (!held) return;
    held = false;
    if (--holders === 0) {
      ctl?.abort();
      ctl = null;
      open = null;
      for (const k of Object.keys(seqs)) delete seqs[k];
    }
  };
}

// watchCursor holds the feed and tells w each cursor event of project, and whether the stream answers, until the
// function it returns is called: at once what is known (the stream's state, the project's last seq), then each change.
export function watchCursor(project: string, w: CursorWatch): () => void {
  const x = { project, w };
  watchers.add(x);
  const release = holdFeed();
  if (open !== null) w.open(open);
  if (seqs[project] !== undefined) w.seq(seqs[project]);
  return () => {
    watchers.delete(x);
    release();
  };
}
