# Console deep dives: the advisor's verdict

Checked `docs/reviews/DD-console-opus.md` (opus) and `docs/reviews/DD-console-sol.md` (sol) against staging at
`a0e01856`. Read the code they cite; ran no suite and no probe, so sol's two synthetic probes (the Go/TS escape
difference, the numbered list above a dialog) are confirmed by reading the code only.

## Recommendation

1. **Fix nine things before the tag** (section 2). They are deletes and moves: one admission rule for serve's four
   owner verbs, the page's control read from `can`, one dialog read on the page with the designed mark wired, one
   refusal code set with `disabled` split, the stream's reads, the write-route table, History's missing verbs, the
   contract text, and a move-only split of the page's rule files. No new mechanism.
2. **"Replace its input line": T-1875's page rule stays. The opus dive's #4 (a `replace_input` row field) is not
   built.** Reasons in section 2, "Replace its input line".
3. **Take sol's defects, opus's scale.** sol found more real seams (three different dialog reads, the Chat warning
   that never clears, the feed reading terminals). Its remedies (an outcome vocabulary across port, serve and HTTP, a
   kind-supplied dialog frame, a policy leaf, the store owning every write command) are new mechanisms of 100-240
   lines each. They are right in direction and wrong for the days before a tag. Section 3 says which wait.
4. **One decision is needed first**: whether the page answers a blocked integrator (section 5, D-1). Task P1 cannot
   be specified without it.

## 1. The findings, checked

Verdicts: **confirmed**, **overstated** (true, smaller than stated), **wrong**, **fixed** (since the dive).

### Where the two agree

| Topic | opus | sol | Verdict, evidence |
|---|---|---|---|
| Serve's owner verbs repeat one admission rule and have drifted | D1 | §1 | **Confirmed.** Serve cut off from its terminal is `serve_down` for a prompt (`internal/app/ownerprompt.go:246-247`) and `not_identified` for the other three (`answer.go:83-84`, `agentstart.go:76-77`, `interrupt.go:94-96`); `wire/request.go:420` documents `serve_down` for it. The start never asks `WebControls(class).Start` (`agentstart.go:58-66`, its own `startable` at 112-125). Two refusal types: `interruptRefusal` with string literals (`interrupt.go:39, 66, 80, 91-101, 141, 163-181`) beside `refusal()` (`ownerprompt.go:291`). |
| The page picks its control from role and status, not from `can` | D2 | §1 | **Confirmed.** `web/src/ui/ControlSlot.svelte:17` returns `integrator` before any state; line 19 decides "off" from prompt, interrupt and resume only. Serve grants the integrator an answer (`internal/app/wire/web.go:45-46`). |
| A dialog is read more than once on the page; the mark is not wired | D4 | §2 | **Confirmed.** `dialogChoices` runs at `web/src/pages/Agent.svelte:107` and `web/src/ui/AnswerPanel.svelte:62`; `Agent.svelte:135-136` passes no `mark`; `Dialog.range` and `Dialog.by` (`web/src/lib/dialog.ts:29-30, 116`) have no production reader. The design asks for the mark (`docs/ui/agent-control.md:48, 193, 258`). |
| The free-text choice is named by a TS label list that copies the kinds | D5 | §2 | **Confirmed** (`dialog.ts:37` against `kinds/claude/kind/dialog.go:52`, `kinds/opencode/kind/dialog.go:36`, `kinds/codex/kind/dialog.go:33`). Both want the kind to supply it. opus's "the numbered-row parser is written four times in Go" is **overstated**: four different predicates share a four-line digit scan. |
| `disabled` means the switch and also "this read cannot run"; codes are copied | C1 | §8 | **Confirmed.** 16 sites in `internal/web` use it for a read that cannot run (`session.go:137, 170, 222, 229, 239, 263, 318, 350, 450`, `messages.go:336, 344, 353, 371, 384`, `feed.go:71, 166`): a bad query, a config that does not load, a missing flusher, a failed read. The page words every `disabled` as "Web control is off" (`web/src/client/session.ts:290`, shown as the strip through line 91) and shows it with no grace (`session.ts:30`). Since `screenCode` maps every terminal failure to `disabled` (`internal/web/session.go:443-451`), a one-second screen hiccup shows its stale chip at once. Copies: `internal/web/session.go:38-48`. |
| The v1 contract has no home; the design contradicts the code | C2 | §8 | **Confirmed.** `docs/design.md:405-413` says two POST routes; there are seven (`internal/web/web.go:172-180`). `docs/module-map.md:465-472` lists three v1 writes and "five verbs". `internal/web/session.go:6, 37, 119` name a research doc as the code set's home. |
| The write-route list exists four times | T1 | §8 | **Confirmed.** Mux `web.go:159-163`, `writeRoutes` 172-180, the 405 text 233-234 (**stale: no `/api/v1/agent/start`**), `internal/guard/shell.go:725-733`. |
| Rules live in components and one mixed file | O1, T4 | §4, §7 | **Confirmed.** `AgentHeader.svelte:22` imports `submit` and `canInterruptNow` from `ControlSlot.svelte`; `App.svelte:24` imports five functions from `AgentPicker.svelte`; `Agent.svelte:22-23` imports from two components. `client/session.ts` (749 lines) holds the stream follower, the chat reader and the writes' rules; `lib/writes.svelte.ts:8` says the rules live there. |
| Dead page code kept alive by its tests | T3, X4 | §4 | **Confirmed.** `answerNote`, `noteGone` (`session.ts:630-631`): tests only. |
| The same rule asserted at several test levels | X1, X2 | §9 | **Confirmed** on the samples checked: `internal/web/session_test.go:146-158` rebuilds the per-class tables `wire/web_test.go:13` owns; the blocked sentence is pinned 11 times outside `refusalText`'s own test (9 in `ControlSlot.svelte.test.ts`, 2 in `Agent.svelte.test.ts`). |
| Transcript paging sits in the HTTP package | O2 | §7 | Confirmed; both say later. Agreed. |
| Go stripper and TS parser read the same escapes | D6 | §6 | Confirmed; both keep the shared samples for this release. Agreed. |

