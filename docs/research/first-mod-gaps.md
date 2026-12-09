# First mod: what a script on today's extension points had to work around

The first mod is `mods/needs-you-telegram/`: every needs-you of every obor project on this Mac as a Telegram message,
a Bun script on `obor projects` and `obor events --follow --json` (owner 12-09, `docs/decisions.md`; the advisor's
step 2 in `docs/research/bun-rewrite-advice.md`). This is its gap report: each workaround, its cost in lines, and the
obor point that would remove it. It is the spec of obor's next extension point.

**Fact** = measured or read in the code (line counts are code lines of the mod, comments and blanks left out, from
`mods/needs-you-telegram/` as merged). **Opinion** = mine, marked. The mod is 418 code lines (7 modules) and 65
tests in 6 files; 133 of those lines (Telegram client 67, settings 38, wiring 28) are the mod's own work and stay
under any obor point.

## Ranked workarounds

Ranked by lines the mod carries for obor's sake, then by how much a user would feel the gap.

| # | Workaround | Cost (code lines) | What removes it |
|---|---|---:|---|
| 1 | **No machine-wide feed.** One `obor events --follow` child per project, in the project's directory (obor finds the project from cwd), a supervisor that parses `obor projects` text and rereads it every 5 min, a restart loop with backoff per child, an abortable sleep for both | `follow.ts` 78 + `parseProjects`/`listProjects` 15 + `spawnFeed` 10 + `lines` 14 = **117** | A feed across projects: `obor events --follow --all`, each record naming its project. Plus `obor projects --json` (the text row `<name> <path> serve <state>` is read from both ends because a path may hold spaces: 7 of the 15) |
| 2 | **The consumer owns its cursor.** The feed has no server-side consumer, so the script keeps the seq per project, writes it atomically after each record, and reads it back at start | `state.ts` 50, of which ~30 the cursor and the atomic write | A named consumer the server remembers (`--consumer <name>`), or serve running the command and keeping the seq (event commands) |
| 3 | **"Start at the end" has no verb.** The first run of a project reads the whole log to learn its last seq, parsing only the seq with a regex | `feedEnd` 16 + the first-run branch 4 = **20**. Runtime: obor-kit's log is 51,733 records, 25 MB, 0.36 s per read; the other four projects end at seq 10,026, 5,535, 3,008 and 307 | `obor events --after end` (or `--tail 0`, or a verb that prints the last seq). Serve's own rule for a command that is switched on ("from now") gives it for free |
| 4 | **The web link of a needs-you is not in the record or in any verb.** The script copies the page's hash routes (`#/t/<project>/<task>`, `#/p/<project>` from `web/src/lib/route.ts`) and guesses which task keys are tasks with a regex; a project's `project.task_id_pattern` makes the guess wrong. `obor status --json` shows `web.url` as `http://127.0.0.1:8787`, which a phone cannot open, so the address is a setting (`OBOR_WEB_URL`) | `linkFor` 4 + one setting + the copy of the routes | `obor web url [<project> [<task>]]` printing a link on the address `obor web --listen` serves (the tailnet one), or the same link as a field of the record |
| 5 | **No single fact ends a needs-you.** The script ends a message on the first of five facts of the task: `unblocked`, `resumed`, `dropped`, `merged`, or `answered` (whose data names the task it ends; `internal/app/event/steps.go`). A sixth ending fact would leave its messages with their 🔔 | 0 now; ~20 lines take the five facts, `answered`'s `data.task` included | One fact, `needs-you.ended` (task, key, how), written whatever ended it, would replace the list |
| 6 | **Free text in `reason` and `question`.** A reason can be several paragraphs of a lead's decision, a question is a pane's last lines with box-drawing characters. The script collapses whitespace, cuts the reason at 300 characters and keeps the tail of the question | `trim` + the text builder ~14 | A one-line field in the record: the cause line `obor status` and the lead's `[obor] needs-you …` line already word (`docs/design.md` "A needs-you reaches the lead") |
| 7 | **The owner's waits are not in the feed.** An agent blocked at a dialog in its pane — a role agent's deep dive, a lead's question — only the owner answers (`obor answer`), but serve's blocked observation toasts the desktop and records nothing a follower can read; the mod's only trigger is the needs-you fact, most of which the lead answers, so it pushes those at once and misses the waits that cannot continue without the owner | The push timer, the pending waits in the state file and the one ended fact: ~40 lines in `notify.ts`/`state.ts`/`follow.ts` | None left for this mod: feed facts `waiting{agent, task, pane, dialog, since}` and `waiting.ended{agent, since}` (task key `msg`) from the same observation, pushed after `PUSH_AFTER_MIN` minutes |

