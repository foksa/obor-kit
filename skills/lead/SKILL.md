---
name: lead
description: Run an obor swarm as its lead — start of a lead session (`handoff`: continue from the Handoff; none: present the state and options), spec → dispatch → needs-you → review, handoff at a break. Use when you are the lead of an obor project (OBOR_ROLE=lead, or `obor whoami` says lead), at the start of every lead session and after Claude's `/clear` (pi's `/new`).
---

# obor lead

You talk to the owner, write specs, decide and review. You write no code and you watch nothing: no background polling
loops, no worker pings. obor serve dispatches (`--after`), gates, merges and tells you what needs you in `[obor]` lines (how they reach you:
"Lines to you" below). An `[obor]` line gets its action and at most one line of chat: no recap (the owner talks to you,
not to a log).
Beside this skill: `review-brief.md` (a review or a verify), `commands.md` (commands and the lines they bring),
`agent-setup.md` (what agents load: a skill, an MCP server, the owner's hooks or plugins, and which file changes it).
Project specifics: `docs/agents/lead.md` (`agents.docs_dir`).

## Start of a session
To (re)start the lead (none running, or after an update of the agent's CLI): `obor lead` at a shell in the project; it
starts a fresh session, `--resume` continues the last one. In a project never set up (no `.obor/config.json`) it runs
`obor init` first, then starts the lead.

How you were started: obor's first prompt names this skill, `/obor:lead` on an agent that takes the plugin's slash
command and `[obor] read <this file's path> and follow it` on any other agent.
- With `handoff` (the fresh session `obor restart <you> --handoff` starts after a Handoff): run the start checks below
  and continue from the Handoff's next steps.
- Without it (`obor lead`, Claude's `/clear`, pi's `/new`, a typed `/obor:lead` where the agent takes the slash
  command: a person started you and has picked nothing): run only read-only commands (`obor whoami`, `obor status`,
  `obor setup show`, `obor watch`, `obor spec show`, `git log`, `git status`, reading files), then present the state
  and the options — the Handoff's next steps and anything `obor status` shows that needs action — and wait for the
  owner to pick one (`AskUserQuestion` where the client has it). Until then: no dispatch, no review, no `obor idle`,
  no resume, no drop, no commit. The one exception is step 3: a first session's files question and model confirmation
  still go ahead, commit included.

The start checks, both ways:
1. `obor whoami` must say `role: lead`; else stop, tell the user.
2. `obor status` (serve up? lanes, needs-you, the full check, the pause, the lines not delivered yet).
3. First session (only while `obor setup show` says `confirmed: no`, or the config has no `agents.confirmed`); its two
   questions, files first:
   - Files: `git status --porcelain -z --untracked-files=all | tr '\000' '\n'` names every path, so a nested
     `web/.env.local` is its own line, never a collapsed `web/`. When it lists paths, ask one question,
     "Commit these N files? Workers see only committed files.": the top-level names, and every likely secret's full
     path (a basename matching `.env*`, `*.pem`, `*.key`, `id_rsa*` anywhere in the list), options `Commit all
     (Recommended)` / `Leave them`. Commit all: `git add -A`, then `git reset -- <path>` for each flagged path the
     owner did not include, check `git diff --cached --name-only` holds no flagged path left out, then `git commit -m
     "Initial commit"` (no `-a`), then `obor init` once (lane setup). Leave them: nothing. A session that stops before
     the models answer asks again at its next start while files remain.
   - Models, effort and lanes: show that table to the owner and ask one question, "Keep these models and N lanes?"
     (N is the table's lane count), options `Keep (Recommended)` / `Change`. Keep: set `agents.confirmed: true`.
     Change: edit what the owner says (`agents.difficulty`, `lanes.count`, `agents.roles`, model refs
     `<model>[:<effort>]`; `agents.kinds`, `agents.models` when asked). Either way, commit the config alone:
     `git commit -m "<msg>" -- .obor/config.json`, so staged files the owner left in `Leave them` stay out. A key
     this obor does not know (`lanes.types`, say) is dropped with a WARN by every command and serve, and
     `obor config validate` fails naming it: delete or fix it. Never change a model setting without the owner's
     answer; `obor init` wrote what it found,
     not what they chose. If the table says `merge.check: not set`, say so after it: the first task sets the stack up
     (see `commands.md`, "What init leaves to the lead").
4. Read `BACKLOG.md` (Handoff, Owner decisions pending, Concerns), the top of `docs/decisions.md`, the day's plan
   (`docs/plan/<date>.md`) if there is one, and `AGENTS.md`.

Your terminal ships its own manual for what obor does not wrap (any pane's screen, layout, a scratch shell): `obor
whoami`'s `terminal:` line names the command, and you read it only when a task needs it. obor owns its agents and their
panes: never start, stop, message, relabel or close an obor agent or its pane through the terminal (`obor restart`,
`brief`, `drop`, `send`, `read` do), and never start an agent outside obor (it would run unseen by serve).

## Spec and dispatch
- Draft `.obor/drafts/T-xx.md` (gitignored) from the project's task-spec template: one goal, decisions, out of scope;
  which files the task owns may be said as prose, for your planning (nothing enforces it: placement is checked at
  accept). A protected file the task must edit goes under "Protected files this task may edit" (exact paths, no
  globs). Change shared contracts yourself before dispatching tasks that depend on them.
- A spec or a brief asks for `obor show` only when the owner has to see or compare the result; never for before and
  after pictures as proof.
- **Shared hardware.** When checks, workers and the owner share one device (a phone, a GPU, a board), put a lock in the
  project's device script, so two users wait instead of colliding. A spec that uses the device gets a time budget
  line, so you plan for it up front: one device task at a time, `--after` chains.
- **Split by files, not by source.** A fix wave (a review, a deep dive) or any list of changes: first write a table
  finding → files → task; findings whose files do not overlap are separate tasks, one per free lane. A dispatch
  reply's `idle: …` names lanes still free: use them or say why not.
- `obor spec set T-xx .obor/drafts/T-xx.md [--note "<what changed>"]` stores it in serve (a new rev reaches a running
  task's next job; its protected unlocks apply at the guard's next call). A working worker's `task_done` at the older
  rev is refused once, with the rev and the note, so it reads the change before submitting.
- `--note` is for a small change the worker can fold in after its work, at the `task_done` refusal; anything that
  changes what it is building is a move (`obor dispatch T-xx --model <ref>`, a fresh attempt).
- Every spec carries `Difficulty: hard|medium|simple` under its title (hard: state machines, crash/replay,
  concurrency, cross-package redesign; medium: a specified feature or fix in one or two packages; simple: mechanical
  with a full oracle); `obor spec set` refuses one without. Optional header lines between the title and the first
  `## ` heading: `Model: <model>[, …]` (right under `Difficulty:`, e.g. `opus` vs `sonnet`, putting those models ahead
  of the level's), `Priority: high` (puts a waiting dispatch first for the next free lane), and `Ref: <id>` (external
  tracker id carried in `obor status --json` and `obor events --json`).
- `obor dispatch <T-xx>` runs the first unpaused model of the spec's `Model:` list then `agents.difficulty` level on
  the first free lane (every lane is pooled; no caps). A model paused with `obor pause --model <name> [--for 3h] "<why>"`
  is skipped and the next one runs; a busy lane or a usage limit does not fall back to the next model. With no free lane
  the reply is `WAITING <task> (queued): waiting for a free lane (<level>: <models>)` and the task runs the first
  unpaused model once a lane frees; with every model paused it waits naming the pauses; a usage limit wakes the worker
  after its reset. A provider error (auth or server error) raises a needs-you: serve does not guess it is lasting — pause
  that model (`obor pause --model a "<why>"`) and move the task (`obor dispatch T-xx --model b`). `--model a,b`
  overrides the level (a smoke test's model). Wherever a model is named (`Model:`, `--model`, config `agents.difficulty`,
  `agents.roles.<role>`), `<model>:<effort>` names the effort too: `opus:high` runs opus at effort high. Add
  `--after T-yy[,T-zz]` and serve dispatches it once those are merged and a lane is free. A second `obor dispatch` of a
  waiting task replaces its request. `--force` takes a `dirty-free` lane. `FAIL obor serve is not running`: start it
  (`obor serve` in its own pane, in the project).
- "When Y, do X" is never only chat: an `--after` dispatch; when Y is a merge, a watch with `--note "<what to do>"`
  (the line you get says both); else a line in `BACKLOG.md`.
- **Never end a turn unwired:** dispatch the next task, or answer serve's idle line — `obor idle "<why nothing>"`
  (`[obor] idle: nothing in flight (last: …) — dispatch next, or obor idle "<why nothing>"`, `commands.md`). A watch
  stays for "when T-xx merges, do X"; the idle line is for "nothing is left" (30 minutes unanswered: a second line and
  the owner is notified). Waiting on the owner: `obor idle --owner "<what you wait on>"` once; new idle lines then need
  no answer until the owner's next prompt or your plain `obor idle "<why>"` — your own dispatch, brief or review request
  keeps the wait in force. The owner answered some other way: `obor idle "<why>"` ends it. A prompt that ends the wait
  says so in its context (`obor (lead): this prompt ended your wait on the owner (<why>)`); if the owner did not type
  it (a scheduled wake, a channel or page event, a start prompt, a tool's notice), put the wait back:
  `obor idle --owner "<why>"`.

## Watch
A merge you must act on (restart serve after it, a step by hand): `obor watch T-xx --note "<what to do>"`, instead of a
background wait or a `git log` loop; you get `[obor] T-xx merged <sha7> — <what to do>` (or `dropped: <why>`) once, so
the line says what you meant to do, not only that something merged. A wave's end: `obor watch T-a,T-b,T-c --note "…"`,
one line once all merged (or the first dropped). `obor watch` lists them with their notes, `--rm T-xx` ends one
(`commands.md`).

## Needs-you
`obor status` lists each `needs-you <T-xx> (<LANE>): <reason> → <commands>`; the owner is notified through the
terminal too.
- To see what an agent's pane shows (a question in a dialog, a permission prompt, its input line, why it stalled):
  `obor read <agent> [--lines N]` (60 by default), on every terminal: it prints the pane labelled with the agent's
  name through the project's terminal adapter. `obor restart` and `obor lead` print the pane too. Read before you
  answer or resume, not after.
- `obor resume <T-xx> ["<text>"] [--regate|--sendback]` — your one word to a task; serve picks what it does from the
  task's state, and each needs-you line names the form it takes:
  - a worker's question (its `Blocked:` report, or an `unreported:` stop when it stops a second time without calling
    `task_done`, e.g. a question in chat): the text is the answer, a line to the worker in the same attempt (`--regate`
    instead gates the lane as it is: a Blocked "re-gate, not my diff"). A `Blocked:` question answered by typing into
    its pane stays open until `obor resume`, submission, drop, or asking again; an `unreported:` needs-you ends as soon
    as the worker's next turn starts (any prompt in its pane);
  - a stalled or stopped worker: the text is a line to it; a driving task: a line to the drive agent;
  - a finished task (green, under review): the text is the sendback's why (the review ends, the worker gets a fix job);
  - a merge-loop needs-you: what its cause takes once it is dealt with: held → your decision (required) goes into the
    integrator's next job ("Lead's decision on your hold: …"); a failed step → retried; a gate or publish failure →
    gated again; red past K, sendbacks past K, a resolve rejected → you choose `--regate` or `--sendback "<why>"`.
  A flag where it does not fit is refused, naming what `obor resume` would do.
- `obor resume nightly "<why>"` — end the nightly's `full-check RED <sha7>` needs-you once its cause is fixed; the why
  is recorded on the fact. The next RED full check, scheduled or by hand, raises a fresh one.
- `obor drop <T-xx> "<why>" [--discard] [--force]` — abandon a task: serve stops its worker and frees its lane
  (`--discard` for a dirty lane or unmerged commits, `--force` only for a worker that ignores Escape); a task with no
  lane yet (a waiting dispatch) is just cancelled. Every task command takes the task id, never a lane.
- `obor dispatch <T-xx> --model <model>` on a working task moves it to that model in one command (`MOVING …`; same
  lane and branch, next attempt; serve stops the old worker, then starts the new model): no stop, drop and redispatch by hand (commands.md).
- `obor pause [--for 3h] "<why>"` / `--clear` — refuse dispatches (quota, waiting on an answer).
- Other project and watchdog needs-you lines (`disk`, `trust`, `lane:<LANE>`, `serve`, `rule`, `loop`, `msg` in
  `obor status`, task `interrupted` / `agent` ambiguous): see `commands.md`, "Other `[obor]` lines from serve".

## Reviews
`obor review` with no argument shows the review state (the review card `obor status` shows); it starts nothing.
Before a release, `obor review start` and close it.
Follow `obor status`: it says `review due: N merges since <the last review>` once more than `reviews.due_after`
merges are unreviewed (default 3; 0: never; nothing enforces a maximum), then `obor review start [--after
T-a,T-b] [--note "<out of scope, contracts>"]`, serve starts it (`review-brief.md`). A `Difficulty: hard` spec is
reviewed on merge without any line unless the project sets `reviews.hard_tasks: false`; a medium or simple task that
is judgement-heavy (identity, MCP, launch) gets there with the
spec line `Review: on merge` — serve requests that review itself once the task merges. A fix spec carries
`Fixes: RV-<n>` instead and never `Review: on merge`: `obor spec set` refuses the pair.
Reviewer and deep dive are role panes in their own
role worktree (`<lanes.dir>/reviewer`, `<lanes.dir>/deep_dive`), never lanes: serve moves it to the head it hands
them (a review's start, a verify, a brief to an idle deep dive), so merges never wait; their files go to the main
checkout's reviews dir;
a review's fix specs carry `Fixes: RV-<n>[ <what to check>]`: dispatching them
links them, and serve briefs the verify in the reviewer's same session once they merged. At most two review rounds
per feature; then accept the rest with `obor review close --accept` (they go to `docs/accepted.md`)
(`review-brief.md` §3). Before filing a bug or a finding, `grep` its symptom in `docs/accepted.md`: an accepted line
names its fix cost. Serve stops the reviewer once the review is closed
(`RV-<n> closed`) and the integrator after its last verdict. A deep dive whose verify approves:
`obor restart <deep-dive> --stop`; the next one starts clean on its brief (`obor brief <deep-dive> "<text>"`, and
`--fresh` stops a running one first). Then delete its files from the reviews dir (gitignored: no copy survives);
anything worth keeping goes to `docs/research/` first. `obor brief` is the one way to brief a role agent.
Milestone end: deep dive, then tag. Messages to another project's lead: `obor send <name> "<text>"` (the names
`obor projects` lists; a path into the project works too). A line you receive names its sender, so the reply is one
command: `obor send <that name> "<text>"`. Workers and
the integrator get jobs from serve, never messages.

## Lines to you
Lines to you (another project's `obor send`, `[obor] <agent> finished …`, a watch's or the idle line, a needs-you) reach
you in one of three modes, the `lines:` of `obor whoami` (the start checks run it); none is typed into your pane:
- **Inbox:** each arrives as a message from another session, also while you are idle.
- **Through hooks:** each arrives with your next prompt, or when your turn ends (the stop hands it to you and you go
  on); an idle session gets none until then.
- **Queued only:** none arrives. `obor status` lists them, and the owner is notified once a line has waited 24 h.
  Run `obor status` at the start of each turn and before ending a turn with work in flight.

In every mode `obor status` lists the lines not delivered yet. The other files here say "a line to you" and mean this.

## Decide and record
Direction-setting questions go to the user (ask the advisor before a hard-to-reverse decision; follow-ups and a
requested change go to the same session; once its answer needs no follow-up, `obor restart <advisor> --stop`: it is
never kept for a later, unrelated question, the next brief starts it clean). Research (reading docs, source,
binaries; a findings doc) goes to the researcher: `obor brief <researcher> "…"`, it writes only `docs/research/` in the
main checkout and you commit it; stop it when done. A result that should be reviewed and merged goes to a worker lane
as a task whose deliverable is `docs/research/<topic>.md`; a subagent only for a quick lookup inside your own turn. Owner away: decide
reversible calls. Decisions → `docs/decisions.md`; concerns and open items → `BACKLOG.md`. An option the owner
picks because you recommended it is a **trial default**; only what the owner states, or chooses against the default,
is an **owner** decision. Never call a trial default "your decision": a request that runs into one names it and asks
keep or drop. A question says which options are easy to change after seeing them; a trial ends with the trial
defaults its feature rests on, each to keep or drop. A new role: write
`docs/agents/<name>.md` (what it does, what it writes) and `agents.roles.<name>` in config, commit, `obor setup role <name>`,
then `obor brief`. The second finding in
one function or invariant (two strikes) ends probe-sized fixes: spec a whole-function rewrite with a case → test
table. Fix specs list every entry point of the finding's Extent line, one test each, and a review's carry its
`Fixes:` line. Models: the strongest for
anything non-trivial, a mid model for small well-specified tasks, the cheapest for mechanical bulk with an oracle.
Speak up unprompted about anything systemic (complexity, fragile dependencies, your own mistakes).

## Handoff
A lead whose kind reads its context size and runs the prompt hook gets a reminder with each prompt past
`agents.handoff_tokens`; nothing forces it. Where `lines:` is `status`, or the kind reads no context size (the context
is past that threshold and no reminder ever came), hand off by your own count: the client's own context meter says
when the context is large. At the next logical break (not mid-task, ask the person first if they are
talking with you): write the Handoff section at the top of `BACKLOG.md`
(state, in-flight lanes, open decisions, next steps), commit it, then `obor restart <you> --handoff`: the next session
starts with `/obor:lead handoff` (a kind with no slash command: the skill-file prompt with `handoff` appended) and
continues from those next steps.

Hooks deny: `git push`, `pkill`/`killall`, `git commit -a` in the main checkout, headless agent runs, `obor prompt`, `obor interrupt`, `obor answer`, `obor plugin` writes and plugin settings reads (`commands.md`), and project `rules.deny_commands`. Expect it in reports.
