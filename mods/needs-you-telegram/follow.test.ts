// The process end to end on fakes: a fake `obor` script (fake-obor.ts) for the `events --all` feed, a fake
// Telegram on a local port, a real state file.
import { afterAll, afterEach, beforeEach, describe, expect, test } from "bun:test";
import { appendFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeTelegram, until } from "./fake-telegram";
import { run, sleepFor } from "./follow";
import type { FollowDeps } from "./follow";
import { State, waitKey } from "./state";
import { Telegram } from "./telegram";

const FAKE_OBOR = join(import.meta.dir, "fake-obor.ts");
const WEB = "http://mac.test:8787";
const tg = fakeTelegram();
const root = mkdtempSync(join(tmpdir(), "nyt-follow-"));
afterAll(() => {
  tg.stop();
  rmSync(root, { recursive: true, force: true });
});

let dir: string; // FAKE_OBOR_DIR
let statePath: string;
let logs: string[];
let running: { stop: AbortController; done: Promise<void> }[];
let n = 0;
let nowMs: number; // the fake clock the notify deps read: feed records carry ts at T0
const T0 = Date.parse("2026-12-09T08:00:00Z");
const SINCE = "2026-12-09T07:58:00.000Z";

beforeEach(() => {
  dir = join(root, `t${n++}`);
  mkdirSync(join(dir, "feeds"), { recursive: true });
  statePath = join(dir, "state.json");
  logs = [];
  running = [];
  nowMs = T0;
  tg.reset();
});
afterEach(async () => {
  for (const r of running) r.stop.abort();
  await Promise.all(running.map((r) => r.done));
});

const feedFile = (name: string) => join(dir, "feeds", `${name}.jsonl`);
const append = (name: string, ...recs: object[]) =>
  appendFileSync(feedFile(name), recs.map((r) => JSON.stringify(r) + "\n").join(""));
const rec = (seq: number, task: string, step: string, data: object = {}, kind = "fact") => ({
  seq,
  ts: "2026-12-09T08:00:00Z",
  task,
  attempt: 1,
  step,
  kind,
  data,
});
const calls = (): { args: string[]; cwd: string }[] =>
  existsSync(join(dir, "calls.log"))
    ? readFileSync(join(dir, "calls.log"), "utf8").trim().split("\n").map((l) => JSON.parse(l))
    : [];
const followCalls = () => calls().filter((c) => c.args.includes("--follow"));
const catchupCalls = () => calls().filter((c) => c.args[0] === "events" && !c.args.includes("--follow"));
const afterOf = (c: { args: string[] }) => c.args[c.args.indexOf("--after") + 1];

// deps builds the process's parts on the fakes; a fresh State reads the state file, as a restart does. Its clock
// is nowMs (pushAfterMs 0 by default: a wait is due at once); pollMs keeps the sweep in the tests' reach.
function deps(env: Record<string, string> = {}, pushAfterMs = 0): FollowDeps {
  return {
    obor: { cmd: [process.execPath, FAKE_OBOR], env: { FAKE_OBOR_DIR: dir, ...env } },
    notify: {
      tg: new Telegram({ token: tg.token, chatId: "42", baseUrl: tg.url, sleep: async () => {}, log: (m) => logs.push(m) }),
      state: new State(statePath),
      webUrl: WEB,
      log: (m) => logs.push(m),
      now: () => nowMs,
      pushAfterMs,
    },
    sleep: sleepFor,
    pollMs: 10,
    backoff: { minMs: 5, maxMs: 20, healthyMs: 60_000 },
  };
}

// seedCursor writes saved cursors into the state file before a run starts from it.
const seedCursor = (name: string, seq: number) => new State(statePath).setCursor(name, seq);

const waiting = (seq: number, data: object = {}) =>
  rec(seq, "msg", "agent.waiting", {
    agent: "ob-l-03",
    task: "T-2",
    pane: "w1:p3",
    dialog: "question",
    since: SINCE,
    note: "asks: may I?",
    ...data,
  });
const waitingEnded = (seq: number, data: object = {}) =>
  rec(seq, "msg", "agent.waiting.ended", { agent: "ob-l-03", since: SINCE, ...data });

function startRun(d: FollowDeps) {
  const stop = new AbortController();
  const r = { stop, done: run(d, stop.signal) };
  running.push(r);
  return r;
}
const cursorOf = (d: FollowDeps, name: string) => d.notify.state.project(name)?.cursor;
// track reports whether done has settled, so a test can bound its wait with `until` instead of hanging on a leak
const track = (done: Promise<void>) => {
  let returned = false;
  void done.then(() => {
    returned = true;
  });
  return () => returned;
};

