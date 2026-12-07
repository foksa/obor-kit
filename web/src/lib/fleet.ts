// fleet.ts: what the nav and the fleet page read of /api/projects: a project's state dot and Needs you count, the agents
// at work as the fleet page lists them, and the agents waiting on the owner as a project's card words them.
import { NEEDS_YOU, WAITING, relText, roleName } from "./format";
import type { ProjectsEntry, Role, Waiting } from "../client/types";

// ProjectState is a project's dot in the nav: the worst of its facts first, then whether anything works in it.
export type ProjectState = "fail" | "down" | "needs-you" | "waiting" | "working" | "free";

// blockedOf is a project's agents blocked at a dialog: they need the owner (one that also has a recorded wait is here).
export const blockedOf = (p: ProjectsEntry): Waiting[] => (p.waiting || []).filter((w) => w.blocked);

// ownerWaitsOf is a project's agents with a recorded wait on the owner and no dialog: they wait for the owner.
export const ownerWaitsOf = (p: ProjectsEntry): Waiting[] => (p.waiting || []).filter((w) => !w.blocked);

// needsYouOf is a project's Needs you count: serve's needs-you facts plus its agents blocked at a dialog.
export const needsYouOf = (p: ProjectsEntry): number => p.needs_you + blockedOf(p).length;

// projectState is a project's state dot: fail (its view could not be built), serve down, needs you (a needs-you record
// or an agent blocked at a dialog), waiting (an agent's recorded wait on the owner), working (a busy lane or an agent
// at work, the lead included: the overview's working count) and free otherwise. The busy/total beside the name stays a
// lane count.
export function projectState(p: ProjectsEntry): ProjectState {
  if (p.error) return "fail";
  if (!p.up) return "down";
  if (needsYouOf(p) > 0) return "needs-you";
  if (ownerWaitsOf(p).length > 0) return "waiting";
  if (p.busy > 0 || p.working > 0) return "working";
  return "free";
}

// FleetRole is one row of the fleet page's agents at work: its project, the agent's role and the role as the row words
// it ("lead", "deep dive").
export interface FleetRole {
  project: string;
  role: Role;
  label: string;
}

// fleetRoles is every project's agents at work as the fleet page's rows, /api/projects' list as it is (a lead row
// included, and only while it works).
export function fleetRoles(ps: ProjectsEntry[]): FleetRole[] {
  return ps.flatMap((p) => (p.roles || []).map((role) => ({ project: p.name, role, label: roleName(role.role) })));
}

// waitingText is a waiting agent's line on its project's card at t (epoch seconds): "needs you: <agent> <age>" at a
// dialog, "waiting for you: <agent> <age>" for a recorded wait (no age when since is unknown).
export function waitingText(w: Waiting, t: number): string {
  return (w.blocked ? NEEDS_YOU : WAITING) + ": " + w.agent + (w.since ? " " + relText(w.since, "for", t) : "");
}

// waitingState is a waiting agent's pill state: needs-you at a dialog, waiting for a recorded wait.
export const waitingState = (w: Waiting): "needs-you" | "waiting" => (w.blocked ? "needs-you" : "waiting");

// waitingTitle is a waiting agent's link title: its role and lane, then the pane's dialog (with its note, when it has
// one), serve's recorded wait on the owner (its why), or both, the dialog first.
export function waitingTitle(w: Waiting): string {
  const who = w.role + (w.lane ? " on " + w.lane : "");
  const parts: string[] = [];
  if (w.blocked) parts.push("its pane waits at a prompt" + (w.note ? ": " + w.note : ""));
  if (w.waits) parts.push(w.waits_why || "waits on the owner");
  return who + ": " + parts.join(" · ");
}

// SIDEBAR_NEEDS is how many needs-you agents a project lists in the sidebar before "+N more".
export const SIDEBAR_NEEDS = 5;

// whyWord is a blocked agent's short why in the sidebar: what it waits at (question, permission, trust), else dialog.
export const whyWord = (w: Waiting): string => w.at || "dialog";

// SidebarNeeds is a project's needs-you agents as the sidebar lists them: the first shown and how many more there are.
export interface SidebarNeeds {
  shown: Waiting[];
  more: number;
}

// sidebarNeeds is a project's agents blocked at a dialog (blockedOf) as the sidebar lists them: longest waiting first
// (since; unknown last), then by name, at most SIDEBAR_NEEDS and the count of the rest. The lead is left out when the
// project is shown (its Lead item stands for it) and kept when not.
export function sidebarNeeds(p: ProjectsEntry, withLead: boolean): SidebarNeeds {
  const all = blockedOf(p)
    .filter((w) => withLead || w.role !== "lead")
    .sort((a, b) => (a.since || Infinity) - (b.since || Infinity) || (a.agent < b.agent ? -1 : a.agent > b.agent ? 1 : 0));
  return { shown: all.slice(0, SIDEBAR_NEEDS), more: Math.max(0, all.length - SIDEBAR_NEEDS) };
}
