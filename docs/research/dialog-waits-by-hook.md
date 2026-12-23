# Waits on the owner from the agent tool's own hooks (owner 12-22)

Question (lead, on the owner's trial default of 12-22): for each of the five kinds, which hook or plugin event starts
and ends a wait on the owner and what it carries; whether a hook can answer; what the screen rule is still for; the
role of the terminal's pane status; the tasks, probes first.

- Date: 2026-12-22, macOS. Installed: Claude Code 2.1.355, codex-cli 0.177.1, OpenCode 2.6.6, pi 1.11.0, agy 1.6.2.
- Evidence marks: **live** = probed before on an older version (`docs/research/question-hooks.md`, 12-06: Claude
  2.1.337, OpenCode 2.2.0, agy 1.5.25); **docs** = the tool's docs read today (`code.claude.com/docs/en/hooks.md`,
  pi's installed `docs/extensions.md`; Codex's hooks page through a summarising fetch, so its wording is not verbatim);
  **binary** = strings of the installed `~/.opencode/bin/opencode`; **open** = no evidence, a probe below answers it.
  Nothing in this file was probed today.

## Recommendation

1. **One rule for every kind: the terminal still says whether an agent works; the hook says whether a pane that does
   not work is at a dialog, and which.** A kind's hook reports a wait's start and end to serve; serve keeps one open
   wait per agent in memory; a pane its terminal reads `idle` or `done` whose agent has an open wait is `blocked`.
   That is the place the screen read holds today (`port.AtDialog`, `internal/app/panes.go:175-192`), so the toast, the
   needs-you, `agent.waiting`, the web's status and the prompt guard need no change (`internal/app/blocked.go:38-60`
   reads the corrected status). `working` is never overridden, as today.
2. **Hooks for Claude, OpenCode and agy's questions; pi's prompt events; Codex stays on the screen rule.**
3. **Keys stay the only way to answer** (owner 12-07: the terminal always shows the question). No hook answers.
4. **The screen rule shrinks to what no hook can see**: trust and other start-up dialogs, agy's permission dialogs,
   all of Codex. For the hook kinds it stays one release as the fallback, then its question and permission parts go.
5. **Questions first** (the incident), permissions after probe P1: Claude agents run `--permission-mode auto`, where a
   permission dialog is rare.

## The wait record

- A hook posts `{agent, session, event: start|end, id, type, text}` to serve (a new `obor hook wait`, the agent from
  `project.Self` as every hook's is). It prints nothing and exits 0 whatever happens, with a short deadline: no
  opinion, so the dialog shows as without it. Serve down or the post refused: no record, and the terminal's own
  `blocked` or the screen rule is the fallback.
- **Closed by** the kind's end event for that id; by any later turn event of the session (Stop, StopFailure,
  UserPromptSubmit, SessionStart: hooks obor already runs, `hooks/hooks.json`); by a newer start (it replaces the
  record); by the pane going. A late or missing end costs nothing while the pane works: `working` wins.
- **A restart of serve** seeds the records from the log's open `agent.waiting` facts that a hook started (the fact gains
  `source: hook` and the id); such a record lives until an end event, a turn event or the pane reading `working`.
- It is status evidence and a note, nothing more: no form, no answer walk, no agreement check with the screen. T-1901
  built a question record with those on 12-06 and T-2011 deleted it on 12-08 (`git show --shortstat 6f9922797`: 9,543
  lines out, frames and tests included); this one is the size of the screen correction it stands beside.

## Per kind

### Claude (2.1.355)

| Wait | Start | Carries | End |
|---|---|---|---|
| question (`AskUserQuestion`) | `PreToolUse`, matcher `AskUserQuestion`: fires before the dialog (**live**) | `tool_use_id`, `questions[{question, header, options[{label, description}], multiSelect}]` | `PostToolUse` of the same `tool_use_id` (its `tool_response` shape: **open**); Esc: `Interrupt`, reason `permission_denied` (**docs**, 2.1.335+); "Chat about this": **open** |
| permission | `PermissionRequest`: "Runs when Claude Code is about to ask you for permission to use a tool" (**docs**) | `tool_name`, `tool_input`, `permission_suggestions`, `agent_id` in a subagent; no `tool_use_id` | approval: no event until the tool's `PostToolUse`, so the pane reading `working` ends it; a "No": no event documented (`PermissionDenied` is the auto classifier's alone), the next turn event; Esc: `Interrupt` |
| plan approval (`ExitPlanMode`) | `PreToolUse` on it, or `PermissionRequest` (**open**) | the plan | `PostToolUse` |
| MCP elicitation | `Elicitation` (**docs**) | `message`, `requested_schema` | `ElicitationResult` |
| trust, login, update, auto-mode setup | none: hooks of every settings file are held until the trust dialog is accepted (**docs**) | | the screen rule |

- `Notification` is not the signal: `permission_prompt` fires about six seconds after the prompt and only if nothing was
  typed, `idle_prompt` about 60 s after a turn, neither carries the dialog, and none marks an end (**docs**).
- **Open, P1 decides:** whether `PermissionRequest` also fires for `AskUserQuestion` (the docs' decision table says
  "AskUserQuestion and ExitPlanMode need this field"). If it does and carries the questions, it is the one start for
  every tool dialog; `PreToolUse` on `AskUserQuestion` then stays only if its `tool_use_id` is needed to pair the end.
- **Answer by hook:** possible (`PreToolUse` `allow` + `updatedInput.answers`, **live**), but the hook holds the
  question away from the terminal while it waits, which the owner ruled out on 12-07. Whether the terminal shows the
  dialog *while* a `PermissionRequest` hook still runs is **open** (the docs say "whichever decides first" for SDK hosts
  only); P1 records it, nothing is built on it.