describe("run: one `obor events --all` child", () => {
  test("first run: the child starts with `--after end`, nothing is replayed, a wait opened later pushes after the delay", async () => {
    append("alpha", waiting(1, { note: "old 1" }), waiting(2, { note: "old 2" }));
    const d = deps({}, 5 * 60_000);
    startRun(d);
    await until(() => followCalls().length === 1, "the follow child");
    expect(followCalls()[0].args).toEqual(["events", "--follow", "--all", "--json", "--after", "end"]);
    expect(catchupCalls()).toEqual([]);
    await Bun.sleep(200); // let the fake fix `end` at seq 2 before the next record lands

    append("alpha", waiting(3, { note: "new" }));
    await until(() => cursorOf(d, "alpha") === 3, "the new wait pending");
    expect(tg.sends()).toEqual([]); // precondition: not due yet (the clock stands at the fact's ts)
    nowMs = T0 + 5 * 60_000;
    await until(() => tg.sends().length === 1, "the new wait's push after the delay");
    expect(tg.sends()[0].body.text).toStartWith("🔔 alpha · ob-l-03 · T-2");
    expect(tg.sends()[0].body.text).toContain("new");
    expect(tg.calls).toHaveLength(1); // still nothing of the backlog
  });

  test("agent.waiting → one send with the expected text; other steps (needs-you among them) send nothing", async () => {
    seedCursor("alpha", 1);
    append("alpha", rec(1, "T-1", "merged"));
    const d = deps();
    startRun(d);
    await until(() => followCalls().length === 1, "the follow child");

    append(
      "alpha",
      rec(2, "T-2", "dispatch"),
      rec(3, "T-2", "submitted"),
      rec(4, "T-2", "stalled", { reason: "idle" }),
      rec(5, "T-2", "needs-you", { lane: "L-03", agent: "ob-l-03", reason: "asks: may I?" }),
      waiting(6),
      rec(7, "T-2", "merged"),
    );
    await until(() => cursorOf(d, "alpha") === 7, "the cursor to pass all of them");
    await until(() => tg.sends().length === 1, "the wait's send"); // the other five steps sent nothing
    expect(tg.sends()[0].body).toMatchObject({
      chat_id: "42",
      text: ["🔔 alpha · ob-l-03 · T-2", "question", "asks: may I?", `${WEB}/#/t/alpha/T-2`].join("\n"),
    });
  });

  test("agent.waiting.ended → an edit of the right message", async () => {
    seedCursor("alpha", 1);
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps();
    startRun(d);
    await until(() => followCalls().length === 1, "the follow child");

    append(
      "alpha",
      waiting(2, { agent: "ob-l-01", task: "T-1", note: "one" }),
      waiting(3, { note: "two" }),
    );
    await until(() => tg.sends().length === 2, "two sends");
    expect(tg.edits()).toEqual([]);
    const idOfSecond = 100; // key order (agent, then since): ob-l-01's wait is pushed first
    append("alpha", waitingEnded(4));
    await until(() => tg.edits().length === 1, "the edit");
    expect(tg.edits()[0].body).toMatchObject({ chat_id: "42", message_id: idOfSecond + 1 });
    expect(tg.edits()[0].body.text).toStartWith("✅ answered · alpha · ob-l-03 · T-2");
    expect(tg.edits()[0].body.text).toContain("two");
  });

  test("a restart from the state file repeats nothing, sends its pending wait at 5 min, and follows from the saved cursor", async () => {
    seedCursor("alpha", 1);
    append("alpha", rec(1, "T-0", "merged"));
    const first = deps({}, 5 * 60_000);
    const r1 = startRun(first);
    await until(() => followCalls().length === 1, "first run");
    append("alpha", waiting(2, { note: "before restart" }));
    await until(() => cursorOf(first, "alpha") === 2, "the wait pending");
    expect(tg.sends()).toEqual([]); // precondition: not due yet (the clock stands at the fact's ts)
    r1.stop.abort();
    await r1.done;

    // a restart at +5 min: a new State from the file, a new child; the feed still holds seq 2
    nowMs = T0 + 5 * 60_000;
    const second = deps({}, 5 * 60_000);
    expect(cursorOf(second, "alpha")).toBe(2); // read back from the file, not carried in memory
    expect(Object.keys(second.notify.state.waits("alpha"))).toHaveLength(1); // the pending wait survived
    startRun(second);
    await until(() => tg.sends().length === 1, "the pending wait's send at 5 min");
    expect(catchupCalls().map(afterOf)).toContain("alpha=2");
    expect(tg.sends()[0].body.text).toContain("before restart");

    append("alpha", waiting(3, { agent: "ob-l-01", task: "T-3", note: "after restart", since: "2026-12-09T08:02:00.000Z" }));
    await until(() => tg.sends().length === 2, "the send after restart");
    expect(tg.sends().map((c) => c.body.text.split("\n")[2])).toEqual(["before restart", "after restart"]);

    // and the message of the first run can still be marked answered by the second
    append("alpha", waitingEnded(4));
    await until(() => tg.edits().length === 1, "the edit across the restart");
    expect(tg.edits()[0].body.message_id).toBe(100);
  });

  test("a restart with state for two projects catches up with `a=<seq>,b=<seq>`: opened and ended in the backlog sends nothing; still open past the delay sends once", async () => {
    seedCursor("alpha", 1);
    seedCursor("beta", 1);
    append("alpha", rec(1, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    // while the mod is down (clock 12:10, delay 5 min) alpha's wait opens at 12:00 and is answered at 12:02;
    // beta's opens at 12:01 and is still open
    const sinceA = "2026-12-09T12:00:00.000Z";
    append(
      "alpha",
      { ...waiting(2, { since: sinceA, note: "opened and ended" }), ts: "2026-12-09T12:00:00.000Z" },
      { ...waitingEnded(3, { since: sinceA }), ts: "2026-12-09T12:02:00.000Z" },
    );
    append("beta", { ...waiting(2, { agent: "ob-l-01", since: "2026-12-09T12:01:00.000Z", note: "still open" }), ts: "2026-12-09T12:01:00.000Z" });
    nowMs = Date.parse("2026-12-09T12:10:00.000Z");
    const d = deps({}, 5 * 60_000);
    startRun(d);

    await until(() => catchupCalls().length === 1, "the catch-up run");
    expect(catchupCalls()[0].args).toEqual(["events", "--all", "--json", "--after", "alpha=1,beta=1"]);
    await until(() => cursorOf(d, "alpha") === 3 && cursorOf(d, "beta") === 2, "the backlog applied");
    await until(() => tg.sends().length === 1, "the still-open wait sent once at the boundary");
    expect(tg.sends()[0].body.text).toStartWith("🔔 beta · ob-l-01 · T-2");
    expect(tg.sends()[0].body.text).toContain("still open");
    await until(() => followCalls().length === 1, "the follow child");
    expect(followCalls()[0].args).toEqual(["events", "--follow", "--all", "--json", "--after", "alpha=3,beta=2"]);
    await Bun.sleep(150); // a second push of either wait would have landed by now
    expect(tg.sends()).toHaveLength(1);
    expect(tg.edits()).toEqual([]);
    expect(d.notify.state.waits("alpha")).toEqual({});
  });

  test("an old state file keyed by path upgrades: cursors and a pending wait survive by name", async () => {
    const key = waitKey("ob-l-03", SINCE);
    writeFileSync(
      statePath,
      JSON.stringify({
        projects: {
          "/some/alpha": {
            name: "alpha",
            cursor: 2,
            waits: {
              [key]: {
                agent: "ob-l-03",
                task: "T-2",
                pane: "w1:p3",
                dialog: "question",
                since: SINCE,
                note: "kept across the upgrade",
                ts: Date.parse("2026-12-09T07:00:00.000Z"),
              },
            },
          },
          "/some/beta": { name: "beta", cursor: 1, waits: {} },
        },
      }),
    );
    append("alpha", rec(1, "T-0", "merged"), rec(2, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    const d = deps({}, 5 * 60_000);
    startRun(d);

    await until(() => catchupCalls().length === 1, "the catch-up run");
    expect(catchupCalls()[0].args).toEqual(["events", "--all", "--json", "--after", "alpha=2,beta=1"]);
    await until(() => tg.sends().length === 1, "the surviving pending wait's push");
    expect(tg.sends()[0].body.text).toStartWith("🔔 alpha · ob-l-03 · T-2");
    expect(tg.sends()[0].body.text).toContain("kept across the upgrade");
    expect(cursorOf(d, "alpha")).toBe(2); // nothing replayed past the saved cursor
    expect(Object.keys(JSON.parse(readFileSync(statePath, "utf8")).projects).sort()).toEqual(["alpha", "beta"]);

    append("alpha", { ...waiting(3, { agent: "ob-l-01", since: "2026-12-09T07:50:00.000Z", note: "after the upgrade" }), ts: "2026-12-09T07:50:00.000Z" });
    await until(() => tg.sends().length === 2, "a wait opened after the upgrade");
    expect(tg.sends()[1].body.text).toContain("after the upgrade");
  });

  test("a child that exits is restarted after a backoff, from the latest cursors, and nothing repeats", async () => {
    seedCursor("alpha", 1);
    seedCursor("beta", 1);
    append("alpha", rec(1, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    const d = deps({ FAKE_OBOR_ONESHOT: "1" }); // each follow child prints what is there and exits
    startRun(d);
    await until(() => followCalls().length >= 2, "a restart");
    append("alpha", waiting(2));
    await until(() => tg.sends().length === 1, "the send");
    const seen = followCalls().length;
    await until(() => followCalls().length >= seen + 3, "more restarts after the send");
    expect(tg.sends()).toHaveLength(1); // the restarts did not resend the wait
    const afters = followCalls().map(afterOf);
    const alphaSeqs = afters.map((a) => Number(/alpha=(\d+)/.exec(a)![1]));
    expect(alphaSeqs).toEqual([...alphaSeqs].sort((a, b) => a - b)); // the cursor only moves forward
    expect(afters.at(-1)).toBe("alpha=2,beta=1");
    expect(logs.some((l) => l.includes("obor events exited 0"))).toBe(true);
  });

  test("a live record of a second project pushes with that project's name from its record", async () => {
    seedCursor("alpha", 1);
    seedCursor("beta", 1);
    append("alpha", rec(1, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    const d = deps();
    startRun(d);
    await until(() => followCalls().length === 1, "the follow child");
    append("beta", waiting(2, { note: "from beta" }));
    await until(() => tg.sends().length === 1, "beta's waiting");
    expect(tg.sends()[0].body.text).toStartWith("🔔 beta · ob-l-03 · T-2");
    expect(tg.sends()[0].body.text).toContain("from beta");
    expect(cursorOf(d, "beta")).toBe(2);
  });

  test("a send that fails is logged, kept pending, and retried at the next sweep; the cursor still advances", async () => {
    seedCursor("alpha", 1);
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps();
    startRun(d);
    await until(() => followCalls().length === 1, "the follow child");
    for (let i = 0; i < 4; i++) tg.script.push({ status: 500, body: { ok: false, description: "down" } });
    append("alpha", waiting(2, { note: "kept" }), rec(3, "T-2", "merged"));
    await until(() => cursorOf(d, "alpha") === 3, "the cursor past the failed push");
    await until(() => Object.values(d.notify.state.waits("alpha")).some((w) => w.sent), "the retried send");
    expect(tg.sends()).toHaveLength(5); // four failed tries of the first sweep, then the retry once
    expect(tg.sends().at(-1)!.body.text).toContain("kept");
    expect(logs.some((l) => l.includes("not sent"))).toBe(true);
  });

  test("a 429 with retry_after is retried and the push arrives once", async () => {
    seedCursor("alpha", 1);
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps();
    const sleeps: number[] = [];
    d.notify.tg = new Telegram({
      token: tg.token,
      chatId: "42",
      baseUrl: tg.url,
      sleep: async (ms) => void sleeps.push(ms),
    });
    startRun(d);
    await until(() => followCalls().length === 1, "the follow child");
    tg.script.push({ status: 429, body: { ok: false, parameters: { retry_after: 3 } } });
    append("alpha", waiting(2));
    await until(() => Object.values(d.notify.state.waits("alpha")).some((w) => w.sent), "the retried send");
    expect(sleeps).toEqual([3000]);
    expect(tg.sends()).toHaveLength(2); // the 429, then the accepted one
    expect(Object.values(d.notify.state.waits("alpha"))[0].sent?.id).toBe(100);
  });

  test("abort during the catch-up → no follow child is spawned and run returns", async () => {
    seedCursor("alpha", 1);
    append("alpha", rec(1, "T-0", "merged"), waiting(2));
    const d = deps({ FAKE_OBOR_GATE_CATCHUP_FROM: "1" });
    const r = startRun(d);
    const returned = track(r.done);
    try {
      await until(() => catchupCalls().length === 1, "the catch-up run");
      r.stop.abort();
      writeFileSync(join(dir, "gate-catchup"), "");
      await until(returned, "run to return after the abort", 3000);
    } finally {
      writeFileSync(join(dir, "gate-catchup"), "");
      running.splice(running.indexOf(r), 1);
    }
    expect(followCalls()).toEqual([]);
  });
});
