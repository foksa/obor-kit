import { afterAll, describe, expect, test } from "bun:test";
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { KEYS, loadSettings, parseEnv } from "./settings";

const dir = mkdtempSync(join(tmpdir(), "nyt-settings-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

const FULL = { TELEGRAM_BOT_TOKEN: "123:SECRET", TELEGRAM_CHAT_ID: "42", OBOR_WEB_URL: "http://mac.local:8787/" };

function write(name: string, env: Record<string, string>, mode = 0o600): string {
  const path = join(dir, name);
  writeFileSync(path, Object.entries(env).map(([k, v]) => `${k}=${v}\n`).join(""));
  chmodSync(path, mode);
  return path;
}

describe("loadSettings", () => {
  test("reads the three keys and drops the web url's trailing slash", () => {
    expect(loadSettings(write("ok.env", FULL))).toEqual({
      token: "123:SECRET",
      chatId: "42",
      webUrl: "http://mac.local:8787",
      pushAfterMin: 5,
    });
  });

  test("PUSH_AFTER_MIN is honoured when set, minutes as a number", () => {
    expect(loadSettings(write("push1.env", { ...FULL, PUSH_AFTER_MIN: "1" })).pushAfterMin).toBe(1);
    expect(loadSettings(write("push25.env", { ...FULL, PUSH_AFTER_MIN: "2.5" })).pushAfterMin).toBe(2.5);
  });

  test("a PUSH_AFTER_MIN that is no positive number of minutes is refused, naming it", () => {
    for (const [name, v] of [
      ["soon", "soon"],
      ["zero", "0"],
      ["neg", "-3"],
    ] as const) {
      const path = write(`push-${name}.env`, { ...FULL, PUSH_AFTER_MIN: v });
      expect(() => loadSettings(path)).toThrow("PUSH_AFTER_MIN");
    }
  });

  for (const key of KEYS) {
    test(`refuses a file without ${key}, naming it`, () => {
      const { [key]: _gone, ...rest } = FULL;
      const path = write(`no-${key}.env`, rest);
      expect(() => loadSettings(path)).toThrow(key);
    });
  }

  test("refuses an empty value as missing", () => {
    const path = write("empty.env", { ...FULL, TELEGRAM_CHAT_ID: "" });
    expect(() => loadSettings(path)).toThrow("TELEGRAM_CHAT_ID");
  });

  for (const mode of [0o640, 0o604, 0o644, 0o666]) {
    test(`refuses mode ${mode.toString(8)}: readable by group or others, never printing the token`, () => {
      const path = write(`mode-${mode.toString(8)}.env`, FULL, mode);
      let msg = "";
      try {
        loadSettings(path);
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg).toContain("readable by group or others");
      expect(msg).toContain("TELEGRAM_BOT_TOKEN");
      expect(msg).not.toContain("SECRET");
    });
  }

  test("accepts owner-only modes 0600 and 0400", () => {
    expect(loadSettings(write("m600.env", FULL, 0o600)).chatId).toBe("42");
    expect(loadSettings(write("m400.env", FULL, 0o400)).chatId).toBe("42");
  });

  test("refuses a missing file, naming its path", () => {
    expect(() => loadSettings(join(dir, "nope.env"))).toThrow("nope.env");
  });
});

describe("main.ts", () => {
  async function start(settings: string) {
    const p = Bun.spawn([process.execPath, join(import.meta.dir, "main.ts")], {
      stdout: "pipe",
      stderr: "pipe",
      env: { ...process.env, OBOR_MOD_SETTINGS: settings, OBOR_MOD_STATE: join(dir, "never-written.json"), OBOR_BIN: "/nonexistent/obor" },
    });
    const [err, code] = await Promise.all([new Response(p.stderr).text(), p.exited]);
    return { err, code };
  }

  test("refuses to start on a missing key: exit 1, the key named on stderr", async () => {
    const { TELEGRAM_CHAT_ID: _gone, ...rest } = FULL;
    const { err, code } = await start(write("main-nokey.env", rest));
    expect(code).toBe(1);
    expect(err).toContain("TELEGRAM_CHAT_ID");
  });

  test("refuses to start on a file others can read, without printing the token", async () => {
    const { err, code } = await start(write("main-loose.env", FULL, 0o644));
    expect(code).toBe(1);
    expect(err).toContain("readable by group or others");
    expect(err).not.toContain("SECRET");
  });
});

describe("parseEnv", () => {
  test("skips comments and blanks; takes export and one pair of quotes", () => {
    const env = parseEnv(`# c\n\nA=1\nexport B="two words"\nC='x'\nD = spaced \nnot a pair\n`);
    expect(env).toEqual({ A: "1", B: "two words", C: "x", D: "spaced" });
  });
});
