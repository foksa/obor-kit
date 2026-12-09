import { afterAll, describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { State, waitKey } from "./state";
import type { PendingWait } from "./state";

const dir = mkdtempSync(join(tmpdir(), "nyt-state-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

const wait = (agent: string): PendingWait => ({ agent, since: "2026-12-09T07:58:00.000Z", ts: 123 });

describe("State", () => {
  test("writes the file atomically: mode 0600, in a created directory, no temp file left", () => {
    const path = join(dir, "nested", "deeper", "state.json");
    expect(existsSync(path)).toBe(false);
    new State(path).setCursor("/p/a", "a", 7);
    expect(statSync(path).mode & 0o777).toBe(0o600);
    expect(readdirSync(join(dir, "nested", "deeper"))).toEqual(["state.json"]);
    expect(new State(path).project("/p/a")).toEqual({ name: "a", cursor: 7, waits: {} });
  });

  test("keeps projects apart; a wait is taken once, and its sent message reaches the file", () => {
    const s = new State(join(dir, "two.json"));
    s.setCursor("/p/a", "a", 1);
    s.setCursor("/p/b", "b", 2);
    const key = waitKey("ob-l-01", wait("ob-l-01").since);
    s.addWait("/p/a", key, wait("ob-l-01"));
    expect(s.takeWait("/p/b", key)).toBeUndefined(); // the same key in another project
    s.markSent("/p/a", key, { id: 10, text: "x" });
    const again = new State(join(dir, "two.json"));
    expect(again.waits("/p/a")[key].sent).toEqual({ id: 10, text: "x" }); // read back from the file
    expect(again.takeWait("/p/a", key)?.agent).toBe("ob-l-01");
    expect(again.takeWait("/p/a", key)).toBeUndefined();
    expect(new State(join(dir, "two.json")).waits("/p/a")).toEqual({}); // the take reached the file
  });

  test("a state file of needs-you messages loads with its messages gone and no waits", () => {
    const path = join(dir, "old.json");
    writeFileSync(
      path,
      JSON.stringify({ projects: { "/p/a": { name: "a", cursor: 9, open: { "T-1": [{ id: 1, text: "x" }] } } } }),
    );
    const s = new State(path);
    expect(s.project("/p/a")).toEqual({ name: "a", cursor: 9, waits: {} });
    expect(s.waits("/p/a")).toEqual({});
  });

  test("a state file that does not parse stops the start", () => {
    const path = join(dir, "bad.json");
    writeFileSync(path, "{not json");
    expect(() => new State(path)).toThrow();
  });
});
