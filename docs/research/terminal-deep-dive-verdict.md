# Terminal deep dive: verdict on the two reviews

Advisor, 2026-12-08, at `9f6f6091`. Inputs: `docs/reviews/DD-terminal-agy.md` (agy, gemini), `docs/reviews/DD-terminal-opus.md`
(opus), brief `.obor/drafts/DD-terminal.md`. Every finding below was checked by reading the code at HEAD; no suite was
run and no terminal was written to. Two checks are not from the code and are marked: a browser's behaviour (V22) and
what hc emits (V21).

Owner rules applied: the Terminal view passes events with a minimal obor layer; one way of doing each thing; simplify
keeps features; an unlikely edge case is left unless its fix is small and simplifying. The keys face's fate (docked or
deleted) is the owner's pending decision: findings that depend on it are in their own section.

## 1. Recommendation

**Fix now (independent of the keys-face decision), 4 tasks plus a docs edit:**

1. **A click on a terminal that may not take it** (V1). Today every click and tap is sent, and a view-only,
   integrator or working-worker terminal answers each with a red line; on a full-screen agent the page also keeps
   treating the click as the program's, so the owner cannot select text, open a link or use the copy menu there. Fix in
   one place, the server: the mouse mode it reports is "the program takes the mouse from this view", and a press the
   rule refuses is dropped without an error.
2. **One read per typed message, not four** (V2). Each key, click and scroll message reads the config twice, asks
   serve for its status and opens the store before it reaches the pane.
3. **One integrator rule** (V4). The role table says the integrator takes an answer; the terminal refuses it by class.
   Recommended: the terminal follows the table (the integrator takes a dialog's keys while blocked, as a worker does).
   This is a rule the owner sees, so the lead confirms it; it is one deleted condition.
4. **An undo is never gated** (V5): Unfit and Restore pass with web.control off, as `obor fit off` already does. This
   closes accepted RV-361.
5. **Small input fixes** (V7, V8, V9, V22a): the bar's red line clears on the next key or after 5 s, as the design
   says; Ctrl+J is a new line, not a submit; a text message that is no control message is refused, never typed; a
   press whose release never comes no longer blocks later clicks.
6. **Delete the chrome rule end to end and the Screen's CSS** (V10, V11): about 1,000 lines read by nothing.
7. **Tests** (V12): the duplicated and wrong-level socket tests go with task 2.

**Waits on the keys-face decision** (section 4): the hidden Answer panel's page keys under the Terminal (K1, with a
one-line interim guard recommended now), the once-a-second screen read (K2), TermView's unused dock (K3), the screen
route (K4), the walk mark (K5), `sgr.ts` (K6), the action's step (K7).

