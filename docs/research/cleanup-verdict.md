# Cleanup verdict: two surveys judged against staging

2026-12-08, at `8763fb2aa` (staging: v0.51.0 + T-2010 + T-2011). Inputs: `docs/reviews/DD-cleanup-agy.md` (at
`7ac13dbd8`), `docs/reviews/DD-cleanup-opus.md` (at `2cca985a6`), the brief `.obor/drafts/DD-cleanup-brief.txt`.
Every item below was checked again at HEAD: grep and call graph, `deadcode@v0.52.0` run three ways (the gate's tags;
the same with `-test`; no tags), the five projects' configs and read-only copies of their stores, `obor status`, the
agents' transcripts of the last month. No code was changed.

## Recommendation

1. **Start list A now.** Wave 1 is six tasks with no shared files, all deletion, a fold or a one-branch fix:
   A1 (probes and captures), A2 (dead test helpers), A3 (config and setup migrations), A4 (installer's legacy
   branch), A5 (the pause that cannot be cleared), A7 (two small twins). The lead does the docs sweep (A6) by hand
   meanwhile. Together:
   about 2.4k Go lines of probes and dead helpers, 100 capture files, 300 lines of migration code and 61 doc files.
2. **Hold three A items until the owner answers list B**, because the answer changes their size: the effort-reader
   fold (A8), the `internal/app` test cut (A10) and History's one sent list (A11). The old key names (A9) go last,
   alone, because that text sweep touches the files of nearly every other task.
3. **List B: remove seven things, keep the rest.** Clear removals: `merge.workflow`, the `job_note` key,
   `gemini_advisor` and `hydrogen`, the pi kind, `obor answer`, the two unused v1 routes, the History tab's prompt box.
   Two more are removals only if the owner agrees to what they give up: drive/land reverses his 11-05 "stays for
   good", and integration verbs drops a documented extension point nobody uses. **Keep agy**: the owner put
   `deep_dive` on it on 12-07 and it ran today.
4. Neither survey is safe to dispatch from as written. agy's would delete 28 capture files that three test suites
   read and a constant whose removal changes the agy guard. opus's would remove a kind in daily use.

---

## 1. List A: fix tasks

Safe ones first. "Parallel" names the wave; tasks in one wave share no file.

| task | what goes | files | size | difficulty | parallel |
|---|---|---|---|---|---|
| **A1** dead probes and captures no test reads | the Screen and reflow probes and their switches; 64 unread screen samples; 3 unread question samples; the second copy of the dialog captures; 4 dead e2e scenarios with `e2eNoDialog` and the 3 captures only they read | `tests/conformance/{live_screen,live_reflow}.go` (deleted), `{main,live_working,live_hcterm,live_rexterm}.go` (switches), `web/src/lib/testdata/screens/` (64 of 92), `web/src/lib/testdata/questions/claude-act-*.txt`, `internal/agents/testdata/dialogs/` (30), `internal/web/e2e_test.go`, `tests/conformance/testdata/question/claude-digitone-*.txt` | −2.1k Go, −75 test lines, −100 files (~510 KB) | easy | wave 1 |
| **A2** dead test helpers, dead probe, gate leftovers | 20 test helpers no test calls; `tests/go/socketprobe` and its two test rows; the `legacy` layer and `spikes/` row; the stale `port.Blocked` deadcode exception; add a `deadcode -test` line to the nightly | the 13 test files listed below, `internal/herdr/herdrtest/socket.go`, `tests/go/socketprobe/`, `internal/checks/{boundary,classify}_test.go`, `Makefile` | −270 | easy | wave 1 |
| **A3** migrations for releases long past (Go) | the v0.43 model migration; the v0.45 "redundant plugin line" migration; the pre-v0.23 config refusal; the no-kind session fallback | `internal/config/{models,edit,validate,config}.go`, `internal/setup/{models,plugin,oborinit}.go`, `internal/testkit/testkit.go`, `internal/launch/launch.go`, their tests, `skills/setup/SKILL.md:46` | −260 prod, −350 test | medium | wave 1 |
| **A4** installer's legacy directory branch, the shim's kind-binary skips | `~/.obor/kit` as a real directory; `obor-kind-*` skips | `install.sh`, `bin/obor`, `tests/release/**`, `docs/accepted.md` (RV-297 line) | −45 shell, −60 test | medium (release class) | wave 1 |
| **A5** a removed model's pause cannot be cleared | `pauseCall` checks the model before `--clear` | `internal/app/pause.go`, `pause_test.go` | +5, 1 test | easy | wave 1 |
| **A6** docs sweep (lead, by hand) | old release notes and guides; research and plans nothing living cites; stale BACKLOG and accepted lines; stale doc sentences | `docs/releases/v0.49.*`, `v0.50.*`, `docs/UPGRADE-v0.{49,50}.md`, `docs/research/**`, `docs/plan/internal-app.md`, `BACKLOG.md`, `docs/accepted.md`, `docs/design.md`, `docs/agents/worker.md`, `RELEASING.md`, obor-kit `.obor/config.json` (`release_tests`) | −61 files, −11k doc lines | easy | any time; its `console-probes-screen.md` after A1, RV-297 after A4 |
| **A7** two small twins | the glob matcher copy; `anyRow` | `tools/affected/main.go`, `kinds/{agy,claude}/kind/dialog.go` | −70 | easy | wave 1 |
| **A8** one effort reader for the kinds | three near-copies of `efforts.go` | `internal/agents/`, `kinds/{agy,claude,pi}/kind/efforts.go` and tests | −120..−180 | medium | after B4 (pi) is answered |
| **A9** old config key names in comments, help and messages | ~130 mentions of 16 renamed keys | 37 files (list in opus A2) | text only | easy, wide | last, alone: it touches files of A2, A3 and most B removals |
| **A10** `internal/app` unit tests that cover nothing new | re-measure, then cut by file group | `internal/app/*_test.go` | up to −7.8k test | hard (review-heavy) | after B5, B6 (their tests go anyway) |
| **A11** History: one sent list | "Sent from this page" folds into "Sent by the owner" | `web/src/pages/Agent.svelte` + test, `internal/web/dist` | −30 | easy | after B7 |

