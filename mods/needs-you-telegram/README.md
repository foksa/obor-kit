# needs-you-telegram

Every needs-you in every obor project on this Mac reaches a Telegram chat (phone, iPad) as a message. It is a Bun
script that runs beside obor: it reads `obor projects` and each project's event feed, and nothing in obor starts it.

## What it does

- One process for the machine. It reads `obor projects`, runs `obor events --follow --json --after <cursor>` in each
  project's directory (one child per project), and rereads `obor projects` every 5 minutes to pick up a new project
  and drop a gone one. A child that exits is restarted with a backoff (1 s, doubling to 60 s).
- A record with `step == "needs-you"` and `kind == "fact"` (any task: a lane's, `review`, `nightly`, `disk`, `loop`)
  sends one message:

  ```
  🔔 obor-kit · T-2046
  lane L-01 · ob-l-01
  asks: may I run npm install?
  http://<OBOR_WEB_URL>/#/t/obor-kit/T-2046
  ```

  The reason is cut to 300 characters on one paragraph. A blocked pane adds `❓` and the last 200 characters of its
  question. A task id links the task's page in obor web; a project's own key (`nightly`, `disk`, `review`, …) links
  the project's page.
- The first fact of the same task that ends it edits its message, replacing `🔔` with one word: `unblocked`, `resumed`
  and `answered` say `✅ answered ·`, `merged` says `✅ merged ·`, and `dropped` says `dropped ·`. An `answered` fact's
  own task is `msg` and its `data.task` names the task it ends, so it finds that task's message. A fact of another task
  leaves the message open. A message Telegram no longer has is skipped.
- It logs one line per send (`<project>: needs-you <task> sent as <id>`) and per edit
  (`<project>: needs-you <task> <id> marked <fact>`); a send or edit that gave up has its own line. The token is never
  in a line.
- Cursors and sent message ids are in `~/.obor/mods/needs-you-telegram/state.json` (written atomically, mode 0600),
  per project. A restart follows each project from its saved seq and repeats nothing it handled. The first run of a
  project starts at the feed's current end: the old needs-yous are not sent.
- A send that Telegram refuses or cannot answer is retried on a 429 (after its `retry_after`), a 5xx or a network
  error (backoff 1 s, 2 s, 4 s; four tries), then logged and given up; the cursor still moves on. A crash between a
  send and the cursor's write sends that one message again.

## Run

```sh
bun run mods/needs-you-telegram/main.ts
```

From any directory; `obor` must be on `PATH` (or `OBOR_BIN` names it). It logs to stdout, ends on INT or TERM, and
stops its children. Nothing starts it for you: run it in a terminal, tmux, or your own launchd job.

Other environment: `OBOR_MOD_SETTINGS` (the settings file's path) and `OBOR_MOD_STATE` (the state file's path)
replace the two default paths.

## Settings

`~/.config/obor-mods/telegram.env`, written by you, mode 0600 (`chmod 600`), never in the repo:

```
TELEGRAM_BOT_TOKEN=123456:ABC-your-token
TELEGRAM_CHAT_ID=123456789
OBOR_WEB_URL=http://my-mac.tailnet.ts.net:8787
```

`OBOR_WEB_URL` is where obor web answers from the device that reads the message: the Mac's Tailscale address with the
port `obor web --listen` serves on, not `127.0.0.1`. The process refuses to start when a key is missing (the message
names it), when the file is missing, or when group or others can read the file. The token is never logged.

## Make the bot

1. In Telegram, open **@BotFather**, send `/newbot`, pick a name and a username ending in `bot`. BotFather replies
   with the token: that is `TELEGRAM_BOT_TOKEN`.
2. Open your new bot and send it any message (`/start`). A bot cannot write to a chat before the chat writes first.
3. Get the chat id: open `https://api.telegram.org/bot<token>/getUpdates` in a browser (or `curl` it) and read
   `result[0].message.chat.id`. That number is `TELEGRAM_CHAT_ID`. A group chat's id is negative; add the bot to the
   group and send a message there first.
4. Write the settings file, `chmod 600` it, and run the script. The same Telegram account on the phone and the iPad
   shows the same chat.

## Tests

```sh
cd mods/needs-you-telegram && bun test
```

On fakes: `fake-obor.ts` (a script that prints feed lines and `obor projects`) and `fake-telegram.ts` (`Bun.serve` on
a local port, the base URL injected). No network, no real obor, no npm dependency. They are not part of `make check`.

## Files

| File | Job |
|---|---|
| `main.ts` | process wiring: settings, state, signals |
| `follow.ts` | one follower per project, restart with backoff; the supervisor that rereads `obor projects` |
| `feed.ts` | what is read from obor: `obor projects`, the feed's lines, the feed's end |
| `notify.ts` | which records push or end a message, the message text, the cursor rule |
| `telegram.ts` | `sendMessage` and `editMessageText` with retries |
| `state.ts` | cursors and open message ids, written atomically |
| `settings.ts` | the env file: keys and mode check |

What the script had to work around, and which obor extension points would remove it: `docs/research/first-mod-gaps.md`.
