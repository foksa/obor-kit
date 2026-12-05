// The console's writes held above the page, one set per project for the tab's life: switching agents keeps their
// drafts and unresolved sends, and a reload restores them from this tab's sessionStorage. The store owns the writes'
// lifecycle: a page only feeds it its agent's status reads (observe); the store settles the outcomes on that evidence
// after every change, keeps one timer for the next deadline (a done line, a blocked refusal's fallback, a re-ask) and
// asks an indeterminate send again with its own call id every REASK_EVERY_MS within REASK_FOR_MS of its first
// indeterminate answer, then it waits for the owner (Ask again or Discard). A page subscribes its agent while it lives:
// an agent's evidence is fresh only while some page subscribes to it, so the last unsubscribe marks its last row stale
// and no rule or timer settles a write on a row nobody reads. The rules live in client/session.ts.
import {
  answerOf, emptyWrites, finish, markStale, nextAsk, nextDeadline, noEvidence, observe as observeRule, restoreWrites,
  settle, writeTo, REASK_FOR_MS, type Evidence, type Write, type Writes,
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

// loadWrites is the project's saved writes; a save this tab cannot read is dropped (it is the tab's scratch).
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

// Ask is one indeterminate send's re-ask: the send it belongs to (call id and first indeterminate time), its next ask
// (ms; 0: its window has no step left) and whether an ask is on its way.
interface Ask {
  id: string;
  at: number;
  next: number;
  busy: boolean;
}

// PageWrites is one project's writes above the page. writes is bindable: its setter keeps the new writes, settled on
// the evidence the store holds, and saves them.
export class PageWrites {
  #w = $state<Writes>(emptyWrites());
  #ev: Evidence = noEvidence();
  #subs = new Map<string, number>(); // agent -> the pages observing it now
  readonly write: Write;
  #asks = new Map<string, Ask>(); // target key -> its send's re-ask
  #timer: ReturnType<typeof setTimeout> | null = null;
  #due = 0;
  #loaded = false;

  constructor(readonly project: string, write: Write = writeTo(api, project)) {
    this.write = write;
  }

  get writes(): Writes {
    return this.#w;
  }

  set writes(next: Writes) {
    this.#apply(next);
  }

  // load reads this project's saved writes once; a restored indeterminate send waits for the owner (its window is
  // over) instead of being asked again by itself.
  load(): void {
    if (this.#loaded) return;
    this.#loaded = true;
    this.#w = loadWrites(this.project);
    this.#apply(this.#w);
  }

  // subscribe is a page observing agent: its evidence is fresh for as long as at least one page subscribes.
  subscribe(agent: string): void {
    this.#subs.set(agent, (this.#subs.get(agent) ?? 0) + 1);
  }

  // unsubscribe is a page leaving agent: the last one makes the agent's evidence stale, so its last row settles
  // nothing (and its timers settle nothing) until a new subscription reads it fresh.
  unsubscribe(agent: string): void {
    const n = (this.#subs.get(agent) ?? 0) - 1;
    if (n > 0) {
      this.#subs.set(agent, n);
      return;
    }
    this.#subs.delete(agent);
    this.#ev = markStale(this.#ev, agent, "no page observes it");
  }

  // observe takes one status read of agent (a stream event: the session's row and its status staleness) as evidence
  // and settles the writes on it. A read while no page subscribes to the agent (a late event of a destroyed page) is
  // no evidence.
  observe(agent: string, row: AgentRow | null, stale: string): void {
    if (!this.#subs.get(agent)) return;
    this.#ev = observeRule(this.#ev, agent, row, stale, Date.now());
    this.#apply(this.#w);
  }

  // #apply keeps next settled as of now, saves it when it changed, and schedules the next deadline.
  #apply(next: Writes): void {
    const now = Date.now();
    next = settle(next, this.#ev, now);
    if (next !== this.#w) {
      this.#w = next;
      saveWrites(this.project, next);
    }
    this.#schedule(now);
  }

  // #schedule brings the re-asks in line with the sends (a new indeterminate send, or one answered indeterminate
  // after Ask again, gets its window from its first indeterminate answer) and keeps the one timer at the next deadline.
  #schedule(now: number): void {
    const sent = this.#w.sent;
    for (const k of [...this.#asks.keys()]) if (sent[k]?.state !== "indeterminate") this.#asks.delete(k);
    let due = nextDeadline(this.#w, now);
    for (const [k, s] of Object.entries(sent)) {
      if (s.state !== "indeterminate") continue;
      let a = this.#asks.get(k);
      if (!a || a.id !== s.callId || a.at !== s.at) {
        a = { id: s.callId, at: s.at, next: nextAsk(s, now), busy: false };
        this.#asks.set(k, a);
      }
      if (!a.busy && a.next && (!due || a.next < due)) due = a.next;
    }
    if (due === this.#due && this.#timer !== null) return;
    if (this.#timer !== null) clearTimeout(this.#timer);
    this.#timer = null;
    this.#due = due;
    if (!due) return;
    this.#timer = setTimeout(() => {
      this.#timer = null;
      this.#fire();
    }, Math.max(0, due - now));
  }

  // #fire is the deadline: the re-asks due now go, and the writes settle again on the evidence held.
  #fire(): void {
    const now = Date.now();
    for (const [k, a] of this.#asks) {
      if (a.busy || !a.next || a.next > now) continue;
      if (now - a.at > REASK_FOR_MS) a.next = 0;
      else void this.#ask(k, a, now);
    }
    this.#apply(this.#w);
  }

  // #ask asks serve again with the send's own call id; its answer is recorded on the writes as they are when it comes,
  // while the send is still that call and unanswered (pending again after Ask again, or indeterminate).
  async #ask(k: string, a: Ask, now: number): Promise<void> {
    const s = this.#w.sent[k];
    a.busy = true;
    const answer = await answerOf(this.write(s.target, s.text, s.callId));
    a.busy = false;
    a.next = nextAsk({ ...s, at: a.at }, now);
    const cur = this.#w.sent[k];
    if (cur?.callId !== a.id || (cur.state !== "indeterminate" && cur.state !== "pending")) return this.#apply(this.#w);
    this.#apply(finish(this.#w, cur.target, cur.callId, answer));
  }
}

const pages = new Map<string, PageWrites>();

// pageWrites is the project's writes above the page: every caller gets the same set for the tab's life, so a switch of
// agent or page keeps its drafts, its unresolved sends and their re-asks.
export function pageWrites(project: string, write?: Write): PageWrites {
  let page = pages.get(project);
  if (!page) {
    page = new PageWrites(project, write);
    page.load();
    pages.set(project, page);
  }
  return page;
}
