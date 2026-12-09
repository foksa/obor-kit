# opencode 2.2.0: the background service resumes orphaned sessions (incident 12-09)

Researcher findings for the lead. Nothing here was run against opencode: no opencode command was invoked, the db was read
from a copy, the source is the v2.2.0 tag.

## Answer

1. **What starts `serve --service`**: any opencode CLI command that is not given `--standalone` and talks to a server
   (`models`, `run`, `session *`, `stats`, `mcp *`, `plugin *`, `auth *`, `reload`, `api`, `mini`, `debug agents|config`, the bare TUI), plus
   `service start|restart`, `pair`, the Desktop app and SDK clients. The 12-09 trigger was `opencode models` (no `--standalone`).
   The only switch is `{"disabled": true}` in `~/.config/opencode/service.json`, and it covers only the first group
   (not `service start|restart`, `pair`, Desktop, SDK). No env var turns it off. **`--standalone` sessions are never swept by
   the service's own server, but they share its database, so the service resumes them anyway** if their claim is left behind.
2. **Resume rule**: the sweep is not about idle/interrupted/archived. It resumes every **root session whose `time_suspended`
   is not NULL** (a "claim" written when a turn starts, cleared when the turn ends in a terminal event), once, at the boot of the
   managed service. `idle_outcome`, `time_idle` and `time_archived` are never read. **Archiving does not make a session
   non-resumable.** A claim is left behind when the process running the turn ends without a terminal event: a kill, or a
   graceful server shutdown mid-turn (which keeps the claim on purpose). The claim has no owner column, so the service also
   resumes sessions of **live** standalone workers that are mid-turn when it boots.