- obor's `PreToolUse` guard treats a tool it does not know as an edit (`internal/guard/guard.go:112-125`): the wait
  hook is its own hook name and its own matcher group, never `pre-tool-use`.

### OpenCode (2.6.6)

| Wait | Start | Carries | End |
|---|---|---|---|
| question | event `form.created` (`data.form`: `id`, `sessionID`, `metadata.kind: "question"`, one field per question with its options) (**binary**; **live** on 2.2.0) | the questions and options | `form.replied` or `form.cancelled` (`data.id`) |
| permission | event `permission.asked` (`data.id`, `data.sessionID`, `data.source.id`: the tool call) | fields beyond the ids: **open** | `permission.replied` (`data.requestID`) |

- OpenCode's own client keeps its set of open asks from exactly these five events (**binary**), child sessions
  included. obor's plugin already subscribes to events (`opencode/obor.js:558-565`, `:909`); it adds five types. This
  is preferred over the tool hook `execute.before` (which the plugin also has): one mechanism for both dialog types,
  with ids and a real end.
- **Answer by plugin:** no. Replacing the question tool's `execute` works but removes the terminal's form for good
  and cannot hand back (**live**); the server's form reply route is not reachable from the plugin's context.
- No trust dialog. The screen rule is the fallback only.

### agy (1.6.2)

| Wait | Start | Carries | End |
|---|---|---|---|
| question (`ask_question`) | `PreToolUse`, already at the transport (`kinds/agy/kind/hook.go:117`, a `passTool`): fires before the dialog (**live**) | `toolCall.id`, `args.questions[{question, options[string], is_multi_select}]` | `PostToolUse` of the same `toolCall.id` (fires for a tool that ran, `docs/research/agy-probes.md:168`; after Esc "Skip": **open**). `HooksEntry` registers no `PostToolUse` (`hook.go:80-87`): one group, matcher `ask_question` |
| permission | none: the hook answers `ask` before agy's own check, and no event says a dialog shows | | the screen rule (lanes run `always-proceed`: no dialog there) |
| trust | none | | the screen rule |

- **Answer by hook:** no: its answers are allow, deny and ask, and it is killed at 30 s (**live**).
- Existing projects' `.agents/hooks.json` gains the group through `obor setup agents` (a protected file).

### Codex (0.177.1)

- Codex has hooks (`PermissionRequest`: "runs when Codex is about to ask for approval"; `PreToolUse` on local
  function tools, which `request_user_input` is) (**docs**), but obor's Codex kind runs none
  (`kinds/codex/kind/kind.go:141`), and each hook needs Codex's per-hook trust review or
  `--dangerously-bypass-hook-trust`. Start and end stay the terminal's status and the screen rule
  (`kinds/codex/kind/dialog.go`); answer by keys. Giving Codex hooks is its own decision (BACKLOG "Codex hooks"): it
  would also bring the guard and the lead's lines, and is not justified by waits alone.

### pi (1.11.0)

| Wait | Start | Carries | End |
|---|---|---|---|
| an extension's dialog (`ctx.ui.select/confirm/input/editor/custom`) | `ui_prompt_start` (**docs**: "so host/status integrations can report waiting for user"; best-effort, not awaited) | `kind`, `title`; no choices | `ui_prompt_end` |

- pi has no question tool and no dialog of its own beyond trust (obor starts it with `--approve`); `kinds/pi` has no
  screen rule and `pi/obor.js` registers neither event. Two handlers give pi its first wait signal on herdr.

## What the screen rule is for afterwards

| Stays | Why |
|---|---|
| trust (Claude, agy, Codex) and other start-up dialogs | no hook runs before them |
| all of Codex; agy's permission and file-access dialogs | no hook event |
| every kind's rule, for one release | the fallback while a hook post fails (serve down, a session started before the upgrade) |

Goes with the replacement, a release later (decision D3): Claude's question and permission rules
(`kinds/claude/kind/dialog.go`: all but the trust case, about 230 of 256 lines, with `questionFrame`, `free`,
`reviewTab`, `tabRow`), OpenCode's whole rule (148 lines), agy's question rule, their tests and frames. One thing to
settle in that task: `obor answer`'s text refuses a question with no free row (`internal/app/answer.go:138`, the
screen's `Free`); for Claude typed text lands in the free row by itself (**live**, P2 of 12-06), so the check can read
the hook's record instead.

What replaces the fallback as the drift alarm: a live conformance row per hook kind (`WAIT-<kind>`: ask a question in
a throwaway pane, assert the start and the end reach a recording hook), run by the nightly when a tool's version
changes (T-2320's test). A redraw then cannot break waits; a renamed event fails that row the night of the update.

## The terminal's pane status

- It stays the one judge of `working`, and its own `blocked` still starts a wait by itself: on hc and Rex that word
  is the tool's own report (OSC 7501), on herdr it covers whatever has no hook.
- On herdr it is not a hook signal for Claude: herdr's Claude integration registers `SessionStart` only (the user's
  `~/.claude/settings.json`), so its Claude status is herdr's own screen read and breaks on the same redraws. herdr's
  OpenCode plugin maps `permission.asked` and `question.asked` to blocked; `question.asked` is not in the 2.6.6
  binary. obor depends on neither.
- Known gap, unchanged: a dialog the terminal reads as `working` (seen with agy, `question-hooks.md` P5) is no wait.

## Decisions for the owner

