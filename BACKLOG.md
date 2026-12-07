# Backlog

The lead appends; nobody else writes here. Triaged 2026-10-28 after v0.12.0 (DD-v0.12 C4): items about deleted
mechanisms (heartbeat, queue, `obor tell`, inbox, the mod, `obor watch`/`merge`/`ack`/`owner`, handoff, lanes state
files, bash, keep_warm, multi-lead) were closed by their deletion and removed; history is in git
(`git show 449b79e:BACKLOG.md`).

## Handoff (lead; rewrite at each handoff)
Read `docs/observations.md` first (patterns from past sessions: where we went in circles, the load tax, traps).
- 2026-12-06 night (lead; previous Handoff: `git show e6c2d917:BACKLOG.md`). v0.50.2 shipped 12-04. **No release yet:**
  the agent console ships complete after the owner's **trial 2** (the gate, `docs/research/agent-console-plan.md` §4).
- **Done this session:** the whole console plan (W4-W13, S3-S5, S13, S14 and fixes; reviews RV-334..RV-338 closed),
  the owner's trial-1 changes (row-kind Screen layout + one scroller, no rail, Lead-only sidebar + Lead button on the
  project page, Chat view, quiet console through serve restarts), two deep dives (opus + sol) with the advisor's verdict
  `docs/research/console-deep-dive-verdict.md`, and its fix wave T-1876..T-1886 (all merged). Decisions of 12-05/12-06
  at the top of `docs/decisions.md` (owner vs trial default vs lead's reversible call, e.g. D-1: the page answers a
  blocked integrator; no font scaling; no resize reflow; 1 s poll).
- **In flight:** a review of T-1879, T-1882, T-1883, T-1884 (`obor review start` 12-06; triage per review-brief §3).
- **Dev web:** `dist/obor` rebuilt at the wave's end (3bba92a+); the owner runs `! kill 92126`, then the lead starts
  `nohup ./dist/obor web --listen 127.0.0.1:8788 > <scratch>/devweb.log 2>&1 &`. The owner checks trial 2 on 12-06
  (phone through `ssh -L`); bring the list of trial defaults the console rests on (decisions top) for keep/drop.
- **Next:** close the review (fix tasks if any); trial 2 findings → fix tasks; then release prep: `docs/UPGRADE-v0.51.md`,
  `docs/releases/v0.51.0.md`, Codex smoke (`docs/agents/lead.md` Releases), `make release V=0.51.0`, owner `! make ship`.
  After the tag: verdict section 3 (receipt leaf, store owning writes, normalized styled wire, ...).
