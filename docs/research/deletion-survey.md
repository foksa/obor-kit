# DD-deletion: less code for the same behaviour

Deep dive, 2026-12-03, at `79cd2444` (main, v0.49.2 + T-1712/T-1713). A survey: no code written or deleted.
Brief revised by the owner (12-03): **no feature is removed**. Every feature, kind, subcommand, config key and role
stays (agy/gemini, crouton, rex, hc, herdrapp, background, web UI included); only how they are built may shrink.
Every candidate below keeps every behaviour. An earlier draft of this file listed feature removals: they are withdrawn.

## Method and evidence

- `deadcode@v0.52.0 -tags conformance,release,integration ./...` **without** the Makefile's filter.
- **Per-test coverage** (the main new evidence): for 14 packages (`internal/app`, `cmd/obor`, launch, setup, checks,
  herdr, guard, config, view, web, project, rex, `agents/codex`, `agents/claude`: 2,000 top-level tests), one
  `-cover -coverpkg=obor/...` test binary each (`-tags integration`, as the gate runs), every top-level test run alone
  with its own profile, sequentially, in the probe dir; all passed. A greedy set cover keeps the fewest tests that
  still cover every block; the tests it never needs are **coverage-redundant**: deleting all of them together keeps
  the coverage exactly. Two cross-layer variants follow AGENTS.md's "one level per behaviour": CLI tests checked against
  every lower package's tests, and `internal/app`'s flow tests (`rig_*`, `*_ext_test.go`) checked against its unit
  tests. Profiles and lists: the probe dir's `cov/`.
- An exact-clone pass over production functions (normalised bodies, our own awk); a clone-detector tool
  (`mibk/dupl`) was **not** run (the session refused fetching an outside tool).
- The six registered projects' stores, copied to the probe dir and read with `sqlite3 -readonly`, to check whether a
  legacy branch's data still exists.

### What coverage-redundant does and does not mean
It means no branch is lost. It does **not** mean no assertion is lost: a redundant test may check another output of
the same branches (a message, a value). So each candidate test still needs a reviewer's look ("does a kept test assert
this?"). Set cover keeps the broad tests and drops the focused ones, so the reviewer may keep the focused test instead
and drop the broad one. The numbers bound how much can go; they do not order deletions. Meta-tests that read source
or docs as data (boundary rules, `TestModuleMapAppFiles`, `TestTSStringSetsMatchGo`, `TestNoKindLiterals`, wire and
contract call-site checks, helper-process children) get no value from coverage. They are excluded from the totals
(42 such, flagged by a body scan plus names). So are 39 CLI tests whose subject is not Go (`bin/obor`, `hooks.json`,
`install.sh`, plugin wiring): Go coverage cannot see what they test.

## Headline

1. **Production code is lean.** The deadcode gate keeps unreachable functions near zero (3 found). The exact-clone
   pass finds 7 duplicated bodies, ~80 lines in all. There is no large copied subsystem to fold. The production
   wins are small: dead code, a stale deadcode filter, one legacy reader, helper twins. About 200 lines.
2. **The tests are where "less code, same behaviour" lives.** Over 2,000 top-level tests in 14 packages, deleting
   these keeps every covered branch (meta-tests and non-Go subjects excluded; table rows not counted):
   - `internal/app`: **188 of 303 flow tests (6.3k lines) add no branch over its unit tests**. That is the cut
     AGENTS.md's level rule asks for (the level above keeps one wiring row). Measured either way, up to 502 of 829 app
     tests (16.1k of 30.8k lines) are coverage-redundant.
   - `cmd/obor`: **138 of 286 CLI tests (4.3k lines) add no branch over the lower packages' tests**. For ~40 verbs the
     rule asks for one wiring row each.
   - Twelve other packages: **261 of ~1,000 tests (7.7k of 34k lines, 23%)**, led by launch 1.8k, setup 1.8k
     and checks 1.4k.
   - Together, about **18k test-function lines (~13% of the 137k)** as a rule-aligned cut, at most about 28k. It
     includes ~60 real-git integration tests (~2k lines), which also cost gate time and the `git_procs` budget.