### Evidence per task

**A1. Confirmed, with agy's file list corrected.**
- `live_screen.go` (725) and `live_reflow.go` (1,374) probe the deleted Screen tab and its reflow; they run only with
  `SCREEN=1` / `REFLOW=1` (`tests/conformance/live_working.go:275-279, 319-321`, `live_hcterm.go:143-147, 195-197`,
  `live_rexterm.go:142-146, 191-193`, `main.go:10-12`). The task moves any helper another conformance file still
  uses; `make check-compile` shows it.
- `web/src/lib/testdata/screens/`: 92 files. **28 are read** by name (`kinds/claude/kind/dialog_test.go:50-53`,
  `kinds/codex/kind/dialog_test.go:54-57`, `kinds/opencode/kind/dialog_test.go:52-56`): every
  `{herdr,hc,rex}-{claude,codex,opencode}-{dialog,idle,working}.txt` and `herdr-opencode-home.txt`. The other 64 (all
  22 `.ansi`, 12 `.vt`, 12 `.html`, 18 `.txt`) have no reader. After this task nothing regenerates the 28
  (`live_screen.go:35` wrote them); `live_dialogs.go:505` (`DIALOG_SCREENS`) still writes the dialog samples.
- `internal/agents/testdata/dialogs/`: 30 files, 721 lines, byte-identical to `web/src/lib/testdata/dialogs/`
  (`diff -rq` prints nothing); no test in `internal/agents` opens `testdata`. **Both surveys missed it.**
- `web/src/lib/testdata/questions/claude-act-{0-open,10-submit-enter,2-choose1-1}.txt`: named by no file since the
  keys face went. Both missed it.
- `internal/web/e2e_test.go`: the browser tests ask for `keys`, `chat` and `follow` only (`web/e2e/*.spec.ts`,
  11 `scripted(` calls). Still present and unreachable: `freerow` (:519-537), `nothing` (:538-539), `permission`
  (:540-541), `codex` (:542-544), `e2eNoDialog` (:450-468) and five frame loads (:491-492). `answered` and `keysq`
  are **already gone** (T-2011). `claude-digitone-*.txt` is read only by `freerow`.
- Not in A1: `live_newline.go` checks `port.KeyNewline`, the Terminal view's Shift+Enter (12-07), a live contract.
  `live_start.go` (327) probes a built feature and is cited by `console-probes-start.md`; lead's call, default keep.