3. **What obor should do**: (a) after a worker's process is confirmed gone, release its claim by session id with one SQL
   `UPDATE` (the same write opencode's own `store.release` does), for stop, drop and finish alike; (b) set
   `disabled: true` in service.json and deny non-`--standalone` opencode commands for agents and the lead; (c) never rely on
   archive or on a launch flag/config key (none exists). **Existing 989 sessions: nothing to do. Only 1 of 1443 sessions is
   claimed: T-1754's `ses_dc04445d7ffet211LHfnnaDyNe`.** Release it with the same `UPDATE` (history kept), or delete it with
   `opencode --standalone session delete <id>` (history lost). Details and the SQL below.

Sources are `packages/…` paths of github `sst/opencode` (now `anomalyco/opencode`) at tag `v2.2.0`, commit `1097e26` (tarball
top dir `anomalyco-opencode-1097e26/`). The installed binary (`~/.opencode/bin/opencode`, log says `version=2.2.0`) contains the same
strings as the source (`The server restarted while you were working`, `Execution was interrupted repeatedly and will not be resumed automatically`,
`Run with a private server instead of the background service`, `Failed to drain Session`, `Unknown service config key`): the code is the
same release, not byte-compared.

## 1. What starts `serve --service`

**The command line.** `ServiceConfig.options()` builds `command: [...selfCommand(), "serve", "--service"]`
(`cli/src/services/service-config.ts:151-160`). `serve --service` is mode `service` (`cli/src/commands/handlers/serve.ts:11`).

**Who calls it** (all `Service.ensure`, which reuses a healthy server or spawns the command above, `client/src/effect/service.ts:45-49`):

- `ServerConnection.resolve()` → `resolveManaged` → `Service.ensure` (`cli/src/services/server-connection.ts:47-56`, `:80-90`)
  unless `--standalone`, `--server`, or `disabled` (below). Its callers, all in `cli/src/commands/handlers/`: `models.ts:12`,
  `run.ts:10`, `stats.ts:19`, `mini.ts:13`, `api.ts:21`, `reload.ts:12`, `default.ts:35` (the bare TUI, passes
  `standalone: input.standalone`), `session/{list.ts:13,export.ts:19,delete.ts:13,import.ts:29}`, `mcp/{list.ts:12,auth.ts:24,logout.ts:15}`,
  `plugin/{list.ts:19,inventory.ts:19}`, `auth/shared.ts:9`, `debug/{agents.ts:12,config.ts:13}` (`debug/heap-dump.ts:57` only with `--server`).
- Direct `Service.ensure`: `service/start.ts:11`, `service/restart.ts:16`, `pair.ts:27`.
- Desktop app: `desktop/src/main/service/background-service.ts:56-64` (`serve --service`). `/opt/homebrew/Caskroom/opencode-desktop/2.1.3` is installed; I did not check whether an app is linked/run.
- Library default: `client/src/service.ts:29`, `client/src/promise/service.ts:41`, `client/src/effect/service.ts:61` (`["opencode","serve","--service"]`); `gui-plugins/src/pairing/main.ts:48` runs `service` subcommands.

**Evidence for 12-09** (`~/.local/share/opencode/log/opencode.log`): line 75797 `run=b3b06fda … args=["models"]` at 09:13:30.904Z, line 75799
`run=c46090b6 … args=["serve","--service"]` at 09:13:35.985Z (the 5 s is `ensure` spawning and waiting for health), line 77506 `shutdown started signal=SIGTERM`
at 09:26:35.545Z. Local time is UTC+1 (10:13:35 local), matching the edits at 10:14-10:20.

**Off switches.**

- `--standalone` (`cli/src/commands/commands.ts:13-18`, `ServerFlags` `:27`): the command runs a private server instead. Accepted
  by commands declaring `globalFlags: ServerFlags`: `api` (110), `debug agents|config` (128-129), `auth` (166), `mcp list|auth|logout` (242,269,276),
  `plugin list|check|update` (286,302,312), `models` (330), `stats` (334), `mini` (365), `run` (401), `session` (443), `reload` (535), and the bare TUI.
  Not accepted by `service *`, `pair`, `serve`. (Flag position, before or after the subcommand, not tested: I may not run opencode.)
- `service.json` `{"disabled": true}`: `server-connection.ts:47` `if (standalone || (yield* ServiceConfig.read()).disabled === true) → Standalone.start()`.
  File = `<Global.config>/service.json` (`service-config.ts:44-47`, `:138`; schema `:15-28`, keys `:31`), where `Global.config = OPENCODE_CONFIG_DIR ?? XDG config`
  (`util/src/global.ts:79`). `opencode service set disabled true` writes it and stops the service (`service-config.ts:263-266`) but is a non-`--standalone`
  command; editing the file by hand is equivalent. It does **not** affect the direct callers above or Desktop/SDK. **`~/.config/opencode/service.json` exists now
  (64 bytes, Oct 28) with only a `password` key.**
- No env var and no `opencode.json` key: the service reads only `service.json` (7 keys: disabled, remote, hostname, port, password, cors, env), and `OPENCODE_CONFIG`
  is the opencode.json layer (`server-process.ts:132` `config.file`), a different file. Searched `packages/` for the string `--service` and for env names near the
  restart code: none found.

**Are `--standalone` sessions ever picked up by the service?**

- The standalone server is a separate process: `opencode serve --stdio --port 0` (`cli/src/services/standalone.ts:17-20`), mode `stdio`. In `server-process.ts` only
  mode `service` creates `serviceOptions` (`:70`) and passes the `lifecycle` object (`:146-148`); the restart sweep runs only `if (lifecycle)`
  (`server/src/process.ts:108-110`, `installRestartContinuity` `:242-244`). So **a standalone server never runs the sweep**.
- It **does use the same database**: `database: { path: databasePath(global.data) }` for every mode (`server-process.ts:115`). Claims written by a standalone worker
  sit in `~/.local/share/opencode/opencode.db`, and the service reads that db. That is how the old worker sessions were picked up. The doc comment
  (`core/src/session/execution/restart.ts:55-61`) says the sweep "assumes every orphaned claim's owner is dead" and cites only the managed-server protocol; it does
  not consider standalone servers sharing the db.
- Other callers of the sweep: `server/src/fetch.ts:47` and `sdk/src/internal/host.ts:56` (embedded hosts; the SDK default db is `:memory:`, `host.ts:41`). I did not
  trace whether any CLI path reaches them; the log shows only `serve --service` runs.

## 2. The resume rule

**Claim and release** (`core/src/session/execution.ts`, `store.ts`):

- Turn start publishes `Execution.Started` with `claimOnCommit` (`execution.ts:109-113`, `:78-80`), which runs `store.claim`: `time_suspended = now() WHERE time_suspended IS NULL` (`store.ts:218-229`).
- Terminal events (`execution.ts:116-143`): `Succeeded` releases (`:122`); `Failed` releases (`:135-141`); `Interrupted` with reason `user` releases (`:128-131`), with reason
  `shutdown` publishes **without** the release hook, so the claim stays ("Deliberate stops release the claim; shutdown keeps it for restart continuity", `:126`; design
  comment `:73-77`). `store.release` = `time_suspended = NULL, resume_attempts = 0` (`store.ts:230-237`).
- `interrupt(sessionID)` only acts on an execution **owned by this process**; "Idle interruption is a no-op" (`execution.ts:26-37`, `:150-152`). The HTTP route is
  `server/src/handlers/session.ts:608-613`. So an orphan claim cannot be released through any API: no server has the session active.
- What interrupts mean for a standalone worker: the TUI's Esc-Esc calls `session.interrupt` (mini TUI: `tui/src/mini/runtime.ts:382`, `footer.ts:994`; I did not read the full TUI's
  binding), which is reason `user` and releases the claim once cleanup settles ("Interruption acknowledges before cleanup settles", `execution.ts:157`). When the standalone
  server just ends (TUI exit, SIGTERM, stdin EOF: `server-process.ts:233 waitForStdinClose`, `standalone.ts:30-31`) a running drain is interrupted with reason `shutdown`
  (`execution.ts:49`: interrupt cause with no reason → `shutdown`) and the claim stays. A SIGKILL or pane kill leaves it too (`restart.ts:47-50`).

