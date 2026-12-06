# Question form: advice before tasks (advisor, 2026-12-06)

Asked by the lead: check the question-form design (`docs/ui/agent-control.md` "Answer panel", N12, N13) against the
research (`docs/research/question-hooks.md` and its live-probe addendum) and the code, under the v0.51.0 cap (form
answered by keys only; Claude, OpenCode, agy; Codex on today's keys panel; pi none; answer by hook deferred; trial
defaults: Submit always, Submit waits for all).

Read: the design sections, the research, the 30 captures in `tests/conformance/testdata/question/`, and the code
cited below. Not done: I could not open boards Q1-Q4 (a Design canvas is not served to my tools), so the design is
judged from its text; and I ran no probe (read-only role), so everything marked "not probed" is still open.

## Verdict

1. **The page design is complete enough to build and is not over-built**, with five small gaps to close in the spec
   and three things to drop (below). The form itself is one component and one pure model; that is the right size.
2. **N12 is sound with three changes**: the record lives in serve's memory only; its clearing rule must know the hook
   fires before the dialog draws; and the row carries the question only when the screen shows its first question
   untouched (no `agrees: false` on the wire).
3. **N13's verb is sound, its key plan is not.** A key list computed up front and checked "before the first key and
   between questions" is the fragile part. Replace it with one rule: **read the screen, press one key, wait until the
   screen shows that key took, repeat.** Every key is then decided on the real dialog, a multi-select converges on
   the chosen set, and each of the probe's captures becomes one row of a table test.
4. **A finding outside the form**: today's keys face is weakest on exactly the dialogs the form falls back from. On
   herdr, every several-question or multi-select frame of Claude, OpenCode and agy has no dialog type, so the panel
   shows the keypad alone, no choice buttons. The kinds' new screen reader fixes this in passing.
5. **Four tasks**: A the record and its hooks, B the kinds' screen reader and the row, C the key rule and the verb
   (it starts with six short probes), D the page. A and B first; D can start from the contract in this file.

## 1. The design: what it covers, misses and over-builds

Covered, and right: the two faces and when each shows; one form for all questions; a tap only selects; own answer
always visible; Submit held until complete; sending with no cancel; the four replies; "closed in the terminal";
Codex and pi; phone and desktop height rules; the outcomes table.

### Gaps (each is a sentence in the spec, not a feature)

| # | Missing | Why it matters | Recommendation |
|---|---|---|---|
| G1 | **The panel's state is keyed by the question's id.** The text says the form "stays as sent until the row leaves `blocked`" and drops the choices when the question goes away. | An agent that asks a second question at once never leaves `blocked` at the page's one-second view, so the old form would stay. And one poll with a torn screen read, or a stream reconnect, makes the question vanish for a second and would wipe the owner's choices. | Choices, the chosen face and the sending state are held per question id for the page's life. Same id back: the form returns as it was. Another id: a new form, and the status line says "Answered". No question while still blocked: the keys face for whatever dialog is up. |
| G2 | **A lane worker.** The owner's rule is that a worker gets keys, never typed text; serve refuses a worker's text (`internal/app/answer.go:59-62`). | The form would offer an own-answer row serve refuses. | The row says per question whether an own answer can be sent (`own`, contract below); the page hides the own-answer row when false. |
| G3 | **Enter in the own-answer field.** | A phone keyboard's Return inside a form submits it by default: a half-filled form goes out. | Enter in the field does nothing (it never submits); only the Submit button and ⌘/Ctrl+Enter do. |
| G4 | **The keyboard on a phone.** The slot is capped at 70 % and the foot stays above the keyboard. | With the keyboard up the console is about 400 px high; 70 % of it minus the foot shows two option rows. | While a field in the form has focus on a phone, the slot may take the console's whole height (the screen above is not needed while typing). |
| G5 | **A second submit.** Two tabs, or a phone and a desktop, can both show the form. | Two key walks into one pane interleave. | Serve allows one answer per agent at a time (`busy`, section 2); the page treats `busy` like `gone`. The other page then sees "Closed in the terminal", which is close enough. |

Smaller: long labels and descriptions wrap inside the row (the row grows, never cuts); the question's text is plain
text, never markdown; a question with nine or more options has no form (the dialog's digits end at 9, and the free
row must be one of them).

### Drop or simplify