Smaller notes, not ranked:

- The sent message's id (to edit it on the answer) is the script's own state: `state.ts`'s other ~20 lines. Nothing in
  obor can hold a consumer's data for it.
- `obor events --follow` needs no workaround for a serve restart: the docs promise it reads the store and then serve
  again. The mod's restart loop is for a child that dies, which this run did not see.
- A project whose serve is down is still followed (the feed reads the store), so `obor projects`' serve column is
  parsed and ignored.
- `/api/v1/attention` (obor web) already lists every project's needs-you in force, machine-wide, with one read. It is a
  state, not a stream, so a script would poll it and diff, and it needs the web address. It is not what the spec
  asked the mod to use; it is the nearest thing obor has to gap 1.

## Which workarounds "event commands" would cover

Event commands (the advisor's pick: `on.<step>` in a project's config names a `commands.<name>` that serve runs with
the record as JSON on stdin; the script is idempotent by `seq`).

| # | Covered? | Why |
|---|---|---|
| 1 | **Not the scope, yes the plumbing.** The child, its restart, the backoff and the stream reader go (~65 lines): serve runs a stateless command per record | `on.<step>` lives in each project's `.obor/config.json`. "Every project on this Mac" becomes one config edit in each of five projects and in every new one, which a lead edits only when the owner asks. It needs a user-level place for the rule, or the `--all` feed |
| 2 | Yes for the cursor (serve keeps the seq) | The sent message ids stay the script's |
| 3 | Yes, if "from now" is the rule when `on.needs-you` is first set | The other four projects ending at seq 307 to 10,026 do not matter; obor-kit's 25 MB read goes |
| 4 | No | The command gets the record, not an address. It would need `OBOR_WEB_URL`-like data in its environment, or the link as a field |
| 5 | No, and it multiplies | The end of a needs-you is five steps, so five entries (`on.unblocked`, `on.resumed`, `on.dropped`, `on.merged`, `on.answered`) naming the same command in each project |
| 6 | No | The record's text is the same |

Count (opinion, from the table): of the 205 lines the mod spends on obor's behalf (gaps 1 to 4 and 6: 117 + 50 +
20 + 4 + 14), event commands remove about 115 (the plumbing of gap 1, the cursor, the end), and leave the scope
requirement as a config problem. The `--all` feed with `--after end` removes most of gaps 1 and 3 (137 lines) and
leaves the script a follower of one stream with one cursor and a restart loop.

## Recommendation (opinion)

In this order, each small:

1. **A machine-wide feed (`obor events --follow --all`, records carrying `project`) with `--after end`.** Gaps 1 and 3
   are 137 of the 205 lines and are what stops "every project on this Mac" being one process with one cursor.
2. **One `needs-you.ended` fact** (gap 5). It is the only gap that is a defect of the mod's output, not its size:
   messages that never turn to ✅. The mod takes five facts as ends, so a sixth ending fact would still leave its
   messages open.
3. **The link (gap 4)** as `obor web url`, because a phone message is useless without it and the address is the one
   thing a script cannot learn.
4. **Event commands** after 1 to 3, if a second mod wants push instead of a follower. They cover the delivery and the
   cursor well, but not the machine scope (needs a user-level rule) and not the three-step end; built first, they
   would move the mod's configuration into five projects' config files and leave gaps 4 to 6 as they are.

## Not verified

- Telegram itself: no call went to the real API. The tests run on a fake with `Bun.serve`; the lead's live check after
  merge needs the owner's bot.
- The real `obor` was run once, read-only, against the five registered projects with a fake Telegram: `obor projects`
  parsed, all five first-run cursors landed at their feeds' ends and nothing was sent. Hours of running, memory growth
  and a serve restart under `--follow` were not tried.
- Line counts are mine from the files; "~" marks a split I judged by eye.
