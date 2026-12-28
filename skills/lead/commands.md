# obor lead: commands and their lines

## obor lead
`obor lead` starts a fresh lead session (`RESTARTED <agent> (pane <p>, session new)`), its first prompt `/obor:lead`:
the session presents the state and the options and waits for your pick; `obor lead --resume` continues
the last one (`session <sid>`). An already running lead: `OK <agent> runs (pane <p>)`, nothing touched.
`obor restart <you> --handoff` is the handoff restart: its first prompt is `/obor:lead handoff`, so the new session
continues from the Handoff's next steps without waiting (SKILL.md, Handoff).

The project runs in the terminal `obor lead` is typed in. Typed in another terminal, with none of the project's agents
live in the old one, it moves the project there: serve restarted, the old terminal's records dropped. With an agent
still live there it refuses, naming where, and starts nothing; typing it in the old terminal moves the project back.

## What init leaves to the lead
`obor init` prints its steps and warnings, not advice; the lead passes this on when it matters:
- `merge.check` is what every merge must pass: keep it to a few minutes; slower tests go in `check_milestone` (the
  nightly), and `obor nightly off` if CI on main already does that. Unset, every gate stops on "missing command": the
  first task sets the stack up (`merge.check`, `lanes.setup`, `lanes.ready`, `lanes.links`).
- `merge.compile` is what a candidate re-runs when its target moved after its lane test (a typecheck or build, no
  tests); without it that candidate re-runs `merge.check`. With a `package.json` typecheck script, suggest it:
  `<pm> run typecheck`, if it type-checks what `merge.check` covers.
- obor's lane and merge commits pass `--no-verify`: the adopter's pre-commit and commit-msg hooks do not run on them;
  formatting and secret scans belong in `merge.check`.
- Any of it changes in `.obor/config.json` (then `obor init` again, or `obor setup lane / pane / role`); a raised
  `lanes.count` needs neither: serve adds the new lane's worktree and setup.