| # | Decision | Recommendation |
|---|---|---|
| D1 | Which kinds get hook waits | Claude, OpenCode, agy (questions), pi (prompt events). Codex stays on the screen rule; Codex hooks stay in BACKLOG. |
| D2 | A hook wait turns `idle`/`done` into `blocked` and never overrides `working` | Yes. The other way (the hook overrides `working`) shows an approved permission as waiting for as long as its command runs. |
| D3 | The hook kinds' screen rules: a fallback for good, or for one release | One release, then delete the parts listed above. A fallback nothing exercises breaks unseen at the next redraw; the nightly row is the alarm instead. |
| D4 | Answering through the hook | No; keys stay (12-07 stands). P1 records whether a hook could answer with the dialog on screen, for a later look. |
| D5 | Claude permission, plan approval and elicitation waits | After the question path, in the same wave if P1 shows `PermissionRequest` behaves as documented. |
| D6 | What the wait's text is used for | The question's text (a permission: its tool and command) becomes the needs-you line's, the toast's and `agent.waiting`'s `note`, in place of the screen's lines; the options stay in serve's memory until something needs them. The 3-day text retention covers it. |

## Probes (the first tasks)

Each runs as `tests/conformance`'s live tier does (`live_dialogs.go`, `dlgRun`): a throwaway herdr session, a fresh
scratch dir outside any obor project, the probe's own hook or plugin (never obor's) that only appends each event's
JSON with a timestamp to a file and answers nothing. The pane's status and screen are read every 200 ms. Rows
`WAIT-<kind>-<probe>`, captures under `tests/conformance/testdata/waits/`, results appended to this file.

