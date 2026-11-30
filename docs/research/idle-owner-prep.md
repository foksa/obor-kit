# Prep for `obor idle --owner`: what the spec needs

Owner 11-30: build the owner-wait (`docs/research/lead-feedback-idle-visual.md` A, option 1). An owner-wait also ends
after 12 h. This doc gives the spec its facts from source: where things live, which lead kinds can report "a person
typed", the one check the owner has to do, and a case table. Source only, nothing built or run. obor-kit `staging`
7f527858.

## Answers first

- **Idle key, line, ping and ack** all live in `internal/app/idle.go`. The two rules are registered in
  `internal/app/rules.go:57-58`. The verb is `cmd/obor/idle.go` (31 lines), and its request is `wire.IdleReq`
  (`internal/app/wire/request.go:366-373`). The fact is `idle.ack` (`internal/app/event/steps.go:145-147`).
  Nothing about idle lives outside these files except the status view (`internal/app/status.go:167`), the help row
  (`internal/help/help.go:41`) and the lead's docs.
- **"A person typed"** is `personTyped(prompt)` (`internal/guard/prompt.go:183-213`), together with the origin-field
  check before it (`prompt.go:70-80`). Today both run only on the worker branch. The lead branch (`prompt.go:51-65`)
  returns before them, and `guard.Turn` skips the lead (`internal/guard/stopfailure.go:86`). So the lead's hook tells
  serve nothing about prompts today.
- **Kinds that can tell:**
  - Claude, OpenCode and pi report the owner's typed text and mark obor's own prompts with `[obor `, so
    `personTyped` holds for all three.
  - **agy cannot tell.** A turn started by an obor line (agentapi) carries the owner's *previous* prompt as
    `lastUserInput`, so it would read as "the owner typed".
  - **Codex** has no hooks in obor.
- **Owner's one step** (after the build, as its acceptance check): with an owner-wait in force, send any short
  prompt to the lead's session from the Claude phone app. Then `obor idle` must no longer show the wait. Details are
  below. Before the build there is nothing to observe: an empty `UserPromptSubmit` leaves no trace in a Claude
  transcript.

## Where things live

| What | Where |
|---|---|
| The idle key: the newest end record's seq (merge, drop, last after-merge step, brief end, review request end) | `idleEnd`, `internal/app/idle.go:178-200`; `idleNow` `:92-149` (not ok while anything is in flight) |
| The state is open when nothing is in flight, the project has a lead, and the ack's key is not the end's | `idleOpen`, `idle.go:227-230` |
| The first line goes after `idleSettle` (1 min) | `idleRule`, `idle.go:232-238`; const `:30`; rule row `rules.go:57` |
| The 30-min re-ping: the line again plus `panes.Notify` "obor: <project> is idle" | `idlePingRule`, `idle.go:240-253`; `idlePingAfter` `:27`; rule row `rules.go:58`. "Once per key" comes from the rule runner's `did` map (`p.folded.did[event.Of{Kind: ruleIdle, Seq: n.end}]`, `idle.go:245`) |
| Line text | `idleLine`, `idle.go:255-258` |
| The ack: `obor idle "<why>"` records `idle.ack{key, why, by, call, reply}`, lead or owner only (`leadOrOwner`). It refuses with `NOT IDLE: …` when something is in flight. With no agent the ack is recorded as `by: owner` | `idleCall`, `idle.go:275-312`; socket route `internal/app/socket.go:141` |
| Fold: only the last ack is kept (`p.folded.idleAck`) | `foldIdle`, `idle.go:70-82`; field `internal/app/app.go:300-301` |
| `obor idle` with no text: `IDLE …` / `NOT IDLE …` | `idleText`, `idle.go:316-326` |
| CLI verb: one optional argument and no flags today, so `--owner` is new parsing | `cmd/obor/idle.go:19-31`; usage `internal/help/help.go:41` |
| Wire request: `Why` only (JSON name `note`) | `internal/app/wire/request.go:366-373` |
| Status line `idle: <why>` | `internal/app/status.go:167` |
| Lead docs that state the rule | `skills/lead/commands.md:75-96` (§ obor idle); `skills/lead/SKILL.md:90-92` ("Never end a turn unwired") |
| Lead's prompt hook (where "owner typed" would be reported) | `guard.UserPromptSubmit`, `internal/guard/prompt.go:27-65`; caller `cmd/obor/main.go:292-307`, which calls `turn(…)` after it. That call does nothing for the lead (`guard.Turn`, `stopfailure.go:70-87`) |
| The classifier | `personTyped`, `prompt.go:183-213`; origin fields `prompt.go:28-38, 70-80`; contract payloads `internal/guard/testdata/prompt-*.json` |

