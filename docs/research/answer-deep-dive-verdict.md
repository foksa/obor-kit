# Answer deep dive: verdict and plan

Advisor, 2026-12-07, at `905728b1`. Inputs: `docs/reviews/DD-answer-agy.md` (agy), `docs/reviews/DD-answer-opus.md`
(opus), brief `.obor/drafts/DD-answer.md`. Every finding below was checked against the code at HEAD; nothing was run.

## Recommendation

1. **Fix one thing now, before v0.51.0: a Rex or hc project reads as herdr after the upgrade** (opus B1; agy missed
   it). It is outside the answer flow and no terminal decision touches it.
2. **Hold every page-side and row-side simplification until the terminal decision.** About four fifths of both
   reviews' findings sit in code the decision may delete (the keys face, its row read, its browser tests). Both
   reviews were told to ignore the spike, so both ranked that code first.
3. **The two reviews agree on the diagnosis and it is right**: the keys face's view has no single producer. Serve's
   `DialogRead` should be the whole view. If the keys face stays, that is one wave of three tasks (below). If it goes,
   it is a deletion wave instead, and none of the three is needed.
4. Serve's side (the proof gate, the one walk engine, the facts-driven action rule, the answer record) is sound. Both
   say leave it; confirmed.

Terminal outcomes used below: **T1** the terminal view replaces the Screen tab, the keys face stays; **T2** it
replaces the keys face too. Keeping the terminal view *and* the keys face as two ways to answer is the thing the
owner said he does not want, so the plan assumes T1 or T2.

## (a) Findings

Moot column: **K** moot under T2 (keys face gone); **S** changes under T1 (the page loses its own screen parse);
**–** independent of the decision.

