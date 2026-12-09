import { afterAll, describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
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
    new State(path).setCursor("a", 7);
    expect(statSync(path).mode & 0o777).toBe(0o600);
    expect(readdirSync(join(dir, "nested", "deeper"))).toEqual(["state.json"]);
    expect(new State(path).project("a")).toEqual({ cursor: 7, waits: {} });
    expect(JSON.parse(readFileSync(path, "utf8")).projects.a).toEqual({ cursor: 7, waits: {} }); // no name stored in the entry
  });

  test("keeps projects apart; a wait is taken once, and its sent message reaches the file", () => {
    const s = new State(join(dir, "two.json"));
    s.setCursor("a", 1);
    s.setCursor("b", 2);
    const key = waitKey("ob-l-01", wait("ob-l-01").since);
    s.addWait("a", key, wait("ob-l-01"));
    expect(s.takeWait("b", key)).toBeUndefined(); // the same key in another project
    s.markSent("a", key, { id: 10, text: "x" });
    const again = new State(join(dir, "two.json"));
    expect(again.waits("a")[key].sent).toEqual({ id: 10, text: "x" }); // read back from the file
    expect(again.takeWait("a", key)?.agent).toBe("ob-l-01");
    expect(again.takeWait("a", key)).toBeUndefined();
    expect(new State(join(dir, "two.json")).waits("a")).toEqual({}); // the take reached the file
  });

  test("a state file of needs-you messages loads with its messages gone and no waits", () => {
    const path = join(dir, "old.json");
    writeFileSync(
      path,
      JSON.stringify({ projects: { "/p/a": { name: "a", cursor: 9, open: { "T-1": [{ id: 1, text: "x" }] } } } }),
    );
    const s = new State(path);
    expect(s.project("a")).toEqual({ cursor: 9, waits: {} });
    expect(s.waits("a")).toEqual({});
  });

  test("a state file keyed by path upgrades by name: cursors and a pending wait survive, keyed by name", () => {
    const path = join(dir, "by-path.json");
    const key = waitKey("ob-l-01", wait("ob-l-01").since);
    writeFileSync(
      path,
      JSON.stringify({
        projects: {
          "/p/a": { name: "a", cursor: 7, waits: { [key]: { ...wait("ob-l-01"), note: "kept" } } },
          "/p/b": { name: "b", cursor: 3, waits: {} },
        },
      }),
    );
    const s = new State(path);
    expect(s.project("a")).toEqual({ cursor: 7, waits: { [key]: { ...wait("ob-l-01"), note: "kept" } } });
    expect(s.project("b")).toEqual({ cursor: 3, waits: {} });
    expect(s.project("/p/a")).toBeUndefined();
    expect(s.cursorArg()).toBe("a=7,b=3");
    s.setCursor("a", 8); // the next write stores the entries keyed by name
    expect(Object.keys(JSON.parse(readFileSync(path, "utf8")).projects)).toEqual(["a", "b"]);
  });

  test("cursorArg is `end` with no projects and `<name>=<seq>,…` in name order with them", () => {
    const s = new State(join(dir, "cursor.json"));
    expect(s.cursorArg()).toBe("end");
    s.setCursor("b", 2);
    s.setCursor("a", 1);
    expect(s.cursorArg()).toBe("a=1,b=2");
    expect(s.projectNames()).toEqual(["a", "b"]);
  });

  test("cursorArg leaves out a name holding a comma; only such a name is `end`", () => {
    const s = new State(join(dir, "cursor-comma.json"));
    s.setCursor("a", 3);
    s.setCursor("x,y", 5);
    expect(s.cursorArg()).toBe("a=3");
    const only = new State(join(dir, "cursor-comma-only.json"));
    only.setCursor("x,y", 5);
    expect(only.cursorArg()).toBe("end");
  });

  test("a state file that does not parse stops the start", () => {
    const path = join(dir, "bad.json");
    writeFileSync(path, "{not json");
    expect(() => new State(path)).toThrow();
  });
});
