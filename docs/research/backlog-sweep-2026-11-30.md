# Backlog sweep 2026-11-30

Every item in BACKLOG.md's Later candidates (11), Open (28), Concerns (20) and Ideas (6) sections, checked at HEAD
42bc5e5d (staging, v0.48.1). The rows are grouped by recommended action. RV-145 is split into two rows (ScratchFF and the contract table); the auto-mode-spikes and hotfixes Concerns share one row.

## Answer first

- **Delete: 8.** 6 are done and 2 are obsolete (one of those only in its wording). There is also 1 duplicate.
- **Task now: 9 rows, which make 7 tasks** (all S, one S-M). See "Tasks" at the end.
- **Accept: 6.** Each would be a `docs/accepted.md` line.
- **Keep parked: 32.** One revive trigger has fired: a second adopter (four other projects have `.obor` configs).
  That moves DD-v0.14 to an owner question.
- **Owner decision: 9 rows (10 items).**
- **Unparsed shell commands:** 6 parser rejects in the week since T-1541. That is near zero, so per the item's own rule:
  **deny for the roles with git denies**, which means every role except the lead. Details below.
- **herdr server CPU:** pid 57208, up 11d22h, 5928 CPU-min (≈35% average). It reads 21–23% now (`top -l 3`, 11-30).
  That is the same average as at 11-11, so it is still real.

## Data item 1: unparsed shell commands (Open, count due ~11-30)

**Where they are logged.** The guard records each Bash call whose parse stops at a syntax error, via
`recordUnparsed` (`internal/guard/guard.go:667-680`). The records go to `<root>/.obor/state/unparsed.jsonl` (`internal/project/unparsed.go:8`)
and keep the role, the agent, the error and the first 200 characters of the command. T-1541 (bef58b9f) added this; it
was merged as dbd35a61 on 2026-11-23 11:06Z.

**Count, 11-23 11:06Z → 11-30:**

| project | rejects | by role | merged tasks in the window |
|---|---|---|---|
| obor-kit | 5 | worker 4, researcher 1 | 133 |
| codex-image-tool | 1 | worker 1 | 25 |
| foksa-dev, codex-img-viewer, usage-window-starter | 0 (no `unparsed.jsonl`) | — | 21, 6, 4 |

I did not check whether those three projects' guards run a kit that already has T-1541. Their zero may mean "not
logging" rather than "no rejects".

**Examples:**
1. A worker on L-02, 11-23: `grep -rn "\`obor itself\|\`obor "[a-z]*\`" …`. The parser says "reached EOF without closing quote". bash -n and zsh -n reject it too.
2. A worker on L-03, 11-27: `rg -o "DISPATCHED [^\"`\n]*\(queued\)" …`. The backtick inside double quotes is never closed. bash and zsh reject it too.
3. A worker on L-01, 11-28: `grep -rn 'kind": *"pi"\|…'\"'\"'kind'\"'\"': *'\"'\"'pi' …`. The parser reports an unclosed `'`. bash and zsh reject it too.
4. A worker on L-01, 11-25: `perl -0pi -e 's/…(the app's own type…`. The `'` in "app's" ends the quote early. The record is cut at 200 characters
   and the error is at column 366, so I could not re-check it.
5. A researcher, 11-23: a `python3 - <<'EOF' …` heredoc, error at 18:29 ("a command can only contain words and redirects; encountered `(`").
   The record is cut, so I can't tell whether this was a parser-only reject (mvdan/sh v3.14.1, `go.mod:12`) or a real error.
6. A worker in codex-image-tool, 11-25: a multi-line `cargo build …; B=$PWD/…` command, "invalid parameter name" at 9:105. The record is cut.

**Which roles have git denies.** Every role except the lead:
- The guard's `restricted` is `role != "lead"` (`internal/guard/guard.go:263`).
- Workers are denied the `gitWrites` verbs (`internal/guard/shell.go:1322`).
- The git-read-only roles (researcher, advisor, reviewer, deep dive) are denied every non-read verb (`shell.go:1295-1306`).