| # | In the design | Recommendation |
|---|---|---|
| S1 | The keys face with the reason "The screen doesn't show the question it asked" when `agrees` is false on arrival (Q4e, first case). | Drop that case. The row carries `question` only when the screen agrees; otherwise the page shows today's keys face with no reason. A stale record under a permission dialog would otherwise print a wrong sentence, and an owner who half-answered in the terminal knows why the form is not there. Q4e stays for the two replies that follow a Submit (`mismatch`, `partial`). |
| S2 | Desktop columns, one per question (Q3). | Keep only as CSS (`grid` with `auto-fit, minmax(260px, 1fr)`). If it needs any script or a second component layout, ship one column on every width. |
| S3 | A CLI twin for the form. | None. `obor answer <agent> <key>…` stays the CLI's way; the form is a page helper. |

Keep as designed: Keys ⇄ Form with kept choices (free once G1 holds), the header above the legend only for two or
more questions, the unanswered line, no per-question progress.

One accessibility note for the worker: if the UI SDK ships a radio group and a checkbox, use them for the option rows
instead of Buttons with a drawn mark, so roles and arrow keys come from the SDK.

## 2. N12 and N13

### N12: serve as the one owner of the question

Sound: one record per agent, keyed by the CLI's call id, fed by each kind's hook, shown on the row only while blocked.
Changes:

- **Memory only.** The record is live state like the pane observations (`a.obs`, `internal/app/status.go:38`), never
  an event-log fact: the log keeps no owner or agent text (prompts are recorded by length), and a record lost at a
  serve restart only means the keys face, which is today's behaviour.
- **Clearing.** The hook fires before the dialog draws (probed for all three kinds), so "cleared when the agent
  leaves `blocked`" as written would clear the record the moment it arrives. The rule: the record is cleared when
  the agent's pane was seen blocked after the record came and is then seen not blocked; when the agent's turn begins
  or ends (the `turn` call, `internal/app/stopped.go:366`); when its session starts; when its pane is gone; and when
  a newer question replaces it.
- **No tool-return hook in this release.** Claude's `PostToolUse` would be a second clearing path for one kind;
  OpenCode's plugin registers no after-hook today and agy's hooks file has no `PostToolUse` entry. The rule above
  covers all three alike. A record that outlives its question (the dialog came and went between two observations) is
  harmless: the screen check below keeps it off the row, and the turn's end clears it.
- **`agrees` is stricter than written, and is not sent.** N12 says the screen's labels are "one question's option
  labels". The form needs more: the screen shows **the first question, untouched** (nothing ticked, the free row
  empty, not the review step). Anything else means the owner has started in the terminal, and the form's answers
  would no longer be the whole answer. The check runs in the stream on the poll's one screen read, where the row's
  dialog is already built from the same frame (`internal/web/session.go:390-395`), by a rule serve's send uses too,
  as `wire.DialogAnswer` is shared today (`internal/app/wire/web.go:79`). When it fails, the row has no `question`.