### Where they differ

| Topic | opus | sol | Verdict |
|---|---|---|---|
| The integrator at a dialog | show the Answer panel | screen-only, as the design table reads | A decision, not a finding (section 5, D-1). I recommend opus's side. |
| "Replace its input line" | serve states it (`row.replace_input`) | keep it on the page, fed by the status row and the screen's draft | T-1875 went sol's way. It stays. |
| Size of the remedy | deletes, one small task each | new mechanisms, two tasks each | opus for this tag. |
| The start's deadline | two tables drift (O4) | already shared | Both right for their heads. **Fixed** by T-1873: `wire/client.go:171, 242-243`, `web.go:124-125`. |
| The row's dialog read | the stream reads the screen twice (T2) | also: the feed reads it, and the three reads are different reads (§2, §5) | Both **confirmed**; sol's is the larger half. |

### opus only

| Finding | Verdict |
|---|---|
| D1: "`refusalCode`'s second branch exists because of `interruptRefusal`" | **Wrong mechanism.** `interruptRefusal` crosses the socket as a code (its `As`, `interrupt.go:174-181`; `wire/client.go:366` rebuilds a `*wire.Refusal`). The only other `Code()` type in the web process is `wire.GaveUp` (`client.go:106`), handled before the call (`internal/web/control.go:230-233`). The branch (`control.go:256-259`) is dead in production either way: delete it. |
| D1: "the integrator is checked twice in interrupt" | Confirmed, with the roles reversed: `interrupt.go:76-78` is the rule for every source; the web gate at 69-74 is the redundant one. |
| D3: `replaceOffered` decides from this tab's history | **Fixed** by T-1875 (`web/src/lib/replace.ts`). |
| D3: `Waiting` could be a filter over the rows | **Overstated.** `Waiting` carries the lane and the config role name and is built from the overview's `view.Project` (`web.go:329-340, 347-378`); the rows have neither. Leave. |
| D3: status words worked out three times; the header ignores `row.waits` | **Confirmed** (`AgentHeader.svelte:55-60` has no `waits`; `AgentStrip.svelte:25-32`; `lib/format.ts:72-75`). An agent waiting on the owner reads "idle" in its own header. |
| T2: `chromeOf` runs every poll before the change check; start and loop repeat the same checks | **Confirmed** (`session.go:297-298`; 238-254 against 349-364). |
| T3: `AnswerPanel`'s `sending` doubles the store's `unresolved`; the `Ask` map could be a set | Plausible by reading; not proven without a run. Leave. |
| C3: History has no answer or start | **Confirmed.** `internal/view/detail.go:107-113, 447-453` fold prompt, interrupt and resume only; the facts exist (`event.OwnerAnswer`, `event.OwnerStart`). |
| C3: `agent_start` has no CLI twin | **Confirmed**: its only caller is `internal/web/control.go:182`. Section 5, D-2. |
| O3: the dialog rules have no file in `agents` | **Confirmed** (`internal/agents/agents.go:547-620`; `dialog_test.go` exists, `dialog.go` does not). |
| S2: TypeScript has no dead-export check | **Confirmed** (`Makefile:129, 191` run `deadcode` for Go only). |