**The sweep** (`core/src/session/execution/restart.ts`, run once at service boot: `server/src/process.ts:108-110`, no timer):

1. `listSuspended()` = `time_suspended IS NOT NULL AND parent_id IS NULL`: root sessions only (`store.ts:207-217`). **No filter on `time_archived`, `idle_outcome`, `time_idle`,
   or session age.** Readers of those columns are only the idle projector and `info.ts` (searched `core/ server/ cli/`: `projector.ts:465-466`, `info.ts:51-57`, `store.ts:161`, `transfer.ts`).
2. Skip sessions active in **this** process (`restart.ts:194,220`; `active` is process-local, `execution.ts:19`).
3. `prepareResume`: `countResume` +1 (`store.ts:252-264`); if attempts > 10 (`restart.ts:33,82`; not configurable: `layer()` is built without options, `:239`) publish
   `Failed("Execution was interrupted repeatedly and will not be resumed automatically")` and release (`:82-91`); else publish a synthetic user message
   "The server restarted while you were working. Continue from where you left off without repeating completed work." (`:15-16,92-97`).
4. `execution.resume(sessionID)` forked per session, unbounded concurrency (`restart.ts:221-227`): a real model turn, run in the session's own `directory` (`execution.ts:90-101`
   `instances.provide(session)`). A missing directory fails with `FileSystem.DirectoryNotFoundError` → `Failed` → claim released: 21 sessions did that at 09:13:36Z
   (`log run=c46090b6 "Failed to drain Session"`, 21 distinct ids).
5. A second, rarer path: pending **background jobs** (kv rows `job.background/…`, `core/src/job.ts:37,442-451`) are recovered at the same boot; a recovered subagent completion can wake its parent
   (`restart.ts:149-156`: `resume: suspended.has(parent) ? false : undefined`; shell recoveries pass `resume: false`, `:127-129`). The db has **0** such rows now.

**Why T-1754 is still claimed**: the service resumed it at 09:13Z with `resume_attempts` 0→1 and ran it until obor's lead stopped the service (SIGTERM, log line 77506, 09:26:35Z);
its last message is 10:26:30 local. A server stopped mid-turn keeps the claim (`execution.ts:126-131`), so it is orphaned again and **the next service start will resume it again**
(its worktree `obor-kit-wt/L-02` exists, so it would run).