Points the spec has to decide. Source does not settle these.
- `idleCall` refuses an ack while something is in flight (`idle.go:300-301`). The lead often waits on the owner
  while tasks still run, so `--owner` should be accepted then too. It is a state, not an answer to one key.
- `foldIdle` keeps one ack. The wait needs its own field, or the ack gains `wait`/`since`, so that a later plain
  ack can end it and a key change does not.
- "Ends at the lead's next work" needs the seq of a dispatch, brief or review request after the wait's own seq.
  `idleNow` going not-ok is not that: an in-flight task merging also passes through not-ok.

## Does the lead's hook see a person typing? Per kind

| Kind | Prompt hook for the lead | What the hook gets for the owner's prompt | What it gets for obor's own lines | Can tell? |
|---|---|---|---|---|
| claude | native `UserPromptSubmit` (`hooks/hooks.json`) | `prompt` = typed text | Inbox posts start with `[obor ` (`docs/design.md:589-591`). Subagent hand-backs, other sessions' messages, task notifications and auto-continuations come as envelopes or origin fields that `personTyped` and `prompt.go:70-80` drop | **yes** |
| opencode | obor's plugin: session hook `prompt` → `obor hook user-prompt-submit` (`opencode/obor.js:737-747`) | `prompt.text` | An inbox line becomes a prompt marked `metadata.obor: "line"` with text `[obor …` (`obor.js:334-351`), so `personTyped` drops it. A stop's block reason (`metadata.obor: "stop"`) runs no hook (`obor.js:740`). Child (subagent) sessions run no hook (`obor.js:63, 488`) | **yes** |
| pi | obor's extension: `input` (busy session) or `before_agent_start` (idle session) → `user-prompt-submit` (`pi/obor.js:14-16, 729-769`) | The raw typed text (`typed`, from `input`) | Inbox lines are custom messages, not prompts. The wake run reports `WAKE` = `[obor inbox] …` (`pi/obor.js:82-86, 749-756`). The stop's continuation and other custom runs report nothing (`:749-750`) | **yes** |
| agy | `PreInvocation` with `invocationNum 0` → `user-prompt-submit`, `lastUserInput` → `prompt` (`kinds/agy/kind/hook.go:31, 240-245`) | `lastUserInput` = typed text | A line goes through `agentapi send-message` (`kinds/agy/kind/deliver.go:17-27`). That turn's `PreInvocation` has `invocationNum: 0` and **the previous prompt** in `lastUserInput` (`docs/research/agy-probes.md:200-201`, P3). A finished background task's turn is the same | **no**: every obor line would replay the owner's last prompt as "typed" |
| codex | none (`HooksNone`, `internal/agents/codex/codex.go:926`) | — | — | **no** |

agy, from source only (no probe, as briefed): the hook transport has nothing that tells a line's turn from a typed
turn. `PreInvocation`'s fields as mapped are `invocationNum` and `lastUserInput` (`hook.go:138`). Text equality with
the last reported prompt is not a safe test either: the owner can send the same text twice. So the wait must not
listen to an agy lead's hook. Treat agy like Codex: only the fallbacks end the wait (lead work, plain ack, 12 h).
The kind check belongs where `leadKind` already resolves the lead's kind (`prompt.go:163-168`), or in a new
`agents.Caps` bit (for example `TypedPrompts`), so the rule is per kind and not a name test.

Small gaps for the spec (from source):
- On the lead branch, the origin-field check (`prompt.go:70-80`) must run before `personTyped`, as it does for the
  worker. Extract the two into one function and call it from both branches.
- `personTyped` drops slash commands, so `/clear` or `/obor:lead` by the owner does not end the wait. That is
  acceptable (`lead-feedback-idle-visual.md` A, "What breaks").
- The hook is the lead's, so a typed prompt in some *other* pane does not count. Only the lead's role passes
  `DetectRole` (`prompt.go:49-51`).
- The hook's new call to serve has to fit the hook's time. Claude's hook timeout is 10 s. The lead branch already
  calls serve for lines with the hook's deadline (`hookLines`, `prompt.go:115-124`). Serve down means the call is
  lost, and the 12 h bound covers that.

## The phone check (owner)

Unverified: whether a prompt sent to the lead's session from the Claude phone app (Remote Control: only the lead
keeps it, `docs/design.md:206-207`) fires the local `UserPromptSubmit` hook, and whether its text comes bare or
wrapped (wrapped would need a `personTyped` row). It cannot be checked before the build: obor's lead hook writes
nothing for a plain prompt. In the 60 newest transcripts of this project the only hook traces are `SessionStart`/`Stop`
`hook_success` and `hook_blocking_error`, with no `UserPromptSubmit` entry. So:

