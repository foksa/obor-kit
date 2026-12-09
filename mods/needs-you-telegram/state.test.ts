import { afterAll, describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { State } from "./state";

const dir = mkdtempSync(join(tmpdir(), "nyt-state-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

describe("State", () => {
  test("writes the file atomically: mode 0600, in a created directory, no temp file left", () => {
    const path = join(dir, "nested", "deeper", "state.json");
    expect(existsSync(path)).toBe(false);
    new State(path).setCursor("/p/a", "a", 7);
    expect(statSync(path).mode & 0o777).toBe(0o600);
    expect(readdirSync(join(dir, "nested", "deeper"))).toEqual(["state.json"]);
    expect(new State(path).project("/p/a")).toEqual({ name: "a", cursor: 7, open: {} });
  });

  test("keeps projects apart and takeOpen hands a task's messages out once", () => {
    const s = new State(join(dir, "two.json"));
    s.setCursor("/p/a", "a", 1);
    s.setCursor("/p/b", "b", 2);
    s.addOpen("/p/a", "T-1", { id: 10, text: "x" });
    expect(s.takeOpen("/p/b", "T-1")).toEqual([]); // the same task key in another project
    expect(s.takeOpen("/p/a", "T-1")).toEqual([{ id: 10, text: "x" }]);
    expect(s.takeOpen("/p/a", "T-1")).toEqual([]);
    expect(new State(join(dir, "two.json")).project("/p/a")!.open).toEqual({}); // the take reached the file
  });

  test("a task keeps its last five open messages", () => {
    const s = new State(join(dir, "cap.json"));
    s.setCursor("/p/a", "a", 1);
    for (let id = 1; id <= 8; id++) s.addOpen("/p/a", "nightly", { id, text: "t" });
    expect(s.takeOpen("/p/a", "nightly").map((m) => m.id)).toEqual([4, 5, 6, 7, 8]);
  });

  test("a state file that does not parse stops the start", () => {
    const path = join(dir, "bad.json");
    writeFileSync(path, "{not json");
    expect(() => new State(path)).toThrow();
  });
});