**How a session is made non-resumable** (all verified in source):

| Way | Works? | Source |
|---|---|---|
| Terminal event in a process that owns the turn (turn finishes, or `session.interrupt` from the owner and let it settle) | yes, releases the claim | `execution.ts:116-143` |
| Archive (`PATCH session {archived:true}`) | **no**: sets `time_archived` only, sweep ignores it | `projector.ts:651-656`, `session.ts:76-80`, `store.ts:211` |
| Delete the session (`opencode [--standalone] session delete <id>`, route `session.remove`) | yes, the row is gone, history too | `handlers/session/delete.ts:13-17`, `server/src/handlers/session.ts:186-190`, `projector.ts:584-588` |
| `UPDATE session_v2 SET time_suspended=NULL, resume_attempts=0` | yes, same effect as `store.release` minus the terminal event (see caveats) | `store.ts:230-237` |
| Launch flag / env var / `opencode.json` key / `OPENCODE_CONFIG` entry | **none exists**: no reader of any such setting in the claim, release or sweep code | `restart.ts`, `execution.ts`, `store.ts` |
| Delete the session's directory | resume fails once, then `Failed` releases it | log, `execution.ts:96-99` |
| Let the sweep run 10 times without a finish | terminalizes, but needs the service to run | `restart.ts:82-91` |

## 3. What obor should do

Root cause in one line: **a worker whose turn is cut off (stop, drop, kill) leaves a claim in the shared db, and any later `serve --service` boot replays it.** On this machine
it was 4 of 989 worker sessions (T-1571, axis-alies L-02, T-1755, T-1754; the 21 `DirectoryNotFound` ones were test/tmp sessions); finished workers are fine
(1373 `succeeded`, claims released).

**R1. Release the claim when a worker ends (the guarantee).** For every lane in every project, after obor has confirmed the worker's process is gone (stop, drop and
finish alike, the same code path), run, per session id obor knows for that lane:

```sql
-- sqlite3 ~/.local/share/opencode/opencode.db (busy_timeout ≥ 5000; the db is WAL)
UPDATE session_v2 SET time_suspended = NULL, resume_attempts = 0
 WHERE id = :session_id AND time_suspended IS NOT NULL;
```

This is exactly `store.release` (`store.ts:233`). Caveats: it is a write into opencode's private schema (`time_suspended`/`resume_attempts` exist in 2.2.0: `session/sql.ts:71-72`,
migration `20260811161259_execution_claim_attempts.ts`), so pin it to the opencode version and fail soft (log, keep going); it publishes no terminal event, so the session's
`time_idle`/`idle_outcome` stay NULL (UI shows it not idle; harmless for resume); only do it when no process owns the session (a live owner would just re-claim at its next turn start). Which of
obor's records gives the session id (the plugin binds an inbox per session, `kinds/opencode/kind/kind.go:44-49`; titles are `Obor job T-xx/n/work`) is obor's call.
Alternative with a public API: `opencode --standalone session delete <id>` for a lane that is dropped for good (it removes the history, so not for a stop that obor may
resume with `--session`, `kind.go:226`).

