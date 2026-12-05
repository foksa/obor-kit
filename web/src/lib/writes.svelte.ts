// The console's writes held above the page, one set per project: switching agents keeps their drafts and unresolved
// sends, and a reload restores them from this tab's sessionStorage. An indeterminate send is asked again with its own
// call id every REASK_EVERY_MS for REASK_FOR_MS, then it waits for the owner (Ask again or Discard). The outcomes'
// settle rule lives in client/session.ts; this file keeps the timers and the storage.
import {
  answerOf, dismiss, finish, restoreWrites, settle as settleRule, targetKey, type Target, type Write, type Writes,
  emptyWrites, writeTo, REASK_EVERY_MS, REASK_FOR_MS,
} from "../client/session";
import type { AgentRow } from "../client/types";
import { api } from "./client";

export const writesKey = (project: string): string => "obor-writes:" + project;

// tabStore is this tab's sessionStorage, or null where there is none (a private mode, a browser that refuses it).
function tabStore(): Storage | null {
  try {
    return typeof globalThis.sessionStorage === "undefined" ? null : globalThis.sessionStorage;
  } catch {
    return null;
  }
}

function loadWrites(project: string): Writes {
  try {
    const raw = tabStore()?.getItem(writesKey(project));
    return raw ? restoreWrites(JSON.parse(raw)) : emptyWrites();
  } catch {
    return emptyWrites();
  }
}

function saveWrites(project: string, w: Writes): void {
  try {
    tabStore()?.setItem(writesKey(project), JSON.stringify(w));
  } catch {
    // a tab that keeps no storage keeps the writes in memory
  }
}

// Ask is one indeterminate send's bounded re-ask: when it started and its next tick.
interface Ask {
  start: number;
  timer: ReturnType<typeof setTimeout> | null;
}

// PageWrites is one project's writes above the page. writes is bindable (its setter saves and takes the re-asks);
// last is the newest target the status line shows.
export class PageWrites {
  #w = $state<Writes>(emptyWrites());
  last = $state<Target | null>(null);
  readonly write: Write;
  #asks = new Map<string, Ask>();
  #restored = new Map<string, string>(); // target key -> the call id a restored indeterminate send came back under
  #loaded = false;

  constructor(readonly project: string, write: Write = writeTo(api, project)) {
    this.write = write;
  }

  get writes(): Writes {
    return this.#w;
  }

  set writes(next: Writes) {
    this.#w = next;
    saveWrites(this.project, next);
    this.#observe(next);
  }

  // load reads this project's saved writes once; a restored send waits for the owner instead of asking again by
  // itself.
  load(): void {
    if (this.#loaded) return;
    this.#loaded = true;
    this.#w = loadWrites(this.project);
    for (const [k, s] of Object.entries(this.#w.sent)) {
      if (s.state === "indeterminate") this.#restored.set(k, s.callId);
    }
  }

  // settle applies the outcomes table's rule to the writes as the row and the status read are now.
  settle(row: AgentRow | null, stale: string, now = Date.now()): Writes {
    const next = settleRule(this.#w, row, stale, now);
    if (next !== this.#w) this.writes = next;
    return next;
  }

  // stop ends this page's re-asks (the console is gone).
  stop(): void {
    for (const k of [...this.#asks.keys()]) this.#stop(k);
  }

  #observe(next: Writes): void {
    for (const [k, s] of Object.entries(next.sent)) {
      if (this.#restored.get(k) === s.callId && s.state === "indeterminate") continue;
      this.#restored.delete(k);
      if (s.state !== "indeterminate") this.#stop(k);
      else if (!this.#asks.has(k)) this.#ask(k, s.callId);
    }
    for (const k of [...this.#asks.keys()]) if (!next.sent[k]) this.#stop(k);
    for (const k of [...this.#restored.keys()]) if (!next.sent[k]) this.#restored.delete(k);
  }

  // #ask asks serve again with the send's own call id every REASK_EVERY_MS, within one window of REASK_FOR_MS from
  // the first unanswered answer; after that the send waits for the owner.
  #ask(k: string, id: string): void {
    const ask: Ask = { start: Date.now(), timer: null };
    this.#asks.set(k, ask);
    const tick = async () => {
      if (this.#asks.get(k) !== ask) return;
      const s = this.#w.sent[k];
      if (!s || s.state !== "indeterminate" || s.callId !== id) return this.#stop(k);
      if (Date.now() - ask.start > REASK_FOR_MS) return this.#stop(k);
      const a = await answerOf(this.write(s.target, s.text, s.callId));
      if (this.#asks.get(k) !== ask) return;
      const cur = this.#w.sent[k];
      if (!cur || cur.state !== "indeterminate" || cur.callId !== id) return this.#stop(k);
      this.writes = finish(this.#w, cur.target, cur.callId, a);
      if (this.#w.sent[k]?.state === "indeterminate") ask.timer = setTimeout(tick, REASK_EVERY_MS);
      else this.#stop(k);
    };
    ask.timer = setTimeout(tick, REASK_EVERY_MS);
  }

  #stop(k: string): void {
    const ask = this.#asks.get(k);
    if (!ask) return;
    if (ask.timer !== null) clearTimeout(ask.timer);
    this.#asks.delete(k);
  }
}

const pages = new Map<string, PageWrites>();

// pageWrites is the project's writes above the page: every caller gets the same set, so a switch of agent or page
// keeps its drafts and unresolved sends.
export function pageWrites(project: string, write?: Write): PageWrites {
  let page = pages.get(project);
  if (!page) {
    page = new PageWrites(project, write);
    page.load();
    pages.set(project, page);
  }
  return page;
}