### sol only

| Finding | Verdict |
|---|---|
| §1: with web control off, a blocked agent loses the "answer it in the terminal" line | **Confirmed, and stronger**: `ControlSlot.svelte:19` returns before line 20, and with control on `can.answer` is true whenever another verb is, so the line at 242-243 is unreachable in production. |
| §1: an answer skips the class check for an agent it cannot classify | **Confirmed, latent** (`answer.go:66-72`: `known` false skips the check, and class "" is no worker, so a text is not masked). Reachable only for an agent a pane proves and the config does not name. The same lines refuse a class with `disabled` and "web.control is off", which would be the wrong words the day a class loses Answer. |
| §2: the row's type, serve's guard and the page's buttons come from three reads | **Confirmed.** The row's fallback reads `Recent` (`internal/web/rows.go:218` → `cmd/obor/web.go:139` → `internal/launch/screen.go:32-39`); serve's guard reads `Screen` (`internal/app/port/terminal.go:217`); the buttons come from the styled stream read. `rows.go:207-208` says the row reads "the lines serve's answer reads": it does not. |
| §2: `dialogChoices` takes the last numbered run anywhere in the tail | **Confirmed** by reading (`dialog.ts:66-98`; its header says so). Gated by the kind's `digits` fact (`AnswerPanel.svelte:63`), so it needs a dialog whose own choices the page cannot parse under a numbered list. The mark is the designed answer: the owner sees which rows the buttons came from. |
| §2: keys then text are checked once, before the keys | **Confirmed** (`terminal.go:206-232`). Only the CLI sends both; the page sends keys or a text (`AnswerPanel.svelte:96, 110`). |
| §3: effect outcomes differ per verb; serve records after the effect | **Confirmed as a description** (`answer.go:102-116`, `ownerprompt.go:86-108`, `callclaim.go:17-52`). **Overstated for this release**: no page path reaches the partial answer, and a prompt's partial send is recorded as typed by design. The real gap is one sentence: "never twice" (`session.ts:305`; "never a second send", `docs/ui/agent-control.md:448`) does not hold for a serve that dies between the effect and its fact. |
| §4: `gone` clears `disabled` from prompt, interrupt and resume only | **Confirmed** (`session.ts:570`), the same proxy as `ControlSlot.svelte:19`. Unreachable today; live the day the integrator gets the panel. |
| §4: a start's `running` refusal never clears itself | **Confirmed** (no case in `session.ts:565-572`). Low: Dismiss clears it. |
| §4: a manual and a scheduled re-ask can race | **Overstated.** Both carry the same call id and serve joins them (`callclaim.go:33-41`). Two transport paths (`session.ts:739-749`, `writes.svelte.ts:163-172`) is the true part. |
| §4: the offer takes its session from Chat | **Fixed** by T-1875. |
| §5: a messages read that recovers with nothing new never clears Chat's warning | **Confirmed, a bug.** `session.go:326-327` clears the flag and sends nothing; the reader's stale text (`session.ts:268-271`) clears only on a message event (line 203) or a new connection (144-148). |
| §5: the feed reads terminals for a field no list reader uses | **Confirmed.** `internal/web/feed.go:73` runs `withDialogs` for every row of every project on each 2 s poll and for `/api/v1/attention`; `row.dialog` is read only at `ControlSlot.svelte:239` and `Agent.svelte:106`, off the agent stream. |
| §5: one reset resends status and screen after any read's failure | Confirmed, and documented as intended (`session.go:205-206`). Leave. |
| §5: the agent stream's change key keeps `since`, the feed's zeroes it | **Confirmed** (`session.go:370` against `feed.go:226`). A second's rounding resends an unchanged row. Low. |
| §6: Copy and draw compute the frame separately | Confirmed (`ScreenView.svelte:61-80`). Leave. |
| §7: `PromptBox` counts bytes twice | Confirmed (`PromptBox.svelte:44, 46`). Trivial. |
| §8: the kind protocol's `messages` row names one reader | **Confirmed** (`docs/agents/kind-protocol.md:296`; four kinds have `messages.go`). |

