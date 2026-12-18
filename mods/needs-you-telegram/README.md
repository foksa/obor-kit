# needs-you-telegram

An agent waiting on the owner's input in any obor project on this Mac reaches a Telegram chat (phone, iPad) as a
message, once the wait has stood a few minutes. It is a machine-wide obor plugin: obor web starts and restarts it,
and it reads one `obor events --all` feed for every project.

## Add it

In a terminal tab on this machine:

```sh
obor plugin add ~/.obor/kit/mods/needs-you-telegram
obor plugin set needs-you-telegram
```

`obor plugin add` links the released kit's copy of this directory in place and asks for the required settings
(`bot_token`, `chat_id`). `obor plugin set needs-you-telegram` asks for every setting in turn: `bot_token` is read
with no echo, and an empty answer leaves an optional setting unset. Set one setting at a time with:

```sh
obor plugin set needs-you-telegram web_url http://my-mac.tailnet.ts.net:6267
obor plugin set needs-you-telegram push_after_min 5
obor plugin set needs-you-telegram bot_token
```

A secret is read with no echo on a terminal, or from stdin when stdin is not a terminal; it is never passed as an
argument. obor stores the values in the plugin's settings file, mode 0600.

### Carry over a telegram.env

To carry over the values of an existing `~/.config/obor-mods/telegram.env`, read that file yourself and enter each
value at the prompts:

| Key in `telegram.env` | Plugin setting |
| --- | --- |
| `TELEGRAM_BOT_TOKEN` | `bot_token` |
| `TELEGRAM_CHAT_ID` | `chat_id` |
| `OBOR_WEB_URL` | `web_url` (optional) |
| `PUSH_AFTER_MIN` | `push_after_min` (optional; default 5) |

Enter `bot_token` at the no-echo prompt, never on a command line. The README and obor never print or copy the
token. When `web_url` is empty, the message link uses `OBOR_WEB_URL`, the address obor web hands the plugin (its
Tailscale Serve address when there is one). When neither is set, the message goes out without a link.

## What it does

- One process for the machine, started by obor web, with one child: `$OBOR_BIN events --follow --all --json
  --after <cursor>` reads every project's feed side by side (each record carries its `project`), from any
  directory. The cursor is `end` on a first start and `<name>=<seq>,…` from the state file after that; a project
  the cursor does not name starts at its end. A first start begins at each feed's end, so no older wait is sent.
  A child that exits is restarted with a backoff (1 s, doubling to 60 s) from the latest cursors.
