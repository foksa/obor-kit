// The decision: which records push a message or end one, what a message says, and the per-project cursor (keyed
// by the record's `project`). A record at or before its project's cursor is skipped (the feed's cursor rule:
// handle by seq, idempotently); the cursor moves after the record was handled, send failures included. An
// agent's wait on the owner (an agent.waiting fact, task msg) is kept pending in the state file and pushed once
// it has stood PUSH_AFTER_MIN minutes; its agent.waiting.ended before then drops it unsent, after the push edits
// its message to answered. While a project catches up (its records in the current child before its caught_up
// line), records are applied with no sweep before them: a wait opened and ended in that backlog is dropped
// unsent however old it stands against the clock. At the project's caught_up line, its seq is stored as the
// cursor and that project's waits are swept, which pushes only waits still open at that boundary. A joined
// or left membership line sweeps nothing and never moves a saved cursor backwards.
import type { Rec } from "./feed";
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

// webBase is the link's base: OBOR_WEB_URL from the environment, without trailing slashes; "" when it is unset and
// messages carry no link.
export function webBase(env: string | undefined): string {
  return (env ?? "").replace(/\/+$/, "");
}

// A task id gets its page; no task (or a key that is no task) gets the project's page, names encoded. No base
// gives no link.
export function linkFor(webUrl: string, project: string, task: string): string {
  if (!webUrl) return "";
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

// sweepWaits pushes every pending wait that has stood pushAfterMs (by the fact's ts against now), in key order
// within each project: one project's when `project` is given, every project's otherwise. A wait whose send
// Telegram gave up on stays pending for the next sweep. Live it runs before each record (its own project), at
// a project's caught_up line and on the quiet-feed poll for caught-up projects; during a project's catch-up
// it does not run for that project.
export async function sweepWaits(d: NotifyDeps, project?: string): Promise<void> {
  for (const name of project ? [project] : d.state.projectNames()) {
    const waits = d.state.waits(name);
    for (const key of Object.keys(waits).sort()) {
      const w = waits[key];
      if (!w || w.sent) continue;
      if (d.now() - w.ts < d.pushAfterMs) continue;
      const text = waitingText(name, w, d.webUrl);
      const id = await d.tg.send(text);
      if (id !== null) {
        d.state.markSent(name, key, { id, text });
        d.log(`${name}: waiting ${w.agent} sent as ${id}`);
      } else {
        d.log(`${name}: waiting ${w.agent} (since ${w.since}) not sent`);
      }
    }
  }
}

// endWait settles one agent.waiting.ended fact: its wait is dropped unsent, or its pushed message edited to answered.
async function endWait(name: string, r: Rec, d: NotifyDeps): Promise<void> {
  const data = dataOf(r);
  const agent = strOf(data, "agent");
  if (!agent) return;
  const w = d.state.takeWait(name, waitKey(agent, strOf(data, "since")));
  if (!w) return;
  if (!w.sent) {
    d.log(`${name}: waiting ${agent} ended before the push, dropped`);
    return;
  }
  if (await d.tg.edit(w.sent.id, markedText(w.sent.text))) {
    d.log(`${name}: waiting ${agent} ${w.sent.id} marked agent.waiting.ended`);
  } else {
    d.log(`${name}: message ${w.sent.id} of ${agent} not edited`); // gone or unchanged: skipped
  }
}

export async function handleLine(line: string, d: NotifyDeps, opts: { catchUp?: boolean } = {}): Promise<void> {
  const r = parseRecord(line);
  if (!r) {
    d.log(`unreadable feed line skipped`);
    return;
  }
  const name = typeof r.project === "string" ? r.project : "";
  if (!name) {
    d.log(`feed line without a project (seq ${r.seq}) skipped`);
    return;
  }
  if (r.kind === "feed" && r.step === "caught_up") {
    // The caught_up seq is a correct cursor even when no record was printed (0 at an empty project's end), so
    // store it (never moving a saved cursor back) and sweep this project.
    const held = d.state.project(name);
    if (!held || r.seq > held.cursor) d.state.setCursor(name, r.seq);
    await sweepWaits(d, name);
    return;
  }
  if (r.kind === "feed" && (r.step === "joined" || r.step === "left")) {
    // Membership lines sweep nothing (the follower drops the project from its caught-up set on either line,
    // until its next caught_up). Each seq is a correct cursor — joined's is the cursor the feed starts after,
    // left's the last seq it printed — so store it only past the saved one, never back.
    const held = d.state.project(name);
    if (!held || r.seq > held.cursor) d.state.setCursor(name, r.seq);
    return;
  }
  if (r.seq <= (d.state.project(name)?.cursor ?? 0)) return;
  if (!d.state.project(name)) d.state.setCursor(name, 0); // first record of a project the state does not hold yet
  if (!opts.catchUp) await sweepWaits(d, name); // a wait due by now is pushed before this record's own decision (its ended edits it)
  if (r.kind === "fact" && r.step === "agent.waiting") {
    const data = dataOf(r);
    const agent = strOf(data, "agent");
    if (!agent) {
      d.log(`${name}: agent.waiting fact without an agent (seq ${r.seq}) skipped`);
    } else {
      const since = strOf(data, "since");
      const key = waitKey(agent, since);
      const held = d.state.waits(name)[key];
      if (!held?.sent) {
        // A second fact of a pending wait (its ask was replaced or ended) updates its text; the push stays timed from the first.
        const ts = held?.ts ?? (Date.parse(r.ts ?? "") || Date.parse(since) || d.now());
        d.state.addWait(
          name,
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
    await endWait(name, r, d);
  }
  d.state.setCursor(name, r.seq);
}
