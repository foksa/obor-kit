import { afterAll, beforeEach, describe, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { handleLine, linkFor, trim } from "./notify";
import type { NotifyDeps } from "./notify";
import { State } from "./state";

const dir = mkdtempSync(join(tmpdir(), "nyt-notify-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

const proj = { name: "alpha", path: "/p/alpha", serve: "up" };
const WEB = "http://mac.test:8787";

let n = 0;
let sent: string[];
let edited: { id: number; text: string }[];
let logs: string[];
let sendResult: number | null; // null: Telegram gave up
let editResult: boolean;
let state: State;
let deps: NotifyDeps;
let nextId: number;

beforeEach(() => {
  sent = [];
  edited = [];
  logs = [];
  sendResult = null;
  editResult = true;
  nextId = 900;
  state = new State(join(dir, `state-${n++}.json`));
  state.setCursor(proj.path, proj.name, 10);
  deps = {
    state,
    webUrl: WEB,
    log: (m) => logs.push(m),
    tg: {
      send: async (t) => {
        sent.push(t);
        return sendResult === null ? nextId++ : sendResult;
      },
      edit: async (id, text) => {
        edited.push({ id, text });
        return editResult;
      },
    },
  };
});

const rec = (seq: number, task: string, step: string, kind = "fact", data: object = {}) =>
  JSON.stringify({ seq, ts: "2026-12-09T08:00:00Z", task, attempt: 1, step, kind, data });

describe("needs-you", () => {
  test("a needs-you fact sends one message: project, task, lane, agent, reason, link", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { lane: "L-02", agent: "ob-l-02", reason: "asks: may I npm install?" }), deps);
    expect(sent).toEqual([
      ["🔔 alpha · T-7", "lane L-02 · ob-l-02", "asks: may I npm install?", `${WEB}/#/t/alpha/T-7`].join("\n"),
    ]);
  });

  test("a project's own key (nightly, review, disk) links the project page; lane and agent are left out when absent", async () => {
    await handleLine(proj, rec(11, "nightly", "needs-you", "fact", { reason: "full-check RED 33ffe7f" }), deps);
    expect(sent[0]).toBe(["🔔 alpha · nightly", "full-check RED 33ffe7f", `${WEB}/#/p/alpha`].join("\n"));
  });

  test("a long multi-line reason is cut to one phone-sized paragraph", async () => {
    const reason = "held: " + "the code is sound. ".repeat(60) + "\n\nsecond paragraph";
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason }), deps);
    const body = sent[0].split("\n")[1];
    expect(reason.length).toBeGreaterThan(600); // precondition: it needed cutting
    expect(body.length).toBeLessThanOrEqual(300);
    expect(body.endsWith("…")).toBe(true);
    expect(sent[0].split("\n")).toHaveLength(3); // title, reason, link: no stray newlines from the reason
  });

  test("a blocked pane adds the tail of its question", async () => {
    const question = "line one\n".repeat(100) + "Which option?";
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { agent: "ob-l-01", reason: "blocked", question }), deps);
    const q = sent[0].split("\n").find((l) => l.startsWith("❓"))!;
    expect(q.endsWith("Which option?")).toBe(true);
    expect(q.length).toBeLessThanOrEqual(2 + 200);
  });

  test("a needs-you that is not a fact (an intent) sends nothing", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "intent"), deps);
    expect(sent).toEqual([]);
  });

  for (const step of ["dispatch", "stalled", "submitted", "agent.stop"]) {
    test(`a ${step} fact sends and edits nothing, and the cursor moves`, async () => {
      await handleLine(proj, rec(11, "T-7", step), deps);
      expect(sent).toEqual([]);
      expect(edited).toEqual([]);
      expect(state.project(proj.path)!.cursor).toBe(11);
    });
  }

  test("a lost send (Telegram gave up) is logged, remembers no message, and still moves the cursor", async () => {
    deps.tg = { send: async () => null, edit: async () => true };
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "x" }), deps);
    expect(state.project(proj.path)!.cursor).toBe(11);
    expect(state.project(proj.path)!.open).toEqual({});
    expect(logs.some((l) => l.includes("T-7") && l.includes("not sent"))).toBe(true);
  });
});