**A2. Confirmed.** `deadcode -test -tags conformance,release,integration ./...` prints exactly these 20:
`internal/app/rig_conc_test.go:610` `entered2`, `rig_export_test.go:192` `WatchedPane`,
`rig_dispatch_ext_test.go:940` `record`, `:1126` `dispatchTo`, `rig_lines_ext_test.go:525` `dispatchFacts`;
`internal/checks/fakegit_test.go:81` `clone`, `:605` `use`, `fixture_test.go:324` `gate`, `:330` `gateCtx`, `:474`
`pin`, `flakes_integration_test.go:18` `eqBool`, `:26` `flakes`; `internal/guard/session_test.go:71` `panes`,
`stop_test.go:280` `appendFact`, `:499` `unwritable`; `internal/herdr/herdrtest/socket.go:459` `Refresh`;
`internal/launch/mcp_test.go:21` `jsonStr`; `internal/setup/gitfake_test.go:409` `ran`, `setup_test.go:169`
`hasCommit`; `internal/web/feed_test.go:704` `feedRow`. The gate's own run prints nothing outside the test-support
packages, with no `Blocked` line: `port.Blocked` is called at `internal/app/ownerprompt.go:205`, so
`Makefile:281-283, 291` is stale. `tests/go/socketprobe/main.go` (76) is run by nothing; its rows are
`internal/checks/boundary_test.go:184` and `classify_test.go:186`. No package has layer `legacy`
(`boundary_test.go:37, 113`) and no `spikes/` directory exists (`:70`).

**A3. Confirmed; none of it is dead code, all of it is reachable and does nothing on today's configs.**
- v0.43 model migration: `config.UpgradeModels`, `UpgradeEntries`, `KindFills` (`internal/config/models.go:30-69`),
  `MigrateModels` (`edit.go:409`), `setup.upgradeModels` (`internal/setup/models.go:66-85`, called at
  `plugin.go:185`), `fillModelKinds` (`models.go:147-169`, called at `oborinit.go:696`), the paste hint in
  `UnknownModel` (`models.go:458-475`). All five configs are `version: 2` with `agents.models`. The frozen table has
  drifted from `setup.StarterModels` (`sol`: `gpt-6.1-sol` against `gpt-6.2-sol`). Cost of the task:
  `testkit.fixtureModels` (`internal/testkit/testkit.go:545`) builds every fixture config from `UpgradeModels` and
  needs its own table; `UnknownModel`'s text is pinned (`internal/config/models_test.go:127`).
- v0.45 plugin line: `config.RedundantKitPlugin` (`models.go:312-327`), validate's warning (`validate.go:226-232`),
  `setup.dropKitPlugins` (`plugin.go:234-257`, called at `:194`), `config.DropKindPlugins` (`edit.go:525`). No
  config has a `plugin` line.
- Pre-v0.23 refusal: `oldShape` (`internal/config/config.go:686-690, 726-760`). Such a file still fails on the
  strict decoder.
- No-kind session record: `internal/launch/launch.go:775`. The only such records are 10 from 10-30 and 10-31
  (obor-kit 8, axis-alies 2), for agent names no config makes.
- Left out on purpose: `store.versionErr`'s two messages (`internal/store/store.go:193-198`, agy A4.4) are six true
  lines; `obor hook noop` (opus A7) is 5 lines and six test rows run it through the real binary
  (`cmd/obor/main_test.go:104, 162, 174, 183`, `shim_integration_test.go:386, 609`). Neither is worth a diff.

**A4. Confirmed.** `~/.obor/kit` is a link (`→ ~/.obor/kits/v0.51.0`); the real-directory branch is
`install.sh:27-31, 104-124`. The shim skips `obor-kind-*` at `bin/obor:124, 220`. **First, by hand on this Mac:**
remove the four `~/.obor/bin/obor-kind-{agy,opencode}-0.4{4.1,5.0}-darwin-arm64` files (13 MB); without the skip
they parse as release versions.

**A5. Confirmed, and live.** `obor status` in obor-kit prints today `paused crouton until cleared (owner 11-04 …)`.
`internal/app/pause.go:104-112` refuses a model the config does not have before `:121` (`c.Clear && held == nil`)
is reached, and crouton left the config on 11-04, so `obor pause --model crouton --clear` answers `unknown model`.
The fix skips the check under `--clear`; then the lead clears it. A bug fix, listed here because it removes the last
trace of a removed model.