3. **One design-level duplicate**: two kind mechanisms (compiled `agents.Split` for claude/codex, protocol
   `agents.Whole` for the kit kinds). Same behaviour either way. Folding them is a rewrite, not a deletion. Owner call.

---

## 1. Dead code (deadcode, checked)

Unfiltered, test helpers left out (testkit 141, herdrtest 71, hctest 59, herdrapptest 22: reachable only from tests,
as expected):

| hit | verdict |
|---|---|
| `internal/store/prompts.go:98` `ReadPromptsAt` | **Dead.** Only `prompts_test.go` calls it. Its comment (`prompts.go:13`) and `docs/module-map.md` ("readers use `store.ReadPromptsAt`") are stale: no hook or CLI reads it; web uses `store.OpenAt`. Delete it, its test rows, the Makefile exception. No behaviour. Safe. |
| `internal/herdrapp/contract.go:29` `Contract` | Used only by herdrapptest and client_test. Move the `//go:embed` + accessor into the test package (or the fake). No behaviour. Safe. |
| `internal/app/port/terminal.go:167` `Blocked` | Tests only, exempted on purpose (guard and each adapter's native refusal). Keep. |

**Stale deadcode filter** (`Makefile:270-286`): it still drops `^internal/hc/`, `^internal/herdrapp/`,
`^internal/app/layout/` and rex's `Panes.Notify`. Its comment says hc is not built yet ("docs/plan/herdr-core.md step
4 builds it in cmd/obor/terminal.go and drops this exception"). Step 4 is built: unfiltered, hc, layout and rex's
`Notify` are reachable. The four lines hide only `herdrapp.Contract` today, and would hide any new dead code in four
packages. Remove them with the two deletions above. Safe.

Not covered by this probe: unused types, fields and constants (deadcode sees functions; `staticcheck`'s U1000 would
see the rest, not run here, outside-tool rule as above).

## 2. Double implementations and legacy paths

### P1. Legacy terminal-instance file reader (safe)
`internal/app/restore.go:134, 150-175, 363-364`: `legacyInstanceFile` and the `legacy` return of `recordedInstance`
read `.obor/state/herdr-instance`, renamed 2026-11-11 (T-1253). The nightly sweep retires that name
(`project/sweep.go:37`, which stays per AGENTS.md). `find ~/Work ~/Gamedev`: no project has the file.
~30 prod lines + the `restore_test.go:96` row. Behaviour kept: serve's restart detection. Only a project not opened
since 11-11 would read one connect as a terminal restart (restarts stopped role agents once); every registered project
ran since. Safe.

### P2. Helper twins (safe; AGENTS.md "one owner per helper")
| twin | where | lines | fold into |
|---|---|---|---|
| atomic write | `project/plugin.go:234-250` beside `project.WriteAtomic` (`project/files.go:132`), **same package** | ~17 | `WriteAtomic` (the marker's trailing `\n` goes in the data) |
| a CLI's model list, cached (read, atomic keep, check) | `kinds/agy/kind/kind.go` `cachedModels`/`keepModels`/`modelList` and `kinds/pi/kind/models.go` the same (~65 lines each, `keepModels` a line apart: pi's extra `os.Remove(dir/models)` cleans a pre-11-29 cache name that `~/.obor/pi` no longer has) | ~65 | one helper in `internal/agents` (kinds may import only the bridge) |
| `lastLine` / `lastLines` | `kinds/agy/kind/kind.go`, `kinds/pi/kind/models.go`; `hc/client.go`, `rex/control.go` | ~38 | one each in `agents` and `app/shellpane` |
| `Agents` (panes with an agent), `kinds()`, `timeout()` | `hc/setup.go`+`rex/setup.go`, `hc/client.go`+`rex/client.go` (identical bodies) | ~25 | `app/shellpane` (both import it) or `port` |
| `Panes.Note` | `hc/panes.go`, `herdr/panes.go` (identical) | ~7 | leave (two adapters, 7 lines) |
| process table read by `ps` | `background.ReadProcs` (base, "the one check"), `checks/gitlock.go:109` (git pids), `launch/launch.go:433` (suspended check) | ~25 | `background.ReadProcs`/`ParseProcs`; layering allows it (base) |
| `opencode`/`pi` `deliver` | `kinds/opencode/kind/kind.go`, `kinds/pi/kind/kind.go` (identical 8 lines) | 8 | leave or `agents` |

~180 lines of twins in all; each fold keeps the behaviour, and the twins' own tests fold too (agy's and pi's
model-cache tests test the same thing twice).