**Not in this wave: the raw input path and the port reshape** (V23). Both reviews rank it high and both are right that
it is the largest "logic on top". But on herdr, the terminal the owner runs, the named-key path is the mode-correct
one today: herdr encodes `up`, `esc` or `ctrl+j` for the modes the pane's program set, and the page's ghostty does not
know those modes (herdr's stream carries none). Sending the page's raw bytes would replace herdr's correct encoding
with a legacy guess. The pass-through the owner asked for becomes exact only when the pane's modes reach the page.
So: raise the herdr ask now (`BACKLOG.md:43-48`), and plan the reshape on its answer. If herdr gives modes, the
decoder, `PaneMouser`, the wheel branch and `ScrollRule` all go at once; reshaping the port before that is work done
twice.

**Leave:** everything that needs hc (V17, V21), an HTTPS proxy (V19), a blocked terminal call over 10 s (V3), the Fit
races that need millisecond timing (V16), the guard's best-effort row (V20), and the rest listed as LEAVE in the table.

## 2. The two reviews compared

- **opus** reported fewer findings and every one I checked holds. It alone found: Ctrl+J submitting (V8), an unknown
  text message typed into the pane (V9), a Fit taken after its view left (V15), Rex resending its scrollback (V18). It
  judged the raw-input question more carefully (two steps, the herdr caveat named). It missed: the bar's line never
  clearing as a finding (V7), the captured selection on a view-only full-screen terminal (V1's second half), the
  hidden Answer panel's keys (K1), the stuck press (V22a), the action's step (K7).
- **agy** reported more and found those five. It is wrong or overstated on: Fit for view-only roles (V6, by design),
  shutdown stranding Fits (V16c, `ReleaseFits` runs), the HTTPS Origin (V19, not a supported setup), a "third"
  role rule in `term.ts` (V4, it is a correct proxy for web.control), `touch-action` (V22b, the code says so itself),
  the fit test sleeps (V12). Its severities run high (seven P1). Its raw-input proposal ("pass raw bytes for promptable
  roles") skips the herdr mode problem.
- Both missed: the conformance rows that call `agents.ChromeOf` (`tests/conformance/live_screen.go:521-627`), which
  the chrome deletion must take.

## 3. Findings table

Verdicts: CONFIRMED (true at HEAD), WRONG, KNOWN (already on record), PLAUSIBLE (not verifiable from the code).
"—" in a review's column: it did not report it.

### Independent of the keys-face decision

| # | Finding | agy | opus | Verdict | Check at HEAD |
|---|---|---|---|---|---|
| V1 | Every click is sent; a refused role or web.control off answers each with a red line; on a full-screen agent the page still gives the click to the program (no selection, link, copy menu) | B3 | B1 (the refusal only) | CONFIRMED. **Fix now** | `TermView.svelte:559` sends before the `mouseOn` test at `:562`; tap `:525-526`; `term.go:271-279` refuses by role before any mode read; `term.go:231-233` reports the mode at the upgrade ungated; the page then captures `:563-564`, `:590-594`, `:600` |
| V2 | Each input message: two config reads, a serve status request, a store open | B2 | B2 | CONFIRMED. **Fix now** | `term.go:252` (`config.Load`), `:265`, `:274`, `:303` → `:817-822` → `rows.go:120-125` → `view/load.go:42-53` |
| V3 | A terminal call over 10 s in the reader closes a healthy socket ("no pong") | B2 (2nd half) | — | CONFIRMED mechanism, unlikely. LEAVE | the pong is stored only in `ws.go:213`; `termFit` (`term.go:289`, 15 s bound) and `typeAll` (`:308`) run in the reader. Outcome: a reconnect |
| V4 | The integrator: answer allowed in the role table, refused by class in the terminal | TW1 | W2 | CONFIRMED. **Fix now, lead confirms the rule** | `wire/web.go:42-43` vs `term.go:846`. agy's third rule (`term.ts:105`) is WRONG as a disagreement: every class has `Answer` with control on, so `viewOnly` is exactly "web.control off" |
| V5 | Unfit and Restore refused with web.control off on the socket, allowed over HTTP | TW3, B9.3 | W1 | CONFIRMED. **Fix now** (closes RV-361) | `term.go:284-288` vs `fitoff.go:8-10`; `TermView.svelte:750` disables Fit also for turning it off; `:759` Restore stays enabled and is refused |
| V6 | Fit is allowed on view-only roles | B9.2 | — | WRONG (by design) | Fit is gated by web.control alone (`term.go:74`, `:284-288`); fitting a worker's pane to read it on the phone is the feature |
| V7 | The bar's red line never clears until a reconnect | B4 | in passing (B1) | CONFIRMED. **Fix now** | `note` is cleared only at `TermView.svelte:322`; `docs/ui/agent-control.md:609` says "the next key typed, or 5 s". agy's refit jitter (a wrapped bar shrinks the box, `:795`, `:629-635`) is PLAUSIBLE on a narrow screen and mostly goes with V1 |
| V8 | Ctrl+J typed in the terminal submits; 0x00 and 0x1c-0x1f are dropped | L1 (the dropped bytes) | B3 | CONFIRMED. **Fix now** | `term.go:965-967` (LF is Enter), `:977-978`; pinned by `term_test.go:409`; `port/terminal.go:26-30` names ctrl+j the new line |
| V9 | A text message that is no control message is typed into the pane | — | B4 | CONFIRMED, needs page/server skew. **Fix now** (4 lines, simplifying) | `term.go:630-640`, `:297-299`; the page types only binary messages |
| V10 | The per-kind `chrome` rule runs on every screen read and nothing reads it | TW6.1 | S1 | CONFIRMED. **Fix now** | page: only types (`lib/screen.ts:8`, `client/types.ts:811-820`); server: `session.go:72-110`, `:198-201`, `:276-297`; 825 lines in `internal/agents/chrome*.go` and four kinds; also `tests/conformance/live_screen.go:521-627` (missed by both) |
| V11 | The Screen's `.term` CSS has no element | TW6.2 | S3 | CONFIRMED. **Fix now** (with V10) | `app.css:116-160`; no `class="term"` in `web/src`. `termVars` (`sgr.ts:63`) has no caller, but `sgr.ts` waits (K6) |
| V12 | Socket tests at the wrong level or twice | T1 | T1, T2 | CONFIRMED. **Fix now** (with V2) | `term_test.go:487-553` drives the herdr fake and a `/bin/sh` rex stub from an untagged file; `:824-846` repeats `:289`; `:1131-1234`, `:1401-1416` re-run `TestMayType`/`TestMayTake` rows. agy's "sleeps of 100/300 ms" in `fit_test.go` is overstated: two (`:144`, `:209`), no rule against them in `internal/web` |
| V13 | The terminal protocol has no Go/TS contract test; `ctlReq` has no json tags | A2 | A2 | CONFIRMED. After the socket tasks | `types_test.go` names no terminal type; `term.go:594-602`; `lib/term.ts:27-39` |
| V14 | Docs describe the Screen-era view | TW6.4, L5, S3 | S5, A4 | CONFIRMED. Docs edit | `agent-control.md:149` (hc gives text), `:159` (2000 lines), `:166` (status line), `:192` (OSC 8: ghostty-web 0.4's `getHyperlinkUri` returns null), `:609`; `module-map.md:461-481` (no `term.go`, `ws.go`, `fit.go`, `fitoff.go`; "seven write routes", "Localhost only"); `BACKLOG.md:54` and `herdr/observe.go:119-122` cite a scrollback replay the code no longer does |
| V15 | A Fit taken after its view left is never released | — | B5 | CONFIRMED by reading, very unlikely. 3 lines with V5's task, else LEAVE | `fit.go:143-147` reads the pane, then waits for `op`; `leave` (`:119-131`) can delete it between; `term.go:220` leaves before the reader ends |
| V16 | Fit lifecycle: (a) stale size taken as the pane's own, (b) herdr `Release` does not wait, (c) shutdown strands Fits and sockets | B7 | — | (a) CONFIRMED, needs a re-Fit within ms: LEAVE. (b) TRUE, no harm shown: LEAVE. (c) WRONG | (a) `term.go:660`, `fit.go:163`; (b) `herdr/fit.go:126-135`; (c) `cmd/obor/web.go:87` runs `ReleaseFits` after `Serve` returns, on a signal and on a binary follow |
| V17 | ED 3 written after every chunk can split an escape or a character | B5 | B6 | CONFIRMED, hc only. LEAVE | `term.ts:46-49`; hc relays raw reads (`hc/attach.go:181-190`); herdr's frames and Rex's repaints end on boundaries; no project runs hc |
| V18 | Rex's stream resends the whole scrollback on every change, four times a second | — | B7 | CONFIRMED. Optional small task | `rex/attach.go:53-54` reads vt with no cut; the styled read cuts (`rex/control.go:153`, `shellpane.CutVT`) |
| V19 | Origin check: (a) refuses an HTTPS proxy, (b) written twice | B6, TW4 | W5 | (a) WRONG as a bug: obor web serves plain http on loopback or the tailnet address, nothing sets `Server.Hosts`. (b) CONFIRMED, nit, with the socket task | `term.go:190`, `web.go:290-293` |
| V20 | The shell guard does not cover the WebSocket route or the tailnet address | B10 | — | CONFIRMED, best effort by its own text. LEAVE | `guard/shell.go:725-760` |
| V21 | hc: a combined DECSET is missed; only the first DATA frame is read as the paint | B8 | — | Code as described; whether hc emits either is PLAUSIBLE. LEAVE (hc unused) | `hc/control.go:167-170`, `:229-240` |
| V22 | Page input edges: (a) a press whose release never comes blocks later presses, (b) `pan-up`/`pan-down`, (c) soft-keyboard edit types dropped, (d) composition race | B9.1, .4, .5, .6 | — | (a) CONFIRMED in code; the right-click case is PLAUSIBLE (browser): 2 lines, **with the page task**. (b) KNOWN: `term.ts:374-375` says it. (c) CONFIRMED, iOS autocorrect and dictation: the phone check decides. (d) speculative: LEAVE | (a) `TermView.svelte:554`, `:575`; (c) `term.ts:240-251` |
| V23 | Keys are decoded to names and re-encoded per adapter; scroll and mouse rules sit in three adapters; "view" calls write | L1, A1, TW2, TW5 | L1, L2, L3, A1, W4 | CONFIRMED. **Not this wave** (section 1) | `term.go:891-995`; `port/stream.go:40-95`; `hc/control.go:107-160`, `rex/control.go:300-364` (the same three-way branch); `herdr/socket.go:519-545`, `:622-678`; `cmd/obor/web.go:202`, `:208` assert on `t.Stream` |
| V24 | Read the modes from ghostty-web instead of probing per click | L2 | L1 | The API exists in the bundle (`getMode`, `hasMouseTracking`), but herdr's stream carries no modes. Part of V23 | `internal/web/dist/assets/ghostty-web-BqfvKl1J.js` |
| V25 | TermView unmounts on a tab switch: reconnect, Fit released and taken again | L3 | B9 | CONFIRMED, by design. LEAVE; one line if the redraw bothers on the phone | `Agent.svelte:119`; a hidden box measures no size, so a mounted view would send no Fit (`term.ts:132`) |
| V26 | herdr's mouse guess is now reached by every click | — | B8 | KNOWN. LEAVE (upstream) | `herdr/socket.go:663-678`; `BACKLOG.md:43-48` |
| V27 | ws.go: control-frame limits unchecked, wall-clock pong | B11 | — | TRUE, unlikely. LEAVE | `ws.go:56-58`, `:206-217` |
| V28 | Stale `.obor/state/web/<pid>.json` after a crash | S1 | — | TRUE; the reader prunes them. LEAVE | `fitoff.go:131-152` |
| V29 | The view's unit tests run against a model of ghostty-web; the real one only in the nightly | T2 | T3, T5 | CONFIRMED. LEAVE; rerun the e2e on a ghostty-web bump | `TermView.svelte.test.ts:1-60`; `Makefile:382-390` |
| V30 | Key names the decoder emits were probed for four keys only | — | B10 | PLAUSIBLE. LEAVE (goes with V23) | `term.go:891-896`, `:956-976` |
| V31 | `term.go` (1062 lines) and `TermView.svelte` (823) hold several jobs | A3, S3 | A3, Y2 | TRUE. No task of its own: V2, V10 and the keys-face outcome shrink both | — |

### What each review missed that the other found

- **Only agy:** V7 (as a finding), V1's captured selection, V22a, K1, K7, V3, V16, V20, V21, V27, V28.
- **Only opus:** V8's LF, V9, V15, V18, V26's higher likelihood, V30, K4, K5.

## 4. Findings that depend on the keys-face decision

| # | Finding | agy | opus | Check at HEAD | If deleted | If docked |
|---|---|---|---|---|---|---|
| K1 | Under the Terminal the slot is hidden but the Answer panel stays mounted, and its window key handler still sends: 1-9, arrows, Enter, Esc or Space pressed with the focus on the page (after a click on Fit, Keys or Full screen) answers the blocked agent from a panel nobody sees | B1 | — | `ControlSlot.svelte:265` (hidden only), `:281-288`; `AnswerPanel.svelte:273-297`, `:315`. Keys typed in the terminal are not taken: ghostty's host is `contenteditable` and its input a textarea, both skipped at `:276` | Gone with the panel | The panel is on screen in the dock, and page keys outside the terminal are the design (`agent-control.md:549`): no bug left |
| K2 | The agent stream reads and sends the styled screen every second; only the keys face reads it, and only while blocked | L4 | W3 | `client/api.ts:182` (no `want`); `session.go:276-297`, `:368-372`; `Agent.svelte:76` | The page asks `want=status`; the screen event, its read and the forced screen after an answer go | Screen only while the row is blocked |
| K3 | TermView's `dock`, `dockOpen` and `status` are never passed | Outcome B, item 2 | S2 | `Agent.svelte:119`; 36 `dock` references in `TermView.svelte`; `fitArea`'s dock branches `term.ts:151-155` | Delete them and their tests | They go live |
| K4 | `/api/v1/agent/screen` has no client | — | S4 | `web.go:179`; no caller in `web/src` or `cmd` | Delete, or keep as the v1 API's read (lead's call) | Keep |
| K5 | The walk mark is this obor web's only: a walk from `obor answer` is not seen | — | W6 | `control.go:286-290` | Gone, with `walkHeld` and the terminal's nudge (`term.go:310-313`, `:726-754`, `:871-875`) | Move the hold to serve |
| K6 | `sgr.ts`'s drawing half (palette, `termVars`, contrast, links) draws nothing | TW6.3 | S3 | `sgr.ts:52-70`, `:458`; `dialog.ts:156-160` reads only run identities | The whole file goes (500 + 285 test) | The drawing half goes |
| K7 | A keys-face action sends its step only for `go`, so serve's "the screen moved" refusal is never armed for the others | Outcome B, item 4 | — | `client/api.ts:197-202` vs `control.go:85-86` and `internal/app/answerquestion.go:113-116` | Gone | Fix (2 lines) |

**K1 has an interim fix worth taking now:** do not mount the panel while the slot is hidden (one condition at
`ControlSlot.svelte:281`). It is an invisible write into a pane; the guard is deleted with the panel in one outcome
and removed at docking in the other. It rides with task P1 below.

The other K rows wait. K2 costs one styled read per second per open agent page until then; that is waste, not a bug.

Sizes for the decision, checked by `wc`: deleting the keys face removes `AnswerPanel.svelte` (461 + 606 test),
`dialog.ts` (360 + 363), `question.ts` (254 + 237), `sgr.ts` (500 + 285), the panel half of `ControlSlot`, and the Go
rows K2, K4, K5. Docking needs K2 (blocked only), K3 wired, K5 moved, K7 fixed.

## 5. Fix tasks, split by files

Two constraints decide what runs in parallel: tasks S1 and S2 share `internal/web/term.go`, and every task that
touches `web/` rebuilds the committed `internal/web/dist`, so two of them merged side by side conflict there.

| Task | Findings | Files | What changes | Difficulty | Runs with |
|---|---|---|---|---|---|
| **S1** Socket: clicks, undo, small input | V1, V4, V5, V8, V9, V19b, V15 | `internal/web/term.go`, `term_test.go`, `fit.go`, `fit_test.go`, `web.go` (the shared Origin check) | The mouse mode the server reports is gated by web.control and the role rule, at the upgrade and after each message; a refused press, release or drag is dropped and answered with the mode off, no error. `mayTake` loses the integrator class check (after the lead's OK). `unfit` and `restore` pass with control off. LF is `port.KeyNewline`; 0x00 and 0x1c-0x1f are their ctrl keys. A text message that is no control message is refused. `fit` refuses a viewer the board no longer holds | S-M (about 60 lines, test rows flipped or added) | P1, C1 (other files) |
| **S2** Socket: the role rule's read | V2, V12 | `internal/web/term.go`, `term_test.go` | `Can` comes from the class kept at the upgrade and the config the message already read (`wire.WebControls`); the row is read only where the decision needs the status (worker, integrator), at most once a second. Delete `TestPasteIntoHerdr`, `TestPasteIntoRex`, `TestTermFirstPaintCarriesNoHistory`; keep one socket row per input kind beside `TestMayType`/`TestMayTake` | M (about 40 lines; about 150 test lines out) | after S1 (same file); with P1, C1 |
| **P1** Page: the bar's line, Fit off, a lost release, the hidden panel | V7, V5 (page half), V22a, K1 | `web/src/ui/TermView.svelte`, `TermView.svelte.test.ts`, `web/src/ui/ControlSlot.svelte`, its test, `internal/web/dist` | `note` clears on the next typed key and after 5 s. Fit can be turned off while view-only (disabled only for turning on). A window blur, and a context menu the page does not take, end the press. The Answer panel is not mounted while the slot is hidden | S (about 25 lines) | S1, S2; not beside C1 (dist) |
| **C1** Delete the chrome rule and the Screen's CSS | V10, V11 | `internal/agents/chrome*.go`, `internal/agents/plugin/calls.go`, `plugin.go`, `kinds/{claude,codex,opencode,pi}/kind/chrome*.go` and each `kind.go`'s call, `internal/web/session.go`, `types_test.go`, `web/src/client/types.ts`, `web/src/lib/screen.ts`, `web/src/app.css`, `tests/conformance/live_screen.go`, `docs/agents/kind-protocol.md`, `internal/web/dist` | The `chrome` call, `Caps.Chrome`, the manifest field (a third-party `chrome: true` is then ignored: say so in the release notes), the stream's chrome cache, `ScreenText.Chrome`, the conformance rows, `.term` and `--term-*` | M (wide, mechanical; about 1,000 lines out) | S1, S2; not beside P1 (dist) |
| **D1** Docs say what is | V14 | `docs/ui/agent-control.md`, `docs/module-map.md`, `BACKLOG.md`, `docs/accepted.md`, `internal/herdr/observe.go` (a comment) | The lines named in V14; the accepted lines of section 6 | S, the lead's own edit or one task | anything; after S1 for the role rule's text |
| **T1** Terminal protocol in the contract test | V13 | `web/src/client/types.ts`, `web/src/lib/term.ts`, `internal/web/term.go` (json tags), `types_test.go`, `internal/web/dist` | The server's and the page's message shapes in `types.ts`, compared by `types_test.go`; the end codes one set | S (about 40 lines) | last: after S2, P1, C1 |
| **R1** (optional) Rex's stream sends the screen only | V18 | `internal/rex/attach.go`, its test | The vt read cut to the block's rows (`shellpane.CutVT`) | S (5-10 lines) | anything. Take it if the owner opens Rex agents in the web Terminal |

Order: S1 and P1 first, side by side (they fix what the owner meets on every view-only terminal); then S2 and C1 side
by side; then T1. D1 any time after S1. Five tasks and a docs edit, at most two lanes at once.

Not planned, on the owner's or herdr's answer:

- **V23 (raw input, port reshape):** after herdr answers the modes ask. With modes in the stream: the page's ghostty
  encodes keys, paste and mouse as native, the server keeps only the role rule, and `strokes`' re-encoding, `csiKeys`,
  the `newline` message, `PaneMouser`, `ScrollRule` and the three adapters' scroll and mouse branches go (2-3 tasks,
  about 300 lines net out). Without modes from herdr: the port reshape alone (adapters give `Modes`, `ScrollBack`,
  `WriteRaw`; `internal/web` owns the one branch), 2 tasks, and named keys stay on herdr.
- **The keys-face wave:** K1-K7 by the outcome, plus the accepted lines that go with it.

## 6. `docs/accepted.md`

Both reviews agree and the code confirms; delete these lines (D1):

| Line | Verdict | Check |
|---|---|---|
| RV-323 (resume draft "not sent") | FIXED | `web/src/lib/writes.ts:97-102` |
| RV-325 (another target's refusal hidden) | FIXED | `ControlSlot.svelte:256-262` labels the outcome by its target |
| RV-336 ("Answer not sent") | FIXED | `writes.ts:109-113`; `Agent.svelte:123` |
| RV-349 verify-3 #1 (`questions.json` not retired) | FIXED | `internal/project/sweep.go:38` |
| RV-349 verify-3 #2 (layout refresh drops questions) | FIXED | `d4e2f8cb` (T-1928) |
| RV-356 (hc lowercases typed text) | FIXED | `hc/control.go:75-95` types exact bytes (`4aac1a7e`) |
| RV-358 (lines twice at connect) | GONE | no history read at connect (`term.go:22-25`); `BACKLOG.md:54` goes with it |
| RV-361 (a Fit held when control turns off) | FIXED BY S1 + P1 | the view can unfit with control off; delete the line when they merge |

Keep: RV-359 (herdr sends no event for an API scroll), RV-335, RV-346, RV-349 #4. Keys-face dependent: RV-352 (gone
if deleted), RV-351 (its form half is gone already; the record half stays until the decision). RV-326 and RV-329 are
dev data on this machine only: the lead's call.

## 7. Risks and notes for the lead

- **V4 is a rule change the owner sees.** With the class check gone, a blocked integrator takes Enter, Esc, digits and
  arrows from its web terminal. If the keys face is deleted this is the only web way to answer it; if it is docked
  the dock answers it too and the two agree. Staying view-only instead means removing `Answer` for the integrator in
  `wire.Controls`, which also takes it from `obor answer`'s web twin. One of the two; the first is one line.
- **S1's dropped refusal is deliberate.** A click that reaches no program is silent, as in a terminal whose program
  takes no mouse; a typed key that is refused still says why in the bar. If the lead wants the refusal kept for a
  click on a program that would have taken it, that is opus's variant: it keeps the red line on every click of an
  integrator's or working worker's full-screen agent and keeps the page capturing the click, so it does not fix
  V1's second half.
- **The mouse mode on herdr stays a guess** (V26) after S1. The gate only removes it for views that may not write.
- **Design concern, both reviews and mine:** about 1,000 lines of Go do what the browser's ghostty would do if it knew
  the pane's modes, and each Terminal task since T-1977 added a branch there. The herdr modes ask is the one item
  that deletes that layer; it is worth the owner's message to herdr before further parity tasks.
- Not verified here: any browser behaviour (the bundle was read, not run), what hc and Rex emit live, herdr's key-name
  grammar. Line counts come from `wc` at HEAD; task sizes are estimates.