**A6. Confirmed against the owner's 11-22 rule ("kept only while current").** The lead's files; no gate needed.
- Release notes and guides: `docs/releases/v0.49.{0,1,2}.md`, `v0.50.{0,1,2}.md`, `docs/UPGRADE-v0.{49,50}.md` (214
  lines). Nothing reads them: `internal/launch/upgrade.go:39` builds the current minor's path only.
- Research no living file cites (22 files, 4.4k): `acp`, `answer-deep-dive-verdict`, `backlog-sweep-2026-11-30`,
  `console-probes-messages`, `deletion-survey`, `idle-owner-prep`, `osc7501`, `pi-parity`, `question-form-advice`,
  `terminal-deep-dive-verdict`, `terminal-layer`, `terminal-port-advice`, `v0.47.1`, `v0.48.0`, `v0.48.1`,
  `v0.49.0`, `v0.49.1`, `v0.49.2`, `v0.50.0`, `v0.50.0-r2` `-deep-dives-advice`, `v0.51.0-deep-dive-advice`,
  `v0.51.0-release-verdict`. Plus `docs/research/deletion-cov/` (15 files, 889; keep `internal-app-unit.txt` until
  A10 re-measures), `docs/plan/internal-app.md` (32) and the two files only it cites
  (`internal-app-architecture-{fable,gemini}.md`, 757), and `console-probes-screen.md` (333) once A1 lands.
- Cited by `docs/decisions.md` only (12 files, 4.5k): `answer-rebuild-advice`, `console-deep-dive-verdict`,
  `hardcoded-settings`, `internal-app-test-time`, `lead-feedback-idle-visual`, `narrow-screen-advice`,
  `opencode-lead-probes`, `osc7501-architecture-advice`, `role-settings-and-efforts`, `user-settings-overrides`,
  `v0.45-deep-dives-advice`, `web-control-advice`. The earlier sweep treated a decisions citation as history, not
  as a living one (`docs/decisions.md:208` cites `v0.44-deep-dives-advice.md`, deleted). Same rule here: they go.
- **Stay** (agy listed them as uncited): `codex-subagents.md` (`BACKLOG.md` cites it), `console-probes-start.md`
  (`tests/conformance/live_start.go` cites it).
- Stale sentences: `docs/design.md:66, 73, 947` name `bin/go-commands` (no such file; `bin/` holds `obor`,
  `checksums.txt`, `release-url`); `docs/design.md:29` cites the deleted `docs/reviews/DD-architecture.md`;
  `docs/agents/worker.md:21` names "the Answer panel's keys"; `internal/project/stopped.go:17` names "the herdr
  plugin's restore"; `RELEASING.md:10, 15, 23, 50` carry task and review ids.
- `BACKLOG.md` lines whose subject is gone: 46-48, 51, 56-58, 73-75, 80, 83, 114 (keys face, Answer panel, answer by
  hook, `styled.go`, `sgr.ts`), 88 ("agy for tests only": superseded by the 12-07 config commit), 138 (`obor
  interrupt` shipped in v0.51.0).
- `docs/accepted.md`: line 11 (RV-149) names the herdr plugin; line 102 (RV-326) is about dev data that has aged out;
  line 104 (RV-346) names "a held question", which T-2011 deleted; line 94 (RV-297) goes with A4; line 103 (RV-335)
  goes with B5.
- obor-kit `.obor/config.json`: `commands.release_tests` equals `commands.check_release` less `"heavy": true`. Put
  `check_release` in `nightly.also_run` and delete `release_tests`.

**A7. Confirmed in part.** `tools/affected/main.go:266-320` equals `internal/spec/spec.go:107-162` (`Match`,
`globRegexp`). The layer rule allows the import (`boundary_test.go:118`: tool → base; `internal/spec` imports the
standard library only); the tool's header sentence "imports the standard library only" changes with it. `anyRow`
(`kinds/agy/kind/dialog.go:110`, `kinds/claude/kind/dialog.go:115`) is `slices.ContainsFunc`. Not worth a diff:
`say` (5 lines in each of `internal/{hc,herdr,rex}`); the two `Agents` methods are one-line bodies on two client
types, not twins; of the four `oneLine`s two are identical (`internal/app/idle.go:383`, `describe/describe.go:286`)
and two do different things.

