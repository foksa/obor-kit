// End to end over the built obor, a temporary state home and a fake Telegram: add this directory by link, set the
// plugin's settings, start obor web with a project store holding a wait, see the message arrive, restart obor web
// and see that nothing is sent twice. Runs when dist/obor (or OBOR_BIN) is built.
import { afterAll, expect, test } from "bun:test";
import { Database } from "bun:sqlite";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  realpathSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { fakeTelegram } from "./fake-telegram";

const repo = realpathSync(join(import.meta.dir, "../.."));
const pluginDir = import.meta.dir;
const oborBin = process.env.OBOR_BIN || join(repo, "dist", "obor");
const hasBuilt = existsSync(oborBin) && (statSync(oborBin).mode & 0o111) !== 0;
const token = "TEST-TOKEN";
const TG = fakeTelegram(token);
afterAll(() => TG.stop());

const SCHEMA = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS events (seq INTEGER PRIMARY KEY, ts TEXT NOT NULL, task TEXT NOT NULL,
  attempt INTEGER NOT NULL, step TEXT NOT NULL, kind TEXT NOT NULL, class TEXT NOT NULL, data TEXT);
CREATE TABLE IF NOT EXISTS lanes (lane TEXT PRIMARY KEY, task TEXT NOT NULL, branch TEXT NOT NULL,
  agent TEXT NOT NULL, base TEXT NOT NULL, head TEXT NOT NULL, dispatched_at INTEGER NOT NULL,
  finished INTEGER NOT NULL, type TEXT NOT NULL DEFAULT '', blocked INTEGER NOT NULL DEFAULT 0,
  landed INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS specs (task TEXT PRIMARY KEY, text TEXT NOT NULL, rev INTEGER NOT NULL,
  set_by TEXT NOT NULL, set_at TEXT NOT NULL, note TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS prompts (id INTEGER PRIMARY KEY AUTOINCREMENT, seq INTEGER NOT NULL,
  agent TEXT NOT NULL, kind TEXT NOT NULL, job TEXT NOT NULL, task TEXT NOT NULL, ts TEXT NOT NULL,
  rev INTEGER NOT NULL DEFAULT 0, text TEXT NOT NULL);
INSERT OR REPLACE INTO meta (key, value) VALUES ('schema_version', '14');
`;

const shq = (s: string) => "'" + s.replace(/'/g, "'\\''") + "'";

function readJson(path: string): any {
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch {
    return null;
  }
}

async function waitFor<T>(what: string, fn: () => T | Promise<T>, ms = 30_000): Promise<T> {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
    await Bun.sleep(100);
  }
}

function runSync(
  env: Record<string, string>,
  cwd: string,
  args: string[],
  stdin = "",
): { rc: number; out: string; err: string } {
  const p = Bun.spawnSync([oborBin, ...args], {
    cwd,
    env,
    stdin: new TextEncoder().encode(stdin),
    stdout: "pipe",
    stderr: "pipe",
  });
  return {
    rc: p.exitCode,
    out: new TextDecoder().decode(p.stdout),
    err: new TextDecoder().decode(p.stderr),
  };
}

function startWeb(env: Record<string, string>, cwd: string): { proc: ReturnType<typeof Bun.spawn>; output: string[]; reader: Promise<void> } {
  const proc = Bun.spawn([oborBin, "web", "--listen", "127.0.0.1:0"], {
    cwd,
    env,
    stdout: "pipe",
    stderr: "pipe",
  });
  const output: string[] = [];
  const collect = async (stream: ReadableStream<Uint8Array>) => {
    const dec = new TextDecoder();
    for await (const chunk of stream) output.push(dec.decode(chunk));
  };
  const reader = Promise.all([collect(proc.stdout), collect(proc.stderr)]).then(() => {});
  return { proc, output, reader };
}

async function stopWeb(w: { proc: ReturnType<typeof Bun.spawn>; reader: Promise<void> }): Promise<number> {
  if (w.proc.exitCode === null) {
    w.proc.kill(15); // SIGTERM: obor web stops its plugins before it exits
    const timer = setTimeout(() => w.proc.kill(9), 12_000);
    try {
      await w.proc.exited;
    } finally {
      clearTimeout(timer);
    }
  }
  await w.reader;
  return w.proc.exitCode ?? 1;
}

const runE2E = hasBuilt ? test : test.skip;

runE2E(
  "end to end: linked plugin with a fake Telegram sends one wait, and an obor web restart sends nothing twice",
  async () => {
    const root = mkdtempSync(join(tmpdir(), "nyt-e2e-"));
    const home = join(root, "home");
    const stateHome = join(home, "state"); // not $HOME/.obor: the plugin's child must read the same state home
    const kit = join(root, "kit");
    const bin = join(root, "bin");
    const project = join(root, "alpha");
    const preload = join(root, "telegram-fetch.ts");
    const pluginStatePath = join(stateHome, "plugins", "needs-you-telegram", "data", "state.json");
    const supervisorStatePath = join(stateHome, "plugins", "state.json");
    const logPath = join(stateHome, "plugins", "needs-you-telegram", "log");
    for (const d of [home, stateHome, join(kit, "bin"), bin, join(project, ".obor", "state")]) mkdirSync(d, { recursive: true });
    let web: ReturnType<typeof startWeb> | undefined;
    try {
      TG.reset();

      // The fake Telegram: the plugin's fetch to api.telegram.org goes to the local fake server.
      writeFileSync(
        preload,
        `const realFetch = globalThis.fetch;
const fakePort = "${new URL(TG.url).port}";
globalThis.fetch = ((input, init) => {
  const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
  if (url.startsWith("https://api.telegram.org")) {
    return realFetch("http://127.0.0.1:" + fakePort + url.slice("https://api.telegram.org".length), init);
  }
  return realFetch(input, init);
});
`,
      );
      // A fake bun first on PATH adds the preload to the plugin's real bun run.
      const bunWrap = join(bin, "bun");
      writeFileSync(bunWrap, `#!/bin/sh\ncmd=$1\nshift\nexec ${shq(process.execPath)} "$cmd" --preload ${shq(preload)} "$@"\n`);
      chmodSync(bunWrap, 0o755);
      // OBOR_BIN for the plugin: the built obor directly (no self-host step in a worktree).
      const oborShim = join(kit, "bin", "obor");
      writeFileSync(oborShim, `#!/bin/sh\nexec ${shq(oborBin)} "$@"\n`);
      chmodSync(oborShim, 0o755);

      const env: Record<string, string> = {
        HOME: home,
        PATH: `${bin}${delimiter}${process.env.PATH ?? "/usr/bin:/bin"}`,
        TMPDIR: process.env.TMPDIR ?? tmpdir(),
        LANG: process.env.LANG ?? "C.UTF-8",
        OBOR_STATE_HOME: stateHome,
        OBOR_PLUGIN_ROOT: kit,
      };

      // One project with an old wait already in its store: a first start begins at the feed's end and sends none.
      writeFileSync(join(project, ".obor", "config.json"), JSON.stringify({ project: { name: "alpha", agent_prefix: "al" } }) + "\n");
      writeFileSync(join(stateHome, "projects.json"), JSON.stringify({ alpha: project }) + "\n");
      const dbPath = join(project, ".obor", "state", "obor.db");
      const twoHoursAgo = new Date(Date.now() - 2 * 60 * 60_000);
      const oldTs = twoHoursAgo.toISOString();
      let db = new Database(dbPath);
      db.exec(SCHEMA);
      db.run(
        `INSERT INTO events (seq, ts, task, attempt, step, kind, class, data)
         VALUES (?, ?, 'msg', 1, 'agent.waiting', 'fact', '', ?)`,
        [
          1,
          oldTs,
          JSON.stringify({
            agent: "ob-l-03",
            task: "T-2",
            pane: "w1:p3",
            dialog: "permission",
            since: oldTs,
            note: "old wait",
          }),
        ],
      );
      db.close();

      let r = runSync(env, root, ["plugin", "add", pluginDir, "--yes"]);
      if (r.rc !== 0) throw new Error(`plugin add failed: ${r.out}${r.err}`);
      for (const args of [
        ["chat_id", "42"],
        ["web_url", "http://kit.test:6267/"],
      ]) {
        r = runSync(env, root, ["plugin", "set", "needs-you-telegram", ...args]);
        if (r.rc !== 0) throw new Error(`plugin set ${args[0]} failed: ${r.out}${r.err}`);
      }
      r = runSync(env, root, ["plugin", "set", "needs-you-telegram", "bot_token"], token + "\n");
      if (r.rc !== 0) throw new Error(`plugin set bot_token failed: ${r.out}${r.err}`);

      web = startWeb(env, root);
      const st0 = await waitFor("the plugin's first caught_up cursor", (): any => {
        const st = readJson(pluginStatePath);
        return st?.projects?.alpha?.cursor === 1 ? st : null;
      });
      expect(st0.projects.alpha.waits).toEqual({});
      expect(TG.sends()).toEqual([]);

      // A live wait opened ten minutes ago, followed by another record: the sweep before that record pushes it.
      const tenMinAgo = new Date(Date.now() - 10 * 60_000).toISOString();
      db = new Database(dbPath);
      db.run(
        `INSERT INTO events (seq, ts, task, attempt, step, kind, class, data)
         VALUES (?, ?, 'msg', 1, 'agent.waiting', 'fact', '', ?)`,
        [
          2,
          tenMinAgo,
          JSON.stringify({
            agent: "ob-l-01",
            task: "T-7",
            pane: "w1:p1",
            dialog: "permission",
            since: tenMinAgo,
            note: "permission: approve Bash",
          }),
        ],
      );
      db.run(
        `INSERT INTO events (seq, ts, task, attempt, step, kind, class, data)
         VALUES (?, ?, 'T-1', 1, 'merged', 'fact', '', '{"head":"abc"}')`,
        [3, new Date().toISOString()],
      );
      db.close();

      const sent = await waitFor("the wait's Telegram message", () => {
        const sends = TG.sends();
        return sends.length >= 1 ? sends : null;
      }, 20_000);
      expect(sent).toHaveLength(1);
      expect(sent[0].body).toMatchObject({
        chat_id: "42",
        text: [
          "🔔 alpha · ob-l-01 · T-7",
          "permission",
          "permission: approve Bash",
          "http://kit.test:6267/#/t/alpha/T-7",
        ].join("\n"),
      });
      const st1 = await waitFor("the wait stored as sent at cursor 3", (): any => {
        const st = readJson(pluginStatePath);
        const waits = st?.projects?.alpha?.waits ?? {};
        return st?.projects?.alpha?.cursor === 3 && Object.values(waits).some((w: any) => w?.sent) ? st : null;
      });
      expect(Object.keys(st1.projects.alpha.waits)).toHaveLength(1);

      const first = await waitFor("the first plugin process's pid", () => readJson(supervisorStatePath)?.plugins?.["needs-you-telegram"]?.pid || 0);
      expect(await stopWeb(web)).toBe(0);
      web = undefined;

      web = startWeb(env, root);
      const second = await waitFor("the plugin's second process", () => {
        const pid = readJson(supervisorStatePath)?.plugins?.["needs-you-telegram"]?.pid || 0;
        return pid && pid !== first ? pid : 0;
      });
      expect(second).not.toBe(first);
      const starts = await waitFor("the plugin's second start in its log", () => {
        let text = "";
        try {
          text = readFileSync(logPath, "utf8");
        } catch {}
        const lines = text.split("\n").filter((l) => l.includes("obor: started pid"));
        return lines.length >= 2 ? lines : null;
      });
      expect(starts.length).toBeGreaterThanOrEqual(2);
      await Bun.sleep(1500); // a duplicate push from the feed replay would land by now
      expect(TG.sends()).toHaveLength(1);
      expect(await stopWeb(web)).toBe(0);
      web = undefined;
    } catch (e) {
      const read = (p: string) => {
        try {
          return readFileSync(p, "utf8");
        } catch {
          return "(missing)";
        }
      };
      console.error(
        "e2e failure:",
        JSON.stringify(
          {
            webOutput: web?.output.join("") ?? "",
            supervisorState: read(supervisorStatePath),
            pluginState: read(pluginStatePath),
            pluginLog: read(logPath),
            list: read(join(stateHome, "plugins.json")),
            tgCalls: TG.calls,
          },
          null,
          2,
        ),
      );
      throw e;
    } finally {
      if (web) {
        try {
          await stopWeb(web);
        } catch {}
      }
      rmSync(root, { recursive: true, force: true });
    }
  },
  60_000,
);
