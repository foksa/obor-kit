import { afterAll, beforeEach, describe, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { handleLine, linkFor, sweepWaits, trim, webBase } from "./notify";
import type { NotifyDeps } from "./notify";
import { State, waitKey } from "./state";

const dir = mkdtempSync(join(tmpdir(), "nyt-notify-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

const WEB = "http://mac.test:8787";
const T0 = Date.parse("2026-12-09T08:00:00Z");
const SINCE = "2026-12-09T07:58:00.000Z";
const MIN = 60_000;

let n = 0;
let statePath: string;
let sent: string[];
let edited: { id: number; text: string }[];
let logs: string[];
let failSends: number; // sends Telegram gives up on (null), then it answers
let editResult: boolean;
let state: State;
let deps: NotifyDeps;
let nextId: number;
let nowMs: number;

beforeEach(() => {
  sent = [];
  edited = [];
  logs = [];
  failSends = 0;
  editResult = true;
  nextId = 900;
  nowMs = T0;
  statePath = join(dir, `state-${n++}.json`);
  state = new State(statePath);
  state.setCursor("alpha", 10);
  deps = {
    state,
    webUrl: WEB,
    log: (m) => logs.push(m),
    now: () => nowMs,
    pushAfterMs: 5 * MIN,
    tg: {
      send: async (t) => {
        if (failSends > 0) {
          failSends--;
          return null;
        }
        sent.push(t);
        return nextId++;
      },
      edit: async (id, text) => {
        edited.push({ id, text });
        return editResult;
      },
    },
  };
});

const rec = (seq: number, task: string, step: string, kind = "fact", data: object = {}, ts = nowMs) =>
  JSON.stringify({ seq, project: "alpha", ts: new Date(ts).toISOString(), task, attempt: 1, step, kind, data });

const waitRec = (seq: number, data: object = {}) =>
  rec(seq, "msg", "agent.waiting", "fact", {
    agent: "ob-l-01",
    task: "T-7",
    pane: "w1:p1",
    dialog: "permission",
    since: SINCE,
    note: "permission: approve Bash",
    ...data,
  });
const endedRec = (seq: number, data: object = {}) =>
  rec(seq, "msg", "agent.waiting.ended", "fact", { agent: "ob-l-01", since: SINCE, ...data });
const key = waitKey("ob-l-01", SINCE);

describe("agent.waiting", () => {
  test("pending 5 min sends one message: project, agent, task, dialog, note, link; nothing before", async () => {
    await handleLine(waitRec(11), deps);
    expect(sent).toEqual([]); // precondition: receipt alone sends nothing
    nowMs = T0 + 4 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([]);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([
      ["🔔 alpha · ob-l-01 · T-7", "permission", "permission: approve Bash", `${WEB}/#/t/alpha/T-7`].join("\n"),
    ]);
    expect(state.waits("alpha")[key].sent).toEqual({ id: 900, text: sent[0] });
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1); // a later sweep does not resend a sent wait
  });

  test("no task, dialog or note: the title and the project page alone", async () => {
    await handleLine(waitRec(11, { task: "", dialog: "", note: "", pane: "w1:p4", agent: "pj-rev" }), deps);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([["🔔 alpha · pj-rev", `${WEB}/#/p/alpha`].join("\n")]);
  });

  test("no web base: the message goes out without a link", async () => {
    deps.webUrl = "";
    await handleLine(waitRec(11, { agent: "pj-rev" }), deps);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([["🔔 alpha · pj-rev · T-7", "permission", "permission: approve Bash"].join("\n")]);
  });

  test("a long note is cut to one phone-sized line", async () => {
    const note = "the pane asks: " + "do you approve? ".repeat(60);
    await handleLine(waitRec(11, { note }), deps);
    nowMs = T0 + 6 * MIN;
    await sweepWaits(deps, "alpha");
    const line = sent[0].split("\n")[2];
    expect(note.length).toBeGreaterThan(600); // precondition: it needed cutting
    expect(line.length).toBeLessThanOrEqual(300);
    expect(line.endsWith("…")).toBe(true);
    expect(sent[0].split("\n")).toHaveLength(4); // title, dialog, note, link
  });

  test("ended after 2 min drops the wait unsent, and no later sweep sends it", async () => {
    await handleLine(waitRec(11), deps);
    nowMs = T0 + 2 * MIN;
    await handleLine(endedRec(12), deps);
    expect(sent).toEqual([]);
    expect(edited).toEqual([]);
    expect(state.waits("alpha")).toEqual({});
    expect(logs.some((l) => l.includes("ob-l-01") && l.includes("dropped"))).toBe(true);
    nowMs = T0 + 10 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([]);
  });

  test("ended after the push edits its message to answered", async () => {
    await handleLine(waitRec(11), deps);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1); // precondition: pushed at 5 min
    nowMs = T0 + 6 * MIN;
    await handleLine(endedRec(12), deps);
    expect(edited).toHaveLength(1);
    expect(edited[0].id).toBe(900);
    expect(edited[0].text.split("\n")[0]).toBe("✅ answered · alpha · ob-l-01 · T-7");
    expect(edited[0].text).toContain("permission: approve Bash"); // the rest of the message is kept
    expect(state.waits("alpha")).toEqual({});
  });

  test("an ended fact first due its push sends, then edits, in the one handling", async () => {
    await handleLine(waitRec(11), deps);
    nowMs = T0 + 6 * MIN; // no sweep ran at 5 min
    await handleLine(endedRec(12), deps);
    expect(sent).toHaveLength(1);
    expect(edited).toHaveLength(1);
    expect(edited[0].text.split("\n")[0]).toBe("✅ answered · alpha · ob-l-01 · T-7");
    expect(state.waits("alpha")).toEqual({});
  });

  test("a restart from the state file still sends a pending wait at 5 min", async () => {
    await handleLine(waitRec(11), deps);
    const again = new State(statePath);
    expect(again.waits("alpha")[key].agent).toBe("ob-l-01"); // precondition: the pending wait is in the file
    const deps2: NotifyDeps = { ...deps, state: again };
    nowMs = T0 + 4 * MIN;
    await sweepWaits(deps2, "alpha");
    expect(sent).toEqual([]);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps2, "alpha");
    expect(sent).toHaveLength(1);
    expect(sent[0]).toContain("ob-l-01");
  });

  test("pushAfterMs of one minute is honoured: nothing at 59 s, sent at 60 s", async () => {
    deps.pushAfterMs = 60_000;
    await handleLine(waitRec(11), deps);
    nowMs = T0 + 59_000;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([]);
    nowMs = T0 + 60_000;
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1);
  });

  test("a send Telegram gives up on keeps the wait pending; the next sweep sends it", async () => {
    await handleLine(waitRec(11), deps);
    failSends = 1;
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toEqual([]);
    expect(state.waits("alpha")[key].sent).toBeUndefined();
    expect(logs.some((l) => l.includes("not sent"))).toBe(true);
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1);
    expect(state.waits("alpha")[key].sent?.id).toBe(900);
  });

  test("an agent.waiting that is not a fact (an intent) keeps nothing pending", async () => {
    await handleLine(rec(11, "msg", "agent.waiting", "intent", { agent: "ob-l-01", since: SINCE }), deps);
    expect(state.waits("alpha")).toEqual({});
    expect(state.project("alpha")!.cursor).toBe(11);
  });

  test("an agent.waiting.ended that is not a fact leaves the wait pending", async () => {
    await handleLine(waitRec(11), deps);
    await handleLine(rec(12, "msg", "agent.waiting.ended", "intent", { agent: "ob-l-01", since: SINCE }), deps);
    expect(state.waits("alpha")[key].agent).toBe("ob-l-01");
    expect(edited).toEqual([]);
  });

  test("an ended fact of another since leaves the wait pending; its own ended drops it", async () => {
    await handleLine(waitRec(11), deps);
    await handleLine(endedRec(12, { agent: "pj-rev" }), deps);
    await handleLine(endedRec(13, { since: "2026-12-09T07:59:00.000Z" }), deps);
    expect(state.waits("alpha")[key].agent).toBe("ob-l-01"); // precondition: neither ended ob-l-01's wait
    await handleLine(endedRec(14), deps);
    expect(state.waits("alpha")).toEqual({});
    expect(sent).toEqual([]);
  });

  test("an agent.waiting fact without an agent is skipped and logged, cursor moves", async () => {
    await handleLine(waitRec(11, { agent: "" }), deps);
    expect(state.waits("alpha")).toEqual({});
    expect(state.project("alpha")!.cursor).toBe(11);
    expect(logs.some((l) => l.includes("without an agent"))).toBe(true);
  });

  test("the same agent.waiting fact handled twice is one pending wait, sent once", async () => {
    await handleLine(waitRec(11), deps);
    await handleLine(waitRec(12), deps);
    expect(Object.keys(state.waits("alpha"))).toEqual([key]);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1);
  });

  test("a second fact of a wait updates its pending text, not its time; after the push it changes nothing", async () => {
    await handleLine(waitRec(11, { dialog: "question", note: "First?" }), deps);
    nowMs = T0 + 3 * MIN;
    await handleLine(waitRec(12, { dialog: "question", note: "Second?" }), deps);
    expect(sent).toHaveLength(0);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1);
    expect(sent[0]).toContain("Second?");
    expect(sent[0]).not.toContain("First?");
    await handleLine(waitRec(13, { dialog: "question", note: "Third?" }), deps);
    nowMs = T0 + 20 * MIN;
    await sweepWaits(deps, "alpha");
    expect(sent).toHaveLength(1);
    expect(state.waits("alpha")[key].sent?.id).toBe(900);
  });

  test("an edit Telegram no longer has is logged and the wait is gone", async () => {
    editResult = false;
    await handleLine(waitRec(11), deps);
    nowMs = T0 + 5 * MIN;
    await sweepWaits(deps, "alpha");
    await handleLine(endedRec(12), deps);
    expect(edited).toHaveLength(1); // it was tried
    expect(logs.some((l) => l.includes("not edited"))).toBe(true);
    expect(state.waits("alpha")).toEqual({});
  });
});