**A8. Confirmed as near-copies, not exact.** `kinds/{agy,claude,pi}/kind/efforts.go` (74, 84, 86): the same cache
and `--help` run, differing in flag, cache path, stderr handling and how the group is killed. If the pi kind goes
(B4) one copy goes with it and the fold is two files.

**A9. Confirmed, counts slightly higher than opus's.** Outside history files: `merge.nightly_at` 18,
`merge.nightly_commands` 15, `with_full` 13, `slots.max` 13, `fail_grep` 10, `workflow.kind` 9, `slots.cpus` 7,
`merge.flake_regex` 7, `merge.classes` 6, `merge.retest_join` 5, `commands.after_merge` 5, `branches.main` 4,
`merge.summary_regex` 3, `merge.neutral` 2, `slots.dir` 1, `paths.reviews` 1. A user reads two of them:
`internal/help/help.go:81` and `cmd/obor/serve.go:308`. `config.FixedCommands` (`internal/config/config.go:1015`)
keeps `after_merge` as a command name by design; leave it.

**A10. Not ready to dispatch.** All 272 tests of `docs/research/deletion-cov/internal-app-unit.txt` still exist, but
the list was measured on 12-03 before v0.51.0's deletions, and it says itself that coverage-redundant is not
assertion-redundant (the first cut lost assertions that three follow-up tasks restored). Step one is a new
measurement; the cut follows in two or three file groups under the per-assertion rule.

**A11. Confirmed, small.** `web/src/pages/Agent.svelte:74-81, 152-166`: two lists of one kind of thing from two
sources, de-duplicated by call id. Moot in part if B7 removes the page's prompts.

### Expires at the next release (no task now)
- `obor hook question` (`cmd/obor/main.go:233, 297-301`): a stub for Claude sessions started before the upgrade.
- `project.terminal` read once as the upgrade: both projects that carry the key (city-defender `rex`,
  multiply-game `hc`) have `.obor/state/terminal-kind` recorded; remove the key from the two configs, then the read.

---

## 2. List B: the owner's decisions

Users are the five projects' configs and stores, the transcripts and the skills. Clearest first.