describe("the facts that end a needs-you", () => {
  // one open message of a task, sent as id 900
  const open = (task = "T-7") => handleLine(proj, rec(11, task, "needs-you", "fact", { reason: "r" }), deps);

  for (const [step, how] of [
    ["unblocked", "✅ answered"],
    ["resumed", "✅ answered"],
    ["merged", "✅ merged"],
    ["dropped", "dropped"],
  ]) {
    test(`the ${step} fact of the task marks its message "${how}" and closes it`, async () => {
      await open();
      await handleLine(proj, rec(12, "T-7", step, "fact"), deps);
      expect(edited).toHaveLength(1);
      expect(edited[0].id).toBe(900);
      expect(edited[0].text.split("\n")[0]).toBe(`${how} · alpha · T-7`);
      expect(edited[0].text).toContain("r"); // the rest of the message is kept
      expect(state.project(proj.path)!.open).toEqual({});
    });
  }

  test("an answered fact marks the task its data names, in place of its own msg task", async () => {
    await open();
    await handleLine(proj, rec(12, "msg", "answered", "fact", { task: "T-7" }), deps);
    expect(edited).toHaveLength(1);
    expect(edited[0].id).toBe(900);
    expect(edited[0].text.split("\n")[0]).toBe("✅ answered · alpha · T-7");
    expect(state.project(proj.path)!.open).toEqual({});
  });

  test("an ending fact of another task leaves the message open", async () => {
    await open();
    await handleLine(proj, rec(12, "T-8", "unblocked", "fact"), deps);
    await handleLine(proj, rec(13, "T-8", "dropped", "fact"), deps);
    await handleLine(proj, rec(14, "msg", "answered", "fact", { task: "T-8" }), deps);
    expect(edited).toEqual([]); // precondition: none of the three named T-7
    expect(state.project(proj.path)!.open["T-7"]).toHaveLength(1);
  });

  test("edits the message of that task, and only that one", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "first" }), deps); // message 900
    await handleLine(proj, rec(12, "T-8", "needs-you", "fact", { reason: "second" }), deps); // message 901
    expect(edited).toEqual([]); // precondition: sending alone edits nothing
    await handleLine(proj, rec(13, "T-8", "merged", "fact"), deps);
    expect(edited).toHaveLength(1);
    expect(edited[0].id).toBe(901);
    expect(edited[0].text).toBe("✅ merged · " + sent[1].slice("🔔 ".length));
    // T-7 is still open: its own ending edits message 900
    await handleLine(proj, rec(14, "T-7", "unblocked", "fact"), deps);
    expect(edited.map((e) => e.id)).toEqual([901, 900]);
  });

  test("an ending fact of a task with no message edits nothing", async () => {
    await handleLine(proj, rec(11, "T-9", "unblocked", "fact"), deps);
    expect(edited).toEqual([]);
    expect(state.project(proj.path)!.cursor).toBe(11);
  });

  test("a second ending fact of the same task finds nothing left to edit", async () => {
    await open();
    await handleLine(proj, rec(12, "T-7", "unblocked", "fact"), deps);
    await handleLine(proj, rec(13, "T-7", "merged", "fact"), deps);
    expect(edited).toHaveLength(1);
  });

  test("a message Telegram no longer has is skipped: logged, cursor moves, nothing left open", async () => {
    editResult = false;
    await open();
    await handleLine(proj, rec(12, "T-7", "unblocked", "fact"), deps);
    expect(edited).toHaveLength(1); // it was tried
    expect(logs.some((l) => l.includes("not edited"))).toBe(true);
    expect(state.project(proj.path)!.cursor).toBe(12);
    expect(state.project(proj.path)!.open).toEqual({});
  });

  test("an ending fact as an intent edits nothing", async () => {
    await open();
    await handleLine(proj, rec(12, "T-7", "unblocked", "intent"), deps);
    expect(edited).toEqual([]);
    expect(state.project(proj.path)!.open["T-7"]).toHaveLength(1);
  });

  test("one log line per send and per edit, with the task and the message's id", async () => {
    await open(); // seq 11, message 900
    await handleLine(proj, rec(12, "T-7", "dropped", "fact"), deps);
    await handleLine(proj, rec(13, "T-7", "needs-you", "fact", { reason: "again" }), deps); // message 901
    await handleLine(proj, rec(14, "T-7", "unblocked", "fact"), deps);
    expect(logs).toEqual([
      "alpha: needs-you T-7 sent as 900",
      "alpha: needs-you T-7 900 marked dropped",
      "alpha: needs-you T-7 sent as 901",
      "alpha: needs-you T-7 901 marked unblocked",
    ]);
  });
});

describe("cursor", () => {
  test("a record at or before the cursor is skipped, and the cursor never moves back", async () => {
    await handleLine(proj, rec(10, "T-7", "needs-you", "fact", { reason: "old" }), deps);
    await handleLine(proj, rec(3, "T-7", "needs-you", "fact", { reason: "older" }), deps);
    expect(sent).toEqual([]);
    expect(state.project(proj.path)!.cursor).toBe(10);
  });

  test("the cursor and open messages are in the state file a new State reads", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "r" }), deps);
    const again = new State(join(dir, `state-${n - 1}.json`));
    expect(again.project(proj.path)!.cursor).toBe(11);
    expect(again.project(proj.path)!.open["T-7"]).toHaveLength(1);
  });

  test("an unreadable line is skipped and logged", async () => {
    await handleLine(proj, "not json", deps);
    expect(sent).toEqual([]);
    expect(logs).toHaveLength(1);
    expect(state.project(proj.path)!.cursor).toBe(10);
  });
});

describe("helpers", () => {
  test("trim collapses whitespace and cuts with an ellipsis, from the head or the tail", () => {
    expect(trim("a  b\n c", 10)).toBe("a b c");
    expect(trim("abcdefghij", 5)).toBe("abcd…");
    expect(trim("abcdefghij", 5, true)).toBe("…ghij");
  });

  test("linkFor: a task id gets the task page, anything else the project page, names are encoded", () => {
    expect(linkFor(WEB, "my proj", "T-12a")).toBe(`${WEB}/#/t/my%20proj/T-12a`);
    expect(linkFor(WEB, "p", "lane:L-01")).toBe(`${WEB}/#/p/p`);
    expect(linkFor(WEB, "p", "review")).toBe(`${WEB}/#/p/p`);
  });
});
