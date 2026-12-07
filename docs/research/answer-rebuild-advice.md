# Answer rebuild: advice before tasks (advisor, 2026-12-06, revised 2026-12-07)

Asked by the lead: check the rebuilt question answering before tasks, with full functionality: the Claude hook path
end to end, OpenCode (plugin or key walk), the keys face for agy, Codex and permission dialogs, what is deleted, the
browser tests each task adds, and a task split.

Read: `docs/ui/agent-control.md` (Answer panel, N12-N17, its open questions), `docs/research/question-hooks.md` (all
three addenda), `docs/research/question-form-advice.md`, `docs/design.md` (agent-session API, Hooks),
`docs/decisions.md` 12-06, `web/e2e/*`, `internal/web/e2e_test.go`, and the code cited below. Checked today in Claude
Code's hooks reference (`code.claude.com/docs/en/hooks.md`): a hook handler has a `statusMessage` field ("Custom
spinner message displayed while the hook runs"), a command hook's `timeout` defaults to 600 s with no maximum stated,
and "Multi-select answers join labels with commas". Not done: no probe (read-only role), and the Design boards were not
opened; the design is judged from its text.

## Revision 2026-12-07: the terminal always shows the question

Asked by the lead after the owner's decision (`docs/decisions.md` 12-07): "I don't want to have to move from terminal
to web to answer". No hook holds a question away from the terminal. Every kind, Claude included, answers on the keys
path: the hook or plugin posts the question, the dialog shows in the terminal, and the web's answer is typed as keys by
serve's walk. OpenCode on the keys path and "Chat about this" under More keys are agreed.

**This section supersedes sections 1, 3.3, 4, 5 and 6 below and the first verdict.** Section 2 is decided as
advised. The rest of section 3 stands with R4's changes. Tasks are written from this section. Read again for it:
`internal/agents/{question,questionkeys}.go`, `internal/app/{question,answerquestion,answer,blocked}.go`,
`internal/web/rows.go`, `kinds/claude/kind/question.go`. Not done: no probe.

### The verdict now

1. **One road for three kinds.** One record (the posted question), one row rule, one walk engine for the form and for
   the keys face's actions, on Claude, OpenCode and agy alike. Claude's form by walk is already built and has live rows
   (`QST-claude-rule`, `-ruletext`, `-ruledigit`): nothing of Claude's is deleted.
2. **All of section 1's hold goes** (R1). Of task B two small pieces stay: how a question ended (`asked`) and the
   toast's words (R2).
3. **The form stays offered by one row rule** (R3): the row carries the question while the screen shows any of its
   questions, with a `start` flag. The form is live at the start, held past it, and live again back at the start.
   The limit: on Claude a single choice answered in the terminal keeps its `☒`, so that form does not come back. The
   keys face finishes such a dialog.
4. **One defect of the keys face is also the form's**: with Claude's highlight on the free row a digit is text. The
   fix belongs in the one key rule, not in the page (R4).
5. **The posted question should survive a serve restart** (R3). On the hold path the hook dialled again; here nothing
   does, and obor-kit's serve restarts after merges.
6. **Five tasks** (R7): the record and the row; the key rule; the engine and the verb; the page's form; the page's keys
   face.

### R1. What goes from section 1

| Piece of section 1 | Now |
|---|---|
| The hold: `hold: true`, `HOLD`/`SHOWN`, the verdict line, `taken`, the re-dial after a restart (1.1) | gone. The hook stays as it is: one post of 1 s, then it exits and the dialog draws (`cmd/obor/main.go:363-375`, `hooks/hooks.json` 5 s) |
| The answer JSON built in the hook (`allow` with `updatedInput`) | gone. The probe stays in `docs/research/question-hooks.md`; one BACKLOG line "answer by hook: works for Claude, not used (owner 12-07)" |
| The bound: the config number, `question.until`, the ceiling in `hooks.json`, "The form waited until …" (1.4) | gone. The designer's open question 1 is moot |
| The release: N14, Answer in terminal, `obor answer <agent> --terminal` (1.3) | gone: the dialog is in the terminal all along. Open question 2 is moot |
| `statusMessage` on the hook | gone: the hook runs for under a second |
| The effective status, the `held` refusal, the texts that name the form and the release, no dialog mark for `via: hook` (1.2) | gone: R2 |
| The exception to "hooks are fast" (`AGENTS.md`) and to "`working` is never overridden" (`docs/design.md:449`) | not needed: both lines stay as written |
| Equal question texts never held; a second question while one is held | gone with the `answers` map. `parseQuestion`'s check stays as it is |
| No `PostToolUse` (1.6) | still none: it could only tell an answer from a dismissal in the terminal, and the page says "Closed in the terminal" for both |
| N17 `asked`, the page's 3 s for a question that leaves with no word, two pages (1.5) | stay, smaller: R2 |

### R2. What stays of task B

The screen always shows the dialog, so the terminal's own status says `blocked`: herdr's read, hc's and Rex's note,
and serve's correction of an `idle` pane with a dialog on its screen. Every consumer keeps reading `blocked` as today
(`controlOf`, the header, Waiting, the badge, the toast, the prompt's refusal, a brief that waits). No effective
status, no question under `working`. What stays:

1. **`asked: {id, how, at}`** on the entry for 30 s after a posted question's record clears. `how` is `web` when serve
   sent an answer into that pane (a walk, an action or keys) in the 10 s before the pane left `blocked`, else
   `terminal`. The page says "Closed in the terminal" for `terminal`, "Answered from another page" for `web` when it
   sent nothing itself, and keeps a question that leaves with no word for 3 s (a torn poll, a restart).
2. **The toast's body and the lane worker's needs-you** take the posted question's first text while serve holds one
   for the pane. Today herdr gives no note, so the body is the first of the screen's last lines
   (`internal/app/blocked.go:61-64`), which on Claude can be the tab row.
3. **Keys during a walk are refused `busy`** (from section 3.2); today only a second walk is.

### R3. How the form stays offered

Today the row carries the question only while the screen shows its first question untouched
(`internal/web/rows.go:257`, `agents.QuestionAgrees`). A tick in the terminal drops it, and a `partial` or `mismatch`
reply loses its reason line with it (the two `test.fail` cases of `web/e2e/partial.spec.ts`).

**Serve's rule** (one function, `questionOf` in `internal/web/rows.go`):

- The row carries `question` while serve holds the agent's record, its pane is `blocked`, the kind can walk it
  (`QuestionWalkable`), and the screen read shows one of its questions or its last step (`agents.QuestionShown` ≥ 0,
  `internal/agents/questionkeys.go:61`).
- `start` is `QuestionAgrees` on that same read: a flag, no longer a condition of presence. Moving the highlight is
  still a start.
- A read that shows another dialog carries no question. This check stays as the guard against a stale record: a
  permission dialog that follows the question before the sweep saw the pane leave `blocked`.
- The walk's first read keeps `QuestionAgrees` (`internal/app/answerquestion.go:111`): a Submit that races a press in
  the terminal is refused `mismatch`, nothing sent, and the row (question, `start: false`) now gives the keys face its
  reason line.

**The page's rule** is the designer's keys-path bullet under "When the form is offered", for all three kinds: the form
while `start`, unless the owner chose Keys or pressed a key from this page for this question id; else the keys face,
its Form button live while `start` and held with its line while not. The panel's state is kept per question id.
Submit is enabled only while `start`.

**What brings a dialog back to its start**, as the readers read it today:

| In the terminal | Claude | OpenCode, agy |
|---|---|---|
| ↑ ↓ | still the start (R4 covers the free row) | still the start |
| a tick, then the same tick off | held, then back | held, then back |
| an own text typed, then erased | held, then back | held, then back once the box is closed and empty |
| a single choice answered, then Back to question 1 | held for good: the tab keeps `☒` (`ScreenQuestion.Answered`) | back: these readers read no answered mark, and the walk presses question 1's digit again. Not probed live |
| the last step (Review, the Submit page) | held | held |

The Claude limit is a choice, not a need. The walk could answer over an answered question: a digit chooses again, and
`multiKey` already corrects ticks. Only an own text in the terminal's row stops it. Widening `start` to "the first
question shows and no own text is typed" is one condition in `agents`, after a live probe of a digit on an answered
single choice per kind. I would not widen it in this wave: an owner who answered question 1 in the terminal has the
keys face with every action (R4). One BACKLOG line.

**The record across a serve restart.** The record is memory only (`internal/app/question.go:23-24`), and a question
asked while serve is down is never posted (one dial). With a hold the hook dialled again; on the keys path a restart
loses the form for a question that is still up, and obor-kit's serve restarts after merges. Recommendation: serve
keeps its held questions in one state file (mode 0600, written at each hold and clear, read at start, the `seen` flag
with it). The row's screen check keeps a stale one off the page. It is the first piece to cut if task 1 must shrink:
without it the keys face still answers, with the screen's words and no descriptions.

### R4. The actions for Claude, OpenCode and agy

Section 3 stands: the row's `dialog.read.actions`, one pure rule in `internal/agents`, and `walk.run` with a goal.
What changes:

- **Claude's actions are on the main road.** Its dialog is on the keys face whenever the form is not live (the owner
  chose Keys, the form is held, a `partial` reply), not only after a hand-over. Claude's live rows gate the wave as
  OpenCode's and agy's do.
- **The words come from the record for every kind** while the step is one of its questions (labels and
  descriptions), else from serve's first read of the step. `form: false` and `via` are gone.
- **N16's `chat` is not an action.** "Chat about this" is `exits: [{digit, label}]`, a plain digit under More keys
  (owner 12-07).
- **The free row's highlight is the key rule's case.** `singleKey` and `multiKey` name a digit whatever the cursor's
  row (`internal/agents/questionkeys.go:131-160`). On a kind whose free row takes typed text (Claude, not
  `FreeOpens`) with the cursor on that row, the digit lands as text: the form's walk then stops `partial`, and the
  keys face types "4. 2" (the `freerow` test.fail). One fix in `NextKey`, read by the form and by `choose`: Up first.
  If the live probe of Up fails, the fallback is that a cursor on the free row is no `start` on such a kind.
