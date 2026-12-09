// The process end to end on fakes: a fake `obor` script (fake-obor.ts) for the feed and `obor projects`, a fake
// Telegram on a local port, a real state file.
import { afterAll, afterEach, beforeEach, describe, expect, test } from "bun:test";
import { appendFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeTelegram, until } from "./fake-telegram";
import { followProject, run, sleepFor } from "./follow";
import type { FollowDeps } from "./follow";
import { State } from "./state";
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

const projectDir = (name: string) => {
  const p = join(dir, name);
  mkdirSync(p, { recursive: true });
  return p;
};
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
const projectsCalls = () => calls().filter((c) => c.args[0] === "projects");
const feedEndCalls = () => calls().filter((c) => c.args[0] === "events" && !c.args.includes("--follow"));
const releaseGate = (kind: "projects" | "feedend") => writeFileSync(join(dir, `gate-${kind}`), "");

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

function start(p: { name: string; path: string }, d: FollowDeps) {
  const stop = new AbortController();
  const done = followProject({ ...p, serve: "up" }, d, stop.signal);
  const r = { stop, done };
  running.push(r);
  return r;
}
const cursorOf = (d: FollowDeps, path: string) => d.notify.state.project(path)?.cursor;
// track reports whether done has settled, so a test can bound its wait with `until` instead of hanging on a leak
const track = (done: Promise<void>) => {
  let returned = false;
  void done.then(() => {
    returned = true;
  });
  return () => returned;
};