- **Caps at the hook's door.** At most 8 questions, 8 options each (free row at digit 9 at most), and byte caps on
  each text; a payload over a cap is not recorded. A set with two questions equal in text and options is not
  recorded either (OpenCode's screen cannot tell which of the two it shows).

How the question reaches the page: serve's status answer gains it on the agent's entry, next to `Waits`
(`internal/app/wire/status.go:349-362`), only while that pane's status is `blocked`; `obor web` copies it onto the
stream's status row when the screen agrees. List rows (no screen read) never carry it.

### Where the hook and the screen can disagree, and which wins

**The screen wins on what can be pressed; the hook wins on the words.** Any disagreement means no form (before a
send) or a stop (during one); keys never go into a screen the rule did not just read.

| Case | What happens |
|---|---|
| Hook arrived, dialog not drawn yet | not blocked: nothing shown |
| Record is stale, another dialog is up (a permission after the question) | screen does not agree: keys face, no reason line |
| Owner answered part of it in the terminal (second tab showing, a box ticked, text typed) | not untouched: keys face |
| Label cut or wrapped by a narrow pane | the reader compares by prefix (a shown label must be a non-empty prefix of the asked one), and the form shows the hook's full text |
| Dialog taller than the read (`port.AnswerScreen`, 40 rows) or a frame the reader does not know (a CLI update) | no read: keys face; the live conformance row catches the update |
| A subagent's or a foreign session's question | the hook posts only for the agent's own root session; else no record |
| No free row on the screen | does not agree (the form always has an own-answer row to honour) |

### N13: the key rule

What the adapters do today: one `Answer` is one read of the pane, then all keys in one terminal call, then the text
with Enter (`internal/app/port/terminal.go:206-232`). The probes pressed one key at a time with a screen read after
each, so a burst of keys is not a verified regime, and a digit that toggles makes a lost or doubled key a wrong
answer that nothing reports.

**The rule (one function in core, pure):** given the kind's read of the screen, the question the agent asked, the
owner's answers and the index of the question being answered, name the next action (one key, or the text) or none.

| The screen shows (kind's read) | Next action |
|---|---|
| question *i*, single choice, an option chosen | that option's digit |
| question *i*, own text, free row opens by its digit (OpenCode, agy), box closed | the free row's digit |
| the same, box open and empty | the text with Enter |
| the same, box open holding the text | Enter |
| question *i*, own text, Claude single choice | the text with Enter |
| question *i*, multi-select, some row's tick differs from the answer | that row's digit (the lowest) |
| multi-select, ticks right, own text wanted and the free row empty | as the own-text rows above; Claude: the text without Enter |
| multi-select, ticks and text right | leave it: OpenCode Tab; agy Enter; Claude Down until the cursor is on `Submit`, then Enter |
| the kind's last step (Claude's "Review your answers", OpenCode's Submit page), every question done | Enter |
| anything else | none |

Per kind this needs three facts (does the free row open by its digit; how a multi-select is left; is there a last
step) and one reader. The facts sit with the kind's caps as the dialog facts do; the rule has one owner in
`internal/agents`. If the probes below add a fourth quirk, give each kind its own rule function instead of growing
the table.

**The walk (serve, `internal/app`):**

1. Admission as today's answer. No record for the agent, or another id: `gone`. A walk already running for this
   agent: `busy`.
2. Read the pane and screen. Not blocked: `gone`. The first action is allowed only on question 0, untouched: else
   `mismatch`. Nothing was sent in either case.
3. Send the action through the existing `Answerer.Answer`, its check being the same rule on `Answer`'s own read
   (so the pane's `blocked` status and the frame are re-proved at the key).
4. Poll the screen (about every 150 ms, at most 2 s) until the rule names a different action, the screen shows the
   next question or the last step, or the pane is no longer blocked. **The same action is never sent twice**: a
   stale read only makes the walk wait; 2 s without progress is `partial`.
5. `done` only when the pane leaves `blocked` (or shows another dialog) after an action that could end the dialog:
   one on the last question, or the last step's Enter. Leaving `blocked` after any other action is `partial`.
6. Bounds: 10 s for the walk (under the verb's 15 s, `internal/app/wire/client.go:156`; the web route's own deadline
   must cover it), 40 actions.

Replies: `gone`, `mismatch` and `busy` are refusals (nothing sent). `partial` is a **stored reply**, not a refusal:
keys went out, so a retry with the same call id must get it back and send nothing, as the "keys went, text failed"
case does today (`internal/app/answer.go:87-89`). The `owner.answer` fact records the question's id, per question the
chosen indices and the own text's length, and the outcome; never a text.

Pacing for several questions falls out of step 4: no fixed sleeps, each key waits for the screen. One or two
single-choice questions take two or three keys, under a second; four questions with multi-selects about 15 keys,
three to four seconds.

### The key plans against the verified keys

Verified today (addendum, captures) and matching the rule: a single choice's digit in a one-question and a
several-question dialog (all three kinds); Claude's multi-select (digits toggle, typed text ticks the free row, Down
to `Submit`, Enter, then Enter at the review); OpenCode's multi-select (digits, the free row's digit, text, Enter,
Tab, Enter); agy's multi-select as the last question (digits, Enter) and its write-in on a single question (digit,
text, Enter). N13 names `1` at Claude's review tab; the verified key is Enter on the selected `1. Submit answers`.

Not probed, and each decides a row of the rule. Task C runs these first with the existing harness
(`tests/conformance/live_question.go`); until a case is probed the row does not offer it (`own: false`, or no
`question` at all), so the page never shows what serve cannot send.