## 2. What to fix before the tag

Ranked. Sizes are my estimate of lines touched, tests aside, for planning only: none is a target. "Deletes" is what
goes in the same task as its replacement.

| # | Task | The change | Deletes | Size | Files |
|---|---|---|---|---|---|
| S1 | **One admission rule for the owner's writes** | A new `internal/app/ownerwrite.go`: the call preamble (call id, project, `joinCall`), `classOf` (today's `webClass`), one `admit(class, verb, source)` and one `whereRefusal(verb, agent, w)`. `wire/web.go` splits into the role table `Controls(class)` and `WebControls(class, cfg)`, which is that table behind the switch: handlers use the table for every source and the switch for the web, so the start goes through the same rule as the row. Every refusal is `refusal(wire.…)`. One code per cause: serve cut off from its terminal is `serve_down` on all four, as `wire/request.go:420` documents. A web call for an agent serve cannot classify is `no_agent` (it has no row), never a skipped check; the CLI keeps today's rule, the pane's proof. | `interruptRefusal` and its methods; three where-is switches; the redundant web gate in interrupt; `startable`'s second role decision; the lead fast path before the rule in `promptTarget`; the string-literal codes | M, about 150 | `internal/app/{answer,agentstart,ownerprompt,interrupt}.go`, new `ownerwrite.go`, `internal/app/wire/web.go`; tests `wire/web_test.go`, `webcap_test.go`, the four `*_ext_test.go` |
| W1 | **One refusal code set; `disabled` means the switch** | `internal/web` uses `wire`'s constants. Two read codes of its own: `bad_request` (400: a `lines`, `want`, `messages_from`, `before` or `limit` it cannot take) and `unreadable` (503: a config that does not load, a terminal or transcript read that fails, no flusher). `disabled` stays for web control off. Go only: the page already shows the server's prose for a code it does not know (`session.ts:307`) and gives it the 5 s grace. | `session.go:38-48`'s copies; `refusalCode`'s dead branch (`control.go:256-259`); the comments naming a research doc as the set's home | M, about 60 over 25 sites | `internal/web/{session,messages,feed,control}.go` and their tests |
| P1 | **The slot reads `can`** (after D-1) | `controlOf`: stopped first (Start by `can.start`), then blocked (the panel by `can.answer`, else the "answer it in the terminal" line, which becomes reachable, with the Setup link when control is off), then the role's own control. "Off" is every verb false. `gone`'s `disabled` case reads the same "any verb" helper. Adds the two read codes' cases to `refusalText` and a Go parity test: every code the server can send has a case. One mounted row per class that shows the panel on `can.answer`. | `SWITCHED` and the role branch that decides a verb; the prompt/interrupt/resume proxy in two places | S, about 40 | `web/src/ui/ControlSlot.svelte`, `web/src/client/session.ts`, their tests, `internal/web/types_test.go` |
| P2 | **One dialog read; the mark wired** | `Agent.svelte` derives the dialog once and hands it to the slot (the panel takes `dialog`, keeps `rows` for its "until the next screen" identity) and to History's condition. `ScreenView` marks the dialog's rows of the frame it draws: it derives the range itself from its drawn rows while `blocked`, so a held frame never takes another frame's indices and no caller passes one. Carries RV-336 verify 2 #1: neutral words for a kept answer and its heading (`session.ts:410-413`, `Agent.svelte:145`). The blocked sentence is pinned at `refusalText` only; other tests share one constant. | The second `dialogChoices` call and the copied `answerBox` condition; the `mark` prop; `answerNote`, `noteGone`, `Dialog.by` and their test rows; the repeated sentence pins | S-M, about 50 | `web/src/pages/Agent.svelte`, `web/src/ui/{ControlSlot,AnswerPanel,ScreenView}.svelte`, `web/src/lib/dialog.ts`, `web/src/client/session.ts`, tests |
| W3 | **The stream's reads** | (a) A blocked row with no type in its note takes its dialog from the poll's own screen read (its text's last `port.AnswerScreen` rows), read before the status is sent: one terminal read a second, and the row and the buttons describe one frame. (b) The feed and `/attention` stop reading terminals: list rows carry the note's type only, and `AgentRow.Dialog`'s doc says so. (c) A messages read that recovers sends a `message` event with the current end and no rows, so Chat's warning clears. (d) `chromeOf` runs when the text changed. (e) One row-state check serves the start and the loop. | `withDialogs` and its `Recent` read; the false "lines serve's answer reads" comment; the repeated start checks; `session_test.go:146-158`'s per-class tables (one wiring row stays) | M, about 70 | `internal/web/{session,rows,feed}.go`, tests |
| W2 | **One write-route table** | One list `{path, handler}` drives the mux, the POST-only check and the 405 text; a generic helper holds the five handlers' shared preamble (body, project, call id). A test compares the guard's list with the table. | Four handler preambles; the hand-written 405 text; the second route list | S, about 60 | `internal/web/{web,control}.go`, a guard test |
| G1 | **History lists the owner's answers and starts** | `view.Sent` gains `answer` and `start` from `owner.answer` and `owner.start`; the page's row words them. | nothing | S, about 30 | `internal/view/detail.go`, `web/src/client/types.ts`, `web/src/ui/SentRow.svelte`, tests |
| L1 | **The contract's home** (lead) | A `docs/design.md` section for the agent-session API: routes, stream events, the code set with statuses, call ids and `indeterminate`, and the crash boundary in one sentence (serve records after the effect; a retry reaches the stored answer once the fact is written). It names the "Replace its input line" rule, which today is described only in `web/src/lib/replace.ts`. Fix `docs/module-map.md:465-472`, `docs/agents/kind-protocol.md:296`, and the D-1 and D-2 lines in decisions. | The "two verbs" paragraph's false sentence | about 80 doc lines | `docs/design.md`, `docs/module-map.md`, `docs/agents/kind-protocol.md`, `docs/decisions.md` |
| P3 | **The page's rules in rule files** (move only) | `lib/console.ts` (control choice, placeholder, interrupt rule, `submit`), `client/chat.ts` (the chat reader), `lib/writes.ts` (the writes' rules, beside their store), `lib/screen.ts` (ScreenView's pure module script), `lib/agents.ts` (the picker's list helpers `App.svelte` imports), one `agentWords(row, now)` for the header and the strip (the header then shows a wait on the owner). | Component module scripts used as libraries; two of three status-word functions | M moved, no logic | most of `web/src/{ui,lib,client,pages}` and their tests |

