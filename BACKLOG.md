# Backlog

The lead appends; nobody else writes here. Triaged 2026-10-28 after v0.12.0 (DD-v0.12 C4): items about deleted
mechanisms (heartbeat, queue, `obor tell`, inbox, the mod, `obor watch`/`merge`/`ack`/`owner`, handoff, lanes state
files, bash, keep_warm, multi-lead) were closed by their deletion and removed; history is in git
(`git show 449b79e:BACKLOG.md`).

## Handoff (lead; rewrite at each handoff)
Read `docs/observations.md` first (patterns from past sessions: where we went in circles, the load tax, traps).
State, 2026-12-24 12:10. **v0.67.0 is shipped and installed** (the owner's `! make ship`, 12:05). Nothing is in flight, code may merge again; RV-463 to RV-466 are closed; the nightly
by hand is GREEN on a4bdd3b. Contract of `obor show`: `docs/design.md` "Shown", look `docs/ui/shown.md`, reasons `docs/research/obor-show-advice.md`.
- **To see live (v0.66.0's, asked of the owner 12-23):** on the iPad's Home Screen obor web's Terminal in Full screen (is the toolbar sharp), an
  `obor show` link tapped on the phone, a tunnel-game dispatch to a lane with no pane in rex (a pane at once, T-2370), and the lead's line at
  the first real permission of a subagent (T-2378). Ask the owner how the first three went.
- **In v0.67.0:** serve and `obor restart` place a missing role pane themselves (T-2382, T-2383, RV-463 closed; asked through usage-window-starter 12-24).
  Seen working on a real throwaway Rex server with stub agents: rows RX-P1..P6 all pass (T-2388), and fail on a build without the fix. To see live: a real
  agent opening in such a pane, and a page of several images on the phone.
- **Also in v0.67.0:** the agents' line says when to use `obor show` and that the lead gives the owner the link (T-2384), and several
  images go on one page, view only (T-2385; RV-464 closed; tried by the lead at 390 and 1440 px with city-defender's four title screens and mixed shapes).
- `qexg` in this project's shown list is T-2356's leftover, a copy of `/etc/hosts`; it may be deleted.
- **Merged for the next release: `obor mcp --desktop`** (T-2393, T-2395..T-2397, RV-467 closed; owner 12-25), five tools for Claude's desktop app. Tried by the lead over stdio in the app's bare
  environment: every read, every refusal, a line to its own lead, the refusal of a serve on v0.67.0. **Tried by the owner in the real app 12-26** with the dev build's entry; after the ship the entry's command changes to `~/.obor/bin/obor`.
- **Merged for the next release (86f7bdf, looked at by the lead):** the sidebar's dot says working while anything works, the waiting badge and the lane count beside it (T-2394, owner 12-25).
- **Merged for the next release: a session's scratch folder goes with it** (T-2398, T-2399, T-2400; RV-468). The folder is renamed at once and emptied by a detached process, so its size holds nothing up.
  **Seen live 12-26 11:12** (ob-int: its record carried `scratch`, the folder is gone). The two tries before failed because Claude's marketplace `obor-kit-dev` pointed at `../obor-kit-wt/L-01`; it points at this checkout since 12-26 (owner: yes;
  `~/.claude/settings.json`, `~/.claude/plugins/known_marketplaces.json`, each with a `.bak-2026-12-26` beside it; what had set it is unknown). A session started before the change leaves its folder.
- **Merged for the next release (12-26): Shown can be cleared** (T-2401, T-2402, RV-469 closed with no finding; both tried by the lead by hand on throwaway projects).
  A shown page whose temporary original can never be removed stays and the nightly says so each night: if it
  happens, let the 30-day removal drop the page anyway.
- **v0.68.0 is shipped and installed** (the owner, 12-26 13:15); code may merge again. Open: the owner changes the desktop app's entry to `~/.obor/bin/obor`. slingshot-game's old scratch folders of merged tasks are deleted (12-26, the owner's yes).
- **v0.69.2 is built and held (12-30 08:43), waiting for the owner's `! make ship`:** `reviews.hard_tasks` and `reviews.due_after` (T-2420, RV-477 closed with no finding; smoke T-2421). Until it is shipped only docs may merge. slingshot-game waits for it and sets the keys itself after the ship.
- **v0.69.1 is shipped and installed** (the owner, 12-28 11:26); code may merge again. It carries `obor show` only for what the owner has to see (T-2414) and OpenCode workers that wait for their subagents (T-2416..T-2418; RV-474, RV-475 closed, RV-476 closed with one accepted finding). slingshot-game tries it with 32 alike jobs.
- **v0.69.0 is shipped and installed** (the owner, 12-27 14:04); code may merge again. RV-472 and RV-473 closed; the full check at 5ae053e green, its two non-gating reds (web e2e, Linux) fixed (T-2410..T-2412) and green again by hand. It carries, beside `obor events --follow` surviving a locked store: a click on a shown image opens it large (T-2407, tried by the lead in Chrome and in WebKit and Chromium phone profiles, not on a real phone), one screen read per dialog (T-2406, T-2409, RV-472 closed), agy's "always allow" holds (T-2404, RV-470 closed), and a project with no agent for 24 h goes to sleep by itself (T-2405, RV-471 closed;
  tried by the lead under launchd on a throwaway project: asleep 90 s after serve's start with a backdated count, `obor start` woke it with a new count. Not tried on Linux). The owner wants both
  in the next release, no v0.68.1. tunnel-game and usage-window-starter are stopped and freed (12-26, the owner's yes).
- **Full check by hand 12-26 12:36: GREEN** on the code of v0.68.0; the two non-gating reds of the night before (pi's PI-L6 at pi 1.12.0's first start, web e2e `hostile.spec.ts:148`) passed.
- **The owner is thinking about it (12-25), do not build:** a reply path from a lead to the desktop app. The lead's proposal: a mailbox, the lead answers with one command, obor
  keeps the reply, Claude reads it when the owner asks; no notification at first. Without it a lead answers in its own chat only.
- **Next release: the removal of the hook kinds' screen rules** (`docs/research/v0.66.0-fix-plan.md` lists what it must handle; Claude's
  permission rule stays, T-2378). Before it: capture `blocked`/`idle`/`working` around a permission on hc and Rex (RV-460), and a dialog in a
  turn's first quarter second, whose wait a late `working` could end (T-2377's report). A3 is dropped: a Codex subagent raises no turn
  event (P6). With it: the page using serve's lane table (Concerns).
- **Done since the first build:** the nightly's Codex failures were faults of the live rows, the notes' claims hold (T-2346); T-2347,
  T-2348 (test only); OpenCode's live tier could never be recorded green (T-2349). The nightly by hand is green on 79cb60a, all five
  live tiers are recorded at the installed versions, RV-452 is closed.
- **What v0.65.0 carries** (decisions 12-19..12-22 in `docs/decisions.md`): waits on the owner from the agent tools' own hooks for all
  five kinds (plan `docs/research/dialog-waits-by-hook.md` with probes P1-P5; serve's record T-2330/T-2338; Claude T-2331, OpenCode
  T-2332, agy T-2333, pi T-2334, Codex T-2336; the terminal's `working` always wins, no exception, T-2342); Codex's guard and lead
  lines by hook (T-2341, probe `docs/research/codex-guard-by-hook.md`; tty sessions off); only the lead pushes to the phone (T-2328,
  T-2335 for the live tests); fewer lead lines (T-2320 tool updates tested by the nightly, `obor status` lists `untested:`; T-2321 the
  owner-wait has no 12 h end, needs-you repeats twice); tool-update fixes (Claude 2.1.355 dialogs T-2324, pi 1.11.0 paths T-2318,
  agy 1.6.2 question T-2329, OpenCode 2.6.6 T-2313/T-2314/T-2316); cmd/obor's git budget back under its cap (557/645: T-2317,
  T-2319, T-2322, T-2323).
- **Next steps, in order:**
  1. The live checks above, then the two captures and the screen rules' removal (D3).
  2. The trial defaults to put to the owner after some use, each keep or drop: the plugin system's (12-18); fewer lines (T-2320,
     T-2321, 12-22); waits by hook D2, D3, D5, D6 and Codex's hook trust by hash (12-22).
- **Practice from this session:**
  - Owner 12-21: the chat got hard to follow. One line per `[obor]` notice; when the owner returns, open with "where we stand".
  - A deferral written only in `docs/decisions.md` ("deferred to BACKLOG") gets lost: write the BACKLOG line in the same commit
    (Codex hooks was lost from 12-06 to 12-22).
  - Before building on a rule, ask whether it applies: the 3-day retention was stretched to wait texts by the advisor's plan; the
    owner said no (T-2340 dropped after two sendbacks).
  - The lead runs one plain `go test` only (a hook denies `-count` > 1). Measure git calls with a counting wrapper (`writeGitWrapper`'s
    form) around one `go test -count=1 -tags integration`, `TMPDIR` short under /tmp.
  - Docs tasks: `Model: gemini:high`. Live probes in agent panes: `--model opus:high`. A `--model` dispatch with no free lane fails;
    a plain dispatch queues.
- **Later, the owner's:** moving herdr's projects to hc or Rex; a notification channel as a plugin sort; the settings trial (v0.60);
  phone image paste; `obor doctor`; the Docs page's shape. After the owner has opened obor web from the phone through the
  `tailscale serve` rule: delete `obor web --listen` on a Tailscale address.
- **Ask the owner first:** agents and their credentials in the Linux guest. Rex's server licence: none found online.
- **Disk:** another `needs-you disk` → `make -s trim-go-cache` and stale `container image list` tags, and tell the owner. The large ones on 12-25: Claude's scratch folders (T-2398 ends their growth; ask before
  deleting, leave out live and lead sessions' folders), the stopped `buildkit` builder (`container builder delete`, 9 GB, the next Linux image build starts cold), `dist/`'s files of published releases (1.9 GB, still there;
  keep 0.48.1, it has no GitHub release), swap (a restart of the Mac).
- Unchanged: never probe launchd/sfltool; cleanup list B open (B11 decided: reset); foksa.dev post with foksa-dev's lead.

## Owner decisions pending
- **Accepted for now (T-2416's report):** `obor interrupt` stops an OpenCode worker, not its subagents; their activity can then end the "interrupted" needs-you unanswered. A subagent's single model call over 10 minutes can still read as stalled. Decide when either is met.
- (12-22, T-2346) **Codex 0.177.1 leaves out skill descriptions** (`omit_skill_descriptions`, on by default): its agents see a skill's
  name and path only. `-c features.omit_skill_descriptions=false` in obor's Codex start brings them back, for every start. The lead's
  recommendation: leave it for v0.65.0 (`AGENTS.md` names the two skills workers need); decide when a project relies on a description.
## Cleanup candidates (owner 12-08: "keep all for now")
From `docs/research/cleanup-verdict.md` section 2 (who uses each, what removing deletes, fable's recommendation). Revisit
with the owner; nothing is removed until he says so.
- B1 `merge.workflow` key (one legal value, no user; ~25 lines). B2 per-kind `job_note` key (validate already points to
  AGENTS.md; ~15). B3 `gemini_advisor` role + `hydrogen` model (last 11-25 / 12-05). B9 integration verbs
  `agents.roles.<r>.verbs`: **stays** (owner 12-09: the first mod uses the plugin door). Fable (12-08): remove, one config task.
- B4 pi kind: **stays** (owner 12-09: kinds stay).
- B6 `obor drive`/`land`/`tell-lead`: **stays** (owner 12-09).
- B5 `obor answer` (no CLI use; ~1.1k lines). Fable: remove.
- B7 the History tab's prompt box (7 uses, none since the Terminal; ~300). B8 `/attention` (no caller;
  `/api/v1/meta` has one since T-2142, `obor web open`; ~200). Fable: remove, one page-and-routes task.
- B11 the nightly's `check_budget` time caps: **owner 12-13: reset** (T-2212), not dropped.
- A4 (held with them): the installer's legacy `~/.obor/kit` directory branch and the shim's `obor-kind-*` skips; first
  delete the four `~/.obor/bin/obor-kind-{agy,opencode}-0.4{4.1,5.0}-darwin-arm64` (13 MB), which needs the owner's OK.

## Concerns (12-09)
- (12-24, T-2388) After Rex restarts, a restore that meets an agent already started by a brief writes `FAIL <agent> is working` to restore.log: harmless, reads as
  a fault. Word it as a skip with the next change in `internal/launch`'s restore.
- (12-23) **obor web and serve both read every lane's git state:** the page runs `git status` per lane at each refresh, serve keeps the same table
  (`internal/app/lanescan.go`). On a loaded Mac both compete with the work. After T-2374: let the page take serve's table while serve is up, and
  drop its own read there (one source, fewer git runs).
- (12-13, trial default: leave it) **macOS names obor for what serve's commands do:** since obor is signed, a gate,
  nightly job or git hook that changes an app shows "obor was prevented from modifying apps" (seen 12-13 02:14: the
  web test's Chrome updater; T-2152 moved our tests to Playwright's Chromium). Fix if a user sees it:
  `docs/research/macos-responsibility.md` option A (serve's `run.Execute` and git runner start the child disclaimed,
  a private libSystem call), after the owner's §5.1 trial. Terminal apps keep the blame on purpose.
- (12-09, fixed in v0.53.0: T-2050 claim release, T-2055/T-2065 claim sweep, guard requires `--standalone`) opencode's
  background service resumed dropped workers; service.json `disabled: true` stays on this Mac (trial default).

- (12-09 late) **The prune covers only registered projects:** `projects.json` lists 6 projects. Ten other obor projects
  (tunnel-game, foksa-dev, codex-image-tool, …; the projects.json registry never listed them) kept 127 Codex
  reviewer threads. The lead deleted them by hand with `codex delete` (owner OK), plus all 279 of Codex's own
  "Guardian review" threads. Fix: the prune finds `<root>-wt/<lane|role>` cwds whose `<root>/.obor/config.json`
  exists, or serve's first start in each project. Also: `codex delete` says "failed to delete session" for a thread
  the Codex Desktop app holds open (`thread/resume` in logs_2), which is a third meaning beside "already gone".

## Later candidates
- (RV-477 design concern, 12-30) `internal/spec/spec.go`: `OnMerge` and `HardOnMerge` are stored beside the parsed fields they derive from (`Review`, `Level`, `FixesOK`) and read the lines a second time: one predicate over the parsed fields. Take with the next change there.
- (12-22, T-2349) Flake, once, with two live sessions on the machine: `OP-L3` opencode, 2048 and 8192 bytes "not whole", 16384 whole; it
  passed on the next three runs. A second failure → a task.
- (12-22, T-2346) Codex lists `request_user_input` in Default mode too and refuses the call: serve then holds an open wait with no
  dialog on screen, probably until the turn ends (not checked: does Codex send a PostToolUse for it?). Low impact while the pane reads
  `working`. Check it when the hook kinds' screen rules go (D3).
- (12-22, T-2348) A spec that asks a worker for a `-race` run cannot have it: the guard denies `-race` for every role. Specs name the
  nightly's race line as the proof.
- (v0.64.0 fix plan, section 2 "Waits", `docs/research/v0.64.0-fix-plan.md`; take with the second plugin or the next change there):
  - exit code 78, reserved in API 1: give it the meaning "do not restart, show my last line", for a refused token (V44);
  - more event steps, a run at a time, `SSH_AUTH_SOCK` and proxy variables for plugins (V50); the store id on `joined` is below;
  - `fullCommit` (`cmd/obor/plugin_source.go`) copies `validCommit` (`internal/plugins/list.go`): one exported helper (V53);
  - a click target for a plugin's note (V48); a line for plugins in `obor status`;
  - the notifier's feed and sends in two loops (`docs/accepted.md`, RV-377).
- (12-22) `docs/accepted.md`'s sweep is done: the lines found fixed or gone are deleted. The list's cheap fixes in
  `docs/research/accepted-sweep-v0.64.md` stay candidates; none is taken now, as each adds code for an unlikely case.
- **(12-20) opencode 2.6.6 (was 2.2.0): one task, before the next wave relies on it.** `make conformance KIND=opencode TIER=live TURN=1
  CONF_OPENCODE_MODEL=opencode-go/deepseek-v4.1-flash`: 19 pass, 3 fail, 14 warn, the same 3 in three runs. Start, stop, interrupt,
  owner prompts, the permission dialog, hooks and `job_next` work. What to change:
  - Replies and tool results are now rows of `session_part` (columns `session_id`, `message_id`, `type`, `data`); `session_message` keeps the
    user's text. Seen with a read-only watcher during a run: the `job_next` result and the skill's description are there, so OC-L6 and
    OC-L9 fail on the reader (`opencodeParts`, `tests/conformance/live_opencode.go`), not on opencode. `opencodeBytes`
    (`kinds/opencode/kind/sessions.go`) sums `session_message` and `part` only, so a new session's size is too small.
  - H-L14's two plain starts: the short first turn seems to end before herdr reports `working`, so the probe's premise fails; obor's own
    first-prompt start returned ok. Give the probe a longer first turn and see whether it passes.
  - 13 tools without a row (denied to obor's agents as unguarded): `generate_image`, `generate_video`, `classify`,
    `opencode_list_mcp_events`, `automation_{create,update,list,pause,resume,delete}`, `opencode_session_{create,prompt,interrupt}`.
  - A live row that a call inside `execute` (Code Mode) reaches the guard. Read in 2.6.6's binary, not run: inner calls trigger
    `execute.before` with `codemode: true`. Its durable and background scripts are new: check that a resumed one is judged too.
  pi 1.10.0: 17 pass, 0 fail (the first start writes `lastChangelogVersion` to `~/.pi/agent/settings.json`, so PI-L6 fails once per update).
- (12-22) A note's click focuses the agent's herdr pane only when the host app is recorded (`.obor/state/terminal-app`, written
  when `obor lead`/`obor serve` start inside a herdr pane); since serve runs under launchd nothing records it, so a click opens the web
  page (T-2345). If the owner wants clicks to bring herdr forward: record the app another way (the owner's setting, or the app that
  holds herdr's client).
- (RV-442 design concern) opencode's media jobs run in the background and may write several files the host names (a changed
  extension, a `-1` name), while the guard checks the one `path` asked for before the job starts. If it matters: check every
  real destination, or refuse what cannot be known.
- (RV-415 design concern) serve's status gives an agent's blocked wait as an age; every client converts it with its own
  clock. An absolute observation time at the status boundary would remove that; take it with the next status/view change.
- (DD-v0.56.0 opus design note) serve does not know a release is held: a non-docs merge during a hold costs a rebuild,
  a new signature and notarization. Cheap: the hold line prints the window; real: serve holds non-docs merges while
  `<git dir>/obor-release-*/obor-built` exists. Weigh after two signed releases.
- (RV-393 accepted rest) `scripts/release-lib.sh`: move `build_done`'s notes/guide check into `main_neutral` (one place, version-derived paths; closes the interrupted-tag gap and deletes the duplicate). Take with the next change there.
- **After v0.55, once the owner's Apple Developer account is active (owner 12-11):** Developer ID signing and
  notarization of the darwin binaries in `make release`/`make ship` (secrets stay the owner's), and each launchd plist
  starting the signed Go binary instead of the bash shim (a script carries no signature: Gemini's Phase 2A,
  `docs/research/macos-background-banners-gemini.md`). Plan with the advisor first. Then judge the banners and rows; the
  one-supervisor entry (Phase 1) only if still needed. Rejected (owner): a per-project launcher copy.
- (RV-382 verify design note) `internal/config/json.go`: the generic recursive `merge` now duplicates `mergeAt`'s object
  merge (role rows go through the string-is-model rule at the row boundary); fold the common loop when either is next touched.
- (DD-v0.54.0 agy F5, plan M10) `agents.ResetIn`'s dated form reads no time zone, takes any word's first three letters
  as a month, and not `<date> at <time>`; a yearless date just past rolls a year. No kit kind prints these. Take it
  (3-25 lines; cheap part: `(?: at)?` and a whole-word month) when a kind's real message shows one.
- (v0.54.0 plan concern) the feed's project identity is a name (M1, M6, M7, rename): put a store id on the `joined`
  line before the feed's contract is versioned.
- Move `mods/needs-you-telegram/` to its own repo (owner 12-09, trial default) once the feed contract is documented and
  versioned: the machine-wide feed is in (T-2071, T-2074, T-2076: `--all`, `--after end|<name>=<seq>`, lines
  `joined`/`caught_up`/`left`; RV-378); left: release it, then version the contract.
- (RV-377 design concern) `agent.waiting`/`agent.waiting.ended` add two `msg` facts per wait, kept forever like every
  `msg` fact (`docs/research/event-log-pruning.md:115-116`). Remeasure log growth after a few weeks of real waits; if
  material, a paired-wait prune that keeps open waits and the feed cursor safe.
- (v0.53.0 release plan, take with the next change to each file):
  - `kinds/claude/kind/sessions.go:107-109`: the gone-scratchpad branch never classifies (M8): make it work or
    delete it.
  - `tests/conformance/live_dialogs.go:177`, `:205`: stop the agents before `cleanupSessions` (M17).
  - `internal/app/roleworktree.go:19-20`: the comment on the integrator's candidate checkout (M11).
  - opus design note: sessions recorded under an agent the config no longer names (about 25 in obor-kit) are removed
    by neither serve nor prune; a third prune class would close it, about 20 lines, if an adopter renames agents.
  - opus design note: `"disabled": true` in OpenCode's `service.json`, written at setup with the owner's consent,
    would make the `--standalone` rule unnecessary for most commands. Decide after this release.
- (12-09) VACUUM `~/.local/share/opencode/opencode.db` (984 MB, mostly freed pages after the prune) when no opencode
  process runs on the Mac (other projects' lanes too): checkpoint, back up, VACUUM, integrity_check. Codex's
  thread history done 12-09 (781 → 268 MB; backup in the lead's scratchpad until the next Codex review runs).
- (RV-375 verify note) `underDir` in `kinds/pi/kind/kind.go` duplicates the containment/symlink check of
  `RemovePaths`/`under` (`internal/agents/deletesession.go`): one helper; take with the next change there.
- (owner 12-15, `docs/research/worktree-disk.md` B) **node_modules clone in lanes.setup**: sent to foksa-dev and
  city-defender (city queued) 12-15. litrpg-site, tunnel-game, multiply-game are stopped: send the same change to their
  lead when the owner starts one, before its lanes are re-added; foksa-dev's tested form is the model (its 87d76bb: clone,
  `npm install --prefer-offline`, touch `node_modules/.package-lock.json`; ready compares the lockfile with it). foksa-dev and city-defender done 12-15.
- (owner 12-08) **The Docs page stays** (an easy way to read AGENTS.md and the like) but is "a mess of files": the owner
  wants it to become a structured source of knowledge, or part of the workflow, rather than a set of pages. The owner works out
  the shape while using obor in other projects; nothing to build until the owner brings it.
- (verdict 12-08 R1, optional) Rex's stream resends the whole scrollback 4×/s (`internal/rex/attach.go:53-54`): cut
  the vt read to the block's rows (`shellpane.CutVT`), 5-10 lines. Take it when the owner opens Rex agents in the web.
- (T-1980, 12-07) herdr's mouse mode is a guess (a pane with no scrollback) shared by clicks and the wheel: a
  non-fullscreen Claude whose output fits one screen gets SGR bytes typed as text on a click. herdr keeps a per-pane
  `InputState` (mouse mode, bracketed paste, focus reporting) but its socket API (protocol 22) exposes none of it:
  no herdr upstream asks (owner 12-08: herdr gets security updates only); the control session is the only way out (`docs/research/herdr-input-modes.md`). Also not passed: hover moves
  with no button (mode 1003), OSC 52 to the browser clipboard (ghostty-web 0.4 lacks it; on the Mac the clipboard
  gets Claude's copy anyway), keys obor has no name for (F-keys, Ctrl/Alt+arrow) are dropped by `strokes`.
- (T-1980, owner to decide) An image copied on the phone cannot reach Claude by Ctrl+V (it reads the Mac's
  clipboard): it needs an upload (the paste event's file → obor web → the Mac's clipboard or a path typed in).
- Terminal view: a burst of output while the view connects can show a few lines twice in the scrollback (RV-358;
  text matching cannot fix it, T-1967 reverted by T-1968). Fix needs a history+screen snapshot with a continuation from
  the terminal (herdr pane.read and observe at one boundary).
- Lanes keep a stale `web/node_modules` after a web dependency change (ghostty-web, 12-07: T-1951 could not build
  dist until it ran `make web`). obor-kit has no `lanes.setup`/`lanes.ready`; a ready check such as `cd web && npm ls
  --depth=0` with setup `npm ci` would refresh a lane at dispatch.
- herdr: a project workspace obor creates keeps herdr's empty first tab ("1", a bare shell) beside the lead tab (seen on tunnel-game 12-07); obor should reuse or close it.
- (T-1923 worker) Each live action-probe set commits ~35 captures per kind and terminal (~104 from T-1923): keep only
  the captures a test reads.
- (DD-architecture verify 2, not scheduled) `Pane.Agent` → `Pane.Kind` rename (wide) and the remaining `Start` names (`agents.Start`, `port.AgentStart`, `port.Started` → `KindStart`/`TerminalStart`): take with the next task that rewrites those types. Spec rule for the next merge of two flows: list the texts that differ AND the refusals one side has and the other lacks.
- (herdr restore, RV-225 design note) A live probe in a throwaway named herdr session with resume on and several staggered panes, covering serve's replacement end to end (the recorded probe covers one bare resume): makes the 60 s settle boundary testable against herdr upgrades.
- **A run pane, `obor run <name> [--after T-xx] -- <cmd>`** (needs a new verb: `obor run <name>` already runs `commands.<name>`) (axis-alies proposal 11-10; owner: parked, feels like feature creep). Serve places a run pane (`TerminalSetup.Place`, like role panes), a wrapper tees a log, writes the rc file and reports the end (one line + owner notice, the last output line); `obor status` lists it (no idle line); `--after` via watches; `--rm`. Survives lead handoffs and works for every agent kind. Sandbox: serve runs outside Codex's sandbox, so accept it from the lead (and the owner's shell) only; named config commands for roles only by decision. Build when a long run's result is lost to a lead handoff/restart, or a non-Claude lead needs one. Until then: the agent's own background run + `obor idle "<job> running"`.
- **Per-role skills** (decisions 11-10: config `agents.roles.<role>.skills`, skills unchanged; ~150-250 lines on top of T-1201's start input; OpenCode's global `permissions` deny unverified: probe first). Build when the first project has role-specific skills (e.g. the owner's 3D game) or a role pulls another role's skill.
- **Un-defer `job_next`** (chatter census proposal 2, `git show v0.44.0:docs/research/chatter-census.md`; advisor 11-07 docs/research/job-in-first-prompt-advice.md: no job-in-prompt; T-959/T-960/T-941 did the kind-neutral parts). Left: `alwaysLoad: true` on obor's MCP entry, Claude-only, so parked under the owner's agent-neutral rule (11-07); revisit if another kind gets the same deferral.
- **Log snapshot at upgrade** (parked 11-05, docs/research/log-snapshot.md): build when compat branches pass ~300
  prod lines or a record-shape change needs it.
- (DD-v0.14 U3/U6/S4) The difficulty level names and the Go-only load-run rules are built into the kit. Owner 11-30
  (four adopters): keep them in the kit; revisit when an adopter asks to change them.
- `obor doctor`: hooks loaded + kit version per pane (stale panes hid guard bugs twice).
- Per-project kit pin (rollout lesson v0.6.0): moving `obor-kit-stable` upgrades every adopter's CLI at once while
  hooks follow per pane restart; a breaking release needs an opt-in pin or code that handles old state.

## Open
- (12-28) Now and then a task's merge is followed by an empty commit with the same message (T-2420 cf38645, T-2411 9f353f1, T-2405, T-2384, T-2361, T-2352): the content is right, `T-xx merged <sha>` names the empty one. Cosmetic. Likely the squash made again over a base that has it (`internal/checks/gitio.go`, `--allow-empty`); not looked into.
- (12-28) `TestSocketWatchScroll` (internal/herdr) failed once on Linux in the full check of 7979b4d ("no scroll within 5 s"), green on the rerun; package unchanged since T-2304. A second time: find the cause.
- Lanes made before a `web/package-lock.json` change run with stale `node_modules` (no install in a lane): refresh
  lanes (`npm ci`) when the lockfile changes.
- (T-1904, 12-06) `docs/ui/agent-control.md` still describes the dropped S1 case and lacks the advice's G1-G5
  sentences: designer pass with the next console design change.
- (lead 12-02, live conformance after T-1712, OpenCode v2.2.0) H-L14's raw-argv probe sees opencode idle after its first-prompt start (obor's own start of it works and works the prompt; check whether the probe's argv form is stale for 2.2.0). OC-L7's tools got rows in T-1767; its `browser_` prefix would also deny a connected MCP server named `browser` (RV-316, constructed: none configured).
- (v0.49.x advice leftovers, conditional) sol 5 (a late refusal hides a newer inbox copy) with RV-299 #1's inbox ownership contract, if a lost inbox is seen or agy is back; the owner's phone check of the owner-wait (`obor idle --owner`).
- (owner 11-25) **Rex trial works** on v0.47.0 (owner's first project on `project.terminal: "rex"`). Rex stays experimental (live tier non-gating); bring field issues as fix tasks. Watch on each Rex update: API revision (REX-R1 warn), the bundle path, and the stream-seq concern (Concerns).
- (lead 12-01, nit for the next review's note) T-1701 prefixes another project's line twice: `[obor] [obor axis-alies] …`; a line starting with `[obor ` already counts as serve's (`personTyped`), so the prefix could be skipped for it.
- (lead 12-05, T-1778 smoke) **agy lane workers load the owner's user plugins' skills** (`~/.gemini/config/plugins/chrome-devtools-plugin`, `modern-web-guidance-plugin`: a11y-debugging, chrome-devtools, troubleshooting, …), against decision 11-10 1A (non-lead agents start without the owner's user plugins and skills); agy's builtin skills (`~/.gemini/antigravity-cli/builtin/skills`: swarm_*, conversations, run-workflow) are the CLI's own. Probe how agy turns a user plugin off per start, then one task; while agy is tests-only it costs nothing.
- (lead 11-24) agy's cli.log (`~/.gemini/antigravity-cli/cli.log`) is shared by every session: look for a per-session log setting.
- (lead 11-25; owner 12-08: no herdr upstream asks, herdr gets security updates only) herdr issues obor works around: the busy loop in `start_pending_agent_resumes` (herdr server ~35% CPU average over 11 days on 11-30; obor does not feed that list); env on `agent.start` (would let RV-257 #1 be fixed per process); a workspace/cwd filter for `herdr pane list` (druckometer #7, Later candidates).
- (owner 11-22, widened 11-25; 11-30: Codex done by T-1682 per `docs/research/codex-subagents.md`; agy stays denied while its use is limited) **Every read-only role may use subagents, on every kind** — left: Claude and OpenCode allow children for every role, workers included (researcher, advisor, reviewer, deep dive; not workers, the integrator or the lead's lanes). Today: Claude's Agent tool and OpenCode's `subagent` have no guard rule (allowed for every role), agy's `invoke_subagent` is denied for every obor agent (T-1505: a subagent's SessionStart is recorded as the agent's session, RV-250 #1), Codex unchecked. Needs: per kind, a child session told apart from the agent's (agy P13: no field names the parent; or skip session recording for a role agent's later SessionStarts while one is live) and the child's tool calls under the same role guard; then one per-role switch (e.g. `agents.roles.<role>.subagents`) instead of per-kind rules. Probe first; also `schedule`'s conversations (RV-250 accepted rest).
- (RV-185 design, lead 11-10) T-1231 raised the real-binary git-hook test's watchdog to 30 s while the shipped hook limit is 2 s: no test shows a healthy cold binary fits 2 s on a loaded machine. Gate failure output is not kept, so the old flakes prove nothing either way. If a hook times out live (a commit hook denying a healthy binary), measure the cold path before touching the limit.
- (T-1225, lead 11-10) A role worktree's `lanes.setup` runs on the merge loop at a review's start (the loop held for the run, up to its timeout, as `lane.prepare` does), and is bounded at 30 s on the verify (`verifyGitWait`) and brief paths: a setup longer than 30 s there fails each pass. Fires only when the lockfile changed between a review's start and its verify. If seen: run the setup by hand in the role worktree; the fix is one task moving lane.prepare's and the role move's setup off the loop with the command's own timeout.
- (T-1135, lead 11-09) Serve tells a herdr restart by the herdr socket file's mtime (`.obor/state/terminal-instance`): herdr's API has no pid, start time or instance id (protocol 22 pong, SessionSnapshot). Undocumented: if `herdr update --handoff` recreates the socket, serve restores once (stopped role agents restart once, as the old plugin did at every herdr start). No upstream ask (owner 12-08).
- (RV-145 design) the workflow contract table (T-1029) covers scratch, lane and target, not the review methods (tested on their own today): extend it with their portable outcomes before a second workflow implementation. 
- (10-30) The lead's handoff reminder rides only on prompts: an idle lead (or one in a long tool run) gets none
  until its next prompt. Fold into phase 6's context % (status-line JSON).
- (T-563) OpenCode usage % is not read (its session store is not parsed; resets come from the plugin's `rate_limit` error, the done reminder from the token mtime, T-1499). Parsing it would also give OpenCode role agents the done reminder (T-1348/T-1353 need a last-activity time; RV-215 verify #1, accepted).
## Concerns
- (RV-339 design, 12-06) History has two representations of a send (the tab's local receipt hides the matching
  server fact, `web/src/pages/Agent.svelte` ~99-107 and ~193): each new field is wired through both. Give them one row
  projection when the next History field is added.
- (RV-343 design, 12-06) Each kind has two readers of question frames (T-1902's whole-question reader and the short
  dialog reader kept for tall frames whose top is off screen); Claude derives the free choice in both. A CLI format
  change can land in one path only. Whole reader first, short one only as the truncated-frame fallback, shared parsing
  in one helper — after T-1903 (it adds the per-kind key rule in the same files), or when the next CLI format change
  comes.
- (RV-344 design, 12-06) The live question rule harness sends keys through its own loop (`tests/conformance/
  live_question.go` ~494-499), bypassing the production answer guard, so a green probe does not prove the walk serve
  runs; one production-boundary conformance path for the walk would (RV-346: the live dialog probes also build
  `port.Control`, not production's `port.ControlAt` with the dialog correction). Also open: agy reading `working` for the whole
  time its dialog is up (T-1909 only waits out a brief one).
- (RV-325 design, 12-05) The console decides Interrupt and the dialog control from streamed status strings while serve decides the write: ship the action and dialog predicates from serve on the row (with N1's `dialog` and S2's `waits`) and keep refusal evidence until the stream catches up. Put it in S2's and S4/S5's specs.
- (RV-322 design, 12-05) The web capability rule (`WebControls`) is not yet the only check: `promptTarget` decides the lead before it, and prompt/interrupt check the switch separately. Route them through it when that policy next changes.
- (RV-321 design, 12-05) Owner-prompt live rows run on herdr only, and OP-L3 gates on 2 KB while 8/16 KB are informational though `PromptMax` admits 16 KB: make the admitted limit follow a gated measurement per terminal and kind.
- (RV-319 design, 12-05) The interrupt wait's evidence enum routes unconditional fold-time deletes through a predicate that always accepts them (`internal/app/interrupt.go` ~158-180): narrow it to the cases that differ, with the next task there.
- (RV-317 design, 12-05) Each v1 stream subscriber rebuilds the whole project view per poll (lane git reads, a process scan; `internal/web/session.go` ~200): fine for one phone; a narrower shared read before several session clients (the app). T-1774 measures one poll.
- RV-303 (12-03): the test-cut review audited the deleted tests the reports cited, not every deletion; a lost
  assertion may remain in T-1720..T-1728. Restore one if a regression slips past where a deleted test would have caught it.
- (11-25, RV-264 design) Rex's stream protocol has sequence numbers but the `rex events` CLI drops them (`internal/rex/contract.go:71-79`): obor relies on Rex's delivery and disconnect guarantee and cannot detect a gap. On each Rex upgrade re-run the burst probe (`make conformance TIER=live KIND=rex`); move to a transport that keeps `seq` if Rex documents one, or if a gap is ever seen.
- (11-22, RV-248) Hook time budgets drift: the lead-lines deadline starts inside the hook while OpenCode's transport has its own 5 s timer and the hook works before asking. When this path grows, carry one end-to-end deadline (or reserve the preceding work's budget).
- (11-22, RV-246) A resumed idle OpenCode lead woken by a posted line (`OBOR_OPENCODE_RESUME`, T-1487) is unit-tested but not seen live: the reviewer's sandbox refused the listener. Check it at the next OpenCode lead restart (scratch project), before relying on it.
- (11-22, RV-245) agy's quota-limit patterns (`kinds/agy/kind/kind.go` ~400) match CLI texts whose stop-hook form was never observed, and `agents.ResetIn` cannot parse "until 18:00": capture a real agy quota stop when one happens and check both.
- (lead 11-22, T-1471) **OpenCode inbox has no ack**: a line posted to the plugin's socket counts as sent even if `session.prompt` then fails inside the plugin, so a lead line or a worker's wake can be lost. Since T-1471 OpenCode workers' wakes (deepseek lanes: the first model of medium and simple) go through it: watch for a deepseek lane that never picks up its job after a wake; if seen, the plugin acks after `session.prompt` returns.
- (lead 11-08) **Serve fires waiting work on the old binary before its self-restart after a merge:** `obor review --after T-1059,T-1060` fired at 19:35:16Z on 77df169's serve and hit the very bug T-1059 fixed; serve restarted on the new binary ~30 s later. A fix to serve's own code is live only after that restart, so an --after request or dispatch that tests the fix should fire after it (restart first, then fire). Small; decide when it bites again.
- (lead 11-07) **A task parked on a needs-you keeps its lane**: T-982 and T-983 (gate timeouts, not their diffs) held L-04 and L-01 while the fixes for the timeouts (T-989, T-990) waited for a lane. Since T-961 a merge-loop task holds its lane for its lane test; a parked one could release it (its tree is in its branch and candidate pin) and take a lane again when resumed. Decide with the next merge-flow change.
- **`internal/app` size**: owner 11-30 no split (decisions); T-1684 fold-rule test, T-1685 activity adapter. Revisit on `docs/research/internal-app-split.md` section 6's triggers.

## Ideas (parked — don't start without the owner)
- (12-13, owner: not now) Claude Code's experimental Code Mode (`CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1`, batches tool
  calls in JavaScript; hooks still run per inner call). Needs full model ids instead of obor's aliases; a Code Mode
  session resumes only with it on. Revisit when it leaves experimental: trial on the lead first, tokens per hour.
- (owner 11-30, parked: "all of that requires signing, let me think") **Owner notifications reach no one on this Mac**: Sheprd (herdr's GUI) and Script Editor (osascript) are not registered in macOS Notifications, so herdr's and osascript toasts never show (tests 11-30: neither seen; `docs/research/owner-notifications.md`). Options: `terminal-notifier` (brew, its own signed bundle, can remove a banner once answered), a menu bar app (Electrobun / Swift `MenuBarExtra` reading `/api/projects`, needs signing), herdr `delivery = "system"` plus Sheprd's permission. T-1700 (any agent waiting at a dialog toasts once, delivery result logged) is in either way.
- (owner 11-26, parked) **cmux as a terminal** (`docs/research/cmux.md`): cmux consumes OSC 7501 but gives clients only
  `program_status.changed` events with state/kind (no `app`/`msg`, no snapshot query); its socket's default `cmuxOnly`
  refuses serve (a LaunchAgent); its own agent layer (hook wrappers, hibernation, auto-resume) would act on obor's
  agents. Revisit when cmux adds a per-surface status query with app/msg (the doc's upstream asks 1, 2, 5); then probes
  C1/C2 on an isolated instance, adapter ~ Rex-sized.
- More machines (user 2026-10-12): Steam Deck, a 2019 MBP; herdr has saved SSH machines. First use: heavy merge checks
  remotely rather than remote lanes.
- Phone push on needs-you: **the first mod**, `mods/needs-you-telegram/` (T-2046; owner 12-09, Telegram), live 12-09:
  runs in the system tab's `needs-you-telegram` pane (no launchd job yet; a reboot stops it). Settings
  `~/.config/obor-mods/telegram.env`. Telegram Desktop open on the Mac silences the phone (Telegram's rule).
  Next extension points from its gap report (`docs/research/first-mod-gaps.md`), ranked: (1) `obor events --follow
  --all` + `--after end`, (2) one `needs-you.ended` fact (T-2048 lists the five facts in the mod meanwhile),
  (3) `obor web url`; event commands after those. Owner to pick after using the push a while.
- Optional Jev (TypeSafe) step that picks extra e2e specs relevant to a diff, on top of the deterministic set,
  measured against the nightly (user 2026-10-08, low priority).
- (DD-routing #1 (b), deferred) If workers still re-ask after T-655's template line: keep the lead's hold decision
  across attempts in serve (a decision stays in every later job of the task until it merges). Lead's call then.