- **Open, owner:** the handoff threshold (`agents.handoff_tokens` 500k vs Claude's ~400k window; no reminder came
  again: this handoff was by the lead's own count).

- **12-07 (owner): when the form-removal wave is done, run the two deep dives** as `docs/agents/lead.md` has them:
  agy first, then opus, neither seeing the other's file; then fable (the advisor) validates both and plans.

- **Terminal spike T-1949 (12-07), what a real build must change if the owner keeps it:** typing gated by the role
  table (text only where Can.Prompt, keys where Can.Answer); Rex streamed instead of polled every 250 ms (needs
  `rex.data.terminal.v1`'s format or `rex block stream`, missing in rex 1.0.1); ghostty-web as one lazy chunk (the
  inlined bundle grows every page load from 231 KB to 418 KB gzip).

- **Terminal wave (owner 12-07: Terminal replaces Screen, keys face docked)**: `docs/research/answer-rebuild-advice.md`
  revision d (c). Tasks 1-6 dispatched (T-1959..T-1964). **Before 7-9: the owner tries the terminal alone with its
  key bar on the phone** (advisor's concern): if answering by typing is enough, the verdict's T2 deletion wave
  replaces 7-9 and most of 3; else 7 (keys face on the read), 8 (panel lifetime), 9 (the console, dock), then 10-11
  (deletions). Designer's text fixes listed under "For the designer" there.

## Owner decisions pending
## Later candidates
- Integrator commits pick up untracked files in a lane (T-1973's candidate tracked the web-deps symlink while the
  branch's .gitignore did not match it). Commit only the worker's tracked changes plus new files under paths the
  task's diff names, or refuse a candidate that adds a symlink out of the tree.
- Terminal view: a burst of output while the view connects can show a few lines twice in the scrollback (RV-358;
  text matching cannot fix it, T-1967 reverted by T-1968). Fix needs a history+screen snapshot with a continuation from
  the terminal (herdr pane.read and observe at one boundary).
- Lanes keep a stale `web/node_modules` after a web dependency change (ghostty-web, 12-07: T-1951 could not build
  dist until it ran `make web`). obor-kit has no `lanes.setup`/`lanes.ready`; a ready check such as `cd web && npm ls
  --depth=0` with setup `npm ci` would refresh a lane at dispatch.
- herdr: a project workspace obor creates keeps herdr's empty first tab ("1", a bare shell) beside the lead tab (seen on tunnel-game 12-07); obor should reuse or close it.
- (lead live run 12-07) Keys face with no held record (a question open across a serve restart): the Fruit
  multi-select showed no tick boxes until one was ticked, and Submit answers appeared only on the Review step. The walk
  answered correctly (Red; Apple). Check the no-record reader's `multi` before a tick and `submit` from the last question.
- (T-1923 worker) Each live action-probe set commits ~35 captures per kind and terminal (~104 from T-1923): keep only
  the captures a test reads.
- (owner 12-07) Answer by hook works for Claude (T-1918) but is not used: the terminal always shows the question.
  Candidates if that changes: OpenCode's own form reply endpoint (`POST /api/session/:id/form/:formID/reply`, a probe
  whether the plugin can reach it: the TUI form would stay and the web answer with no keys); a Codex question reader
  (its actions); a wider form `start` on Claude after a single choice answered in the terminal (a live probe of a digit
  on an answered single choice per kind).
- (owner 12-06, deferred from v0.51.0) **Question answers by hook**: Claude `PreToolUse` `updatedInput` with answers
  (no terminal dialog while the web waits), OpenCode `ctx.tool.transform`; Codex `request_user_input` via hooks (hook
  trust); tab jumps in the Answer panel. `docs/research/question-hooks.md`. Build when the key-answered form falls short.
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
- (T-1919, 12-06) The trial's "keypad jumps on every up/down" did not reproduce from captured frames in `web/e2e`:
  capture a real status + screen sequence of an up/down on herdr (the 1 s poll, herdr's status flicker) and add it as
  an e2e scenario before the redesign's no-jump work is called done. Lanes made before a `web/package-lock.json`
  change run with stale `node_modules` (no install in a lane): refresh lanes (`npm ci`) when the lockfile changes.
- (T-1903, 12-06) The question form rests on three TUI screen readers; every probe round found a reader gap. The live
  question probes (`make conformance TIER=live KIND=question`) run only when named: re-run them on each Claude Code,
  OpenCode or agy version bump (a gap makes the walk go `partial`, not wrong). On herdr agy's open dialog sometimes
  reads `working`: the row then has no `question` and the keys face answers (accepted for now, lead 12-06).
- (T-1904, 12-06) `docs/ui/agent-control.md` still describes the dropped S1 case and lacks the advice's G1-G5
  sentences: designer pass with the next console design change.
- (RV-325 verify 2, accepted → taken by T-1813, RV-326 fixes) The slot hides a blocked refusal whenever the *current* row is blocked (`web/src/ui/ControlSlot.svelte` ~34 `statusShows`): a late refusal for agent A is hidden on blocked agent B's page, and a `blockedSeen` one on any other page. W4 makes the handoff target-aware (only the target's own Answer line replaces its refusal; another target's shows labelled), sharing the store's target-to-row predicate (`afterBlocked`, task case included) between settlement and display.
- (lead 12-02, live conformance after T-1712, OpenCode v2.2.0) H-L14's raw-argv probe sees opencode idle after its first-prompt start (obor's own start of it works and works the prompt; check whether the probe's argv form is stale for 2.2.0). OC-L7's tools got rows in T-1767; its `browser_` prefix would also deny a connected MCP server named `browser` (RV-316, constructed: none configured).
- (v0.49.x advice leftovers, conditional) sol 5 (a late refusal hides a newer inbox copy) with RV-299 #1's inbox ownership contract, if a lost inbox is seen or agy is back; the owner's phone check of the owner-wait (`obor idle --owner`).
- (owner 11-25) **Rex trial works** on v0.47.0 (owner's first project on `project.terminal: "rex"`). Rex stays experimental (live tier non-gating); bring field issues as fix tasks. Watch on each Rex update: API revision (REX-R1 warn), the bundle path, and the stream-seq concern (Concerns).
- (lead 12-01, nit for the next review's note) T-1701 prefixes another project's line twice: `[obor] [obor axis-alies] …`; a line starting with `[obor ` already counts as serve's (`personTyped`), so the prefix could be skipped for it.
- (owner 12-01, 12-05) **agy for tests only**: agy 1.5.25 lists `gemini-4-hydrogen-{low,medium,high,xhigh}` (haiku level, owner 12-05: no real work); config model `hydrogen` (smoke tests, no difficulty level). `gemini` (`gemini-4-neon`, used only by `gemini_advisor`) is gone from agy: do not brief `gemini_advisor`. T-1777 (agy skill row), T-1778 (hydrogen smoke).
- (lead 12-05, T-1778 smoke) **agy lane workers load the owner's user plugins' skills** (`~/.gemini/config/plugins/chrome-devtools-plugin`, `modern-web-guidance-plugin`: a11y-debugging, chrome-devtools, troubleshooting, …), against decision 11-10 1A (non-lead agents start without the owner's user plugins and skills); agy's builtin skills (`~/.gemini/antigravity-cli/builtin/skills`: swarm_*, conversations, run-workflow) are the CLI's own. Probe how agy turns a user plugin off per start, then one task; while agy is tests-only it costs nothing.
- (lead 11-24) agy's cli.log (`~/.gemini/antigravity-cli/cli.log`) is shared by every session: look for a per-session log setting.
- (lead 11-25; owner 11-30: not now) herdr upstream asks, for when the owner talks to herdr: the busy loop in `start_pending_agent_resumes` (herdr server ~35% CPU average over 11 days on 11-30; obor does not feed that list); env on `agent.start` (would let RV-257 #1 be fixed per process); a workspace/cwd filter for `herdr pane list` (druckometer #7, Later candidates).
- (owner 11-22, widened 11-25; 11-30: Codex done by T-1682 per `docs/research/codex-subagents.md`; agy stays denied while its use is limited) **Every read-only role may use subagents, on every kind** — left: Claude and OpenCode allow children for every role, workers included (researcher, advisor, reviewer, deep dive; not workers, the integrator or the lead's lanes). Today: Claude's Agent tool and OpenCode's `subagent` have no guard rule (allowed for every role), agy's `invoke_subagent` is denied for every obor agent (T-1505: a subagent's SessionStart is recorded as the agent's session, RV-250 #1), Codex unchecked. Needs: per kind, a child session told apart from the agent's (agy P13: no field names the parent; or skip session recording for a role agent's later SessionStarts while one is live) and the child's tool calls under the same role guard; then one per-role switch (e.g. `agents.roles.<role>.subagents`) instead of per-kind rules. Probe first; also `schedule`'s conversations (RV-250 accepted rest).
- (RV-185 design, lead 11-10) T-1231 raised the real-binary git-hook test's watchdog to 30 s while the shipped hook limit is 2 s: no test shows a healthy cold binary fits 2 s on a loaded machine. Gate failure output is not kept, so the old flakes prove nothing either way. If a hook times out live (a commit hook denying a healthy binary), measure the cold path before touching the limit.
- (T-1225, lead 11-10) A role worktree's `lanes.setup` runs on the merge loop at a review's start (the loop held for the run, up to its timeout, as `lane.prepare` does), and is bounded at 30 s on the verify (`verifyGitWait`) and brief paths: a setup longer than 30 s there fails each pass. Fires only when the lockfile changed between a review's start and its verify. If seen: run the setup by hand in the role worktree; the fix is one task moving lane.prepare's and the role move's setup off the loop with the command's own timeout.
- (T-1135, lead 11-09) Serve tells a herdr restart by the herdr socket file's mtime (`.obor/state/terminal-instance`): herdr's API has no pid, start time or instance id (protocol 22 pong, SessionSnapshot). Undocumented: if `herdr update --handoff` recreates the socket, serve restores once (stopped role agents restart once, as the old plugin did at every herdr start). Owner action when convenient: ask herdr upstream for an instance id in pong/snapshot (with discussion #5684); then switch to it.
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
- (RV-331 design, 12-05) The Go screen stripper (`internal/shellpane/styled.go`) and the TS parser (`web/src/lib/sgr.ts`) read the same escape subset separately: both test against `web/src/lib/testdata/screens/`; a task changing either parser adds the new sequence's sample to that shared set so text and drawn rows stay equal.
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
- (owner 11-30, parked: "all of that requires signing, let me think") **Owner notifications reach no one on this Mac**: Sheprd (herdr's GUI) and Script Editor (osascript) are not registered in macOS Notifications, so herdr's and osascript toasts never show (tests 11-30: neither seen; `docs/research/owner-notifications.md`). Options: `terminal-notifier` (brew, its own signed bundle, can remove a banner once answered), a menu bar app (Electrobun / Swift `MenuBarExtra` reading `/api/projects`, needs signing), herdr `delivery = "system"` plus Sheprd's permission. T-1700 (any agent waiting at a dialog toasts once, delivery result logged) is in either way.
- (owner 11-26, parked) **cmux as a terminal** (`docs/research/cmux.md`): cmux consumes OSC 7501 but gives clients only
  `program_status.changed` events with state/kind (no `app`/`msg`, no snapshot query); its socket's default `cmuxOnly`
  refuses serve (a LaunchAgent); its own agent layer (hook wrappers, hibernation, auto-resume) would act on obor's
  agents. Revisit when cmux adds a per-surface status query with app/msg (the doc's upstream asks 1, 2, 5); then probes
  C1/C2 on an isolated instance, adapter ~ Rex-sized.
- (owner 11-25: maybe later) `obor interrupt <agent|T-xx> ["<line>"]`: Esc through serve's identity of the pane (today only `herdr pane send-keys <pane> esc` by hand), an optional redirect line, and no stall nudge until that line is delivered.
- More machines (user 2026-10-12): Steam Deck, a 2019 MBP; herdr has saved SSH machines. First use: heavy merge checks
  remotely rather than remote lanes.
- Phone push via Telegram (user 2026-10-08: later). Until then notify = `herdr notification show`.
- Optional Jev (TypeSafe) step that picks extra e2e specs relevant to a diff, on top of the deterministic set,
  measured against the nightly (user 2026-10-08, low priority).
- (DD-routing #1 (b), deferred) If workers still re-ask after T-655's template line: keep the lead's hold decision
  across attempts in serve (a decision stays in every later job of the task until it merges). Lead's call then.
