// An agent list as the picker, the sidebar and the console's header read it: who waits for the owner (serve's
// attention items), each agent's group, word and dot, a project's agents in their groups' order, a filter and a jump
// text, and an agent's status in words.
import type { AgentRow, Attention } from "../client/types";
import { NEEDS_YOU, WAITING, dur } from "./format";

// Waiting is the agents serve says wait for the owner: the list feed's attention items of kind waiting, keyed by
// project and agent (waitingOf). Serve decides it; the page never reads it off a row's status.
export type Waiting = Set<string>;
const key = (project: string, agent: string) => project + "\n" + agent;

export function waitingOf(items: Attention[]): Waiting {
  return new Set(items.filter((a) => a.kind === "waiting" && a.agent).map((a) => key(a.project, a.agent!)));
}

const waits = (r: AgentRow, w: Waiting) => w.has(key(r.project || "", r.name));

// Group is where an agent sits in the picker and the sidebar: waiting for the owner (serve's attention item), then by
// its pane's status working, idle (any other status a running pane has) or stopped (no pane).
export type Group = "waiting" | "working" | "idle" | "stopped";
export const ORDER: Group[] = ["waiting", "working", "idle", "stopped"];

export function groupOf(r: AgentRow, w: Waiting): Group {
  if (waits(r, w)) return "waiting";
  if (!r.status || r.status === "stopped") return "stopped";
  return r.status === "working" ? "working" : "idle";
}

// waitWord is a waiting agent's word beside its name: "dialog" when its pane is blocked at a prompt, "waits"
// otherwise (a wait on the owner); "" for an agent that does not wait.
export function waitWord(r: AgentRow, w: Waiting): string {
  if (!waits(r, w)) return "";
  return r.status === "blocked" ? "dialog" : "waits";
}

// dotState is an agent's status dot: a waiting agent's dialog is the needs-you colour, any other wait the waiting
// one; otherwise its pane's status.
export function dotState(r: AgentRow, w: Waiting): string {
  if (waits(r, w)) return r.status === "blocked" ? "blocked" : "waiting";
  return r.status || "stopped";
}

// sortAgents is rows in their groups' order (waiting, working, idle, stopped), each group in the feed's order.
export function sortAgents(rows: AgentRow[], w: Waiting): AgentRow[] {
  return ORDER.flatMap((g) => rows.filter((r) => groupOf(r, w) === g));
}

// agentsOf is the project's rows of the feed (none read yet: none).
export const agentsOf = (rows: AgentRow[] | null, project: string): AgentRow[] =>
  (rows || []).filter((r) => r.project === project);

// waitingOthers counts the agents waiting in every project (serve's attention items), the shown one left out.
export function waitingOthers(items: Attention[], project: string, agent: string): number {
  return items.filter((a) => a.kind === "waiting" && a.agent && !(a.project === project && a.agent === agent)).length;
}

// matches is whether a filter (lower case, trimmed; "": everything) finds the row by its name, role, task or project.
export function matches(r: AgentRow, q: string): boolean {
  if (!q) return true;
  return [r.name, r.role, r.task || "", r.project || ""].some((f) => f.toLowerCase().includes(q));
}

// findAgent is the agent a jump text names: its exact name (any case) in the shown project, then in any project, then
// the one agent whose name holds the text; null when none or more than one does.
export function findAgent(rows: AgentRow[] | null, text: string, project: string): AgentRow | null {
  const q = text.trim().toLowerCase();
  if (!q) return null;
  const all = rows || [];
  const named = all.filter((r) => r.name.toLowerCase() === q);
  const exact = named.find((r) => r.project === project) || named[0];
  if (exact) return exact;
  const some = all.filter((r) => r.name.toLowerCase().includes(q));
  return some.length === 1 ? some[0] : null;
}

// agentWords is an agent's status in words at now (seconds), as its header and its strip card show it: "no session"
// with no row, "not running" when stopped (or with no pane); "needs you" at a dialog (blocked, whatever else it waits
// on), "waiting for you" on the owner's word (waits), with how long it has waited; working with how long it has worked; any other status as serve
// words it.
export function agentWords(row: AgentRow | null, now: number): string {
  if (!row) return "no session";
  if (!row.status || row.status === "stopped") return "not running";
  const age = (at: number | undefined) => (at ? Math.max(0, now - at) : 0);
  const aged = (word: string, a: number) => (a ? word + " " + dur(a) : word);
  if (row.status === "blocked") return aged(NEEDS_YOU, age(row.since));
  if (row.waits) return aged(WAITING, age(row.waits_since));
  if (row.status === "working" && age(row.since)) return "working " + dur(age(row.since));
  return row.status;
}
