# Decisions

Owner decisions on record, newest sections first. Folded from STATUS.md on 2026-10-27 (P4-0); append new ones
at the top of "Decisions on record". Phase plans: `docs/plan/`.

Two kinds of entry. **owner**: what the owner stated or chose against the default; it binds later work.
**trial default**: a recommendation the owner accepted to see how it behaves; later work may build on it but never
argues from it, a request that runs into one names it ("trial default X is in the way: keep or drop?"), and each
trial lists the trial defaults its feature rests on for the owner to confirm or drop.

## Decisions on record
- 2026-12-28 (trial default, the owner took the recommendation): **how much a project reviews is its own setting** (T-2420): `reviews.hard_tasks` (a hard task asks for a review by itself) and `reviews.due_after` (merges until
  `review due`, 0 never). Defaults stay: true and 3. Asked for by slingshot-game (27 reviews in three days, Codex limits). Not taken: hard tasks without a review in every project.
- 2026-12-28 (owner, by way of slingshot-game's lead): **`obor show` is only for what the owner really has to see or compare**: a prototype, a design, a choice of looks (T-2414). They deleted 105 shown
  pages of slingshot-game unopened. It ends the line "without being asked, show screenshots of UI you changed, a report or plan" (T-2384). Trial defaults, the lead's: the lead alone may show unasked, every
  other agent when its spec, brief, role text or the owner asks; it is said, not enforced. Not built: unopened pages of merged tasks going away early (the cause goes first; 30 days stays).
- 2026-12-27 (owner): **a click on a shown image opens it large** (T-2407). It narrows the 12-24 "one page to look at, nothing more": images still pick nothing and tell no agent anything.
  Trial defaults, the lead's: one viewer over the whole window for single and several images, in place of the single image's `Fit | Full size` control; no going from image to image inside it.
- 2026-12-26 (owner: yes, to the lead's proposal): **deleting a page in Shown also deletes the agent's original when it is a temporary file, never one in a project folder** (T-2402, on top
  of T-2401, the list's checkboxes). The owner's words: "I want to delete everything in shown, I don't want to clean leftovers after"; "Only project files should be in project". The 30-day removal
  does the same. Rejected: asking agents to write into a folder of Shown (they forget). Measured in slingshot-game: 62 scratch folders hold 4.2 GB, of which about 250 MB was ever shown, so the rest is T-2398's.
- 2026-12-25 (owner: yes, to the lead's proposal): **obor deletes a finished session's scratch folder with the session; agents are not asked to clean up** (T-2398). Measured that day:
  about 12 GB in 919 folders under `/private/tmp/claude-501/s`, about 97 % of it from obor's worker lanes (matched by creation time), project copies, browser profiles and `node_modules`. By Claude Code's docs its own
  sweep removes a scratch folder together with that session's transcript; serve deleted the transcript first, so probably nothing removed the folder. An agent forgets, is stopped halfway, or needs the files for a sendback;
  serve knows when a task is over. 595 old folders (8.2 GB) deleted by the lead on the owner's yes.
- 2026-12-25 (owner: build it; the shape is a trial default, the lead's proposal): **the owner's Claude desktop app gets obor through a local MCP server**
  (`obor mcp --desktop`, T-2393): it looks at every project and can send a line to a lead. No dispatch, no answers to permissions, no settings: those stay with each
  project's lead. Trial defaults: a sent line is marked as from the desktop app and is not the owner's typed word, so it approves nothing; obor does not write the
  app's config. Rejected: a remote server for the phone (obor would have to be on the public internet).
- 2026-12-24 (owner): **several shown images are one page to look at, nothing more**: no picking and no message to an agent from it; the owner
  says in the chat what they want. **The lead is the one who asks the owner**, also about images other agents made. Rejected: the pick page the designer drew
  (`git show 5cceaf587:docs/ui/shown-sets.md`). Trial defaults with it: letters, at most 12 images and 40 MB, a new page for every call (T-2385).
- 2026-12-23 (trial default: the owner took the recommendation, for v0.66.0, after probe T-2366): **one exception to "the terminal's `working`
  always wins"**: a subagent's permission reads `blocked` while its dialog is on the agent's screen, since herdr reads a named Claude session
  `working` through it (T-2378). It ends with the dialog, so a gone question holds nothing: the owner's reason for the rule on 12-22. Claude's
  permission screen rule therefore stays when the other screen rules go (D3).
- 2026-12-23 (owner: "why would we release with known issues?"; against the advisor's and the lead's "ship as built"): **a release's deep dives'
  confirmed issues are fixed before the ship**, also those the shipped version has already. For v0.66.0: the plan's N1 to N5, the stale waits
  (A1 to A3, `docs/research/v0.66.0-fix-plan.md`) and a lane's late first pane. The lead's reading of its edge: what the plan accepts as
  unlikely with a costly fix stays in `docs/accepted.md`; the removal of the hook kinds' screen rules is no issue and stays one release later (D3).
- 2026-12-23 (owner: "why do you not get notified that advisor had permission prompt"): **a role agent's dialog reaches the lead as a line**,
  as a worker's does. Trial default: its note to the owner goes after 5 s, as a worker's, no longer after 60 s: Claude Code refuses an
  unanswered permission by itself after 2 minutes (seen on ob-advisor 10:33:59 to 10:35:59, the note at 10:34:59).
- 2026-12-23 (owner, "It looks ok"): **the Shown design is approved** (`docs/ui/shown.md`). Trial defaults, its open questions as recommended:
  "seen" is one state for all devices; a shown HTML page has no internet access; a tap opens nothing while the agent's program takes the
  mouse; the phone keeps the sheet; a page goes 30 days after it was last shown (the advice, `docs/research/obor-show-advice.md` §6:
  nothing else bounds their number); plain files and no event (§3).
- 2026-12-23 (owner, asked first as an agent setting): **every Codex start may write `<root>/.obor/state/shown`** (`--add-dir`), so Codex agents
  can run `obor show`; nothing else in its sandbox changes (T-2356).
- 2026-12-23 (owner): **agents show the owner a file in obor web** (`obor show <file>`: an image, markdown, text or code, an HTML
  page), "similar to Claude artifacts", in place of a file link that does not open well. **It arrives as a link in the agent's chat and an
  entry in the project's list: no desktop note, no browser opened** (owner, against the recommended note). Trial defaults: HTML pages are in
  the first version, sandboxed from obor web's own controls; comments back to the agent come later. `obor show` was "not now" on 11-01.
- 2026-12-22 (owner, on RV-449 #1; drops the trial default of the same day): **no exception for Codex's background question**: D2
  holds for every wait, the terminal's `working` always wins. Skipping such a question (Ctrl-]) sends no event, so the exception kept a
  gone question waiting and the prompt guard refused input. On herdr the terminal reads the question `blocked` anyway.
- 2026-12-22 (owner, on RV-448 #2): **a wait's text (an agent's question, a permission's command) is kept in the local event log
  like other task records**; the 3-day retention stays for the owner's own prompts (12-05). T-2340 dropped.
- 2026-12-22 (owner, after probe T-2339, `docs/research/codex-guard-by-hook.md`): **obor's Codex agents start with
  `-c features.unified_exec_tty=false`**: text typed into an open shell session runs no hook, so the guard would not see it; ordinary
  commands still run, interactive programs do not. A project can turn it back on in its own Codex override.
- 2026-12-22 (trial defaults: the owner took the recommendations, after probe P5): **Codex trusts obor's hooks by their hashes** passed
  at start (`-c hooks.state`; undocumented, a nightly row catches a change, `--dangerously-bypass-hook-trust` the fallback); **Codex's
  background question (`request_user_input_async`) is the one exception to D2**: its open wait shows the agent waiting on the owner
  while it works, until the answer; **Codex's waits first, then its guard and the lead's lines** with their own probe.
- 2026-12-22 (owner, against the plan's D1 recommendation, `docs/research/dialog-waits-by-hook.md`): **all five kinds report a
  wait on the owner through their own hooks or events, Codex too.** Codex runs no obor hook today (`kinds/codex/kind/kind.go:141`),
  and each Codex hook needs Codex's own trust review or `--dangerously-bypass-hook-trust`: giving it hooks also brings the guard and
  the lead's lines to Codex, a task of its own (BACKLOG "Codex hooks"). Trial default (D6): the wait's text is the question itself
  (a permission: its tool and command) in the needs-you line, the toast, `agent.waiting` and obor web (kept like other task
  records: owner 12-22, below).
  Trial default (D3): a hook kind's question and permission screen rules stay one release as the fallback, then go; a nightly
  live row per kind (`WAIT-<kind>`) is the alarm instead.
  Trial defaults after the probes P1-P5 (results in the plan): (D2) a hook's open wait turns `idle`/`done` into `blocked`, never
  `working`; (D5) Claude's permissions, plan approvals and MCP forms go in the same wave as its questions (plan approval and
  forms after a short probe).
- 2026-12-22 (trial default: the owner took the recommendation, after asking "why do we match dialogs, isn't there a hook for
  that?"): **an agent's wait on the owner comes from the agent tool's own hooks or plugin events where it has them**
  (Claude, OpenCode); the screen rule only for tools without them and as a fallback. The advisor plans it first
  (`docs/research/dialog-waits-by-hook.md`), probes before tasks. Why: Claude 2.1.355 redrew its question dialog and obor stopped
  seeing waits (T-2324 repairs the screen rule meanwhile).
- 2026-12-22 (lead; trial defaults, from the owner's 12-21 "the chat gets hard to follow"; the owner did not object to the
  proposal): **a tool's update is tested by the nightly for every kind, and serve sends the lead no line for it**; `obor status`
  lists the tools not yet tested at their new version (T-2320). **An owner-wait lasts until the owner's next prompt or a plain
  `obor idle`**, with no 12 h end; **a needs-you is lined at once, after 30 min and after 2 h more, then only listed** (T-2321).
  Each to keep or drop.
- 2026-12-21 (owner): **cmd/obor's git budget stays at 645: build each test project once and copy it** (T-2319), after T-2317 cut
  the plugin tests from 666 git calls to 114 with no fake git. The owner, on the plugin tests: "there is no way all of them really
  require git".
- 2026-12-18 (trial defaults: the owner took each recommendation of `docs/research/v0.64.0-fix-plan.md` section 5): **what the
  plugin system's first release fixes in place.** `settings.json` marks each secret itself (`{"secret": "…"}`) and carries a
  version; the notifier's `web_url` setting goes, its links use obor web's address; one desktop note when a plugin
  `cannot start` or `needs settings` for a minute; a linked directory runs whatever is in it and the guard does not protect it
  (the add screen and README say so); exit code 78 is reserved; API 1 promises `seq` within one store only, and neither
  `task`/`attempt` nor the log's path and size. The notes are easy to change later; the formats are not.
- 2026-12-18 (owner said yes to the lead's proposal; trial default): **the `tailscale serve` rule stays the one way into
  obor web from other devices**; no address switch and no second listener. Settings shows its state and the commands, and
  plugins get the address as `OBOR_WEB_URL` (T-2281, T-2287, `docs/ui/plugins.md`).
- 2026-12-18 (owner): **serve starts herdr's server when its project runs in herdr** ("if we have projects that need
  them"), as it does hc's and Rex's (T-2286).
- 2026-12-18 (owner): **obor gets a generic plugin system** ("we need to do it in generic way. I won't want to have to
  change code for each plugin"), third parties thought through; "yes, build first version" (T-2279..T-2285). It replaces
  the 12-09 trial default's "no plugin layer now"; Go stays. Trial defaults, from `docs/research/plugin-system-advice.md`:
  the word is `obor plugin`; obor web runs them; only the owner, at a terminal, adds or updates one; a linked directory
  or a git repository pinned to a commit, no automatic update, no build step; secrets in a 0600 file; API 1 promises the
  manifest, the start and a short list of feed records; no sandbox yet (before the first plugin the owner has not read);
  machine-wide, a project never installs one; the phone notifier stays in `mods/` for the proof and ignores quiet hours.
- 2026-12-18 (trial default: owner said yes to the lead's proposal): **one desktop note when the terminal has been gone for 5 minutes**, naming the projects that wait for it, withdrawn when it is back (T-2276). Why: a restart on 12-17 left herdr down for 21 h and serve only logged it.
- 2026-12-17 (trial default): **docs writers get our own `writing-docs` skill**, written from `docs/research/writing-skills.md` (no public skill adopted as is), and **the skill owns the writing rules**: AGENTS.md points to it. Easy to change: it is one skill file and one AGENTS.md sentence.
- 2026-12-17 (owner): **docs are written by gemini** (`gemini:high`, gemini-4-neon), not deepseek: every task whose deliverable is docs text carries `Model: gemini:high`. The pre-v0.63.2 docs wave (T-2260, T-2261, T-2263..T-2265) runs on it; deepseek's T-2262 was discarded.
- 2026-12-16 (owner): **how a task lands is configurable**, `merge.style` `merge` (default, the worker's commit plus a
  `--no-ff` merge carrying the spec) or `squash` (one commit). The owner's reason: both commits usually show the same
  diff. T-2253.
- 2026-12-16 (trial default, from the owner's report): **no dialog note while the owner looks at the agent, for
  every agent** (the lead and roles too); the 60 s backstop while looking is dropped; "waits on you" notes are
  withdrawn once the wait ends. The owner's case: sony-lead's question got its note at 60 s while they typed the
  answer. T-2251.
- 2026-12-16 (owner): **a worker's dialog notifies right away unless the owner is looking at it.** Trial defaults
  (lead): lane agents only; a 5 s floor instead of 0, so a dialog that clears by itself does not flash; "looking" means
  the terminal's focused pane plus the frontmost app plus an unlocked, non-idle Mac, or a visible obor web view; when
  looking, `wait_delay` stays as the backstop; Rex never counts as looking. `docs/research/notify-focus.md`, T-2243,
  T-2244.
- 2026-12-16 (trial default): **a needs-you note is withdrawn once its needs-you ends** (Mac obor.app and Linux
  D-Bus; terminal toasts and osascript cannot). The owner's case: a note popped up while they typed that agent's
  answer, and stayed. Considered and not picked: a dialog whose screen changes restarts its wait. T-2238 (backends),
  T-2239 (serve).
- 2026-12-15 (trial default): **a Mac notification click focuses the project's terminal pane** (owner request via
  foksa-dev's lead; `docs/research/notify-click-terminal.md`): terminal by default, obor web as the fallback, Settings
  `notifications.click` switches; herdr's host app recorded at lead/serve start. T-2227..T-2230.
- 2026-12-15 (owner): **deepseek first again for medium and simple** (ember's free tier ended 12-15): ember is out of
  `agents.difficulty`; the order is deepseek (`opencode-go/deepseek-v4.1-flash`, OpenCode's picker names it "DeepSeek
  V4.1 Flash 1214"), then sonnet, then opus. The `ember` model entry stays for a `--model ember` run.
- 2026-12-13 (owner): **v0.60 quality wave** from three deep dives (`docs/plan/v0.60-quality.md`, the advisor's plan
  verified against the code): delete the scratch notification probe (`macos/probe/`, T-2214); **reset** the suite's
  `full_s` time caps from one measurement (T-2212; cleanup item B11's "drop" is not taken); **three deep dives only
  for this release**, later releases go back to two (`docs/agents/lead.md`). Trial default (lead's call in the plan):
  with no readable project name, an owner note is not shown and a log line names the root (T-2211).
- 2026-12-13 (owner asked for it; the route is a trial default): **a Settings page in obor web, notifications first**,
  with machine-wide settings (obor had none). Route: designer → both advisors on the full feature → tasks, nothing
  shipped before the owner sees the design (`docs/ui/settings-page.md`). Plan: `docs/plan/settings.md`.
  - (owner, against the recommendation) **the lead may write `~/.obor/settings.json`**; other roles are denied.
  - (owner, asked through axis-alies' lead, confirmed here) **notify the owner only when the owner has to act**:
    needs-you notes go to the owner only while no lead runs (`lead_handles_needs`, default true); idle and "lead
    waits on you" notes are off by default.
  - (trial defaults, picked as recommended) a 60 s default delay before a "waits on you" note; quiet hours in the
    first version (every day, a failed restart breaks through); the per-project kinds editor in the first version.
- 2026-12-13 (owner): **Ports: Linux first, Windows in view.** Platform-dependent code goes behind seams; what changes,
  changes for both platforms where it can. Windows-only work may be left out when it makes sense, but every such
  item goes into a backlog document. Desktop integration starts with notifications from the signed app (trial
  default: a click opens obor web on the page the notification is about); a menu bar icon and a GUI app come later.
  Linux terminal: hc first and Rex's server tested; not herdr (its CLI looks abandoned, no release in two months).
  Dependency `github.com/godbus/dbus` approved for Linux notifications, kept behind one adapter file so it can be
  phased out if a GUI app (Electrobun was named) takes notifications over.
  Plans go through two advisors: the advisor (Fable) and `astra_advisor` (astra:high, added 12-13 on the owner's ask).
- 2026-12-12 (owner asked for a less common port; the number is a trial default): **obor web listens on 6267**, not 8787
  (the default of wrangler and RStudio Server). The obor app asks obor to open the page, so no port is
  compiled into it.
- 2026-12-12 (owner): **a click on the obor app opens obor web**, and **one address, `/`: obor web decides what it
  shows**. With at least one project it opens as it is today; with none, a start page teaches the first steps. Trial
  defaults with it (`docs/ui/start-page.md`, `docs/research/start-page-plan.md`): the app starts obor web when it does
  not run, then opens it, so the installer starts nothing and the last uninstall still stops the page; the page stays
  on the steps until its reader leaves it; the steps are a section of README; no check of installed tools.
- 2026-12-12 (owner): macOS's background items must not show **the owner's personal name**; and **the app gets an icon
  before it is signed** (chosen against the default). Trial defaults with it (`docs/research/macos-app-name-plan.md`):
  the name `obor`, the identifier `dev.foksa.obor.app`, a visible empty app in `~/Applications`.
- 2026-12-11 (trial defaults, the owner took the advisor's recommendations, v0.56.0 plan M8): **agents are also denied
  `make ship`, `scripts/ship` and `scripts/sign sign|notarize`** (`sh scripts/sign --check` stays open); the owner runs
  `make ship` in his own terminal. **The Developer ID key asks at each signature** ("Allow", not "Always Allow"): the
  keychain is the real boundary, since a deny rule cannot see a wrapped command (accepted, DD-v0.56.0 M8 rest).
- 2026-12-11 (trial default, the owner took the recommendation): **agents may not sign or notarize** with the owner's
  keychain: `rules.deny_commands` denies `codesign --sign` (`-s`, combined short flags) and `notarytool submit` /
  `store-credentials` for every role, the lead included; verifying (`codesign --verify`, `-dv`, `notarytool info`)
  stays open. Signing is the owner's `make ship`.
- 2026-12-11 (trial defaults, the owner took the advisor's recommendations, `docs/research/macos-signing-plan.md`):
  **signed releases hold before the tag**: `make release` (lead) checks and builds, then stops; the owner's `make
  ship` signs, notarizes, takes the checksums, tags, moves main and publishes; only docs merge in between; `SIGN=0`
  keeps the unsigned release. **The code identifier is `dev.foksa.obor`** (changing it later re-announces every
  background item). launchd starts `~/.obor/bin/obor`, which hands over to the kit's shim (T-2114, T-2115).
- 2026-12-11 (owner): **Developer ID signing and notarization come first** for the macOS background-item banners
  and rows (the owner's Apple Developer payment is in process); the one-supervisor entry waits for its result.
  Replaces the same day's order (supervisor first).
- 2026-12-11 (owner): **macOS background items: one supervisor entry is the direction, designed after v0.55**
  (Gemini advisor's Phase 1; Fable checks it against the code, the plan comes back to the owner). A per-project
  launcher copy was rejected as a workaround. Developer ID signing (Phase 2) waits for Phase 1's result.
- 2026-12-11 (owner took the recommendation, trial default): **agy's own bookkeeping tools run without a prompt** on
  every agy start (`update_steps`, `manage_task` and the others a live probe confirms; not `ask_question`), as allow
  rules in the settings obor writes, like 12-08's probe dir. Cause: the deep dive asked the owner on each
  `update_steps`. T-2101.
  Mechanism (lead, same day, from T-2101's probe P17): the prompt came from obor's own hook answering `ask` for these
  tools; no agy allow rule overrides it. obor's hook now answers no opinion for the 8 bookkeeping tools (update_steps,
  manage_task, schedule, send_message, finish, define_subagent, manage_subagents, search_web); `ask_question` and
  `read_file` still ask. No settings rules.
  Correction (RV-390, same day): agy 1.5.29 reads that `{}` answer as a deny, so the tools were refused, not run;
  T-2111 finds the answer that runs them, proved by the tool's result.
- 2026-12-11 (owner): **subagents are a per-role setting for every role**, `agents.roles.<role>.subagents: true|false`
  (built-in roles, the worker and driver included, and custom ones); unset keeps the old default (off for worker,
  driver, integrator; on for the rest). This replaces 12-03's "the role-class rule (no subagents) stays in code". The
  switch applies on Claude, Codex, OpenCode (it had none) and pi; on agy, `invoke_subagent` is allowed where the
  role's switch is on, accepting that a subagent's session cannot be told from the agent's (owner's pick). Lead's
  reading (trial default): one value per role, not per kind; agy's `run_workflow`/`swarm` stay denied. T-2088..T-2090.
  Amended same day (owner, on RV-383 #1): an agy child also takes over the agent's session and inbox in obor, so
  agy's `invoke_subagent` is denied again for every role (T-2094) until a live probe finds a child-session binding
  (`docs/research/agy-child-session-binding.md`); then a task turns the switch back on for agy.
  Done same day: T-2095 binds a child to its root by `rootConversationId` (agy 1.5.29), so the switch works on agy
  again (fail-closed: no field → deny); T-2096 denies `agy agentapi new-conversation` (lead, trial default).
- 2026-12-09 (trial default, the owner took the recommendation): **the phone-push mod ships inside the kit in
  v0.53.0 and moves to its own repo later**, once the feed's event names are a documented, versioned contract (after
  the machine-wide feed, `obor events --all`); until then `docs/agents/integrations.md` names it the reference mod.
- 2026-12-09 (trial defaults, the owner took both recommendations): **opencode's background service is off on this
  Mac** (`"disabled": true` in `~/.config/opencode/service.json`, set by the lead; undo: delete the key), and **obor's
  Codex agents run with `-c history.persistence=none`** (obor-kit's `agents.kinds.codex.args`; the kit's seed for every
  project follows in a task), so obor's prompts stay out of the owner's Codex prompt history.
- 2026-12-09 (owner): **sessions obor starts are disposable, except the lead's**: workers, integrator, reviewer, deep
  dive, researcher, designer, every kind; obor deletes each right when obor is done with it, no grace period ("we still
  have git and obor tasks"). Reason: they fill the owner's CLI histories and disk (~2.8 GB measured 12-09), and a kept
  opencode session was resumed by opencode's service (12-09 incident). Trial default (owner took the recommendation):
  the advisor's sessions are disposable too. Mechanism per kind: `docs/research/disposable-sessions.md` (pending).
- 2026-12-09 (trial default, the owner took the advisor's recommendation): **Go stays; no Bun rewrite, no TypeScript
  plugin layer now** (`docs/research/bun-rewrite-advice.md`). Reopen when: someone outside the owner's projects wants
  an extension a script on today's points cannot do; three requests in a quarter need a decision inside serve; obor
  grows its own agent loop or TUI; the web app becomes the product (then `obor web` alone moves).
- 2026-12-09 (owner): **the first mod is a phone push on needs-you**, built as a TypeScript (Bun) script on today's
  extension points (the event feed, a custom role's verbs); what it cannot do specs the next extension point (the
  advisor's pick: event commands, `on.<step>` running a config command with the record on stdin). Integration verbs
  (B9) stay as the plugin door.
- 2026-12-09 (owner): **the agent kinds and `obor drive` stay** ("kinds and drive will stay"), pi included:
  cleanup candidates B4 and B6 are off the list. Said while weighing a Bun rewrite (advisor brief 12-09).
- 2026-12-08 (owner): **the agy kind allows a role agent's probe dir in the kit**, for every project that runs agy,
  not in one project's config ("that should be something every project that uses agy can allow"; T-2035). Lead's
  reading (trial default): always on, no per-project switch; the rules cover only the agent's own probe dir.
- 2026-12-08 (owner took the recommendation): **the question hook goes** with serve's question record, its proof and
  the per-kind question screen readers (T-2011): needs-you and the owner's notice still fire for a blocked agent,
  worded from the dialog's type, without the question's text. The kind protocol's `question` call (added in v0.51.0,
  optional) goes with it.
- 2026-12-08 (owner took the recommendation, release verdict R9): **no gate on the tailnet**: with `--listen`, every
  tailnet device has full control, Setup's `web.control` switch and the pause included; the release notes, the
  upgrade guide and README say so. Lead's reading (reversible, T-2005): a worker's Resume shows under the Terminal
  whenever the row has one.
- 2026-12-08 (owner kept the trial default): **a blocked integrator takes a dialog's keys and clicks from its web
  terminal**, as a blocked worker does; while working its terminal is view only ("keep it"). Also: multiply-game keeps
  web.control off until v0.51.0 reaches it ("can wait for update").
- 2026-12-08 (owner): **no requests to herdr's makers**: "Their focus is hc, herdr now only gets security updates".
  herdr's gaps (no input modes, no instance id, no env on agent.start) are worked around in obor or left; the mouse
  guess stays (one function after T-1999), herdr's control session is the reserve. Asked whether to plan a move to hc: **stay on herdr** (owner).
- 2026-12-08 (owner): **the keys face is deleted** ("delete keys-face, it is not worth that complexity"): the web
  answers a dialog only through the Terminal (keys and clicks typed into the pane). Goes: the Answer panel and its page
  parse, the stream's screen event, the screen route, the walk mark, the answer route and serve's action walk with
  `obor answer`'s action forms (verdict section 4, K1-K7). Lead's reading (reversible, trial default): `obor answer
  <agent> <keys>` (the plain keys form) stays; the question record and what the sidebar's needs-you and the owner's
  notices read stay. Supersedes the 12-07 "keys face stays for now".
- 2026-12-08 (trial default, lead at night on the terminal deep-dive verdict V4): **a blocked integrator takes a
  dialog's keys from its web terminal**, as a blocked worker does (the terminal follows the role table; T-1986). The
  other way: keep it view-only and take `Answer` from the integrator in `wire.Controls`. Keep or drop at the owner's
  next look. Also: the raw input path and the port reshape (verdict V23) wait on herdr exposing the pane's modes
  (owner's ask to herdr upstream); a refused click is dropped silently, a refused key still says why (V1).
- 2026-12-07 (owner, evening): **the Screen and Chat tabs go** ("we can remove screen and chat tabs from web, we
  don't need them anymore with terminal on web"): the agent page has Terminal (default) and History. Lead's reading
  (reversible): the slot shows under the terminal only for what the terminal cannot do (a stopped agent's Start, a
  needs-you task's Resume); the keys face's code stays, unused on screen, until the owner's phone check decides it
  (docked or deleted). The header's ⋯ menu goes whole (owner: "We can remove that ... menu also"). The Terminal
  view behaves as native ghostty does "only by passing events, not adding our logic on top" (owner; T-1980). T-1978 (page), T-1979 (Chat's
  server side), T-1980 (parity). The owner raised Claude Code's auto-compact to 700k, so `agents.handoff_tokens` 500k fires before it.
- 2026-12-07 (owner, after the phone test): **the Terminal replaces the Screen tab** ("Yes terminal replaces
  screen"): the agent page's view of the pane is the streamed real terminal (ghostty wasm, Fit, key bar); the Screen
  tab, its text frames and the page's reflow and screen parsing go. **The keys face stays for now**, "integrated
  better with the terminal screen if possible". The spike's follow-ups become the real build (BACKLOG: role-table
  input, Rex streamed, lazy chunk, hc exact text).
- 2026-12-07 (lead, reversible, on the deep-dive verdict row 1): **an existing `project.terminal` is read once as
  the upgrade**: while a project has no recorded terminal kind, the key is its kind, and the first serve start or
  `obor lead` records it; from then on the caller's terminal rule (owner 12-07) applies. Without it a Rex or hc
  project upgraded from v0.50 would run on herdr.
- 2026-12-07 (owner, against the recommendation to build pairing first): **obor web may listen on the Mac's
  Tailscale address, to test** ("Tailscale bind now to test"): `--listen` takes an address in Tailscale's range as
  well as loopback; no login, so every tailnet device gets the page's full control. LAN addresses stay refused.
  Pairing (a credential for writes) stays the way to open it wider.
- 2026-12-07 (trial default: owner took the recommendation, terminal spike): **a "Fit to this screen" toggle** in the
  Terminal view resizes that pane to the viewer's width while on, restoring it when turned off or the view closes
  ("having to scroll left and right is pain"). Narrows the 12-05 "no reflow by resizing the pane" to: never
  without the owner's toggle.
- 2026-12-07 (owner): **spike a real terminal in the agent console** (ghostty wasm streaming the pane from herdr,
  hc or Rex; typing goes to the pane; a toggle for navigation keys on the phone) before deciding anything: "Spike
  first, let me test it on mobile... might decide to keep also current impl if it is lot easier to use". The keys
  face stays as it is meanwhile; the form removal goes on (deletion only).
- 2026-12-07 (owner, trial 5): **one way to answer on the web: the keys face**, for every agent and dialog: "I don't
  want to keep and maintain 2 ways of doing things... use just one that supports all agents". The all-at-once
  question form (QuestionForm, the form walk and its rules, the `{question, answers}` request) goes; the keys face
  shows the posted question's descriptions where serve holds them. Supersedes the 12-06 form trial defaults (a tap
  only selects, Submit waits for every question).
- 2026-12-07 (owner, after `obor lead` typed in Rex started tunnel-game's lead in herdr): **a project runs in the
  terminal obor is called from**: "It should start in terminal it is called from always, unless there is obor already
  running for same project in other terminal". `project.terminal` no longer picks the terminal. Lead's reading
  (reversible): "obor running in another terminal" = any of the project's agents live in serve's current terminal;
  then the command says where and starts nothing.
- 2026-12-07 (owner, trial 5): **needs-you agents show in the sidebar** under the project's Lead item, only while they
  need the owner, one click to resolve ("so I can click on it and resolve it right away"). This narrows the 12-05
  "only a Lead link" decision: agents that need nothing still stay off the sidebar. Trial defaults (owner took the
  designer's and advisor's recommendations): projects that are not shown list their needs-you agents under their own
  row; the why word comes from what serve already holds (a proven question, else the dialog note's type).
- 2026-12-07 (owner, trial 5): **the keys face moves on by Enter**: "If on single choice enter moves to next screen it
  should behave same on multi choice with space to toggle"; an own answer's Send moves on, and nothing leaves Back or
  Next dead after it; Submit never sends a dialog with a question skipped. Trial defaults (lead, on the designer and
  advisor `docs/research/answer-rebuild-advice.md` revision b): Enter on an unanswered single choice picks the
  highlighted row, on an answered one it is Next; the page's arrow keys are the back/next actions, raw keys only under
  More keys; the unanswered check covers every action that closes the dialog; agy's own answer on a multi-select
  before the last question stays not offered.
- 2026-12-07 (owner, answer-rebuild questions): **the terminal always shows the agent's question**: "I don't want to
  have to move from terminal to web to answer". So no hook holds a question away from the terminal; every kind
  (Claude included) answers on the keys path (the question shown in the terminal, the web's answer typed as keys).
  Answer-by-hook (Claude `updatedInput`, T-1918) is not used in this wave. OpenCode on the keys path (trial default:
  owner took the recommendation). "Chat about this" sits under More keys (trial default). The lift of the lane
  worker's no-own-answer rule was tied to the hook path: moot while every kind is on keys.
- 2026-12-06 (owner, trial 4): **v0.51.0 is held** until the question flow is rebuilt and tested; the console fixes
  it carries wait for it (the lead had recommended releasing with the form switched off).
- 2026-12-06 (trial default: owner took the recommendation after trial 4, "stop fixing broken flow, let's implement
  this properly"): answering is rebuilt, not patched: Claude and OpenCode answer through their hook/plugin (no keys
  into the dialog) where the probe shows it works; agy and Codex keep keys; the designer redesigns the Answer panel,
  the fallback keypad included; browser tests drive the real page against scripted dialogs. Order: hook-answer probe
  → designer → advisor → tasks; the browser test harness starts at once. Supersedes the v0.51.0 scope cap above.
- 2026-12-06 (trial default: owner took the designer's recommendations, `docs/ui/agent-control.md` question form):
  a tap only selects, Submit always sends (also for one single-choice question); Submit waits until every question
  has an answer.
- 2026-12-06 (owner): **the console's scope is capped for v0.51.0**: speed (T-1896), lead first (T-1897), the
  question form from hook data answered by keys only (Claude, OpenCode, agy), one trial, release. Findings after
  T-1896 are batched into one fix wave. Deferred to BACKLOG: answer by hook, Codex hooks, tab jumps, further panel polish.
- 2026-12-06 (owner): **the web's question UI is built from the agent's own structured question** (hook or plugin
  data: questions, options, multi-select, free text), not from parsing the screen; research `docs/research/question-hooks.md`,
  then designer, advisor, tasks. T-1898 (tabs from the screen) dropped. pi has no built-in question tool: nothing to
  build there (owner 12-06).
- 2026-12-06 (owner): **"Needs you" is only for what blocks on the owner**: needs-you facts and agents at a dialog
  (a question). An agent's recorded wait (`obor idle --owner`) reads "waiting for you", a softer state outside every
  Needs you count. T-1888.
- 2026-12-06 (lead, reversible, on the advisor's verdict `docs/research/console-deep-dive-verdict.md` D-1, owner away):
  **the page answers a blocked integrator** (the Answer panel, text where its dialog takes one), as serve and the API
  already allow: a stalled integrator stalls the merge loop. Owner to keep or drop at trial 2.
- 2026-12-06 (lead, verdict D-2): for a stopped agent, `obor restart` is the CLI twin of the page's Start (it also
  stops a running agent, which the page's Start never does).
- 2026-12-05 (trial default: owner took the recommendation): **the second pre-release deep dive runs on `sol`
  (Codex)**, since agy no longer offers gemini. Owner 12-05: the console's deep dives focus on architecture (organisation,
  code in the right place, what can be simplified), brief `.obor/drafts/DD-console.md`.
- 2026-12-05 (owner, against the design's sidebar Agents group): **the sidebar holds only a Lead link under the
  project**; other agents are reached from the project page's list, the switcher and the jump box (it "pollutes the
  UI"). The lead is easy to reach: the sidebar's Lead item and the project page's Lead button. T-1867.
- 2026-12-05 (owner, against the design's desktop rail, board 9): **the agent page has no rail**: the agent's facts are
  in the header, its jobs, lines and sends in History; the Screen takes the console's full width (which also leaves
  less to reflow). T-1861.
- 2026-12-05 (trial default: owner took the recommendation, on probe T-1839 `docs/research/console-probes-reflow.md`
  "Push instead of poll"): **the Screen keeps the 1 s poll on every terminal; no push stream.** Only herdr has a
  documented push (`terminal session observe`, ~5 ms, silent at rest) and it would need a terminal emulator in obor
  over its ANSI increments; hc's is undocumented, Rex's untried. Revisit for the app's notifications.
- 2026-12-05 (owner, tried two Rex windows: shrinking one resized the other's content): **no real reflow by resizing
  the pane** on any terminal (no sized client, no "fit the pane to this panel" action): a resize disturbs every other
  view of the pane. The page's own reflow is the only narrow view; push vs poll stays open on its own.
- 2026-12-05 (owner, against the recommendation): **no font scaling of the Screen, also not a bounded desktop step**
  (advice `docs/research/narrow-screen-advice.md` option F, 10 px floor): the Screen stays at its size and the page's
  reflow handles any gap.
- 2026-12-05 (trial default: owner asked for a robust fix and the advisor's model was taken, `narrow-screen-advice.md`):
  every Screen row is blank, rule, grid or text; text rows wrap whether or not they join (held rows too); a list marker
  is a paragraph's prefix; the block has one horizontal scroller (only for a grid row wider than the panel); the
  agent page keeps one scroll area per region (the Screen's viewport, the History pane), the rail and History's
  prompts and drafts stop scrolling. Tasks T-1852, T-1853. Real reflow by pane size (hc, Rex) is parked with the push
  decision after T-1839.
- 2026-12-05 (owner): **"obor web carries no PTY stream" is a default from the advisor's recommendation, not an owner
  requirement**; it is reopened on probe T-1839's findings (push latency and cost per terminal, per-client size).
- 2026-12-05 (owner, lead's call on the rest): **the Screen on a narrow panel reflows plain paragraph rows** (rejoined where
  the TUI broke them at the pane's width, rewrapped at the panel's); boxes, tables, rules, painted rows and indented
  structure stay rows; text on one painted band (a prompt's background) joins and keeps its band (lead's call on the
  designer's question). Fit-to-width scaling is out (owner: text far too small on a phone); herdr offers no pane resize.
  Chat stays the phone's reading view. Designer sets the join rules, then a task.
- 2026-12-05 (trial default: owner took the recommendation, on the designer's styled-Screen sections of `docs/ui/agent-control.md`): the
  terminal surface stays dark in the light theme (colours as sent, 3:1 guard); a tapped link on a phone opens a sheet
  (URL, Open, Copy); the hidden input area leaves a thin bar with Show that quotes a terminal draft.
- 2026-12-05 (trial default: owner took the recommendation, on probe T-1812 `docs/research/console-probes-screen.md`): **The console's Screen is
  styled and hides the TUI's own input box, in this release.** A styled snapshot on the stream's existing poll, sent
  only when changed (herdr `pane.read` ansi, Rex `format` vt); hc stays text; printed URLs are linkified on every
  terminal, OSC 8 links shown where kept (Rex). Each kind's input area is told from text and hidden, the page's box
  being the input. No PTY stream. Designer first (`docs/ui/agent-control.md`), then tasks.
- 2026-12-05 (owner): **No typing in place on the web screen** (a web terminal streaming keys, as T3 Code's integrated
  terminal over a server-owned PTY): the page's prompt box stays the one input, and obor web keeps no PTY stream.
  The rendered screen may hide the TUI's own input area instead (part of N6), where probe T-1812 shows each kind's
  input rows can be told on screen; colours and links are decided on the same probe.
- 2026-12-05 (owner, on the designer's `docs/ui/agent-control.md`): **the agent page becomes the console the design
  draws, and ships complete, not as a first step.** Answering a dialog: choices read from the screen as buttons plus a
  keypad that always works. **Chat view (a message reader per kind) is in the first complete release and the phone's
  default view**; Screen stays for dialogs, desktop and as fallback. Owner prompts keep length only in serve's facts
  (the 3-day text retention stands). **A lane worker's dialog may be answered from the page** (a key into its pane,
  never typed text), widening "a lane worker gets screen, interrupt and resume". Lead's reversible calls on the rest:
  two-tap interrupt on a phone, the global top bar hidden on the agent page on a phone, hiding the TUI's chrome (N6)
  after Chat.
- 2026-12-05 (owner, on DD-v0.51.0 B1): **obor's writes trust the owner's OS user.** On loopback, obor web's write
  routes and serve's socket take a request from any process of that user, an agent's included. `web.control` switches
  the page's controls; it is no barrier to a local process. The guard's denials (`obor prompt`, `obor interrupt`) are
  best effort, as the terminal CLI rules are. After v0.51.0 a guard row denies an agent's shell command aimed at obor
  web's write routes; a credential an agent does not hold comes with pairing (task I), which decides whether loopback
  writes need it.
- 2026-12-05 (owner): **obor web styles the UI SDK way**: `@ui-sdk/core/web.css` themed by a `--ui-*` → obor token map
  in `web/src/app.css`; components keep only obor-specific tweaks against `data-slot` and state attributes (T-1782).
  UI SDK's bundle cost (Select ~150 KB raw, popup machinery shared by later popups) is accepted for its structure and
  reuse, and because agents build better with it.
- 2026-12-05 (lead, reversible, from RV-319): **The integrator is serve's job agent, as a lane worker is: `obor prompt`
  and `obor interrupt` refuse it** (code `integrator`, pointing at `obor resume`); an interrupted worker waits on the
  owner (no stall) until its next turn, `obor resume` or the task's end (T-1779).
- 2026-12-05 (trial default: owner took the recommendation, on `docs/research/web-control-advice.md`): **obor web becomes a control
  surface over one agent-session API in serve** (`/api/v1`, JSON + SSE; state from `internal/view`, the screen from
  `PaneOps.Recent`, every write a serve request with a CLI twin). **The owner's own prompt from the web is typed into
  the agent's pane, untagged** (an exception to "nothing types into the pane the owner writes in", which stays for
  obor's lines): a draft in the input stays, a blocked agent refuses it, serve ends the lead's owner-wait itself.
  Direct prompts go to the lead, role and drive agents; **a lane worker gets screen, interrupt and a resume box**
  (`ResumeReq`), never a typed side prompt. **obor web keeps a loopback-only bind**: the phone reaches it through the
  owner's Tailscale Serve or SSH tunnel; control is behind a config switch, off by default; device pairing only after
  the owner has used it. **The app is a separate product** (like herdr's app, for obor): a second client of the same
  API with its own UI; the TUIs stay the multiplexers agents run in, and the app controls them. So the API must
  cover what the web page does (not only sessions), and obor web carries no PTY stream.
- 2026-12-03 (owner, on `docs/research/hardcoded-settings.md` and the advisor's `docs/research/role-settings-and-efforts.md`): **A setting an agent CLI's release or the owner may change lives in config, never in code.** The permission, approval and sandbox flags move to `agents.kinds.<kind>.args` (T-1739; agy's `agentMode` T-1742: agy is not in use here but behaves as every kind). **A custom role takes its CLI's own flags, `agents.roles.<name>.args.<kind>`**, keyed by kind; the role-class rules (trim, no subagents, lane MCP) stay in code. **The Claude kind acts on `no_subagents`** (Claude workers, drive and integrator lose the subagent tools). **Efforts are read from each CLI** (help line or `codex debug models`, cached per binary), refused outside a list obor read, warned and passed when none could be read; no list in code.
- 2026-11-30 (owner, on `docs/research/internal-app-split.md`): **no feature-package split of `internal/app`** (no seam cuts a dependency: 73 of 75 files are one component, `App.mu` in 57 files). Instead: a test that holds "only a fold writes folded state", the activity reader moved out of the core into an adapter, and new features with records of their own start as a leaf (state, fold, queries). Revisit on the advice's section 6 triggers (suite back near 20 s, a second lock, the fold test failing in reviews, a feature leaving with its state).
- 2026-11-30 (owner): **Settings live at project level, never per lane; what an agent can do itself needs no knob.** Removed: per-lane keep-agent mode (`lanes.list`/`keep_agent`, unused by all eight projects; every lane starts a fresh agent per task), the `.obor/<kind>/*_override` files (projects use the CLI's own project config: `.codex/config.toml`, `opencode.json`, `.pi/settings.json`, `.claude/settings.json`), `agents.kinds.<kind>.job_note` (kit text, now the kind's) and kit kinds' `plugin` lines. Kept: obor's own policy for non-lead agents (trimmed user plugins and skills, project-only MCP servers for lane workers; pi the exception of 11-28), custom roles' write dirs, lane-wide `lanes.*` commands.
- 2026-11-28 (owner): **pi agents keep the user's own extensions, packages and skills**, workers and roles too: pi is a minimal harness whose extensions are its features, so the pi kind ignores `trim_user` (no `-ne`, no `--no-skills`) and is the documented exception to that rule. A project turns one off in its `.pi/settings.json` (`-path` entries; pi ranks the project's settings above the user's). obor's extension (`-e <kit>/pi/obor.js`) loads on every start. Its cost: the guard checks a call as obor's handler sees it; the user's extensions, shell prefix and `mcp.json` act after it or beside it (`docs/accepted.md` DD-v0.48.0 rows 5-6).
- 2026-11-27 (owner, on `docs/research/lead-feedback-idle-visual.md` B): **A visual check for UI/game tasks is the project's workflow, not obor's:** obor adds no `Visual:` spec section, worker line, gate step or image route; the capture-script recipe went to city-defender's lead.
- 2026-11-25 (lead, from `docs/research/internal-app-test-time.md`, reversible): **No in-memory store for `internal/app` tests for now.** It saves ~2.1 s of a 17.5 s run and is the only lever that changes what a unit test proves (WAL, `synchronous=FULL`, replay from the file); the levers that cost no proof run first (T-1590 wire deadlines, T-1591 rigs: own home + no per-tick config reload, T-1592 negative waits in bubbles; ~10.5 s together). Ask the owner only if the store becomes the largest remaining cost.
- 2026-11-25 (trial default: owner took the recommendation, on `docs/research/osc7501-architecture-advice.md` A1-A8): **OSC 7501 has one terminal-neutral home in obor**, `internal/progstatus` (the root record's `State`, `Kind`, `Msg`, `App`; its word, note and shown text), with the kind lookup in `agents.ByApp`; adapters only decode their wire into it, and `port.Pane` keeps `Status` + `Note` (T-1564). **On a terminal that relays 7501 (hc, Rex) it alone gives status and blocked**; no hook source, the screen only for the start's silent dialog (D3a revised). **One blocked-prompt guard in front of every terminal**, herdr included (`port.GuardPrompts`, T-1565). **obor's own record type, no OSC 7501 library** (only for an adapter that reads raw pane output, then `github.com/buildkite/osc7501`). **obor emits no 7501 for its own processes** (revisit for `make release`/`ship` run by hand in a terminal that shows it). **Rex: probe now** (`docs/research/rex-probes.md`), the adapter after its go; D4 stays the `rex` CLI, required on `PATH` (it ships inside the app bundle). The herdr TUI stays as it is (PR herdrdev/herdr#5172 unreviewed; no dependence on it). Plan: `docs/module-map.md` (the rex row) and `docs/research/rex-probes.md`.
- 2026-11-24 (owner, after foksa-dev's report and probe P12): **agy lane starts run `toolPermission: "always-proceed"` by default.** A lane's start (a worker's or the drive agent's, `strict_mcp`) names it in its `--settings` document and a project's override that names the key wins, because agy's allow rules cover no compound command's every part and its own dialog would ask for a lane's checks and read-only shell; obor's hooks, whose deny is final, stay the boundary. A lead's and a role's start set none of obor's own (a role's may still take the override's). obor-kit's `.obor/agy/settings_override.json` is deleted: it said only that default (T-1558).
- 2026-11-23 (lead, T-1539 hold): **A kind's start may clear a pane variable for that start alone:** an `env` entry with an empty value need not be among the manifest's `vars` (`docs/agents/kind-protocol.md`); a non-empty one still must. A clear only removes something from that start's own env, so nothing leaks between starts and no declared list is needed. OpenCode's lane start uses it for `OPENCODE_CONFIG_CONTENT`.
- 2026-11-23 (lead, from `docs/research/v0.45-deep-dives-advice.md`, within the owner's rules): **The lane MCP rule's Codex clause:** a lane's start refuses args (the type's or `agents.kinds.codex.args`) that set any key under `mcp_servers`, obor's own server included (T-1525; the kit's start passes obor's server itself). **OpenCode's inline config (`OPENCODE_CONFIG_CONTENT`) is a user layer:** a lane's start clears it (next wave W3), so "none of the user's" holds for OpenCode too. **The kit kinds' link-in:** the live conformance tier runs the linked path, not the built binaries (with the transition cleanup C1). **agy's live tier** also lists each tool the CLI offers that the transport has no row for, as a WARN (W4). Docs kept while current applied: `docs/UPGRADE-v0.44.md`, the v0.44 release notes and the v0.44/v0.44.1 advice docs removed.
- 2026-11-22 (lead, from `docs/research/v0.44.1-deep-dives-advice.md`, within the owner's rules): **obor's rules for agy tools live in the guard, not the transport** (T-1515): the transport maps and gives agy's reason (`tool_name: "unguarded"`); the guard denies an agent with a role, never a role-less session in the main checkout or a stopped project. This restates T-1502's entry (no scope, no place); BACKLOG's "agy subagents for some roles" becomes a guard row per role. **The nightly agy tier records agy's version only after a green run.** "Declared MCP servers" stays four reads (lane copy for Claude/Codex/OpenCode, main checkout for agy) until protocol prep lets the manifest name the file. Kit kinds' link-in goes before more work on the process path.
- 2026-11-22 (owner): **Docs are kept only while current.** Release notes and upgrade guides: the current release's and minor's only (the tags and GitHub releases keep older ones). Research and plans: deleted once their outcome is recorded (decisions, design, accepted, merged tasks) and nothing living cites them, as deep dives are. First sweep: T-1514.
- 2026-11-22 (owner): **Every kind's lane workers (worker, drive) use the project's declared MCP servers plus obor's, none of the user's**; the lead and role agents keep every server. Each kind by its CLI's own switch: Claude's strict MCP file gains the project's approved `.mcp.json` servers (T-1506), Codex `-c mcp_servers.<name>.enabled=false` for user servers the project does not define (T-1507), OpenCode `{"disabled": true}` in the generated config (T-1508); agy has no switch, so the guard (T-1503).
- 2026-11-22 (owner, after probe P13): **agy lane workers call only the project's MCP servers** (those in its committed `.agents/mcp_config.json`, obor's among them; owner's follow-up the same evening): the guard denies a lane-bound role's `call_mcp_tool`/resource call to any other server (T-1503), as a Claude lane starts with obor's server only; the lead and role agents keep the user's servers. This is the "switch" D2 waited for, for MCP; the user's agy plugins otherwise still load. obor's agy hook matches every tool, denies `run_workflow`/`swarm` (scripts obor cannot guard) and any tool it does not know by name (T-1502).
- 2026-11-22 (owner, after `docs/research/v0.44-deep-dives-advice.md`): **The kit's own kinds are linked into obor** and answer the kind protocol in process (`plugin.Local`), revising D5's "into plugin binaries": no `obor-kind-*` release assets after one transition release; a third-party kind still runs as an external command over the same protocol, and one static conformance row runs a kit kind as a built binary so that path stays tested. D5's order stands (codex, then claude, after agy has run in lanes for a few days). **A non-gating nightly line runs agy's live conformance tier when `agy --version` changed since its last run.** **Two deep dives before each release (Opus, then agy blind to it; the advisor verifies both)** until the new kinds settle; v0.44.0 waits on T-1485 (agy deliver runs only agy) and T-1486 (OpenCode plugin fails closed, resumed inbox, children).
- 2026-11-22 (owner): **A deep dive's files are deleted once its fix wave is verified**, as a review's are at its close; anything worth keeping goes to `docs/research/` first (`docs/reviews/` is gitignored, so no copy survives). The 22 old deep dives and one-off reviews were deleted the same day; their decisions live here and in `docs/accepted.md`.
- 2026-11-22 (owner, after probe P12): **agy's own allow rules where they work**: every agy start allows `command(obor)` (T-1482); an agy lead runs plain auto mode with the project's rules and never takes the override's `toolPermission` (T-1483; ~11-36 s per obor call, no prompts); obor-kit's agy workers keep `always-proceed` + hooks, since rules cannot fix their sandboxed first attempts (git in a linked worktree, socket tests fail and the model does not retry).
- 2026-11-22 (owner, after the agy lead acceptance): **a project's `.obor/agy/settings_override.json` applies to an agy lead too** (T-1480); the lead keeps the user's own settings untrimmed, the override is laid over them as for the other agents.
- 2026-11-22 (owner, after the first agy lane T-1472 stopped twice on agy's auto-mode permission dialog): **obor-kit's agy agents run `toolPermission: "always-proceed"`** (`.obor/agy/settings_override.json`), allowed by D1 now that agy runs obor's hooks (T-1463): obor's guard, whose deny is final, stays the boundary, as for Claude lanes.
- 2026-11-22 (lead, from probe P11, within the owner's D1): **an agy lead runs plain auto mode too.** agy's auto mode re-runs a sandbox-refused command with `BypassSandbox` and its reviewer approves socket, network and outside-workspace commands with no prompt (destructive ones ask), so no `toolPermission: "always-proceed"` is needed for a lead or obor-kit's lanes; it stays a project override. The kind protocol's `start` gains `check` (T-1467: a start request that is config validate's effort check).
- 2026-11-22 (owner, after `docs/research/opencode-lead-probes.md`, T-1465): **The OpenCode lead is built now, beside agy**: resume and context size, then acting on hook answers, then an inbox in obor's OpenCode plugin (a socket per session, `session.prompt`), so an OpenCode lead's lines are posted and an idle lead is woken, as Claude's. **First non-Claude leads: both, OpenCode first** (its acceptance in a scratch project first, agy's once its hooks and the sandbox question P11 land); supersedes the earlier "agy first".
- 2026-11-22 (trial default: owner took the recommendation, after the agy probes `docs/research/agy-probes.md` and the revised advice): **agy wiring (D2): committed `.agents/mcp_config.json` (later `.agents/hooks.json`) naming `obor` by PATH**, written by `obor setup agents`, protected; no kit-shipped agy plugin, no `--add-dir`, nothing user-level; agy agents keep loading the user's own agy plugins until a switch is found. **Mode (D1): auto for every agent but a lead**, set as `agentMode` in the start's `--settings` file; a project widens the sandbox in `.obor/agy/settings_override.json` (allow rules), `toolPermission: "always-proceed"` only once agy runs obor's hooks. **P7 counts as passed: agy is the first non-Claude lead on the lesser mode** (lines through hooks), push via `agentapi` after. **Trust (D7): a lane follows the main checkout** (the kind adds the lane dir to the start's `trustedWorkspaces` when the project root is in the user's saved list).
- 2026-11-22 (trial default: owner took the recommendation, on the advisor's `docs/research/agent-kinds-advice.md`): **agy becomes a plugin kind like kinds/opencode**, behind live probes (T-1458) and protocol prep (T-1459); the kind's fixed args (D1) and wiring/trim (D2) go to the owner with the probe answers. **Lines to a lead with no inbox (D3): a stated lesser mode is allowed**: lines arrive through its hooks at the next prompt or turn end; an idle lead is reached by `obor status` and the needs-you notice. **First non-Claude lead (D4): agy if probe P7 (`agentapi send-message`) passes, else OpenCode**, in a scratch project first. **Extraction (D5): codex, then claude, into plugin binaries after agy has run in lanes for a few days**, each one task that moves the kind and deletes the compiled package; the review's standalone `BuildStart`/interface slimming is not done.
- 2026-11-21 (owner, on the architectural review triage `docs/research/architectural-review-triage.md`): **Test cuts buy time, not lines**: the `cmd/obor` pass, then `internal/setup` (the slow packages); the internal/app rig collapse, `launch_test.go` tables and a Go release harness stay LATER. **`tests/budget` stays** with its caps (the review's reporter-only proposal rejected). Triage tasks A-H run (T-1446..T-1453).
- 2026-11-21 (owner: "that table should be external, I don't want to rebuild obor to add atra"; "config only is ok"): **The model table lives in config: `agents.models` is the only one** (T-1442). Every name (levels, roles, `Model:`, `--model`) resolves from config; `obor init` writes the detected kinds' models from a starter list; the upgrade writes entries for the former built-ins a config uses. Versions and variants are plain entries (name = the project's label, id = what the CLI takes). Reverses 11-09's "the built-in model table stays" and `config.DifficultyDefault` as a run-time source.
- 2026-11-21 (owner: "We don't use role agents that often to cap cpu... integrator runs no tests, other are used sporadically"): **No CPU cap for role agents.** Their start env stays as it is.
- 2026-11-21 (owner: "with herd core support it makes sense to make tests independent of terminal"): **TP-9 and TP-10 run**: internal/app's test files speak the rig only (T-1439), then the rig runs on a terminal-neutral `testkit.Term` (T-1440); herdr and its fake stay only in the three boundary files.
- 2026-11-21 (owner, T-1425): **`internal/testkit` git_procs cap 6 → 45.** Its new tests compare a cached setup with one git builds (30 git a run, ×1.5); the cache cuts 494 git across seven packages. Same day (owner): the checks test plan (`docs/research/checks-test-seam-advice.md`, tasks A-G on the existing `gitIO` port) runs after the T-1425..T-1428 wave.
- 2026-11-21 Check CPUs: 2 per heavy check, lanes and gates alike (owner: "2 was ok before both for lanes and gates"); `checks.cpus_per_check` 5 → 2, `lanes.cpus` stays 2, two heavy checks at once. TP-3 closed with no code change.
- 2026-11-20 (owner: "yes, run refactors, after that plan tests"; `docs/reviews/DD-architecture-2026-11-20.md`, Fable): **The deep dive's waves A-D run**: A cheap fixes (T-1393..T-1397), B one placement rule (T-1398..T-1400), C one start flow (T-1401, T-1402), D the config in serve (T-1403, T-1404), in that order. Then the tests are planned (finding 5: core tests on a neutral fake, the rig split).
- 2026-11-20 (owner: "no, that seems fragile"): **obor does not unset `HERDR_ENV` to keep herdr from resuming its panes.** herdr 0.9.5 has no per-workspace or per-pane restore switch (docs: only the global `[session] resume_agents_on_restore`); hiding obor's panes from herdr's integration hooks was the one per-pane route, rejected. The global line stays required on herdr.
- 2026-11-20 (owner's goal: "I just want to run obor init in empty folder, either in herdr or hc, and everything should be done automatically"; the how is a trial default: owner took the plan `docs/research/init-flow-advice.md`): **`obor init` is the one command for a new project**: it picks the terminal it is typed in (`--terminal` overrides; both running and the caller outside → herdr with a line), makes one commit, and ends by starting the lead, in the calling pane when that pane is alone in its tab. `obor lead` with no config runs init. Init asks nothing; the lead asks one Keep/Change question on the models and lanes. Claude's trust dialog stays. T-1386..T-1390.
- 2026-11-20 (owner, after the hc trial: "hc as opt in, I'll make something there that can serve as test run"): **hc stays opt-in; obor-kit stays on herdr.** The owner tries hc on a new project of their own as the next test run. Herdr stays the default (HD2 unchanged).
- 2026-11-20 (owner: "can we make them with names same like in herdr?" → yes; supersedes HD8's "no tabs or splits made by obor"): **On hc projects obor lays out herdr-app like herdr**: a space named after the project, a lead-only tab, lane and role tabs named as on herdr, made through herdr-app's documented commands (`herdr-app do space.new/tab.new/space.rename/tab.rename`, `herdr-app commands`), each terminal placed by the labels `herdr.space`/`herdr.tab` (P7, herdr-app's skill). With the window closed terminals run on and keep their labels; obor names the tabs once the window answers. herdr-app is a second surface beside hc: its own fake, contract and version check.
- 2026-11-20 (owner, on the advisor's plan (its facts in `docs/research/hc-probes.md`), all as recommended): **herdr-core (hc) becomes a second terminal adapter**, chosen per project by `project.terminal: "hc"`; herdr stays the default; replacing herdr only at Stop C's criteria (HD2). Start now although the 10-30 triggers are not all met, bounded: step 0 probe (T-1351) and step 1 start split (T-1350) first, Stop A on a no-go (HD1). On hc, hc's relayed OSC 7501 status, its guarded send and its events are the terminal's facts; obor owns the kind, session and start proof; herdr unchanged and the week-long status comparison on herdr dropped (HD3). Blocked only from hc's status, never the screen (HD4, reconfirmed after P1). Kept shell terminal per pane with the start typed at it (HD5). No notifications at first (HD6). Experimental, hc >= 0.1.21, live tier does not gate (HD7). Lanes watched in herdr-app or `hc attach`, no tabs; `--tab`/`--new-tab` refused on hc (HD8, reconfirmed after P7). Serve starts a down core from a scrubbed env and never restarts or stops a running one (HD9).
- 2026-11-20 (owner, lead session start: "Lift the pause"): **Feature work resumes** (ends the 11-12 pause). First picks: C1 old store migrations out (T-1347), a reminder line for role agents done an hour with no open work (T-1348, owner idea 11-13), a worker `merge_preview` tool (T-1349, knight-tour-web report #5). A1 steps 3-4 still wait (decided after C1, on the check-then-act findings).
- 2026-11-13 (owner: "I want lead tab to contain lead only… tabs for lanes, tabs for roles"): **obor places panes by kind.** The lead's tab holds only the lead (never split, even with `--tab`). Lanes go to lane-only tabs and roles to role-only tabs, a full tab opening another of its kind. This is the default with no flag (T-1316), so the lead never has to move panes. Asked during the feature pause, as the owner's own request.
- 2026-11-12 (owner: "I will pause features, let me use obor for a while first"): **Feature work paused.** The owner uses obor in their projects to find what needs changing; no new feature or consolidation task is proposed or dispatched until they say. Still done without asking: fixes for nightly RED and bugs the owner reports. C1 (store migrations, DD-v0.35 group 1) waits for the owner, not for 11-16.
- 2026-11-10 (owner, axis-alies' `obor run --after` proposal): no serve-run jobs. A lead runs a long job as its own agent's background process (completion notice; obor's Stop hook keeps the turn open) and answers the idle line with `obor idle "<job> running"`.
- 2026-11-10 (owner): a worker's question asked in its own UI (question tool, dialog) reaches the lead as serve's needs-you{blocked} at once, with the pane's text (T-1227). No worker-text rule against question tools: only a hook could enforce it, so it would not be reliable. Revisit if every kind can deny the tool by hook.
- 2026-11-10 (owner: "5h limit is same for both opus and fable"): **Opus is no fallback for Fable's 5-hour limit**: both draw on the same Claude 5h window, so a hit stops every Claude agent alike; switching roles or levels from fable to opus buys nothing. When it hits: resume the stopped jobs after the reset (`obor resume`); non-Claude models (deepseek, Codex) keep running.
- 2026-11-10 (owner: "why inventing new structure for what we already have provided?"; supersedes the same day's `agents.overrides` {settings, off}): **User-settings overrides are native files merged over the user's own** (JSON Merge Patch; TOML the same): `.obor/claude/settings_override.json`, `.obor/claude/claude_override.json`, `.obor/codex/config_override.toml`, `.obor/codex/hooks_override.json`, `.obor/opencode/opencode_override.json` (owner: the kind in the path, the purpose in the name, nothing twice). For non-lead agents, after the default that switches the user's plugins and skills off; no per-role files until a project needs them. T-1217.
- 2026-11-10 (owner, docs/research/user-settings-overrides.md): **One override layer for user settings, in v0.35.** Config `agents.overrides.<kind>` = `{settings: <the kind's native keys>, off: {hooks, plugins, skills, mcp}}` (matched by a substring of the user's own entry), a role's `overrides` laid over the kind's. Claude non-lead agents always load the user's `settings.json` copy with the overrides applied (`--setting-sources project,local` + a `--settings` file in `.obor/state`, the project winning per entry; the owner's design): the user's plugins and skills off by default, hooks, env and the rest kept; user `CLAUDE.md`/rules/skills and claude.ai synced skills do not reach them (the owner has none of the first two). Codex `-c` keys incl. `hooks.state`; OpenCode a merged `OPENCODE_CONFIG`. The lead is never trimmed. T-1211's per-key skill switch goes.
- 2026-11-10 (owner: "we should override global settings, but accept what is not overridden… it is thinking now, but who knows what else can be in future"; DD-v0.35 F1, F2): **The user-scope trim overrides, it does not drop a source.** obor switches off the user's plugins and skills by name (Claude `--settings` `enabledPlugins` false and `skillOverrides` off, the project winning per entry; Codex feature keys and `skills.config`); every other user setting (env, hooks, statusLine, …) applies. Replaces `--setting-sources project,local` (T-1211). Rule for later: never drop a whole settings layer to remove a few entries.
- 2026-11-10 (owner: "I'm only one using this, and only active project using it is axis-allies, so we can remove most of that logic"): **Backwards compatibility is kept only for obor-kit and axis-alies at their current state** (run, and upgrade from the last release). Code for older versions or other adopters (old config shapes and migration, old record shapes, mixed-version tolerance, kept-one-release warnings) goes; the DD-v0.35 deep dive inventories it with a deletion order. Supersedes "old record shapes never go" where a store reset or log snapshot for these two projects is cheaper.
- 2026-11-10 (owner: "I don't want to have to change skill, I'd rather change agent or config"): **Per-role skills, when built, are chosen in config, never in a skill's own files**: `agents.roles.<role>.skills` lists the project skills a role uses; a skill some role lists is hidden from roles that do not list it, a skill no role lists stays visible to all; obor hides per kind at start (Claude `skillOverrides`, Codex `skills.config`, OpenCode `permissions`; docs/research/agent-skills-scope.md §4, §9 2B).
- 2026-11-10 (owner, docs/research/agent-skills-scope.md §9): **Agent skills scope 1A**: every agent but a lead starts without the owner's user-level plugins, skills and hooks, on all three kinds (Claude `--setting-sources project,local`, Codex `-c features.plugins/apps=false`, `skills.bundled.enabled=false`, OpenCode `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1`); opt-out through `agents.kinds.<kind>.args` or the project's Codex config. Losing herdr's `agent_session` on trimmed Claude panes is accepted (cross-check only). Per-role project skills: 2A, one tree, the role text names them (docs only). T-1201.
- 2026-11-10 (owner): **Fable stays first for hard tasks after the usage resets end** (`fable:medium`, then `opus:high`; deep dive and integrator on Fable). Out of quota: `obor pause --model fable`.
- 2026-11-10 (owner: "skill should not care about history… models recently started putting previous states in places they do not belong, like skills and code comments"): **Text says what is, never what was** (AGENTS.md prime directive): skills, role texts, templates, design.md, help and code comments carry no previous states; history in git, decisions, CHANGELOG, UPGRADE guides. Sweeps: T-1180 (texts), T-1181 (Go production comments). Owner same day: **no task or review ids in comments, skills or design docs either** ("what does T-331 mean to me or a new agent"); ids stay in commit subjects, decisions, reviews, BACKLOG.
- 2026-11-11 (owner): **Every milestone deep dive sweeps `docs/accepted.md`**: each line GONE / FIXED (deleted by the lead) / CHEAP (into the milestone's fix wave) / KEEP; role text `templates/agents/deep-dive.md`. A one-off sweep of the 80 lines now (researcher, `docs/research/accepted-sweep.md`).
- 2026-11-11 (owner, advisor `docs/research/start-identity-advice.md`): **Start identity: serve's identity table is the only answer to "does X run, and where"; launch's `Locate` asks it before any stop, label, env line or session record.** O1 serve down: an unaccounted live agent in the project blocks a start that adds one. O2 herdr's agent name is read once at the decision, the weakest claim, never by the table. O3 `obor restart X` restarts X in a relabelled pane and puts its label back. O4 `docs/design.md` drops "the CLI's pane lookup works while serve is down". Tasks A-D (T-1260..T-1263), one wave, no release between C and D.
- 2026-11-11 (owner: "I used fable limit reset... switch workers and roles back to opus, use fable as advisor only"): **hard = `opus:high` only, integrator `opus:medium`, deep dive `opus:high`; Fable is the advisor's only** (reverses the 11-10 Fable lines). The running deep dive (DD-v0.38, done) and fixed models in specs (`Model:` lines) are unchanged.
- 2026-11-11 (owner): **Terminal plan steps 1-5 now** (T-1245..T-1249): herdr cleaned out of the core, no behaviour change. Steps 6+ wait for a decided second terminal; D3 open. Lead, reversible: one terminal per project via the existing `project.terminal` (D1 as recommended), since step 1's selector needs a shape.
- 2026-11-11 (owner): **The test budget fails on git processes and TMPDIR leftovers only; a package over its time cap is a warning line**, not a red check. Whole-package wall time varies about 2x run to run on the owner's Mac (internal/setup 15-33 s, no single slow test); git counts are steady. Time caps stay in tests/budget.json as the warning's threshold. T-1241.
- 2026-11-11 (trial default: owner took the recommendation): **A1 steps 3-4 are decided after C1 (11-16+), on the check-then-act findings, not on the nightly's race count.** The race detector cannot see that family (every access is under `a.mu`); 11-11's 23 reports were serve's shared log writer (22) and an unlocked test call (1), fixed in T-1236. The race line stays as a regression check.
- 2026-11-10 (owner): **deep dive `fable:medium`, integrator `fable:low`** (were opus:high, opus:medium), with the hard level's fable:medium, to use Fable resets.
- 2026-11-10 (owner, Fable /improve audit, docs/research/improve-plans.md): **obor stops claiming Linux** until a machine or CI tests it (plan 004; T-1172). **Built now:** plans 001-003 (T-1169 nightly race line, T-1170 web Host check on every route without `--allow-host`, T-1171 module-map drift) and architecture ideas A1 step 2 (in-process test rig + synctest), A5 (version skew in status), A7 (accepted findings out of BACKLOG), A8 (serve flags agent CLI/herdr version changes); the advisor writes their plans (005-008).
- 2026-11-10 (owner: "use fable:medium before opus high for high difficulty tasks", to spend Fable usage resets): **`agents.difficulty.hard` = `fable:medium`, then `opus:high`.** Fable out of quota: `obor pause --model fable --for <h> "<why>"` and hard tasks fall to opus:high.
- 2026-11-09 (lead, RV-171; reverses the v0.32 promise): **A kit-shipped agent kind (OpenCode) runs the kit's binary when `agents.kinds.<kind>.plugin` is unset, permanently**, like the built-in model table: no validate warning, no refusal. Dropping it (T-1153) spread one condition over several refusal paths for no user gain.
- 2026-11-09 (owner, DD-tests-v0.33-verify): **`tests/budget.json`'s `obor/tests/budget` cap is 3 s** (measured 1.2-2.0 s; 0.9 s breached in every run). Raised in T-1144.
- 2026-11-09 (owner: "no model names there", "who knows how much stuff like this is hidden"; lead settled the rest by the advisor's recommendations, docs/research/undecided-behaviour-audit.md §1): **obor stamps no model or agent names onto commits** (attribution and metadata; a spec or report that is about a model keeps its words — content is not redacted, RV-164 #1): `merge.trailer` deleted (T-1103), the merged spec loses its `Model:` line and the lane commit its `Implemented by …` line (T-1112); obor-kit's `.claude/settings.json` turns Claude Code's commit/PR attribution off. Public history is left as it is (no second rewrite). "No model names in public" reaches commit messages and example text obor copies into other repos (`<model>[:<effort>]`); the built-in model table stays. obor's commits keep `--no-verify`, and init/README say so. Every obor agent runs in `--permission-mode auto` (lanes need it). A person with no obor role may `git push`; the block is for agents. Serve's own pane restore replaces the herdr plugin `obor.events`. The level lists have one source, `config.DifficultyDefault`. The fixed clocks and counts (quiet worker 10+10 min, idle 30 min, needs-you 30/60 min, 2 sendbacks, 3 step failures, …) and the 5 GiB disk floor stay constants. Projects share one machine-wide heavy-check limit. obor-kit's own review vocabulary leaves serve's reviewer brief. The kind protocol's user-config install path goes.
- 2026-11-09 (owner: "config looks all over the place"): **Config shape 2** as docs/research/config-shape.md §2-4: 10 top-level groups (`project`, `lanes`, `agents`, `rules`, `merge`, `nightly`, `commands`, `checks`, `reviews`, `version`), the seven fixed-name commands in their groups, `merge.by_path`, the §3 renames; serve rewrites and commits each project's config once at its first start on the new version, the old shape read for one minor release, then refused.
- 2026-11-09 (owner): **Stored data: a passing step leaves nothing but the fact it passed; a task's logs go when the task ends; nightly failure logs stay until the step's next pass; no age retention for logs.** Ended tasks' events are pruned 30 days on (T-1089); prompts kept 3 days.
- 2026-11-09 (owner, docs/research/check-commands-deletion.md): **`commands.baseline`, `gate` and `e2e` are deleted in v0.32** (T-1083), with a validate WARN until v0.34 when a config still names one unused. Lead (DD-v0.32 #1, T-1081): **a config key this obor does not know is a WARN for every command, hook, reader and serve; only `obor config validate` (and the merge guard) is strict.** Removed keys need no `any` field for runtime safety; v0.29's two go.
- 2026-11-09 (owner; reverses 11-07 "promotion kept for obor-kit"): **Promotion (T-974) is deleted** with `branches.promote`, `merge.promote_weight`, `merge.weights`, `OBOR_PROMOTION` and `tools/affected --direct` (T-1076). Its reason, ~10-min lane tests, is gone (lane median 40.5 s, nightly full suite 218 s); `main` moves at release; the nightly tests the target's head. `branches.main` stays.
- 2026-11-09 (lead, owner asked for it; docs/research/adopter-test-flow-advice.md option A): **An adopter's default test flow is two clocks: the merge check per merge (`commands.check` = what every merge must pass, a few minutes) and the nightly on `main` (`check` + `check_milestone`).** Promotion stays unset and is not offered to adopters; `obor init` writes `merge.nightly_at: "02:00"` (T-1075). If an adopter asks for a green ref: first decouple `after_merge` from promotion, then `branches.promote`, never renaming `main`.
- 2026-11-08 (owner): **Organize internal/app: tests beside their code, then app-split steps 7 and 6.** internal/app had 210 files (60 production, 150 test; 106 test files named after a bug, not a production file). (1) Every test moves to its production file's `_test.go` / `_ext_test.go`, a move only: same `go test -list`, nothing deleted or merged (T-1065; cmd/obor the same, T-1068). (2) docs/research/app-split-deep-dive.md step 7, identity `registry` → own package (T-1066), then step 6, the outbox state and fold → own package (T-1067); the merge-loop core stays one package (deep dive §6). (3) `dispatch.go` (1,384 lines) split by concern within the package after 6/7.
- 2026-11-08 (owner): **A reference kind plugin is a second Go binary.** OpenCode leaves the obor binary as `kinds/opencode/` (its own Go main in the kit repo), built by `make build` into `dist/obor-kind-opencode` and shipped in the release beside `obor`; `opencode/obor.js` stays its hook transport. Not shell + jq (keeps "bin/obor is the only bash"), not left compiled in (the protocol must be proven out of process). Plan step 9b.
- 2026-11-08 (owner): **Agent start params: native files first.** obor passes only what it needs to work (its MCP server, the session id or resume, the prompt, a sandboxed kind's write dirs); its policy choices (lane workers' `--strict-mcp-config`, T-770; `remoteControlAtStartup`/`autoMemoryEnabled` off; Codex's update check off) become defaults a project can override; a project customizes each agent through that CLI's own project files (`.claude/settings.json`, `.mcp.json`, `opencode.json`, Codex's project config if it has one), which every lane gets as a worktree of the repo. Research first (each CLI's project config and precedence against obor's flags), then a spec, with plan step 9 (kind plugin protocol). Rules approved 11-08 (docs/research/agent-project-config.md): a policy flag is passed only when the start dir's committed CLI file does not set its key (Claude strict MCP dropped when `.claude/settings.json` pre-approves project MCP servers; Claude `--settings` keys; Codex update check and `-s`); validate warns on an OpenCode `obor` MCP entry and Claude `disableAllHooks` (T-1033).
- 2026-11-08 (owner): **The nightly empties the Go build cache; a slower first compile beats gigabytes on disk.** `make trim-go-cache` deletes every cache entry, not by age (at 18-25 GB every file had been used within 48 h, so the 48 h trim freed nothing). During the day `-trimpath` on every Go command keeps one entry per package instead of one per worktree (T-1027).
- 2026-11-08 (owner): **Workers run unit tests only, once a package is split.** Integration tests (real git, the herdr fake's socket, a built binary) go in files with `//go:build integration`; a plain `go test ./<pkg>/...` runs the unit tests, which is what an agent runs while it works. Every check that gates or measures (`make check`, `check-affected`, retest, vet, deadcode, the budget) passes `-tags integration` (T-1014). The tag replaces `-short`/`testkit.Slow` at plan step 14; until a package is split, `-short` stays.
- 2026-11-08 (owner): **Target architecture accepted** (docs/plan/architecture-target.md): Go stays; agent kinds and integrations become out-of-process plugins, terminal and workflow compiled-in adapters chosen by config; the 14-step migration order, steps 1-4 (test fixtures, NewDir, checks.Scratch decide/do split, lane free in one place) first. Tag v0.30.0 cut before it.
- 2026-11-08 (owner): **Data and architecture passes are a standing part of the process.** Short agent tasks put data wherever it fits nearest; no rule prevents that, so the entities (Task, Lane, Step, Agent, …) are re-encapsulated by regular optimization passes, not only when something breaks. First pass: the research of 11-08 (docs/research/architecture-inventory.md, data-model.md).
- 2026-11-08 (owner): **Direction: obor's core is agent automation; the rest becomes pluggable or configurable.** Core: automate agents, cut chatter, do what agents forget (keep a reviewer open while findings are open, watch idle jobs). Pluggable, in the owner's order: other agent kinds; the terminal layer (herdr, herdr-core or another); integrations such as Jira (take a task, brief the lead, update the ticket). Configurable: the git workflow (feature branches, pull requests, not only merge-to-main), one lane with a long task list as well as N parallel lanes, the gate (obor-kit's `-short`/affected/budget tiers are its own policy, not the kit's). Owner's concern: mixed responsibilities grew, and Go may make plugins harder (lead: out-of-process plugins are language-neutral; the language is judged after the boundary is designed). Not designed yet.
- 2026-11-08 (lead, RV-139 verify §1): **A lane runs the `-short` tier whatever its classes; the full Go suite runs at the nightly** (and before a release). After T-1003 a lane of several classes runs each class's check (Go: `check-affected -short`) instead of the full `make check`, also with promotion off: the same tier a Go-only lane already had. A full lane (unmatched path, full class) runs `make check` plus the checks of classes marked `with_full` (release, web; T-1007). Merge-path tests over 1 s stay in `-short` with a cap in `tests/budget.json` (T-1004 rev 5).
- 2026-11-07 (owner): **Review before promotion, weighted batches.** `main` moves only to a commit with a GREEN full suite and covered by a closed review; the promotion trigger requests that review; it replaces the lead's every-~3-merges count. A batch is weighed by `Difficulty` (`merge.weights`, default simple 1 · medium 2 · hard 3; `merge.promote_weight` 6). T-974 rev 2.
- 2026-11-07 (owner): **Every Go process in a lane runs on 2 cores** (`slots.lane_cpus: 2`: `GOMAXPROCS`, `GOFLAGS=-p` in the lane's launch env, all agent kinds; serve's lane test step the same; T-963). `slots.max: 4` once T-961 merges. Workers' own tests stay plain `go test`, now bounded.
- 2026-11-07 (owner): **Merge flow rework, designed now** (supersedes waiting for phase 0's numbers): tests run in each task's lane before submit, in parallel; the merge slot only merges + compiles onto staging (no re-gate or re-review on a move); the full suite runs once per staging→main promotion; the integrator reviews a task's diff once. Plan: docs/plan/merge-flow-rework.md (advisor). Queued tasks finish; no new dispatches until the plan is in.
- 2026-11-07 (owner, docs/research/branching-advice.md): **One `staging` branch, promoted to `main` by serve; no feature branches.** Tasks merge into staging through a fast gate; serve runs the full suite every N merges (default 6) or when idle and fast-forwards main on green; a red promotion re-runs its failing tests, then one needs-you naming the culprit, main stays. Phase 0 first (gate tier: `-short` skips the >=1 s tests of cmd/obor, internal/checks, internal/setup in check-affected; make check and the nightly unchanged; T-954, T-957), then phase 1 (staging + promotion) after 3-4 days of gate numbers. Feature branches only if a case asks to drop a feature as a whole.
- 2026-11-07 (owner): **Agent-neutral changes first.** A saving or fix that only works for one agent kind (e.g. Claude Code's MCP `alwaysLoad` to skip the ToolSearch before `job_next`) is not taken; kinds are swappable per role. Jobs stay by fetch (docs/research/job-in-first-prompt-advice.md: job-in-prompt or herdr events as delivery proof add a transport per kind and delete nothing).
- 2026-11-07 (owner, docs/research/herdr-usage-deep-dive.md H8): **obor stops renaming herdr agents back** when herdr drops a name (T-952); obor addresses panes by id. A human addressing a worker by name after a long first turn may get agent_not_found.
- 2026-11-05 (owner, docs/research/merge-without-regate.md option C): **A clean move re-runs only the compile
  steps**: no shared file and neither side `full` → build, gofmt, vet, deadcode with `OBOR_MOVED=1`, no `go test`;
  merge `partial` (T-914). Cause: 11-05 had 41 moved re-gates (~140 of ~490 serial gate minutes); in 12 days 165
  moved re-gates caught no real break, their 15 reds were load-timing tests. ~+15 prod lines, accepted against the
  milestone rule for ~90 gate minutes a day. Option D (never re-gate + post-merge check of main) only after a slip.
- 2026-11-05 (owner): **A drive is for new work only; the take-over goes** (`obor drive <T-xx>` on a worker's task,
  T-751/T-852): the owner drives to work interactively with an agent on something new, never to take over a running
  task. `obor drive <name>` and a drive's own retry stay; S1(a) (serve continues a take-over) is moot. T-912 deletes
  it. **Log snapshot at upgrade: parked** (adopted, then parked the same evening on the advisor's numbers,
  docs/research/log-snapshot.md: T-869 left ~60 prod / ~150 test compat lines; the snapshot costs ~+160, so ~+90 net
  against the milestone's net-negative rule). Revisit when compat branches pass ~300 prod lines or a shape change
  needs it; the design (archived column, schema 12, per-task fold check) stands.
- 2026-11-05 (owner): **The lead keeps `docs/observations.md`**: a curated list (under ~40 lines) of patterns about
  obor and how we work (circles, load, wrong premises, traps), read at session start and rewritten at each handoff,
  so a fresh session starts with the last one's experience. BACKLOG's Handoff is rewritten to one current entry.
- 2026-11-05 (lead, T-877 trial's pass mark): **The official MCP Go SDK is adopted.** internal/mcp −220 production
  lines; live conformance against the real `obor mcp` on each kind's shipped launch (T-898, T-910; re-run by the lead
  for RV-122): codex 10/0 (CX-L4 through its normal tool discovery), claude 14/0 (CC-L7), opencode 10/0/1 skip (OC-L6).
- 2026-11-05 (owner): **obor-kit workers test only their packages before `task_done`** (`docs/agents/worker.md`):
  no `obor run check_affected` in a lane; the gate runs the class check once. Cause: a worker's class check (the full
  suite when its change hits `merge.affected_full`) ran beside the gates and the gate ran it again (its receipt is
  reused only on an unmoved target). Also seen: herdr 0.9.5 back at ~100% CPU 43 min after its restart, in its own
  loop (`pending_agent_resume_candidates`, `next_headless_loop_deadline_with_git_refresh`), not obor's API calls:
  a herdr report (sample in the lead's scratchpad), fewer stale workspaces may help.
- 2026-11-05 (owner): **Milestone cut for v0.28**: the gate/flake fixes, RV-121's fix, the live MCP check and the
  pause gap close it; the data-model, encapsulation and kit-specific tasks move to the next milestone, where each task
  must be net-negative in production lines or say why; no new surveys until v0.28 ships. Cause: prod lines flat and
  tests +2k since v0.27.1 while the queue grew from ~7 to ~25 tasks in one afternoon of surveys.
- 2026-11-05 (owner, docs/research/kit-specific-logic.md): **obor-kit's own development leaves the product.** The
  kit's release/Makefile/install tests move to `tests/release/` (T-902), `obor projects --notify` becomes a loop in
  `scripts/ship` (T-903), shipped text names no kit things and the config example is neutral (T-904), kit-config
  tests leave product packages (in T-901). **`obor flakes` stays and says it reads Go test output.** **The guard's
  Go load-run rule becomes a config deny list** (`guards.deny_commands`, T-905; obor-kit's config carries the Go rule).
  Go cache probe in serve's low-disk line: later (BACKLOG).
- 2026-11-05 (owner): **Gates: re-gate a moved candidate only on overlap** (T-900; ~38 gates for ~10 merges today,
  most of the load behind the flaky reds); non-Go files run only the checks that read them instead of the full suite:
  **in obor-kit's config + Makefile, not in obor's Go code** (owner: `internal/affected` stays as is; T-901 replaces T-899). **Go's test cache stays off** in gates for now (its inputs miss herdr, CLIs and sockets); revisit with
  numbers after T-899/T-900.
- 2026-11-05 (lead, T-877): **The official MCP Go SDK is adopted on trial** (c9b9eae: internal/mcp −220 production
  lines; v1.8.0; binary +1.9 MB). The live conformance it passed runs a stub MCP server, so the real server against
  real clients is proven by T-898 (correction 11-05 evening: workers' and the integrator's MCP server is the installed
  kit, `~/.obor/kit/bin/obor`, not main's binary, so no agent uses the SDK server before a release; T-898 must pass
  before v0.28 ships) and by (a live case against the real `obor mcp`). A failure there → revert c9b9eae as a task.
- 2026-11-05 (lead, from T-876's numbers; owner left it to them): **synctest stays at the pilot.** One test moved
  (`TestTurnFailsAtItsDeadline` 8.8 s → 0.25 s); the other target was already gone (T-872). The remaining slow waits
  (4.0 + 3.0 + 1.5 s) and the 11-05 load flakes (cmd/obor process and socket tests) need a live unix socket, where the
  bubble's clock stalls; a dialer seam in `wire` would be a production change for ~8.5 s of test time. Revisit only if
  a seam comes for another reason.
- 2026-11-05 (owner, DD-encapsulation): **Serve ships its predicates; readers while it is down read a projection.**
  Reviews (reviewer and integrator) also ask "does a client decide something from a state string that serve knows?
  then serve ships the predicate"; docs/design.md "Change rules" 7: a hook reading serve's state while serve may be
  down reads a column serve projects, never a query re-folding `events`. Tasks T-892..T-896 and amendments to T-883,
  T-885, T-888, T-891 from docs/reviews/DD-encapsulation.md.
- 2026-11-05 (owner): **Reviews ask about copied data.** The reviewer's briefs and the integrator's review ask "does
  it add a field or type that copies data another type already holds? name the owner type" (docs/design.md "Change
  rules" 6; integrator: sendback unless a real boundary or the spec says why). Cause: one task had five shapes in
  `internal/view` (a queued task lost its title); Fable's advice named it (items 6-7) but the combined plan had no task
  for it. T-883 gives the view one `Task`; the researcher surveys the rest (docs/research/data-model.md); T-884 puts
  the question into serve's brief text.
- 2026-11-05 (owner, library-adoption-proposal-2026-11-05.md): **try `testing/synctest`** (test-only pilot, T-876)
  and **the official MCP Go SDK** (trial, T-877: new dependency approved for it; adopted only if `internal/mcp` shrinks
  and all three kinds' live conformance passes). Not now: go-workflows (two recovery systems during a migration;
  workflow versioning repeats the old-record-shape problem), Cobra (T-873 removes the usage duplication; needs a
  policy exception).
- 2026-11-05 (owner, after DD-architecture + Fable's combined plan): **Change rules adopted** (docs/design.md "Change
  rules"): three guarantees (kernel / rule / refusal; judgments are standing obligations) with the rule tier's
  written failure mode (an action may run twice or a pass late after a crash); every spec carries `Guarantee:`,
  `Replaces:`, `Adds:`; no by-hand twins; compat branches expire by store census; reviews ask what was made
  redundant. **Go stays; no rewrite.** Plan waves A..J in docs/research/architecture-advice-fable.md "Combined plan",
  pilot A first (idle on a generic rule pass, net negative in one review round, else the rule-tier waves stop).
  **Drive/land stays for good** (out of the census). **`obor stop --force` drops nothing** (open tasks continue at
  `obor start`). **Idle ping and `obor idle` stay**, rebuilt as rules. `obor review verify` by hand goes (rule 4).
  Open: S1(a) serve starts the drive agent after the stop (changes where the drive pane opens).
- 2026-11-05 (owner): **The merge hold stays deleted** (T-853 removed it; replaces the 11-02 T-718 decision "merges
  wait while the reviewer or deep dive works"): the reviewer reads its own pinned worktree, so merges go on during a
  review and fall into the next review's scope. The lead had folded the deletion into E2's spec without asking; asked
  and confirmed afterwards.
- 2026-11-05 (owner): **Flow simplifications first, all four at once**: T-850 serve runs a review's fix round
  (`obor review fix`, close refused until verified); T-851 (E1, no integrator review) **dropped the same morning**: the
  integrator's reviews sent back ~39 of ~487 merges since 10-25 with real findings and it resolves every conflict; T-852 move/drop/take-over answer first, the stop is a loop
  step (E3); T-853 reviewer, deep dive and integrator out of the main checkout (owner: the worktree move
  simplifies enough; a smart model keeps looking at every merge; the integrator gets its own worktree, not the scratch), merge hold deleted (E2, partly reverses
  T-718; a serve-owned worktree at the reviewed head answers T-718's staleness).
- 2026-11-04 (owner): **The store opens schema 9 and newer** (`upgradeFrom` 9; T-840): an older store upgrades through
  v0.24 first. **setup's retire step for the old global opencode entry goes** (T-835): no machine has it; the next
  release notes say how to remove it by hand.
- 2026-11-04 (owner): **Wave 4 is S2, not S1** (S1 landed in T-775: `verbs` column, `mtask.may`, `p.busy`): a needs-you
  becomes a block on the phase (T-827, opus:high, case → test table, golden replay first). **Test pruning starts with a
  measured survey** (T-828, `docs/research/test-pruning.md`), then pruning tasks split by package. **Lanes stay 4**:
  flakes are fixed as they show up.
- 2026-11-04 (owner): **Spec changes reach a worker only at task_done**: the early spec-change line (T-819/T-821) is
  deleted (7 review findings in two rounds); `obor spec set --note` and the task_done refusal against an older spec
  rev stay (T-824). v0.25.1 waits for it.
- 2026-11-04 (owner): **P8 and P6 go ahead** (docs/research/agent-driver-deep-dive.md; probes in T-804's live run):
  an agent's identity env stays a typed export (herdr's agent.start takes only args, so no `env` prefix), but one
  registry of obor's vars: each start unsets every one it does not set (T-812, with obor.js keeping the identity vars: OC-L2); obor chooses a Claude agent's session id and uses the
  recorded transcript path (T-813). Codex (reviews only) keeps its `lsof` session lookup; opencode keeps its plugin's.
  crouton removed from config (trial not worth it).
- 2026-11-04 (owner): **Custom roles per project**: one `roles.<name>` row in config plus `docs/agents/<name>.md`, so
  the owner can ask the lead to create one (T-801). Main checkout, git read-only, write list from the row, briefed like
  advisor/researcher; no lanes or jobs. Revises the 11-03 removal of `agents.<name>` (one lookup, not a second key).
- 2026-11-04 (owner): **Agent-driver plan** (docs/research/agent-driver-deep-dive.md): after v0.25, wave 4a (herdr
  protocol >= 22 with a schema check, Codex efforts, the resume wake through `agent.prompt`), then the conformance
  suite (static tier nightly, live tier per kind on a version change), then the probed proposals by their results.
  Approved once their probes pass: opencode MCP + plugin registered per launch (setup removes the global entry and
  link; P1) and Codex `--no-daemon` (P3).
- 2026-11-04 (owner): **No push rule in the kit's lead skill.** axis-alies' "push at every wave end and handoff when
  allow_push names you" stays that project's own practice (its docs/agents/lead.md), not the kit's default.
- 2026-11-03 (owner): **Consolidation, not features.** obor's features are enough; next work simplifies the workflow
  and makes upgrades safe (deep dive DD-consolidation). herdr and the agent CLIs are core; npm stays for Svelte.
  Answers on the survey: drop `obor monitor` (obor web and `obor status` remain); remove the `agents.<name>` config
  key (roles cover advisor, researcher, triage); delete the one-time `setup migrate` code in v0.25 (one-time migration
  code lives one minor release); keep `obor lead` and `obor restart` as they are. Claude lane workers and drives start
  with `--strict-mcp-config` built in (T-770).
- 2026-11-03 (owner): **Config names models directly** (T-765, T-766): `difficulty` levels and `roles` are
  `<model>[:<effort>]` refs (built-in model table; optional `kinds` defaults and `models` overrides), `lanes` is a count
  (L-01…), no lane types and no caps. A level's first model is the default; later ones when a spec's `Model:` line names
  them or the first is paused (`obor pause --model`). Old configs: `obor setup migrate` once, then refused. Replaces
  lane types (T-721…T-724) and `lane_types.<type>.max` (2026-11-02 entry).
- 2026-11-03 (owner): **obor web moves to Svelte 5 + TypeScript + Vite** (redesign, drive T-760): sources in `web/`,
  `make web` builds into `internal/web/dist/` (committed, `go:embed`, marked generated and `-diff`), so `go build`,
  `make check` and the gate stay Node-free; a Go test fails when dist is stale against `web/`; page tests move to
  Vitest (skipped without node). Replaces T-667's standard-library, no-build-step page. `POST /api/config` takes a
  batch (validated together, all or nothing, one commit). Lead's caveat: a second toolchain and npm dependencies
  (supply chain, upgrades) in a tool that was Go-only; keep dependencies to Svelte/Vite/Vitest.
- 2026-11-02 (owner): **`lane_types.<type>.max` caps worker tasks only**: open dispatches of the type; role agents
  (lead, integrator, reviewer, deep dive, advisor, researcher) never count, at dispatch or in `obor setup pane`
  (RV-88 #7 showed three opus roles leaving one opus slot under `max: 4`). T-738 (dispatch), T-740 (setup, docs).
- 2026-11-02 (lead): **Reviewer and deep dive start only through `obor brief`** (RV-86 #1b, T-734): `obor restart
  <reviewer|deep-dive> --prompt` is refused, so serve's admission (wait for a publish, then hold merges) comes before
  the role reads the main checkout. A fresh start is `obor restart <agent> --stop`, then `obor brief`. Docs: T-735.
- 2026-11-02 (owner): **Lanes become a pool** (docs/research/untyped-lanes-advice-fable.md): untyped lanes, the task's
  `Type:`/`Difficulty:` picks model and effort per dispatch, worktrees reused, caps per type at dispatch; T-721..T-724
  after the current wave; obor-kit then runs L-01..L-04 untyped, no pinned lane (Codex only for reviews now). Until
  then `opus` is last in medium and simple. **Checks wait while the machine is overloaded** (T-720). **Self re-exec**
  of serve, monitor, web (T-719, Fable's advice); ship only notifies leads (T-715). **Reviewer and deep dive in the main
  checkout, merges wait while they work** (T-718). **At most two review rounds per feature.**
- 2026-11-02 (owner): **opencode model/variant via obor's plugin, for obor only** (no separate project, no picker:
  people have `/model`, `/effort`): T-703 probes `ctx.session.switchModel` on a real pane and, if it holds, replaces
  the per-agent `XDG_STATE_HOME` workaround (docs/research/opencode-model-selection.md). **Researcher role**: Sonnet,
  main checkout (no worktree), writes `docs/research/` only (T-704); research may also run on a worker lane when the
  result should be reviewed; subagents only for quick lookups in the lead's turn.
- 2026-11-02 (owner): **internal/app split**: deep dive steps 1-5 (docs/research/app-split-deep-dive.md) as T-690..T-694
  on Sonnet (owner: Sonnet instead of DeepSeek), after T-686/T-689; steps 6-7 not now; aliases removed in a later
  task. **Spec `Type:` line** (T-689): an optional lane type beside `Difficulty:`, preferred at dispatch, else the
  level's first free lane.
- 2026-11-02 (owner): **Gemini codebase review** (docs/research/codebase-performance-and-test-review.md) judged by Fable
  (docs/research/codebase-review-advice-fable.md; its 'proj split still to do' is wrong: T-600/T-610/T-615 did it).
  Gate time is the slowest package plus 15 s waits on a missing serve, not fixtures or sleeps: T-685 (short test
  deadlines), then T-686 (`t.Parallel()` in internal/app); T-687 three small cleanups. Rejected: guard emulator cut,
  stop/wake removal (false premise), lane-state caching, review-as-task, LOC-driven test consolidation, indexes and
  O(N) `Owned` (not measurable). Monitor caching dropped (measured 1.2-1.7 % CPU). Next architecture step: a deep dive
  on splitting internal/app into packages (owner decides on its proposal). Open: herdr at ~100 % CPU, cause unknown.
- 2026-11-01 (owner): **Monitoring is the next need** ("the kit is in great part feature complete, but I need
  monitoring: not only what is going on but also what is queued"); the 10-24 web-UI deferral is lifted. One read
  model `internal/view` feeds `obor status --json`, the monitor and `obor web` (read-only, localhost, stdlib, all
  projects); serve records prompt texts (`prompts` table); the monitor stays plain ANSI with a modern look ("like what
  we have in agents"), no Bubble Tea; `obor show` and herdr sidebar metadata not now. Wave T-664..T-668; advice
  docs/research/monitor-ui-advice-fable.md.
- 2026-11-01 (owner): **T-604 reversed**: a report's open questions go to the integrator's review job again; it
  decides in-goal ones and holds the rest for the lead (T-649). The lead-before-review hold sent 7 questions to the
  lead in a day, 5 answered "keep as built"; its token saving was not real. Planner/coordinator split: not now; the
  cheap fixes first (T-649..T-652, docs/research/planner-coordinator-advice-fable.md), then measure.
- 2026-10-31 (owner): LICENSE is MIT.
- (owner 2026-10-31, architectural review Part 3) **Token cuts:** the integrator starts fresh per job, still Opus,
  and its review job carries the diff when it is ≤ 15 KB (T-602); workers get their role text inside the job and do not
  repeat the report after `task_done` (T-603); a report with open questions goes to the lead before the integrator's
  review (T-604). Not now: auto-accepting simple tasks, per-task token accounting, merging main on sendback.
- (owner 2026-10-31) **Structure debt is worth fixing without a bug behind it**: a big shared struct "makes every new
  feature harder to navigate, more error prone, and more token intensive". The architectural review's #4 (split
  `internal/app`'s `proj`: registry, outbox, folded vs live state) is in, as behaviour-preserving hard steps.
- (owner 2026-10-30) **Public history: re-root local main.** v0.16.0 is one orphan commit holding main's tree; local
  `main` moves onto it and is pushed to `foksa/obor-kit`; every later commit pushes normally. The old history stays
  local under tag `pre-public` (`git log pre-public` for history and blame before v0.16). Commits use the GitHub
  noreply email (`git config user.email` in this repo, set 10-30), not the personal one.
- (owner 2026-10-30) **Rename everything to obor-kit** ("it is not herd kit anymore"): folder `~/Work/obor-kit` (lanes `~/Work/obor-kit-wt`), project name `obor-kit`, prefix `ob` (`ob-lead`, `ob-int`, `ob-sol`, `ob-fable`, `ob-o-01` …). By hand, everything stopped, after the RV-62 fixes (T-582..T-584) are merged and verified; the public fresh-history `foksa/obor-kit` is cut right after.
- (owner 2026-10-30) **Publishing obor-kit:** public `foksa/obor-kit` starts from a fresh one-commit history of the tree at v0.16 (the full history, with every deleted review and research note, stays local only). The herd-kit lead may push (`guards.allow_push: [herd-lead]`).
- (owner 2026-10-30) **No old docs in the tree** (before the repo goes public): reviews stay in the reviewer's worktree and close with an empty `RV-xx closed · <sha>` commit; `docs/reviews/` (INDEX, AR-01), `docs/research/`, done phase plans and old UPGRADE guides deleted. Kept: BACKLOG, contracts (design, state-model, module-map), `docs/agents/`, the current phase plan, the newest UPGRADE guide, this file. Git keeps the rest.
- (owner 2026-10-30) **Phase 7 plan accepted** (`docs/plan/phase-7.md`, advice whole): names `obor`/`obor-kit`/`.obor`/`OBOR_*`; public GitHub repo + Releases (docs go public with it); install `~/.obor/kit` + `~/.local/bin/obor`; launchd per project; no kit pin, `herd.version` deleted; v0.16 rename+migrate+install, v0.17 init+launchd+cleanup.
- (owner 2026-10-30) **herd is renamed obor** (Serbian: a corral/pen; `herd` is one letter from `herdr`): command, plugin, `.herd/`, `HERD_*`, skills; first task of phase 7, before publishing. No npm, Homebrew or GitHub CLI by that name (checked 10-30).
- (owner 2026-10-30) **Phase 7 = easy onboarding + a serve that outlives herdr** (`docs/plan/phase-7-draft.md`): install herd, `herd init` (no questions; installs the plugin itself), `herd lead`; serve as a launchd service. axis-maps is the first project set up this way.
- (owner 2026-10-30) **Codex starts skip its update menu** (T-570): herd's Codex bridge adds `-c check_for_update_on_startup=false` to every start; the owner's own Codex sessions keep the check.
- (owner 2026-10-30) **Stopped agents continue by themselves** (T-568 workers, T-569 role agents): serve wakes an agent stopped on a usage limit after the reset; still stopped 30 min after the wake → an alarm.
- (owner 2026-10-29) **`herd lead` starts fresh by default** (T-553); `--resume` continues the last session.
- (owner 2026-10-29) **Dispatch by difficulty** (T-538): each spec carries `Difficulty: hard|medium|simple`; config maps levels to lane types (default hard: opus; medium: sonnet, deepseek; simple: deepseek, luna); herd picks the first free lane, else the task waits (never steps up); Haiku only via `--types`.
- (owner 2026-10-28, AR-01) **Fewer documents.** Specs go into the merge commit's message instead of
  `docs/tasks/` (C4; reverses phase 3's file, keeps its reasons: the accept binds to the reviewed rev, git shows the
  spec beside its merge); `docs/tasks/` is deleted once that ships. A review's files leave the tree when its verify
  approves; `docs/reviews/INDEX.md` keeps one line. Unread docs (13 research notes, UPGRADE v0.6–v0.11, adoption
  plan, BRIEF.md, done phase plans 3–4, the daily-plan trial) deleted; git keeps them. One serve per project (S2, T-522;
  reverses T-415): socket in the project, `herd send` dials it, old kit route kept as a fallback until v0.14.
- (owner 2026-10-28) **v0.13.0 tagged** (phase 5 complete).
- (owner 2026-10-28) **No v0.12.1**: T-497's fix sits on the post-split code (RV-52-verify backport check); axis-alies
  gets T-497, T-502, T-503 with **v0.13.0** at the end of phase 5. **Quota line:** the owner does not need it; add it for the lead in phase 6 with context % (same source:
  Claude Code's status-line JSON).
- (owner 2026-10-28) **The per-file guard goes** (T-496): no "Files you may touch" enforcement; worktree boundary, git
  denies, the headless ban and protected files stay (a spec unlocks a protected file by exact path). Settled in the
  rebuild plan 2026-10-24 but kept by phase 3 without asking; owner: "the most toxic feature we had".
- (owner 2026-10-28) **Phase 5 = split, agent bridges and cleanup before the UI** (`docs/plan/phase-5.md`): one
  `agents.Kind` interface, a bridge per kind (Claude, Codex, opencode; Cursor dropped, re-added later as the
  architecture test); identity in serve; nothing typed into Claude panes (briefs, lines and job wakes over the inbox).
  UI inside herdr = phase 6; cutover = phase 7.
- (owner 2026-10-28) **Nothing types into the pane the owner writes in** (the lead's). Phase 4 broke this: the herd
  mod that knew the owner's draft went (T-466) and serve's lines to the lead were typed instead; the reason the mod
  existed lived only in BACKLOG Concerns. An idle lead must still be woken when it needs to know something; screen
  reading (T-484) dropped. Merge status: only when the owner asks.
- (owner 2026-10-28) **Parallel work:** fix waves are split by files, not by source (lead skill "Split by files");
  a dispatch reply names lanes still idle (T-483). Splitting `internal/app` into smaller files: phase 5.
- (owner 2026-10-28) **Brief completion stays observation-based** (herdr status: worked, then idle): it works for
  every agent kind; a Stop hook would cover Claude only, so no `herd done` and no hook path beside it. Panes are found
  by herdr name, else label (T-480).
- (owner 2026-10-28) **`herd lead` is back** (T-479): `herd lead [--fresh]`, resumes by default.
- (lead 2026-10-28, owner did not object) **Removed config keys** WARN for two minor versions, then are unknown keys.
- (owner 2026-10-27 evening) **Phase 4 directions** (`docs/plan/phase-4.md`, end): CLI, no lead MCP tools; queue →
  `herd dispatch --after`; `herd tell` replaced by serve-delivered `herd send` (lead↔lead) in phase 4; the lead is told
  when a role pane finishes; no lead work overnight; STATUS.md folded here and into BACKLOG.md; headless ban in the
  guard; auto-memory for the lead pane only; `herd pause` kept as a serve request; quota line not approved.
- (user 2026-10-27 ~12:40) **Phase 3 task list approved** (docs/plan/phase-3.md, T-433..T-441) with DeepSeek instead of Sonnet for P3-0/P3-2a/P3-6 and reminder rows kept in the tasks table until phase 4; done file goes entirely. **Advisor runs in auto mode** (was plan mode) and writes its own answer file.
- (user 2026-10-27 ~12:10) **Phase 3 store = SQLite** (owner's decision; modernc.org/sqlite, cgo-free, under the AGENTS.md dependency policy). Not up for advisor review.
- (user 2026-10-27 ~07:40) **One herd serve per kit install** (T-415): the stable kit and the dev kit each run their own serve; axis-alies stays on stable. **Claude Code's auto-mode setup dialog off** machine-wide: `skillOverrides["auto-mode-setup"]="off"` in ~/.claude/settings.json (it took T-413's typed jobs twice, in hk-s1 and hk-int).
- (user 2026-10-27) **Dependency policy** (build-vs-buy §5) in AGENTS.md: stdlib first; a dependency only when it implements a published spec or a database engine herd would otherwise write, cgo-free, pinned; new ones need the owner. `go mod tidy` done; `govulncheck@v1.1.4` runs as nightly `check_milestone` (0 reachable vulns at 6648feb). **No Claude Code background agents** for lanes (spike declined; herd stays on herdr panes). **axis-alies moves to serve** before the next stable release: T-413 writes docs/UPGRADE-v0.10.md as its change list (Q155 sends it). **Codex lanes C-02, C-03, C-04 removed** (clean, tasks merged; worktrees, state files, roster rows gone).
- (user 2026-10-25 ~11:50) **MCP agent registration OK** (T-375): plugin `.mcp.json` for Claude, Codex `-c mcp_servers.herd.*` launch args (no config.toml edit), `herd setup opencode-plugin` writes the OpenCode `mcp.herd` entry, wake as the first CLI prompt arg; all behind `mcp.jobs` (default off).
- (user 2026-10-25 ~08:45) **Test config keys OK:** `slots.cpus` (default cores / slots.max) and `merge.receipt_max_age` (default 86400 s) for T-349. **Model tiers:** Opus hard, Sonnet + DeepSeek medium, Haiku only for small tasks under 100k tokens.
- (user 2026-10-24 ~21:50) **Change-based merge gate:** per merge `go test` only on affected packages (changed + their importers); full suite nightly and before a release tag (T-347). Lead: no more load runs / `-count=N` loops in specs unless the task is about a load-only failure.
- (user 2026-10-24 ~19:45) **The app owns the scratch:** after RV-37 verify-2 (third round on "a result means the effect happened": #6 archive read branch, #7 resume loses job auth, #8 index.lock → final HOLD), the merge loop's git side is rewritten natively for the app, each step idempotent from scratch, no reuse of the stateful legacy merge helpers. Chosen over one more fix round and over handing merging to `herd merge`. Live cutover waits for it. Design + task split from hk-fable first.
- (lead 2026-10-24, reversible) T-336 open questions: the done file absent→present is the only resume from a loop needs-you for phase 2; a non-terminal "hold for the owner" verb, job delivery timers (rows 7–8, 31) and a scratch reset on replay after SIGKILL go into one follow-up loop task before the old routing is deleted; a red gate after `resolved` keeps dropping the resolution (the next attempt gets a new resolve job).
Older decisions: `docs/decisions.md` (read on demand). New ones here; move them there at a wave end.
- 2026-10-13 (lead, T-205 worker concern): Stop's unpaused combined path (role reason + stale inbox) appends the inbox line on every role-reason block — intended: the agent is blocked by its role reason anyway, the line costs no extra block and keeps it informed; the ledger bump means the later inbox-only path won't block again for a message it was already shown.

## WAITING FOR USER (lead keeps this current; newest first)
- (decided 2026-10-17 ~22:00, user) **Lead handoff stays at 500k** until the architect workflow is tested: re-reading
  cache is cheaper than a fresh lead re-investigating. Revisit after the plan trial.
- (decided 2026-10-14 ~12:00, user) **Lines of code are not a goal:** "If it can be made simpler that is ok... but LOC as a goal itself should not be chased." Replaces the size targets below (≤ 12k at v1.0, no package > 1,200): cut real duplication, dead code and over-general code; report sizes, never chase a number. Merge gate keeps: deadcode clean, one owner per helper. T-233 (guard second pass) dropped; T-234 → T-236 without a target.
- (decided 2026-10-14 ~09:00, user) **Lead noise:** yes to (a) stale heartbeat reasons dropped before delivery, (b) integrator messages the lead only when it must act (clean MERGED → merges.log only; done in role text 66a6f45), (d) heartbeat wakes a lead only for lead work. **No** to (c) holding messages while the person talks. (a)+(d) = T-216.
- (decided 2026-10-14, user) **Go target: cut first, then ≤ 12k shipped Go at v1.0 (ceiling 13k)** per docs/research/go-size-audit.md: a cut wave (~2.4k: config typed structs, guard wrapper/writer emulation, cross-lead path guard, spec-cache, dispatch --fresh/T-70/RESENT, restore summary, stop's duplicated helpers, dead code, cmd/herd args helper) BEFORE phase 3; phase 3/4 cut ~1.8k bash instead of porting (audit §2/§4); merge gate: deadcode clean, no package > 1,200 lines, one owner per helper.
- (open 2026-10-13, user thinking) `--strict-mcp-config` on herd-kit's Claude lane types + a `lead` type: measured
  ~22.0k → ~19.2k startup tokens (−2.9k/session). Prepared config is in the 2026-10-13 lead session's scratchpad (diff:
  args += flag, `lane_types.lead`, `roles.lead.type`). Per project — axis keeps Claude in Chrome on its own lanes.
- (decided 2026-10-13, user) Go rewrite = **idiomatic Go + Go tests; bash tests deleted** with each port ("they are one of the reasons for rewrite"; "the Go way, not bash logic copied 1:1"). Byte-identity dropped once a bash body is gone. T-202 does it for hooks/status after T-201.
- (decided 2026-10-13 ~20:30, user) **Go only, fail visibly**: ported commands lose their bash bodies (T-201 for phase 1; every later port deletes its bash on merge). No usable binary → guard denies (except the repair `make build`), other hooks allow, commands FAIL with the hint. Reason: after phase 1 Go was 7.7k lines and bash 10.6k unchanged (double implementation).
- Nothing blocking. Decisions open (not urgent): `max_idle_pings` 14 → 6 for keep-warm (break-even at ~670k ctx is
  ~6 pings); version pin per project before the next breaking release (lead recommends yes).

## REBUILD (user 2026-10-24) — replaces the SCOPE below
Herd is being rebuilt as one app (`herd serve`) that owns state and reacts to events; agents call tools instead of
messaging each other; the agent the user talks to doesn't orchestrate; herdr used wherever possible. Pages: "Herd, as
built" https://claude.ai/artifact/Jtbzt8FvDyDFesJm7vKCQd and "Herd rebuild plan"
https://claude.ai/artifact/BtvnamQnWQZTU55JquLYMQ. Approved design: `docs/module-map.md`, `docs/state-model.md`.
Old conventions (reviews every ~3 merges via the reviewer pane, queue rows, STATUS) stay until the app replaces them.
- Queue (T-438): the rows live in herd serve's store (`herd queue`, `herd queue add|rm`), not in docs/QUEUE.md (imported once at serve's load, then `git rm` it).
- Phase 0 spikes done (T-314..T-316; reports in `.herd/state/spikes/`): herdr socket events PASS, prompt PASS, output
  match PARTIAL, MCP from Claude/Codex/opencode PASS, Claude quota via status line JSON PASS. S5a (herdr restart) waits
  for the user.
- Phase 1 merged (T-317..T-324): module map + boundary test, merge split, socket client + fake, keep-warm removed,
  state model, `herd serve` observe-only (running in the `system` tab since 15:02 for a day run). RV-36 (hk-sol) and a
  Fable phase review running.
- Decided 2026-10-24 (user): integrator accept for every task; work records live in `.herd/state/` for one milestone,
  open items carried over, never dropped; BACKLOG.md/BUGS.md stay in the repo; UI deferred, inside herdr first;
  one app per machine, per-project agent cap, quota shown not shared; worker priority = ordered lane-type list per
  tier; project = herdr workspace, core addresses (machine, workspace, pane); opencode lanes stay, keep-warm goes;
  "approve" = the milestone task list; quota wrapper only on herd's agents; reviewer back to hk-sol (override dropped).
- Concern (2026-10-24 afternoon): load 30–41 on 10 cores with 3 Opus lanes + the integrator's full gate + a review;
  three merge flakes in one afternoon (TestRestartSuspended ×2 → T-329, TestSubscribeClosesCreateRace → T-327,
  heartbeat TestOnceReasons ×1). Lead keeps ≤ 3 heavy lanes. Phase 2 dispatch: count machine load, not only agents;
  lanes run their own tests with limited parallelism.
- Watch in the serve day run (T-327 concerns): each changed status event costs one sequential agent.get (slow herdr
  delays the stream, a re-read error ends it); live pane.updated volume (title changes?). serve restarted on the
  15:43 build at 15:44.
- Waiting for user: when a herdr restart is OK (S5a); headless ban (not approved yet); auto-memory (decide in phase 4).

## SCOPE (user 2026-10-10 ~17:15) — everything serves one of these four; nothing else gets started
1. Leads don't get stuck at night (forgot to wake up) — heartbeat --wake, lock, optional herdr plugin.
2. Roles with skills, incl. commands/skills to assign a role to an agent by hand (T-103, T-104 stay queued).
3. Keep the prompt cache warm (keep_warm — measure it first).
4. Never send Enter while the user types to a lead (herd mod, inbox.only).
`herd restart` and T-105 `allow_push` (goal 1: a lead that can't push can't advance a milestone) are in scope. Feature freeze otherwise: lead-mp reports → bug fixes only; their feature
ideas go to a list for the user. Review rounds: fix medium+ only; lows go to a list unless trivial.
Next: T-123/T-124 merge → short live test → v0.5.1 (no extra review) → measure keep_warm overnight → one real night
run → simplify (one lock helper, fewer heartbeat paths).

## Milestones
| M | Goal | State |
|---|---|---|
| M0 | Bootstrap: STATUS, role docs, design, plugin skeleton, team | done |
| M1 | Config + scripts: loader/schema, lane-status, dispatch, merge-task, watch-done, watch-agent; bash tests | done |
| M2 | Hooks: Stop no-idle (lead/integrator), PreToolUse guards, worker done-file Stop, notify (herdr; Telegram later) | done |
| M3 | Ready queue parsing + heartbeat (wake the lead) | done |
| M4 | Skills: setup, lead, integrator, worker, review-brief, night-shift; templates | done |
| M5 | Dogfood in herd-kit; axis-alies change list → its lead | in progress: herd-kit uses its plugin; axis-alies adopted stages 0+1 |
