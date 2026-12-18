// needs-you-telegram: every agent wait on the owner in every obor project on this Mac, pushed to Telegram
// once the wait has stood PUSH_AFTER_MIN minutes (default 5).
// An obor plugin: obor web starts it with OBOR_BIN, OBOR_PLUGIN_SETTINGS and OBOR_PLUGIN_DATA (see README).
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { run, sleepFor } from "./follow";
import { webBase } from "./notify";
import { State } from "./state";
import { Telegram } from "./telegram";

const log = (m: string) => console.log(`${new Date().toISOString()} ${m}`);

const env = (name: string): string => {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set`);
  return v;
};

type Settings = { token: string; chatId: string; webUrl: string; pushAfterMin: number };

function loadSettings(): Settings {
  const path = env("OBOR_PLUGIN_SETTINGS");
  let raw: Record<string, unknown>;
  try {
    raw = JSON.parse(readFileSync(path, "utf8"));
  } catch (e) {
    throw new Error(`cannot read settings ${path}: ${(e as Error).message}`);
  }
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error(`settings ${path} is not a JSON object`);
  if (typeof raw.bot_token !== "string" || raw.bot_token === "") throw new Error(`setting bot_token is missing in ${path}`);
  if (typeof raw.chat_id !== "string" || raw.chat_id === "") throw new Error(`setting chat_id is missing in ${path}`);
  let pushAfterMin = 5;
  if (raw.push_after_min !== undefined) {
    if (typeof raw.push_after_min !== "number" || !Number.isFinite(raw.push_after_min) || raw.push_after_min <= 0) {
      throw new Error(`setting push_after_min in ${path} is not a positive number of minutes`);
    }
    pushAfterMin = raw.push_after_min;
  }
  return {
    token: raw.bot_token,
    chatId: raw.chat_id,
    webUrl: webBase(raw.web_url, process.env.OBOR_WEB_URL),
    pushAfterMin,
  };
}

let settings: Settings;
let statePath: string;
let oborBin: string;
try {
  settings = loadSettings();
  statePath = join(env("OBOR_PLUGIN_DATA"), "state.json");
  oborBin = env("OBOR_BIN");
} catch (e) {
  console.error(`needs-you-telegram: ${(e as Error).message}`);
  process.exit(1);
}

const stop = new AbortController();
for (const sig of ["SIGINT", "SIGTERM"] as const) process.on(sig, () => stop.abort());

await run(
  {
    obor: { cmd: [oborBin] },
    notify: {
      tg: new Telegram({ token: settings.token, chatId: settings.chatId, log }),
      state: new State(statePath),
      webUrl: settings.webUrl,
      log,
      now: Date.now,
      pushAfterMs: settings.pushAfterMin * 60_000,
    },
    sleep: sleepFor,
  },
  stop.signal,
);
