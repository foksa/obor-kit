# needs-you-telegram

An agent waiting on the owner's input in any obor project on this Mac reaches a Telegram chat (phone, iPad) as a
message, once the wait has stood a few minutes. It is a Bun script that runs beside obor: it reads one
`obor events --all` feed for every project, and nothing in obor starts it.

## What it does

- One process for the machine, with one child: `obor events --follow --all --json --after <cursor>` reads every
  project's feed side by side (each record carries its `project`), from any directory. The cursor is `end` on a
  first run and `<name>=<seq>,…` from the state file after that; a project the cursor does not name starts at its
  end. A child that exits is restarted with a backoff (1 s, doubling to 60 s) from the latest cursors.
- An `agent.waiting` fact (task `msg`: an agent's pane at a dialog only the owner answers) is kept pending in the state
  file with the fact's time. It sends one message once the wait has stood pending `PUSH_AFTER_MIN` minutes
  (default 5; a quiet feed is swept every 30 s for waits due):

  ```
  🔔 obor-kit · ob-l-01 · T-2046
  permission
  asks: may I run npm install?
  http://<OBOR_WEB_URL>/#/t/obor-kit/T-2046
  ```

  The title is project, agent and (for a lane's worker) its task; then the dialog kind and the pane's note or
  first line when the fact carries it (cut to 300 characters on one line). A task links the task's page in obor
  web; no task links the project's page. A needs-you fact sends nothing: the lead's to answer, not the phone's.
- Its `agent.waiting.ended` fact before the push drops it unsent; after the push it edits the message to
  `✅ answered · …`. A wait the owner cannot see coming ends the same way, in the one handling.
- It logs one line per send (`<project>: waiting <agent> sent as <id>`), per edit
  (`<project>: waiting <agent> <id> marked agent.waiting.ended`) and per wait dropped unsent; a send or edit that gave
  up has its own line. The token is never in a line.
- Cursors, pending waits and sent message ids are in `~/.obor/mods/needs-you-telegram/state.json` (written
  atomically, mode 0600), per project, keyed by the project's name.
- Restart rule: the one follow child replays each project's records past its saved cursor with no push until that project's `caught_up` line, then stores that line's seq as the cursor and sweeps that project (a wait opened and ended before the line drops unsent, one still open and due sends once), a project that never catches up is not swept and blocks no other, and a first run's `caught_up` at `end` stores each project's end so a restart asks `<name>=<seq>`, never bare `end`. A project's `joined` or `left` line drops it from the caught-up set again: a rejoin's replayed records are catch-up until its next `caught_up`, and a departed project is not swept while absent. A project whose name holds a `,` is left out of the cursor argument, so it joins at its end at each child start.
- A send that Telegram refuses or cannot answer is retried on a 429 (after its `retry_after`), a 5xx or a network
  error (backoff 1 s, 2 s, 4 s; four tries), then logged and kept pending for the next sweep; the cursor still
  moves on. A crash between a send and the cursor's write sends that one message again.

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
PUSH_AFTER_MIN=5
```

`OBOR_WEB_URL` is where obor web answers from the device that reads the message: the Mac's Tailscale address with the
port `obor web --listen` serves on, not `127.0.0.1`. `PUSH_AFTER_MIN` is optional (default 5): minutes a wait
stands pending before its push; a value that is no positive number of minutes refuses the start, naming it. The
process refuses to start when a key is missing (the message names it), when the file is missing, or when group or
others can read the file. The token is never logged.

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

On fakes: `fake-obor.ts` (a script that prints `obor events --all` records and each project's `joined`, `caught_up` and `left` lines from per-project feed files) and `fake-telegram.ts` (`Bun.serve` on
a local port, the base URL injected); a fake clock decides when a pending wait is pushed. No network, no real obor,
no npm dependency. They are not part of `make check`.

## Files

| File | Job |
|---|---|
| `main.ts` | process wiring: settings, state, signals |
| `follow.ts` | the one `events --all` follower: per-project catch-up to `caught_up`, restart with backoff, the quiet-feed sweep |
| `feed.ts` | what is read from obor: the `events --all` feed's lines and records |
| `notify.ts` | which records pend, push or end a message, the message text, the cursor rule |
| `telegram.ts` | `sendMessage` and `editMessageText` with retries |
| `state.ts` | cursors and pending waits with their sent message ids, written atomically |
| `settings.ts` | the env file: keys, `PUSH_AFTER_MIN` and the mode check |

What the script had to work around, and which obor extension points would remove it: `docs/research/first-mod-gaps.md`.