| # | Probe | If yes | If no |
|---|---|---|---|
| P1 | Claude: does Tab leave a multi-select tab, from an option row and from the text row, keeping the ticks? | leave by Tab; the cursor arithmetic goes | Down to `Submit`, verified by the cursor's row before Enter (Enter on an option row toggles it) |
| P2 | Claude: an own answer whose first character is a digit, in a single choice and a multi-select: does the digit choose or toggle? | (it does) find the keys that focus the free row first, or refuse such a text with its reason | text as typed |
| P3 | Claude: one multi-select question alone, and own text in a single choice among several: review tab or straight on? | nothing to change: the walk reads the next screen | same |
| P4 | OpenCode: own text in a single choice through the free row's digit; a single choice as the last of several: Submit page? | as the rule has it | text typed directly (and then check a text starting with `j`, `k` or a digit) |
| P5 | agy: a multi-select that is not the last question (how is it left without "Submit All"?); a write-in inside a multi-select; a write-in on a question that is not the last | add the keys | no form for that question set (first case), `own: false` on an agy multi-select |
| P6 | hc and Rex: does one walk per kind go as on herdr (the captures are herdr's)? | the form on that terminal | no form on that terminal |

One terminal fact: hc types text only with Enter (`internal/hc/control.go:57-62`), so Claude's multi-select own text
(typed without Enter) cannot be sent on hc: `own: false` there unless P1/P2 find that Enter in the text row is safe.

Adjacent, not for this work: today's keys face sends a free text with no key before it. On OpenCode the probe shows
the free row's digit opens its box, and the form's source reads `j`/`k`/`h`/`l` as moves; whether a text starting
with one of those, or with a digit, lands whole is worth one probe row under P4.

## 3. The smallest robust implementation

### The contract (so D can start)

```
AgentRow.question   present only while blocked, held by serve, and the screen shows its first question untouched
  { id, questions: [{ header, question, options: [{ label, description }], multi, own }] }

POST /api/v1/agent/answer   { project, agent, call_id, question: <id>, answers: [{ options: [0-based], text }] }
  200  { state: "done" } | { state: "partial", why }
  409  gone | mismatch | busy        plus today's refusals (not_blocked, worker, stopped, serve_down, disabled)
```

`header` and `description` are empty for agy. `own` false: no own-answer row for that question.

### Tasks

**A. The question record and its hooks** (first; small)

- Files: `cmd/obor/main.go` (hook name `question`), `internal/guard` (parse the event to the neutral question),
  `internal/app/wire` (the request; `AgentStatus.Question`), `internal/app` (the record, its clearing, the status),
  `hooks/hooks.json`, `opencode/obor.js`, `kinds/agy/kind/hook.go`.
- One shape at the door: `obor hook question` reads Claude's event (`tool_use_id`, `tool_input.questions[]` with
  `multiSelect`). OpenCode's plugin and agy's transport rewrite theirs to it (`multiple` → `multiSelect`; agy's
  string options → `{label}`, `is_multi_select`, `toolCall.id`), as they rewrite every other event.
- Claude: a second `PreToolUse` group, matcher `AskUserQuestion`, its own hook name (the guard treats any tool it
  does not know as an edit, `hooks/hooks.json:6-11`), timeout 5. It prints nothing and exits 0 on every path.
- OpenCode: in `execute.before`, for `question` in a root session, run the hook inside try/catch and ignore the
  result. **A throw there rejects the tool call** (`opencode/obor.js:883-894`). `question` stays in `PASS`.
- agy: `ask_question` gets its own rule: run the hook under a short bound, then answer `ask` whatever happened
  (today it answers before running anything, `kinds/agy/kind/hook.go:180-182`; agy denies a call whose hook is
  late or silent, so the bound is the risk). The hooks file's matcher is already `*`: no project file changes.
- The post is one dial, never retried, 1 s at most, like the inbox registration (`cmd/obor/main.go:340-352`): a hook
  that waits delays the agent's dialog.
- Tests: the parse, by table, on the three captured payloads (`claude-keys-PreToolUse-0.json`,
  `agy-multi-PreToolUse-0.json`, `opencode-keys-execute-before.jsonl`) and the caps; agy's transport (the hook runs,
  the answer is `ask` also when the run fails or is late); the plugin's test (`opencode/obor.test.js`: posts for a
  root session, never throws); the rig: the status carries the question only while blocked, each clearing rule,
  nothing in the event log; one CLI row for the hook's wiring. Live: `make conformance TIER=live TURN=1` for claude,
  opencode and agy (hooks changed), and the question rows turned to obor's own hook reaching serve.
- Risk: a hook that delays or breaks the dialog. Claude's plugin hooks reach a running session only at its restart
  (a release note).

**B. The kinds' screen reader, the agree rule, the row** (after A; also repairs the keys face)