### P3. The pre-v0.23 config refusal (lead's call)
`internal/config/config.go:594-599, 635-668` (`oldShape`): a specific message for a config from before 11-04
("from an older obor than this one can read … old keys: …"). Without it such a config gets the generic decode error
naming the file and field. Every adopter has the new shape. ~40 lines + 4 test refs. The behaviour (refuse the old
config) stays; only the wording gets less specific. Low value, low risk.

### Checked and kept (the data still exists, or the behaviour needs it)
- `launch.go:737` "a record of no kind (an older record) resumes": axis-alies' `triage` has a current session record
  with no kind (10-31). The branch is live.
- `wire/request.go:17` "every older line decodes here": hooks in panes run an older binary until a restart. Live.
- `event/data.go:243` / `olderkeep_test.go`: obor-kit's log holds `keep` records. Only a test pins the replay. Keep.
- `bin/obor:124, 220` skip `obor-kind-*` names: `~/.obor/bin` still holds `obor-kind-{agy,opencode}-0.44.1/0.45.0`
  (13 MB). Without the skip they would parse as versions. The skip stays until those files go; nothing removes them
  (a one-line prune of `obor-kind-*` would, then the skips go). Small, optional.
- `agents.RetiredVars`, `store.go:193` (schema < 9 message): one line each. Keep.

### P4. Two kind mechanisms (design, owner call)
Claude and Codex are compiled kinds (`agents.Split`: `Start`/`StartEnv`); OpenCode, agy and pi are protocol kinds
(`agents.Whole` through `internal/agents/plugin`, JSON in process). Both are live behind `agents.StartOf`/`InstallOf`
(`agents/agents.go:737-800`) and `setup/mcp.go:326`. Decision 11-22 D5 planned to move codex and claude to protocol
kinds, one task each deleting the compiled package; nothing moved. Same behaviour either way; one mechanism removes a
concept from every kind change. It is a rewrite of two kinds (~1.3k prod, ~1.6k tests in `agents/claude`,
`agents/codex`), not a deletion, so I list it for the owner rather than as a task.

## 3. Features

No candidate. Every feature stays (owner 12-03). Coverage of the features is unchanged by every candidate here.

## 4. Test weight

### 4a. Coverage-redundant top-level tests (per package, meta-tests excluded)

| package | redundant tests | their lines | all test-func lines | share |
|---|---|---|---|---|
| internal/launch | 49 / 141 | 1810 | 7182 | 25% |
| internal/setup | 58 / 154 | 1764 | 5620 | 31% |
| internal/checks | 41 / 111 | 1351 | 5501 | 25% |
| internal/herdr | 15 / 60 | 594 | 2648 | 22% |
| internal/guard | 27 / 110 | 561 | 3516 | 16% |
| internal/config | 21 / 73 | 558 | 2532 | 22% |
| internal/view | 12 / 48 | 277 | 1795 | 15% |
| internal/web | 12 / 39 | 273 | 1679 | 16% |
| internal/project | 11 / 43 | 242 | 1639 | 15% |
| internal/rex | 8 / 26 | 185 | 755 | 25% |
| internal/agents/codex | 6 / 21 | 92 | 685 | 13% |
| internal/agents/claude | 1 / 12 | 39 | 550 | 7% |
| **total** | **261 / ~1000** | **7746** | **34102** | **23%** |