## obor status
Read the line under serve's to see what runs without an agent: `running: gate T-xx (make -s check, 2m14s) · after_merge
T-yy (make build, 12s)` (else `running: nothing`); a lane's state column is its task's phase, the same word the queue's
`merge` line and web show: `dispatching`, `working`, `driving`, `submitted`, `gating`, `gate pending`, `testing`, `test pending`,
`review`, `reviewing`, `publish`, `merging`, `publish pending`, `needs-you`, `held` (the integrator's hold alone), or
`dropping` (`obor drop` decided: the worker's stop and the lane's free run);
an undelivered line names why: `undelivered: <why>`. `obor status --short` is serve's and the open review's lines,
`at work` (the lanes that are not free and the agents working), that running line and needs-you (a status bar).
An empty pipeline shows `idle: <why>` once you acknowledged it, else `idle, not acknowledged since <time>`.
A role agent's line ends with ` → obor restart <agent> --stop` once it has been done or idle for an hour with no open
work, and serve sends you one line, `[obor] <agent> done <age>, no open work — obor restart <agent> --stop (the next
obor brief starts it fresh)`: once per done stretch, a reminder, not a stop — you may still want a follow-up in that
session. An `untested: <tool> <version> (was <old>), …` line names the agent CLIs whose version differs from their
last green live conformance run; the nightly runs each kind's live tier when its version changes and records a green
run.

## obor web
`obor web` serves a page for every obor project on the machine at `http://127.0.0.1:6267/` (`--listen
127.0.0.1:<port>` for another loopback port, or `<tailscale-ip>:<port>` for the tailnet: no login, and every tailnet
device has full control, `web.control` included; any other host is refused). Its own process, never inside serve; the
platform's service manager keeps it up on loopback (launchd `obor.web` on macOS, systemd user unit `obor-web.service` on
Linux; `obor serve install` installs it, and a service-started serve installs it at start when missing), so a `--listen`
by hand is for another port or the tailnet, and one on the service's port only makes the service fail to bind (its log
says so). `obor web open [--alert] [--target <t|a|p> <project> <id>]` opens the page (or a specific task, agent or
project page) in the browser, starting the service first where a service manager is available.

- The fleet page shows every project with its lanes, needs-you, queue and last full check, and their events together; a
  project's dashboard puts what needs you, the pipeline by stage, its lanes, watches, queue and role agents beside its
  live events. A task or a job opens as its own page: the task's state, spec rev, report, gate line and log, needs-you,
  records and the text of every job; a job's whole prompt text in monospace.
- An agent's page is its **Terminal** (the default: the pane in a terminal emulator, typed into directly; a dialog is
  answered there with its keys or a click) and its **History** (its sessions' paths and last writes, never their
  contents; the briefs, lines, jobs and the owner's sends to it, and its kept drafts). The **Lead** link in the sidebar
  and on the project page opens the lead's page.
- What the page sends to an agent is the project's `web.control` (Setup → Web → Control, off by default) over the
  role's rule: on, the Terminal types into the lead, a role agent or a drive agent and takes any agent's dialog keys and
  clicks (a lane worker's or the integrator's only while serve's status says it is blocked); History prompts the lead, a
  role agent or a drive agent; every agent but the integrator takes Interrupt, a worker Resume, a stopped lead or role
  agent Start. Off, the page is view only, the Terminal included. The Setup page's edits and the pause are the page's own
  writes, not gated by it.
- A Terminal view's Fit holds a pane at the page's screen size: `obor fit` lists the fitted panes, and `obor fit off
  [<agent>]` gives them their own size back, the lead's undo when a page left one fitted.

## The owner's agent verbs
`obor prompt <agent> "<text>" [--clear]`, `obor interrupt <agent>`, `obor answer <agent> <key>… [--text "<text>"]`
and `obor fit [off [<agent>]]` work an agent's pane from your shell, as obor web does: prompt types your own text into
the lead's, a role agent's or a drive agent's pane (`--clear` replaces its input first), interrupt ends a turn, answer
presses a dialog's keys at a blocked agent, and fit gives a fitted pane its own size back. Their details are `obor
help`'s. The first three are yours alone: the guard refuses them to every agent, the lead included (an agent's word to
another agent goes through obor's lines: `obor brief`, `obor resume`, `obor tell-lead`).

## obor plugin
Agents (the lead included) cannot add, update, remove, enable, disable, restart, or configure plugins, write under `~/.obor/plugins.json` or `~/.obor/plugins/`, or read a plugin's settings files (`settings.json`, `settings.effective.json`) or log files (`log`, `log.1`): a plugin runs as the owner outside every lane and review, so both the guard and the CLI deny those actions. When the owner wants a plugin installed or changed, give them the `obor plugin …` command to run in a plain terminal tab. `obor plugin list` and `obor plugin logs <name> [-f]` are read-only and open to agents.

## obor watch
Clean merges stay quiet for you; a merge you must act on (restart serve after it, dispatch by hand, tell the owner)
is a watch, never a shell loop over `git log` or a background wait. A "when Y, do X" whose Y is a merge is a watch
with `--note "<what to do>"`: the line that tells you Y happened also tells you X.

- `obor watch <T-xx> [<T-yy> …] [--note "<text>"]` — one request per argument. An argument is a task or a comma list
  (`T-a,T-b,T-c`, as dispatch's `--after`): one watch on the set, a single task being a set of one. `--note` gives
  those watches your note (one line; what you meant to do when the set ends), shown by `obor watch` and `obor status`
  and carried by the line. Replies: `WATCHING T-xx` / `WATCHING T-a,T-b,T-c`; its line at once when it has
  ended already (nothing is watched; tasks of a set merged already count); `FAIL watch: unknown task …` for a task with
  no dispatch and no spec.
- `obor watch` — the open watches, `WATCH T-xx since <age>` each, a set adding its open tasks
  (`WATCH T-a,T-b,T-c since <age>, waiting T-c`), a watch with a note adding ` — <note>`; `NO WATCHES`.
- `obor watch --rm <T-xx>` — ends one (a set by the same comma list): `UNWATCHED T-xx` (`NOT WATCHING T-xx`). A note
  goes with a watch, not with `--rm`.

Lines to you (they reach you as `SKILL.md` "Lines to you" says), one per watch (the watch ends with it; it survives a
serve restart and a lead handoff, like every line to you):
- `[obor] T-xx merged <sha7>` (`merged (outside obor serve)` for a merge by hand)
- `[obor] T-xx dropped: <why>` (`rejected: <note>` for a task the integrator rejected)
- a set, once every task merged: `[obor] T-a,T-b,T-c merged (<the last merge's sha7>)`; the first task dropped or
  rejected ends it at once: `[obor] T-b dropped: <why> (watch T-a,T-b,T-c ended)`
- a watch with a note adds ` — <note>` to its line, merged or dropped

A task's needs-you reaches you as before (`[obor] needs-you …`), watched or not.

## obor idle
Serve tells you when the pipeline empties: no task dispatching, working, gating, under review or merging, no needs-you,
no waiting dispatch, no role agent holding a brief. Once it has stayed empty for a minute (a verify or a
review request that follows the last merge is work, not idle), it sends you one line:

    [obor] idle: nothing in flight (last: T-xx merged <sha7>) — dispatch next, or obor idle "<why nothing>"

(also `last: T-xx dropped: <why>`). A watch on the same merge comes first, then this line.

- The state belongs to the newest record that ended work the pipeline waited on — a merge, a drop, a finished role
  agent's brief, a verify's end, the last after-merge step, a review request's end: one line per such record, and
  the minute and the age count from it. A dispatch or a review request ends it; a long verify or brief after a merge is
  its own state, so the merge's acknowledgement does not cover it. `last:` still names the last merge or drop.
- `obor idle "<why nothing>"` — acknowledges (the lead's or the owner's): serve records the why for that end record
  and stops the ping; `obor status` then shows `idle: <why>`. Made inside the minute, no line goes at all. Before the
  first merge or drop there is no end to key it on: the ack is accepted the same, and no line goes out for it.
- `obor idle` — the state: `IDLE, not acknowledged since <time> (last: …)` or `IDLE: <why>`; before the first merge
  or drop `IDLE (last: no merge yet)`; `NOT IDLE: <what is in flight>` — the task, review or agent that keeps it busy,
  e.g. `NOT IDLE: T-12 open (L-02)`, `NOT IDLE: RV-4 verify pending`, `NOT IDLE: ob-deep-dive holds a brief`.
- Unacknowledged 30 minutes after the line: one more line to you and the terminal's notification to the owner; after
  that only `obor status` and obor web show `idle, not acknowledged since <time>` (never a third line). After a serve
  crash a line may come twice; a restart during the minute starts it again.
- `obor idle --owner "<what you wait on>"` — you wait on the owner (idle or not, tasks may still run): it acknowledges
  the state in force and the owner gets one notification from the terminal, `obor: <project> waits on you`. While the
  wait is in force each new state gets one line that needs no answer:

      [obor] idle: nothing in flight (last: T-xx merged <sha7>); waiting on owner: <why> — dispatch what does not need them

  and no second line or idle notification follows. Dispatch the work that does not need the owner. `obor idle` shows
  `IDLE: waiting on owner: <why> (since <time>)` or `NOT IDLE: …; waiting on owner: <why>`; a new `--owner`
  replaces it. Your own dispatch, brief or review request keeps the wait in force. It has no time limit and ends at the
  owner's next typed prompt to you (Claude, OpenCode and pi report it; on agy and Codex only the other ends count; a
  slash command is not one) or a plain `obor idle "<why>"`. When
  the owner answers you some other way (in chat, or through a lead whose kind reports no typed prompt), a plain
  `obor idle "<why>"` ends the wait. A prompt that ends the wait says so in its context
  (`obor (lead): this prompt ended your wait on the owner (<why>)`); if the owner did not type it (a scheduled wake, a
  channel or page event, a start prompt, a tool's notice), put the wait back: `obor idle --owner "<why>"`. A wait
  begun while the pipeline was idle holds that state: it gets no line or ping of its own while the wait stays in
  force.

## Setup edits from obor web
The owner may change the setup on obor web's Setup page instead of editing `.obor/config.json`: a difficulty level's
model refs, a role's model ref, the lanes count, a kind's args, `nightly.at`, `web.control`, and the pause. The page
stages the edits and the owner commits them together: serve writes them as one commit on main itself and tells you in
one line:
- `[obor] config: <key> <old> → <new>; <key> <old> → <new> (owner, web)` — e.g. `[obor] config: agents.difficulty.hard ["<model>"] → ["<model>:<effort>","<model>"] (owner, web)`.

A save made on a config that changed since the owner's page read it (your hand edit, say) is refused, nothing written:
the owner reviews it against yours.

It counts from serve's next pass, no restart — except `project.name`, `project.agent_prefix`,
whether `agents.roles.integrator` is set, `agents.roles.lead` and the kind its model resolves to
(`agents.models.<the lead's model>.kind`), which serve reads at its start: restart serve for those. Another role's type
counts at its next start; the lead's needs that restart too, because serve's outbox routes the lead's lines by its name
and kind. Nothing to do unless it changes your plan. The commit is on main: pull before you edit the config by hand. A
pause set or cleared there is the same as `obor pause`.

## obor serve restart
`obor serve restart` restarts the project's serve through the service manager (launchd on macOS, systemd user units on
Linux) and waits for the new one's answer (`RESTARTED <label>`, then `serve ready`). State is in the store, so running
tasks carry on; serve also follows a new obor binary by itself. The other `obor serve` subcommands are `install`
(install and start the project's serve job and the machine's web job), `uninstall` (stop and remove the serve job; the
web job goes with the last serve job), and `dump` (print serve's in-memory state JSON for debugging).

## A merged task's report
`obor spec show <T-xx> --report` prints the task's latest `task_done` report with its attempt and time, merged or not
(a task that has not ended and has none yet says so). The nightly prune keeps a task's records 30 days past its end: a
report older than that is gone from the log, and `--report` says `pruned`, naming the merge commit when there is one
(a dropped task has none). A task that ended inside those 30 days without a report says `none`, with its merge or drop
date. A merge commit may carry the task's Summary, after the task's spec (its rev and text), as an optional fallback:
`git log -1 --format=%B <merge sha>`.

## A worker's Blocked report about a stray file
A worker's `task_done` refuses while its lane holds an untracked file a commit must not take (a symlink pointing
outside the worktree, a new file over 5 MB, an executable binary); a worker whose task must add one sends a Blocked
report. You copy the file from the lane into the main checkout and commit it there on the target, then
`obor resume T-xx "<text>"` with a line telling the worker to delete its copy (a file delete, not a git write) and
carry on without it; the file reaches the lane at its next sync (a sendback's next attempt syncs the lane). A worker
that needs the file locally to finish or test the task: save the lane's work first (a `--discard` throws it away),
then `obor drop T-xx "<why>" --discard` and `obor dispatch T-xx` again, so the new attempt starts from the target
that holds the file. A build output is ignored in `.gitignore` instead.

## obor nightly on|off
`nightly.at` is the nightly's switch, and you or the owner throw it; nothing else decides whether it runs. While
on, serve runs `obor nightly` (check, check_milestone, the store backup, the branch prune, then the config's
`nightly.also_run` — e.g. a cache trim, each non-gating) every night at
that time, whatever merged since; off, never.
- `obor nightly on HH:MM` — `NIGHTLY ON at HH:MM` (`… already` when it was; nothing committed). A time that is not
  `00:00`–`23:59` is refused, the config unchanged.
- `obor nightly off` — `NIGHTLY OFF` (`NIGHTLY OFF already`). A run in progress is not stopped.
- `obor nightly` — one run now, as before.
- `obor resume nightly "<why>"` — ends a `needs-you{full-check RED <sha7>}` in force; the why says what was done
  about it and is recorded on the `resumed` fact. Refused without a why, with a flag, or when no full-check RED
  needs-you is in force (naming the nightly needs-you that is). The next RED full check, scheduled or by hand, raises
  a fresh needs-you. A `nightly failed: <err>` needs-you (after 3 infrastructure failures such as a lock, worktree or
  git error) is not cleared by `obor resume nightly`: fix the cause and run `obor nightly`, or wait for the next
  scheduled run.

A hand run's verdict settles the needs-you at the next pass while it is in force: GREEN ends it, RED at another sha
replaces it (the needs-you names the last full check). An acknowledged RED stays ended until a later full check is RED
again.

A GREEN full check, scheduled or by hand (`obor nightly` while serve runs; one run while serve was down: at its next
start), also sends you one line when a non-gating step's outcome differs from the previous full check's — a step that
fails and did not, or fails again with another fail count, or with no count on either side another report — one line
for all of them:

    [obor] nightly GREEN <sha7>: <step> <its report> (was: <its report that check | ok>), log <its log>

The steps are joined by `;`. The log is the step's full output (`.obor/state/logs/nightly-<step>.log`, kept for a
step that exits 0 but reports failures too; a failed prune: serve's log); a step whose log could not be written
names its summary line instead (`no log: <line>`). `was: ok` is a step that passed or did not run then. Read the
log; a cause in obor is a task, one in a tool a watch. The same outcome as the previous check sends nothing, and a
RED check keeps its needs-you alone.

Serve writes it as a setup edit (one commit on main, your `[obor] config: nightly.at …` line) and reads it from
the next pass: no serve restart. `obor status` shows `nightly check at HH:MM (in …)`, or `nightly: off (obor nightly
on HH:MM)`.

## obor prune
`obor prune [--dry-run] [--unmerged]` deletes what is finished and obor's: the `task/T-*` branches of tasks serve's
fold records as merged (never by git ancestry), and the clean worktrees under `lanes.dir` of lanes beyond
`lanes.count` or roles not in `agents.roles`; `git worktree prune` for registered worktrees whose dir is gone.
`--unmerged` adds the branches of tasks dropped over 14 days ago. It never touches an open or waiting task's branch, a
branch checked out in a worktree, a branch outside `task/` (`keep/*`, `audit/*`), a task serve does not know, a dirty
worktree (listed, kept) or a worktree outside `lanes.dir`.
- Each deletion is a line with the tip it had: `deleted task/T-982 (was 1a2b3c4)`; `git branch task/T-982 1a2b3c4`
  brings it back while git still has the commit. The last line is `PRUNE deleted N branches, M worktrees`.
- `--dry-run` prints the same lines (`would delete …`) and deletes nothing.
- A run that deleted something records one fact `pruned` with every deletion and its sha.
- The nightly runs the branch part for tasks merged over 7 days ago (never `--unmerged`, never worktrees): its line is
  `prune: N branches (oldest merge <date>)`, non-gating.

## obor send and obor projects
Every obor project on this machine is known by its config name: `obor serve` (at its start) and `obor init` write the
list, and `obor projects` prints it, one project per line: `<name> <root> serve <up|down>` (a project whose directory
moved or whose name changed is left out).

- `obor send <name> "<text>"` — to another project's lead; `lead@<name>` is the same (only leads get messages), and a
  path into the project still works. An unknown name: FAIL, then the names it knows ("no obor project named X (known:
  a, b, c)").
- The line the target's lead reads names its sender, so the reply is one command: `[obor <name>] <text> (reply: obor
  send <name> "…")`.

## obor brief
`obor brief <role-agent> [--fresh] "<text>"` — the one way to brief a role agent (reviewer, deep dive, advisor,
researcher). Serve holds the line until the agent is idle, records the brief and tells you when that agent has
finished. If its last stop reported background work still running and its pane then sits idle, identified and
ready, for 5 minutes with no new turn, serve tells you once per hold, `[obor] <agent> is idle, its brief still
open: it reported background work running (obor read <agent>)` — the brief stays open (`obor status` shows it
`background work` meanwhile) and its finished line still comes when the hold ends. A brief to a stopped role agent starts it fresh, its first prompt the text.
- `--fresh` starts the agent clean on the text, stopping a running one first (working or idle): one command instead
  of stop and brief. Serve does both, only after it has accepted and recorded the brief: a refused brief
  leaves the agent running; a stop or start that fails keeps the brief queued with a needs-you naming the agent (the
  next pass tries again, or brief it again). An idle deep dive's worktree moves to the integration branch's head
  first either way (nothing waits for a publish in flight; merges are not held while they work).

## obor review
`obor review` with no argument shows the review card `obor status` shows (`review RV-xx: …`, the open request, or
`NO REVIEW`) and changes nothing. `obor review start [--after T-a,T-b] [--note "<text>"]` requests one (`--rm` ends
it) — `REVIEW REQUESTED (now | after T-a,T-b)`. A start is no line to you: `obor status` shows the review. A
`Difficulty: hard` task (unless the project sets `reviews.hard_tasks: false`), or one whose spec says
`Review: on merge` (a medium/simple judgement-heavy one), needs no watch and no call here: serve records the request
itself when it merges, and `obor review start` stays for the reviews `obor status` says are due (`reviews.due_after`,
default 3; 0: never).
- A fix task's spec carries `Fixes: RV-xx[ <what to check>]` between its title and its first `## ` heading:
  dispatching it links it to the open review (`FAIL T-xx: Fixes: RV-xx is not the open
  review (RV-yy is open | none is open)` otherwise); `obor status`' review card shows the round (`review RV-xx: fixes
  T-a merged · T-b open`). Once every linked task merged (or ended unmerged) and the reviewer is idle, serve runs the verify itself: it
  detaches the reviewer's role worktree at the integration branch's head and briefs the reviewer's same session
  to re-run its probes, each task's `Fixes:` text as your note. A linked task dropped or rejected: one line to you,
  not counted. A verify that did not finish (a newer brief, the reviewer's error stop) or whose git failed: one line,
  and serve briefs it again on a later pass: a verify runs only through it. Close only after that verify.
- When a verify approves: `obor review close "<summary>" [--accept "<line>"]… [--force]` deletes the review's files, appends
  each accepted line to `docs/accepted.md` naming the RV (created when missing) and commits
  `RV-xx closed · <sha> · approved · <summary>`
  (`CLOSED <subject>`; `accepted <n>` in place of `approved` when it carries `--accept` lines, `abandoned` when the
  review's file was never written). It is a call to serve,
  which commits the close, records it and stops the reviewer on its next pass.
  Refused, nothing changed: no open review, no review start for it in serve's log, a main checkout with a tracked
  file modified or staged outside a `BACKLOG.md`, `docs/accepted.md` (an untracked file is no dirt), a linked fix
  task open, or merged and no finished verify covering it (named;
  `--force`, the owner's word, closes anyway). `--force` also closes an unwritten review when it covers no task (nothing
  is deleted, the reviewed sha its start's head); one that covers tasks is refused, naming the `obor brief` line that
  has its reviewer write it first.
  Steps and texts: review-brief.md §3–5.

## An agent stopped by an API error
An agent (Claude, pi, …) whose turn ends on an API error (a usage limit `rate_limit`, `overloaded`, `billing_error`, …) did not
finish: it waits for the limit to reset or for you. Serve says so:
- a role agent (reviewer, deep dive, advisor, integrator): `[obor] <agent> stopped: <error> (<details>)` instead of its
  brief's `finished` line. On a usage limit with its brief open, serve wakes it itself: a continue line 2 minutes after
  the reset (a reset unknown: every 30 minutes since the stop); still stopped 30 minutes after that wake, you get one
  line, `<the stop's line>; still stopped 30m after the reset wake`. Another error, or no brief open: brief it again
  (or `obor restart <agent>`).
