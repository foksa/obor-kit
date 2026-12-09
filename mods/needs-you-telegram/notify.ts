// The decision: which records push a message, what it says, and the cursor. A record at or before the project's
// cursor is skipped (the feed's cursor rule: handle by seq, idempotently); the cursor moves after the record was
// handled, send failures included.
import type { Project, Rec } from "./feed";
import { parseRecord } from "./feed";
import type { State } from "./state";
import type { Telegram } from "./telegram";

export type NotifyDeps = {
  tg: Pick<Telegram, "send" | "edit">;
  state: State;
  webUrl: string;
  log: (msg: string) => void;
};

const REASON_MAX = 300;
const QUESTION_MAX = 200;

// one line of a phone's width: whitespace collapsed, cut with an ellipsis (the tail keeps the end instead)
export function trim(s: string, max: number, tail = false): string {
  const t = s.replace(/\s+/g, " ").trim();
  if (t.length <= max) return t;
  return tail ? "…" + t.slice(t.length - max + 1) : t.slice(0, max - 1) + "…";
}

// A task key that is a task (T-12, T-12a) gets its page; a project's own key (nightly, disk, review, lane:L-01)
// gets the project's page. Projects may set another task id pattern, which the script cannot read.
export function linkFor(webUrl: string, project: string, task: string): string {
  const p = encodeURIComponent(project);
  return /^[A-Za-z]+-\d+[a-z]?$/.test(task) ? `${webUrl}/#/t/${p}/${encodeURIComponent(task)}` : `${webUrl}/#/p/${p}`;
}

export function needsYouText(project: string, r: Rec, webUrl: string): string {
  const d = typeof r.data === "object" && r.data ? r.data : {};
  const str = (k: string) => (typeof d[k] === "string" ? (d[k] as string) : "");
  const where = [str("lane") && `lane ${str("lane")}`, str("agent")].filter(Boolean).join(" · ");
  return [
    `🔔 ${project} · ${r.task}`,
    where,
    trim(str("reason") || "needs you", REASON_MAX),
    // a blocked pane's reason is "blocked"; what it asks is the question, its last lines
    str("question") && "❓ " + trim(str("question"), QUESTION_MAX, true),
    linkFor(webUrl, project, r.task),
  ]
    .filter(Boolean)
    .join("\n");
}

export const answeredText = (original: string) =>
  original.startsWith("🔔 ") ? "✅ answered · " + original.slice("🔔 ".length) : "✅ answered · " + original;

export async function handleLine(proj: Project, line: string, d: NotifyDeps): Promise<void> {
  const r = parseRecord(line);
  if (!r) {
    d.log(`${proj.name}: unreadable feed line skipped`);
    return;
  }
  if (r.seq <= (d.state.project(proj.path)?.cursor ?? 0)) return;
  if (r.kind === "fact" && r.step === "needs-you") {
    const text = needsYouText(proj.name, r, d.webUrl);
    const id = await d.tg.send(text);
    if (id !== null) d.state.addOpen(proj.path, r.task, { id, text });
    else d.log(`${proj.name}: needs-you ${r.task} (seq ${r.seq}) not sent`);
  } else if (r.kind === "fact" && r.step === "unblocked") {
    for (const sent of d.state.takeOpen(proj.path, r.task)) {
      if (!(await d.tg.edit(sent.id, answeredText(sent.text)))) {
        d.log(`${proj.name}: message ${sent.id} of ${r.task} not edited`); // gone or unchanged: skipped
      }
    }
  }
  d.state.setCursor(proj.path, proj.name, r.seq);
}