| # | Finding | agy | opus | Verdict | Check at HEAD | Moot |
|---|---|---|---|---|---|---|
| 1 | Rex/hc project falls back to herdr after upgrade | – | B1 | **Confirmed, release blocker** | `TerminalKind` reads only the kind file (`internal/config/config.go:264-283`); writers are `internal/setup/init.go:144` and `internal/app/restore.go:132` only; the key is warned about, never used (`config.go:289`, `cmd/obor/lead.go:90`). Also `obor web` takes `PromptMax` and Enter-only from it (`internal/web/rows.go:150,279`) | – |
| 2 | Kind file: two writers, a raw second reader, `SwitchKind` in `restore.go`, stale module-map row | 3.4 (map only) | W8, O3 | Confirmed | `restore.go:110-118` reads the file itself; `docs/module-map.md:219` names `App.dropOtherKind`, which no Go file has | – |
| 3 | "Can the owner type" is two rules; the page draws a field serve refuses (RV-352) | – | W3, B2 | Confirmed | `internal/app/wire/web.go:84-87` lacks the reader-kind condition `internal/app/answer.go:184-187` adds | K |
| 4 | "Does the record belong to this frame" decided in several places | 1.4, B5 | W1 | **Partly.** The divergence is real (`rows.go:263-270` has no last-step guard, `rows.go:309` has). Opus's fix (a), "obor web trusts serve's gate, delete the re-check", is wrong as written: see (b) 1. The label leak (agy B5) needs a record proven only by a naming review and a later review that names nothing: not reachable in normal use | K |
| 5 | Screen parsed three times per poll | 1.2 | – | Confirmed | `internal/web/session.go:399-401` → `internal/agents/dialog.go:149`, `rows.go:259`, `rows.go:306`. The read itself is memoised (`session.go:376-384`); only the parse repeats | K |
| 6 | Posted words re-matched on the page; three declarations of one question shape; page validator and caps | 1.5 (types only) | W1(b), C2 | Confirmed | `web/src/lib/dialog.ts:213-216`, `web/src/lib/question.ts:8-65`, `rows.go:58-73,312-317`. `AskedQuestion` (`internal/agents/question.go:116-123`) holds no descriptions yet: the move needs that field | K |
| 7 | `boxOpen` guessed on the page | 1.3, B2 | W4 | Confirmed, both directions | `dialog.ts:261` returns false under two steps (a lone question's open box says nothing); on Claude with the cursor on an exit row, `liftKey` refuses back and next (`internal/agents/questionactions.go:314`) while text is offered (`:338`), so the line claims an open box | K |
| 8 | `lastStep`, the `multi` and `closes` fallbacks, `freeChoiceOf` | 1.5, 4.1 | W4 | Confirmed | `dialog.ts:223,247`; `question.ts:90-93`; `web/src/lib/console.ts:36` twins `dialog.ts:236`; Go always sends `multi` (`questionactions.go:60`) | K |
| 9 | "In the terminal: …" only on Claude's single choice | B1 | B3 | Confirmed; **low to medium, not agy's High**: the send still appends after the row's text (`internal/app/answerquestion.go:96`) | `kinds/opencode/kind/dialog.go:52-55`, `kinds/agy/kind/dialog.go:38,46`, `web/src/ui/AnswerPanel.svelte:369` | K |
| 10 | Two screen readers per question kind | 1.1 | W2 | **Partly.** The duplicated free row and typed text are real. Agy's fix ("Dialog matches permission and trust only") loses something: the hint-row type check is what still names a question the full reader cannot read, and the status correction and the stop both go by it (`internal/app/port/dialog.go:16`, `internal/launch/stop.go:360`). Delete `Free`/`Typed` for reader kinds, keep the type check. Agy's "three duplicate numbered parsers" is overstated: Codex's `numbered` is a contains test, not a parser (`kinds/codex/kind/dialog.go:43`) | shrinks more under T2 |
| 11 | `ReadChoice.Row`, `QuestionRow.Row` never read | 1.2, 4.1 | C1 | Confirmed dead today (no `.row` read under `web/src`; highlight is the page's own parse, `dialog.ts:100-107`). **Do not delete yet**: see (b) 2 | S |
| 12 | Dead fields: `RowQuestionItem.Multi`, TS `question_shown`/`question_answered`, `ScreenQuestion.Answered` | 1.6 | C1 | Confirmed | `rows.go:72`; `web/src/client/types.ts:148,151,714`; `ScreenQuestion.Answered` is compared only at `internal/agents/questionkeys.go:109`, which `:115` already covers per tab | K (first two) |
| 13 | Leftovers of the form, history text | 1.6 | W7 | Confirmed | `web/src/lib/writes.ts:364`; `internal/web/control_test.go:108`; `internal/app/answeraction_test.go:57`; `web/e2e/keys.spec.ts:42`, `ends.spec.ts:15-20`; `internal/web/e2e_test.go:65`; `web/src/ui/ControlSlot.svelte.test.ts:1055` (a review id) | K (page half) |
| 14 | Browser-test script overrides what obor web computes | 5.1 | T1, T5 | Confirmed. Opus's narrow claim (the read overrides equal serve's read) is probe-backed. Agy's wider one is also true: `rowOf` deletes and re-stamps the row's question (`e2e_test.go:529-545`) because `viewOf` sets no `QuestionShown` (`:242-244`), so `rows.go:questionOf` never runs in a browser test. Agy's −210 is optimistic: `rowOf` also re-sends the status on a step change (`:492-496`) | K |
| 15 | The panel remounts when serve's proof lands after it opened | B4 | B4 | Confirmed | `question.ts:200-205`: no rule for "no question → question" in one spell | K |
| 16 | `lastQ`/`left` is a second record of the life; the panel resets itself under `{#key}` | 1.5 | W5 | Confirmed | `web/src/ui/ControlSlot.svelte:204-228,276`; `AnswerPanel.svelte:189-196` | K |
| 17 | Three hold constants; `near` (±2 s) exists because `since = now − age` | 2 | W6, §2 | Confirmed | `question.ts:82,102,154`; `dialog.ts:334`; `rows.go:211` | K |
| 18 | An action's outcome: bare "sent" in the status line, bare "answered" in History, mismatch and partial said twice | B3 | B5 | Confirmed, each found half | `internal/web/control.go:208`, `web/src/client/api.ts:146`, `ControlSlot.svelte:239`, `web/src/ui/SentRow.svelte:16`, `AnswerPanel.svelte:242-244` | K |
| 19 | Slot empty between a closing action's reply and the next status | B7 | – | **Partly.** Real, and deliberate (`ControlSlot.svelte:282-283`). Agy's fix (show the prompt box) is wrong while the row still reads blocked | K |
| 20 | `gone()` misses `unanswered` | B8 | – | Confirmed, invisible (hidden by `writes.ts:227`) | `writes.ts:275-278` | K |
| 21 | `AnswerRecord` uses `ticked` where the leave rule uses `answeredOn` | B6 | – | **Partly.** The inconsistency is real (`questionactions.go:542` vs `:553,564`); the effect is not a wrong refusal: the entry becomes nil (unknown), which `Unanswered` skips (`:192`), and the shown step reads its own rows (`:174-176`). Cosmetic | T2 |
| 22 | `AnswerRecord`'s rule rows run only in the rig | – | T2 | Confirmed | only `internal/app/answeraction_ext_test.go:608` calls it | T2 |
| 23 | `questionkeys.go` is a leftover split; key constants in two files | 1.6, 3.1 | O4 (leave) | Confirmed, and a pure move | `questionkeys.go:23-28`, `questionactions.go:23-26` | – |
| 24 | Live probe hardcodes `hc` for Enter-only | 5.3 | – | Confirmed | `tests/conformance/live_question.go:687` | – |
| 25 | Contract docs behind the code | 4.2 | – | Confirmed | `docs/design.md:484` has no `go`/`step`; its refusal table has no `unanswered` | K |
| 26 | `questions.json` not in the sweep's retired list (RV-349 v3 #1) | – | accepted table | Confirmed | `internal/project/sweep.go:37` | – |
| 27 | Fold `review.go` into `question.go`; rules in `wire` (`DialogAnswer`, `OwnAnswer`); three test files for one source; sidebar word from two sources; `obor lead` skips the hc leak check | 3.2, 5.2, 1.5, B9 | O1, O2 | True as described, each a move or a rare case | – | leave |

Count: 27 rows. Both found 17 of them. Opus alone found the release blocker (1) and the text-rule split (3); agy
alone found the triple parse (5), the History/status wording (18, first half) and the docs drift (25). Nothing in
either review is plainly wrong on the facts; four fixes are wrong or overstated (4, 10, 19, 21).

## (b) What both missed

1. **Serve's proof and obor web's check are not the same check.** Serve's proof is latched for the blocked spell
   (`internal/app/question.go:129-131,339`); obor web's is per frame. A permission dialog that follows a question
   without the pane leaving blocked keeps the record proven while the frame shows no question. Deleting the web
   check (opus W1a) would put that question on the row. The one place for the per-frame match is `QuestionRead`
   (it already computes `j`); the row's question is "serve sent one and the read places it". The wire field
   `question_shown` can still go: serve sends the question only while proven.
2. **The dead `row` field is the one the terminal decision may need.** Today the highlight comes from the page
   parsing the Screen stream's rows (`web/src/pages/Agent.svelte:88-89`). Under T1, keeping that stream and
   `sgr.ts` alive only to find a highlight is a second screen reader on the page. Serve's read would then carry the
   cursor, and `dialog.ts:63-157` (the parse) would shrink to the Codex and permission fallback or go. So: neither
   delete `row` nor build on the page's parse before the decision.
3. **The fix for row 1 must not write at config load.** Hooks and every CLI read load the config; a write there is
   a side effect in a read path. Also `SwitchKind` assumes herdr when the file is missing (`restore.go:111`), so the
   first `obor lead` typed in Rex after the upgrade drops Rex's own instance and runs records as if it had moved.
   Both go away with one owner in `config` that falls back to the key while no file exists.
4. **The terminal view is a second write path into the pane** (`internal/web/term.go`). It does not mark a send
   (`markSent`), so a question answered through it ends as "terminal" on the page, and a walk running at the same
   moment sees its keys as an edit (`SameDecision`) and stops. Both are acceptable for a spike; they become real
   only under T1, and belong in that decision's task list, not here.

## (c) Plan

### Now (no terminal decision can delete these)

| Task | What | Files | Cost | Deletes |
|---|---|---|---|---|
| **A** | Terminal kind at upgrade, one owner. `config` owns the kind: read the file, else the `project.terminal` key while no file exists; serve's start and `obor lead` record it once; the warning says "recorded, delete the key" only once the file exists. `SwitchKind` reads through `config` and moves out of `restore.go`. Tests: one row for a config with the key and no file (serve start), one for `obor lead`'s first run in Rex (no drop). Fix `docs/module-map.md:219` | `internal/config/config.go`, `internal/app/restore.go` (+ its new home), `internal/setup/init.go`, `cmd/obor/kindswitch.go`, `lead.go`, `docs/module-map.md` | S: about +25/−15, 2 test rows. Needs an owner line in `docs/decisions.md` (the 12-07 entry says the key "no longer picks the terminal"; this reads it once, as the upgrade) | The raw second reader; the second writer |
| **B** | Serve-side leftovers that survive either outcome: `questions.json` into the retired list; `TestOldQuestionAnswerRecordReplays` and `TestAnswerQuestionBodyIs400` deleted; `ScreenQuestion.Answered` deleted; the live probe's `hc` hardcode replaced by `terminal.Of(...).EnterOnly` | `internal/project/sweep.go`, `internal/app/answeraction_test.go`, `internal/web/control_test.go`, `internal/agents/question.go`, `questionkeys.go`, `kinds/claude/kind/question.go`, `docs/agents/kind-protocol.md`, `tests/conformance/live_question.go` | XS: about +5/−45 | Two tests of unreleased shapes, one reader field, one accepted line |

A and B share no file: parallel. A touches agent launch paths only through the terminal kind; run
`make conformance TIER=live TURN=1` for one kind on Rex or hc if the lead wants the upgrade path seen live.

### After the decision, if the keys face stays (T1)

One wave, in this order. C and D overlap in `questionactions.go`, `rows.go` and `dialog.ts`: one after the other.
E and F are parallel with each other and with D.

| Task | What | Files | Cost | Deletes |
|---|---|---|---|---|
| **C** | `DialogRead` is the whole view. One parse per poll; the per-frame match once (in the read); the read carries `open`, `review`, `typed`, the shown step's question text and each option's description; `row.question` becomes `{id}`; the text rule folds into `DialogAnswer` (row 3). The highlight source is decided here (b 2): cursor in the read, or the page's parse stays | `internal/agents/questionactions.go`, `question.go`, `internal/web/rows.go`, `session.go`, `internal/app/wire/web.go`, `status.go`, `question.go`, `internal/app/answer.go`, `web/src/client/types.ts`, `web/src/lib/dialog.ts`, `question.ts`, `console.ts`, `web/src/ui/AnswerPanel.svelte` | M: about +60/−230, tests about −80 | `rows.go:questionOf`'s re-check, `question_shown`, `RowQuestionItem`, three TS shapes, the page validator and caps, `boxOpen`, `lastStep`, the `multi` and `closes` fallbacks, `freeChoiceOf`, `RowDialog.typed`, `answer.go:184-187`, RV-352. Rows 3-9, 12 |
| **D** | The dialog rule keeps the type check and drops free row and typed text for reader kinds | `kinds/claude/kind/dialog.go`, `kinds/opencode/kind/dialog.go`, `kinds/agy/kind/dialog.go`, `internal/agents/dialog.go`, their tests | S: about −50 | Claude's `free`, the three `questionDialog` variants. Row 10 |
| **E** | Panel lifetime: adopt a question in the same spell; the left line comes from `lifeStep`; one hold constant; serve's blocked-spell start as an absolute `since`; an action's outcome said once (the panel), with its words in History | `web/src/lib/question.ts`, `writes.ts`, `web/src/ui/ControlSlot.svelte`, `SentRow.svelte`, `internal/web/rows.go` (`since` only: after C) | S: about +30/−90 | `lastQ`/`left`, the panel's reset effect, `near`, the duplicate outcome line. Rows 15-20 |
| **F** | Browser tests on obor web's own row: `viewOf` sets what serve sets; the read overrides, the question re-stamp, `bodied` and `e2eAction` go; form assertions go | `internal/web/e2e_test.go`, `web/e2e/*.spec.ts` | S: about +30/−150 (tests) | Rows 13 (page half), 14 |

Then, when next touched and not as tasks: `AnswerRecord`'s table in `agents` with the one-word fix (rows 21, 22),
and `docs/design.md`'s answer route and refusal table (row 25, lead-owned).

### After the decision, if the keys face goes (T2)

None of C-F. One deletion wave instead: the keys face and its row read (`AnswerPanel.svelte`, `dialog.ts`,
`question.ts`, `rows.go:readOf/questionOf`, `RowQuestion`, `DialogRead` on the wire, `question_shown`,
`question_answered`), the browser tests of it, and then an owner question: does `obor answer <agent> <action>` stay
as a CLI-only verb? If not, the walk engine, the action rule and the answer record go with it (about 1,100 lines of
Go and their tests), and the readers shrink to what the proof gate needs (which question a frame shows). The held
question and its proof stay either way: the toast, a worker's needs-you and the sidebar's word read them.

### Leave

- The proof gate, the walk engine and its per-key checks, the facts-driven action rule, the answer record. Both
  reviews agree; each check covers a distinct failure.
- `questionkeys.go`'s split, `review.go`, `DialogAnswer`/`OwnAnswer` in `wire`, the three test files of
  `answerquestion.go` (row 27, 23): moves with no behaviour, and T2 deletes half of them.
- Refusal codes as they are; the sidebar's two sources for its word; `obor lead`'s hc leak check (an hc core started
  by hand from a Rex block).
- Opus W1(c) (serve computes the row's read): a process-boundary move; only if the record grows again.
- The blank slot after a closing action (row 19): by design; revisit inside E if it still reads as a jump.
- A fourth reader (Codex) or any new per-state walk: not before the decision (agy §7.2, agreed).

## Concern (one line)

Each fix wave since T-1921 added a wire field to carry one more decision to the page (`question_shown`,
`question_answered`, `closing`, `row`, `typed`, `multi`). If the keys face stays, task C is the wave that should end
that pattern; a review rule would hold it: a new page-side condition on a dialog is a finding, the fact goes in the
read.
