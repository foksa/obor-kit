import { describe, expect, it } from "vitest";
import { render } from "svelte/server";
import Note from "../ui/Note.svelte";
import { fleetRoles, needsYouOf, ownerWaitsOf, projectState, waitingState, waitingText, waitingTitle } from "./fleet";
import type { ProjectsEntry } from "../client/types";

// project is one /api/projects row: up, free and quiet unless a test says otherwise.
const project = (over: Partial<ProjectsEntry> = {}): ProjectsEntry => ({
  name: "pj", root: "/work/pj", up: true, busy: 0, working: 0, free: 2, needs_you: 0, queue: 0, running: [],
  roles: [], waiting: [], background: 0, lanes: [], events: [], ...over,
});

const lead = { role: "lead", agent: "pj-lead", status: "working", age: 90 };

describe("the nav's project state", () => {
  it("is working when the lead works and every lane is free", () => {
    const p = project({ working: 1, roles: [lead] });
    expect(p.busy).toBe(0);
    expect(projectState(p)).toBe("working");
  });
  it("is working when a role agent works", () => {
    expect(projectState(project({ working: 1, roles: [{ role: "reviewer", agent: "pj-rev", status: "working" }] }))).toBe("working");
  });
  it("is working when a lane is busy", () => {
    expect(projectState(project({ busy: 1, free: 1 }))).toBe("working");
  });
  it("is free when every lane and agent is idle", () => {
    expect(projectState(project({ roles: [{ role: "lead", agent: "pj-lead", status: "idle" }] }))).toBe("free");
  });
  it("is needs-you over a busy lane and a working lead", () => {
    expect(projectState(project({ busy: 1, working: 1, free: 1, needs_you: 2, roles: [lead] }))).toBe("needs-you");
  });
  it("is down over every other fact, and fail over down", () => {
    const down = project({ up: false, busy: 1, working: 1, needs_you: 2, roles: [lead] });
    expect(projectState(down)).toBe("down");
    expect(projectState({ ...down, error: "serve: no answer" })).toBe("fail");
  });
});

describe("the agents waiting on you", () => {
  const blocked = { agent: "pj-l1", role: "worker", lane: "L-01", blocked: true, since: 1000 };
  const ownerWait = { agent: "pj-lead", role: "lead", waits: "owner", waits_since: 1000, waits_why: "pick a layout", since: 1000 };
  it("a lead's recorded wait alone makes the project waiting, not needs-you, and counts in no Needs you", () => {
    expect(projectState(project()), "precondition: quiet is free").toBe("free");
    const p = project({ waiting: [ownerWait] });
    expect(projectState(p)).toBe("waiting");
    expect(needsYouOf(p)).toBe(0);
    expect(ownerWaitsOf(p).map((w) => w.agent)).toEqual(["pj-lead"]);
  });
  it("a recorded wait ranks between needs-you and working", () => {
    expect(projectState(project({ busy: 1, free: 1, working: 1, roles: [lead], waiting: [ownerWait] }))).toBe("waiting");
    expect(projectState(project({ needs_you: 1, waiting: [ownerWait] }))).toBe("needs-you");
  });
  it("an agent blocked at a dialog makes the project needs-you and counts in Needs you", () => {
    const p = project({ busy: 1, free: 1, working: 1, roles: [lead], waiting: [blocked] });
    expect(p.needs_you, "precondition: no needs-you fact").toBe(0);
    expect(projectState(p)).toBe("needs-you");
    expect(needsYouOf(p)).toBe(1);
    expect(waitingState(blocked)).toBe("needs-you");
  });
  it("an agent blocked with a recorded wait too needs you, counted once and never as waiting", () => {
    const both = { ...ownerWait, blocked: true };
    const p = project({ waiting: [both] });
    expect(projectState(p)).toBe("needs-you");
    expect(needsYouOf(p)).toBe(1);
    expect(ownerWaitsOf(p)).toEqual([]);
    expect(waitingText(both, 1021)).toBe("needs you: pj-lead 21s");
  });
  it("a needs-you fact alone: counted, needs-you", () => {
    const p = project({ needs_you: 2 });
    expect(needsYouOf(p)).toBe(2);
    expect(projectState(p)).toBe("needs-you");
  });
  it("render the card's line: needs you at a dialog, waiting for you for a recorded wait, with the agent and its age", () => {
    expect(waitingText(blocked, 1300)).toBe("needs you: pj-l1 5m");
    expect(waitingText(ownerWait, 1021)).toBe("waiting for you: pj-lead 21s");
    expect(waitingState(ownerWait)).toBe("waiting");
  });
  it("render the line without an age when since is unknown", () => {
    expect(waitingText({ agent: "pj-rev", role: "reviewer", waits: "owner" }, 1300)).toBe("waiting for you: pj-rev");
  });
  it("title a blocked agent's wait as its prompt dialog, with the pane's note", () => {
    expect(waitingTitle({ agent: "pj-l1", role: "worker", lane: "L-01", blocked: true, since: 1000, note: "question: may I edit?" }))
      .toBe("worker on L-01: its pane waits at a prompt: question: may I edit?");
  });
  it("title an agent that only waits on the owner with its why", () => {
    expect(waitingTitle({ agent: "pj-rev", role: "reviewer", waits: "owner", waits_since: 900, waits_why: "interrupted by the owner: resume its task" }))
      .toBe("reviewer: interrupted by the owner: resume its task");
  });
  it("title an agent that is both as the dialog, then the wait's why", () => {
    expect(waitingTitle({ agent: "pj-lead", role: "lead", blocked: true, since: 1000, waits: "owner", waits_since: 100, waits_why: "the API key" }))
      .toBe("lead: its pane waits at a prompt · the API key");
  });
  it("show the pane's note as one muted line, its full text in the title, markup as text", () => {
    const { body } = render(Note, { props: { text: "question: <b>Trust</b> this folder?" } });
    expect(body).toContain('class="note muted small ell');
    expect(body).toContain("question: &lt;b>Trust&lt;/b> this folder?</span>");
    expect(body).toContain('title="question: &lt;b>Trust&lt;/b> this folder?"');
    expect(body).not.toContain("<b>");
  });
  it("show no note when the pane has none", () => {
    expect(render(Note, { props: { text: "" } }).body).not.toContain("note");
    expect(render(Note, { props: {} }).body).not.toContain("note");
  });
});

describe("the fleet page's agents at work", () => {
  it("renders a lead entry as its own row, with its role name and agent", () => {
    const rows = fleetRoles([project({ name: "pj", roles: [lead, { role: "deep_dive", agent: "pj-deep", status: "working" }] })]);
    expect(rows.map((r) => r.label)).toEqual(["lead", "deep dive"]);
    expect(rows[0].project).toBe("pj");
    expect(rows[0].role.agent).toBe("pj-lead");
    expect(rows[0].role.age).toBe(90);
  });
});