- a worker with an open task: `[obor] needs-you T-xx (<LANE>): <agent> stopped: <error> (<details>) → …`. On a usage
  limit serve wakes it itself as it does a role agent (a continue wake for its open job), and the needs-you ends with
  the worker's next turn; still stopped 30 minutes after that wake: a second needs-you. Another error, or sooner,
  `obor resume T-xx "<text>"` sends the worker a line (typed once it is idle) that starts that turn.
- The lead is never woken.
The raw payloads are in `.obor/state/stop-failure.log`.

## obor spec set
`obor spec set <T-xx> <file> [--note "<what changed>"]` stores the file's text as the task's spec; another text is the
next rev (`obor spec show <T-xx> [--report]` prints the current rev or latest report; `obor spec list` lists stored
specs). Replies `SET T-xx rev N` or `UNCHANGED T-xx rev N` (the same text), then a line `models: …` naming the models
a dispatch would try, in order — the `Model:` line's, then the level's — each as `obor setup show` prints it, e.g.
`models: opus:high (claude opus, effort high), sonnet (claude sonnet)`; nothing is sent to a working worker. A
worker's `task_done` on a job it fetched at an older rev is refused once, with the rev and the note, and submits
nothing; after it reads the new rev, the next `task_done` submits. A Blocked: report is never refused. So: `--note` is
for a small change the worker can fold in after its work, at the `task_done` refusal; anything that changes what it is
building is a move (`obor dispatch T-xx --model <ref>`, a fresh attempt).