describe("catch-up: records before a project's caught_up line", () => {
  const T12 = Date.parse("2026-12-09T12:00:00Z");
  const SINCE12 = "2026-12-09T12:00:00.000Z";
  const key12 = waitKey("ob-l-01", SINCE12);
  const open12 = (seq: number) =>
    rec(
      seq,
      "msg",
      "agent.waiting",
      "fact",
      { agent: "ob-l-01", task: "T-7", pane: "w1:p1", dialog: "permission", since: SINCE12, note: "permission: approve Bash" },
      T12,
    );
  const end12 = (seq: number) =>
    rec(seq, "msg", "agent.waiting.ended", "fact", { agent: "ob-l-01", since: SINCE12 }, T12 + 2 * MIN);
  const caughtUp = (seq: number) => JSON.stringify({ project: "alpha", kind: "feed", step: "caught_up", seq });

  test("opened 12:00, ended 12:02, clock 12:10: sent 0 (the reviewer's replay probe)", async () => {
    nowMs = T12 + 10 * MIN;
    await handleLine(open12(11), deps, { catchUp: true });
    expect(state.waits("alpha")[key12].agent).toBe("ob-l-01"); // precondition: the opening pended the wait
    expect(sent).toEqual([]); // ...and pushed nothing, though the clock is past the delay
    await handleLine(end12(12), deps, { catchUp: true });
    await handleLine(caughtUp(12), deps); // the sweep at alpha's caught_up line
    expect(sent).toEqual([]);
    expect(edited).toEqual([]);
    expect(state.waits("alpha")).toEqual({});
  });

  test("an unrelated record between opening and ending: still sent 0", async () => {
    nowMs = T12 + 10 * MIN;
    await handleLine(open12(11), deps, { catchUp: true });
    await handleLine(rec(12, "T-9", "merged", "fact", {}, T12 + MIN), deps, { catchUp: true });
    expect(state.waits("alpha")[key12].agent).toBe("ob-l-01"); // precondition: still pending, nothing pushed
    expect(sent).toEqual([]);
    await handleLine(end12(13), deps, { catchUp: true });
    await handleLine(caughtUp(13), deps); // the sweep at alpha's caught_up line
    expect(sent).toEqual([]);
    expect(edited).toEqual([]);
    expect(state.waits("alpha")).toEqual({});
  });

  test("opening in the backlog with no ending, clock past the delay: sent once at caught_up", async () => {
    nowMs = T12 + 10 * MIN;
    await handleLine(open12(11), deps, { catchUp: true });
    expect(sent).toEqual([]); // precondition: applying the opening alone pushed nothing
    await handleLine(caughtUp(11), deps); // the sweep at alpha's caught_up line
    expect(sent).toHaveLength(1);
    expect(sent[0]).toContain("ob-l-01");
    expect(state.waits("alpha")[key12].sent?.id).toBe(900);
    await handleLine(caughtUp(11), deps);
    expect(sent).toHaveLength(1); // once only
  });

  test("joined and left lines sweep nothing and never move the cursor backwards: a due wait survives them and sends at the next caught_up", async () => {
    const joined = (seq: number) => JSON.stringify({ project: "alpha", kind: "feed", step: "joined", seq });
    const left = (seq: number) => JSON.stringify({ project: "alpha", kind: "feed", step: "left", seq });
    await handleLine(waitRec(11), deps); // cursor 11, wait pending (ts T0)
    nowMs = T0 + 10 * MIN; // the wait is due
    await handleLine(joined(12), deps);
    expect(sent).toEqual([]); // the membership line swept nothing, though the wait stands due
    expect(state.project("alpha")!.cursor).toBe(12); // its seq is a correct cursor, stored past the saved one
    expect(state.waits("alpha")[key].sent).toBeUndefined(); // ...and the wait is still open
    await handleLine(left(12), deps);
    await handleLine(joined(3), deps); // an old seq on a membership line...
    await handleLine(left(3), deps);
    expect(state.project("alpha")!.cursor).toBe(12); // ...moves no cursor backwards
    expect(sent).toEqual([]);
    await handleLine(caughtUp(12), deps); // the sweep at the next caught_up
    expect(sent).toHaveLength(1);
    expect(sent[0]).toContain("ob-l-01");
  });

  test("caught_up at 0 for a project with no saved state saves cursor 0, so its next start names it (an empty project's end)", async () => {
    const fresh = new State(`${statePath}-empty`);
    const d2: NotifyDeps = { ...deps, state: fresh };
    await handleLine(caughtUp(0), d2);
    expect(fresh.project("alpha")).toEqual({ cursor: 0, waits: {} });
    expect(fresh.cursorArg()).toBe("alpha=0");
  });
});

