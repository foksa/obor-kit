// needs-you-telegram: every agent wait on the owner in every obor project on this Mac, pushed to Telegram
// once the wait has stood PUSH_AFTER_MIN minutes (default 5).
//   bun run mods/needs-you-telegram/main.ts
// Settings: ~/.config/obor-mods/telegram.env (see README). State: ~/.obor/mods/needs-you-telegram/state.json.
import { run, sleepFor } from "./follow";
import { loadSettings, defaultSettingsPath } from "./settings";
import { State, defaultStatePath } from "./state";
import { Telegram } from "./telegram";

const log = (m: string) => console.log(`${new Date().toISOString()} ${m}`);

let settings;
try {
  settings = loadSettings(process.env.OBOR_MOD_SETTINGS || defaultSettingsPath());
} catch (e) {
  console.error(`needs-you-telegram: ${(e as Error).message}`);
  process.exit(1);
}

const stop = new AbortController();
for (const sig of ["SIGINT", "SIGTERM"] as const) process.on(sig, () => stop.abort());

await run(
  {
    obor: { cmd: [process.env.OBOR_BIN || "obor"] },
    notify: {
      tg: new Telegram({ token: settings.token, chatId: settings.chatId, log }),
      state: new State(process.env.OBOR_MOD_STATE || defaultStatePath()),
      webUrl: settings.webUrl,
      log,
      now: Date.now,
      pushAfterMs: settings.pushAfterMin * 60_000,
    },
    sleep: sleepFor,
    refreshMs: 5 * 60_000,
  },
  stop.signal,
);