## obor dispatch
You give the difficulty; obor picks the model and the lane (every lane is pooled, no caps). The spec's
`Difficulty: hard|medium|simple` line (right under the title; `obor spec set` refuses a spec without it) maps through
the config's `difficulty` to model refs, in order. An optional `Model: <model>[, …]` line right under it (`obor spec
set` refuses a model the config lacks) puts those models first, then the level's; `--model` overrides both.

- `obor dispatch <T-xx> [--after T-yy[,T-zz]] [--force]` — the first model not paused, on the first free lane.
  Replies: `DISPATCHED T-xx → <LANE> (starting) as <model>`, or, with no free lane, `WAITING T-xx (queued): waiting for
  a free lane (<level>: <models>)`, or, every model paused, `WAITING T-xx (queued): <model> paused: <why> (until …), …`
  (also in `obor status`): serve dispatches it when a lane frees or a pause ends. `--after` adds `WAITING T-xx after
  T-yy (queued)`.
- A lane with no pane (one added with `obor setup lane` after serve started) gets one from serve at the dispatch: a
  pane in a lanes tab, labelled the lane's worker, and the worker starts in it. A failed placement is a needs-you
  naming `obor setup pane <LANE>`.
- A role agent other than the lead with no pane gets one from serve at the start that needs it (the integrator's job,
  a review, a brief), in a roles tab as `obor setup role <role> --start` places it; `obor restart <role agent>` (not
  the lead) places one the same way. While the terminal connection is younger than `opt.Gone` and the agent has no
  pane, serve's start waits for the terminal's panes before recording that the start began. A failed placement is a
  needs-you with the placement's error and `obor setup role <role>`, before the command that retries the work.
- `obor dispatch <T-xx> --model a,b` — overrides the level (a smoke test's model); no free lane is
  a refusal, not a wait. A level's models are the config's `agents.difficulty` entry for it (every level has one;
  `obor config validate` fails on a missing level); `obor setup show` prints them and the models table.
- Models: a model name means what the config's `agents.models.<name>` says (`kind` required, `id` passed to the CLI
  verbatim), nothing else: a new model, version or variant is one more entry
  (`"opus-4.6": {"kind": "claude", "id": "claude-opus-4-6"}`), no obor release. A name with no entry is refused
  everywhere (`Model:`, `--model`, `obor pause --model`, the config).
- `obor pause --model <name> [--for 3h] "<why>"` — dispatch skips that model (a quota, an outage) and a level's next
  one runs; `obor pause --model <name> --clear` ends it. A redo keeps its own model even while it is paused.
- Effort: any model named here (`Model:`, `--model`, config `agents.difficulty`, `agents.roles.<role>`) may be `<model>:<effort>`:
  the agent starts at that effort, shown in the reply (`DISPATCHED T-xx → L-01 (starting)
  as <model> effort <effort>`) and `obor status`; an effort the kind lacks is refused.
- A spec with no level and no `--model`: `FAIL`, naming the fix.
- A second `obor dispatch` of a waiting task replaces its request (new `--model`, `--after`); its watches stay.
  `obor drop <T-xx> "<why>"` cancels it (`DROPPED T-xx`; a watch on it ends with `dropped: <why>`).
- Move a working task to another model: `obor dispatch <T-xx> --model <model>[:<effort>]` on a task its worker
  works on. Serve records the move and answers at once: `MOVING T-xx on <LANE>: <old> → <new> (stopping <worker>)`;
  its merge loop then stops the worker (as `obor drop` does), keeps the lane, branch, worktree and spec,
  and starts the new model's agent there with the task's next attempt. One line follows: `[obor] T-xx: stopped
  <worker>`, or `[obor] T-xx: <worker> not stopped: <why>` with a needs-you (`obor resume T-xx` retries the stop; nothing
  starts before it). One command, nothing to stop, drop or redispatch by hand. Refused: the task gating, merging or
  under review; the model it runs (`already on <model>`).
- `obor drop <T-xx> "<why>" [--discard] [--force]` on a task holding a lane answers at once: `DROPPING T-xx from <LANE>
  (<why>; stopping <worker>)`. Serve's merge loop then stops the task's worker (a working one is interrupted
  with Escape and quits once idle; one line: `[obor] T-xx: stopped <worker>`), frees its lane and records it dropped.
  `--force` is only for a worker that keeps working after Escape (or has
  background tasks): without it that stop is a needs-you naming `obor drop T-xx --force`, nothing freed. A refused free
  (a dirty lane without `--discard`) is a needs-you naming `--discard`, the worker stopped already: `obor drop T-xx
  --discard` frees it. Any other stop that fails (a quit timeout, a forced stop failing, the terminal unreachable, two
  panes claiming the worker) is a needs-you too, nothing freed: fix what it names, then `obor resume T-xx` retries.
  `obor restart <agent> --stop` stops the same way.
- `obor restart <lane's worker>` while its lane has a task restarts it with the task's open job: a fresh session gets
  the job's wake as its first prompt, a resumed one has it typed (`job T-xx/n/work: its wake …`). It never leaves an
  idle worker with no job; with no task on the lane it is unchanged.