describe("needs-you sends nothing", () => {
  test("a needs-you fact alone sends and edits nothing, however long it stands", async () => {
    await handleLine(rec(11, "T-7", "needs-you", "fact", { lane: "L-02", agent: "ob-l-02", reason: "asks: may I?" }), deps);
    nowMs = T0 + 60 * MIN;
    await sweepWaits(deps, "alpha");
    await handleLine(rec(12, "T-7", "unblocked"), deps);
    expect(sent).toEqual([]);
    expect(edited).toEqual([]);
    expect(state.waits("alpha")).toEqual({});
    expect(state.project("alpha")!.cursor).toBe(12);
  });

  for (const step of ["unblocked", "resumed", "merged", "dropped"]) {
    test(`a ${step} fact alone sends and edits nothing`, async () => {
      await handleLine(rec(11, "T-7", step), deps);
      expect(sent).toEqual([]);
      expect(edited).toEqual([]);
      expect(state.project("alpha")!.cursor).toBe(11);
    });
  }

  test("an answered fact of another task sends and edits nothing", async () => {
    await handleLine(rec(11, "msg", "answered", "fact", { task: "T-7" }), deps);
    expect(sent).toEqual([]);
    expect(edited).toEqual([]);
  });
});

describe("cursor", () => {
  test("a record at or before the cursor is skipped, and the cursor never moves back", async () => {
    await handleLine(waitRec(10), deps);
    await handleLine(waitRec(3), deps);
    expect(state.waits("alpha")).toEqual({});
    expect(state.project("alpha")!.cursor).toBe(10);
  });

  test("the cursor and the pending wait are in the state file a new State reads", async () => {
    await handleLine(waitRec(11), deps);
    const again = new State(statePath);
    expect(again.project("alpha")!.cursor).toBe(11);
    expect(again.waits("alpha")[key].agent).toBe("ob-l-01");
  });

  test("an unreadable line is skipped and logged", async () => {
    await handleLine("not json", deps);
    expect(sent).toEqual([]);
    expect(logs).toHaveLength(1);
    expect(state.project("alpha")!.cursor).toBe(10);
  });

  test("a record without a project is skipped and logged, and no cursor moves", async () => {
    const line = JSON.stringify({ seq: 11, ts: new Date(T0).toISOString(), task: "msg", step: "agent.waiting", kind: "fact", data: { agent: "ob-l-01", since: SINCE } });
    await handleLine(line, deps);
    expect(sent).toEqual([]);
    expect(state.waits("alpha")).toEqual({});
    expect(state.project("alpha")!.cursor).toBe(10);
    expect(logs.some((l) => l.includes("without a project"))).toBe(true);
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
    expect(linkFor(WEB, "p", "")).toBe(`${WEB}/#/p/p`);
    expect(linkFor("", "p", "T-1")).toBe("");
  });

  test("webBase: OBOR_WEB_URL is used without a trailing slash; unset gives none", () => {
    expect(webBase("https://env.test/")).toBe("https://env.test");
    expect(webBase("https://env.test///")).toBe("https://env.test");
    expect(webBase(undefined)).toBe("");
    expect(webBase("")).toBe("");
  });
});