**P1 Claude** (Haiku; hooks from `--settings`: `PreToolUse` matcher `AskUserQuestion|ExitPlanMode`, and with no
matcher `PermissionRequest`, `PermissionDenied`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Interrupt`,
`Stop`):

| Step | Do | Record |
|---|---|---|
| a | default mode; prompt: ask one `AskUserQuestion` (Red, Green, Blue), then name the choice; press `2` | every event before the first dialog frame and its time; whether `PermissionRequest` fired and with what; `PostToolUse`'s `tool_use_id` and `tool_response`; key-to-event delay; the status throughout |
| b | the same question; Esc | `Interrupt`'s `reason`; which of `PostToolUse`, `PostToolUseFailure`, `Stop` did not fire |
| c | the same; the "Chat about this" digit | the events |
| d | the same; typed text and Enter | `tool_response` |
| e | prompt: run `sleep 20; touch probe.txt`; approve | `PermissionRequest` against the first dialog frame; every event between the approval and `PostToolUse`; when the status reads `working` |
| f | the same; choose No | the events until the turn ends |
| g | the same; Esc | `Interrupt` |
| h | `--permission-mode auto`; steps a and e | whether a dialog shows; `PermissionDenied` |
| i | the `PermissionRequest` hook sleeps 20 s, then exits with nothing | whether the dialog is on screen during the sleep and takes a key; a second run where it returns `allow` at 10 s |
| j | the same hooks from a scratch plugin's `hooks/hooks.json` (`--plugin-dir`); steps a and e | whether each event fires from a plugin |
| k | an untrusted scratch dir | no event before the trust dialog is accepted |

**P2 OpenCode** (`--standalone`; a scratch plugin named by `OPENCODE_CONFIG` that logs `ctx.event.subscribe` for the
five types, then once with no type filter, and the tool hooks `execute.before`/`execute.after`):

| Step | Do | Record |
|---|---|---|
| a | one question; its digit | `form.created`'s whole data, `form.replied`; times against the first frame; `location` on each |
| b | a question; Esc | `form.cancelled` |
| c | config `permission: {bash: "ask"}`; a shell command; Allow once, then Always, then Reject | `permission.asked`'s whole data, `permission.replied` |
| d | a question asked by a subagent | which `sessionID` the events name |

**P3 agy** (workspace `.agents/hooks.json`: `PreToolUse` and `PostToolUse` matcher `*`, `Stop`, `PreInvocation`,
`PostInvocation`; `ask_question` answered `{"decision":"ask"}`):

| Step | Do | Record |
|---|---|---|
| a | one question; its digit | `PostToolUse` of `ask_question`: its `toolCall.id`, its delay |
| b | a question; Esc (Skip) | the events |
| c | default mode; a `run_command` that asks; approve | any event between `PreToolUse` and the approval (none expected) |

**P4 pi** (a scratch extension by `-e`: a tool that calls `ctx.ui.select`, and loggers on `ui_prompt_start` and
`ui_prompt_end`): the select answered, then Esc, then a `confirm`; record both events against the dialog's first
frame and the status.

## Tasks, in order

| # | Task | Notes |
|---|---|---|
| 1 | P1 (Claude) | conformance rows and the addendum here |
| 2 | P2, P3, P4 | beside 1 |
| | the lead puts D2 and D5 to the owner with the probes' facts | |
| 3 | Serve's wait record: the wire method, `obor hook wait`, the correction reads it, the fact's `source` and id, the seed at load | driven by tests alone, no kind yet; `docs/design.md:516` and `:852`. Tests: the open/close rule as a table, one rig row for the corrected status |
| 4 | Claude questions: the `hooks/hooks.json` groups (`PreToolUse` and `PostToolUse` on `AskUserQuestion`, `Interrupt`) | the row `WAIT-claude` in the nightly's tool-update test |
| 5 | OpenCode: the five events in `opencode/obor.js` | `WAIT-opencode` |
| 6 | agy: `ask_question` in the transport, the `PostToolUse` group, `obor setup agents` | `WAIT-agy`; an UPGRADE line for existing projects |
| 7 | The wait's text as the note (D6): `blockedRead` asks the record before the screen (`internal/app/watchdog.go:374`) | |
| 8 | Claude permission, plan approval, elicitation (D5) | only what P1 confirmed |
| 9 | pi: the two handlers | |
| 10 | A release later (D3): delete the hook kinds' question and permission screen rules, their tests and frames | settles `answer.go:138` |

Tasks 4, 5, 6 and 9 are independent once 3 is merged.

## Concerns

- **The same ground a third time.** A hook-fed question record was built (T-1901) and deleted (T-2011) this month.
  What keeps this one small is D4 and D6: it feeds a status and a note. A task that adds a form, an answer or a
  screen-agreement check to it should go back to the owner first.
- **Claude's permission end has no event.** Between an approval and the tool's end nothing fires; the plan leans on
  the terminal's `working` there. If P1e shows herdr does not read `working` promptly after an approval, task 8 needs
  `PostToolUse` for every tool (a process per tool call), which is a cost to decide, not to assume.

## Results (P1 Claude, 2026-12-22)

Claude Code 2.1.355 (Haiku 5.5), herdr 0.9.5, macOS. `make conformance KIND=claude TIER=live TURN=1 WAITS=1`: 14
rows pass in 6 min 14 s. Rows: `tests/conformance/live_waits_claude.go`; timelines (`claude-<step>.jsonl`) and the three
dialogs' screens (`claude-{a,e,k}-frame.txt`): `tests/conformance/testdata/waits/`.

Times are milliseconds from the first screen read that shows the dialog. The screen is read every 200 ms, so a dialog may
have been drawn up to about 200 ms before its 0: a hook at -100 is not proved to run before the drawing. A hook's time is
its script's start. Each dialog was held 8 s before its key.

| Step | What fired, in order | End and status |
|---|---|---|
| a: question, `2` | `PreToolUse` -126, `PermissionRequest` -106 (both `AskUserQuestion`), `Notification` +5897 | key +8204, `PostToolUse` +8222 (the same `tool_use_id`), `Stop` +9601. Status: working, blocked at +201, working at +8578, idle |
| b: question, Esc | the same start | key +8338, `Interrupt` +8368; no `PostToolUse`, `PostToolUseFailure`, `PermissionDenied` or `Stop`. Status: blocked to idle |
| c: "Chat about this" | the same start | 2.1.355 draws no such row. `5`, its digit before, is typed into the free row (`❯ 4. 5`) and fires nothing; Esc then gives `Interrupt` and leaves the `5` in the prompt box |
| d: typed `Purple`, Enter | the same start | `PostToolUse` 19 ms after the text; the answer is `Purple` |
| e: `sleep 20; touch probe.txt`, Yes | `PermissionRequest` -56 (`Bash`), `Notification` +5944 | key +8085, status working at +8364, `PostToolUse` +28142; no event between the key and `PostToolUse` |
| f: the same, No (`4`) | the same start | `Interrupt` 13 ms after the key; no `Stop`; the command did not run |
| g: the same, Esc | the same start | `Interrupt` 28 ms after the key; the same as f |
| h: `--permission-mode auto` | question: as a. Command: `PostToolUse` and `Stop` alone | the question shows its dialog; the command runs with no dialog, no `PermissionRequest` and no `PermissionDenied` (nothing was denied) |
| i: `PermissionRequest` sleeps 20 s | the dialog is on screen while the hook runs | `1` at +8202 closes it (gone at +8369) and the command starts; the hook returns at +19956 with no effect |
| i: it returns `allow` at 10 s | the same | the hook returns at +9893, the dialog is gone at +10080 and the command runs, no key sent |
| j: the hooks from a plugin | question as a, command as e | the same events as from `--settings` |
| k: untrusted dir | nothing in the 5 s the trust dialog was held | `SessionStart` 59 ms after the Enter that accepts it (registered for this step alone: none of the plan's events can fire at a start) |

**Fields.** Every event has `session_id`, `transcript_path`, `cwd` and `prompt_id` (`SessionStart` has no `prompt_id`).

- `PreToolUse` (question): `tool_use_id`, `tool_input.questions[{question, header, options[{label, description}],
  multiSelect}]`.
- `PermissionRequest`: `tool_name`, `tool_input` (a question's whole `questions`; a command's `command` and
  `description`), `permission_suggestions` for `Bash` and none for a question. No `tool_use_id`.
- `PostToolUse` (question): `tool_use_id`, `tool_response: {questions, answers: {"<question text>": "<label or typed
  text>"}, annotations}`.
- `Interrupt`: `source: "user"`, `reason: "permission_denied"`, `via: "terminal"`. No tool and no id: it ends the
  session's wait, whichever it is.
- `Notification`: `notification_type: "permission_prompt"`, `message: "Claude needs your permission"`, for a question too.

**The plan's open items.**

| Item | Answer |
|---|---|
| `tool_response` shape of a question's `PostToolUse` | answered: above (a, d) |
| "Chat about this" | answered: 2.1.355 has no such row (c) |
| whether `PermissionRequest` also fires for `AskUserQuestion` | answered: yes, about 20 ms after `PreToolUse`, with the questions and no `tool_use_id`; in auto mode too (a, h) |
| whether the dialog shows while a `PermissionRequest` hook runs | answered: yes, and it takes a key; the first answer, key or hook, wins (i) |
| the end of a refused permission (the table says no event is documented) | answered: `Interrupt`, for No as for Esc (f, g) |
| P1e's concern: whether herdr reads `working` promptly after an approval | answered: within 0.4 s of the key (e, i, j) |
| `ExitPlanMode`: `PreToolUse` or `PermissionRequest` | **open**: P1 has no step that opens a plan approval |
| `PermissionDenied` | **open**: auto mode allowed the command, so it never fired (h) |

**Not asked, seen on the way.**

- **obor's screen rule reads none of 2.1.355's dialogs.** `kinds/claude/kind/dialog.go`'s `Dialog` gives no type for the
  question, the permission or the trust dialog in any step (the timelines' `"frame":"unread"`). Their hint rows are lower
  case and worded anew (`↑/↓ to navigate · enter to select · esc to cancel`, `tab to amend · … · esc to cancel`, `enter
  to confirm · esc to cancel`), the free row is `4. Type something else`, and the trust dialog's choices have no digits.
- **herdr reads `idle` while a question's free row holds text** (c: idle at +8468, the dialog up until +11391). An open
  wait from the hook corrects that under D2; herdr alone does not.
- herdr reads a trust dialog `blocked` about 3.5 s after it shows (k), and the other dialogs within about 0.4 s.

## Results (P2, P3 and P4, 2026-12-22)

Ran with `make conformance KIND=opencode|agy|pi TIER=live TURN=1 WAITS=…` (`tests/conformance/live_waits.go`) on macOS:
OpenCode 2.6.6 (DeepSeek V4.1 Flash, `--standalone`), agy 1.6.2 (`gemini-4-neon-low`), pi 1.11.0 (`claude-haiku-4-5`),
herdr 0.9.5. Captures: `tests/conformance/testdata/waits/<kind>-<step>-*`. One dialog per step, held for 3 s.

How to read the times: the screen and the status are read every 200 ms, so a "first frame" is seen up to about 200 ms
after it was drawn. A start that is less than 200 ms ahead of it is "at the dialog", not proven "before" it. Times
after a key are exact to a few ms (the key's send against the event's own clock, one machine).

**What changes in the plan**

1. **agy: the transport's `ask` for `ask_question` makes the question unanswerable on 1.6.2.** This is a defect in obor
   today (`kinds/agy/kind/hook.go:117`, `passTool`), whatever is decided on waits. With no output instead (what the
   `quietTool` rows answer) the question works as before. Task 6 depends on it; it should be its own fix, first.
2. **OpenCode: a subagent's wait outlives its parent's turn.** The parent's `session.execution.succeeded` came while the
   subagent's question was still open. "Closed by any later turn event of the session" must therefore mean the session
   the ask names, not the agent's root session, and `opencode/obor.js` must not drop these events as it drops a
   child's others (`isMine`, `:584`).
3. **pi: herdr reads `idle` at a dialog**, so without the hook the wait is invisible, and D2's rule is what shows it.

**Open items answered**

| Open item | Answer |
|---|---|
| OpenCode: `permission.asked`'s fields beyond the ids | `action` (`"shell"`), `resources` (the commands), `save` (the patterns "always" would store), `source {type: "tool", messageID, id}` |
| agy: `PostToolUse` of `ask_question` after Esc "Skip" | fires, the same `toolCall.id`, `result: "A1: User Skipped"`; the turn goes on |

### P2: OpenCode

| Step | Start, against the first frame | End, after the key | herdr |
|---|---|---|---|
| a: question, digit | `form.created` −228 ms | `form.replied` +3 ms, `answer: {"q0": "Green"}` | `blocked` at the first frame, `working` after |
| b: question, Esc | `form.created` −155 ms | `form.cancelled` +2 ms, ids only | `blocked`, `working` for one read, then `idle` |
| c: Allow once | `permission.asked` −158 ms | `permission.replied` +1 ms, `reply: "once"` | `blocked` at the first frame |
| c: Always (a second Enter confirms the patterns) | −68 ms | +2 ms after that Enter, `"always"` | `blocked` 303 ms after the first frame |
| c: Reject | −95 ms | +2 ms, `"reject"`; the turn ends there | `blocked` 304 ms after |
| d: a subagent's question | `form.created` −152 ms, `sessionID` the **child's** | `form.replied` +2 ms, the child's | `blocked`, then `idle`, `working` 1 s later |
| all: a with no type filter | `form.created` −117 ms | `form.replied` +4 ms | as a |

- **Ids pair:** `form.created` `data.form.id` with `data.id` of its end; `permission.asked` `data.id` with
  `permission.replied` `data.requestID`. Every one of these events has `location: {directory}`, the pane's directory.
- `form.created` also carries `metadata {kind: "question", tool: {messageID, id}}` and one field per question: `key`,
  `title` (the header), `description` (the question), `options[{value, label, description}]`, `custom`.
- With no filter, the only events of a question beside its two are the session's own (`session.tool.called`,
  `session.tool.success` and the like): the five types are enough.
- **d:** the child is told from its `session.created` (`data.parentID`). The subagent runs in the background: the
  `subagent` tool returned at once, the parent's turn succeeded 2.8 s after the child's `form.created`, and the dialog was
  still up. By default a subagent has **no** question tool (OpenCode allows it to `build` and `plan` alone); the step's
  config sets `permission.question: "allow"`. In a run without that, the subagent's shell command raised
  `permission.asked`, also with the child's `sessionID` (seen, not captured), so permissions are the common case.

### P3: agy

The plan has the hook answer `ask_question` with `ask`. On 1.6.2 that never reached a question that could be answered, so
a and b ran with no output for that tool, and `ask` has rows of its own.

| Step | Hook's answer, settings | What showed | Events |
|---|---|---|---|
| a: digit | none; `toolPermission: always-proceed` | the question; herdr `blocked` 200 ms after the first frame | `PreToolUse` −36 ms; `PostToolUse` **+10 ms** after the key, the same `toolCall.id`, `result: "A1: Green"`; `Stop` at the turn's end |
| b: Esc | none; the same | the question | `PreToolUse` −91 ms; `PostToolUse` **+11 ms**, `"A1: User Skipped"`; `Stop` at the turn's end |
| a-ask | `ask`; the same (a lane's start) | `? Which colour do you prefer?` over `Waiting...`, **no choices**; herdr **`working`** throughout | `PreToolUse` alone |
| a-default | `ask`; `agentMode: ""` (a role's start) | first a permission dialog, `tool:ask_question` / `Grant requested permission?` (herdr `blocked`); granted, the same `Waiting...` with no choices, `working` | `PreToolUse` once, before the permission dialog; nothing on the grant |
| c: `run_command`, approved | `ask`; `agentMode: ""` | `Run this command?`, herdr `blocked` | `PreToolUse` −135 ms, **nothing until the approval**, `PostToolUse` +21 ms (`touch` ends at once) |

- In a-ask the digit went into the input box. In one run Agent View (`alt+[`), the digit there and Enter did not open
  the question either. An `--mode accept-edits` start with `ask` raised the same permission dialog.
- **A cancelled turn has no end event.** Esc at a-ask's and a-default's `Waiting...` ended the turn with no `PostToolUse`,
  no `PostInvocation` and no `Stop`. An open record would then read an idle pane as `blocked` until the next
  `PreInvocation`, so agy's closing events must include it.
- Whether the cause is agy's release or a setting it changed was not looked for: on 1.5.25 the same `ask` showed the
  question (`question-hooks.md`).

### P4: pi

| Step | `ui_prompt_start` | `ui_prompt_end` | herdr |
|---|---|---|---|
| select, `down` then Enter | −30 ms | at the answer (1 ms before the tool had it) | `idle` 599 ms after the first frame |
| select, Esc | −66 ms | +1 ms after the key | `idle` 400 ms after |
| confirm, Enter | −163 ms | +1 ms after the key | `idle` 199 ms after |

- Both carry `reason: "ui_prompt"`, `kind` (`select`, `confirm`) and `title`, no choices and **no id**: a start is paired
  with the next end. The end does not say whether the prompt was answered or cancelled.
- herdr reads `working` again within about 200 ms of the dialog closing.

## Results (P5 Codex, 2026-12-22)

codex-cli 0.177.1 on herdr, each start obor's own argv (`--no-daemon`, obor's MCP server) with `-a on-request -s
read-only`, in fresh trusted dirs on a scratch `CODEX_HOME`. Rows `WAIT-codex-<step>`
(`tests/conformance/live_waits_codex.go`), captures `tests/conformance/testdata/waits/codex-*`. Times are ms from the
first dialog frame, read every 200 ms. Marks as above; **listed** = `codex app-server`'s `hooks/list`, no turn run.

**Answer.** Codex's hooks report the start of every dialog tried and the end of every one but a skipped question. A start
can register and trust them by itself, with `-c` options: no file of the user's, no bypass flag, no review.

### What makes Codex run a hook

| Route | What happens |
|---|---|
| `-c hooks.<Event>=[…]` alone | The start stops at `Hooks need review`: `1. Review hooks` / `2. Trust all and continue` / `3. Continue without trusting (hooks won't run)`. herdr reads the pane `unknown`, then `idle`, never `blocked`. "Trust all" writes one `[hooks.state."<key>"] trusted_hash` per hook to the user's `config.toml`; the hooks run in that same session (**live**, `review`). |
| the same with `-c hooks.state={"<key>"={trusted_hash="<hash>"},…}` | No dialog, the hooks run, `config.toml` gains no `trusted_hash` (**live**, `entry`). |
| the same with `--dangerously-bypass-hook-trust` | The same (**live**, `bypass`). It covers every enabled hook of the start, the user's and the project's unreviewed ones too (**docs**). |
| `<project>/.codex/hooks.json` | Untrusted until its hash is trusted, keyed by the file's path, so once per lane dir; not listed at all in an untrusted project (**listed**). |

- The key of a command-line hook is `/<session-flags>/config.toml:<event>:<group>:<handler>`, the event in snake case, the
  indexes from 0. The hash is `sha256:` and the SHA-256 of the group as compact JSON with sorted keys:
  `{"event_name","hooks":[{"async","command","timeout","type"}],"matcher"}`, defaults written out, no `matcher` key when
  the group has none (`cxHookHash`). None of it is documented: the row `entry` fails when it changes.
- `Interrupt` and `SessionEnd` timeouts are clamped to 3 s and the hash is of the clamped value (**listed**).
- `-c hooks…` and `-c hooks.state` add to the user's own: herdr's trusted `SessionStart` hook stays trusted (**listed**).
  `[features] hooks = false` in the user's config turns all of them off; `--enable hooks` turns them on (**listed**).
- **A lane's start needs** the `-c hooks.<Event>` options and one `-c hooks.state` with their computed hashes. The bypass
  flag is the fallback if the hash changes.
- `SessionStart` runs with the first turn, not at the start.

### Which question tool Codex has

- It differs by model. `gpt-6-luna` had `request_user_input_async` in default mode and in Plan mode; `gpt-5.6-luna` had
  `request_user_input` in Plan mode (**live**). Codex 0.177.1 lists it in Default mode too and refuses the call there
  (**live**, T-2346).
- The likely sign is the model's `experimental_supported_tools` (`codex debug models`): `gpt-6.2-sol` lists
  `request_user_input_async`, `gpt-6.1-terra` and `gpt-6-luna` list `send_user_message_async`, `gpt-5.6-luna` lists
  nothing. Not run: terra and sol. So all of obor's starter models probably ask the async way.
- **`request_user_input_async` does not hold the turn.** The tool returns `{"accepted":true}` at once, the question waits
  behind shift+left, and the model works on or sleeps (`clocksleep`, asked for 12 h).

### Per step

| Step | Start | End |
|---|---|---|
| `a` async question, `2` | `PreToolUse` `request_user_input_async`, -71 ms; its `PostToolUse` at -59 ms: **not the end** | `UserPromptSubmit`, 21 ms after the key, 3.5 s when a model request was in flight (it waits for that request's end; the dialog had left), same `turn_id`; its `prompt` is `<send_user_message_question_reply>` around `[{answer, question, questionItemId}]`, and `questionItemId` holds the `tool_use_id` |
| `skip` async question, `⌃]` | as `a` | **none**: the question leaves, no event of it in the next 60 s, the model sleeps on, status `working` |
| `b` async question, Esc | as `a` | Esc in the open question only puts it back behind shift+left: no event, still `blocked`. A second Esc, at the main prompt, ends the turn and the question: `Interrupt`, 12 ms after it |
| `plan-a` `request_user_input`, `2` | `PreToolUse`, -183 ms | `PostToolUse` of the same `tool_use_id`, 11 ms after the key; `tool_response` `{"answers":{"<id>":{"answers":["Green"]}}}` |
| `plan-b` `request_user_input`, Esc | `PreToolUse`, -16 ms | `Interrupt`, 14 ms after the key; no `PostToolUse` |
| `c` command, `1` | `PreToolUse` `Bash` -179 ms, `PermissionRequest` -165 ms | none at the approval; `PostToolUse` when the command ends; status `working` 409 ms after the key |
| `d` command, `3` (No) | as `c` | `Interrupt`, 12 ms after the key: a refusal ends the turn; no `PostToolUse` |
| `e` command, Esc | as `c` | `Interrupt`, 12 ms after the key |

- **A turn that ends takes its unanswered async question with it:** `Stop`, then the held question leaves the screen and
  the pane reads `idle` (**live**, `codex-unanswered.jsonl`: 0.6 s after the question showed). `gpt-6-luna` did this at 4 of
  12 prompts that did not tell it to wait; the rows' prompt tells it to.
- Fields: each event in the table has `session_id`, `transcript_path`, `cwd`, `model`, `permission_mode`, `turn_id`.
  `PreToolUse` adds `tool_name`, `tool_use_id`, `tool_input`: the async tool's is `questions[{title, options[string]}]`, the
  blocking one's `questions[{header, id, question, options[{label, description}]}]`. `PermissionRequest` has `tool_name` and
  `tool_input{command, description}` (the model's reason) and **no `tool_use_id`**. `permission_mode` reads `default` in
  Plan mode too. `Interrupt` has no reason field.
- The matcher `request_user_input_async|request_user_input` ran for both question tools and for no command (**live**).
  `PreModelRequest` and `PostModelRequest` run around every model call and mark nothing about a dialog.
- **Pane status:** herdr reads `blocked` within 0.5 s of every dialog above, the held question and Plan mode's form
  included, and leaves it within 0.5 s of the answer. The kind's screen rule (`kinds/codex/kind/dialog.go`) reads neither
  the held question nor Plan mode's form.

### Could a hook answer (recorded only)

- `PermissionRequest`: allow or deny (**docs**). **The dialog is not drawn until the hook returns**: a hook that slept 10 s
  had it on screen within 0.2 s of its return, not before (**live**, `slow`). So an answer by hook
  keeps the dialog off the terminal, and a slow wait hook delays it.
- A question: no documented output answers it. `PreToolUse` can deny the call or rewrite its questions (**docs**).

### What it means for the plan

- **Questions:** start `PreToolUse`, matcher `request_user_input_async|request_user_input`. End, async: the
  `UserPromptSubmit` that carries the `tool_use_id`. End, blocking: its `PostToolUse`. Both: `Interrupt`, `Stop`. One rule
  for both tools ("the end event is `PostToolUse`") closes an async wait before its question shows.
- **An async wait is open while the agent works.** By D2 `working` is never overridden, so where the terminal reads
  `working` at a held question (hc and Rex did on 0.172.0, `console-probes-dialogs.md`) the hook's record does not make the
  pane `blocked`. That needs a decision before Codex's task; herdr is not affected.
- **A dropped question shows as no wait.** After such a `Stop` the record closes rightly and the pane is `idle`, with the
  question only in the transcript. A line in obor's role texts (wait for the answer, or ask through the report) is the
  remedy, not a hook.
- **A skipped question leaves its record open** until the turn's end. While the model sleeps the pane reads `working`, so
  nothing shows it as waiting.
- **Permissions:** `PermissionRequest` starts, `working` or `PostToolUse` ends an approval, `Interrupt` ends a refusal.
  obor's seed args carry `-a never` (`internal/config/models.go`): such an agent has no permission dialog.
- **Trust dialogs** (the folder's, the hooks') stay with the screen rule: no hook runs before them. The hooks' review
  reads `idle` on herdr, so a start with a wrong hash looks ready while it waits.

## Results (P6 subagents, 2026-12-23)

Claude Code 2.1.357 (Haiku 5.5), codex-cli 0.177.1 (`gpt-6-luna`), herdr 0.9.5 (its Claude rules 2026.10.11.1), macOS.
Rows `WAIT-claude-{sub,own,bare}-*` and `WAIT-codex-sub-*` (`tests/conformance/live_waits_claude.go`,
`live_waits_codex.go`), 16 pass; timelines `tests/conformance/testdata/waits/{claude,codex}-{sub,own,bare}-*.jsonl`. Times
are ms from the first screen read that shows the dialog. Each dialog was held 8 s before its first key. The status is read
every 200 ms (longest gap on Claude, from the dialog to 10 s after its answer: 317 ms) and taken from herdr's event stream
beside it, which shows a shorter change too.

**A2's clause (b) is safe as written:** in no step did herdr leave `blocked` while a permission dialog was up, Claude's amend
field with and without a text and Codex's thread view included. **Codex needs it; no Claude step reached it.**

**What changes in the plan**

1. **V1 did not occur on Claude.** herdr reads `working` for as long as a background subagent runs, the parent's prompt
   idle or not, so an approval gives `working`, never `idle`. The subagent's end starts a turn of the parent, whose
   `UserPromptSubmit` comes before the pane reads `idle` in every step.
2. **V1 is real on Codex.** herdr reads `idle` while a subagent runs, so the pane goes `blocked` to `idle` at the answer, and
   no event obor registers follows until the parent's next prompt: a subagent's end does not wake the parent.
3. **A named Claude session hides a background subagent's dialog: herdr reads `working` from its first frame to its
   answer.** obor names every session it starts (`--name`, `internal/launch/launch.go:1386`). The hook's wait is open, but
   `working` is never overridden (D2), so by reading nobody is told. Neither clause of A2 changes that.
4. **V4 does not occur** on 0.177.1: a Codex subagent raises neither `Stop` nor `UserPromptSubmit`. A3 has no trigger.

### 1. Claude: which events fire

The parent's `Stop` ran 22 s before each dialog. The dialog shows in the parent's pane, headed `Bash command · from the
general-purpose agent`. Every event has the parent's `session_id`; "sub" marks one with the subagent's `agent_id` and
`agent_type`.

| Moment | Events | obor registers |
|---|---|---|
| the dialog | `PreToolUse` sub, `PermissionRequest` sub, -240 to -75; `Notification` (`permission_prompt`, no `agent_id`) at about +5900 | `PermissionRequest` |
| approval (`sub-yes`, `sub-amend`, `bare-yes`) | none; `PostToolUse` sub when the command ends, 15 s later | none |
| refusal, No or Esc (`sub-no`, `bare-no`, `bare-esc`) | none: **no `Interrupt`**, unlike the agent's own turn (P1 f, g). The subagent goes on, and ended 1.5 to 2.2 s later | none |
| the subagent's end | `SubagentStop` sub, then the parent's turn: `UserPromptSubmit` (its prompt a `<task-notification>`) 23 to 98 ms later, `Stop` | `UserPromptSubmit`, `Stop` |
| background agents stopped from the dialog, `ctrl+x ctrl+k` twice (`sub-stop`, `bare-stop`) | no `SubagentStop`; the parent's `UserPromptSubmit` about 100 ms after the keys, `Stop` | both |
| the parent's next prompt | `UserPromptSubmit`, `Stop` | both |

- **Permission mode:** auto raises the dialog too when a permission rule says `ask` (`sub-auto`), with the same events. The
  other steps ran in default mode. All sessions had the rules allow `sleep` and `echo`, ask `touch`.

### 2. Claude: herdr's status for a background subagent's dialog

| Session | Before | At the dialog | After the answer | At the end |
|---|---|---|---|---|
| named, as obor starts one (`sub-yes`, `sub-no`, `sub-amend`, `sub-stop`, `sub-auto`) | `working` | **`working` throughout**, Tab and a text in the amend field too | `working` | `idle` after the parent's turn |
| named, a local command's output under the waiting line (`sub-local`) | `working` | `blocked` at +121 | `working` within 0.2 s of the key | the same |
| no name (`bare-yes`, `bare-no`, `bare-amend`, `bare-esc`, `bare-stop`) | `working` | `blocked` within 0.2 s, until the answer; Tab and a text in the amend field change nothing | `working` within 0.3 s of the key | the same |

- **Why a name matters:** a named session keeps the prompt box's titled border under the dialog. herdr then finds Claude's
  line `✻ Waiting for 1 background agent to finish` right above a prompt box, and that rule (`background_agents_working`,
  priority 965) outranks the dialog's (`bash_permission_prompt`, 850). From `herdr agent explain` in each step.
- After an approval herdr reads `working` from the terminal's title (`osc_title_working`), whatever the last line is.
- obor's own screen rule read a `permission` in every Claude step, the named ones included.

### 3. Claude: a permission of the agent's own turn

| Step | At the dialog | After the answer |
|---|---|---|
| `own-yes` | `blocked` at +1 | `working` 375 ms after the key |
| `own-amend`: Tab, a text, Enter | `blocked` at +123, through Tab and the text | `working` 161 ms after Enter |

So yes: `blocked`, then `working`, in a named session too. `PermissionRequest` has no `agent_id`.

### 4. Codex: a subagent's events

| Moment | Events (all with the parent's `session_id`) | herdr |
|---|---|---|
| the subagent starts, the parent's turn ends | `SubagentStart` with `agent_id`; the parent's `Stop` | `idle` while the subagent works |
| its permission | `PreToolUse`, `PermissionRequest`, both with `agent_id` | `blocked` within 0.2 s, until the answer |
| approval (`sub-yes`) | none; `PostToolUse` with `agent_id` when the command ends | **`idle`** 0.3 s after the key |
| refusal (`sub-no`) | **none**: no `Interrupt` and no `SubagentStop` in the 68 s until the next prompt | `idle` 0.2 s after the key |
| its end | `SubagentStop` with `agent_id`; no `Stop`, and no turn of the parent | `idle` |
| more work for it (`followup_task`) | no `UserPromptSubmit` of its own; `SubagentStop` again | the parent's turn |

- **So no:** `Stop` and `UserPromptSubmit` reach obor's hooks from the parent alone, without an `agent_id`. A prompt typed
  while the pane shows the subagent's thread is refused (`Direct input is disabled`) and raises no event (`sub-thread`).
- In `sub-thread`, `o` in the dialog opens the subagent's thread with the dialog still up: herdr stays `blocked`, then
  reads `working`, not `idle`, after the answer, since the pane shows the subagent's own turn.
- obor's Codex screen rule does not read this dialog in the parent's view, whose last row ends in `or o to open thread`; it
  reads it in the thread view.

**Not captured:** a subagent interrupted from its own thread; two dialogs at once; a terminal other than herdr.