## obor stop and obor start
`obor stop ["<why>"] [--force] [--free [--dry-run]]` puts the project to sleep: serve paused first, every agent but yours stopped, serve
ended, the project out of `obor projects`, its hooks standing down (`STOPPED <name>`; files and config stay). A task in
progress refuses it; `--force` goes on and keeps those tasks open in the log — `obor start` wakes the project and they
continue there. `--free` also removes the project's clean worktrees under `lanes.dir` (configured lanes, role
worktrees, `merge`, `merge-nightly`, any other registered worktree of the repo there) — while any task is open, every
lane worktree is kept (clean or not), and one line names the open tasks — on an already-stopped project
too: a dirty worktree is kept with a line naming it and why, each removed worktree's line shows the ignored files that
go with it, and the last line is the total freed; `--dry-run` prints the same lines and removes nothing. Branches,
config and the store stay, and `obor start` adds missing lanes, role worktrees and scratch back. It refuses from a
worker lane, with serve down (start it first), when the terminal does not answer, and (for `--free`) when a serve or
an agent of the project is still live; a serve that is not launchd's (in a pane, or run by hand) is asked to exit over
its socket. `obor start` installs serve again, registers the project and ends the stop's pause (`STARTED <name>`;
agents start on first use).

A project also goes to sleep by itself: once no agent of it (you included) was live for 24 hours and no task, review,
brief or nightly is open, serve runs `obor stop "no agent for 24h"`. The owner gets one note, and `obor status` there
says `asleep: no agent for 24h; obor lead wakes it`. `obor lead` runs `obor start`'s steps first; lines that were not
delivered reach you then.

