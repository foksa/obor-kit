import { describe, expect, it } from "vitest";
import text from "../../../README.md?raw";
import type { HelpSection, Machine, ProjectsEntry, ProjectView, TaskRow } from "../client/types";
import { fleetMode, mergedTask, stepStates, stepsOf, whereText, type Step } from "./start";

const project = (over: Partial<ProjectsEntry> = {}): ProjectsEntry => ({
  name: "myapp", root: "/w/myapp", up: true, busy: 0, working: 0, free: 2, needs_you: 0, queue: 0, shown_new: 0, running: [], roles: [],
  waiting: [], background: 0, lanes: [], muted: false, mute_until: 0, zone: "CET", offset: 3600, events: [], ...over,
});

describe("fleetMode: which page / shows", () => {
  const some = [project()];
  const machine = (running: number, ...stopped: string[]): Machine => ({ running, stopped });
  it.each<[string, ProjectsEntry[] | null, Machine | null, boolean, string]>([
    ["a project is listed, the machine not asked", some, null, false, "list"],
    ["none listed, the machine not answered yet", [], null, false, "loading"],
    ["none listed, one runs: it started between the two reads", [], machine(1, "old"), false, "loading"],
    ["none listed, the projects are stopped", [], machine(0, "myapp"), false, "stopped"],
    ["none on the machine", [], machine(0), false, "start"],
    ["a project registers while the start page is open", some, machine(0), true, "start"],
    ["the start page's project is stopped", [], machine(0, "myapp"), true, "stopped"],
    ["the start page's project is gone, the machine not answered yet", [], null, true, "start"],
  ])("%s", (_, projects, m, started, want) => {
    expect(fleetMode(projects, m, started)).toBe(want);
  });
});

