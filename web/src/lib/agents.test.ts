import { describe, expect, test } from "vitest";
import type { AgentRow } from "../client/types";
import { agentWords } from "./agents";

// An agent's status in words, as its header and its strip card show it.
describe("agentWords", () => {
  const NOW = 1000;
  const row = (status: string | undefined, over: Partial<AgentRow> = {}): AgentRow =>
    ({ name: "pj-l1", role: "worker", status, can: { screen: true, prompt: false, interrupt: false, resume: false, answer: false, start: false, messages: false }, ...over });
  test.each<[string, AgentRow | null, string]>([
    ["no row", null, "no session"],
    ["stopped", row("stopped", { since: 880 }), "not running"],
    ["no pane", row(undefined), "not running"],
    ["at a dialog, with how long", row("blocked", { since: 960 }), "waiting for you 40s"],
    ["at a dialog, its start unknown", row("blocked"), "waiting for you"],
    ["at a dialog wins over the owner's word", row("blocked", { since: 960, waits: "owner", waits_since: 880 }), "waiting for you 40s"],
    ["on the owner's word, with how long", row("idle", { since: 990, waits: "owner", waits_since: 880 }), "waiting for you 2m"],
    ["on the owner's word, its start unknown", row("idle", { waits: "owner" }), "waiting for you"],
    ["working, with how long", row("working", { since: 880 }), "working 2m"],
    ["working, its start unknown", row("working"), "working"],
    ["working, its start after now", row("working", { since: 1010 }), "working"],
    ["idle", row("idle", { since: 880 }), "idle"],
    ["any other status as serve words it", row("done", { since: 880 }), "done"],
  ])("%s", (_, r, want) => {
    expect(agentWords(r, NOW)).toBe(want);
  });
});