**Recommendation: deny for every non-lead role.** The rate is near zero: 6 in a week across ~190 merged tasks, and only 1 from
a read-only role. Every reject I could re-check in full is also a syntax error in bash and zsh, so the command would
have failed anyway. A deny that names the parser's error costs the agent one rewrite. The open risk is a command that is
valid in zsh but that mvdan/sh rejects, such as the item's own `${(U)foo}`. None of the verifiable records was one.
Keep the record after the deny, so the next count shows whether such commands appear.

## Data item 2: herdr server CPU (Open herdr asks / Concerns "herdr server CPU bursts")

`ps`: herdr server pid 57208, etime 11-22:06:03, CPU time 5927:51 → ≈34.5% average; `top` samples 23.0% and 21.7%.

On the item's question, obor does not appear to feed herdr's resume list. obor only *reads* `launch_pending` from
`agent.get` (`internal/herdr/socket.go:1243,1286`), and nothing in obor asks herdr for a pending resume.

## Rows

Status key: **done** / **obsolete** carry a sha or file:line; **real** = still real (file:line where there is code). Sections:
L = Later candidates, O = Open, C = Concerns, I = Ideas.

### Delete (done, obsolete, duplicate) — 9

| # | item | status | evidence |
|---|---|---|---|
| O | ContextOf asks every transcript kind; route by recorded kind before kind-agy | done | T-1460 83643ec2; `internal/project/files.go:57-59` looks up the session's kind, bounded by the plugin's context timeout |
| O | A step failing at once is retried with no timer (T-1221) | done | T-1234, merge 6d906059 (11-10): "retried after a delay, never in a tight loop" |
| O | `TestScratchCutTable` costs 31 s | done | It runs over an in-memory fake (`internal/checks/decide_test.go:228-230`: "a shim over real git took 47 s"). `go test -run 'TestScratchCutTable$'` takes 0.61 s today |
| O | After a project rename: labels and env stale; `setup rename` should relabel | done | T-595 9ea17020 (10-31, after the item's 10-30); `internal/setup/rename.go:3-14` stops serve and agents and relabels the workspace and panes |
| O | Nightly 11-23 agy AG-L1 "model … not in agy models" | done | T-1537, merge 1c8db649 (only slug lines count; the refusal names the list's source). No recurrence found |
| O | Typed wake/brief lands in a Codex/opencode dialog | obsolete for OpenCode, mitigated for Codex | OpenCode lines go to its inbox (`kinds/opencode/kind/kind.go:172,197`). herdr's `agent_blocked` refusal is honoured and retried (`internal/herdr/socket.go:86-88`, `internal/app/messages.go:54`), and the stop wake skips a blocked pane (`internal/app/stopwake.go:125`). Delete; re-file only if a Codex wake picks a dialog option again |
| C | Release changes to hooks need every Claude pane restarted | obsolete | `hooks/hooks.json` is unchanged since 3dcc38a7 (v0.16.0), and every hook runs `bin/obor hook …`, so hook behaviour ships in the binary. Only a hooks.json edit needs restarts; if anything, that one line belongs in RELEASING.md |
| C | agy lanes: always-proceed override; extraction waits for clean agy lanes | done (the override) | T-1558 fee1dd57 puts `toolPermission "always-proceed"` on every agy lane (`kinds/agy/kind/settings.go:51,80`). The D5 wait is recorded in `docs/decisions.md:18` |
| L | herdr `pane list` has no workspace/cwd filter (druckometer #7) | duplicate | It is the same ask as the Open herdr-asks row. Merge it into the owner question below |

### Task now — 9 rows (tasks at the end)

| # | item | status | evidence | task |
|---|---|---|---|---|
| O | `obor init` with a `serve.sock` path over 103 bytes installs a serve that dies | real | init never calls `project.CheckSocketPath`; only serve does (`cmd/obor/serve.go:73`). Also an off-by-one: `MaxSocketPath = 104` (`internal/project/socket.go:6,10`) lets a 104-byte path through, but macOS sun_path holds 103 plus the NUL | A |
| O | `obor init` detects pi but writes no pi model: say so with the `agents.models` line | real | `internal/setup/oborinit.go:648-660` (`detectedLine`) only lists the CLIs | A |
| O | pi fresh start passes no `--session-id` | real | `kinds/pi/kind/kind.go:276-278` adds it only when `in.Resume != ""` | B |
| O | Unparsed shell commands | real; count above | `internal/guard/guard.go:667-680`, `shell.go:47` | C |
| O | OC-L7 probe treats every namespace as a connected MCP server | real | `tests/conformance/live_opencode.go:518-519` (`FormatBool(t.Namespace != "")`), `tests/conformance/opencode_events.mjs:17` | D |
| C | Only gate/test/publish/sync make a task busy for replay; submit, lane.prepare, lane.free don't | real | The step table `internal/app/states.go:191-205`: `StepPrepare`, `StepFree` and `StepSubmit` have no `busy` (T-1609 72ab79b3 added sync's) | E (S; first say why each of the three is or isn't replayed) |
| C | Test fakes left after one-fake-per-port (RV-273) | real | `lastClose` `internal/app/rig_dispatch_ext_test.go:391-402`; `concFakes` overrides `rig_conc_test.go:256-297`; FakeWorkflow `target` `rig_workflow_test.go:77` and `head` :114 | F (simplifies) |
| O | `checks.ScratchFF` holds the config twice | real | `internal/checks/workflow.go:18-29` builds `Lane{Cfg: s.Cfg}` beside `Scratch`'s own | G (simplifies) |
| O | Two temp-index builders (`merge_preview` vs `obor run`); keep the differences named in both | real | `internal/checks/preview.go:94-103`, `internal/run/run.go:195-206` (`GIT_INDEX_FILE`); neither names the other | G (comments only) |

### Accept — 6 (proposed `docs/accepted.md` lines)

| # | item | status | proposed line |
|---|---|---|---|
| L | `obor uninstall` on hc leaves kept terminals | real: `internal/hc/place.go:152,325` send `keep:true` and nothing sends `keep:false`; the owner said not worth it (11-20) | "hc uninstall leaves the project's kept terminals as idle shells (~1 MB each). Fix S: `terminal.keep {keep:false}` before the kill, plus hctest keep. Revisit if a re-init trips over them." |
| C | A cleared wake sends `ctrl+u` as a separate key (RV-263) | real: `internal/hc/control.go:28-35`, `internal/herdr/socket.go:487-497` | "A dialog that opens between the guard read and the send can get ctrl+u. Fix: an upstream guarded clear-and-send (out of our hands), or drop the clear (S, but a wake then lands after stale input)." |
| C | Step-table exhaustiveness test parses Go source (RV-271) | real: `internal/app/states_test.go:447` `parser.ParseFile` | "The step-table test keeps its own step classification and parses source. Fix M: a shared step classification. Do it when it costs an edit on an unrelated step." |
| O | specSetRev parses the rev from reply text (RV-143) | real: `internal/app/event/data.go:140-151`, used at `internal/app/specs.go:135` | "Replay couples to the spec-set reply's wording. Fix S: a structured rev at the next record revision. Keep the format until then." |
| O | codex-image-tool branch route; what breaks with ignored obor files | real (owner chose the branch route 11-24; no private-files mode) | "Ignored obor files break config_set's commit, review close --accept, the role-doc pointer and web Docs. Review start fails after a history rewrite. Fix: a private-files mode (M+). Owner: branch route." |
| C | Tests that inject results through `record` can miss `App.do` differences (SM-03) | real (standing rule) | Move the rule out of Concerns. `docs/state-model.md:26,132` already carries the fold and failure rules, so the accepted line is only "production-boundary regressions for durable metadata and retry receipts". |

### Keep parked — 32 (trigger; has it fired?)

| # | item | status / evidence | revive trigger | fired? |
|---|---|---|---|---|
| L | `Pane.Agent` → `Pane.Kind`, `agents.Start`/`port.AgentStart`/`port.Started` renames | real: `internal/app/port/port.go:25`, `port/terminal.go:120,129`, `port/launch.go:29`, `internal/agents/agents.go:83` | The next task that rewrites those types | no |
| L | Live herdr restore probe, several staggered panes (RV-225) | real: none since 3043a246 | A herdr upgrade that touches resume, or a restore bug | no evidence |
| L | `obor run <name> [--after] -- <cmd>` run pane | real, with a name clash: `obor run <name>` already runs `commands.<name>` (`cmd/obor/run.go:15`, `internal/run/run.go:1-4`) | A long run's result lost to a handoff, or a non-Claude lead needs one | Half: pi is now a lead (T-1657). No lost run recorded. It needs a new verb if built |
| L | Per-role skills (`agents.roles.<role>.skills`) | real: no `skills` key in `internal/config` | A project with role-specific skills | no (no adopter config has one) |
| L | Un-defer `job_next` (`alwaysLoad`) | real: no `alwaysLoad` anywhere; `docs/decisions.md:83` | Another kind gets the same deferral | no evidence |
| L | Log snapshot at upgrade | real: only `docs/research/log-snapshot.md` | Compat branches past ~300 lines | **unknown**: no code is marked compat, so it can't be counted by grep |
| L | `obor doctor` (hooks loaded + kit version per pane) | real: no `doctor` in `cmd/obor/main.go:77-152`. Partial neighbours: `obor mcp --check` (`cmd/obor/mcp.go:15`), T-1479 b33b743d | The next stale-pane bug | no evidence |
| L | Per-project kit pin | real: `install.sh:31` takes the newest tag | A breaking release | not checked |
| O | Rex trial (experimental, watch each update) | real: the contract pins API revision 19 (`internal/rex/contract.go:5`); no Rex fix since 11-25 | A Rex update or a field issue | no |
| O | agy `cli.log` shared by every session | real: obor reads no `cli.log` (only `docs/research/agy-probes.md`) | The next agy debugging that needs one session's log | no |
| O | herdr restart told by the socket mtime (T-1135) | real, renamed: state file `terminal-instance` (T-1248 3459e83b, `internal/app/restore.go:93`); mtime check at `internal/herdr/panes.go:84-93` | herdr ships an instance id (owner ask, below) | no. Reword the row to `terminal-instance` |
| O | `obor restart` "no claude agent came up within 30s" after a Claude update (11-13) | real: message at `internal/herdr/start.go:148` | The next restart start fails the same way | no evidence in 17 days. Could retire it |
| O | Git-hook watchdog test 30 s vs shipped 2 s | real: `githooks/_hook:60`, `cmd/obor/githooks_integration_test.go:72-76` | A hook times out live | no |
| O | `lanes.setup` on the loop, 30 s bound on the verify path (T-1225) | real: `internal/app/reviewverify.go:43,223-227` | A setup over 30 s fails a verify | no |
| O | Workflow contract table lacks the review methods (RV-145) | real | A second workflow implementation | no |
| O | OpenCode usage limits not read (T-563); reword to "usage % not read" | partly done: the done reminder works via the token mtime (T-1499 61b046df) and resets come from the plugin's `rate_limit` error (`kinds/opencode/kind/kind.go:315-329`); the session store is not parsed for usage % | An OpenCode lane hits a limit obor didn't see coming | no |
| O | opencode (deepseek) workers ignored Escape (11-07) | real: no fix since | It recurs (`obor drop --force` needed) | no evidence. Could retire it |
| O | Lead handoff reminder rides only on prompts | real: `internal/guard/prompt.go:19,53`, `internal/guard/stop.go:107` | Phase 6's status-line context % | not checked |
| C | Rex `events` drops `seq` (RV-264) | real: `internal/rex/contract.go:71-79`; REX-R4 `tests/conformance/live_rex.go:399` | Each Rex upgrade (re-run the burst probe), or a gap seen | no |
| C | Hook time budgets drift (RV-248) | real: deadline at `internal/app/wire/client.go:64`; OpenCode's own `HOOK_TIMEOUT_MS = 15000` (`opencode/obor.js:115`, not the 5 s the item says) | The lead-lines path grows | no |
| C | Resumed idle OpenCode lead woken by a posted line, not seen live (RV-246) | real: `kinds/opencode/kind/kind.go:45` (T-1487 6284136a); no live check recorded | The next OpenCode lead restart | not recorded |
| C | agy quota patterns unobserved; `ResetIn` can't parse "until 18:00" (RV-245) | real: `kinds/agy/kind/kind.go:681-710`, `internal/agents/agents.go:1008` | A real agy quota stop is captured | no |
| C | OpenCode inbox has no ack | real: `opencode/obor.js:32-39`; no ack | A deepseek lane never picks up its job after a wake | no evidence |
| C | herdr server CPU bursts | real: ≈35% average, 22% now (data item 2) | An upstream report: obor doesn't feed resumes, so it's herdr's | see owner question 2 |
| C | Serve fires waiting work on the old binary before its self-restart | real, partly mitigated: `p.restarting` blocks only the role-worktree request (`internal/app/roleworktree.go:109`); `--after` and dispatch don't check it (`internal/app/follow.go:41-126`) | "Decide when it bites again" (fix S: hold firing while restarting) | no evidence |
| C | A task parked on a needs-you keeps its lane | real: `internal/app/keeplane.go:276-279` | The next merge-flow change | no |
| I | cmux as a terminal | real: no cmux code | cmux adds a per-surface status query with app/msg | not checked (upstream) |
| I | `obor interrupt <agent\|T-xx>` | real: no subcommand; `port.Terminal.SendKeys` exists (`internal/app/port/terminal.go:43-44`) | Owner "maybe later" | — |
| I | More machines (Steam Deck, 2019 MBP) | real: no remote code | Owner | — |
| I | Phone push via Telegram | real | Owner | — |
| I | Jev e2e spec picker | real | Owner | — |
| I | Keep the lead's hold decision across attempts in serve (DD-routing #1(b)) | real: T-655 b4d646de was templates only | Workers still re-ask after T-655 | can't tell from the repo |

### Owner decision — 9

| # | item | status / evidence | question |
|---|---|---|---|
| L | Difficulty-map type names and Go-only load-run rules built into the kit (DD-v0.14) | real, and **the trigger has fired**: 4 other projects have `.obor/config.json` with `difficulty`. Level names are hard-coded at `internal/spec/spec.go:237`; I did not find the load-run rules | Now that there are four adopters: should `obor init` write the difficulty names and load-run rules into the project config? |
| O | herdr upstream asks: env on `agent.start`, a workspace filter for `pane list`, an instance id in pong/snapshot | real: `internal/herdr/socket.go:671-677`, `internal/herdr/panes.go:84-93` | Send herdr the three asks, plus the `start_pending_agent_resumes` CPU loop (≈35% average)? |
| O | `obor idle --owner "<why>"` (city-defender feedback) | real: `cmd/obor/idle.go:14`, no owner-wait | Build it now (M, ~200-300 lines, probes first), and which time bound? |
| O | Every read-only role may use subagents, on every kind | real: agy denies `invoke_subagent` (`kinds/agy/kind/hook.go:97,101`); no `subagents` key; `docs/accepted.md:71`, `docs/decisions.md:14` | Schedule the per-kind probe (agy child sessions, Codex) as the first step? |
| O | pi override, only if wanted | real: `docs/decisions.md:7` keeps the user's extensions | Do you want a lane-scoped pi override at all? If no, delete the row |
| C | `internal/app` is where all growth lands | real: 24,398 non-test lines in 99 files (the item says 7.4k) | Plan a package split (for example the merge loop out of `internal/app`), or accept the size and refresh the number? |
| C | Surface growth: each feature brings 2–4 review findings | real (process, no code) | Keep as a Concern, or move it into AGENTS.md and delete it here? |
| C | Accident guard long tail: stopping rule (T-486) | real (process) | Same question: into AGENTS.md (or the guard's doc comment, `internal/guard/shell.go:44-50`), and delete it here? |
| C | Live Claude-pane spikes stall under auto mode (R-15); hotfixes without review | real (process / watch). I found no recent unreviewed hotfix (v0.48.1 shipped after the advisor's verdicts, 9daaef06), but I could not list tags (`git tag` is denied for a researcher) | Same question for both: into the spec template / RELEASING.md, or keep them as Concerns? |

## Tasks (the task-now rows, grouped by disjoint files)

| task | rows | files | size |
|---|---|---|---|
| A: init refuses a too-long socket path; says how to add a pi model | init socket path, init pi model | `internal/project/socket.go` (MaxSocketPath 104 → 103: it changes serve, hc and herdr's check too), `internal/setup/oborinit.go` + tests | S |
| B: pi fresh start passes the chosen `--session-id` | pi session id | `kinds/pi/kind/kind.go`, `kinds/pi/kind/kind_test.go`; the live tier | S |
| C: the guard denies an unparsed command for non-lead roles (names the parse error; keeps the record) | unparsed shell commands | `internal/guard/guard.go`, `internal/guard/shell.go` (its "Known bypasses" doc line), `internal/guard/unparsed_test.go` | S |
| D: the OC-L7 probe gets the real connected-server names | OC-L7 | `tests/conformance/live_opencode.go`, `tests/conformance/opencode_events.mjs` | S |
| E: prepare, submit and free in the replay busy rule (or the reason they're not) | busy steps | `internal/app/states.go`, `internal/app/states_test.go` | S |
| F: one head owner in the test rigs; delete or document fake overrides | RV-273 fakes | `internal/app/rig_dispatch_ext_test.go`, `rig_conc_test.go`, `rig_workflow_test.go`, `dispatch_ext_test.go`, `reviewclose_ext_test.go` | S-M (tests only) |
| G: `ScratchFF` holds the config once; the two temp-index builders name each other | ScratchFF Cfg, temp-index builders | `internal/checks/workflow.go`, `internal/checks/lane.go`, `internal/checks/preview.go`, `internal/run/run.go` | S |

E and F are disjoint by file, but both are in `internal/app`; F's rigs may touch the step fakes that E's test uses.

## Owner questions

1. **DD-v0.14:** now that there are four adopters, should `obor init` write the difficulty level names and load-run rules into each project's config instead of the kit?
2. **herdr:** send upstream the instance id in pong/snapshot, env on `agent.start`, a workspace filter for `pane list`, and the `start_pending_agent_resumes` CPU loop (herdr server ≈35% average CPU over 11 days)?
3. **`obor idle --owner`:** build it now (M), and which time bound ends an owner-wait?
4. **Subagents for read-only roles:** schedule the per-kind probe now?
5. **pi override:** wanted at all? If no, the row goes.
6. **`internal/app` at 24.4k lines:** plan a package split, or accept the size?
7. **Process concerns** (surface growth, accident-guard stopping rule, auto-mode spikes, hotfixes without review): move them into AGENTS.md / RELEASING.md / the spec template and drop them from Concerns?
8. **Unparsed commands:** confirm the deny for every non-lead role (task C). It follows your 11-23 rule; 6 rejects in a week.

## Not verified

- Whether foksa-dev, codex-img-viewer and usage-window-starter run a kit with T-1541, so their zero unparsed count may mean "not logging".
- Rejects 4–6: the records are cut at 200 characters, so I couldn't tell whether bash would reject them too.
- Where the DD-v0.14 "Go-only load-run rules" live.
- Whether phase 6 (status-line context %), a breaking release since the kit pin item, or an OpenCode lead restart since RV-246 has happened.
- The release tag list: `git tag` is denied for a researcher.