**The one step for the owner, after the build:** while the lead has an owner-wait in force (`obor idle --owner
"<why>"`), open the lead's session in the Claude phone app and send `phone check`. The lead (or the owner) then
runs `obor idle`. The wait is gone and the state shows the owner's prompt as the reason: the path works. The wait is
still there: the phone path does not reach the hook. Then the wait ends only through the fallbacks, and the lead can
read the prompt's line in its transcript to see what arrived.

## Case table: event → owner-wait state

W = an owner-wait is in force (recorded by `obor idle --owner "<why>"`, with its seq and time).

| # | Event while W | Owner-wait after | What serve sends |
|---|---|---|---|
| 1 | `obor idle --owner "<why>"` (lead or owner), idle or not | W begins (a new one replaces the old one) | Once per wait: herdr notification `obor: <project> waits on you: <why>`. No line |
| 2 | A new idle key (a merge or drop, an after-merge end, a brief end, a review request end), pipeline empty for `idleSettle` | stays W | One line per key that needs no ack: `[obor] idle: nothing in flight (last: …); waiting on owner: <why> — dispatch what does not need them` |
| 3 | 30 min after that line | stays W | Nothing: no `idle.ping` line and no "is idle" notification |
| 4 | Lead's prompt hook: `personTyped` true and origin not auto (Claude, OpenCode, pi) | **ends** (a fact like `idle.owner_spoke`) | Nothing. A later new key behaves as today (line, then ping after 30 min) |
| 5 | The same hook on an agy or Codex lead | stays W (not reported) | — |
| 6 | Lead's prompt is obor's (`[obor …`), an envelope, a slash command, an auto-continuation or a stop reason | stays W | — |
| 7 | The lead dispatches, briefs a role agent, or makes a review request (seq after W) | **ends** | Today's rules apply from then on |
| 8 | Plain `obor idle "<why>"` (lead or owner) | **ends**; the ack covers the current key as today | — |
| 9 | 12 h since W began | **ends** (computed from W's time, no fact needed) | If the state is open and unacked: today's line, and 30 min later the ping and the "is idle" notification |
| 10 | Owner-side work while W: `obor send` from another project to this lead | stays W (the line is `[obor …`) | — |
| 11 | Serve restart while W | stays W (it is folded from the log); the 12 h counts from W's recorded time | — |
| 12 | Lead `/clear`, handoff restart, or a new lead session | stays W (state is serve's, not the session's) | `obor status`/`obor idle` show it to the new session |
| 13 | Hook call fails (serve down, timeout) | stays W | The 12 h bound or rows 7 and 8 end it |
| 14 | `obor idle` (no text) | unchanged | Shows `IDLE: waiting on owner: <why> (since <time>)` or `NOT IDLE: …; waiting on owner: <why>` |

## Files the spec touches (from the above)

- `internal/app/idle.go`: the wait in the fold (or a new fact step), `idleOpen`, `idleRule`/`idlePingRule`
  wording and suppression, `idleCall` (`--owner`; ack while not idle), `idleText`, the 12 h const.
- `internal/app/event/steps.go`: the new step(s) (for example `idle.owner_spoke`, or a `wait` field on `idle.ack`).
- `internal/app/wire/request.go` and `call.go`: `IdleReq.Owner bool`; one new request for the hook
  (`OwnerTyped{agent}`), or a field on the existing lead-lines request.
- `internal/app/socket.go`: route the new request.
- `internal/app/status.go:167`: the `idle:` line shows the wait.
- `cmd/obor/idle.go`, `internal/help/help.go:41`: flag and usage.
- `internal/guard/prompt.go`: lead branch: one shared `typedByPerson(ev)` (origin check plus `personTyped`), a per-kind
  gate (agy and Codex: no report), the call to serve.
- `cmd/obor/main.go:292-307`: pass the new call, like `leadLines`.
- `internal/agents/agents.go` (if a Caps bit) plus each kind's Caps.
- `skills/lead/commands.md` § obor idle, `skills/lead/SKILL.md:90-92`, `docs/state-model.md` (new fact row),
  `docs/design.md` (Lines to the lead / idle).
- Tests: the rule table for the case rows in `internal/app` (bubble rig), one hook row per kind using the captured
  payloads in `internal/guard/testdata`, one CLI row for `--owner`.

## Unknowns

- The phone path (above). The owner's step after the build answers it.
- Whether pi's `input` event fires for text another extension sends with `sendUserMessage`. obor's extension never
  calls it (grep of `pi/obor.js`), so only a third-party pi extension could cause a false "typed". That case ends the
  wait early, which is safe: it falls back to today's behaviour.