- Files: `internal/agents` (the neutral read: step, title, numbered rows with tick state, free row's digit and typed
  text, box open, cursor; the agree rule), `kinds/{claude,opencode,agy}/kind/question.go` and each `dialog.go`,
  `internal/agents/plugin/calls.go` and the kind protocol's doc (one new call), `internal/web/rows.go`,
  `internal/web/session.go`, `internal/view`.
- Each kind's `Dialog` answers `question` for every frame its reader reads. Today they miss: Claude's multi-select
  tab (free row `[ ] Type something` and the `Submit` row defeat both tests in `kinds/claude/kind/dialog.go:72-84`);
  OpenCode's several-question and multi-select hints (`kinds/opencode/kind/dialog.go:35` wants the prefix `↑↓ select`
  and `enter submit`; the frames say `⇆ tab  ↑↓ select  enter confirm` and `enter toggle`); agy's `→ Next` and
  `space Toggle` hints (`kinds/agy/kind/dialog.go:33`). On herdr (no note) these rows get no type and the panel
  shows no choices (`web/src/ui/AnswerPanel.svelte:74`).
- The reader walks up from the hint to the title; it must not stop at 14 rows (`dialogRows`): four options with
  descriptions, the free row, `Submit`, the rule, the chat row, the hint, the title and the tab row are 15 already. Numbered rows are
  taken at the choices' indent only (a description may itself start with "2. ").
- Tests: per kind, a table over every capture in `tests/conformance/testdata/question/` (file → the read) plus the
  existing single-question samples on hc and Rex; the agree rule by table (untouched first question yes; second
  tab, a tick, typed text, review step, cut label, permission dialog no); `Dialog` rows for the new frames; one
  stream row that the status carries `question` from the same frame as the screen. Delete nothing.
- Risk: per-TUI text again. The fallback is the keys face; the live question rows are the alarm.

**C. The key rule and the verb** (after B)

- Step 0: probes P1-P6, results appended to `docs/research/question-hooks.md`, captures beside the others.
- Files: `internal/agents` (the rule and the kinds' three facts), `internal/app/answerquestion.go` (the walk),
  `internal/app/wire` (the request's `question` and `answers`, the refusal codes), `internal/web/control.go`,
  `internal/testkit/term.go`, `kinds/*/kind/kind.go` (facts).
- Tests: the rule by table, **each capture with the probe's answers names the probe's next key** (Claude 0-open → 2,
  1-2 → 1, 2-1 → 3, 3-3 → the text, 4-text → Down, 5-down → Enter, 6-enter → Enter; OpenCode and agy the same
  way): the probe's walk replayed as a pure table. The walk in the rig (bubble; fake time for the polls): done,
  gone, mismatch, busy, partial on no progress, partial when the dialog closes early, a repeated call id sends
  nothing, the fact carries no text, a worker's text refused. The terminal fake holds one screen per pane today
  (`internal/testkit/term.go:162`); the walk is the first code that reads the screen between keys, so the fake
  gains frames that advance on a key or a write (the reason for the spec). One web row for the route's mapping.
  Live: one walk per kind (two questions, one multi-select with own text) as a conformance row.
- Risks: a key sent twice (the never-twice rule and its test); `done` claimed when the owner closed the dialog in
  the terminal at the same moment (accepted; the screen shows the truth); the web route's deadline shorter than the
  walk.

**D. The page** (parallel from the contract; merges last)

- Files as the design's change list: `web/src/ui/QuestionForm.svelte` and `web/src/lib/question.ts` (new),
  `AnswerPanel.svelte`, `ControlSlot.svelte`, `web/src/client/types.ts`, `web/src/client/session.ts`, plus G1-G5
  and S1-S2 above.
- Tests: `question.ts` by table (answers per question, own text selecting and deselecting, the first unanswered,
  the body); the form (one question, several, multi-select, `own` false hides the row, Enter in the field does not
  submit, Submit held); the panel (face by `question` present; same id back restores the choices; a new id resets;
  each reply's state; `busy` as `gone`). The existing keys-face tests stay.
- Risk: low. The one thing to hold is G1: every piece of panel state hangs on the question's id.

## Concerns

- The form is now a third reader of each TUI's frame (after the input-area rule and the dialog rule). Each is small,
  but together they are the part of obor most exposed to a CLI release. The answer-by-hook path for Claude (deferred)
  needs none of it; when it is taken up, Claude's key rule should go rather than stay beside it.
- The trial should include a several-question dialog on herdr through the keys face before and after B: that gap
  exists in the released console today.
