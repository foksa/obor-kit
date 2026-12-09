# Disposable sessions: where each kind keeps one, how to delete it, what obor still reads

Researcher findings for the lead. Owner decision 12-09 (`docs/decisions.md:12-15`): sessions obor starts are disposable except the lead's
(the advisor's too, as a trial default); deleted right when obor is done, no grace period. Nothing was deleted. No session was started: only
`--help`, `--dry-run` and read-only queries on copies of the dbs (scratchpad). Sources: `claude 2.1.340`, `codex-cli 0.174.0` (source tag
`rust-v0.174.0`, commit `1aa9d8b`), `opencode 2.2.0` (source tag `v2.2.0`; see `opencode-service-resume.md`), `agy 1.5.27` (closed source:
`--help` and a `--dry-run` only), `pi 1.7.0` (the installed bundle). Sizes are the files' bytes, measured 12-09 ~10:40 local.

## Answer

| | claude | codex | opencode | agy | pi |
|---|---|---|---|---|---|
| **Stored in** | `~/.claude/projects/<cwd-enc>/<id>.jsonl` + `<id>/` (tool results), `~/.claude/file-history/<id>/`, lines in `~/.claude/history.jsonl`, one entry per git root in `~/.claude.json` | rollout `~/.codex/sessions/Y/M/D/rollout-*-<id>.jsonl` (only recent ones), history in `~/.codex/thread_history_1.sqlite` (745M), row in `state_5.sqlite`, line in `session_index.jsonl` and `history.jsonl` | one row + messages in `~/.local/share/opencode/opencode.db` (`session_v2`, `session_message` = 844 of 940 MB), git snapshot dirs `…/snapshot/<project>/<hash(worktree)>` | `~/.gemini/antigravity-cli/conversations/<id>.db` + `brain/<id>/`, row in `conversation_summaries.db`, entry in `cache/last_conversations.json` | one file `~/.pi/agent/sessions/--<cwd>--/<ts>_<id>.jsonl`, nothing else |
| **Obor's own?** | obor names the id (`--session-id`), fact `source: launch` + SessionStart hook | launch reads the id from the new rollout (`source: codex transcript`) | the plugin hook (`opencode/obor.js`); title `Obor job T-x/n/work`; `directory` = a worktree | SessionStart hook; title `Obor Job T-x/n/work …`; workspace = a worktree | SessionStart hook (extension); obor names the id (`--session-id`) |
| **Supported delete** | **none per session.** `claude purge [path]` per **project** (cwd); `cleanupPeriodDays` (≥ 1, already 5 here); `--no-session-persistence` only with `-p`. Per session: delete the files by id (obor's own code) | **`codex delete <uuid> --force`** (`cli/src/main.rs:220,417-424`); `codex archive` only flags | **`opencode --standalone session delete <id>`** (`cli/src/commands/handlers/session/delete.ts:13-17`) | **`agy conversations clean <id>… --yes`** (`--dry-run`, `--older-than`, `--keep-recent`) | unlink the file (pi's own selector does exactly that, `session-selector.js:571-590`); `--session-dir <dir>` makes the dir obor's |
| **Leaves behind** | `history.jsonl` lines, `~/.claude.json` entry (per git root, not per session), tmp-probe entries (263 of 304) | `history.jsonl` lines (prompt history); sqlite files do not shrink | file does not shrink (`auto_vacuum=0`), snapshot dirs, `log/` | not verified (`brain/`, `last_conversations.json`, `history.jsonl`, summaries db rows) | nothing |
| **Frees disk?** | yes | rollout yes; db pages are reused, file stays 745M until `VACUUM` | no until offline `VACUUM`; snapshots 234M separate | yes (the dry run counts the `.db` + brain bytes) | yes |

**Obor-started, non-lead sessions on disk now (cwd under `<project>-wt/…`, the lanes.dir layout, `.obor/config.json` `lanes.dir`): claude 621 (661 MB),
codex 915 threads (453 MB history + 110 MB rollouts), opencode 1312 (698 MB of message payload), agy 33 (141 MB), pi 3.** On top, obor's own tests/probes left in tmp dirs:
claude 169 (60 MB), opencode 104, agy **313 (174 MB)**, codex 57, and 263 `~/.claude.json` entries. Per kind and project below.

**Lifecycle (my recommendation, one reaper, same rule for every kind):** delete a lane worker's sessions when its task ends (`merged` or `dropped` fact), a role agent's
when its stop is confirmed (and no fresh start replaces it first), a reviewer's after `review.closed` + its stop. Never while a resume is possible: a worker's
open task (`state-model.md:380`: its recorded session is resumed), a reviewer before `review.closed` (verify, same session), an advisor/deep dive before the lead stops it.
No grace period needed: obor's own state (git, `obor.db` events, prompts, specs) is what a next attempt uses. After a delete, record it, or the non-Claude kinds resume a
deleted id blindly (`launch.go:1054-1059`).

## 1. Where a session is stored, and how obor tells its own

**How obor records a session** (`internal/store/sessions.go:13-26`): serve writes fact `session{agent, kind, id, transcript, pane, lane, task, started, source}`
(task key `session`, step `session`) per (agent, id) into the project's `obor.db` (`.obor/state/obor.db`, table `events`). `Task` is the task the session started on
(`launch/session.go:50-60`, `withTask`). Sources seen: `launch` (obor chose the id: Claude), `SessionStart hook` (Claude's hook, opencode's plugin, agy's, pi's),
`codex transcript` (launch finds the new rollout, Codex has no hooks), `sid file` (older). The kind's `Caps().NamedSession` (Claude only) means obor names the id
(`launch.go:1054-1059`). Facts in the three registered projects (distinct (kind,id), copies of the dbs):

| project | claude | codex | opencode | agy | pi |
|---|---|---|---|---|---|
| obor-kit | 1755 (lead 25, advisor 46) | 234 | 552 | 21 | 2 |
| axis-alies | 228 (lead 10, advisor 3) | 16 | 53 | 0 | 0 |
| city-defender | 269 (lead 5, advisor 3) | 31 | 0 | 0 | 0 |

obor-kit by agent (claude): integrator `ob-int` **1172**, lanes `ob-l-01..04` 231/104/53/27, researcher 48, advisor 44, deep-dive 26, lead 25, designer 12. Codex: reviewer `ob-rev` 212.
The integrator starts a fresh session for each job (`state-model.md:183`, `rolestop.go:11-14`), which is why it has the most.

**Telling obor-started from the owner's, per kind.**

- *By obor's own facts* (authoritative, per (agent, id)): a session is obor's iff a `session` fact names it; the agent name gives the role (the lead is `<prefix>-lead`; the
  advisor `*-advisor`/`fable`/`buddy`). Roles that run at the **project root** (lead, advisor, researcher, designer: this session's cwd is the main checkout) share a cwd with the
  owner's own sessions, so the cwd cannot separate them: only the fact can (Claude's 70 root sessions, 155 MB, are lead + advisor + researcher + owner mixed).
- *By cwd* (for sessions with no fact, e.g. before obor or in unregistered projects): `<project>-wt/<lane|reviewer|integrator|deep_dive|merge…>` (lanes.dir `../obor-kit-wt`) is obor's;
  `/private/var/folders/…/obc-*|obd-*|obt-*`, `/private/tmp/obc-*`, `/Users/Shared/obor-agy-probe-*`, `/private/tmp/claude-501/…/scratchpad/…` are obor's tests and probes.
- *By kind-specific marks*: opencode title `Obor job…` (989 by `LIKE`, case-insensitive) and `directory`; agy title `Obor Job …` (22) and `workspace_uris`; Codex `cwd` and `source`
  (`cli` = a TUI; `{"subagent":{"other":"guardian"}}` = Codex's own auto-review helper, 285 threads, **not obor's**; `vscode`/`exec` = the owner's);
  Claude: the transcript's dir encodes the cwd; the env marks (`OBOR_*`) live in the process, not in the session file.

**Claude.** `~/.claude/projects/<cwd with / → ->/<id>.jsonl` and `<id>/tool-results/`; `file-history/<id>/` (23 MB, per session: `claude purge --dry-run` lists
"file edit history for session <id>"); `~/.claude/history.jsonl` (21452 prompt lines `{display, project, sessionId, timestamp}`, 6.6 MB; the integrator alone 2954);
`~/.claude.json` `projects` (304 entries, **263 are tmp/probe paths**, keyed by git root, so worktrees fold into the main project; per entry `lastSessionId`, `lastCost`…);
`~/.claude/sessions/<pid>.json` is a live-process registry. `session-env`, `tasks`, `debug`, `plans`, `telemetry` are empty here. Per project dir: integrator 226 MB (398 jsonl),
L-01 211 MB (93), L-02 92 MB, the root 141 MB (62), 40 `-private-tmp-obc-claude-*` dirs of ~2 MB.
Claude already prunes: the generated per-start settings copy the user's `cleanupPeriodDays: 5` (`.obor/state/settings/ob-*.json`), and the oldest file in any obor worktree dir is 5.0 days
old. So 1684 recorded obor-kit claude sessions have only 624 files left; **Claude disk cost is the last 5 days, not history**. The min is 1 day (binary: "cleanupPeriodDays must be at least 1"; 0
is rejected), the cleanup runs at the start of any Claude process and is global.

**Codex.** `state_5.sqlite` `threads` (1351 rows; `cwd`, `source`, `rollout_path`, `archived`, `title`, `tokens_used`); history in `thread_history_1.sqlite` (`thread_items` 130043 rows,
745 MB: **`history_mode` is `paginated` for all 1351**, so the rollout jsonl is no longer the store: only 123 rollout files exist, from 12-03 on); `session_index.jsonl` (938 thread
names); `history.jsonl` (2070 prompt lines `{session_id, ts, text}`); `logs_2.sqlite` 78 MB; `archived_sessions/` is empty although 199 threads are `archived`.
Footprint is ~0.95 GB, not the 145 MB of `sessions/`. By class: worktree 915 threads (452.7 MB in the history db + 110.3 MB rollouts), project root 89 (159 MB; the owner's), test/probe 57.

**opencode.** One db `opencode.db` 940 MB (`session_message` 844 MB, `part` 20 MB), `snapshot/<project.id>/<hash(worktree)>` 234 MB (46 dirs, one per worktree path: `core/src/snapshot.ts:96`;
nothing in 2.2.0 prunes them: no prune/cleanup in `snapshot.ts`), `log/` 30 MB, `tool-output/` 0.4 MB. Claims and resume: `opencode-service-resume.md`.

**agy.** `~/.gemini/antigravity-cli/` 423 MB: `conversations/<id>.db` 298 MB (377 files), `brain/<id>/` 96 MB (363 dirs; a conversation's transcript is
`brain/<id>/.system_generated/logs/transcript.jsonl`, `kinds/agy/kind/kind.go:170`), `conversation_summaries.db` (364 rows with `title`, `workspace_uris`, `parent_conversation_id`), `cache/last_conversations.json`
(one entry per workspace path: the probe dirs are in it), `history.jsonl` 1032 lines. `~/.gemini/antigravity/` 184 MB is the older/IDE store (13 conversations). Classes (summaries db): 22 `Obor job`,
166 in other worktrees, **162 probe/tmp (191 workspaces under `…/T/obc-*`)**, 14 other.

**pi.** `~/.pi/agent/sessions/--<cwd with / → ->--/<ISO-ts>_<id>.jsonl` (`session-manager.js:293-304`); 7 files, 228 KB total. `~/.pi` is 164 MB but 161 MB is the install.

## 2. A supported way to delete one, and what it leaves

**Claude: no per-session verb.** `claude --help` subcommands: `purge [path]`, `rm <id>` (background sessions only), no `delete`/`clean`. `claude purge --help`: "Delete a project's Claude Code data (transcripts, tasks, file
history, and its entry in ~/.claude.json)", flags `--all`, `--dry-run`, `-i`, `-y`. Dry run on `obor-kit-wt/L-03` (read-only, deleted nothing) lists: every `file-history/<id>` of that project,
`projects/-…-L-03` (transcripts, memory), the config entry **`projects["/Users/djordjeradakovic/Work/obor-kit"]`** (the **main checkout's** entry: worktrees fold into the git root), and a filter
of `history.jsonl` (152 prompts of that project). **Danger:** purging a worktree drops the lead's project entry (trust dialog, MCP approvals, `allowedTools`), so do not use `purge` for lanes/roles
of a registered project; it is fit for the tmp probe dirs (one `claude purge <tmp path> -y` per path). Per session, obor must delete itself, by id (the same set purge deletes):
`<transcript dir>/<id>.jsonl`, `<transcript dir>/<id>/`, `~/.claude/file-history/<id>/`, optionally the `history.jsonl` lines with that `sessionId` (a rewrite while other Claudes append: purge does it; leave
it if too risky). It **leaves** `~/.claude.json` (entry per git root, `lastSessionId` goes stale: harmless) and the lines if not filtered. `cleanupPeriodDays` is the only built-in age-based prune.
Closed source, so no file:line: evidence is `claude purge --help`/`--dry-run` output and strings in `~/.local/share/claude/versions/2.1.340`.

**Codex: `codex delete <uuid> --force`** (`Subcommand::Delete`, `cli/src/main.rs:219-220`, `DeleteCommand` `:417-424`; "Permanently delete a saved session by id or session name"; `--force` needs a UUID, no prompt;
the TUI's shared implementation is `tui/src/session_archive_commands.rs:1-6`: an app-server client calling `thread/delete`, `app-server-protocol/src/protocol/common.rs:619`). The server removes (`thread-store/src/local/delete_thread.rs:118-168,258-330`):
the rollout file(s) incl. archived, the thread's rows in `thread_history_1.sqlite` (`thread_history::delete_thread`), its `session_index.jsonl` entries (`remove_thread_name_entries`), its `threads` row (`delete_state_rows`),
and children (spawned subtree). It refuses a thread that a fork still references (`ensure_no_external_references`) and takes the writer locks (a live thread is discarded first). It **leaves**
`history.jsonl` (the `message-history` crate is separate; no cleanup of it in the delete path) and does not VACUUM. `codex archive`/`unarchive` (`main.rs:217,229`) only flag/move: no disk freed. Avoid the prompt-history
fill at the source: `-c history.persistence="none"` (`config/src/types.rs:243-258`; "The entry is silently skipped", `message-history/src/lib.rs:96-109`; the TUI reads it at `tui/src/chatwidget/constructor.rs:336`)
on obor's Codex starts: obor already passes `-c` options (`kinds/codex/kind/kind.go:2`). `exec --ephemeral` (`exec/src/cli.rs:66`) exists only for the non-interactive runs.

**opencode: `opencode --standalone session delete <id>`** (the `session` command takes `--standalone`: `commands.ts:441-443`, delete `:460`; handler calls `client.session.remove`, `delete.ts:13-17`; projection
deletes the session row and `SessionBlob.releaseSession`, `core/src/session/projector.ts:584-588`; `session_message` rows go with it, `ON DELETE CASCADE` in the db schema). It also removes the resume claim
(first doc). It **leaves**: the db file size (`pragma auto_vacuum` = 0, freelist 2868 of 240326 pages: freed pages are reused, the 940 MB stays until an offline `VACUUM` with no opencode process running), `snapshot/<project>/<hash(worktree)>`
(per worktree, not per session: remove a dir once no session of that worktree is left; deriving the hash needs `Hash.fast(worktree)`, `snapshot.ts:96`), `log/`. There is no archive-and-forget: archive keeps the data.
Each `--standalone` call spawns a private `serve --stdio` (no resume sweep) and runs on the session's project, so it is slow per call: batch with one invocation per id, or delete in the db by SQL
(`DELETE FROM session_v2 WHERE id=?` cascades) with no opencode running; the SQL is schema-coupled, the CLI is the supported one.

**agy: `agy conversations clean [id…] --yes`** (`--dry-run`, `--keep-recent N`, `--min-size`, `--older-than`); `list` and `compact` exist. Verified only with `--dry-run <id>`: "Matched 1 conversation(s) to delete (2.3 MB on disk): ID SIZE MODIFIED ROLE TITLE",
and the files are `conversations/<id>.db` and `brain/<id>/` (2.3 MB = both). Closed source: whether it also clears `conversation_summaries.db`, the FTS index, `last_conversations.json` and `history.jsonl` is **not verified**. It was not run.

**pi: unlink the file.** The TUI's session selector deletes with `trash` then `unlink` (`pi-coding-agent/dist/modes/interactive/components/session-selector.js:571-590`); there is no CLI verb. The session is the file, no index.
`--session-dir <dir>` (or `PI_CODING_AGENT_SESSION_DIR`) moves storage: obor could give each obor-started pi its own dir and remove the dir. `--no-session` (ephemeral) exists: not tested with obor's SessionStart extension.

## 3. What obor reads from a session after it ends, and when a delete is safe

| Reader | What | Needs the session/file when | Source |
|---|---|---|---|
| Worker restart/next job (rule `worker.start`, `obor restart`) | resumes the **recorded session** of the lane's worker (`--session`/`resume`/`--conversation`); else fresh | the task is open: a work/fix job outstanding, a sendback, a crash restart | `state-model.md:380`, `launch.go:794-800` (`sessionOf`) |
| Role agents (integrator, reviewer, deep dive, researcher, designer, advisor) | **nothing of a stopped one is resumed**; next use is fresh | only while running: reviewer verify = same session until `review.closed`; deep dive/advisor follow-ups until the lead stops them | `state-model.md:379`, `rolestop.go:1-40`, `skills/lead/SKILL.md:175` |
| Lead handoff / `--resume` | the lead's session (excluded) | n/a | `design.md:714` |
| Claude restart check | the recorded transcript file: gone → starts **fresh, said**, no failure | deleting a Claude file only loses context | `launch.go:1054-1078` (`checkTranscript`) |
| Other kinds' restart | **not checked** ("their sessions are not obor's to check"): the recorded id is passed to the CLI | a deleted id would be passed to `codex resume`/`--session`/`--conversation` → the CLI errors | `launch.go:1054-1059` |
| Watchdogs (`activity.Files`) | transcript mtime and last turn of a **live** pane's agent; `agents.Turn` | the agent is running | `activity/activity.go:46-110`, `project/files.go:20-50` (`TranscriptOf`) |
| Usage-limit stop (`stopped.go`) | the transcript's last turn (Codex: the last `token_count.rate_limits` window at 100%) to fill the stop's reset time | an agent stopped on a usage limit with its brief open | `internal/app/stopped.go:34-39,166-190`, `kinds/codex/kind/turn.go:63-110` |
| Context size | tail 400 lines of a live session's transcript | live agent | `project/files.go:53-70` (`ContextOf`), `kinds/claude/kind/kind.go:192-238` |
| Conformance | `CX-S3` reads the newest real rollout under `~/.codex/sessions` for the `rate_limits` shape; **SKIP** when there is none | not required | `tests/conformance/static.go:279-345` |
| UI session list | `store.Session` facts + `LastWrite` (stat of the transcript) | a missing file is shown without a time | `internal/view/detail.go` (`AgentSession`) |

Findings behind the table:

- No code path reads a session **after the agent that owned it is done and its task has ended**. All readers are of a live pane's agent, a usage-limit stop in progress, or a worker's resume while its task is open.
- "Codex quota from the newest rollout": I found no standing quota reader in obor. The Codex window is read from the stopping agent's own rollout (`turn.go`) and in the conformance test. The owner's separate
  `usage-window-starter` project is not in this repo and not read here. **Token-usage measurement from transcripts**: only the live context size (`ContextOf`); no after-end token accounting found. If one exists
  elsewhere it must run before the delete (the lead knows). Note Codex's own `threads.tokens_used` lives in `state_5.sqlite` and goes with `codex delete`.
- Codex 0.174 keeps history in sqlite, so "the newest rollout" may not exist for a thread after migration (`rollout-migrations`, `migrate_rollouts_on_startup`, `core/src/thread_store_builder.rs:60-95`);
  `turn.go`'s read of a rollout tail for a just-stopped agent works only while its rollout jsonl is there (today's 123 recent ones are). Not tested after a migration.
- Do not delete while serve still has the agent's pane (`liveSession`, `state-model.md:181`: a replay decides "started/start again" by the session id, never by the file, so a missing file does not break replay).

## 4. Lifecycle points

One function, say `reapSessions(agent|task)`: for each `session` fact of the agent (for lanes: facts with `Task == T`), run the kind's delete (table above), then record a `session.deleted` fact so `store.Current`/`sessionOf` skip
it (without it, Claude restarts fresh with a said note, the other four kinds pass the dead id to their CLI). Precondition for every call: the agent's process is gone (the stop returned) and no resume intent is open.
Failure is said and never blocks the stop (the pattern of `clearProbes`, `internal/launch/stop.go:72,79-90`).

1. **Task merged or dropped** (lane workers; the lanes' sessions for the task): at the folded `merged`/`dropped` fact: `internal/app/loop.go:663,837,860` (merged), `verdict.go:325` and `stopstep.go:179` (dropped); delete the sessions whose
   fact `Task` is that task, kinds claude/opencode/codex/agy/pi alike, after the lane's worker stop step (`stopstep.go`) has run. A worker with several attempts keeps all of them until then (a sendback resumes the same session).
2. **Role stopped**: right after `launch.Stop` succeeds (`launch/stop.go:33`, next to `clearProbes` at `:72`) for an agent with no lane row (integrator, reviewer, deep dive, researcher, designer, advisor); covers the two serve rules
   (`rolestop.go`: integrator after a verdict, reviewer after `review.closed`) and the lead's `obor restart <role> --stop`. **Not on a restart that resumes** (workers: `stopRun` is also a restart's first half; reap only
   from the Stop verb and the rules, or when the next start is `--fresh`).
3. **Replaced by a fresh start** (`--fresh`, a role's brief with `freshStop`, `deliver.go:331-335`, the integrator's per-job fresh session): the old session of that agent is dead the moment the new one is recorded: reap the previous one then,
   which is what removes the 1172-session pile (the integrator never stops between jobs of a busy batch).
4. **Never**: the lead's sessions (agent `<prefix>-lead`); a reviewer's before `review.closed`; any agent whose pane is still running; a session whose fact is the *current* one of a lane with an open task.
5. **Test/probe leftovers**: the conformance and probe harness (`tests/conformance`, `obc-*`/`obd-*` temp kits) should delete what it starts in its teardown (`claude purge <tmp>`, `agy conversations clean <id>`,
   `opencode --standalone session delete`, `codex delete`): that is 169 Claude + 263 config entries, 313 agy, 104 opencode, 57 Codex sessions today.

**Grace period:** none, matching the owner's decision. The only argument for one is post-mortem of a failed/needs-you worker (its transcript is the evidence); obor.db keeps the events, prompts and specs, so I would not keep any. If the lead wants
one, make it "until the needs-you is resolved", not a clock.

**Reclaiming bytes** (after deletes): Claude and agy free immediately; Codex frees the rollouts and leaves `thread_history_1.sqlite` at its size; opencode leaves `opencode.db` at its size. An offline `VACUUM` of both (no
opencode/codex process running, needs free space ≈ the db size) is a separate, rare step; I have not measured it.

## 5. One-time cleanup: counts only (nothing deleted)

Per kind and class (disk, 12-09 ~10:40 local; "worktree" = under `<project>-wt/`; counts are sessions/threads):

| kind | worktree (obor layout) | test/probe | project root (mixed: lead/advisor/roles/owner) | other | not obor's (leave) |
|---|---|---|---|---|---|
| claude | **621** (661 MB) | **169** (60 MB) + 263 `.claude.json` entries | 70 (155 MB) | 203 (1.4 MB) | – |
| codex | **915** (453 MB history + 110 MB rollouts) | **57** (16 MB) | 89 (159 MB, the owner's) | 5 | 285 Codex-guardian helper threads |
| opencode | **1312** (698 MB payload) | **104** | 23 (18 MB) | 4 | – |
| agy | **33** (141 MB) | **313** (174 MB) | 9 (45 MB) | 9 | – |
| pi | **3** (0.1 MB) | 0 | 4 | 0 | – |

obor-layout worktree sessions by project (counts): rows are projects with at least one.

| project | claude | codex | opencode | agy | pi |
|---|---|---|---|---|---|
| obor-kit | 586 | 276 (+5 guardian) | 814 | 20 | 2 |
| axis-alies | 5 | 480 (+15) | 333 | – | – |
| herd-kit (pre-obor) | – | 52 | 73 | – | – |
| tunnel-game | 28 | 13 (+1) | 21 | – | – |
| druckometer | – | 14 | 40 | – | – |
| axis-maps | – | 13 | 20 | – | – |
| city-defender | – | 32 | – | – | – |
| knight-tour-web | – | 20 | 7 | – | – |
| foksa-dev | – | 5 | – | 13 | – |
| codex-image-tool | – | 5 | 1 | – | – |
| usage-window-starter / multiply-game / build-profiles / codex-img-viewer / hc-trial / piacc | 2 (multiply) | 5 | 3 | – | 1 (piacc) |

By obor's own facts (exact, registered projects only), sessions recorded vs transcript file still present, non-lead: obor-kit claude 1684 (+46 advisor) recorded / 624 (+16) present; codex 234 / 72 present; opencode 552 (all in the shared db);
agy 20 (+1 advisor) / 21; pi 2. axis-alies claude 215 (+3) / 5 present; codex 16 / 1; opencode 53. city-defender claude 261 (+3) / 0 present; codex 31 / 0. The gap between recorded and present is Claude's 5-day prune and Codex's migration:
those ids still sit in `obor.db` as dangling facts (a few MB of events; `docs/research/event-log-pruning.md` is about that log, not this).

Order I would clear them in, cheapest and most certain first: (1) test/probe leftovers (not any project's work, 0 resume risk); (2) worktree sessions of **ended** tasks and of stopped roles by fact; (3) leave root-class sessions to per-id deletion by
the facts' agent (lead excluded): do not purge roots.

## Not verified / open

- agy: what `clean` removes beyond `conversations/<id>.db` + `brain/<id>/`, and whether it fixes `conversation_summaries.db`/`last_conversations.json`; its source is closed. Needs a throwaway conversation to test, which starts a session (not run).
- Claude: that deleting `file-history/<id>`, `<id>/` and the transcript by hand is safe while no process runs (it is what `purge` lists, `claude purge --dry-run` output), and what a Claude does with a stale `history.jsonl` line: not tested.
- `claude purge` removing the main checkout's `~/.claude.json` entry when run on a worktree is from the dry-run text for L-03; the real effect (trust re-prompt) is not run.
- Codex: `codex delete` while the owner has other Codex processes open (locks are taken, `delete_thread.rs:118-135`); that `logs_2.sqlite` rows are cleaned (`thread_data_cleanup`'s extra callback was not traced); the TUI honours `history.persistence = "none"` for the up-arrow list (the `HistoryPersistence::None` branch at `tui/src/bottom_pane/picker_usage.rs:82` suggests it).
- opencode: `session delete` over `--standalone` runs a private server per call (cost per id not measured); snapshot dir hash; `VACUUM` size/time.
- Which obor process, if any, reads Codex quota or token totals outside this repo (the owner mentioned them): none found in `internal/`, `kinds/`, `cmd/`.
- Whether `agents.Caps.Resume` is false for some kind today (then its session is never resumed and could be deleted at any stop): not checked per kind in `kinds/*/kind`.
- Unregistered projects with their own `.obor/` (e.g. `codex-image-tool`, `foksa-dev`, `hc-trial`, `usage-window-starter`) were counted by cwd only, not by their `obor.db` facts.

## 6. "Done with it", per role (owner answer 12-09: no grace, advisor included, only the lead's stay)

Rule: obor reaps a session at the first moment **nothing of obor can resume it**. Sources are the rows named; the lead's own session is the only exclusion.

| Agent | Session is live until | Reap at | Why / source |
|---|---|---|---|
| Lane worker | its task ends: fact `merged` or `dropped` | right after the lane's stop step for that task | **A sendback does resume it**: row 21 (red → sendback, attempt+1) and 24a ("the next attempt on the same lane and worker"); a stopped/crashed worker comes back by row 54 resuming the recorded session. K = 2 sendbacks (`state-model.md:312`), so all attempts of a task share one live window. A `--fresh`/move redo replaces it: reap the replaced one then. |
| Integrator | its stop (serve rule after a verdict with no job open/queued, row 53) | after `launch.Stop` confirms | nothing of a stopped role is resumed; each job starts fresh anyway (`state-model.md:183`), so also reap the previous session when a job's fresh start is recorded |
| Reviewer | `review.closed` + its stop (row 53) | after that stop | verify runs in the same session until the review closes; a reopened review starts fresh |
| Deep dive, researcher, designer, advisor | the lead's `obor restart <role> --stop`, or a fresh brief that stops it first (`freshStop`, `deliver.go:331`) | after the stop (or when the fresh start is recorded) | follow-ups go to the same session until stopped (`skills/lead/SKILL.md:175`); the next brief starts fresh |
| Lead | never | – | handoff and `--resume` read it |

Edge cases, each from code, none run:

- **Crash or pane lost mid-task** (worker): not done; row 54 restarts it with the recorded session, so keep it. Reap only on the task's end.
- **needs-you / held task**: the task is open, so the worker's session stays; it ends with the task's `dropped`/`merged`.
- **Role agent crashed or never stopped by obor** (the owner closes the pane): no stop event, so nothing reaps it; the backstop is the one-time sweep plus the next start of that role (a fresh start reaps the previous session).
- **A role stopped with a brief open** (usage-limit stop keeps the brief, `stopped.go:34-39`): the stop is not "done"; reap only when the brief closes, since the retry resumes it.
- **Order at task end**: stop the worker's pane first (the process must be gone), then delete, then record `session.deleted`; for opencode this also removes any resume claim (see `opencode-service-resume.md`).
