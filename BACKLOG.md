# Backlog

The lead appends; nobody else writes here. Triaged 2026-10-28 after v0.12.0 (DD-v0.12 C4): items about deleted
mechanisms (heartbeat, queue, `obor tell`, inbox, the mod, `obor watch`/`merge`/`ack`/`owner`, handoff, lanes state
files, bash, keep_warm, multi-lead) were closed by their deletion and removed; history is in git
(`git show 449b79e:BACKLOG.md`).

## Handoff (lead; rewrite at each handoff)
Read `docs/observations.md` first (patterns from past sessions: where we went in circles, the load tax, traps).
- 2026-11-30 (lead; previous Handoff: `git show 6ffed1b8:BACKLOG.md`). v0.48.0 (pi kind) shipped 11-28; **v0.48.1
  released 11-30** (pi parity: lead and role agents; main 6b60a24f), owner ships. Then the **backlog sweep**
  (`docs/research/backlog-sweep-2026-11-30.md`): 17 rows deleted or accepted, 7 small tasks T-1672..T-1678, owner
  questions asked the same day.
- 11-30 later: sweep tasks T-1672..T-1678, then the owner's 11-30 consolidation (settings at project level:
  keep-agent lanes T-1679, override files T-1680, job_note T-1681), Codex subagents T-1682, `obor idle --owner`
  T-1683/T-1687/T-1688/T-1690-T-1692, fold-rule test T-1684, activity adapter T-1685; RV-292..RV-295 closed; DD-v0.49.0
  opus + sol + advice; **v0.49.0 shipped 11-30** (owner; main d529b87f); job_note message sent to axis-alies/axis-maps.
  Open: the owner's phone check of the owner-wait.
- 11-30 evening: city-defender's lost inbox (a hook ran mid-install with no binary): T-1693/T-1694/T-1696 inbox
  self-heal, T-1695/T-1697/T-1698/T-1699 atomic kit install (`~/.obor/kit` a link to `~/.obor/kits/<tag>`, verified
  fallback, trees and binaries kept 14 days); RV-296..RV-298 closed; DD-v0.49.1 opus + sol + advice;
  **v0.49.1 released 11-30** (main 0578e565), owner ships. After ship: restart pi/OpenCode sessions open during it.
- 12-01: **v0.49.1 shipped** (owner). After-tag wave T-1701..T-1711 (owner-wait prefix and ending line, agy live model
  pick, fallback candidate choice, installer version check, inbox ownership, status/web owner-wait, validate/socket
  nits, trust toast once); RV-299..RV-301 closed; DD-v0.49.2 opus + sol + advice; **v0.49.2 released 12-01** (main
  38dc6884), **shipped 12-02**. gemini stays disabled (owner 12-01). T-1712 (start prompt tagged), T-1713 (installer wording) merged for the next release.
- 12-03 (owner: "delete half the codebase without breaking anything" = no feature removed): deletion survey
  (`docs/research/deletion-survey.md`, per-test lists in `docs/research/deletion-cov/`); prod cleanup T-1714..T-1718;
  test cuts T-1719..T-1728 with lost assertions restored (T-1729..T-1733, RV-302/RV-303); codex and claude moved to kit
  kinds, the compiled-kind Split path deleted (T-1734/T-1735, decision 11-22 D5), one kit-kind Main runner (T-1736);
  RV-302..RV-305 closed. Net since v0.49.2: prod Go +103 (the kind moves cost what the Split path saved), test Go
  −5.8k. Not done on purpose: a second coverage pass over tests (lost-assertion rate too high for the lines).
- 12-03 later: settings into config (owner decision 12-03: a setting a CLI release or the owner may change lives in
  config): policy flags, efforts call and cache, config-move wave T-1737..T-1752; RV-306..RV-310 closed; v0.50.0 deep
  dives and advice (`docs/research/v0.50.0-*`); **v0.50.0 shipped**.
- 12-04: efforts cache and web Setup fixes T-1753/T-1756/T-1758, live Claude worker conformance T-1757, OpenCode stop
  T-1759; RV-311/RV-312; **v0.50.1 shipped**. Terminal-layer deep dive (`docs/research/`, 12-04) → T-1760..T-1765 (a
  failed start never silent, one descriptor per terminal, Start required, herdr leftovers renamed); RV-313..RV-315
  closed; **v0.50.2 shipped**.
- 12-05: Open rows of the v0.49.x advice deleted (done by T-1703..T-1713); T-1766 (one notify field), T-1767 (rows
  for OpenCode's new tools, OC-L7) merged, RV-316 closed approved.
- 12-05 (owner): **obor web as a control surface** — rebuild on UI SDK (T-1768: packages, `ui-sdk` skill as the
  first project skill on every kind, pilot `Segmented`), prompts to the lead, role and drive agents from the web on
  every kind and terminal, abstracted so a future app can replace the TUI. Advisor briefed
  (`docs/research/web-control-advice.md`); owner decided all as recommended (decisions 12-05). Wave 1: T-1769 (C,
  screen read), T-1770 (A, `obor prompt`), T-1771 (B, `obor interrupt`), T-1772 (D, v1 reads, after T-1769), T-1773
  (G, frontend split, after T-1768); watch on A/B/D → E (v1 writes), F (`web.control`), then H (agent page). Later:
  T-1772 merged, RV-317 closed (T-1774/T-1775); T-1768 merged: `ui-sdk` skill seen by claude/codex/opencode/pi
  workers (live rows CC-L11, CX-L5, OC-L9, PI-L16, agy AG-L18); T-1773, T-1776/T-1781 (UI SDK form components),
  T-1782 (web.css + token map), T-1770 (`obor prompt`), T-1771/T-1779/T-1780 (`obor interrupt`) merged; RV-318..RV-320
  closed. T-1783 (E), T-1784 (F), T-1785 (H, agent page), RV-321..RV-323 fixes T-1786..T-1792 merged; RV-323
  closed with one accept: the next agent-page task also takes the neutral resume-draft label (RV-323 verify 2 #1,
  `docs/accepted.md`). DD-v0.51.0 (opus) + advice (`docs/research/v0.51.0-deep-dive-advice.md`). **Owner 12-05,
  after trying it: the agent page is half baked (jumping, no way in, cannot answer a dialog): no release of it; the
  designer designs the agent control experience (`docs/ui/agent-control.md`), then the advisor turns it into the
  functionality to implement, then tasks.** T-1793 dropped; T-1794, T-1795 merged. Design `docs/ui/agent-control.md`,
  owner's answers (decisions 12-05: chat in the first release, phone default; worker dialogs answerable), plan
  `docs/research/agent-console-plan.md` (~27 tasks, S1-S15, W1-W9, probes Q1-Q7). Wave 1: T-1797 W1 console shell,
  T-1798 S1 narrow rows, T-1799 Q1+Q2 probe, T-1800 Q3 probe, T-1801 Q4 probe, T-1802 W2 writes store, T-1803 W3
  screen, T-1804 S10 sends, T-1805 S15 guard row; T-1796 is Q5. Trial 1 after S1, W1-W3 (watch); then S2, S3, S6, W4;
  then S4, S7, S8, S11, S12, W5, W6, W8; then S5, S9, S13, S14, W7, W9; trial 2; texts, full check, deep dive. Dev web
  127.0.0.1:8788 (lead's background run; obor-kit's serve runs `dist/obor`). Later:
  I (remote pairing, after the owner used tunnel access), J (answer dialogs, probe P3), K (messages/chat, probe P4).
- **Next:** Rex field issues as they come; owner notifications stay parked (Ideas).

## Owner decisions pending
## Later candidates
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
