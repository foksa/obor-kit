// The decision: which records push a message or end one, what a message says, and the cursor. A record at or before
// the project's cursor is skipped (the feed's cursor rule: handle by seq, idempotently); the cursor moves after the
// record was handled, send failures included. An agent's wait on the owner (an agent.waiting fact, task msg) is kept
// pending in the state file and pushed once it has stood PUSH_AFTER_MIN minutes; its agent.waiting.ended before then
// drops it unsent, after the push edits its message to answered. While a follower catches up (the records past its
// cursor up to the feed's end at its (re)start), no sweep runs before a record: a wait opened and ended in the
// backlog is dropped unsent however old it stands against the clock, and the sweep after the catch-up pushes only
// waits still open at that boundary.
import type { Project, Rec } from "./feed";
import { parseRecord } from "./feed";
import type { PendingWait, State } from "./state";
import { waitKey } from "./state";
import type { Telegram } from "./telegram";

export type NotifyDeps = {
  tg: Pick<Telegram, "send" | "edit">;
  state: State;
  webUrl: string;
  log: (msg: string) => void;
  now: () => number;
  pushAfterMs: number;
};

const NOTE_MAX = 300;

// one line of a phone's width: whitespace collapsed, cut with an ellipsis (the tail keeps the end instead)
export function trim(s: string, max: number, tail = false): string {
  const t = s.replace(/\s+/g, " ").trim();
  if (t.length <= max) return t;
  return tail ? "…" + t.slice(t.length - max + 1) : t.slice(0, max - 1) + "…";
}

// A task id gets its page; no task (or a key that is no task) gets the project's page, names encoded.
export function linkFor(webUrl: string, project: string, task: string): string {
  const p = encodeURIComponent(project);
  return /^[A-Za-z]+-\d+[a-z]?$/.test(task) ? `${webUrl}/#/t/${p}/${encodeURIComponent(task)}` : `${webUrl}/#/p/${p}`;
}

// waitingText is a wait's message: project, agent and its task, the dialog it waits at, the pane's note or first
// line when the fact carries it, and the obor web link.
export function waitingText(project: string, w: PendingWait, webUrl: string): string {
  const title = [project, w.agent, w.task].filter(Boolean).join(" · ");
  return [`🔔 ${title}`, w.dialog, w.note && trim(w.note, NOTE_MAX), linkFor(webUrl, project, w.task ?? "")]
    .filter(Boolean)
    .join("\n");
}

const markedText = (original: string) => `✅ answered · ` + (original.startsWith("🔔 ") ? original.slice("🔔 ".length) : original);

function dataOf(r: Rec): Record<string, unknown> {
  return typeof r.data === "object" && r.data ? r.data : {};
}

function strOf(d: Record<string, unknown>, k: string): string {
  return typeof d[k] === "string" ? (d[k] as string) : "";
}

// sweepWaits pushes every pending wait of proj that has stood pushAfterMs (by the fact's ts against now), in key
// order; a wait whose send Telegram gave up on stays pending for the next sweep. Live it runs before each record
// and on the quiet-feed poll; at a (re)start it runs once the catch-up to the feed's end is done, never during it.
export async function sweepWaits(proj: Project, d: NotifyDeps): Promise<void> {
  const waits = d.state.waits(proj.path);
  for (const key of Object.keys(waits).sort()) {
    const w = waits[key];
    if (!w || w.sent) continue;
    if (d.now() - w.ts < d.pushAfterMs) continue;
    const text = waitingText(proj.name, w, d.webUrl);
    const id = await d.tg.send(text);
    if (id !== null) {
      d.state.markSent(proj.path, key, { id, text });
      d.log(`${proj.name}: waiting ${w.agent} sent as ${id}`);
    } else {
      d.log(`${proj.name}: waiting ${w.agent} (since ${w.since}) not sent`);
    }
  }
}

// endWait settles one agent.waiting.ended fact: its wait is dropped unsent, or its pushed message edited to answered.
async function endWait(proj: Project, r: Rec, d: NotifyDeps): Promise<void> {
  const data = dataOf(r);
  const agent = strOf(data, "agent");
  if (!agent) return;
  const w = d.state.takeWait(proj.path, waitKey(agent, strOf(data, "since")));
  if (!w) return;
  if (!w.sent) {
    d.log(`${proj.name}: waiting ${agent} ended before the push, dropped`);
    return;
  }
  if (await d.tg.edit(w.sent.id, markedText(w.sent.text))) {
    d.log(`${proj.name}: waiting ${agent} ${w.sent.id} marked agent.waiting.ended`);
  } else {
    d.log(`${proj.name}: message ${w.sent.id} of ${agent} not edited`); // gone or unchanged: skipped
  }
}

export async function handleLine(proj: Project, line: string, d: NotifyDeps, opts: { catchUp?: boolean } = {}): Promise<void> {
  const r = parseRecord(line);
  if (!r) {
    d.log(`${proj.name}: unreadable feed line skipped`);
    return;
  }
  if (r.seq <= (d.state.project(proj.path)?.cursor ?? 0)) return;
  if (!opts.catchUp) await sweepWaits(proj, d); // a wait due by now is pushed before this record's own decision (its ended edits it)
  if (r.kind === "fact" && r.step === "agent.waiting") {
    const data = dataOf(r);
    const agent = strOf(data, "agent");
    if (!agent) {
      d.log(`${proj.name}: agent.waiting fact without an agent (seq ${r.seq}) skipped`);
    } else {
      const since = strOf(data, "since");
      const key = waitKey(agent, since);
      if (!d.state.waits(proj.path)[key]) {
        const ts = Date.parse(r.ts ?? "") || Date.parse(since) || d.now();
        d.state.addWait(
          proj.path,
          key,
          {
            agent,
            task: strOf(data, "task") || undefined,
            pane: strOf(data, "pane") || undefined,
            dialog: strOf(data, "dialog") || undefined,
            note: strOf(data, "note") || undefined,
            since,
            ts,
          },
        );
      }
    }
  } else if (r.kind === "fact" && r.step === "agent.waiting.ended") {
    await endWait(proj, r, d);
  }
  d.state.setCursor(proj.path, proj.name, r.seq);
}
