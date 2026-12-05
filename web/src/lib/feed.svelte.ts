// The list feed (/api/v1/feed/stream) as the shell reads it: every project's agent rows and the attention items, one
// stream for the sidebar's Agents group, the console header's waiting badge, the agent picker and the jump box. The
// first hold opens the stream, the last release closes it; a stream that ends, breaks or is refused is opened again
// after RETRY_MS, and the rows it showed stay until the next agents event.
import { api } from "./client";
import type { StreamEvent } from "../client/api";
import type { AgentRow, Attention } from "../client/types";

const RETRY_MS = 3000;

// feed is the stream's last agents and attention events (rows null: none read yet) and why it is not open now ("":
// open, or not started).
export const feed = $state<{ rows: AgentRow[] | null; items: Attention[]; error: string }>({
  rows: null, items: [], error: "",
});

// applyFeed is one feed event into the store: agents and attention replace their list; unavailable names a project
// whose state could not be read (its rows come without status), which the rows already show.
export function applyFeed(e: StreamEvent): void {
  if (e.event === "agents") feed.rows = (e.data as AgentRow[]) || [];
  else if (e.event === "attention") feed.items = (e.data as Attention[]) || [];
  else return;
  feed.error = "";
}

let holders = 0;
let ctl: AbortController | null = null;

async function run(signal: AbortSignal) {
  while (!signal.aborted) {
    try {
      await api.feed(applyFeed, signal);
      feed.error = "the agents feed ended";
    } catch (e) {
      if (signal.aborted) return;
      feed.error = (e as Error).message;
    }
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
    }
  };
}