- **A goal other than the form's answers starts from the read as it is**, with no `QuestionAgrees`, and ends on its
  own condition: the step changed, the row's tick changed, the text shows and went, the dialog closed. It runs with a
  record (the step by `QuestionShown`) or without one (an old session, a lost record: the step by the read's title).

What serve sends, from the kinds' facts. `*`: not probed live, section 3.2's list; task 2 starts with these, and an
action is offered only for a kind whose row passed:

| Action | Claude | OpenCode | agy |
|---|---|---|---|
| `choose` | the digit; Up first with the cursor on the free row* | the digit | the digit |
| `text` | the text as typed: with Enter on a single choice, bare on a multi-select (not on hc) | the free row's digit, the text, Enter | as OpenCode; on a multi-select only as the last question |
| `next` | multi-select: Down to Submit, Enter. Single choice: Right* | Tab* on a single choice, Tab on a multi-select | Right |
| `back` | Left* | Left* | Left* |
| `submit` | from the last question: forward as `next`, then on Review Enter with the cursor on row 1 | forward to the Submit page, Enter | Enter, offered only on a last multi-select |

`submit` keeps section 3.1's limit: it never walks past a question it cannot see answered (`partial`, "Question 2 is
still open"). Codex and permission dialogs are as section 3.4 has them.

### R5. What is deleted

| Goes | Where | Replaced by |
|---|---|---|
| The row's agree gate as a condition of presence | `internal/web/rows.go:257-259`, `docs/design.md:464` | R3's rule with `start` |
| A text typed with no key before it, for kinds with a reader | `internal/app/answer.go:87-93` (stays for Codex) | the `text` action |
| The page: the free row as a button that opens a box and presses its digit; choices re-read from each frame; "Chat about this" as a choice; the form dropped on `partial` and `mismatch` | `web/src/lib/console.ts:34-40`, `web/src/ui/AnswerPanel.svelte`, `web/src/lib/question.ts` | the field, serve's read, More keys, the held form |
| The three `test.fail` marks | `web/e2e/keys.spec.ts:108`, `web/e2e/partial.spec.ts:41,71` | passing tests (R6) |
| In the design, never built: `via`, `until`, N14, the hook rows of the path table, boards A1, E1, E2, N16's `chat` | `docs/ui/agent-control.md` | the keys path's rows, for three kinds |

**Not deleted, against section 4:** the record's sweep (`internal/app/question.go:52-73`), Claude's post-only hook,
Claude's form by the walk, its rig tests and its `QST-claude-rule*` rows. Each task deletes the tests of what it
replaces (`AGENTS.md:87-88`). The state file is a new writer; no writer goes.

### R6. Browser tests

The backend (`internal/web/e2e_test.go`) needs first, in task 4: `start` and `asked` per step, a scenario's kind
(today `claude` is fixed, `e2e_test.go:196`), the `action` writes recorded, and frames of all three kinds from the
captures (`tests/conformance/testdata/question/`, `web/src/lib/testdata/questions`).

**Task 4 (the form)**

| Scenario | Asserts |
|---|---|
| Claude form | at the start: the form over the dialog's frame, "Submit types your answers into its dialog."; Submit is one write `{question, answers}`; the Answered card lists the answers; then the prompt box with the draft typed before the question |
| own answer | typing selects the row; Enter in the field sends nothing; no own row where `own` is false |
| put aside and back | a frame with a tick (`start: false`): the keys face, Form held with its line; the tick off: the form returns with the choices made before, unless the owner chose Keys |
| held for good | a Claude frame with `☒`: the keys face stays, Form held |
| partial, mismatch (today's test.fail) | the keys face on the dialog as it is, with the reason and serve's sentence |
| gone, busy | as today |
| closed in the terminal | the question leaves with `asked.how: terminal`: the panel goes at once, the line, the draft back |
| second page | two tabs; one submits; the other says "Answered from another page"; its own Submit gets `gone` or `busy` and the same line |
| blink | the question leaves for one step with no `asked` and returns with its id: the form never leaves, its choices kept |
| still | the form's boxes are equal across repaints of the dialog under it, no layout shift, desktop and phone |
| agy form, OpenCode form | one pass each on their frames |

**Task 5 (the keys face)**

| Scenario | Asserts |
|---|---|
| several questions | a Claude dialog on the keys face: the step strip with the record's words; Next and Back are action writes, disabled at the ends; Submit answers is `{action: submit}`; the line after it |
| free row | a tap focuses the field and sends nothing; Send is `{action: text}`; no write carries the free row's digit |
| freerow (today's test.fail) | a choice tapped with the highlight on the free row is `{action: choose}` and ends at "→ Green", never "4. 2" |
| jumps (today's three, kept) | plus a frame with no dialog for under 2 s and a tick that toggles: boxes equal, no shift |
| More keys | closed by default; "Chat about this" only there; a dialog with nothing read opens the keypad |
| actions offered | only the row's `actions` draw: agy's single choice has no Submit, OpenCode's and agy's frames each one pass |
| permission, Codex | choices as buttons, a digit is one write, no action bar |

### R7. The contract, the tasks, and what the result rests on

```
AgentRow (the stream's status row)
  question { id, start,
             questions: [{ header, question, options: [{ label, description }], multi, own }] }
             while serve holds it, the pane is blocked and the screen shows one of its questions or its last step
  asked    { id, how: "web" | "terminal", at }                    for 30 s after a posted question ends
  dialog   { type, digits, text, free, typed,
             read: { steps: [{ label, answered }], step, choices: [{ digit, label, ticked, free, row }],
                     actions: [...], exits: [{ digit, label }] } }   read: where the kind has a reader

POST /api/v1/agent/answer   { project, agent, call_id } and one of
  { question, answers: [{ options, text }] }     done, partial, mismatch, gone, busy, no_text
  { action: "choose", digit } | { action: "text", text } | { action: "back" | "next" | "submit" }
                                                 done, partial, gone, busy, no_text, mismatch
  { keys }                                       as today; refused busy while a walk runs
CLI: obor answer <agent> <key>… as today, and a twin for each action (docs/design.md:429-430)
```

The letters A-E of section 6 are superseded by these numbers:

| Task | What | Main files | After |
|---|---|---|---|
| **1** | The record and the row: R3's rule with `start`, `asked`, the toast's and needs-you's words, the record across a restart, one log line when serve holds a question for a blocked pane and reads none of it. | `internal/web/{rows,session}.go` (`questionOf`), `internal/app/{question,panes,blocked,watchdog}.go`, `internal/app/wire/{question,status}.go`, `internal/project` (the file's path) | first |
| **2** | The key rule, pure. Step 0, live: R4's `*` rows per kind. Then the reader's steps, labels and screen rows, the `actions` rule, `NextKey`'s free-row case. | `internal/agents/{question,questionkeys}.go` and a new actions file, `kinds/{claude,opencode,agy}/kind/question.go`, `internal/agents/plugin/calls.go`, the captures | first, beside 1 |
| **3** | The engine and the verb: `walk.run` with a goal, the actions on the answer verb with their CLI twins, `busy` for keys, `dialog.read` on the row, the live rows. | `internal/app/{answer,answerquestion}.go`, `internal/app/wire`, `cmd/obor`, `internal/web/{rows,control}.go` (`dialogOf`), `internal/testkit/term.go`, `tests/conformance/live_question.go` | 1 and 2 |
| **4** | The page's form on the keys path for three kinds, the e2e backend's growth, R6's first table. | `web/src/ui/{QuestionForm,ControlSlot}.svelte`, `web/src/lib/question.ts`, `web/src/client/{types,session}.ts`, `internal/web/e2e_test.go`, `web/e2e/` | starts at once from the contract; merges after 1 |
| **5** | The page's keys face, R6's second table. | `web/src/ui/AnswerPanel.svelte`, `web/src/lib/{dialog,console}.ts`, `web/e2e/` | 3 and 4 |

Go tests, beside the rules' tables. Task 1: the row per capture (at its start, a tick, an own text, `☒`, the last
step, another dialog, no record, not blocked); `asked` for each end; a record read back after a restart, and a stale
one kept off the row. Task 2: each capture names each action's next key; the free row's case. Task 3, in the rig: the
walk per goal, with and without a record; `busy`; a press in the terminal between two keys ends `partial`. Live rows
before `task_done`: task 1, a fresh Claude question shows on the row with `start` (the trial-4 case); task 3, the
action rows for claude, opencode and agy on herdr, hc and Rex beside today's `QST-*-rule*` rows.

**What the result rests on** (for the owner to confirm or drop at trial 5; it replaces section 6's table):

| # | Default | Kind |
|---|---|---|
| 1 | The terminal always shows the question; every kind answers by keys | owner 12-07, binding |
| 2 | OpenCode on the keys path; "Chat about this" only under More keys | trial defaults 12-07 |
| 3 | A tap only selects; Submit always; Submit waits for every question | trial default 12-06 |
| 4 | A press in the terminal puts the form aside; it returns at the dialog's start; the highlight does not count | the designer's rule, now for Claude and OpenCode too |
| 5 | On Claude a single choice answered in the terminal does not bring the form back | new, this revision: the row of R3's table |
| 6 | A lane worker's form has no own-answer row | owner rule, unchanged (the lift is moot, 12-07) |
| 7 | The page answers a blocked integrator | lead 12-06, reversible |
| 8 | Codex without an action bar; no form again after `partial` (the keys face finishes) | new, this advice |
| 9 | Serve keeps posted questions in a state file across a restart | new, this revision |

### R8. Concerns

- **Why the keypad showed on a fresh question at trial 4 is not on record.** The gate explains a form lost after a
  press, not one that never came. Other causes the code allows: a session started before the hook existed; a post lost
  to a serve restart; a dialog taller than the 40 rows serve reads (`port.AnswerScreen`), so the reader finds no tab
  row; a narrow pane the reader does not know. Task 1's log line and its live row name the cause the next time.
- **Every kind's main road now reads the TUI.** With no hook path, a Claude Code release that redraws the dialog blinds
  the form and the actions together. The fallback is More keys and the terminal; the `QST` live rows are the alarm and
  should run on each CLI release.
- **Wave size.** Tasks 1 and 4 alone fix the lost form and the two reason lines. If the wave must shrink, cut the
  action bar for OpenCode and agy in task 5, then the state file, never the row rule.
- **Texts that are the lead's or the designer's**: `docs/ui/agent-control.md` (the path table, "When the form is
  offered", boards A1, E1 and E2, N12's `via` and `until`, N14, N16's `chat`, N17 required, open questions 1 and 2),
  `docs/design.md` (the row's question rule and the answer verb), and BACKLOG lines for answer by hook, OpenCode's
  form reply endpoint, a Codex reader and the wider `start`.

## Verdict (2026-12-06; superseded by the revision above)

1. **Claude's hook path is sound. Build it with five changes to the design.**
   - **Serve's status of the agent reads `blocked` while it holds the question** (note `question: <its text>`). One
     rule in serve replaces "counts as blocked whatever its status" in every consumer (section 1.2).
   - **The hook's connection is the hold.** Serve holds the question exactly as long as the hook's socket connection
     is open; every way the question ends is one event on that connection (1.1).
   - **The hook confirms it took the answer** before serve replies `done` to the page (1.1).
   - **The terminal says where the question is**: the hook's `statusMessage`, and a CLI twin of Answer in terminal
     (1.3).
   - **No `PostToolUse` hook.** Serve already knows how a held question ended (1.6).
2. **OpenCode: keep the keys path** (the plugin posts the question, serve's walk answers the form), not the plugin
   answer. The plugin path has no way back to the terminal, and agy needs the keys path anyway (section 2).
3. **Keys face: the row says which actions the dialog takes now, and one walk engine runs them.** Back, Next, Submit,
   the free text and a choice are goals of the walk serve already has. Codex and permission dialogs keep the page's
   screen parse, made still by the height rule (section 3).
4. **The deletion is mostly on the page and in tests.** In Go the row's agree gate and the hook record's sweep go;
   Claude's key facts stay, because the keys face's actions read them (section 4).
5. **Five tasks**: A the hook and serve's hold, B what the status shows, C the keys path's row and actions, D the
   page's form, E the page's keys face. A first; B and C after A; D starts at once from the contract; E after C and D
   (section 6).

## 1. The Claude hook path (superseded 12-07: R1, R2)

### 1.1 Hook and serve: the protocol

Today the hook posts and exits: `hooks/hooks.json` gives it 5 s, `postQuestion` is one dial of 1 s
(`cmd/obor/main.go:363-375`), and serve keeps a record it clears by watching the pane
(`internal/app/question.go:52-73`).

**One request, one connection, kept open while serve holds the question.**

| Step | Hook (`obor hook question`) | Serve |
|---|---|---|
| 1 | Parses the event as today (`internal/guard/question.go:119`). Not postable (no project, a subagent, over the caps): exits 0, prints nothing. | |
| 2 | Sends `question` with `hold: true`, `asked` (now) and `until` (asked + the config's bound). Reads the first line within 1 s. | Answers at once: `HOLD` when it will hold (the kind's hook takes answers, `web.control` is on, the role can be answered, the bound is over 0, the agent's pane is proven, no other question is held for the agent). Else `SHOWN`, and it closes: the record is a keys-path one, as today. |
| 3 | On `SHOWN`, no line, a refusal or no socket: exits 0, prints nothing. The dialog shows. | |
| 4 | On `HOLD`: waits on the connection until `until`. | Holds the record with the connection. The agent's status entry carries the question (1.2). |
| 5 | Reads the verdict line. `answered`: prints the answer JSON, writes `taken` back, exits 0. `released` or `timeout`: prints nothing, exits 0. | Writes one verdict line when the web answers, the owner releases, or `until` passes. For `answered` it waits up to 2 s for `taken`, then replies `done` to the page; no `taken`: `gone`. |
| 6 | Killed (Esc in the terminal, the CLI's end, the hook's `timeout`): the connection closes. | Reads the close: the question ended in the terminal. |
| 7 | The connection closes with no verdict (serve restarted): dials again every 500 ms and sends the same request, with the same id, `asked` and `until`. At `until`: exits 0. | A new serve holds it again from the request alone. |

Why this shape:

- **The record's life is the connection's.** No sweep, no "seen blocked" flag, no turn hook: the lead's turn never
  reaches serve today (`internal/guard/stopfailure.go:86`), so a rule built on turns would miss the lead.
- **It has a precedent.** `events` already keeps its connection and writes its own lines
  (`internal/app/socket.go:74-81`, `internal/app/feed.go:72`). `question` becomes the second such method. The
  handler returns on `a.life.Done()`, so `shutdown`'s `a.reqs.Wait()` (`internal/app/serve.go:163-171`) never waits
  for a hook.
- **`bin/obor` execs the binary** (`bin/obor:74`), so Claude's signal reaches the Go process and the socket closes with
  it. The probe saw the signal ("the hook is signalled at 5 s", `hookesc`).
- **The hook owns the deadline, serve owns the number.** The bound is one config number the hook reads (it loads the
  config already). `until` travels in the request, so a restarted serve keeps the first deadline.
- **`taken` closes the one race where the page would lie**: Submit and Esc in the same moment. Without it the page
  says Answered while the terminal says "Declined to answer".

The answer JSON is built in the hook, the only process that has the call's own input. It echoes `tool_input` as
received (raw JSON, every field) and adds `answers`: question text → the label; an own text as the value; a
multi-select's labels and own text joined with `", "`. Serve sends indices and the own text
(`agents.QuestionAnswer`), checked by today's `questionAnswers` (`internal/app/answerquestion.go:141`).

Details the spec needs:

- **`hooks/hooks.json`**: `timeout` is a ceiling above any bound the config allows (I propose 3900 with the bound
  capped at 3600), since the plugin's file cannot follow the config. A hook killed at its timeout is no opinion (probe
  `hooktimeout`), so the ceiling is only a backstop.
- **Two questions with the same text** collide in `answers` (its key is the text). `parseQuestion` refuses only an
  equal text with equal options (`internal/guard/question.go:100-104`). Add: equal texts are never held (`SHOWN`).
- **A second question while one is held** for the agent is not held. Rare (two question calls in one turn).
- **`AGENTS.md`** says hooks are fast. This hook waits for a person by design; that line needs its exception (lead's
  file).
- **A session started before the update** keeps the old hook (5 s, no `hold`): serve answers `SHOWN` and the question
  takes the keys path. Release note: restart the agents.

Replies of the answer verb on this path: `done`, `gone`. No `partial`, no `mismatch`. Two pages that submit together:
the first takes the waiting hook under the lock, the second gets `gone`. The `owner.answer` fact is today's (chosen
indices, the own text's length, never a text) with the path named.

### 1.2 What the row, Needs you and the notification show

While the hook waits, herdr reads `working` (probe, 0-301 s). The design answers with "a row that carries a question
counts as blocked, whatever its status" (N12), which every consumer must then learn: `format.ts`, `controlOf`
(`web/src/lib/console.ts:18-26`), the Waiting list (`internal/web/web.go:373`), the attention feed, the badge, the tab
title, the toast, the watchdog, and later the app.

**Recommendation: serve reports the agent `blocked` while it holds its question.** Status `blocked`, note
`question: <the first question's text, cut>`, age from the hold's start, and `question` on the entry. It is the same
kind of correction serve already makes when a terminal says `idle` and the screen shows a dialog
(`docs/design.md:449`); that paragraph's "`working` is never overridden" gains its one exception. One function gives
the effective status to `whereIs`, `Status()` and the rules that read `a.obs`. The terminal's own status keeps
deciding everything that sends keys (`internal/app/port/terminal.go:260`).

What follows with no further change:

| Consumer | Today's code | With a held question |
|---|---|---|
| Header, Waiting, attention, badge, tab title, Fleet chips | read `status` | "needs you 40s", counted |
| The control slot | `controlOf`: `blocked` → Answer panel | the form |
| Interrupt | offered while working or blocked | sends Esc: the call is rejected, the turn ends (probe `hookesc`) |
| The owner's toast | `blockedRule`, one per blocked spell, body the note (`internal/app/blocked.go:32-69`) | one toast per question, body its text |
| A prompt from the page or `obor prompt` | refused `blocked` (`internal/app/ownerprompt.go:71`) | refused. Right: a typed prompt is queued and rides in with the answer, and the model then answers only the prompt (probe `hooktype`) |
| A brief or wake serve types | waits while blocked (`internal/app/brief.go:170`) | waits, for the same reason |
| `obor status` | prints the status and note | `blocked question: …` in the terminal too |

What does change, all in serve:

1. **The lane worker's needs-you** takes its question from the screen's last lines (`internal/app/watchdog.go:346-369`).
   With a held question the screen shows a spinner: the text comes from the held question, and "where a person answers
   it" names obor web and the release command.
2. **The toast's body** ends with where to answer ("answer in obor web").
3. **The prompt's refusal text** says "typing would answer its dialog" (`internal/app/ownerprompt.go:183-187`); for a
   held question it names the form and the release.
4. **Keys to a held question** (`obor answer ob-lead 2`): a new refusal `held` (409) before any read, naming the form
   and the release. The page never sends it: a held question has no keys face.
5. **The row's `dialog`** for a held question offers no digits and no text, and the page draws no dialog mark on the
   screen and parses no choices from it (`question.via` is `hook`): the screen shows no dialog.

One limit: herdr's own badge on the pane keeps reading `working`. Obor's toast, status and page say `blocked`.

### 1.3 The terminal user's ways in

While the hook waits, no key in the terminal reaches the question (probe: Esc rejects it, typed text is queued).

| Way | Status |
|---|---|
| The spinner names the place: `statusMessage` on the hook, such as "Question open in obor web · esc declines it" | new; in Claude's docs, one live look needed |
| The page's **Answer in terminal** (N14) | designed |
| `obor answer <agent> --terminal`, its CLI twin | new; the API's rule is a twin for every write (`docs/design.md:430-431`) |
| The toast, at once | exists |
| Esc: declines, the turn ends, the owner types | exists |
| The bound: the dialog comes back by itself | designed |
| Web control off, serve down, an old session: never held, the dialog shows at once | from step 2 |

On the designer's open question 2: accept it, with the spinner line and the CLI twin added.

### 1.4 How long the hook waits

The owner decides. My recommendation is the designer's 15 minutes for trial 5, as one config number, with 0 meaning
"never hold". Two facts for the decision: a wait is invisible only to someone at the keyboard who ignores both the
toast and the spinner line; and the longest wait probed is 300 s under a `timeout` of 900. Task A runs the chosen
bound once live before it is trusted.

### 1.5 A second page, and how a question ended (N17)

Build N17; it is not optional here. Serve knows every end exactly, and the page needs it to tell "ended" from "serve
blinked":

- The entry carries `asked: {id, how, at}` for 30 s after a question ends. `how` is `web` (answered through serve),
  `terminal` (the hook's connection closed, or a shown dialog left the screen with no walk of serve's), `released`,
  `timeout`.
- **Page rule**: a question that leaves the row with `asked` naming it closes the panel at once with that line. One
  that leaves with no word is kept for 3 s (a serve restart, a torn poll), then closed as "Closed".
- A second page shows "Answered from another page" from `how: web` when it sent nothing itself. Its unsent choices
  are dropped.

### 1.6 Serve restart, and PostToolUse

**Restart.** Obor-kit's serve restarts itself after merges. Step 7 covers it: the hook dials again, the new serve
holds the question from the request, and the page keeps the form by its id for the gap (1.5). While serve is down the
stream marks the status stale and a Submit gets `serve_down`, as a prompt does. Two checks for the task: a pending
self-restart must not count the held connection among what it waits for (`restartHolds`, `internal/app/follow.go:142`),
and `asked` is lost at a restart (memory), which the 3 s rule absorbs.

**PostToolUse: do not add it.** On the hook path it tells serve nothing new: answered, released, timed out and cut
are each an event on the connection. It would add one fact, "answered or dismissed" after a hand-over, where the
design already says "Closed in the terminal". Its cost is a third hook on every question, one more serve call, and a
probe still open (the docs do not say it fires for `AskUserQuestion`). Whether Claude accepts the answer the hook
prints is a release-time fact; the live conformance row checks it.

## 2. OpenCode: the keys path (decided 12-07 as advised)

| | Plugin answers (replaced `execute`) | Keys path (today's post, serve's walk) |
|---|---|---|
| The answer | works (probe P6) | works on herdr, hc and Rex (P6 of the walk's probes, 9 of 9) |
| Hand back to the terminal | **impossible**: the TUI draws no form, the pane stays blocked, keys and Esc do nothing (P7) | the form is on the terminal all along |
| Serve down or restarting, web control off, the bound reached | the plugin must fail the call or answer for the owner | the terminal answers |
| Esc in the TUI while it waits | not probed | dismisses the form |
| New code | the transform, a hold in the plugin, a per-start switch, an error path | none: agy needs the keys path anyway |

**Recommendation: OpenCode stays on the keys path in this wave.** Every failure of the plugin path ends in a question
nobody at the terminal can answer, or in a failed tool call; Claude's hook falls back to the dialog in each of those
cases. The design allows it: "the face rules are per path, not per kind". The plugin keeps posting the question
(`opencode/obor.js:877-883`) and takes no part in the answer.

It rests on the trial default "Claude and OpenCode answer through their hook/plugin where the probe shows it works":
the probe shows the answer works and the way back does not. What would change this advice: a probe that finds the
plugin can reach its server's `POST /api/session/:id/form/:formID/reply`. The TUI's form would then stay and the web
would answer it with no keys, better than both columns. One BACKLOG line.

## 3. agy, Codex and permission dialogs: the keys face (stands, with R4; now Claude and OpenCode too)

### 3.1 The row says what the dialog takes now

The trial-4 defects on this face came from the page deciding keys per kind from a parse it redid each frame. The
design moves the read to serve (N15) and the keys to serve (N16). Two refinements:

- **`dialog.read` carries `actions`**, the set this read takes: `choose`, `text`, `back`, `next`, `submit`. One pure
  function in `internal/agents` decides it from the kind's facts and the read. The page draws exactly those and never
  reasons about a kind.
- **"Chat about this" is a key, not an action.** It is a numbered row: `exits: [{digit, label}]`, pressed as that
  digit from More keys.

When each action is offered:

| Action | Offered when | Serve sends |
|---|---|---|
| `choose` (a digit) | a numbered option row | the digit; on a kind whose free row takes typed text (Claude), with the cursor on that row, Up first. This is the `freerow` test.fail: a digit there is text (probe `digitone`) |
| `text` | the read shows a free row, and the text can be typed (not a lane worker; not Claude's multi-select on hc) | today's `ownKey` (`internal/agents/questionkeys.go:192`): the row's digit where it opens a box, the text, Enter where it is due |
| `next`, `back` | not at the ends, and no own text typed in the terminal's row (the arrows would edit it) | on a multi-select the kind's way out (`MultiLeave`); else the kind's step key |
| `submit` | the read shows the last question or the last step | leave the step forward, then Enter at the review step where the kind has one. If another question shows instead, stop: `partial`, "Question 2 is still open" |

`submit` is deliberately narrow: it never walks past a question it cannot see answered. On agy it is offered only on a
last multi-select (Enter is "Submit All"); on a single choice the digit answers and ends the dialog, and Enter would
pick whatever is highlighted.

### 3.2 One engine

`walk.run` (`internal/app/answerquestion.go:206-270`) already reads, sends one action behind a check on the send's own
read, waits until the screen shows it took, and never sends an action twice on one read. Give it a goal: the form's
answers (`NextKey`), or one of the actions above. Replies stay `done`, `partial` with its sentence, and the refusals.
A plain key press (More keys) during a walk is refused `busy`; today only a second walk is.

The reader grows a little (`ScreenQuestion`, `internal/agents/question.go:21`): the steps' labels with their answered
mark where the frame draws one (Claude's tab row), and each choice's screen row, so the page reads the highlight
(OpenCode marks it by colour alone). Words come from the held question while serve has it, else from the first read
of the step; descriptions only from the held question.

Not probed, and each decides a row of the table. Task C starts with them: Left as "back" on each kind (Claude's is
from its bundle, agy's from its hint, OpenCode's from its source); Right against Tab as "next" on Claude's and
OpenCode's option rows with ticks; `submit` from a last single choice on Claude and OpenCode; Up off Claude's free row.
An action is offered only for a kind whose live row passed.

### 3.3 The keys-path form (superseded 12-07: R3)

As designed, with the row's gate replaced: the row carries the question **while the screen shows any of its
questions**, with `start` (today's `QuestionAgrees`, `internal/agents/question.go:82`, as a flag instead of a
condition of presence, `internal/web/rows.go:242-258`). That alone fixes the `partial` and `mismatch` test.fail cases:
the row no longer drops the question the moment the walk moves the dialog. After a hand-over or the bound, Claude's
record stays as a keys-path record with `form: false`: the keys face gets its words, and no form comes back.

### 3.4 Permission dialogs and Codex

No Go reader for these. The page's parse (`web/src/lib/dialog.ts`) stays their reader, made still by the height rule:
the panel's state is keyed by the dialog (the question's id, else the blocked spell's `since`), choices are keyed by
digit and take their words once, a frame that loses the dialog is ignored for 2 s. They get choices, the free-text
field where today's facts allow a text, and More keys; no step strip and no action bar.

This is the one cut against "full functionality": a several-question Codex dialog is walked with digits and the
arrows under More keys. Codex asks only in Plan mode, obor's Codex agents do not run it, and no Codex walk was probed
live. A Codex reader is a task of its own after a Plan-mode probe (BACKLOG).

## 4. What is deleted, in the same wave (superseded 12-07: R5)

| Goes | Where | Replaced by |
|---|---|---|
| The row's agree gate (a question only while its first question is untouched) | `internal/web/rows.go:242-258`, `docs/design.md:439,464` | held: always; shown: any of its questions, with `start` |
| The hook record's clearing by pane sightings and turns, for held questions | `internal/app/question.go:15-19,52-76` | the connection's life (the sweep stays for shown records) |
| Claude's post-only hook (5 s) | `hooks/hooks.json`, `cmd/obor/main.go:363-375` | the hold |
| Claude's form answered by the walk | Claude's rows of the walk's rig tests; `QST-claude-rule`, `-ruletext`, `-ruledigit` (`tests/conformance/live_question.go:438-463`) | hook rows; action rows per kind |
| A text typed with no key before it, for kinds with a reader | `internal/app/answer.go:87-93` (stays for Codex) | the `text` action |
| The page: the free row as a button that opens a box and its digit key; choices re-read each frame; "Chat about this" as a choice; `mismatch` and `partial` states on the hook path | `web/src/lib/console.ts:34-40`, `web/src/ui/AnswerPanel.svelte`, `web/src/lib/question.ts` | the field, serve's read, More keys |
| The three `test.fail` marks | `web/e2e/keys.spec.ts`, `web/e2e/partial.spec.ts` | passing tests (section 5) |

Stated plainly: **Claude's key facts and reader are not deleted.** After a hand-over or the bound, Claude's dialog is
on the keys face, and its actions read the same facts (`MultiLeave`, `LastStep`, the bare text). What Claude loses is
the form answered by keys. Each task deletes the tests of what it replaces (`AGENTS.md:87-88`). No writer of a file
goes, so the nightly sweep's list is unchanged.

## 5. Browser tests each task adds (superseded 12-07: R6)

The backend (`internal/web/e2e_test.go`) needs four things first, in task D: the question's `via`, `until`, `start`
and `form` and the entry's `asked` per step; the new writes recorded (`release`, `action`); a scenario's kind (today
`claude` is fixed, `e2e_test.go:196`); and the hook captures as frames (`claude-hookwait-wait-*`,
`claude-hookgiveup-*`, `agy-multi-*`, `agy-writein-*`, `opencode-keys-*`).

**Task D (the form on the hook path)**

| Scenario | Asserts |
|---|---|
| held | status blocked over a spinner frame: the form with its "until" line, no keys face, no dialog mark; Submit is one write `{question, answers}`; the Answered card lists the answers; then the prompt box with the draft typed before the question |
| own answer | typing selects the row; Enter in the field sends nothing |
| release | Answer in terminal (one click on desktop, two taps on a phone) is one write `{question, release}`; the dialog frame; the keys face with no Form button |
| bound | the script steps to the dialog with `asked.how: timeout`: the keys face with "The form waited until …" |
| declined | steps to idle with `how: terminal`: "Closed in the terminal", the draft back |
| second page | two tabs; one submits; the other says "Answered from another page"; its own Submit gets `gone` and the same line |
| blink | the question leaves for one step with no `asked` and returns with its id: the form never leaves the page, its choices kept |
| still | the form's boxes are equal across spinner repaints and no layout shift is recorded (the harness of `keys.spec.ts`), desktop and phone |

**Task E (the keys face, and the keys-path form)**

| Scenario | Asserts |
|---|---|
| several questions | a released Claude dialog: the step strip; Next and Back are action writes, disabled at the ends; Submit answers is `{action: submit}`; the line after it |
| free row | a tap focuses the field and sends nothing; Send is `{action: text}`; no write carries the free row's digit |
| freerow (today's test.fail) | a choice tapped with the highlight on the free row ends at "→ Green", never "4. 2" |
| jumps (today's three, kept) | plus a frame with no dialog for under 2 s, and a tick that toggles: boxes equal, no shift |
| More keys | closed by default; "Chat about this" only there; a dialog with nothing read opens the keypad |
| permission, Codex | choices as buttons, a digit is one write, no action bar |
| agy form | at its start: Submit, `done`, Answered |
| put aside | the dialog past its start: the keys face with Form held and its line; back at the start the form returns with its choices, unless the owner chose Keys |
| partial, mismatch (today's test.fail) | on agy's frames: the keys face with the reason and serve's sentence |
| gone, busy | as today |
| OpenCode form | one pass |

Tasks A, B and C are Go: their flows are rig tests, their rules are tables over the captures, and each ends with live
conformance rows (section 6).

## 6. Tasks, order, and what the result rests on (superseded 12-07: R7)

The contract, so D and E can start:

```
AgentRow (the stream's status row)
  status "blocked", note "question: …"     also while serve holds a question
  question { id, via: "hook" | "keys", until, start, form,
             questions: [{ header, question, options: [{ label, description }], multi, own }] }
  asked    { id, how: "web" | "terminal" | "released" | "timeout", at }      for 30 s after a question ends
  dialog   { type, digits, text, free, typed,
             read: { steps: [{ label, answered }], step, choices: [{ digit, label, ticked, free, row }],
                     actions: [...], exits: [{ digit, label }] } }           read: only where the kind has a reader

POST /api/v1/agent/answer   { project, agent, call_id } and one of
  { question, answers: [{ options, text }] }     hook: done, gone.  keys: done, partial, mismatch, gone, busy
  { question, release: true }                    done, gone         twin: obor answer <agent> --terminal
  { action: "choose", digit } | { action: "text", text } | { action: "back" | "next" | "submit" }
                                                 done, partial, gone, busy, no_text, mismatch
  { keys }                                       as today; refused held (a hook holds it) or busy (a walk runs)
```

| Task | What | Main files | After |
|---|---|---|---|
| **A** | The hook holds and answers: the protocol of 1.1, the record, the hook's answer JSON, the answer and release on the hook path, `obor answer --terminal`, the bound's config number, `statusMessage`. Step 0, live: the chosen bound waited once; a multi-select with an own text through the hook; the spinner line seen. | `hooks/hooks.json`, `cmd/obor/main.go`, `internal/guard/question.go`, `internal/app/wire/{question,request,client}.go`, `internal/app/{question,socket,answer,answerquestion}.go`, `internal/config` | first |
| **B** | What the status shows: the effective status and its readers, the needs-you and toast texts, the `held` refusal, `asked`, the row and the list rows. | `internal/app/{status,panes,blocked,watchdog,brief,ownerprompt,stopwake,needs}.go`, `internal/app/wire/status.go`, `internal/web/{rows,session,feed,control}.go` | A |
| **C** | The keys path: the reader's steps and rows, `start` in place of the gate, shown records (a released one with no form), the actions' rule, the walk with a goal, `busy` for keys. Step 0, live: the probes of 3.2. | `internal/agents/{question,questionkeys}.go` and a new actions file, `kinds/{claude,opencode,agy}/kind/{question,kind}.go`, `internal/agents/plugin/calls.go`, `internal/app/{answer,answerquestion}.go`, `internal/web/rows.go`, `internal/testkit/term.go` | A (B and C touch `rows.go` in different functions) |
| **D** | The page's form on the hook path, the e2e backend's growth, section 5's first table. | `web/src/ui/{QuestionForm,ControlSlot,ScreenView}.svelte`, `web/src/lib/question.ts`, `web/src/client/{types,session}.ts`, `internal/web/e2e_test.go`, `web/e2e/` | starts at once; merges after B |
| **E** | The page's keys face and the keys-path form, section 5's second table. | `web/src/ui/AnswerPanel.svelte`, `web/src/lib/{dialog,console,question}.ts`, `web/e2e/` | C and D |

Go tests per task, beside the rules' tables. A, in the rig: hold, answer with and without `taken`, release, bound, a
closed connection, a restart with the same id, a second question, an old hook (`SHOWN`), a repeated call id, no text
in the fact. B: each row of 1.2's table, one toast per question, `asked` for each end. C: each capture names the
action's next key; the walk per goal; `busy`. Live rows before `task_done`: A `make conformance TIER=live TURN=1
KIND=claude` plus the question rows turned to obor's own hook (answered, released, bound, Esc); C the action rows for
claude, opencode and agy on herdr, hc and Rex.

**What the result rests on** (for the owner to confirm or drop at trial 5):

| # | Default | Kind |
|---|---|---|
| 1 | The hook waits 15 minutes | open: owner decides |
| 2 | While it waits the terminal's ways in are the spinner line, Esc, the release (page or CLI) and the bound | designer's open question 2, extended here |
| 3 | "Chat about this" only under More keys | designer's open question 3 |
| 4 | A tap only selects; Submit always; Submit waits for every question | trial default 12-06 |
| 5 | Claude answers through its hook; **OpenCode on the keys path** | trial default 12-06, narrowed by this advice |
| 6 | A held question reads `blocked` in serve's status and counts in Needs you | new; fits owner 12-06 "only what blocks on the owner" |
| 7 | A lane worker's form has no own-answer row, also on the hook path where nothing is typed | owner rule (keys only), applied unchanged: keep or lift? |
| 8 | The page answers a blocked integrator, a held question included | lead 12-06, reversible |
| 9 | No form after a hand-over; no PostToolUse; Codex without an action bar | new, this advice |
| 10 | The question hook may wait for a person (the "hooks are fast" rule's exception) | new; `AGENTS.md` is the lead's |

## Concerns (2026-12-06; see R8)

- **The fragile part moved; it did not go.** The hook path removes per-TUI knowledge from Claude's main road. The
  keys face's actions keep it for three kinds, now in one place (serve) with live rows as the alarm. If the wave must
  shrink, E's action bar for OpenCode and agy is the piece to cut, never A or B.
- **A question can be invisible in the terminal for the whole bound.** The spinner line, the toast and the CLI twin
  are the answers. If trial 5 still confuses, shorten the bound before adding a second rule ("only while a page is
  open").
- **Wave size**: five tasks, two with live probes at step 0, across Go and the page. A and B alone make Claude's road
  whole; I would trial after B and D if C slips, with the keys face as it is today for one more trial.
- **Texts to change that are the lead's**: `docs/design.md` (the agent-session API's row and answer verb, "Hooks"),
  `AGENTS.md`'s hook line, `docs/ui/agent-control.md` where this advice differs (N12's status, N16's actions, N17
  required, OpenCode's row of the path table).

## Revision 2026-12-07 b: the owner-trial-5 additions

Asked by the lead: check `docs/ui/agent-control.md` at 036743dd before tasks (the keys face's Enter, the own answer,
the Submit check, the panel's end, needs-you agents in the sidebar, N16's additions, N18, open questions 2-4). This
section adds to R4, R6 and R7 and supersedes nothing. Read: the design's diff, `internal/agents/{questionactions,
questionkeys,question}.go`, `internal/app/{answerquestion,question}.go`, `internal/web/{rows,web}.go`,
`web/src/ui/{AnswerPanel,ControlSlot}.svelte`, `web/src/lib/{question,dialog,fleet}.ts`, `web/src/App.svelte`,
`tests/conformance/live_question.go`. Not done: no probe (read-only role), and the stale panel was not reproduced.

### Verdict

1. **The additions fit the one engine**, with no second road. Six rules need a change before tasks (H1-H6): each
   leaves the owner with no working key, sends a dialog with a question skipped, or replaces an answer.
2. **The stale "2 of 5" is not explained by the cause the design names** (H10). Its task starts by reproducing it.
3. **Most of the new per-kind walks reduce to one cursor rule and one "this action closes the dialog" rule**
   (S1, S2). With the cuts below, open question 2 shrinks to three Claude rows.
4. **Five tasks**: two in Go, in order; three on the page, in parallel from the contract.

### (a) Holes

| # | What goes wrong | Where | Change |
|---|---|---|---|
| H1 | **Stuck.** Claude with the cursor on a free row that holds text: `choose`, `back` and a single choice's `next` are refused, and `text` is not offered either (it takes only an empty row). The design's fallback "Send stays live" is itself a walk nobody probed | `questionactions.go:160-166,179,209`, `questionkeys.go:216-229` | S1, and probe row 3. The spec says More keys stays live on every dialog serve reads: it is the floor in every state |
| H2 | **Stuck on the main road.** After an own answer sent from the page, Back to that multi-select finds text in the row: `choose` and `back` are refused though the cursor is on an option row. The hazard is the cursor's row, not the row's text | `questionactions.go:160` (`typedRow`) | S1 |
| H3 | **A skipped question is still sent.** agy has no last step: a digit or an own answer on its last single choice closes the dialog. The Submit check covers `submit` only, so Next on question 1, then a choice on the last one, repeats trial 5's defect 3 | design "Submit with a question unanswered"; `questionactions.go:183-197` | S2: the check sits on every action that closes the dialog |
| H4 | **Submit refuses the question the owner is on.** The check reads the tab marks, and the mark of a multi-select the owner just ticked may still read `☐` until it is left (not known) | N16's addition | The step the read shows is judged by its own rows (a tick, an own text); only the other steps by their marks or serve's record |
| H5 | **The last step's digit passes the check.** The key table gives 1-9 on the last step "the exit or confirm row's digit": `1` on Claude's Review is Submit answers, raw. Today the page presses nothing there | design's key table; `AnswerPanel.svelte:263-270`, `questionactions.go:108-111` | On the last step digits press nothing; confirm is `submit`, exits stay under More keys |
| H6 | **Enter replaces an answer.** "Enter moves on everywhere", but on a single choice the owner went Back to, Enter picks the highlighted row, which need not be the answer given | design's key table, open question 3 | On a step that reads `answered: true`, Enter is `next`; a tap or digit changes the answer. Elsewhere Enter keeps the terminal's meaning |
| H7 | **Enter picks a row the owner already left.** The highlight is the page's read, kept across frames; Enter straight after ↓ sends the old row's digit | `dialog.ts:249` (`marksOf`) | Enter and Space send nothing until the first screen event after an ↑ ↓ press from this page (the press line's rule). They act only when the highlighted row is one of the step's choices |
| H8 | **A wrong "no answer" has no way out.** On OpenCode and agy nothing on screen marks a question answered, so a `false` from serve's record can be stale (answered later in the terminal) and Submit is refused each time | N16's addition | S3. The reason line names the floor: "… or press Enter under More keys to send it as it is" |
| H9 | **agy's "Send and submit" before the last question has a condition serve cannot evaluate** ("every other question has an answer": agy draws no marks), and "a question serve cannot tell does not block" then lets it send the dialog from question 1 | design's agy row of "An own answer, then on" | S4 |
| H10 | **The stale panel's named cause is not in the code.** `keptFor` gives `Infinity` only for a form's send, and the face is then the form. A question that left the row stays 3 s, a dropped read 2 s. A keys face that stays means the row stayed `blocked` with a `dialog.read`, or the page held a frozen row (the slot gets `stale` and the panel does not read it) | `ControlSlot.svelte:183,236-237`, `question.ts:282-286`, `AnswerPanel.svelte:134-147` | Task C's step 0: reproduce it and record which of the three it was. If the row stayed `blocked`, the fix is serve's and the page rule changes nothing |
| H11 | **"Goes at once when the row leaves `blocked`" tears the panel down mid-dialog on agy.** herdr reads agy's open dialog as `working` for a moment; the reason line, More keys and the height go with the panel. It also contradicts R2's 3 s and R6's "blink" | `answerquestion.go:466-467,497-499` | At once only on a word: `asked` for this question, a `done` reply to a closing action from this page, or status idle or stopped. `working` with no word keeps today's bounded hold |
| H12 | **Every chip ahead is amber on a fresh Claude dialog**: all its tabs read `☐` at the start | design's step strip | "–" only on steps before the one shown, and on the steps a refusal named |
| H13 | **The sidebar reverses an owner decision that has no new line**, and N18's `permission` and `trust` "from the kind's dialog read" would add a screen read per blocked agent to every projects read | `docs/decisions.md:46-48`; `web.go:370-387` | A 12-07 decisions line before the task. `at` comes from what the status already holds: a proven held question, else the note's type (`agents.DialogOf`), else `dialog` |

### (b) What to cut or simplify

- **S1. One cursor rule in place of the "lift the cursor" walks.** On a kind whose free row takes typed text, a key
  that would be typed there (a digit, ←, →) goes after Up while the cursor is on the free row: `digitKey`'s rule
  (`questionkeys.go:161-166`, live `QST-claude-upfree`), extended to `back` and a single choice's `next`. `typedRow`
  goes; an action is refused only where the cursor's row is not read. Claude's multi-select `next` needs nothing new
  (Down from the free row reaches `Submit`). `text` into a row that holds text types after it: the walk carries the
  row's text at its start, so the rule stays pure and the check names the same key again.
- **S2. One predicate, `ActionCloses`** (pure, `internal/agents`): this action on this read ends the dialog. Three
  readers: the unanswered check (H3), the read's new `closing` list (Send reads "Send and submit" when it holds
  `text`), and Enter on a last multi-select. The page still decides nothing per kind.
- **S3. The answered state without a second lifetime.** Claude: the tab marks alone, no record; that covers the
  trial's report if it was Claude's (5 steps for 4 questions: a kind with a last step). OpenCode and agy: a record
  on the held question (`heldQuestion`, so the same proof gate and the same end, memory only): per question `true`
  when serve's `choose` or `text` ended there, `false` when serve's `next`, `back` or `go` left it with no tick, no
  own text and no `true`. A walk's first read that shows another step than serve's last walk ended on clears it (the
  terminal moved the dialog). No held question: marks or absent.
- **S4. agy's own answer on a multi-select before the last question stays as today** (not offered,
  `questionactions.go:168-169`), with the field's line. This is the one cut that defers designed behaviour; Next,
  Back, the ticks and the terminal remain. It removes a probe and H9.
- **S5. No Esc walk for an open box** (OpenCode, agy). Send stays live into the open box; Next and Back are not
  offered, with the reason line "Its answer box is open in the terminal: Send, or close it there." Esc is the one key
  that can end a whole dialog, and it stays the owner's press under More keys.
- **S6. No "Tab if the step did not move"** on OpenCode: the act row's sequence already expects the own answer to
  move on (`live_question.go:660-664`). A walk that does not move ends `partial` with its sentence, and Next is live.
- **S7. `unanswered` carries the code only.** The page words the line and the Go to target from `read.steps` (the
  first `answered: false`), the chips' own source, so line and chips cannot disagree. No `{step, label}`.
- **S8. The panel is keyed by its dialog** (`{#key}` in the slot: the question's id, else the dialog's type and the
  blocked spell's `since`), so every per-dialog state ends with the component. Today only the height and More keys
  reset, and only on a question id (`AnswerPanel.svelte:173-180`).
- **`go` stays**: one goal (back or forward until the step shows), listed in `actions` when the kind has both keys.
  It is the first piece to cut if task B must shrink: Back and Next reach the step.

### (c) Tasks, by files

```
dialog.read   steps[].answered: true | false | absent     actions: + "go"     closing: [actions that end the dialog now]
POST answer   { action: "go", step }        done, partial, gone, busy, mismatch
              a closing action              refused unanswered (nothing sent) while a step reads answered: false
waiting[]     at: "question" | "permission" | "trust" | "dialog"
```

| Task | What | Files | After |
|---|---|---|---|
| **A** | The rule, pure. Step 0, live: the probe rows below. Then `text` ending at the next step, S1, `go`'s key, `ActionCloses`, the read's `answered`, `closing` and `go` | `internal/agents/{questionactions,questionkeys}.go` and their tests, `tests/conformance/live_question.go`, the captures | first |
| **B** | The engine and the verb: the `go` goal, the unanswered check before the first key, S3's record, the wire's action and code, the CLI twin, the row's read | `internal/app/{answerquestion,question,answer}.go`, `internal/app/wire`, `cmd/obor`, `internal/web/rows.go`, `internal/testkit/term.go` | A |
| **C** | When the dialog ends: step 0 reproduces H10; then H11's rule and S8 | `web/src/ui/ControlSlot.svelte`, `web/src/lib/question.ts`, one spec in `web/e2e/` | first |
| **D** | The keys face: the key table (H5-H7), the chips (H12), the unanswered line with Go to, "Send and submit", the row-holds-text and open-box lines | `web/src/ui/AnswerPanel.svelte`, `web/src/lib/{dialog,console}.ts`, `web/src/client/{types,api}.ts`, `internal/web/e2e_test.go`, `web/e2e/keys.spec.ts` | starts at once from the contract; merges after B |
| **E** | The sidebar with N18 | `internal/web/web.go`, `web/src/lib/fleet.ts` and its test, `web/src/App.svelte`, `web/src/client/types.ts` (`Waiting.at`) | first |

A, C and E run in parallel, D beside them; B waits for A. Shared files: `types.ts` (D and E, different interfaces);
C owns the slot and D the panel, and D owns `internal/web/e2e_test.go` (C's scenarios use the steps it has). Tests:
A, rows in the `ActionKey`, `ActionEnd` and `QuestionRead` tables; B, one rig row per new reply and the record's
rows; C, a row going idle mid-dialog drops the panel and a `working` blink keeps it; D, one e2e row per cell of the
key table that changed; E, `fleet.ts` by table. Live before `task_done`: A its step 0; B the act rows for claude,
opencode and agy with an own answer on the multi-select, a `go` and one `unanswered` refusal.

**Open question 2, placed: step 0 of task A**, three Claude rows, since the same worker turns each result into a rule
row and an action is offered only where its row passed:

1. Single choice, text typed in the terminal's row: Up, then →. The step moves, the text stays, the tab reads `☐`.
2. Multi-select, the cursor on the text row: Up, then ←.
3. A text sent into a row that holds text: a single choice (answers with both), a multi-select (then Down, Enter).

Two looks ride along and gate nothing: the tab's mark on a ticked multi-select before it is left (H4), and the
cursor's row on return to an answered single choice (H6). If S4-S6 are not taken, the Esc rows (they must assert the
dialog is still up, not only the text), agy's mid-dialog own answer and OpenCode's Tab come back, and the probes are
a task of their own before A.

**Open question 3**: keep the terminal's meaning on a single choice with no answer; `next` on an answered one (H6).
**Open question 4**: listed, as recommended: the same read and one flag in the helper; it needs H13's decisions line.

### Concern

Each owner trial adds states times three kinds times a live probe to the keys face. S1 and S2 hold that to one fact
per kind (where the cursor is, what closes the dialog); a new walk that needs its own probe per state is the signal
to say "finish this one in the terminal" in the reason line instead.

## Revision 2026-12-07 c: the form goes, the keys face is the one way

Asked by the lead after the owner's decision (`docs/decisions.md` 12-07, top): one way to answer on the web, for every
kind and dialog. **This section supersedes R3 (the row's screen check aside), R6's task 4 table, task 4 of R7 and
rows 3-5 of R7's defaults table** (a tap only selects, the form set aside, the form held for good), and "no form again
after `partial`" of row 8. R4, R5 and revision b stand. Read at HEAD 00f956e9:
`internal/agents/{question,questionkeys,questionactions}.go`, `internal/app/{answer,answerquestion,question}.go`,
`internal/app/wire/{request,question}.go`, `internal/web/{rows,control,e2e_test}.go`,
`web/src/ui/{AnswerPanel,ControlSlot,QuestionForm}.svelte`,
`web/src/lib/{question,dialog,writes}.ts`, `web/e2e/*`, `tests/conformance/live_question.go`, the design's change list
(`docs/ui/agent-control.md:840-855`). Not done: nothing was run (read-only role).

### Verdict

1. **The deletion is clean**: the form is a second goal on the one engine and a second face on the one panel.
   Roughly 400 lines of Go and 550 of the page go, with about 1,500 lines of their tests. No rule of the keys face
   changes.
2. **One thing the form gave is worth keeping**: the question's own text on the panel (K1). The rest is cut, each by
   the owner's words or because the form did not have it either.
3. **Coverage must move before it is deleted** (K6): six browser cases, nine rig rows and two live facts are the
   panel's or the engine's but are tested only through the form today.
4. **Four tasks.** Two on the page start now; two in Go follow T-1944, in order.

### (a) What goes, and what replaces it

| Goes | Where | Replaced by |
|---|---|---|
| The form component | `web/src/ui/QuestionForm.svelte` and its test | nothing |
| The face switch, the Form button, the form's props and reason lines | `AnswerPanel.svelte:102-106,124-129,138-139,188,288,332-336,340-342` | the keys face is the whole panel; the reason line is an action's refusal or an open box |
| The form's state per question id, its send and reply, the Answered card's dwell | `ControlSlot.svelte:1-8,174,181-193,209,212-232,240-242,291-298` | none. One flag stays, on the panel's `life`: a key went from this page (`leftLine` reads it for "Answered from another page") |
| The form's rules: choices, `bodyOf`, `answeredRows`, `Form`, `faceOf`, `formOffered`, `formLive`, `afterReply`, `reasonOf`, the four sentences, `ANSWERED_MS`, `answeredLine`, `refusedLine` | `web/src/lib/question.ts:89-271,275,428-430,454-457` | none. `keptFor` is `word ? 0 : KEPT_MS`; `LifeRead` loses `form` and `sending` |
| The request from the page | `web/src/client/api.ts:211-214`, `writes.ts:25,349-359,376-379,464` | none. A saved send that carries `question` is dropped at restore |
| `start` and `own` on the row | `web/src/client/types.ts:701-719`, `internal/web/rows.go:308,323,328` | none: `dialog.read.actions` holds `text` |
| The record's `multi` over the read's | `web/src/lib/dialog.ts:220` | `read.multi` (T-1943) |
| `{question, answers}` on the verb | `wire/request.go` (`AnswerReq.Question`, `.Answers`, the doc's second paragraph), `internal/web/control.go:92-93,164-165,209`, `internal/app/answer.go:59-61,74,94-95,141,166-167` | keys and actions only |
| The form's walk | `internal/app/answerquestion.go:40-163` (`answerQuestion`, `questionAnswers`), `:337-374` (`formGoal`) | `answerAction` |
| The form's replies and fact fields | `wire/question.go:127-135`, `event/data.go:62-63,72-76` | `ActionAnswered`, `ActionPartial`. Old log records still read: the fact is decoded leniently and only `Call` and `Reply` are folded |
| The form's key rule: `NextKey`, `singleKey`, `multiKey`, `ownKey`, `digitKey`, `KeyTook`, `QuestionWalkable`, `QuestionAnswer` | `internal/agents/questionkeys.go:29-34,95-229,231-245` | `ActionKey`, `liftKey`, `ActionTook` |
| The start rule | `internal/agents/question.go:123-147` (`QuestionAgrees`) | none |
| Go tests | `questionkeys_test.go` (`TestNextKey*`, `TestKeyTook`, `TestQuestionWalkable`), `question_test.go` (`TestQuestionAgrees`), `answerquestion_ext_test.go` (all 15) | K6 |
| Browser tests | `web/e2e/{form,question,partial}.spec.ts` (18 cases, every one a form case), the Keys click of `keys.spec.ts:22,110-111,144`, the `Start` flag and the `question` walk of `internal/web/e2e_test.go` | K6 |
| Live rows | `tests/conformance/live_question.go:477-…` (`ruleRow`, the nine `QST-*-rule*` rows, `ruleWalk`), and the captures no test reads after it | the nine action rows (`QST-*-act`, `-actgo`, `-uptext`, `-upback`, `-addtext`) |

Two lines of the design's change list do not match HEAD: there is **no CLI form** (`cmd/obor/answer.go` takes keys and
actions only), and `partial.spec.ts` and `question.spec.ts` hold no keys-face case to keep.

**What the keys face still needs from the record.** Through `dialog.read`, as today: each step's header as its label,
the options' labels, `answered` where the screen does not tell (serve's `AnswerRecord`), `multi` from the reader.
Through the row's `question`, which stays as `{id, questions: [{header, question, options: [{label, description}]}]}`:
the id (the panel's key, and the match for `asked`), the descriptions, and the question's text (K1). The row's rule
keeps its screen check (`QuestionShown`, the last step's rule) and loses `QuestionWalkable`.

**What becomes simpler**

- `start` is gone from the row, the walk's first read, the live rows and `docs/agents/kind-protocol.md:196`.
- The page keeps no state that outlives the panel: no held or set-aside form, no `fallen`, no face rule.
- The panel's life has two holds (a word: at once; none: `KEPT_MS`), no wait for a form's reply.
- The status line loses "Answered · hh:mm" and its refusal twin. "Submitted", "Closed in the terminal", "Answered from
  another page" and "Closed" stay.
- `mismatch` has one meaning (the read does not take this action now), `gone` one.
- `wire.OwnAnswer` loses `last`: both callers left pass `true` (`answerquestion.go:240`, `rows.go:276`), and its
  third clause is `ActionKey`'s already (`questionactions.go:261`).
- The `goal` interface has one implementation: fold `actionGoal` into the walk (`closed` and `at` are constants).
- The toast's and needs-you's words need no change: `heldText` and `FirstText` never named the form.

**What must stay**

- The one engine: `walk.run`, `took`, `blockedAgain`, the check at each key (`SameDecision` and the same key named
  again), its bounds, and `busy` for keys during a walk.
- The proof gate: `heldQuestion.proven`, `unprove`, `questionShownRule`, `checkQuestion`, `ReviewNames`,
  `showsQuestion`. The status entry and `answerAction` take the record only while proven (`answerquestion.go:191`).
- The record: the hook's post, `sweepQuestions`, `asked`, `AnswerRecord` with `keepRecord` after an action.
- The `unanswered` refusal and `ActionCloses` (T-1934, T-1944).
- In `questionkeys.go`: `KeyAction`, `QuestionShown`, `shownAs`, `readMoved`, `SameDecision`, `typedIs`, the
  `MultiLeave` and key constants. The file is not moved into `questionactions.go` while T-1944 is in it.

### (b) Risks: what the form gave

| # | The form gave | The keys face today | Keep or cut |
|---|---|---|---|
| K1 | Every question's text | The step's label is the header, the text only where there is none (`questionactions.go:104-107`), and the strip draws only for several steps (`AnswerPanel.svelte:355`). So the text is on the panel only for agy with several questions; else on the terminal frame alone | **Keep**: one line under the head, the shown step's `question` from the record, by the join the descriptions use (`dialog.ts:211-214`). Page only. Its height and wrap are the designer's |
| K2 | Nothing typed until Submit; a change of mind was free | Each tap is typed at once. Where the dialog has no last step (agy's last single choice, a lone single choice) the tap ends it | **Cut**: the owner's line supersedes "a tap only selects" |
| K3 | An own answer on agy's multi-select before the last question | Not offered | **Not a loss**: the form refused it too (`wire/question.go:166`, `questionkeys.go:186`). Revision b's S4 stands |
| K4 | One record of the whole answer: the Answered card, one `owner.answer` fact with every choice | One fact per action; the line says "Submitted" | **Cut**: the agent's own line in the terminal lists the answers |
| K5 | All questions on one page | One step at a time, the strip with the answered marks, Go to | **Cut** |
| K6 | Tests of the panel and the engine that run only through the form | See below | **Keep**: move, then delete |
| K7 | An answer that needed no highlight | Enter and Space need it; taps and digits do not (the "can't be seen" line) | **Cut** |

K6, what moves:

- **Browser**, onto the keys face: closed in the terminal (the panel goes at once, the line, the draft back);
  answered from another page; a blink (the question leaves for one poll and returns with its id); an action's
  `partial` with serve's why; an action refused `gone`; one refused `busy`.
- **Rig**, onto an action's walk where no action row has it: the pane briefly not blocked waits and a lasting one is
  `partial`; a closed dialog does not wait; a first action on a pane not blocked is `gone`; no progress is `partial`;
  a repeated call id sends nothing; an Enter-only terminal; `busy`; a text to a lane worker.
- **Live**: an own text whose first character is a digit (`QST-*-ruledigit`; the act rows type "Purple" and "Kiwi",
  `live_question.go:666,723`): one act row per kind types a digit-first text. agy's multi-select asked first, left by
  Right (`QST-agy-rulefirst`): the worker checks an act row covers it, else adds one.

Two smaller ones. An open page with the old bundle gets 400 for its Submit (`readBody` refuses unknown fields,
`internal/web/web.go:783-790`): nothing is sent, and a reload fixes it. `ActionKey`'s `choose` does not read the
kind's `Digits` fact, which only `QuestionWalkable` checked; all three kinds have it, so nothing changes now.

### (c) Tasks, by files

T-1944 holds `internal/agents/questionactions.go` and `internal/app/answerquestion.go`. Nothing below touches the
first. Only task 3 touches the second.

| Task | What | Files | When |
|---|---|---|---|
| **1** | K6's six browser cases on the keys face, on frames past the start, so they pass on today's page and after task 2 | `web/e2e/ends.spec.ts` (new), `internal/web/e2e_test.go` (new scenarios only) | now |
| **2** | The page: the form goes, K1's line, the `pressed` flag on the life | `web/src/ui/{QuestionForm,AnswerPanel,ControlSlot}.svelte` and tests, `web/src/lib/{question,dialog,writes}.ts` and tests, `web/src/client/{api,types}.ts`, `web/e2e/{form,question,partial}.spec.ts` (deleted), `web/e2e/{keys.spec,kit}.ts`, the build | now, beside 1 |
| **3** | Serve: the request and its walk go; the row loses `start` and `own`; `OwnAnswer` loses `last`; the goal folds; K6's rig rows move first | `internal/app/{answerquestion,answer,question}.go`, `internal/app/wire/{request,question}.go`, `internal/app/event/data.go`, `internal/web/{control,rows}.go`, `internal/web/e2e_test.go` (the `Start` flag, the `question` walk, the form's scenarios), their tests | after T-1944, 1 and 2 |
| **4** | The rule and the live rows: the form's key rule and `QuestionAgrees` go; `ruleRows` go; K6's two live facts on the act rows, run on herdr, hc and Rex | `internal/agents/{questionkeys,question}.go` and tests, `tests/conformance/live_question.go`, the captures | after 3 |

Why this order. Task 2 before 3 keeps staging answering at every merge: the page stops sending the request before
serve stops taking it, and the page ignores `start` and `own` whether the row has them or not. Task 4 after 3 because
the rule's callers (`formGoal`, `questionOf`, `AnswerReq`) go in 3, and `ruleWalk` compiles against the rule. Task 1
owns `e2e_test.go` until it merges; task 3 takes it then. If T-1944's "no Go to on the shown step" lands in
`AnswerPanel.svelte` (`:349-351`), task 2 starts from it.

Tests. Task 2: `question.test.ts` by table for the life's two holds and `leftLine`; the panel shows no Form button
and K1's line with and without a record; a restored send with `question` is dropped. Task 3: the moved rig rows; the
row with a record carries `question` with no `start`; the verb refuses a body with `question`. Task 4: the remaining
tables pass with the rule gone; the live rows before `task_done`.

Texts that are the lead's or the designer's: `docs/design.md:480` and the row's rule, `docs/ui/agent-control.md:745,
828, 927-928` (N13) and the two lines named above, N12's `multi, own` and its state file (the code keeps the record in
memory only, `internal/app/question.go:1-4`), `docs/module-map.md:169`, `docs/agents/kind-protocol.md:196`,
`docs/agents/worker.md:20`, `docs/research/question-hooks.md:331,432`, `BACKLOG.md:37-43,62`.

## Revision 2026-12-07 d: the Terminal is the view, the keys face docks to it

Asked by the lead after the owner's decision (`docs/decisions.md` 12-07, top). This section orders the work; it
replaces the T1 order of `docs/research/answer-deep-dive-verdict.md` (c) and keeps its tasks C-F by name ("verdict
C"). Read at HEAD a272dac4: `docs/ui/agent-control.md`, `internal/web/{term,fit,ws,session,rows,control}.go`,
`cmd/obor/web.go`, `internal/app/{answer,answerquestion}.go`, `web/src/pages/Agent.svelte`,
`web/src/ui/{TermView,ControlSlot,AnswerPanel,AgentHeader}.svelte`, `web/src/lib/{term,dialog,console,screen}.ts`,
`web/src/client/session.ts`, `web/e2e/*`, `web/vite.config.ts`. Not done: nothing was run; T-1958's diff,
ghostty-web's link hit test and the readers under 80 columns were not looked at.

### Verdict

1. **The design holds.** Fourteen holes need a change before tasks (D1-D14). Three change a rule of the design: Fit
   never follows the dock or the keyboard (D6), an action carries the step it was pressed on (D4), and OpenCode's
   colour-only highlight is cut (b).
2. **The deletion is large and clean**: about 1,400 lines of the page and 1,800 of its tests, and in Go the input-area
   rules (about 350 lines in five files), the stream's screen event and the styled read.
3. **Eleven tasks, in three steps: add, switch, delete.** The Screen tab stays the default and works until the one
   task that makes the Terminal the view; the stream's screen event is the last thing to go.

### (a) Holes

| # | What goes wrong | Where | Change |
|---|---|---|---|
| D1 | **Stuck: a refused terminal has no reason and no other input.** A browser gives the page no status or body for a refused WebSocket handshake, so web.control off, a pane not found and a dead network are one guessed line, retried for ever; on this view the slot is hidden, so there is no prompt box either. The design's bar promises the reason | `term.go:85-114`, `TermView.svelte:104-112`, `Agent.svelte:269`, design :163 | After the Origin check the server accepts, sends `{"type":"end","code","error"}` and closes. The page says the reason; `disabled` and `no_agent` wait for the row to change, the rest retry. Stopped and control-off come from the row, with no socket opened |
| D2 | **Stuck: Space and Enter wait for a read that never comes.** The press line and the ↑ ↓ wait end on "the first read of the row", but a status goes only when the row changed. An ↑ on the top row changes nothing. Today the forced screen event ends the wait | `session.go:403-408,415`, `AnswerPanel.svelte:179,215-246` | The poll after an answer sends the status even unchanged; the page counts status events. This merges before the screen event goes |
| D3 | **Stuck: a worker whose dialog reads `working`** (agy on herdr, `BACKLOG.md:78-79`) gets no dock, and N21 refuses its keys | design N21 | Accepted gap, said: "Not typed: ob-l-03 is not at a dialog as serve reads it: answer in its terminal." No new read |
| D4 | **Two inputs: a tap answers the wrong question.** The keys face is up to one poll (1 s) behind a key typed in the terminal. Type `1` there (the dialog moves on), tap a choice on the old step: `choose` carries no step, and serve walks it on the new one | `answer.go:135` (a step on `choose` is refused), `session.go:419-426` | `choose`, `text`, `next`, `back` and `submit` carry the step the panel showed; serve's first read on another step is `mismatch`, nothing sent. And `term.go` wakes the agent's streams (`answered.nudge`) on a dialog key typed alone (Enter, Esc, Tab, Space, a digit, an arrow), at most once per 250 ms |
| D5 | **Two inputs: N21's "typing refused while a walk runs" has nothing to read.** obor web types through the terminal's own control; the walk runs in serve, another process | `term.go:132-157`, `cmd/obor/web.go:186`, `answer.go:89-93` | The mark is obor web's own: `Server.control` holds (project, agent) from sending an action until its reply, and `term.go` refuses bytes while held. No wire change. A walk from `obor answer` or another obor web is not seen: its per-key check stops it `partial` (`answerquestion.go:277`), as for a key in the terminal app |
| D6 | **Fit: the pane's rows follow the dock and the keyboard.** Fit measures the box, and the box shrinks under the dock (55 %) and the keyboard. Each open, collapse and focus resizes the real pane: the dialog redraws in the terminal app too, during the proof read and the walk; and a short pane pushes the dialog's top off screen, where the full reader reads nothing (`BACKLOG.md:103-107`): the dock can blind itself | `term.ts:72-75`, `TermView.svelte:55-58,118-122`, design :152-156, :490-493, :841-843 | Fit holds the columns of the box's width and the rows of the view's height with no dock and no keyboard. Under them the box scrolls to the cursor's row (`keepCursor`). Only a rotation or a window resize refits. Wide, with Fit on, the rows under the 380 px column scroll sideways while the dialog is up. The "refit once after the dock settles" rule goes |
| D7 | **Fit: no reader is known to read at a phone's width** (about 44 columns), and the page joins descriptions by exact label (`dialog.ts:214`), so a label cut with `…` loses them | `questionkeys.go:124-135` (the walk's compare takes a cut), captures not checked | Step 0 of task 3: one live row per kind at 44 columns. The join moves into the read with `sameShown` (verdict C). A kind that reads nothing there gets the keypad (E6) |
| D8 | **Fit ends at every reconnect**, and a phone drops the socket at each lock | `TermView.svelte:104-108`, `term.go:122-123` | The page keeps the owner's choice and fits again after the reconnect's first paint, unless another view took the Fit or `obor fit off` released it (T-1958) |
| D9 | **Keyboard: a tap on the terminal hides the buttons.** A tap focuses it, the keyboard opens, the dock collapses | `TermView.svelte:178`, design :497-499 | On a touch screen, while the dock is open, a tap on the terminal does not focus it; the dock's bar has "Type" (focus, collapse). No dialog: a tap focuses as today |
| D10 | **Keyboard: the key bar takes the room.** 19 keys of 44 px wrap to three rows (about 146 px at 375 px); with the keyboard, the bar and the dock's bar, about 100 px of terminal is left on a 667 px phone | `term.ts:137-149`, `TermView.svelte:202-203` | One row that scrolls sideways. While the keyboard is open the digits and Space hide |
| D11 | **Keyboard: the free row's field is off screen.** The dock is capped at 55 % of a view the keyboard halved, and its fixed regions (146 px) leave the choices about one line | design :487-489 | While a field of the dock has focus on a touch screen, the dock shows its head, that field and Send only |
| D12 | **Lost stream: keys typed while not live vanish**, no line | `TermView.svelte:45-47` | The bar says "Not typed: reconnecting"; the key bar is disabled |
| D13 | **Lost stream: a dead socket reads "Live" and keeps its Fit.** The server answers pings and sends none, so a phone back from sleep types into nothing, and the pane stays narrow on the desktop until TCP gives up | `ws.go:166-180` | The server pings every 20 s and closes (releasing the Fit) on no pong in 10 s. The page connects again when it becomes visible after 5 s hidden |
| D14 | **Lost stream: every repaint clears the scrollback and the selection** (`reset`): a reconnect, a Fit, and on Rex every changed 250 ms read. And the scrollback holds only what streamed since the view opened. So "more" and "Copy screen" have no replacement on Rex, and none for what came before on any terminal | `term.ts:47`, `term.go:171`, `internal/rex/attach.go:14-35`, design :544-546 | ⋯ gets "Copy last 200 lines": the text read that exists (`/api/v1/agent/screen?lines=`, `api.ts:184`). The route stays, as text |

The dock lives on the status stream, not the WebSocket: it stays drawn and answers while the terminal says
"Reconnecting…". An answer typed in the web terminal ends as "Closed in the terminal" (`term.go` marks no send,
`question.go:221`): true as worded, no change.

### (b) What goes, and what the keys face reads instead

| Goes | Where | Replaced by |
|---|---|---|
| The Screen view and its tests | `web/src/ui/ScreenView.svelte` (315) and its test (941) | `TermView` |
| The page's drawing of a text frame | `web/src/lib/{sgr,reflow,screen}.ts` (923) and their tests (692); the `.term` scope and `--term-*` in `app.css:116-…` | ghostty; Fit |
| The page's screen parsing | `dialog.ts:15-157` (`dialogChoices`, `styleOf`, `oddStyle`, `rangeOf`, `styled`), `:229-244` (the `page` arm of `keysViewOf`), `:316-331` (`Marks`, `marksOf`); `screen.ts:49` (`markOf`); `console.ts:36-45` (`freeChoiceOf`, `answerBoxOf`'s second arm) | `row.dialog.read` (below) |
| The Screen's state on the page | `Agent.svelte:78-95,121-122,126,139-142,239`; the slot's and panel's `rows`, `screens`, `dialog`, `digits`, `text`, `free`, `typed` props (`ControlSlot.svelte:54-56,277-278`, `AnswerPanel.svelte:106-108,123-154`) | the read; a count of status events (D2) |
| The header's screen items | `AgentHeader.svelte:22,35,103-111,122` (the "Screen: …" line, Copy screen, Reflow, Show its input box) | "Copy last 200 lines" (D14) |
| The input-box and status-row hiding | `session.go:60-108` (`Chrome`, `chromeRule`, `chromeOf`), `internal/agents/chrome.go`, `kinds/{claude,codex,opencode,pi}/kind/chrome.go`, the plugin's `chrome` call (`internal/agents/plugin/calls.go:600`), `Caps.Chrome` | none: the TUI's input box is where the owner types |
| The text frames in the agent stream | `session.go:283-321,414-418` (the `screen` event, its force), `want=screen`; `session.ts:39-47,58-67,90,170`; `types.ts:790-806` | the WebSocket; the status sent again after an answer |
| The styled read | `port/terminal.go:33-64`, `herdr/socket.go:570`, `hc/client.go:370`, `rex/control.go:145`, `launch/screen.go:43`, `shellpane/styled.go`, `cmd/obor/web.go:157-161` | the text read (only with the cut below) |
| Link taps | `LinkSheet.svelte` stays only if ghostty-web has a link hit test (task 6 checks first); else it goes and links are text | |
| The samples | `web/src/lib/testdata/screens/` once `AnswerPanel.svelte.test.ts:26` and `ControlSlot.svelte.test.ts:69` stop reading it; `testdata/dialogs/` moves to Go as the numbered reader's samples | |
| Browser tests | `web/e2e/follow.spec.ts` (both cases); `keys.spec.ts:141,369` re-based on the read | the dock's cases (task 9) |
| Old row fields, last | `dialog.free`, `typed`, `digits`, `text`; `question`'s words; `question_shown` (`rows.go:240,295,312-316`) | the read |

**What the keys face reads: `row.dialog.read`, nothing else** (verdict C with N19):

```
dialog.read  + cursor: the highlighted row's digit (0: not told)
             + question, choices[].description, open, typed, review        (verdict C: the words and facts the page derives today)
             + for Codex, permission and trust dialogs: their numbered choices (digit, label, second), actions: []
status       sent again, unchanged, on the poll after an answer or a dialog key typed in the terminal
POST answer  choose | text | next | back | submit  + step        mismatch when serve's first read shows another step
```

- The numbered choices are `dialogChoices`' run rule ported once to `internal/agents` (kind-free: `N.` rows, a second
  line, a glyph mark), with `testdata/dialogs/` as its table. The page rule: a tap is `choose` when `actions` holds
  it, else the choice's digit as a key. No `served` flag.
- `cursor` comes from the readers' `Cursor` (`internal/agents/question.go:40`: Claude and agy have it) and the glyph
  for Codex.
- **Cut: OpenCode's highlight** (drawn in colour only, `question.go:22`). Reading it needs the styled read on every
  poll and `sgr.ts`'s parse again in Go. Without it the whole styled chain goes, and OpenCode's panel says "Press a
  choice's number: the highlight can't be seen" (the line hc has today). This takes Enter and Space on the page from
  OpenCode on herdr and Rex; Enter in the docked terminal picks the row. Lead's call, reversible. If kept: N11 stays
  and task 11 leaves the styled chain.

### (c) Tasks, by files

T-1958 holds `internal/web/fit.go`, a write route and `cmd/obor`; tasks 4 and 6 start when it merges.

| Task | What | Files | When |
|---|---|---|---|
| **1** | ghostty-web as one lazy chunk | `web/vite.config.ts` (`codeSplitting: false` today), `internal/web/dist_test.go`, the static route if it needs one | now |
| **2** | hc types a text without Enter, so a paste goes whole (today its characters go as keys and a paste is refused, `term.go:477-502`). Only if hc's `terminal.send` can; else the bar says why and this stays in BACKLOG | `internal/hc`, `internal/terminal` (`EnterOnly`), then `term.go`'s fallback | now, gates nothing |
| **3** | The read, added: step 0 (D7's live rows); verdict C's Go half; the numbered reader and `cursor`; the step on an action (D4); the status after an answer (D2). Every field is added, none removed | `internal/agents/{questionactions,question,dialog}.go` and the new reader, `internal/web/{rows,session}.go`, `internal/app/{answer,answerquestion}.go`, `internal/app/wire`, `cmd/obor/answer.go`, `web/src/client/types.ts` (new fields) | now |
| **4** | The socket: N21's role table (the class at the upgrade; a worker's `blocked` from a read at most 1 s old), D1, D3's line, D5, D4's nudge, D13's ping | `internal/web/{term,ws,control}.go`, `web.go` (the mark) | after T-1958; beside 3 |
| **5** | Browser tests on obor web's own row (verdict F), and a scripted `Server.Term` (the step's frame as a paint, typed bytes recorded) | `internal/web/e2e_test.go`, `web/e2e/{kit,setup}.ts`, the specs it breaks | after 3 |
| **6** | TermView: first the link hit test, live; the dock region; the status line in the bar; D1, D6, D8, D9, D10, D12, D13, D14's page halves; "↓ Live" | `web/src/ui/TermView.svelte`, `web/src/lib/term.ts` and tests | after T-1958; merges after 4 |
| **7** | The keys face on the read: verdict C's page half; the page's parse goes; the status count; the step on each action | `web/src/ui/AnswerPanel.svelte`, `web/src/lib/{dialog,console,question}.ts`, `ControlSlot.svelte` and `Agent.svelte` (the props only), `web/src/client/{session,api}.ts`, tests | after 3 |
| **8** | Panel lifetime (verdict E) | as the verdict lists | after 7; may wait |
| **9** | The console: Terminal the default and first tab, `…/screen` and `…/term` its route; the slot docked (beside from 1000 px, else under), collapse, D11; the header's menu; Chat's Answer opens it. e2e: the dock beside and under, collapse, a walk refusing typing, a key typed in the terminal moving the keys face, a stale tap refused | `web/src/pages/Agent.svelte`, `web/src/ui/{ControlSlot,AgentHeader,ChatView}.svelte`, `web/src/lib/route.ts`, `web/e2e/dock.spec.ts` (new) | after 6, 7 (and 8 if taken) |
| **10** | The page's deletion: (b)'s page rows; the stream asked for `status` (and `messages`) only | the files of (b), `web/src/client/{session,types}.ts`, `web/src/app.css`, `web/e2e/follow.spec.ts` | after 9 |
| **11** | Go's deletion: the screen event, the input-area rules and the plugin's `chrome` call, the styled chain (with the cut), the old row fields. Verdict D runs beside it (`kinds/*/kind/dialog.go`, other files) | (b)'s Go rows, `internal/web/e2e_test.go`, `docs/agents/kind-protocol.md`; the lead's: `docs/design.md` | after 10 |

Rex streamed (N20) is no task: rex 1.0.1 has no stream to read. When Rex ships one it is `internal/rex/attach.go`
alone, and D14's Rex half ends with it.

**Why this order.** 1-4 add and change nothing the page reads. After 7 the keys face under the Screen tab draws from
the read; the Screen itself still draws the stream's frames. Task 9 is the one merge the owner sees: the Screen leaves
the page, its files stay, unused. 10 stops the page asking for frames before 11 stops serve sending them. A page left
open on an old bundle reloads on the build header (`web.go:221`). Shared files: `Agent.svelte` and
`ControlSlot.svelte` (7, then 9, then 10); `e2e_test.go` (5, then 11); `term.go` (T-1958, then 4, then 2's last step).

**Tests.** 3: the numbered reader by table on `testdata/dialogs/`; `QuestionRead` rows for `cursor`; one rig row for
a step that differs; the stream sends an unchanged status after a nudge. 4: `strokes` by role (a text to a worker, a
key to the integrator, a key to a working worker), bytes refused while the mark is held, a refusal as an `end`
message. 6: `term.ts` by table (the Fit size with a dock and a keyboard, Fit after a reconnect, the key bar's row).
7: `keysViewOf` loses its `page` rows; a choice with `actions: []` is a key. 10 and 11 delete their tests with them.
Live before `task_done`: 3, the question rows per kind; 4, a lead typed to, a worker refused, on herdr and Rex.

**For the designer** (text against HEAD): :148 "hc gives text" (hc streams, `internal/hc/attach.go:68`; its gap is
task 2); :152-156 and :490-493 (D6); :163 (D1); :497-499 (D9); the key bar (D10); :544-546 (D14); N11 and N19's
OpenCode colour (the cut); N21 (D5: the mark is obor web's, and only for its own actions).

### Concern

The dock exists to keep two ways into one dialog in step, and D4, D5, D9 and D11 are all costs of having both.
Tasks 4 and 6 give the owner the terminal alone with its key bar on a phone. A phone check there, before 7-9, would
show whether the dock is wanted: if the owner answers by typing, the verdict's T2 wave replaces tasks 7-9 and most
of 3.