Optional, independent, any time: **A1** move the dialog rules to `internal/agents/dialog.go` (move only, about 90
lines, one file; no rename of the quit dialog's type, which reaches into every kind).

### Order and shared files

- **In parallel from the start**: S1 (`internal/app`), W1 (`internal/web`), L1 (docs), A1 (`internal/agents`), and
  the head of the page sequence.
- **Web server**: W1 first, then W2 and W3 in parallel. W1 and W2 share `control.go`; W1 and W3 share `session.go`
  and `feed.go`; W2 and W3 share nothing.
- **Page**: P1, then P2, then P3. All three edit `ControlSlot.svelte` and `client/session.ts`. P3 goes last because
  it moves what the other two edit. G1 shares no source file with them.
- **Every task that edits `web/src` also rewrites `internal/web/dist`**, so P1, P2, P3 and G1 merge one at a time
  whatever their source files. That is why W1 stays Go only and its two TS cases ride in P1.
- **S1 and P1 meet on one code**: S1 moves three verbs to `serve_down` for a serve cut off from its terminal. P1
  should let `serve_down` show serve's own prose, since the fixed sentence "obor serve is not running" would be false
  for it (`session.ts:297`).
- **Comments that name a task, a plan step or a research doc as the rule's home** go with the task that owns the
  file (AGENTS.md "Text says what is"): `interrupt.go:32, 161` (S1), `ownerprompt.go:38` (S1), `session.go:6, 37,
  119` (W1), `dialog.ts:1-2` (P2), `session.ts:628` (P2, deleted), `sgr.ts:1-2` (P3).

### "Replace its input line": T-1875 stays

The opus dive proposed that serve ship `row.replace_input`. I recommend against it.

- **Serve cannot observe the input line either.** It would infer the answer from its facts (interrupts, owner
  prompts, turns). That puts a guess into the v1 row days before the contract is written down. The only direct
  observation of the input line is the screen's `chrome.draft` (`internal/agents/chrome.go:8-14`), and the page
  already receives it.
- **What the page rule cannot see fails closed.** An interrupt from the CLI or another tab, or a reload, gives no
  offer; the owner clears the line in the terminal. What RV-337 #2 found wrong is gone by construction
  (`web/src/lib/replace.ts:31-49`: any prompt since ends it, any status but idle or done ends it, a moved `since`
  ends it, a stale read waits).
- **Cost**: fold state in serve, a status field, the view, the row, the TS type and tests at three levels, against
  nothing.

The dive's organisational point still holds in a small way: the rule is a pure file, but its record (five variables
and four `$effect.pre`, `ControlSlot.svelte:122-168`) lives in the component. Leave it for the tag. It moves into the
writes store when the store takes the write commands (section 3), because the store sees every send and every status
read. If the offer is ever widened, widen it from `chrome.draft`; that is an owner call.

