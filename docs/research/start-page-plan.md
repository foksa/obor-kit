# The start page: gaps and tasks

For the lead. Design: `docs/ui/start-page.md`. Owner decisions: `docs/decisions.md`, 2026-12-12. Read from the code
only: no `launchctl`, `sfltool`, `lsregister`, `install.sh` or `obor serve install` was run for this.

## Recommendation

Build it as three tasks: **A** (obor web runs from the install; Go and `install.sh`) and **B** (the text: README and
`internal/help`) at the same time, then **C** (the API and the page, opus). Four changes to the design:

1. **Cut most of the new data.** Keep one small read, `GET /api/machine` → `{"running": 2, "stopped": ["myapp"]}`.
   Cut `tools`, herdr's `running` and `version` (with the 0.9.5 constant) and `confirmed`. The tool check is wrong on
   exactly the Mac this page is for (§2, §3). Steps 1 and 2 get no state of their own and turn done with step 3.
2. **`obor uninstall` of the last project stops removing obor.web.** Once the installer starts the page, the page
   belongs to the install, not to the last project: `Web.UninstallLast` goes, and a new `obor web uninstall` is the
   removal, named in README's "remove obor" line (§2).
3. **The installer's step uses serve's existing rule:** a loaded `obor.web` is left alone whatever its plist holds;
   only a label launchd does not have is installed. So an upgrade and a re-run change nothing (§2).
4. **Six wrong states in the design are fixed in the specs** (§1, G1 to G6): two wordings, one rule for which page
   `/` shows, one rule for which task step 5 follows, and two sentences in README's steps.

Two things need the owner, through you (§5): cutting the drawn states of steps 1, 2 and 4 runs into the trial default
"the design as drawn", and change 2 alters what `obor uninstall` leaves behind.

## 1. The walk, from the code

### The three facts: all correct

| Fact | Verdict, and where |
| --- | --- |
| 1. Nothing serves the page on a new machine | Correct. `install.sh` never names obor web. Three places install `obor.web`, each with a project's config in hand: `obor init` (`cmd/obor/setup.go:137`), `obor serve install` (`cmd/obor/service.go:138`), and a serve start under launchd when the label is not loaded (`cmd/obor/serve.go:111`, `webAtServeStart`, `cmd/obor/service.go:52`). Two places remove it with the last serve plist: `obor uninstall` (`cmd/obor/uninstall.go:170`) and `obor serve uninstall` (`cmd/obor/service.go:141`). |
| 2. `obor init` starts the lead | Correct: `initFlow.run`, `cmd/obor/setup.go:87`. README still has "After that: `obor lead`" (`README.md:102`). |
| 3. `/api/projects` leaves out stopped projects | Correct: `internal/web/web.go:1004` → `project.Projects` (`internal/project/projects.go:57`). |

One thing fact 1 does not say: **`obor stop` never removes obor.web** (`cmd/obor/sleep.go:522`: only the serve agent
goes). So after `obor stop` of the only project the page is served, and today shows the grey "No obor project known"
sentence about a machine that has one. That is the case `stopped` is for.

### The walk