`cmd/obor` and `internal/app` are in 4c (cross-layer).

Whole test files in which every test is coverage-redundant (27 files, 3,035 lines): `cmd/obor/{commands,dispatch,
drive,events,githooks,main,send,setup,status}_integration_test.go`, `cmd/obor/{config,flakes,idle,mcp,plugin,projects,
restore,verdict}_test.go`, `internal/checks/{docs,foldwrite,gatecommands,gitenv,specgate}_test.go`,
`internal/guard/{kind,stopfailure,whoami}_test.go`, `internal/project/gitenv_test.go`, `internal/setup/start_test.go`.
A file's deletion still needs the per-assertion check.

The full list (test, lines, file) is in the probe dir's `cov/removable_<pkg>.txt`; the largest:
- launch: `TestRestartWho` 175 (a table whose every row pins the whole env line again,
  `unset OBOR_AGENT OBOR_OPENCODE_MODEL …`, pinned 5× in `launch_test.go`), `TestStopLeftoverMCP` 171,
  `TestRestartRecordedSession` 90, `TestOpencodeStartNamesItsGeneratedConfig` 68, `TestRestartIntegratorWithItsJob` 64.
- setup: `TestOborInitSetsUpTheProject` 134, `TestOborInitPlacesTheConfiguredLanes` 71,
  `TestOborInitModelsAndDifficultyOfDetectedKinds` 57, `TestUninstallStepsAreDoneThenAlready` 73. Pattern:
  **26 `TestOborInit*` tests each run a whole init** on its own fixture; most of their branches are covered by the
  others. One fixture plus a table of the decisions (AGENTS.md "one level per behaviour") is the shape the rule asks
  for.
- checks: `TestCheckoutWorktree` 98, `TestGrepDocsReadsTheCheckout` 94 (both `_integration_test.go`: real git),
  `TestLaneFree` 70, `TestMergePreviewDecisions` 68. Across the twelve packages, 25 redundant tests (853 lines) sit
  in integration files, most of them in checks. They are the ones that also cost the gate's wall time and the
  `git_procs` budget.
- herdr: `TestPlaceChoosesTheProjectsWorkspace` 93, `TestSocketSnapshotAndAgents` 65, `TestStartNameTakenAndNotReady` 57.
- config: `TestFoldedRolesFromStrings` 59, `TestOverlayMatchesJq` 39, `TestLocalOverlay` 31.

**What still covers it:** by construction, every block the deleted tests covered stays covered by a kept test of the
same package. Assertions: per test, the reviewer's check above.
**Risk:** a lost assertion on a message or value that no kept test checks. Mitigation per task: the spec lists each
deleted test with the kept test that covers its branch and, for each assertion, the kept test that asserts it or
"moved into <kept test>".

### 4b. Other test findings
- **Bash-suite provenance comments**: 74 test comments in 10 files still read `bash restart.test.sh case_…`. They
  name a suite that no longer exists (AGENTS.md text rule, history in git). Comment-only.
- **Pinned sentences**: only 136 of 6,442 long literals (≥45 chars) appear in more than one test file, mostly
  record-building fragments. The "pinned once" rule holds; no task.
- **testkit**: helpers used by at most one test file: `Age` (guard) and `JSON` (none outside testkit). No task.
- **Table rows (subtests)** were not measured; the 23% is top-level only. Tables like `TestRestartWho` suggest rows
  add more redundancy. A follow-up can run each subtest alone the same way (names from one `-v` run).