## obor uninstall
`obor uninstall [--dry-run] [--discard] [--purge] [--force]` undoes what `obor init` set up, in reverse order, and
prints one line per step: `agents`, `serve`, `panes`, `worktrees`, `branches`, `githooks`, `plugin`, `plugin-links`,
`projects`, `stopped`, `config`, `state`, each `done`, `already`, `skipped` or `kept: <why>`. A second run reports
`already` for each step it has nothing left to do for. `--dry-run` prints the same list and changes nothing.

- Refusals come first and change nothing, `--dry-run` included: serve not answering while the project is still set up
  (a serve job, a worktree under `lanes.dir`, obor's git hooks) or with `--purge`, because the open tasks cannot be
  known (`FAIL serve is not running, so open tasks cannot be checked: obor start, then obor uninstall`; `--force` goes
  on, and a project already uninstalled needs no serve); a task in progress (`--force` goes on and stops the agents;
  the tasks stay in the store); a lane or role worktree that is dirty; and a `task/*` branch that serve's prune does
  not list as merged (listed; `--discard` removes those too; with serve down, which `--force` allows, every one).
  A worker's run is refused.
- Order: the project's agents and serve stop (as `obor stop` does, with no marker and no pause left behind) and serve's
  service job is uninstalled (launchd on macOS, systemd user unit on Linux), `obor.web` / `obor-web.service` with the
  machine's last serve job; the project's panes close in the
  terminal (herdr: the panes labelled with the project's agents, the tabs go with their last pane; hc: the terminals
  labelled `obor.project`, then herdr-app's tabs they leave empty and its project space; rex: the project session's
  terminal blocks, and the session itself when empty) — never another project's
  pane, nor the pane the command runs in (OBOR_PANE, else the terminal kind's own variable: herdr's `HERDR_PANE_ID`,
  hc's `HC_TERMINAL_ID`, rex's `REX_BLOCK`), which stays in its tab and space; every worktree directly under `lanes.dir` (lanes, role worktrees, `merge`,
  `merge-nightly`) is removed, and the registration of one whose directory is gone; the `task/*` branches serve's prune
  takes (with `--discard` the rest) and the refs under `refs/obor/` are deleted, each line with the tip sha it had;
  `core.hooksPath` is unset (one that is not obor's stays); the project-scope plugin is uninstalled when
  `.claude/settings.json` is untracked (a tracked one stays: uninstall dirties nothing tracked); the project leaves the
  machine's list; `obor stop`'s marker is removed.
- Kept: `.obor/config.json` and every committed file, and `.obor/state` (store, logs, backups). `--purge` also removes
  `.obor/state`, `.obor/drafts`, `.obor/local.json` and `.task-run`. `obor init` afterwards sets the project up again
  from the kept config.
- Not touched: the kit itself (`~/.obor/bin`, the `obor-kit` checkout) and committed files.

## obor drive and obor land
The owner iterates by hand (the web page's design after a worker's first pass, say) in a plain interactive agent on its
own branch, then sends the result through the same gate, integrator and merge as any task. A drive is a task on a
lane: serve sends it no jobs, its watchdog does not watch it, and a merge watch on it has no line until it lands.

- `obor drive <name> [--model <model>[:<effort>]]` — a new task (the next T-xx, its spec `Owner drive: <name>` stored
  by serve) on the first free lane, on branch `task/T-xx`; the model defaults to the hard level's first. Serve prepares
  the lane; the command then starts the drive agent
  (`<lane's worker>-drive`, role driver) in a pane placed as a lane's (a lanes tab), its first prompt one line saying what it
  is. Replies: `DRIVE T-xx → <LANE> (<agent>, <model>)`, the start's lines, then `OK T-xx: <agent> drives in lane
  <LANE> on task/T-xx; obor land T-xx when done`. No free lane is a refusal naming the lanes' states, never a wait.
- A drive is new work only: `obor drive <T-xx>` on a task that is not a drive (a worker's,
  whatever its state) is refused, `FAIL T-xx is not a drive; obor drive <name> starts one`, nothing recorded, the
  worker runs on. A worker's task is answered, moved (`obor dispatch <T-xx> --model`) or dropped, never taken over.
- Retry: `obor drive <T-xx>` or `obor drive <name>` on a drive already starts its agent again on its recorded
  lane and type when it is not running (a failed start's retry: `DRIVE … again: its agent is not running`, nothing
  recorded); running: `DRIVING T-xx → <LANE>: <agent> runs already (pane <id>)`, then `OK …`, nothing started.
- `obor land <T-xx|name> ["<summary>"]` — commits nothing (a dirty lane worktree is refused with its paths); submits the
  branch head on the owner's behalf, the summary as its report (default: the branch's commit subjects): `LANDED T-xx:
  submitted (gate, review and merge follow)`. From there it is an ordinary task; after the merge the drive agent is
  stopped and the lane freed.
- Back to the drive, never to a worker: a red gate, the integrator's sendback or hold (any count) make the task
  `driving` again, with one line to you: `[obor] T-xx back to its owner's drive: <why>`.
- `obor status` and `obor web` show the task as `driving`; `obor drop` works on a drive as on any task.
- A drive and you message each other. The drive agent runs `obor tell-lead "<text>"` (`obor lead` starts you,
  so its way to you has this name; a worker, reviewer, the owner or you are refused): you get the line
  `[obor T-xx drive] <text> (reply: obor resume T-xx "…")`, posted like your other lines. That reply must reach the drive,
  so tell-lead is refused (naming the state) from a land on — submitted, gating, under review — until the task is
  `driving` again. Your `obor resume T-xx "<text>"` on a driving task needs no open question: the drive agent gets
  `[obor answer] <text>` typed into (or posted to) its pane once it is idle, held while it is busy (reply `ANSWERED T-xx:
  obor serve sends <agent> the answer`).
  Each answer is its own line; one still undelivered when the drive lands or is dropped closes unsent. Use it for
  direction: contracts, protected docs, queued work.

## Other commands
- `obor flakes` — prints tests that failed and then passed on a retry in the last 7 days.
- `obor sessions prune [--dry-run] [--yes]` — deletes unrecorded sessions obor does not need machine-wide (stopped
  projects included: probe leftovers and unrecorded worktree sessions; serve deletes recorded ones). Defaults to dry
  run; `--yes` deletes them.
- `obor run <name> [args…]` — runs a configured `commands.<name>` under its timeout (`obor run <name> --help` prints
  its configured command line without running it).
- `obor config [get <path> | validate]` — prints the effective config, reads one path, or validates the checkout's
  config and CLI project files.
- `obor events [--follow] [--all] [--after <seq> | end | <name>=<seq>[,…]] [--json]` — streams the event log (see
  `docs/agents/integrations.md` for integration usage).
- `obor version` — prints this binary's version and where it came from.
- `obor setup <subcommand>` (`lane`, `pane`, `role`, `githooks`, `agents`, `mcp`, `show`, `check`, `rename`) — see
  `skills/setup/SKILL.md`.

## Other `[obor]` lines from serve
- `[obor] <agent> finished <RV-n>: <reviews>/<file>.md — <result>` (or `(no Result line)`) — reviewer finished a review
  or verify brief (`review-brief.md` §2–4).
- `[obor] <agent> waits on the owner: <what it waits on> → obor read <agent>` — a role agent sits at a permission
  prompt, question or trust dialog; read the pane and tell the owner in one line what is asked. The lead cannot answer
  the dialog. If the agent went on without the permission, check its result for what is missing.
- Project and watchdog needs-you lines (`[obor] needs-you …`, also shown by `obor status`):
  - `disk: disk low: <N> GiB free on <root>` — holds gates and nightly while under 5 GiB free; free disk space (clears
    once above 5 GiB).
  - `trust: …` — serve-started fresh agent held at "Trust this folder?"; ask the owner to approve it in that pane
    (clears once dismissed).
  - `lane:<LANE>: … → obor setup lane <LANE>` — serve failed to add or set up a configured lane's worktree; fix the
    error and run `obor setup lane <LANE>`.
  - `serve:` (serve restart on the new obor binary failed: `<err>`) — automatic self-restart on a new binary failed;
    check serve's log and run `obor serve restart`.
  - `rule: rule <name> failed 3 passes in a row (serve's log names the errors)` — a serve rule failed repeatedly; check
    serve's log.
  - `loop: loop: <err>` — merge loop hit an adapter or lane-read error; check the error and terminal/config (clears on
    the next clean pass).
  - `<T-xx> (<LANE>): interrupted by the owner, waiting: obor resume <T-xx>` — an interrupted worker sat quiet; send a
    line with `obor resume <T-xx> "<text>"` or let the owner continue in its pane.
  - `<T-xx> (<LANE>): agent …` (not identified / ambiguous) — two panes claim the lane's agent; check `obor status` and
    panes to stop or relabel the duplicate.
- In `obor status` and obor web only (serve sends no lead line for it): `needs-you msg: …` — a queued line has waited
  24 h for delivery or a `--fresh` brief failed to start; inspect `undelivered:` in `obor status` or re-brief.