- An `agent.waiting` fact (task `msg`: an agent's pane at a dialog only the owner answers) is kept pending in the state
  file with the fact's time. It sends one message once the wait has stood pending `push_after_min` minutes
  (default 5; a quiet feed is swept every 30 s for waits due):

  ```
  🔔 obor-kit · ob-l-01 · T-2046
  permission
  asks: may I run npm install?
  http://<web_url or OBOR_WEB_URL>/#/t/obor-kit/T-2046
  ```

  The title is project, agent and (for a lane's worker) its task; then the dialog kind and the pane's note or
  first line when the fact carries it (cut to 300 characters on one line). A task links the task's page in obor
  web; no task links the project's page. A needs-you fact sends nothing: the lead's to answer, not the phone's.
- Its `agent.waiting.ended` fact before the push drops it unsent; after the push it edits the message to
  `✅ answered · …`. A wait the owner cannot see coming ends the same way, in the one handling.
- It logs one line per send (`<project>: waiting <agent> sent as <id>`), per edit
  (`<project>: waiting <agent> <id> marked agent.waiting.ended`) and per wait dropped unsent; a send or edit that gave
  up has its own line. The token is never in a line.
- Cursors, pending waits and sent message ids are in `OBOR_PLUGIN_DATA/state.json`
  (`~/.obor/plugins/needs-you-telegram/data/state.json`), written atomically, mode 0600, per project, keyed by the
  project's name.
- Restart rule: the one follow child replays each project's records past its saved cursor with no push until that project's `caught_up` line, then stores that line's seq as the cursor and sweeps that project (a wait opened and ended before the line drops unsent, one still open and due sends once), a project that never catches up is not swept and blocks no other, and a first start's `caught_up` at `end` stores each project's end so a restart asks `<name>=<seq>`, never bare `end`. A project's `joined` or `left` line drops it from the caught-up set again: a rejoin's replayed records are catch-up until its next `caught_up`, and a departed project is not swept while absent.
- A send that Telegram refuses or cannot answer is retried on a 429 (after its `retry_after`), a 5xx or a network
  error (backoff 1 s, 2 s, 4 s; four tries), then logged and kept pending for the next sweep; the cursor still
  moves on. A crash between a send and the cursor's write sends that one message again.

## Runtime and settings

obor web runs `bun run main.ts` in this directory and gives it `OBOR_BIN` (the kit's `obor`), `OBOR_PLUGIN_SETTINGS`
(the effective settings JSON), `OBOR_PLUGIN_DATA` (this plugin's data directory), and `OBOR_WEB_URL` when obor web
knows the address other devices use. It ends on INT or TERM and stops its children.

`obor-plugin.json` declares the settings obor validates and writes to `OBOR_PLUGIN_SETTINGS`:

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `bot_token` | `secret`, required | | Bot token from @BotFather |
| `chat_id` | `string`, required | | Chat id the message goes to |
| `web_url` | `string` | | obor web's address as the phone reaches it; wins over `OBOR_WEB_URL` |
| `push_after_min` | `number`, minimum 1 | `5` | Minutes a wait stands pending before its push |

`OBOR_WEB_URL` is where obor web answers from the device that reads the message: the Mac's Tailscale serve address
with the port `obor web --listen` serves on, not `127.0.0.1`. A `web_url` setting wins over it; with neither, the
message carries no link.

## Make the bot

1. In Telegram, open **@BotFather**, send `/newbot`, pick a name and a username ending in `bot`. BotFather replies
   with the token: that is `bot_token`.
2. Open your new bot and send it any message (`/start`). A bot cannot write to a chat before the chat writes first.
3. Get the chat id: open `https://api.telegram.org/bot<token>/getUpdates` in a browser (or `curl` it) and read
   `result[0].message.chat.id`. That number is `chat_id`. A group chat's id is negative; add the bot to the
   group and send a message there first.
4. Add and set the plugin as above; obor web starts it on the next settings save. The same Telegram account on the
   phone and the iPad shows the same chat.

## Tests

```sh
cd mods/needs-you-telegram && bun test
```

On fakes: `fake-obor.ts` (a script that prints `obor events --all` records and each project's `joined`, `caught_up` and `left` lines from per-project feed files) and `fake-telegram.ts` (`Bun.serve` on a local port, the base URL injected); a fake clock decides when a pending wait is pushed. No network, no npm dependency. They are not part of `make check`.

`e2e.test.ts` runs the built `obor` (`dist/obor`, or `OBOR_BIN`) against a temporary state home, a project store
with a recorded wait and a fake Telegram: it adds this directory by link, sets the plugin's settings, starts
`obor web`, checks the message arrives, restarts `obor web` and checks nothing is sent twice. It runs when a built
binary is present.

## Files

| File | Job |
| --- | --- |
| `main.ts` | process wiring: settings from `OBOR_PLUGIN_SETTINGS`, state under `OBOR_PLUGIN_DATA`, signals |
| `obor-plugin.json` | the plugin manifest: run command, needs, settings |
| `follow.ts` | the one `events --all` follower: per-project catch-up to `caught_up`, restart with backoff, the quiet-feed sweep |
| `feed.ts` | what is read from obor: the `events --all` feed's lines and records |
| `notify.ts` | which records pend, push or end a message, the message text, the web base, the cursor rule |
| `telegram.ts` | `sendMessage` and `editMessageText` with retries |
| `state.ts` | cursors and pending waits with their sent message ids, written atomically |

What the script had to work around, and which obor extension points would remove it: `docs/research/first-mod-gaps.md`.