- **Conformance vs unit tests**: the live tiers run real CLIs (non-gating, per kind). No overlap with unit tests
  worth a task: they are the only real-CLI checks.
- `tests/release` (6.1k lines, release tag) tests ~1.4k lines of `scripts/`, `Makefile`, `install.sh` and the shim
  with fakes. Not measured (not coverable by Go coverage: it tests shell). Leave.

### 4c. cmd/obor and internal/app (one level per behaviour)

**internal/app** (829 top-level tests, 30.8k test-function lines; subpackages `event`, `outbox`, `wire` … not measured):
- Flow tests (`rig_*_test.go`, `*_ext_test.go`): 303 tests, 11.5k lines. **188 of them (6.3k lines, 55%) cover no
  block that the 526 unit tests do not.** By AGENTS.md's rule (a decision is tested where it is made; the level
  above gets one row that it is wired), these are the deletion candidates; keep one wiring row per flow.
  Heaviest files: `loop_ext_test.go` (18 tests, 671 lines), `waiting_ext_test.go` (13, 401), `dispatch_ext_test.go`
  (8, 332), `specs_ext_test.go` (10, 262), `drive_ext_test.go` (7, 248), `jobs_ext_test.go` (4, 245),
  `follow_ext_test.go`, `prompts_ext_test.go`, `nightly_ext_test.go`, `idle_ext_test.go`, `brief_ext_test.go`,
  `fetch_ext_test.go` (~220-230 each). Examples: `TestRoleWakeCodexReviewer` 90, `TestHoldAndResume` 89,
  `TestReplayEndedTaskIntents` 88, `TestDispatchRedoOntoTheTasksLane` 78, `TestDispatchHappyPath` 74.
- Unit tests among themselves: 272 of 526 (7.8k lines) are coverage-redundant: the table-row pattern at the rule level.
  This cut and the flow cut are each consistent alone; together they are bounded by the full set cover, 502 tests
  (16.1k lines). Do the flow cut first, then measure again.