| Moment | What the code does | What the page shows | Gap |
| --- | --- | --- | --- |
| `install.sh`, Mac with nothing | Needs git and curl before anything (`install.sh:50`). Links `~/.local/bin/obor` and prints a bare `export PATH=…` line when that directory is not on PATH (`install.sh:232`), which is the case on a new Mac. Puts the app in `~/Applications`. With task A: starts `obor.web`. | Not open yet. | **G5** below. If the start fails (an SSH session with no GUI login, a bootstrap error), the click shows a browser error: the installer's one line must name the repair, `obor web install`. |
| The click (`macos/main.c`) | `open http://127.0.0.1:8787/`. | The start page, nothing done. | If another program holds 8787, obor web exits 1 and launchd retries (`cmd/obor/web.go:59`); the click opens that program's page. Not handled; rare; flagged only. |
| Step 1, install herdr and claude | Nothing in obor runs. | With the design's `tools`: `claude not found` after the reader installed it (§2). | Cut `tools`. |
| Step 2, `herdr` | Nothing in obor runs. | With the design: `herdr runs`. | Cut (§3). |
| Step 3, `obor init`: fails before it registers | No project in the list. | `no project yet`: right. | **G5**: `obor: command not found` is the likely first failure, and the page cannot see it. |
| Step 3: registered, serve not up | `project.Register` runs early (`internal/setup/oborinit.go:199`); serve is installed last (`:353`). `/api/projects` has the project with `up: false`. | `myapp is registered, obor init is still running`. | **G1**: wrong after an init that ended with FAIL past the register (lanes, panes, serve install). The page cannot know init runs. |
| Step 3: serve install refreshes `obor.web` | `installWeb` reinstalls when the plist differs (§2): bootout, then bootstrap. The page's server is gone for a few seconds. | Reads fail; `Live` keeps its data (`web/src/lib/live.svelte.ts`), so the states stay with the Stale mark. The build id is the same, so nothing reloads. | Right, if every read of the start page is a `Live`. If the second bootstrap fails, init says FAIL and the page stays stale for good: init's line names the retry, nothing to add. |
| Step 3: the project has an `error` | Any failure of `view.Load`, not only the config. | `myapp: its config does not load`. | **G2**: say what is known. |
| Step 4 | The lead starts in init's pane or a `lead` tab. `/api/view` has `lead` only while serve sees its pane. | `the lead waits for your answer` / `the lead runs`. | Without `confirmed` there is no `answered`: the step turns done with step 5's first task (§3). A first-time `claude` that is not logged in shows its own login in the lead's pane: **G6**. |
| Step 5, the first merge | `/api/tasks` lists every task, newest activity first. The pasted sentence asks for three suggestions, so several tasks are normal. | `T-1 is merged`, the banner. | **G4**: the design does not say which task. |
| `obor uninstall`, last project | Today: `UninstallLast` boots `obor.web` out. | Every read fails; a reload or a click on the app gives a browser error. | **G7**: the state the design set out to remove comes back. Change 2. |
| `obor stop`, only project | `obor.web` stays; `/api/projects` is empty. | Design: the stopped line. | Right with `stopped`. **G3** covers the open page. |

### The gaps and their fixes

- **G1 (C).** Step 3's middle state is `myapp is registered: obor serve is not running yet`, tone info. True during
  init and after a failed one; the step's text already says what to do with a FAIL line.
- **G2 (C).** `myapp: error`, tone bad, the project's `error` text under the command.
- **G3 (C). Which page `/` shows is one pure function**, because the design's "flag set by the first empty answer"
  does not cover a list that becomes empty, a stopped project, or two reads that disagree:
  - `/api/projects` has a project and the page is not in start mode: the list, with no other read (exactly today).
  - `/api/projects` is empty: wait for `/api/machine`, then: `running > 0` → the list on the next projects read (a
    project started between the two reads); `stopped` not empty → the stopped line; else → **start mode**.
  - Start mode holds until the page unmounts. In start mode: a project in the list → the steps follow it; no project
    and `stopped` not empty → the stopped line; else the steps with nothing done.
  - So an open list whose last project is uninstalled turns into the start page, and one whose last project is
    stopped shows the stopped line; `obor start` brings the list back.
- **G4 (C).** Step 5 follows: a merged task if there is one (the lowest id), else a task that needs you, else the
  first open task of the list; dropped tasks are skipped.
- **G5 (B).** One sentence in step 3 of README's steps: when the shell answers `obor: command not found`, the
  installer printed a `PATH` line: add it to `~/.zshrc` and open a new shell.
- **G6 (B).** Step 1 says to run `claude` once and log in. README's Requirements does not say it.
- **G7 (A).** Change 2.
- **G8 (C), smaller than the design.** Only the banner's `All projects` calls `go(href.fleet())`. The sidebar's Fleet
  link and the logo stay plain links: at `#/` they do nothing, as today, so a curious click does not end the steps.
  Your call, not the owner's.

