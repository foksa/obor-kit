import { afterAll, beforeEach, describe, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { answeredText, handleLine, linkFor, trim } from "./notify";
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

  for (const step of ["merged", "dispatch", "stalled", "submitted", "resumed", "answered", "agent.stop"]) {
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

describe("unblocked", () => {
  test("edits the message of that task, and only that one", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "first" }), deps); // message 900
    await handleLine(proj, rec(12, "T-8", "needs-you", "fact", { reason: "second" }), deps); // message 901
    expect(edited).toEqual([]); // precondition: sending alone edits nothing
    await handleLine(proj, rec(13, "T-8", "unblocked", "fact", { reason: "reprompt" }), deps);
    expect(edited).toHaveLength(1);
    expect(edited[0].id).toBe(901);
    expect(edited[0].text).toBe(answeredText(sent[1]));
    expect(edited[0].text.startsWith("✅ answered · alpha · T-8")).toBe(true);
    // T-7 is still open: its own unblocked edits message 900
    await handleLine(proj, rec(14, "T-7", "unblocked", "fact"), deps);
    expect(edited.map((e) => e.id)).toEqual([901, 900]);
  });

  test("an unblocked of a task with no message edits nothing", async () => {
    await handleLine(proj, rec(11, "T-9", "unblocked", "fact"), deps);
    expect(edited).toEqual([]);
    expect(state.project(proj.path)!.cursor).toBe(11);
  });

  test("a second unblocked of the same task finds nothing left to edit", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "r" }), deps);
    await handleLine(proj, rec(12, "T-7", "unblocked", "fact"), deps);
    await handleLine(proj, rec(13, "T-7", "unblocked", "fact"), deps);
    expect(edited).toHaveLength(1);
  });

  test("a message Telegram no longer has is skipped: logged, cursor moves, nothing left open", async () => {
    editResult = false;
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "r" }), deps);
    await handleLine(proj, rec(12, "T-7", "unblocked", "fact"), deps);
    expect(edited).toHaveLength(1); // it was tried
    expect(logs.some((l) => l.includes("not edited"))).toBe(true);
    expect(state.project(proj.path)!.cursor).toBe(12);
    expect(state.project(proj.path)!.open).toEqual({});
  });

  test("an unblocked that is an intent edits nothing", async () => {
    await handleLine(proj, rec(11, "T-7", "needs-you", "fact", { reason: "r" }), deps);
    await handleLine(proj, rec(12, "T-7", "unblocked", "intent"), deps);
    expect(edited).toEqual([]);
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