## 3. What to leave, and why

| Item | Why it waits |
|---|---|
| The kind supplies the free choice and the dialog's rows (opus D5, sol §2) | A protocol change across four kinds, the bridge, `kind-protocol.md` and the live dialog probes. Today's failure is mild: a reworded label turns the free choice into a plain digit button and the owner finishes in the terminal. First task after the tag. |
| An outcome vocabulary across the port, serve and HTTP; a receipt leaf (sol §3, §7) | No page path reaches a partial answer. It crosses five layers and needs the owner's word on the crash guarantee. L1 states the boundary now. |
| Revalidating before the text when keys precede it (sol §2) | CLI only. After the keys the dialog has a different shape, so the kind's rule may refuse a correct answer; it needs live probes. |
| The store owns submit, retry and dismiss (sol §4); `sending` and the `Ask` map (opus T3) | A redesign of the page's state flow across five components and six test files, of code reviewed this week. P3 puts the rules beside the store, which makes this the next small step. The replace record moves with it. |
| The three stored-reply folds as one (opus D1's last part) | Ten correct lines each, beside their verb. Merging them buys a reader nothing. |
| One Screen frame for draw and Copy; a normalised styled wire (sol §6) | The shared samples guard parity (BACKLOG, RV-331). A normalised wire is a contract change with no second renderer to justify it. |
| A transcript reader leaf (opus O2, sol §7) | Both dives say later. Move when a fourth tail reader appears. |
| `Waiting` derived from the rows (opus D3) | It needs the lane and the role name, which the rows lack. |
| The shared reset after a read's failure (sol §5) | Documented behaviour, and the resent status is a true fresh read. |
| `since` in the agent stream's change key (sol §5) | Costs a spare event now and then. Change it with the freshness cursor sol proposes, after the tag. |
| A start's `running` refusal that waits for Dismiss (sol §4) | The design's table lists race refusals as Dismiss-only (`docs/ui/agent-control.md`, board 8). |
| A TS dead-export check (opus S2) | Worth having, as a Go test over `web/src` like `types_test.go`, with an allowlist. After P2 and P3 have deleted and moved the exports it would flag. |
| Four pollers on the agent page (opus S3); the probe files (sol §9) | Fine for one phone; the probes are not shipped code. After the tag. |
| The shared fixtures under `web/src/lib/testdata` (opus O5); `placeholderOf` reading `working` (opus D3) | Both are right as they are: one sample set for two parsers, and a row's own field. |

## 4. What both dives missed

1. **The "answer it in the terminal" line cannot show** (`ControlSlot.svelte:242-243`): unreachable while control is
   on, pre-empted by line 19 while it is off. sol saw the second half. P1 fixes both.
2. **`refusalCode`'s second branch is dead** for a reason neither gave (section 1). W1 deletes it.
3. **Every terminal failure of the screen read skips the 5 s grace**, because it is coded `disabled`. opus noted "no
   grace" for the code; neither tied it to a flicker of the stale chip on an ordinary hiccup. W1 fixes it.
4. **`rows.go:207-208` claims a parity the code does not have** (`Recent` against `Screen`). W3 deletes the read.
5. **`not_identified` is also "missing project" and "no such project"** (`internal/web/control.go:267, 275`), which
   the page words as "obor cannot tell which pane runs this agent now". A third overloaded code. Small: W1 can add
   a `no_project` code for the two sites, or L1 documents the double meaning.
6. **"Replace its input line" is in no design or decision text.** Its rule exists only in `replace.ts` and a
   component comment; `rows.go:40` mentions it in passing. L1 names it.
7. **The offer's record never shrinks**: after the first interrupt from a page, every later status read is appended
   to `reads` for the page's life (`ControlSlot.svelte:142-147`) and `replaceOffered` walks them all. Small in
   practice (a status event per change), and it goes away when the record moves into the store. Not for this tag.
8. **Code comments carry task ids, plan steps and research citations** against AGENTS.md's text rule (the list is in
   section 2). opus saw only the research citation.