## 2. obor.web with no project

### What the plist gets from `curl | sh`

The installer runs the new verb through `~/.obor/kit/bin/obor`, so `webOf(nil, env)` (`cmd/obor/service.go:32`) builds
it as for any caller:

| Key | Value | Note |
| --- | --- | --- |
| ProgramArguments | `~/.obor/bin/obor from ~/.obor/kit web` | The shim keeps the path it was called by (`bin/obor:10`), so the installer must call `"$kit/bin/obor"`, never `"$new/bin/obor"`: the plist then names the stable link, the same string `obor init` writes later. |
| AssociatedBundleIdentifiers | `dev.foksa.obor.app` | The app is installed earlier in the same run. |
| WorkingDirectory, log | `~`, `~/.obor/web.log` | |
| PATH | The installing shell's, through `pathForPlist` | On a new Mac it has no `~/.local/bin` (the installer has just printed the line that adds it) and no directory of a tool installed afterwards (Homebrew, an npm prefix). |
| Terminal variables | `HERDR_SOCKET_PATH` when the installing shell has it, else none | A nil config means the default terminal, herdr (`cmd/obor/terminal.go:127`). obor web needs none: herdr's socket has a default path (`internal/herdr/socket.go:155`). |

obor web itself needs no project and no kit config: it lists what `projects.json` holds, and `/api/help` reads
`~/.obor/kit/README.md`, the same tag as the binary.

**The PATH is why `tools` is cut.** obor web would look for `claude` in a PATH frozen before `claude` was installed.
Claude Code's own installer puts it in `~/.local/bin`, which is not there. The page would say `claude not found` in
amber to a reader whose terminal runs `claude` fine, until `obor init` refreshes the plist, which is step 3 and
makes step 1 done anyway. No list of extra directories fixes it in general (fnm, nvm, an npm prefix).

### What `obor init` changes later

`installWeb` (`cmd/obor/service.go:85`) reinstalls when the plist is not current, and current ignores the PATH value
(`internal/service/service.go:393`). So:

- Installer typed in Terminal, `obor init` typed in herdr: the plists differ by `HERDR_SOCKET_PATH`, init replaces the
  agent, and the page gets init's PATH and a restart of a few seconds under the open page.
- Installer typed inside herdr: the plists are equal but for PATH, init leaves the agent alone, and obor web keeps the
  installer's PATH. With `tools` cut, nothing on the page depends on it.

Not verified: that herdr exports `HERDR_SOCKET_PATH` in a plain shell pane. It is set in this agent's pane, and the
owner's installed plist carries it. One `env | grep HERDR_` in a fresh herdr shell settles it; either answer is safe.

### Who removes it

Today the page lives from the first `obor init` to the last `obor uninstall`. With the installer starting it, it
lives from the install on, so removing it at the last uninstall would leave a Mac where a click on the app answers
nothing: the owner's decision ("with none, a start page") would not hold in that state.

**Recommended:** `obor uninstall` and `obor serve uninstall` leave `obor.web` alone. `obor web uninstall` (the
existing `Web.Uninstall`) removes it, and README's removal line becomes: run `obor uninstall` in each project and
`obor web uninstall`, then delete the three paths. Somebody who deletes `~/.obor` without it keeps a plist that
launchd retries every ten seconds: the README line is the guard, as it is for the serve agents today.

### An upgrade and a re-run

The verb's rule is `webAtServeStart`'s, without its "serve runs under launchd" condition: launchd has `obor.web`
loaded → nothing, whatever the plist holds; else `Web.Install`. Not `installWeb`'s rule: on the owner's Mac the
installed plist names the checkout (`…/Work/obor-kit`), the installer's would name `~/.obor/kit`, and "reinstall
when it differs" would swap the owner's page for the release's.

