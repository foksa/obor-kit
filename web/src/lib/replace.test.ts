import { describe, expect, test } from "vitest";
import type { AgentRow } from "../client/types";
import { replaceOffered, type StatusRead } from "./replace";

// The "Replace its input line" offer as a rule of the page's life: the status read when this page's interrupt settled
// done, the reads since, and the prompts sent since the interrupt began.

const row = (status: string, since = 100, after: AgentRow["after_interrupt"] = "restores"): AgentRow =>
  ({ name: "pj-lead", role: "lead", status, since, after_interrupt: after,
    can: { screen: true, prompt: true, interrupt: true, resume: false, answer: false, start: false, messages: false } });
const read = (status: string, since = 100, after: AgentRow["after_interrupt"] = "restores"): StatusRead =>
  ({ row: row(status, since, after), stale: "" });
const stale = (r: StatusRead): StatusRead => ({ ...r, stale: "status: read failed" });
const stopped: StatusRead = { row: { ...row("stopped"), since: undefined }, stale: "" };

describe("replaceOffered", () => {
  test.each<[string, StatusRead | null, StatusRead[], number, boolean]>([
    ["interrupt settles done, row idle, nothing else", read("idle"), [], 0, true],
    ["the interrupt settles on the ended working spell, then a current idle row", read("working", 90), [read("idle")], 0, true],
    ["then a prompt sent (clear or not)", read("idle"), [], 1, false],
    ["then the row goes working", read("idle"), [read("working", 120)], 0, false],
    ["then the row goes stopped", read("idle"), [stopped], 0, false],
    ["then since moves back (a restart, same session)", read("idle"), [read("idle", 80)], 0, false],
    ["then since moves on (a new idle spell: a restart)", read("idle"), [read("idle", 130)], 0, false],
    ["then a status gap (a row with no status)", read("idle"), [read("")], 0, false],
    ["no interrupt from this page settled (a reload, the CLI, another page)", null, [read("idle")], 0, false],
    ["after_interrupt empty", read("idle", 100, "empty"), [], 0, false],
    ["after_interrupt unknown", read("idle", 100, "unknown"), [], 0, false],
    ["no row when the interrupt settled", { row: null, stale: "" }, [read("idle")], 0, false],
    ["the row working in a spell after the interrupt", read("working", 90), [read("working", 120), read("idle", 130)], 0, false],
  ])("%s → %s", (_, at, since, prompts, want) => {
    expect(replaceOffered(at, since, prompts)).toBe(want);
  });

  test("a stale status at the settle offers nothing until a current idle row comes", () => {
    const at = stale(read("working", 90));
    expect(replaceOffered(at, [], 0), "stale at the settle").toBe(false);
    expect(replaceOffered(at, [stale(read("idle"))], 0), "still stale").toBe(false);
    expect(replaceOffered(at, [stale(read("idle")), read("idle")], 0), "a current idle row").toBe(true);
    expect(replaceOffered(at, [read("idle"), stale(read("idle"))], 0), "stale again: in doubt").toBe(false);
    expect(replaceOffered(at, [read("idle"), stale(read("idle")), read("idle", 101)], 0), "current again, same spell").toBe(true);
  });
});