**R2. Make the stop itself clean where possible (reduces how often R1 matters).** End a working worker by interrupting first (the kind's `interrupt: esc,esc`, `kind.go:176`),
wait until the TUI is idle (the turn settles with reason `user`, which releases), only then `/exit`. Exiting or killing the pane while the TUI is "working" is what leaves the claim.
This cannot cover a crash or SIGKILL, hence R1 stays.

**R3. A backstop sweep.** At obor start (or `obor doctor`): select `id, directory, title FROM session_v2 WHERE time_suspended IS NOT NULL AND parent_id IS NULL` and apply R1 to those
that are obor's (title `Obor job%` or directory under an obor worktree) and not owned by a live lane. Do not touch other claims: a user's own TUI session that is mid-turn
has one too, and there is no owner column to tell.

**R4. Keep the service from starting.** (a) Add `"disabled": true` to `~/.config/opencode/service.json`, keeping the `password` key; then every `ServerConnection.resolve()` command
(`models`, `session`, `run`, …) uses a private server (`server-connection.ts:47`). (b) The lead and agents run `opencode --standalone <cmd>` for anything that is not the lane TUI
(`models`, `session`, `run` accept it); consider a hook rule denying an `opencode` command line without `--standalone`, like the existing `opencode run` rule. (c) The disabled flag does not
stop `service start|restart`, `pair`, the Desktop app or SDK clients: keep those out of agents' reach. If lanes get their own `OPENCODE_CONFIG_DIR`, `service.json` is read from there
(`global.ts:79`), so the flag matters per config dir; lanes themselves already pass `--standalone` (`kind.go:193`) so they never start it.
(d) **Never start the service while workers are mid-turn**: their claims are live and the sweep would run a second copy of each session in the service process (nothing checks ownership).

**One-time cleanup (no service needed).** db copy taken 10:28 local, WAL empty so the copy is complete:

- 1443 sessions; **989** match `title LIKE 'Obor job%'`; 0 archived; 27 with a parent.
- **`time_suspended IS NOT NULL`: exactly 1** → `ses_dc04445d7ffet211LHfnnaDyNe` ("Obor job T-1754/1/work", `obor-kit-wt/L-02`, `resume_attempts` 1, claimed 2026-12-04 07:26:37 local).
  The other three resumed sessions finished (`succeeded`, claim released at 10:14-10:16 local); T-1755's `ses_dc0443898ffeEeHkDXzBaZmUb4` is `succeeded` with `time_suspended` NULL.
- So the other 988 are already non-resumable, and **archiving them would change nothing** for resume (`store.ts:211`). Do not archive.
- T-1754: run the R1 `UPDATE` with `:session_id = ses_dc04445d7ffet211LHfnnaDyNe` once, with no opencode process running (`ps` at 10:3x local showed none; recheck before writing), or
  `opencode --standalone session delete ses_dc04445d7ffet211LHfnnaDyNe` if its history is not wanted. Verify afterwards:
  `SELECT count(*) FROM session_v2 WHERE time_suspended IS NOT NULL;` → 0. Also confirm `SELECT count(*) FROM kv WHERE key LIKE 'job.background/%';` stays 0.
- Set `disabled: true` (R4a) before the next non-standalone opencode command is run by anyone.
- The 12-09 redo: T-1754's and T-1755's resumed sessions already edited today's worktrees (10:14-10:20 local); that work is separate from the claim and is not undone by any of the above.

## Not verified / unknown

- **How exactly T-1754/T-1755 were orphaned on 12-04.** The `event` table has 0 rows, so the terminal event can't be read back. Both sessions were created 07:26 and their last messages
  are 07:30:42 and 07:31:16 (tool/step messages, no final answer), so the turn was cut mid-way; whether by a pane close, a `/exit`, or an interrupt that did not settle is not provable.
  The same for T-1571 (created 11-25) and the axis-alies session (11-15).
- Whether the full TUI's Esc-Esc (not `mini`) calls `session.interrupt` with reason `user`; read only `tui/src/mini/runtime.ts:382`.
- Whether a TUI `/exit` during a turn interrupts with reason `shutdown` or `user`: from the code, ending the standalone server (EOF/SIGTERM) gives `shutdown`; the TUI's own exit path
  (`tui/src/mini/runtime.queue.ts:78` "exiting should only detach the TUI") was not traced into the full TUI. A live test would settle it, but needs a worker session (not run).
- Whether the Desktop app is installed and would start the service on launch.
- Behaviour of 2.2.0 with `service.json` `disabled` while a service is already registered/running: the code path is `resolve()` only; the sweep itself is unaffected.
- Newer releases: v2.4.x/v2.5.0 exist (released 12-04 to 12-09); this doc is 2.2.0 only. The `restart.ts` design comment says recovery is intentional, so expect the behaviour to stay.

## Files

Source reading was in a scratch tarball of the v2.2.0 tag (not in the repo). Db queries ran on a copy of `opencode.db` (original, wal and shm untouched). Nothing in the repo was
changed except this file.