- A Mac with projects: `obor.web` is loaded, the verb does nothing. The only restart is today's: obor web follows the
  new binary within 30 s (`cmd/obor/web.go`, `watchBinary`).
- A re-run: the same.
- A Mac whose `obor.web` is not loaded (every project stopped or uninstalled before this release): the installer
  starts it from `~/.obor/kit`. For a self-hosted checkout the next `obor init` or `obor serve install` there
  replaces it, as it replaces any stale plist.

### The checks never reach launchd

- `install.sh` never names `launchctl`: it runs `obor web install`, and every launchctl call goes through
  `service.ExecLaunchctl` (`internal/service/service.go:721`), which finds `launchctl` on PATH.
- `make check-release`: the fixture's release binary is a bash stub (`tests/release/install_test.go`,
  `commitVersionApp`), so no launchctl runs today. That is luck, not a guard: the installs run with the real PATH
  (`installCommand`, `:162`). Task A puts a `launchctl` stub first on PATH for every install the fixture runs, and the
  fixture's cleanup fails the test when its log is not empty.
- `make upgrade-check`: its `launchctl` stub is first on PATH for every command (`tests/upgrade/check_test.go:152`,
  `:192`), a guide step that runs the installer included. The previous release's init has `obor.web` "loaded" in the
  stub, so the verb does nothing there. No change needed.
- Go tests of the verb replace `service.ExecLaunchctl` in process, as serve install's tests do. `HOME` in a temp
  directory is no protection: the label `obor.web` in `gui/<uid>` is the user's real one.

## 3. The new data: keep one item

| Item | Verdict | Why |
| --- | --- | --- |
| 1. obor web runs after an install | Keep | Without it nobody sees the page. |
| 2. `stopped` | Keep, with `running` | Fact 3. `running` (a count) closes the case where the two reads disagree (G3). Both come from one `project.Listed` call. |
| 2. `tools` | Cut | Wrong on a new Mac (§2). git and curl are proved by the installer having run; herdr and claude by `obor init`, which refuses without them and says which. |
| 2. `herdr.version`, "too old", the 0.9.5 constant | Cut | Go has no minimum today; a constant would be a second copy of README's number. |
| 2. `herdr.running` | Cut now | Reliable, but it needs a probe wired from `cmd/obor` into `web.Server` and a 5 s poll, for a tick that says "herdr runs", not "your project is open in a herdr shell". The first one to add back if the page feels dead before step 3: a later task of its own. |
| 3. `confirmed` in `/api/setup` | Cut | It costs a third read per project for one state. Step 4 then shows `the lead is not running` (with `obor lead`), `the lead waits for your answer` or `the lead runs`, and turns done with the first task. |

What steps 1 and 2 look like after the cut is already drawn: the board "1, no machine check", without its sentence
about obor web not being able to check. The count starts at "0 of 5" and moves at step 3.

**`/api/machine` on the tailnet page:** with this shape nothing in it needs hiding. It adds the names of stopped
projects; `/api/projects` already gives every running project's name and root, and a tailnet device has full control
anyway (`cmd/obor/web.go:124`). The rule for anything added later: names, counts and booleans only. Never a path of a
found tool, the PATH value or the home directory: they describe the Mac, not obor.

## 4. The tasks

Order: A and B together, C after B. All three in one release: the app's click without A opens nothing on a new Mac.
No file is in two tasks.

### Task A: obor web runs from the install to `obor web uninstall`

Difficulty: hard (launchd, the installer). No live conformance: it touches no agent start.

**Files:** `cmd/obor/webagent.go` (new), `cmd/obor/main.go`, `cmd/obor/service.go`, `cmd/obor/uninstall.go`,
`internal/service/service.go`, `install.sh`, `tests/release/install_test.go`, and their tests in `cmd/obor` and
`internal/service`. Not `cmd/obor/web.go`, `internal/help` or README.

**Decisions**