describe("followProject", () => {
  test("agent.waiting → one send with the expected text; other steps (needs-you among them) send nothing", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-1", "merged"));
    const d = deps();
    start({ name: "alpha", path }, d);
    await until(() => cursorOf(d, path) === 1, "first run to reach the end");

    append(
      "alpha",
      rec(2, "T-2", "dispatch"),
      rec(3, "T-2", "submitted"),
      rec(4, "T-2", "stalled", { reason: "idle" }),
      rec(5, "T-2", "needs-you", { lane: "L-03", agent: "ob-l-03", reason: "asks: may I?" }),
      waiting(6),
      rec(7, "T-2", "merged"),
    );
    await until(() => cursorOf(d, path) === 7, "the cursor to pass all of them");
    await until(() => tg.sends().length === 1, "the wait's send"); // the other five steps sent nothing
    expect(tg.sends()[0].body).toMatchObject({
      chat_id: "42",
      text: ["🔔 alpha · ob-l-03 · T-2", "question", "asks: may I?", `${WEB}/#/t/alpha/T-2`].join("\n"),
    });
  });

  test("agent.waiting.ended → an edit of the right message", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps();
    start({ name: "alpha", path }, d);
    await until(() => cursorOf(d, path) === 1, "first run");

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

  test("first run of a project starts at the feed's end: the old waits are not sent", async () => {
    const path = projectDir("alpha");
    append("alpha", waiting(1, { note: "old 1" }), waiting(2, { note: "old 2" }));
    const d = deps();
    start({ name: "alpha", path }, d);
    await until(() => followCalls().length === 1, "the follow child");
    expect(cursorOf(d, path)).toBe(2);
    expect(followCalls()[0].args.slice(-2)).toEqual(["--after", "2"]);
    expect(tg.calls).toEqual([]);

    append("alpha", waiting(3, { note: "new" }));
    await until(() => tg.sends().length === 1, "the new one");
    expect(tg.sends()[0].body.text).toContain("new");
    expect(tg.calls).toHaveLength(1); // still nothing of the backlog
  });

  test("a restart from the state file repeats nothing, sends its pending wait at 5 min, and follows from the saved cursor", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const first = deps({}, 5 * 60_000);
    const r1 = start({ name: "alpha", path }, first);
    await until(() => cursorOf(first, path) === 1, "first run");
    append("alpha", waiting(2, { note: "before restart" }));
    await until(() => cursorOf(first, path) === 2, "the wait pending");
    expect(tg.sends()).toEqual([]); // precondition: not due yet (the clock stands at the fact's ts)
    r1.stop.abort();
    await r1.done;

    // a restart at +5 min: a new State from the file, a new child; the feed still holds seq 2
    nowMs = T0 + 5 * 60_000;
    const second = deps({}, 5 * 60_000);
    expect(cursorOf(second, path)).toBe(2); // read back from the file, not carried in memory
    expect(Object.keys(second.notify.state.waits(path))).toHaveLength(1); // the pending wait survived
    start({ name: "alpha", path }, second);
    await until(() => followCalls().length === 2, "the second child");
    expect(followCalls()[1].args.slice(-2)).toEqual(["--after", "2"]);
    await until(() => tg.sends().length === 1, "the pending wait's send at 5 min");
    expect(tg.sends()[0].body.text).toContain("before restart");

    append("alpha", waiting(3, { agent: "ob-l-01", task: "T-3", note: "after restart", since: "2026-12-09T08:02:00.000Z" }));
    await until(() => tg.sends().length === 2, "the send after restart");
    expect(tg.sends().map((c) => c.body.text.split("\n")[2])).toEqual(["before restart", "after restart"]);

    // and the message of the first run can still be marked answered by the second
    append("alpha", waitingEnded(4));
    await until(() => tg.edits().length === 1, "the edit across the restart");
    expect(tg.edits()[0].body.message_id).toBe(100);
  });

  test("a restart catches up to the feed's end before sweeping: opened and ended in the outage sends nothing; still open at the end sends once", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const first = deps({}, 5 * 60_000);
    const r1 = start({ name: "alpha", path }, first);
    await until(() => cursorOf(first, path) === 1, "first run");
    r1.stop.abort();
    await r1.done;

    // while the mod is down a wait opens at 12:00 and is answered at 12:02; the mod returns at 12:10
    const since1 = "2026-12-09T12:00:00.000Z";
    append(
      "alpha",
      { ...waiting(2, { since: since1 }), ts: "2026-12-09T12:00:00.000Z" },
      { ...waitingEnded(3, { since: since1 }), ts: "2026-12-09T12:02:00.000Z" },
    );
    nowMs = Date.parse("2026-12-09T12:10:00.000Z");
    const second = deps({}, 5 * 60_000);
    expect(cursorOf(second, path)).toBe(1); // precondition: the cursor is where the first run left it
    const r2 = start({ name: "alpha", path }, second);
    await until(() => cursorOf(second, path) === 3, "the backlog applied");
    await Bun.sleep(150); // the sweep after the catch-up would have sent by now
    expect(tg.sends()).toEqual([]);
    expect(tg.edits()).toEqual([]);
    expect(second.notify.state.waits(path)).toEqual({});
    r2.stop.abort();
    await r2.done;

    // another wait opens in the next outage and is still open when the mod returns
    const since2 = "2026-12-09T12:11:00.000Z";
    append("alpha", { ...waiting(4, { since: since2, note: "still open" }), ts: "2026-12-09T12:11:00.000Z" });
    nowMs = Date.parse("2026-12-09T12:20:00.000Z");
    const third = deps({}, 5 * 60_000);
    start({ name: "alpha", path }, third);
    await until(() => tg.sends().length === 1, "the still-open wait sent after the catch-up");
    expect(tg.sends()[0].body.text).toContain("still open");
    await Bun.sleep(150);
    expect(tg.sends()).toHaveLength(1);
    expect(tg.edits()).toEqual([]);
  });

  test("a child that exits is restarted after a backoff, from the cursor, and nothing repeats", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps({ FAKE_OBOR_ONESHOT: "1" }); // each child prints what is there and exits
    start({ name: "alpha", path }, d);
    await until(() => followCalls().length >= 2, "a restart");
    append("alpha", waiting(2));
    await until(() => tg.sends().length === 1, "the send");
    const seen = followCalls().length;
    await until(() => followCalls().length >= seen + 3, "more restarts after the send");
    expect(tg.sends()).toHaveLength(1); // the restarts did not resend the wait
    const afters = followCalls().map((c) => Number(c.args.at(-1)));
    expect(afters).toEqual([...afters].sort((a, b) => a - b)); // the cursor only moves forward
    expect(afters.at(-1)).toBe(2);
    expect(logs.some((l) => l.includes("obor events exited 0"))).toBe(true);
  });

  test("a send that fails is logged, kept pending, and retried at the next sweep; the cursor still advances", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps();
    start({ name: "alpha", path }, d);
    await until(() => cursorOf(d, path) === 1, "first run");
    for (let i = 0; i < 4; i++) tg.script.push({ status: 500, body: { ok: false, description: "down" } });
    append("alpha", waiting(2, { note: "kept" }), rec(3, "T-2", "merged"));
    await until(() => cursorOf(d, path) === 3, "the cursor past the failed push");
    await until(() => Object.values(d.notify.state.waits(path)).some((w) => w.sent), "the retried send");
    expect(tg.sends()).toHaveLength(5); // four failed tries of the first sweep, then the retry once
    expect(tg.sends().at(-1)!.body.text).toContain("kept");
    expect(logs.some((l) => l.includes("not sent"))).toBe(true);
  });

  test("a 429 with retry_after is retried and the push arrives once", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps();
    const waits: number[] = [];
    d.notify.tg = new Telegram({
      token: tg.token,
      chatId: "42",
      baseUrl: tg.url,
      sleep: async (ms) => void waits.push(ms),
    });
    start({ name: "alpha", path }, d);
    await until(() => cursorOf(d, path) === 1, "first run");
    tg.script.push({ status: 429, body: { ok: false, parameters: { retry_after: 3 } } });
    append("alpha", waiting(2));
    await until(() => Object.values(d.notify.state.waits(path)).some((w) => w.sent), "the retried send");
    expect(waits).toEqual([3000]);
    expect(tg.sends()).toHaveLength(2); // the 429, then the accepted one
    expect(Object.values(d.notify.state.waits(path))[0].sent?.id).toBe(100);
  });

  test("abort during the first feed scan → no follow child is spawned and followProject returns", async () => {
    const path = projectDir("alpha");
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps({ FAKE_OBOR_GATE_FEEDEND_FROM: "1" });
    const r = start({ name: "alpha", path }, d);
    const returned = track(r.done);
    try {
      await until(() => feedEndCalls().length === 1, "the first feed scan");
      r.stop.abort();
      releaseGate("feedend");
      await until(returned, "followProject to return after the abort", 3000);
    } finally {
      releaseGate("feedend");
      running.splice(running.indexOf(r), 1);
    }
    expect(followCalls()).toEqual([]);
  });
});

