// Settings: a KEY=VALUE env file the owner writes, never in the repo. The process refuses to start on a missing key
// (naming it) and on a file group or others can read (the file holds the bot token).
import { statSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

export const KEYS = ["TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID", "OBOR_WEB_URL"] as const;

export type Settings = { token: string; chatId: string; webUrl: string };

export const defaultSettingsPath = () => join(homedir(), ".config", "obor-mods", "telegram.env");

// parseEnv reads `KEY=VALUE` lines: `#` comments, an optional `export `, one pair of quotes around a value.
export function parseEnv(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (line === "" || line.startsWith("#")) continue;
    const m = /^(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$/.exec(line);
    if (!m) continue;
    let v = m[2].trim();
    if (v.length >= 2 && (v[0] === '"' || v[0] === "'") && v[v.length - 1] === v[0]) v = v.slice(1, -1);
    out[m[1]] = v;
  }
  return out;
}

// loadSettings throws an Error whose message says what to fix; main prints it and exits 1.
export function loadSettings(path: string): Settings {
  let mode: number;
  try {
    mode = statSync(path).mode;
  } catch {
    throw new Error(`settings file ${path} not found (it holds ${KEYS.join(", ")}; see README)`);
  }
  if (mode & 0o077) {
    throw new Error(
      `settings file ${path} is readable by group or others (mode ${(mode & 0o777).toString(8)}); it holds ` +
        `TELEGRAM_BOT_TOKEN: chmod 600 ${path}`,
    );
  }
  const env = parseEnv(readFileSync(path, "utf8"));
  for (const k of KEYS) {
    if (!env[k]) throw new Error(`${k} is missing in ${path}`);
  }
  return { token: env.TELEGRAM_BOT_TOKEN, chatId: env.TELEGRAM_CHAT_ID, webUrl: env.OBOR_WEB_URL.replace(/\/+$/, "") };
}
