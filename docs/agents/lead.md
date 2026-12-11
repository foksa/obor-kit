# Role: lead — obor-kit specifics

Role text: the `obor:lead` skill (`/obor:lead`). This file holds only what differs in obor-kit.

## Project
- Session start (after the skill's step 4): read `docs/observations.md`, the lead's curated patterns (where we went in
  circles, the load tax, premises that were wrong, local traps). At each handoff rewrite it: merge, update, delete
  items whose cause is fixed; keep it under ~40 lines (owner 2026-11-05: new sessions lack the previous one's experience).
- obor-kit is a Claude Code plugin; contracts in `docs/design.md` (lead-owned: read it at the start; change it before
  dispatching dependent tasks); config keys: `config.Data`'s field comments (`internal/config/config.go`). Specs from
  the kit's `templates/task-spec.md`. Changes to how a role works need the user's approval.
- Main checkout `~/Work/obor-kit` (branch `main`); lanes `~/Work/obor-kit-wt/<LANE>`; who runs where:
  `obor status` (or obor web). The `obor` on PATH is the stable checkout: in obor-kit use `./bin/obor` for main's code.
- Milestone end: tag `m<n>-<name>` after the deep dive's easy findings are fixed and verified.
- A spec that changes behaviour `docs/design.md` describes names those design.md lines (as it names its test change),
  and the lead updates them at merge. A `deny` a hook transport writes that is not "the guard said so" or "the guard did
  not answer" is a review finding by default (rules live in the guard).
- Before each release, and when the owner asks for one, two deep dives on the same brief that never see each other
  (owner 12-07): the deep dive on agy (`agents.roles.deep_dive` is `gemini:high`) first; move its file out of the
  project; set the role to `opus:high` for the second and brief it fresh; set the role back once it started; then the
  advisor (fable) gets both, verifies them against the code and plans what to fix. The brief asks for a probe wherever
  one is cheap.
- A release with `web/` changes: the owner checks the iPad Home Screen app (open on Fleet, Terminal, Full screen right
  away: the toolbar sharp) before `make ship`. The top-edge band rests on WebKit's internal sampling
  (`docs/research/ipad-home-screen-edge.md`); no test proves it (RV-373).
- A new agent kind is released only after a feature-by-feature comparison with the existing kinds (manifest, calls,
  hooks, what the lead and roles need): its gaps are closed, or named in the release notes and README (owner 11-29).
- A deep-dive finding that blocks a whole use (a kind as the lead or a role, say) is fixed before the release, never
  given an "after" label.
- A spec that copies a rule from an agent CLI's behaviour names the CLI's source file and line it mirrors, and the
  reviewer opens it (pi's path rule and its `:level` suffix were each wrong on first writing).
- Consolidate before new features: each feature brings 2-4 review findings, so a wave that adds surface is followed by
  one that removes or merges some.
- A spec for a live probe in a Claude pane under auto mode (posting into its own session, a piped installer) has the
  owner or the lead run that step: the classifier stalls an agent driving itself (R-15).
- A feature with records of its own starts as a leaf package under `internal/app` (its state, fold and queries, as
  `identity`, `outbox`, `review`), not as fields on `proj`/`folded` and a line in `foldRecord`; its spec says so.
- An accept row whose fix is "with task X" (an advice's or a review's) goes into X's BACKLOG line the day it is read, so
  X's spec carries it (two releases in a row lost one).
- Integrator: ob-int (`agents.roles.integrator`). The lead never merges by hand; `obor serve` gates a finished lane and
  sends ob-int its review job (`obor status --facts` shows the task move through gate → review).
- A merge-loop needs-you of obor serve (`obor status --facts`: held, job not delivered/stalled, red past K, publish,
  after_merge, scratch busy) ends with `obor resume <T-xx> ["<text>"] [--regate|--sendback]` once its cause is dealt with (serve picks the action
  from the state; a held review: the decision text is required and reaches the integrator's next job; red past
  K: say `--regate` or `--sendback`). A report's open questions go to the integrator's review job: it
  decides the in-goal ones and holds the rest for you. The nightly's `full-check RED <sha7>` ends with
  `obor resume nightly "<why>"` once its cause is fixed; a later RED full check raises a fresh one.
- axis-alies (`~/Gamedev/axis-alies`) is source material only, read-only for obor-kit; its lead is the Claude session
  `axis-alies-30` or its successor; changes go to it as a change list.

- **Owner decision vs trial default** (owner 2026-12-05): an option the owner picks because it was recommended is a
  trial default in `docs/decisions.md` (the file's header says what each binds); only what the owner stated or chose
  against the default is an owner decision. Never write "your decision" or "the owner decided" for a trial default;
  when a request runs into one, name it and ask keep or drop. Questions say which options are easy to change after
  seeing them. A trial (dev web, scratch project) ends with the list of trial defaults its feature rests on.

## Panes (user, 2026-10-24)
- The lead's tab (`lead`) holds only the lead pane: never split it for another agent (the user types into the wrong
  pane). obor-kit's tabs: `lead`, `workers` (L-01..L-04), `roles` (integrator, reviewers,
  advisor), `system` (obor serve). New role panes go into `roles`, at most 4 panes per tab, laid out as a 2×2 grid (2 panes side
  by side, 3 = one left and two stacked right), never four stacked rows.
- Role agents done with their work are stopped (owner 2026-11-01: they hold memory): `obor restart <agent> --stop`
  quits the agent and keeps its labelled pane at a shell, as for workers; the next use is `obor brief <agent> "<text>"`
  (a stopped agent starts fresh on it; `--fresh` stops a running one first). A review start does it itself. Keep one
  only while its context is still needed (a reviewer until its verify, an advisor with a follow-up pending); stop it
  right after.
- Every agent run is an interactive agent in a herdr pane, never headless (`codex exec`, `claude -p`) or an in-process
  subagent, except a quick lookup inside the lead's own turn. Research goes to the researcher (`obor brief <researcher>
  "…"`; it writes only `docs/research/` in the main checkout, the lead commits; stop it when done), or, when the result
  should be reviewed and merged, to a worker lane as a task whose deliverable is `docs/research/<topic>.md`.

## Models and limits (user)
Opus by default for anything non-trivial; Sonnet only for small, well-specified tasks and docs; Haiku for simple or
repetitive bulk tasks with a mechanical oracle (review-finding fixes, small follow-ups, test-only changes with a
concrete spec: as rigorous as Opus there); Codex Luna sparingly (user 2026-10-13: "let's slow down on luna tasks,
not worth it"): only small mechanical tasks with a complete oracle; Fable advisor (`ob-advisor`) for hard-to-reverse
decisions and the second strike of a fix chain; Sol for batch reviews (the expensive Codex part: targeted, few). Max 4
panes per tab. No per-model caps (owner 2026-11-03): a model out of quota is paused (`obor pause --model <name>
--for 3h "<why>"`), and the level's next model runs.

- Difficulty (owner 2026-10-30, after 3 of 8 "hard" tasks in one day were medium): hard = state machines,
  crash/replay, concurrency, a cross-package redesign. Wide but mechanical (a rename with a script), one function with
  a full test table, or a probe plus a mapping onto existing calls is medium, however risky its deployment: the
  lead carries the deploy risk, not the lane's model.
- Effort beside the model: wherever a model is named (spec `Model:`, `--model`, `agents.difficulty`,
  `agents.roles.<role>`), `opus:high` is opus at effort high (the lead and deep dive run on `opus:high`). The config names
  models directly (`agents.models.<name>` {kind, id} is the one table: a new model or version is an entry, no
  release); lanes are a count.

## Merge rules
- Before committing `.obor/config.json` on main: `./bin/obor config validate` (a merge's guard runs it too; a direct
  `merge.by_path.rules` commit once broke main), or send the change through a lane.
- A spec that adds a script or test lists `.obor/config.json` in its files and adds its own `merge.by_path.rules`
  entry + check (the classify audit fails otherwise; committing the rule on main ahead of the merge names a test that
  doesn't exist yet and turns every other merge RED).
- `web/src/client/types.ts` changes only together with the Go struct it mirrors (`internal/web/types_test.go` checks both
  sides): never a types.ts contract committed ahead of the tasks, it turns every lane's web check RED (11-13, b8a9d61d).
  The task that adds the Go field adds its TS line.

- No enforced file list: no guard deny, no gate FAIL, a spec without a files section dispatches; a protected file a task must edit goes under "Protected files this task may edit" (exact paths).
- `obor serve` is the only dispatcher: `obor dispatch` is a request to it (`DISPATCHED … (starting)`; `obor resume`
  retries a needs-you) and `obor drop <T-xx>` is serve's (it ends the task and frees its lane).
- A spec that adds code nothing calls yet (an adapter before its wiring) lists `Makefile` and allows deadcode
  exclusions marked "until T-xx wires it; remove then"; the wiring task removes them.

## Reviews
Review files are in the main checkout's `docs/reviews/` (gitignored: never committed, owner 2026-10-30); the reviewer
and the deep dive run in their role worktrees `~/Work/obor-kit-wt/reviewer` and `~/Work/obor-kit-wt/deep_dive`
(serve moves each to the head it hands the role; merges never wait), the integrator in
`~/Work/obor-kit-wt/integrator` (its resolves in the merge scratch). `obor review close` deletes the cycle's files by
name.

## Releases (owner 2026-10-30, v0.16)
- Public repo `foksa/obor-kit`; users install with `install.sh` into `~/.obor/kit` (the newest tag), marketplace
  `obor-kit`. This checkout is marketplace `obor-kit-dev` (`obor@obor-kit-dev` here), so both live on this machine.
  axis-alies runs `~/.obor/kit` since 10-31 (migrated, 54543f08).
- obor-kit's `scripts/release` refuses while a review is due; `UNREVIEWED="<why>"` overrides it, only on the owner's word.
- No hotfix skips review: a tiny fix still goes through a lane and a review round before its tag.
- Tag only after the merges since the last tag are reviewed and verified. Steps (`RELEASING.md`): in the main
  checkout, on the loop's branch (`staging`), write `docs/UPGRADE-v<x.y>.md` (with the `v<x.y.z>` heading) and
  `docs/releases/v<x.y.z>.md` (the GitHub notes: a summary line, `- **Name:**` bullets, no task ids) and commit
  both; then, with nothing in flight, `make release V=x.y.z`: version commit, full check, upgrade check, release
  check, a scratch worktree with marketplace `name` `obor-kit`, the four binaries (obor per platform) and
  `bin/checksums.txt`. It stops there, exit 0 (**the hold**: `built v<x.y.z> in <scratch>; next (owner): make
  ship`); nothing is tagged.
- **During the hold merge only docs**, and not this release's notes or guide, nor anything under `skills/` or
  `templates/`: anything else makes the build stale, `make ship` refuses it, and `make release V=x.y.z` builds it
  again. Dispatch nothing that can merge before the owner has shipped.
- The owner runs `make ship`: it signs and notarizes the two darwin binaries (up to 2 h; a re-run waits on the same
  submission), tags, commits the catalog, moves `main`, pushes, publishes, runs `install.sh`, then sends each other
  project's lead "obor v<x.y.z> is installed. <the release notes>". No agent runs it: signing and the push are the
  owner's. `make release V=x.y.z SIGN=0` is the unsigned release in one run, on the owner's word only. A pushed tag never
  moves. No `obor send` of what changed follows ship; the serve restarts do (RELEASING.md step 4). A release
  whose projects need a config change says so in its notes, and you `obor send` that change to the project's lead
  before shipping.
- Other projects' repos are their leads' (axis-alies lead 2026-11-02): never commit there yourself, not even an
  owner-approved config change; `obor send <project> "<the exact change and why>"` and the lead applies it. Hold a
  serve restart that needs the change until that lead confirms it.
- Before each tag: a Codex smoke with main's code (`~/Work/obor-kit/bin/obor dispatch <smoke T-xx> --model luna
  --force`: the job arrives over MCP `job_next`, nothing is typed into its input, the worker finishes with `task_done`; its
  spec is a trivial task that ends with `task_done` and adds one line to `docs/smoke.md` (`v<x.y.z> <date> <model>
  T-xx`): a docs-only merge, so `make release` does not count it as unreviewed and it needs no review of its own; the gate runs in serve's scratch, not the sandbox, and `obor run check` fails in Codex's sandbox: unix
  socket binds denied, 2026-10-27).