| # | item | who uses it, last use | removing deletes | lost | recommendation | undo |
|---|---|---|---|---|---|---|
| B1 | `merge.workflow` key | none of 5 configs; one legal value (`internal/config/config.go:248`) | ~25 lines: `WorkflowKind(s)`, validate's rule (`validate.go:419`), `serve.go:303-309`'s switch; the concept "workflow kind" | nothing | **remove** | easy |
| B2 | `agents.kinds.<k>.job_note` key | none of 5; validate already says "move it to AGENTS.md" (`validate.go:238`) | ~15 lines (`models.go:297, 447`) | a per-project note per kind; AGENTS.md does it | **remove** | easy |
| B3 | `gemini_advisor` role, `hydrogen` model (obor-kit config) | one session, 11-25; `hydrogen` smoke only, 12-05 | 2 config entries, `docs/agents/gemini_advisor.md` (28) | nothing: `deep_dive` runs `gemini:high`, `advisor` is fable | **remove** | easy (config) |
| B4 | pi kind | obor-kit only: `pi-sonnet`, in no role or level; 2 sessions, both 11-28 | `kinds/pi` (911 + 877 test), `pi/` (858 + 753), `tests/conformance/{live_pi,piauth*,pi_paths*}` (1,419), the nightly's pi tier, `pi/**` in `by_path`; ~4.8k lines; the one exception to `trim_user` (owner 11-28) | pi as an agent CLI | **remove** | medium: git has it, a kind needs its live tier re-run |
| B5 | `obor answer` | no CLI use ever: all 196 `owner.answer` records are `source: web` (the keys face), last 12-07; transcripts show `--help` only | `cmd/obor/answer.go` (51 + 42), `internal/app/answer.go` (182 + 433), `live_answer.go` (173), `wire.AnswerReq`, the port's answer types, the kinds' `dialog` facts, a guard rule; ~1.1k lines; drops the 12-08 trial default "the plain keys form stays" | answering a dialog from a shell with no view of it | **remove** | medium |
| B6 | `obor drive`, `obor land`, `obor tell-lead` | one drive ever: obor-kit T-760 on 11-03 (`ob-l-01-drive`, one `tell-lead` exchange); none in the other four projects | `internal/app/drive.go` (482 + 762), `cmd/obor/drive.go` (239 + 289), the driver role class, `Dispatch.Drive`, the driving state, `skills/lead/commands.md:388-420`; ~720 prod, ~1.05k test plus wiring; concepts: a drive, a held drive, landing | an owner-driven lane that lands through the gate | **remove**, but it reverses the owner's 11-05 "Drive/land stays for good" | hard: it threads states, wire, roles and guard |
| B7 | History tab's prompt box ("Replace its input line") | 7 `owner.prompt` records, all web, 12-06 and 12-07, before the Terminal replaced Screen; none since | `web/src/lib/replace.ts` (49 + 43), `ControlSlot.svelte`'s non-terminal branch (:174-181 and its state) and tests; ~300 web lines; a second place to type | a textarea to prompt from, beside the Terminal | **remove** the box; keep `obor prompt` and its serve request one release (no CLI use yet; the 12-05 twin rule), then decide them together | easy (page only) |
| B8 | `GET /api/v1/meta`, `GET /api/v1/attention` | no caller: the page has no `meta` client and never calls `api.attention` (`web/src/client/api.ts:164`); kept for "a later app" (trial default 12-05) | `internal/web/session.go:41-75`, the attention handler and client method, their tests, `docs/design.md:439, 449`; ~200 lines | a version handshake and a one-shot attention read for an app that does not exist | **remove** | easy |
| B9 | `agents.roles.<r>.verbs` (integration roles) | none of 5 configs; no integration exists | `roles.Verbs` (`internal/roles/roles.go:113-117`), `internal/app/verbs.go` (46 + 252 test), validate's rules, `docs/agents/integrations.md` (82) | the documented way for a custom role to call serve | **remove** | easy |
| B10 | Docs page in obor web | unknown: page reads are not logged anywhere; built 11-13, untouched since but for the 12-05 file split | `internal/view/docs.go` (508 + 440), 3 routes and tests (329), `Docs.svelte` (632), `lib/docs*.ts` (581 + 953), 5 `Doc*.svelte` (501), `docs/ui/docs-page*.md`; ~2.2k prod, ~1.7k test | reading and searching a project's markdown in the browser | **keep unless the owner does not open it**; self-contained, so the answer costs nothing to wait for | easy (no other code depends on it) |
| B11 | nightly `check_budget` time caps | the nightly line says `budget OK … (N over their time cap)` in 23 of 43 nightlies (9 to 12 packages on 12-06..12-08) and no cap was changed for it; a real `WARN check_budget` came 4 times, last 11-28 | the `full_s` half of `tests/budget` and its `WARN` line | a count nobody acts on | **merge**: keep the `git_procs` gate, drop or reset the `full_s` caps so the count means something | easy |
| B12 | agy kind | **in use**: obor-kit `deep_dive: gemini:high` (owner 12-07, "agy is back", `e1d2d3278`; 21 sessions, last 12-08), tunnel-game `code_research: neon:high` (12-07) | `kinds/agy` (1,587 + 1,841), conformance (1,256), `.agents/` wiring; ~5k lines | every Gemini model | **keep** | hard |
| B13 | third-party kinds as external commands (`agents.kinds.<k>.plugin`) | none of 5 configs; owner 11-22 decided it; v0.51.0's notes promise it | the exec path and manifest cache in `internal/agents/plugin` (1,309 + 1,105 whole package; the exec part is a third), the conformance fixture | a kind without rebuilding obor | **keep** (owner decision; the in-process kinds use the same protocol) | hard |
| B14 | herdr-app layout (`internal/herdrapp`) | multiply-game on hc, last 12-08; owner 11-20 | 576 + 446, its fake (332), conformance (69) | named space and tabs on hc projects | **keep**: hc is supported | medium |