1. `obor web install`: launchd has `obor.web` loaded → one line saying so, nothing written, exit 0. Else
   `webOf(nil, env).Install`: its `INSTALLED` line, then `obor web: http://127.0.0.1:8787/ (the obor app opens it)`.
   One function holds the rule, and `webAtServeStart` calls it too.
2. `obor web uninstall`: `Web.Uninstall`.
3. `main.go` dispatches both before `webCmd`, and `commands["web"]` lists them so `obor has web install` answers.
4. `install.sh`, darwin only, after the link at `:232` and the pruning, before the last line:
   `OBOR_NO_SELF_HOST=1 "$kit/bin/obor" has web install`, then `… web install`, its output passed on. A release
   without the verb: skipped silently. A failure: one line, `obor: obor web is not started: run obor web install`, and
   the install still exits 0. No `launchctl` in the script.
5. `obor uninstall` and `obor serve uninstall` no longer touch `obor.web`; uninstall's dry-run line loses its
   "(obor.web with the machine's last serve agent)".
6. Off darwin the verbs print that launchd is not there and `obor web` runs by hand; exit 0.

**Tests**

- Rule, one table, 3 rows, on the launchctl fake in `cmd/obor/service_test.go`: loaded with another plist → no
  bootstrap, the plist's bytes unchanged; not loaded, no plist → one bootstrap, the plist names the kit as given and
  no project; not loaded, a plist there → rewritten and bootstrapped.
- `webAtServeStart`: its rows that repeat the rule go; one row stays for "only when serve runs under launchd".
- CLI: one row each for `obor web install` and `obor web uninstall` (the wiring, `ExecLaunchctl` replaced), and two
  rows in `TestHas` (`cmd/obor/main_test.go:157`).
- Changed: `TestServeDownRemovesTheWebAgentWithTheLastServe` (`cmd/obor/uninstall_test.go:69`) becomes "obor.web
  stays". I found no test of `obor serve uninstall` removing the web agent: one CLI row that `obor.web` stays.
- `tests/release/install_test.go`: the fixture's stub binary answers `has web install` (a fixture flag) and logs
  `web install` with its `OBOR_PLUGIN_ROOT`; the `launchctl` guard stub of §2. One table, 3 rows: a first install
  calls it once, after `~/.obor/kit` and `~/.local/bin/obor` exist, with the root `~/.obor/kit`; a release without
  the verb is not called and installs; the verb exiting 1 leaves exit 0 and the one line. The existing off-darwin test
  asserts no call.

**Deletes:** `Web.UninstallLast`, `ServePlists`, `TestWebUninstallLast` (`internal/service/service_test.go:685`),
the web block of `serveDown` (`cmd/obor/uninstall.go:169`) and of serve uninstall (`cmd/obor/service.go:139`).

**For you, not the worker:** `docs/design.md`'s launchd section (who installs and who removes `obor.web`), the
release notes line that the last `obor uninstall` keeps the page, and the UPGRADE guide: no step.

### Task B: the text

Difficulty: simple. Can merge before or after A.

**Files:** `README.md`, `internal/help/help.go`, `internal/help/help_test.go`, and `internal/web/help_test.go` only
where its expected section list changes.

**Decisions**

1. README "First steps", between "Install" and "Set up a project": the design's draft, with G5 in step 3, G6 in
   step 1, and step 3 naming `obor uninstall` as it does.
2. README "Requirements": the second bullet loses its remark on pi's live check (the opening has it).
3. README "Install": the install starts obor web on macOS, and `obor web install` starts it when it did not; the
   removal line gains `obor web uninstall`.
4. README "Set up a project": init starts the lead; the "After that" block becomes the line that brings a lead back.
5. `help.SectionNames`: First steps, Requirements, Install, Set up a project. `help.Intro(readme)`: the first
   paragraph under the title.
6. The `web` row's usage and description gain the two verbs. A's usage errors print this row.

**Tests**

- `Sections`' existing table: the two new names (changed).
- New, 1 test on the tree's README: "First steps" has exactly the five `###` headings, in order, and every fenced
  block in it is `sh` or `text`.