describe("run", () => {
  test("follows each project `obor projects` lists and picks up a new one at the next reread", async () => {
    const a = projectDir("alpha");
    const b = projectDir("beta");
    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\n`);
    append("alpha", rec(1, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    const d = deps();
    const stop = new AbortController();
    const done = run({ ...d, refreshMs: 40 }, stop.signal);
    running.push({ stop, done });

    await until(() => cursorOf(d, a) === 1, "alpha followed");
    expect(d.notify.state.project(b)).toBeUndefined(); // beta is not listed yet
    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\nbeta ${b} serve down\n`);
    await until(() => cursorOf(d, b) === 1, "beta picked up");

    append("beta", waiting(2, { note: "from beta" }));
    await until(() => tg.sends().length === 1, "beta's waiting");
    expect(tg.sends()[0].body.text).toStartWith("🔔 beta · ob-l-03 · T-2");
    expect(tg.sends()[0].body.text).toContain("from beta");
    // the child ran in the project's directory
    expect(followCalls().map((c) => c.cwd).sort()).toEqual([a, b].map((p) => realpathSync(p)).sort());
  });

  test("stops following a project that `obor projects` no longer lists", async () => {
    const a = projectDir("alpha");
    const b = projectDir("beta");
    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\nbeta ${b} serve up\n`);
    append("alpha", rec(1, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    const d = deps();
    const stop = new AbortController();
    running.push({ stop, done: run({ ...d, refreshMs: 40 }, stop.signal) });
    await until(() => cursorOf(d, a) === 1 && cursorOf(d, b) === 1, "both followed");

    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\n`);
    await until(() => logs.some((l) => l.includes("is gone")), "beta dropped");
    append("beta", waiting(2, { note: "after removal" }));
    append("alpha", waiting(2, { note: "alpha still followed" }));
    await until(() => tg.sends().length >= 1, "alpha's send");
    await Bun.sleep(150); // beta's record would have arrived by now if it were still followed
    expect(tg.sends().map((c) => c.body.text)).toHaveLength(1);
    expect(tg.sends()[0].body.text).toContain("alpha still followed");
  });

  test("abort during the startup `obor projects` → no follower is registered and run returns", async () => {
    const a = projectDir("alpha");
    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\n`);
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps({ FAKE_OBOR_GATE_PROJECTS_FROM: "1" });
    const stop = new AbortController();
    const entry = { stop, done: run({ ...d, refreshMs: 40 }, stop.signal) };
    running.push(entry);
    const returned = track(entry.done);
    try {
      await until(() => projectsCalls().length === 1, "the startup projects call");
      stop.abort();
      releaseGate("projects");
      await until(returned, "run to return after the abort", 3000);
    } finally {
      releaseGate("projects");
      running.splice(running.indexOf(entry), 1);
    }
    expect(logs.some((l) => l.includes("following"))).toBe(false);
    expect(calls().filter((c) => c.args[0] === "events")).toEqual([]);
    expect(d.notify.state.project(a)).toBeUndefined();
  });

  test("abort during a refresh `obor projects` → the new project gets no follower and run returns", async () => {
    const a = projectDir("alpha");
    const b = projectDir("beta");
    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\n`);
    append("alpha", rec(1, "T-0", "merged"));
    append("beta", rec(1, "T-0", "merged"));
    const d = deps({ FAKE_OBOR_GATE_PROJECTS_FROM: "2" });
    const stop = new AbortController();
    const entry = { stop, done: run({ ...d, refreshMs: 40 }, stop.signal) };
    running.push(entry);
    const returned = track(entry.done);
    try {
      await until(() => cursorOf(d, a) === 1, "alpha followed");
      writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\nbeta ${b} serve up\n`);
      await until(() => projectsCalls().length >= 2, "the refresh projects call");
      stop.abort();
      releaseGate("projects");
      await until(returned, "run to return after the abort", 3000);
    } finally {
      releaseGate("projects");
      running.splice(running.indexOf(entry), 1);
    }
    expect(d.notify.state.project(b)).toBeUndefined();
    expect(logs.some((l) => l.includes("beta"))).toBe(false);
    expect(followCalls().map((c) => c.cwd)).toEqual([realpathSync(a)]);
  });

  test("a project removed during its first feed scan gets no follow child", async () => {
    const a = projectDir("alpha");
    writeFileSync(join(dir, "projects.txt"), `alpha ${a} serve up\n`);
    append("alpha", rec(1, "T-0", "merged"));
    const d = deps({ FAKE_OBOR_GATE_FEEDEND_FROM: "1" });
    const stop = new AbortController();
    running.push({ stop, done: run({ ...d, refreshMs: 40 }, stop.signal) });
    await until(() => feedEndCalls().length === 1, "the first feed scan");
    writeFileSync(join(dir, "projects.txt"), "");
    await until(() => logs.some((l) => l.includes("is gone")), "the project to be dropped");
    releaseGate("feedend");
    await Bun.sleep(200); // a spawned follow child would be in the call log by now
    expect(followCalls()).toEqual([]);
    expect(d.notify.state.project(a)).toBeUndefined();
  });
});