// readme is the kit's README as /api/help gives its sections.
const readme: HelpSection[] = text.split(/^## /m).slice(1)
  .map((s) => ({ title: s.slice(0, s.indexOf("\n")), body: s.slice(s.indexOf("\n")).trim() }));

describe("stepsOf: README's First steps", () => {
  const steps = stepsOf(readme);
  const of = (s: Step, kind: string) => s.parts.filter((p) => p.kind === kind).map((p) => p.text);

  it("is the five steps, in order", () => {
    expect(steps.map((s) => s.title)).toEqual(["Install what obor needs", "Open your project in herdr", "Set up the project",
      "Answer the lead's first questions", "Ask for a first change"]);
  });
  it("makes an sh block a command and a text block a text to paste, each in its place", () => {
    expect(steps.map((s) => of(s, "command"))).toEqual([[], ["herdr"], ["obor init"], ["obor lead"], []]);
    expect(steps.map((s) => of(s, "paste").length)).toEqual([0, 0, 0, 0, 1]);
    expect(steps[4].parts.map((p) => p.kind)).toEqual(["text", "paste", "text"]);
  });
  it("keeps the last step's numbered list as text", () => {
    expect(steps[4].parts[2].text).toMatch(/^\*\*What you will see then\*\*\n\n1\. The lead writes a spec/);
    expect(steps[4].parts[2].text).toContain("\n4. ");
  });
  it("shows the Requirements list in place of the sentence that links to it, the rest of the paragraph after it", () => {
    const needed = readme.find((s) => s.title === "Requirements")!.body;
    expect(needed, "precondition: the list").toMatch(/^- A supported terminal: \[herdr\]\(/);
    const [first] = of(steps[0], "text");
    expect(first.startsWith(needed + "\n\nRun `claude` once")).toBe(true);
    expect(first).not.toContain("#requirements");
  });
  it("gives no steps for a section with no ### heading, or none at all", () => {
    expect(stepsOf([{ title: "First steps", body: "Just text.\n\n```sh\nobor init\n```" }])).toEqual([]);
    expect(stepsOf([])).toEqual([]);
  });
});

describe("stepStates: what each step shows", () => {
  const view = (lead?: string) => ({ lead: lead && { role: "lead", agent: "myapp-lead", status: lead } }) as unknown as ProjectView;
  const task = (id: string, state: string, lane?: string): TaskRow => ({ task: id, state, lane });
  const waits = project({ waiting: [{ agent: "myapp-lead", role: "lead", blocked: true }] });

  // each row: the reads, how many steps are done, the step looked at and its tone and text ("": no state)
  it.each<[string, ProjectsEntry | null, ProjectView | null, TaskRow[] | null, number, number, string]>([
    ["no project", null, null, null, 0, 3, "idle no project yet"],
    ["no project: nothing is claimed of a lead", null, null, null, 0, 4, ""],
    ["no project: no task", null, null, null, 0, 5, "idle no task yet"],
    ["registered, serve not up", project({ up: false }), view(), [], 0, 3, "info myapp is registered: obor serve is not running yet"],
    ["registered, serve not up: nothing is claimed of a lead", project({ up: false }), view(), [], 0, 4, ""],
    ["the project does not load", project({ up: false, error: "bad key" }), null, null, 0, 3, "bad myapp: error"],
    ["served: the first three are done", project(), null, null, 3, 3, "ok myapp is set up"],
    ["served, the view not read yet", project(), null, null, 3, 4, ""],
    ["served, the tasks not read yet", project(), null, null, 3, 5, ""],
    ["no lead runs", project(), view(), [], 3, 4, "wait the lead is not running"],
    ["the lead asks", waits, view("blocked"), [], 3, 4, "wait the lead waits for your answer"],
    ["the lead runs", project(), view("working"), [], 3, 4, "info the lead runs"],
    ["a first task: the lead was answered", project(), view("idle"), [task("T-1", "waiting")], 4, 4, "ok the lead runs"],
    ["a task not started", project(), view(), [task("T-1", "never dispatched")], 4, 5, "idle T-1 has not started yet"],
    ["the first open task, a dropped one skipped", project(), view(), [task("T-3", "dropped"), task("T-2", "running", "L-01"), task("T-1", "waiting")],
      4, 5, "info T-2 is being worked on in L-01"],
    ["a task that needs you before an open one", project(), view(), [task("T-2", "running", "L-01"), task("T-1", "needs-you", "L-02")], 4, 5, "bad T-1 needs you"],
    ["a merged task before any other, the lowest id", project(), view(), [task("T-4", "needs-you"), task("T-10", "merged"), task("T-9", "merged")],
      5, 5, "ok T-9 is merged"],
    ["serve down after the merge: the steps stay done", project({ up: false }), view(), [task("T-1", "merged")], 5, 3, "ok myapp is set up"],
  ])("%s", (_, p, v, tasks, done, step, want) => {
    const states = stepStates(p, v, tasks);
    expect(states.map((s) => s.done)).toEqual([1, 2, 3, 4, 5].map((n) => n <= done));
    const s = states[step - 1];
    expect(s.text ? `${s.tone} ${s.text}` : "").toBe(want);
    expect(states.slice(0, 2).map((x) => x.text), "steps 1 and 2 have no state of their own").toEqual([undefined, undefined]);
  });

  it("carries the project's error, and the task's page", () => {
    expect(stepStates(project({ error: "bad key" }), null, null)[2].error).toBe("bad key");
    expect(stepStates(project(), view(), [task("T-1", "merged")])[4].href).toBe("#/t/myapp/T-1");
  });

  it("says where the reader is, and names the first merged task at the end only", () => {
    const at = (p: ProjectsEntry | null, tasks: TaskRow[]) => whereText(p, stepStates(p, view(), tasks));
    expect(at(null, [])).toBe("obor is installed. No project on this Mac uses it yet.");
    expect(at(project({ up: false }), [])).toBe("myapp is registered.");
    expect(at(project(), [])).toBe("myapp is set up. Two steps left to a first result.");
    expect(at(project(), [task("T-1", "running")])).toBe("myapp is set up. One step left to a first result.");
    expect(at(project(), [task("T-1", "merged")])).toBe("myapp is set up and its first task is merged.");
    expect([mergedTask([task("T-1", "running")]), mergedTask([task("T-2", "merged")])]).toEqual(["", "T-2"]);
  });
});