**Checked and kept, no decision needed:** `obor run` (obor-kit's workers run `obor run check_web`; the worker
template names it and the gate reuses its green run); background tracking (4 of 5 projects write
`background.jsonl`, the Stop hook reads it); `obor fit off` (the lead ran it), `obor events` (45 agent runs),
`obor read`, `obor watch`; `obor stop` / `obor start` (three projects in November); the History tab itself (the only
web view of an agent's jobs, briefs and sessions); the Help page (~100 lines over `internal/help`, which `obor help`
needs anyway); `internal/osnotify` (113 lines; the owner parked notifications on 11-30); the version watch
(`internal/app/versions.go`); the `race` nightly line; the `triage` role template (axis-alies configures it).

**Order if the owner says yes:** B1, B2, B9 are one config task. B4 before A8. B5 and B6 one after the other (both
edit `internal/app/wire/request.go` and `internal/help/help.go`). B7 and B8 are one page-and-routes task. A9 after
all of them.

---

## 3. What each survey got wrong or missed

### agy
Wrong:
- **"Only `herdr-codex-dialog.txt` is still referenced"** in `web/src/lib/testdata/screens/`: 28 files are read by
  three kinds' tests. Deleting all 92 breaks `kinds/{claude,codex,opencode}/kind`.
- **`unknownTool` is "completely dead: delete"** (`kinds/agy/kind/hook.go:76`): it is the named zero value of
  `toolRule`. Without it `guardTool` becomes zero and a tool missing from the table (`hook.go:91`) reads as a guarded
  tool instead of an unknown one.
- **`live_newline.go` is a finished spike**: it checks `port.KeyNewline`, a key the Terminal view sends today.
- **Remove the `obor run` command**: obor-kit's workers use it and the worker template tells them to.
- **`codex-subagents.md` and `console-probes-start.md` are uncited**: `BACKLOG.md` and `live_start.go` cite them.
- Six dead e2e scenarios: two were T-2011's and are gone; four remain.
- `guard_test.go`'s "`bash …test.sh` provenance comment" is a test input (`internal/guard/guard_test.go:1501`).
- "Unexport or move the `Handle*` hooks into `_test.go`": `tests/conformance` calls them from another package.
- A9 (the 7.8k test cut) is presented as ready; its list predates v0.51.0 and needs a new measurement.
- B2 and B6 recommend removal without saying each reverses an owner decision (11-05 drive; 11-22 third-party kinds).

Missed: the old config key names (A9 here); the 20 dead test helpers (it ran `deadcode` without `-test`);
`tests/go/socketprobe`; the v0.45 plugin-line migration; the no-kind session fallback; the `job_note` key;
`bin/go-commands` in `docs/design.md`; `docs/agents/worker.md:21`.

Right where opus was wrong: agy is in use; a drive happened once; the crouton pause is stuck.

### opus
Wrong:
- **Recommends removing agy**: it saw both configs and still followed `BACKLOG.md:88`, which the owner's 12-07
  config change superseded. agy ran 21 sessions in obor-kit, the last today.
- **"crouton has nothing left"**: `obor status` prints its pause every day and no command can clear it (A5).
- **Drive: "no dispatch in any of the five stores"**: obor-kit's store holds the 11-03 drive's session and its
  `tell-lead` line. The conclusion (unused for five weeks) holds; the evidence was wrong.
- `obor hook noop` "only the shim tests' stubs answer it": six test rows run it through the real binary.

Missed: the v0.43 model migration (the largest migration left, ~150 prod lines); the installer's legacy directory
branch; the whole docs sweep under the 11-22 rule (old release notes, 34 research files); the dead e2e scenarios;
the History tab's second prompt box; `GET /api/v1/attention`; the `efforts.go` copies and the glob matcher copy;
the nightly's budget warnings; the Docs page as a candidate; the deferred `internal/app` test cut.

### Both missed
- `internal/agents/testdata/dialogs/`: a second, unread copy of 30 capture files.
- Three `claude-act-*` question samples and three `claude-digitone-*` captures with no live reader.
- `anyRow` is the standard library's `slices.ContainsFunc`.
- The two transition leftovers that expire at the next release (`obor hook question`, the `project.terminal` read).

## Design concern

Most of list A is one pattern: a feature is replaced, its code goes in the replacing task, and what only that
feature read stays because no check looks. Two cheap checks close it (opus's proposal, confirmed by this run):
`deadcode -test` in the nightly (in A2), and one test that every file under the capture directories is named or
globbed by some test. Without them this survey repeats in a month.