**cmd/obor** (286 tests, 9.5k test-function lines): **138 tests (4.3k lines) add no branch over every lower
package's tests** (app included; meta and non-Go tests excluded), 26 of them (953 lines) in integration files that
build and run the binary. Heaviest: `main_test.go` (592 redundant lines: hook tests such as `TestHooksRegisterTheInbox`
82, `TestTurnHooks` 68, `TestStopFailureHook` 62, `TestInboxRegistrationIsBounded` 71, whose decisions the guard and
app tests cover), `status_test.go` 313, `send_test.go` 205, `sleep_test.go` 198, `config_test.go` 189, `spec_test.go`
183, `restart_test.go` 163; `TestEventsCommand` 117, `TestSpecSetRequest` 75, `TestSendRequest` 73 (its refusal
sentences: check whether the refusing package's test pins them before deleting).

Spot checks by hand: `TestRestartWho` (launch) re-pins the whole env line in every row; `TestOborInitSetsUpTheProject`
(setup) is the broad happy path whose assertions the 25 other init tests mostly make one by one; `TestSendRequest`
(CLI) pins refusal sentences that other send tests reach. All three fit "same branches, more lines"; the first two
also break "a sentence is pinned once".

## 5. Docs and templates describing states that are gone
- `Makefile:270-276`: the deadcode comment (section 1).
- `internal/store/prompts.go:13, 96`, `docs/module-map.md`: `ReadPromptsAt` readers that do not exist.
- `docs/plan/architecture-target.md:3`, `docs/plan/internal-app.md:3`: banners "Keep mode … was removed on 2026-11-30"
  (a past state). Both plans are still cited by live comments (`port/workflow.go:5`, `checks/gitio.go:13`,
  `testkit/terminal.go:46`, `docs/agents/kind-protocol.md:7`, `docs/agents/integrations.md:4`); keep the plans, drop the banners.
- `docs/plan/terminal-adapters.md` (182): "Steps 1-6 are done"; 7-9 are built since. Executed plan, cited only by
  `rex/client.go:1` and `tests/conformance/live_rex.go:35` (`rexPlan`). Re-point to module-map, delete (git keeps it).
- `docs/plan/herdr-core.md` (388): executed plan (hc is built and stays). Cited by `hc/client.go:1`,
  `tests/conformance/live_hc.go:3,33`, `live_hcterm.go:30` (`hcTermPlan`: "step 4", which is done), module-map:295,
  the Makefile comment. Same treatment: re-point the code and module-map to `docs/research/hc-probes.md` /
  module-map's hc row, delete the plan.
- `skills/lead/commands.md:10` heading "What init no longer says".
- 74 `bash …test.sh` comments in tests (4b).
- `docs/research/*`: history, may stay; nothing loads it.
- `docs/accepted.md`: not swept in this survey.

---

## Candidates → files → proposed task (safe first)

| # | candidate | files | size | behaviour kept | safe w/o owner | task |
|---|---|---|---|---|---|---|
| 1 | Dead `ReadPromptsAt`, `herdrapp.Contract` to the test package, stale deadcode filter and comment | `Makefile:270-286`, `internal/store/prompts.go` (+test), `internal/herdrapp/contract.go`, `herdrapptest/app.go`, `client_test.go`, `docs/module-map.md` | ~40 prod | yes (no caller) | yes | **T-a** |
| 2 | Legacy `herdr-instance` reader | `internal/app/restore.go`, `restore_test.go` | ~30 prod, ~20 test | yes | yes | **T-b** |
| 3 | Helper twins | `project/plugin.go`; `kinds/agy/kind/kind.go`, `kinds/pi/kind/models.go` + a helper in `internal/agents`; `hc/{client,setup}.go`, `rex/{client,control,setup}.go`, `app/shellpane`; `checks/gitlock.go`, `launch/launch.go` → `background` | ~180 prod, their duplicate tests | yes | yes | **T-c** (split in two if wanted: kinds' model cache; adapters + ps) |
| 4 | Stale-state docs and comments | plan banners, `terminal-adapters.md` + `herdr-core.md` deleted with their 6 citations re-pointed (`rex/client.go`, `hc/client.go`, `live_rex.go`, `live_hc.go`, `live_hcterm.go`, module-map), `commands.md:10`, the 74 bash-suite test comments | docs + comments | yes | yes | **T-d** (no overlap with T-a: T-a owns `Makefile` and module-map's store line, T-d module-map's hc/rex rows; run after T-a) |
| 5 | Coverage-redundant tests | `internal/app` flow tests (6.3k), `cmd/obor` (4.3k), launch (1.8k), setup (1.8k), checks (1.4k), herdr, guard, config, view, web, project, rex, codex | ~18k test lines rule-aligned, ≤ ~28k | yes: branches kept by construction, assertions per the spec rule in 4a | yes, with that rule | **T-e1…** one task per package or app file group: app flow tests by file (`loop_ext`, `waiting_ext`, `dispatch_ext` …), then `cmd/obor` (main_test hooks first), launch, setup (the `TestOborInit*` table), checks (integration first: time and git budget), then the rest; re-measure app's unit tests after its flow cut |
| 6 | Pre-v0.23 config refusal | `internal/config/config.go`, its 4 test refs | ~40 prod | refusal kept, wording generic | lead's call | fold into T-c or skip |
| 7 | One kind mechanism | `internal/agents`, `agents/{claude,codex}`, `internal/agents/plugin`, `kinds/` | rewrite | yes | **no** | owner decision (D5 of 11-22) |

Overlaps: T-c touches `internal/agents` and the kinds; T-e's codex/claude rows touch `agents/{codex,claude}` tests
only. No shared file. T-e1 (launch) and T-c share `launch/launch.go` (the `ps` fold): run T-c first.
The per-package T-e tasks share no files and can run in parallel lanes.