- New, 1 table for `Intro`, 3 rows: the paragraph; a README with no title; a title followed by a heading.
- `internal/web/help_test.go`: its fixture README and expected list follow (changed, none added).

**Deletes:** README's "After that: `obor lead`" block as a step; the pi remark in Requirements.

### Task C: the API and the page (opus)

Difficulty: hard. After B.

**Files:** `internal/web/web.go`, `internal/web/*_test.go`, `internal/web/dist`, and under `web/`:
`src/client/types.ts`, `src/client/api.ts`, `src/lib/start.ts` and its test (new), `src/ui/Command.svelte` (new),
`src/ui/Steps.svelte` (new), `src/pages/Start.svelte` (new), `src/pages/Fleet.svelte`, `src/App.svelte`,
`src/ui/HelpView.svelte`, `src/pages/Help.svelte`, the 44 px icon, `e2e/`.

**Decisions**

1. `GET /api/machine` → `{running, stopped}` from one `project.Listed` call, read only; `Server` gets a `Listed`
   field for tests, as it has `Projects`.
2. `/api/help` gains `intro` (`help.Intro`).
3. `fleetMode` is G3's function; Fleet reads `/api/machine` only while `/api/projects` is empty, so a Mac with
   projects makes no new request.
4. `stepStates(project, view, tasks)` is the design's states table with these changes: steps 1 and 2 have no state
   and are done when step 3 is; G1 and G2's wordings; step 4 without `no lead yet` before a project and without
   `answered`; G4 for step 5. States are a pure function of the current reads: nothing is remembered.
5. `stepsOf(section)` as designed; step 1's text is the Requirements section's body in place of the link line.
6. Every read of Start is a `Live`: the project's view and tasks once a project is followed. No poll of
   `/api/machine` from Start.
7. G8: `All projects` calls `go(href.fleet())`; the Fleet link and logo are untouched.
8. The rest as designed: `Command.svelte` with the select-the-text fallback, Help's "First steps" without states,
   "none yet" in the empty Projects group, `aria-live`, 44 px Copy under 860 px, no new token.

**Tests**

- Go: 1 table for `/api/machine`, 4 rows (no project; one running; one stopped; a stale entry counts as none);
  `intro` asserted in the existing help test; `Machine` added to `types_test.go`'s `goStructs`.
- Vitest, 3 tables in `start.test.ts`: `stepsOf` (5 rows: the five steps; an `sh` block is a command and a `text`
  block a text to paste; step 5 keeps its numbered list as text; Requirements replaces the link; a section with no
  `###` gives no steps), `stepStates` (one row per state of the table, about 12), `fleetMode` (6 rows: G3's cases).
- e2e, 2 rows, with `page.route` answering `/api/projects` and `/api/machine` (the scripted backend's project list is
  shared by every test, so it is never empty): the steps show at `/`, stay when a project appears, and `All projects`
  shows the list; at 390 px nothing scrolls sideways.
- `make web`, so `TestDistFresh` holds.

**Deletes:** Fleet's grey sentence (`web/src/pages/Fleet.svelte:56`).

## 5. For the owner, through you

1. **Trial default "the design as drawn" is in the way of the cuts: keep or drop?** Dropping it for steps 1, 2 and 4
   removes the drawn states `herdr and claude not found`, `herdr runs` and `answered`. Recommendation: drop. Keeping
   `tools` as drawn means a wrong amber state on a new Mac.
2. **`obor uninstall` of the last project leaves obor web running; `obor web uninstall` removes it.** Recommendation:
   yes. Otherwise the click on the app opens nothing after the last uninstall.

## Not verified

- Whether macOS shows its background-item notice when the installer bootstraps the agent, and that a bootstrap from
  `curl | sh` in Terminal succeeds: nothing was run. The first install on a real Mac is the test; the installer's
  failure line is the fallback.
- `HERDR_SOCKET_PATH` in a plain herdr shell pane (§2).
