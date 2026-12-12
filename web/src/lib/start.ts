// The start page: which page "/" shows (fleetMode), README's "First steps" as steps (stepsOf), and what each step shows
// of a project set up meanwhile (stepStates, whereText). Pure functions of the current reads: nothing is remembered.
import { href } from "./route";
import type { Tone } from "./format";
import type { HelpSection, Machine, ProjectsEntry, ProjectView, TaskRow } from "../client/types";

export type FleetMode = "loading" | "list" | "stopped" | "start";

// fleetMode is what "/" shows. With a project it is the list, and the machine is not asked. With none it waits for the
// machine's answer: a project that runs (started between the two reads) comes with the next projects read, stopped
// ones are named, and a machine with neither gets the start page. started is a page that shows the start page already:
// it stays there when a project registers, and only stopped projects and no other take it away.
export function fleetMode(projects: ProjectsEntry[] | null, machine: Machine | null, started: boolean): FleetMode {
  if (!projects) return "loading";
  if (projects.length) return started ? "start" : "list";
  if (machine?.stopped.length && !machine.running) return "stopped";
  if (started) return "start";
  return !machine || machine.running ? "loading" : "start";
}

// FIRST_STEPS and REQUIREMENTS are the README sections the steps are made of.
export const FIRST_STEPS = "First steps";
export const REQUIREMENTS = "Requirements";

// Part is a piece of a step: markdown, a command to run, or a text to paste.
export interface StepPart {
  kind: "text" | "command" | "paste";
  text: string;
}

export interface Step {
  title: string;
  parts: StepPart[];
}

// FENCES is what a fenced block of a step is, by its language; a block of any other stays in the step's markdown.
const FENCES: Record<string, StepPart["kind"]> = { sh: "command", text: "paste" };

// LISTED is the sentence that points at the Requirements section: the page shows the section's list in its place.
const LISTED = /[^.\n]*\]\(#requirements\)[^.\n]*\.[ \t]*/;

// stepsOf is README's First steps as steps: each "###" heading with its text, its commands and its texts to paste, in
// order. None when the section is missing or has no such heading.
export function stepsOf(sections: HelpSection[]): Step[] {
  const body = (title: string) => sections.find((s) => s.title === title)?.body || "";
  const needed = body(REQUIREMENTS);
  const steps: Step[] = [];
  let text: string[] = [];
  let code: string[] | null = null; // a fenced block's lines, its fence included
  const flush = () => {
    const md = text.join("\n").trim();
    if (md) steps.at(-1)?.parts.push({ kind: "text", text: needed ? md.replace(LISTED, () => needed + "\n\n") : md });
    text = [];
  };
  for (const line of body(FIRST_STEPS).split("\n")) {
    if (code) {
      code.push(line);
      if (!/^```\s*$/.test(line)) continue;
      const kind = FENCES[code[0].slice(3).trim()];
      if (kind) {
        flush();
        steps.at(-1)?.parts.push({ kind, text: code.slice(1, -1).join("\n") });
      } else text.push(...code);
      code = null;
    } else if (line.startsWith("```")) code = [line];
    else if (line.startsWith("### ")) {
      flush();
      steps.push({ title: line.slice(4).trim(), parts: [] });
    } else text.push(line);
  }
  flush();
  return steps;
}

// StepState is what a step shows: whether it is done, its state's text and tone (none: nothing is claimed), the page its
// state links to, and an error under its text.
export interface StepState {
  done: boolean;
  text?: string;
  tone?: Tone;
  href?: string;
  error?: string;
}

const taskNo = (t: TaskRow) => Number(t.task.replace(/^\D+/, ""));

// followed is the task the last step shows: a merged one if there is one (the lowest id), else one that needs the
// owner, else the first open one of the list. Dropped tasks are skipped.
function followed(tasks: TaskRow[]): TaskRow | undefined {
  const merged = tasks.filter((t) => t.state === "merged").sort((a, b) => taskNo(a) - taskNo(b));
  return merged[0] ?? tasks.find((t) => t.state === "needs-you") ?? tasks.find((t) => t.state !== "dropped");
}

// setupState is step 3's: the project on its way from registered to served.
function setupState(p: ProjectsEntry | null, done: boolean): StepState {
  if (!p) return { done, text: "no project yet", tone: "idle" };
  if (p.error) return { done, text: `${p.name}: error`, tone: "bad", error: p.error };
  if (done) return { done, text: `${p.name} is set up`, tone: "ok" };
  return { done, text: `${p.name} is registered: obor serve is not running yet`, tone: "info" };
}

// leadState is step 4's: the lead as serve sees it, so nothing is claimed before serve runs and the view is read.
function leadState(p: ProjectsEntry | null, view: ProjectView | null, done: boolean): StepState {
  if (!p?.up || !view) return { done };
  if (p.waiting.some((w) => w.role === "lead")) return { done, text: "the lead waits for your answer", tone: "wait" };
  if (!view.lead) return { done, text: "the lead is not running", tone: "wait" };
  return { done, text: "the lead runs", tone: done ? "ok" : "info" };
}

// taskState is step 5's.
function taskState(p: ProjectsEntry | null, tasks: TaskRow[] | null, done: boolean): StepState {
  if (p && !tasks) return { done };
  const t = p && followed(tasks!);
  if (!t) return { done, text: "no task yet", tone: "idle" };
  const at = { done, href: href.task(p.name, t.task) };
  if (t.state === "merged") return { ...at, text: `${t.task} is merged`, tone: "ok" };
  if (t.state === "needs-you") return { ...at, text: `${t.task} needs you`, tone: "bad" };
  if (t.state === "waiting" || t.state === "never dispatched") return { ...at, text: `${t.task} has not started yet`, tone: "idle" };
  return { ...at, text: `${t.task} is being worked on` + (t.lane ? ` in ${t.lane}` : ""), tone: "info" };
}

// stepStates is the five steps' states for the project the page follows (null: none yet), its view and its tasks (null:
// not read yet). A step is done when its own fact holds or a later step is done: a served project for the third (obor
// init refuses without what the first two ask for, so they have no state of their own), a first task for the fourth, a
// merged one for the fifth.
export function stepStates(p: ProjectsEntry | null, view: ProjectView | null, tasks: TaskRow[] | null): StepState[] {
  const list = (p && tasks) || [];
  const merged = list.some((t) => t.state === "merged");
  const answered = list.length > 0;
  const setup = answered || (!!p?.up && !p.error);
  return [
    { done: setup }, { done: setup }, setupState(p, setup), leadState(p, view, answered), taskState(p, tasks, merged),
  ];
}

// mergedTask is the id of the first merged task, the end of the steps ("": none yet).
export const mergedTask = (tasks: TaskRow[] | null): string => {
  const t = followed(tasks || []);
  return t?.state === "merged" ? t.task : "";
};

const LEFT = ["", "One step", "Two steps"];

// whereText is the line on where the reader is.
export function whereText(p: ProjectsEntry | null, states: StepState[]): string {
  if (!p) return "obor is installed. No project on this Mac uses it yet.";
  if (!states[2].done) return `${p.name} is registered.`;
  const left = states.filter((s) => !s.done).length;
  return left ? `${p.name} is set up. ${LEFT[left]} left to a first result.` : `${p.name} is set up and its first task is merged.`;
}
