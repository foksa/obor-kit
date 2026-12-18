// Live data: a page's read, kept current. A project's read follows the list feed's cursor event for its project (no
// request of its own stays open: the feed is the page's one stream) — a record past the cursor reads the page again —
// and every page reads itself again every few seconds (an agent's pane, serve's connection and a running command log
// no record). An answer that lands after a later-started read is dropped, so an older read never replaces a newer one.
import { follow, takeCursor } from "../client/poll";
import { api } from "./client";
import { watchCursor } from "./feed.svelte";

const REFRESH_MS = 5000; // the shown page is read again this often, unless its Live names its own interval

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

// mark is the live mark in the top bar: on, or why not. It is the worst of every running Live's own state (the
// sidebar's and the shown page's), so a healthy sidebar never hides a page's failed refresh or lost feed; a stopped
// Live (a page navigated away from) does not count.
export const mark = $state<{ state: "on" | "stale" | "off"; text: string }>({ state: "off", text: "" });

type Own = "" | "on" | "refresh failed" | "reconnecting"; // "": not read yet
const rank: Record<Own, number> = { "": 0, on: 1, "refresh failed": 2, reconnecting: 3 };
const running = new Set<Live<unknown>>();
function remark() {
  let worst: Own = "";
  for (const l of running) if (rank[l.own] > rank[worst]) worst = l.own;
  if (worst === "") Object.assign(mark, { state: "off", text: "" });
  else if (worst === "on") Object.assign(mark, { state: "on", text: "live" });
  else Object.assign(mark, { state: "stale", text: worst });
}

export class Live<T> {
  data = $state<T | null>(null);
  error = $state<string>("");
  // at is when data was last read (ms); a page that edits uses it to know its data is fresh.
  at = $state(0);

  private ctl: AbortController | null = null;
  private started = 0;
  private painted = 0;
  private poll = true;
  private drawn = false;
  // own is this Live's part of the top bar's mark.
  own: Own = "";

  constructor(private load: (signal: AbortSignal) => Promise<T>, private project = "", private every = REFRESH_MS) {}

  // read reads the page now; true once its answer is the one shown (or a newer one is).
  async read(): Promise<boolean> {
    const ctl = this.ctl;
    if (!ctl) return false;
    const ticket = ++this.started;
    try {
      const d = await this.load(ctl.signal);
      if (ctl.signal.aborted) return false;
      if (ticket < this.painted) return true;
      this.painted = ticket;
      this.data = d;
      this.error = "";
      this.at = Date.now();
      this.drawn = true;
      return true;
    } catch (e) {
      if (ctl.signal.aborted) return false;
      if (ticket >= this.painted) this.error = (e as Error).message;
      this.drawn = false;
      throw e;
    } finally {
      this.mark();
    }
  }

  start() {
    this.ctl = new AbortController();
    running.add(this as Live<unknown>);
    const ctl = this.ctl;
    (async () => {
      // The cursor is taken before the first read: a record that lands between the two reads the page again.
      if (this.project) {
        try { await takeCursor(api, this.project, ctl.signal); } catch { /* kept, or taken by follow */ }
      }
      try { await this.read(); } catch { /* shown as the page's error */ }
      if (ctl.signal.aborted) return;
      if (this.project) void this.events(ctl);
      void this.refresh(ctl);
    })();
  }

  stop() {
    this.ctl?.abort();
    this.ctl = null;
    running.delete(this as Live<unknown>);
    remark();
  }

  private mark() {
    this.own = !this.poll ? "reconnecting" : !this.drawn ? "refresh failed" : "on";
    remark();
  }

  private async refresh(ctl: AbortController) {
    while (!ctl.signal.aborted) {
      await sleep(this.every);
      if (ctl.signal.aborted) return;
      try { await this.read(); } catch { /* marked stale */ }
    }
  }

  // events follows the feed's cursor for the project (client/poll): a record past the cursor reads the page again.
  private events(ctl: AbortController) {
    return follow(api, this.project, ctl.signal, {
      read: () => this.read(),
      polling: (ok) => { this.poll = ok; this.mark(); },
    }, watchCursor);
  }
}