9. **`kind-protocol.md:296`** still says only the Claude kind reads messages. sol saw it; it is in L1.

## 5. Decisions touched

| # | Entry in `docs/decisions.md` | What touches it | What I recommend |
|---|---|---|---|
| D-1 | **Owner 12-05, line 56-63**: the console ships complete; "a lane worker's dialog may be answered from the page (a key into its pane, never typed text)". **Lead, reversible, line 74-76**: the integrator is serve's job agent, as a lane worker is. Neither says whether the page answers the integrator. | P1. Serve and the API already take an integrator's answer (`wire/web.go:45-46`); the page hides it; the design table reads both ways (`agent-control.md:143, 146`). | **Show the panel**: a stalled integrator stalls the merge loop, and serve already allows it. Record one line. The same line should say whether the integrator takes a text: today serve allows one where the dialog does; the worker's rule (keys only) is the consistent alternative, and it would remove what `obor answer` can do now, so I would keep text. If the owner prefers screen-only, `WebControls` drops the integrator's Answer and `answer.go:68-70` needs the `integrator` code, not "web.control is off". |
| D-2 | **Trial default 12-05, line 77-87**: "every write a serve request with a CLI twin". | `agent_start` has no CLI caller. The slot and `control.go:167` name `obor restart` as its twin, which also stops a running agent. | Accept it in one line: for a stopped agent `obor restart` is the twin. No code. |
| D-3 | Same trial default: "the app is a second client of the same API". | W1 (codes change meaning), W3 (list rows lose the screen-derived dialog type), L1. | Do them now, while the page is the only client. After the tag each is a breaking change. |
| D-4 | **Trial default 12-05, line 21-24**: the Screen keeps the 1 s poll. | W3 keeps the poll and halves its terminal reads at a dialog. | No decision needed. |
| D-5 | **Owner 12-05, line 56**: "ships complete". | P2 wires the designed mark; G1 fills History's missing verbs. The alternative for the mark (delete it) would cut a designed feature. | Wire it. |
| D-6 | **Owner 11-30, line 89**: no feature split of `internal/app`; a feature with records of its own starts as a leaf. | S1 adds a file inside `internal/app`, no package. sol's receipt leaf is the leaf this entry describes; it waits (section 3). | Consistent as planned. |
| D-7 | **Owner 12-05, line 64-69**: obor's writes trust the OS user; the guard's row is best effort. | W2's test ties the guard's list to the route table. | No change of scope. |

Trial defaults this wave rests on, for the owner to confirm or drop: the one agent-session API (line 77), the 1 s
Screen poll (line 21), the styled Screen that hides the input box (line 47).
