# Advice: the Screen in a panel narrower than the pane

Asked by the lead for the owner, 2026-12-05, after the owner's look at the dev web
(`docs/reviews/reflow-owner-screenshot.png`): list items run off the edge, and every run of rows that cannot join has
its own horizontal scrollbar in the middle of the text.

Read for this: the decision (`docs/decisions.md:14-18`), the design (`docs/ui/agent-control.md:316-409`), the code
(`web/src/lib/reflow.ts`, `web/src/ui/ScreenView.svelte`), and T-1839's findings as they stand in its lane
(`~/Work/obor-kit-wt/L-04/docs/research/console-probes-reflow.md`, written 20:50, 227 lines, not merged or reviewed).
Every probe fact below is from that draft and is marked "(probe)".

## Recommendation

1. **Keep the page's own reflow as the base on all three terminals, and change its layout model, not its join
   tests.** What looks wrong comes from one conflation: a row that cannot *join* is also not allowed to *wrap*. Split the
   two questions. Whether a row wraps is a structural fact (text wraps, a grid keeps its columns). Whether two rows are
   one paragraph is the guess. Then give the block **one** horizontal scroller. A wrong guess then costs a short line,
   never a row off the edge or a scrollbar in the text.
2. **Do not wait for T-1839.** Its draft already holds the facts that decide this (section 2 of the answers below).
3. **Real reflow (the pty at the panel's size) is not the base and not automatic.** It exists on hc and Rex only, and
   it resizes the pane the owner sees in the terminal app. Park it as an explicit action on hc and Rex, decided
   together with the push-stream question.
4. **One owner question**: a bounded font step on desktop (about 10.3 px fits herdr's 119 columns in the 760 px
   panel). It is exact and needs no guess, but it runs into the owner's "fit-to-width is out".

5. **Across the whole page: one scroll area per region, and two regions that scroll** (owner's follow-up, "way too
   many scrollbars on the page"). The Screen's viewport is the page's scroller on the Screen tab, the History pane
   on the History tab. The rail and the blocks inside History stop scrolling. Section "Scroll areas on the page"
   below has the count and what replaces each.

## Why the terminal cannot do it for us

The Screen is a grid a TUI laid out for one width. Reflowable text has two exact sources: the TUI drawing again at
another width, and the message text (Chat). Everything else is a guess.

- **Soft-wrap info is no help for agents.** Claude, Codex, OpenCode and pi all hard-break their own text (rows end at
  a word, continuation rows indented 2, 2, 5 and 1). herdr's `recent_unwrapped` and Rex's `unwrap` return the same
  rows as the wrapped read for every part of every kind (probe, lines 31-38, 91-96). It is exact only for a shell's
  long line, and hc's read already joins those.
- **No terminal reads at another width** (probe, lines 28-29). A narrow screen exists only as the pty's own size.
- **A narrow pty does give real reflow**: every kind redraws within 4 s, and Claude and Codex turn tables into
  records (probe, lines 166-184). The costs:

| Terminal | Path (probe) | What it disturbs |
|---|---|---|
| herdr | only a herdr client sets the size (private protocol, or a herdr TUI in a pty) | the whole session goes to that size for every client; with no client left the pty keeps it. No practical path |
| hc | `terminal.attach` with `cols`/`rows`; the last viewer to attach wins | the owner's desktop viewer is narrow until the phone leaves. Needs hc's undocumented frames, or an `hc attach` in a pty per watched pane |
| Rex | `session.own_block` take, then `resize`, from a client that stays connected | the block follows its owner, so the app shows it at the phone's size. obor's adapter is one process per call and never owns a block |

  Each flip costs the agent a full redraw. Not seen: what the owner's real app shows meanwhile, a resize during a
  running turn, a size that flips several times a minute (probe, lines 216-227).

So the page's reflow is needed on herdr always, and on hc and Rex whenever the resize is off. It is the fallback
everywhere, and it has to look right on its own.

## Options

| | Option | Verdict |
|---|---|---|
| A | Real reflow: the pty at the panel's size | Exact. hc and Rex only, disturbs the owner's desktop view, needs a long-lived connection. Later, explicit |
| B | The terminal's soft-wrap info | Out for agents (hard-broken text). Exact for shell lines only |
| C | As drawn, one horizontal scroll, no joins | No guess, but prose runs off the edge. It is what "Reflow paragraphs" off should be |
| D | Text rows wrap, grid rows keep columns, safe joins, one scroller | **Recommended base** |
| E | Chat as the narrow view | Exact, already the phone's default. No dialogs, only with `can.messages` (OpenCode's source unknown), and desktop opens on Screen. A complement, not the fallback |
| F | Bounded fit on desktop: a font step down to a floor | Exact for a small gap. Owner's call (below) |

## The model (option D)

Every row is one of four kinds, told from the row alone:

| Kind | Told by | Drawn |
|---|---|---|
| blank | only spaces or a gutter glyph | an empty line; adds no width |
| rule | line glyphs only | a 1 px line at the panel's width; adds no width |
| grid | box drawing, block glyphs, 3 or more spaces between two words, a background change within the text, an inverse run | keeps its columns |
| text | anything else | wraps at the panel's width, under its text column (the hanging indent) |

- **Wrapping does not depend on joining.** A text row that joins nothing still wraps: a row cut with `…`, a row that
  fills the last column (a shell line), a row in the input area or the dialog. Today these are "not prose"
  (`reflow.ts:155-163`) or held (`reflow.ts:112`), so they keep their columns and sit in a strip.
- **Joining is a second, smaller question**: consecutive text rows that are one paragraph. The design's tests 1-6
  stay as they are, with one change.
- **A list marker is a prefix, like a mark.** `- `, `1.`, `☐` start a paragraph (row A may carry one, row B never), and
  the text column is after the marker. An item wraps under its own text and joins its continuation rows. This
  removes the item special case (`reflow.ts:41`, `:112`, `:147`, `:164`, `:181`) instead of adding a rule. It is what
  fixes the three `- **Links:** …` rows in the screenshot.
- **One scroller.** The block's viewport is the only thing that scrolls sideways, and only when a grid row is wider
  than the panel (a real table or box). Text, rule and blank rows are pinned to the viewport's width, so they do not
  move and do not widen the scroll. No strips.
- **Wrap lines** (the phone's default) still wraps grid rows too, as today, so a phone never scrolls sideways.
- **Reflow off** is the screen as the TUI drew it, with the same single scroller.

On the owner's screenshot this gives: the items wrap under their text, the rules are plain lines, the shown `❯` row
and the status rows wrap on their own, and there is no horizontal scrollbar at all.

Layout sketch for the worker (to verify in the component's browser tests, not a contract): `.screen-rows` stays
`width: max-content; min-width: 100%`; text, rule and blank rows get `position: sticky; left: 0` and the viewport's
width, from a container query unit on the viewport or from the width `measure()` already reads
(`ScreenView.svelte:255-260`).

What stays a guess: the joins. Their failure is now bounded. A missed join leaves a short line inside a paragraph. A
wrong join puts two rows on one line, and the tests are already strict about that (same indent, A reaches the edge,
same style).

## Scroll areas on the page

The page itself never scrolls: the shell is fixed at the viewport's height (`web/src/App.svelte:228-230`) and the
console clips (`web/src/pages/Agent.svelte:200-203`). That is right and stays. Everything that scrolls is nested
inside it. The count today:

| # | Scroll area | Where | Axis | Shows when |
|---|---|---|---|---|
| 1 | App sidebar | `App.svelte:183-186` (phone: the open menu, `:242`) | vertical | the nav is taller than the window |
| 2 | Screen viewport | `ScreenView.svelte:357` | both | vertical: nearly always. Horizontal: wrap off and not reflowed |
| 3 | Each strip | `ScreenView.svelte:397` | horizontal | reflowed with wrap off: one per run of rows wider than the panel (three in the screenshot) |
| 4 | Rail | `Agent.svelte:227` | vertical | its sections are taller than the body (lines, processes) |
| 5 | Prompt box | `PromptBox.svelte:66-68` | vertical | a draft longer than 5 lines |
| 6 | History pane | `Agent.svelte:221-223` | vertical | History tab |
| 7 | Each open job or brief text | `Prompt.svelte:32` (`max-height: 520px`) | vertical | History tab, one per open prompt over 520 px |
| 8 | Each unsent draft | `Agent.svelte:238-241` (`max-height: 20vh`) | vertical | History tab, a long draft |

AgentHeader, ControlSlot and AnswerPanel hold no scroll area (their `overflow: hidden` only cuts one-line text). The
⋯ menu, the agent picker and the link sheet are popups and are not counted.

So the Screen tab on desktop can show the Screen's vertical bar, N strip bars, the rail's bar right beside the
Screen's, and the prompt box's: three kinds of scroller inside one view. The History tab nests 7 and 8 inside 6, so
the wheel stops in a prompt's text halfway down the page.

**What the page keeps, per region:**

| Region | Keeps | Replaced |
|---|---|---|
| Shell | no scroll | — |
| Sidebar | its own vertical scroll (1), only when the nav overflows | — |
| Screen tab | the Screen's viewport (2): vertical always; horizontal only for a grid row wider than the panel with wrap off | the strips (3): gone with the model above. The rail's scroll (4): gone |
| History tab | the History pane (6), vertical | the scrolling inside prompts (7) and drafts (8) |
| Control slot | the prompt box's own text scroll past 5 lines (5): a text field's normal behaviour, and the slot must not grow over the Screen | — |

**What replaces the rest:**

- **Strips (3)**: the one-scroller model. The horizontal bar then shows only while a table or box wider than the
  panel is on the screen. With option F taken, herdr's 119 columns fit the desktop panel whole, so it shows only on
  hc (200 columns) and on a panel too narrow for the floor.
- **Rail (4)**: the rail is a short form and never scrolls. Bound its content instead: the facts card; the last 3
  lines, each clamped to 2 lines (`EventList.svelte:64` has the clamp); processes as a count with the first 2; the
  History link at the rail's foot, always in view. What does not fit is clipped, and History holds it all. The design
  already says the rail is the short form (`docs/ui/agent-control.md:132-133`); today's code shows 5 unclamped lines
  and every process (`Agent.svelte:176-189`).
- **Prompt texts (7)**: no `max-height` scroll. A long text folds with "Show all" (`web/src/ui/Folded.svelte`, the
  existing helper: a 420 px fold with a fade, no scroll) and the History pane scrolls. `<details>` already keeps old
  prompts closed.
- **Unsent drafts (8)**: drop the `max-height` and `overflow`; a draft is capped by the send limit, so it shows whole.

**Two small things on the scroller that stays:**

- **It should be quiet.** The bars in the screenshot are light and thick on the dark surface. A thin scrollbar in the
  terminal surface's own colours (`scrollbar-width: thin`, `scrollbar-color` from two `.term` tokens in `app.css`)
  makes the one remaining bar read as part of the block. Not checked: whether ui-sdk's scroll area draws bars of its
  own (`web/node_modules` is not installed in this checkout).
- **`cells` is measured from the block, not the viewport** (`ScreenView.svelte:255-260` reads `box.clientWidth`). With
  a classic scrollbar the vertical bar takes about 15 px, two cells, that the count does not see, so near the limit
  the screen is judged to fit and a horizontal bar appears for two cells. Measure the viewport's `clientWidth`.

After this the Screen tab has one scroller in the Screen, plus the sidebar's and the prompt box's when their own
content overflows; the History tab has one.

## Does it wait for T-1839

No. The base is needed on every outcome, because herdr has no resize path and hc and Rex need it while the resize is
off. The three facts that decide it are in the draft: all four kinds hard-break, no read takes a width, and a client
of its own size changes what the desktop shows.

What in the final findings would change the *later* step (A), not the base:

- **What the owner's real app shows** while a narrow client owns the pane. If the Rex app keeps its own size or
  letterboxes the block, A disturbs nothing on Rex and could become the phone's default there.
- **The push part.** The spec asks for "Push instead of poll" (latency, bytes per minute, what to decode); the draft
  has no such section and its answers table has no push column. The reopened "no PTY stream" decision
  (`docs/decisions.md:12-13`) waits on it. A sized viewer on hc and block ownership on Rex both need the same
  long-lived connection per watched pane as a push stream, so the two are one decision.
- **A resize during a running turn**, and a size that flips often.

## What to change

**Design doc** (`docs/ui/agent-control.md`):

- `:251-252` (wrap): say that the block has one horizontal scroll, and that wrapping is per row kind.
- `:316-322` (intro): text rows wrap, grid rows keep their columns; joins are a guess on top.
- `:335-356` (tests): test 1 keeps only what makes a row joinable. Test 2: a list marker is a prefix, A may carry
  one. Add the four-kind table above them.
- `:364-365` (never joined): drop "list items". Add the line that a row that never joins still wraps.
- `:384-387` ("When a row cannot join"): replace with the one-scroller text. The strip sentence goes.
- `:401-402` (cases): the dialog's rows wrap on their own; pi's list items are paragraphs with their marker.
- `:459` (components): reflow gives each row's kind.
- For the designer: whether "Wrap lines" and "Reflow paragraphs" (`:331-332`) fold into one control now that they
  overlap. Flagged, not needed for the fix.

**Tasks:**

1. **Design**: the section rewritten as above (designer or lead). Small.
2. **Web, one task**: `reflow.ts` gives a kind per row and treats a list marker as a prefix; `ScreenView.svelte`
   draws one scroller. Tests: `reflow.test.ts:201` and `:326` change (items are paragraphs; held rows never join but
   wrap); the strip assertions in `ScreenView.svelte.test.ts:362-386` and `:621-629` are replaced by "one scroller,
   no row wider than the panel unless it is a grid row". One new sample: a Claude answer with list items at 119
   columns (the owner's case). T-1839's `herdr-claude-answer-*` samples can serve once merged.
3. **Web, one small task, independent of 2**: the page's other scroll areas. The rail's bounded short form without
   scroll; `Prompt.svelte`'s text folded with `Folded` instead of scrolling; the unsent draft shown whole; the thin
   scrollbar on the terminal surface. Tests: one row per region that it has no scroll container of its own. Design
   doc: `:132-133` says what the rail holds at most and that it never scrolls; one line under "The console"
   (`:114`) that the Screen's viewport and the History pane are the only scroll areas of their tabs. The `cells` measure fix goes with
   task 2.
4. **Owner question** (F), then a small web task if yes.
5. **Backlog, after T-1839 merges and the push decision**: "Fit the pane to this panel" on hc and Rex, as an action
   the owner takes, restored on leaving.

**Deleted:** the strip (`Group`, `grouped`'s strip grouping, `.strip` and `.strip-rows`: `ScreenView.svelte:98-127`,
`:317`, `:369`, `:397-399`); the `item` field and its two special cases in `reflow.ts`; the strip tests; the design's
strip sentence; the rail's `overflow-y` (`Agent.svelte:227`); the `max-height` scrolls in `Prompt.svelte:32` and
`Agent.svelte:240`. Nothing in serve, the adapters or `sgr.ts` changes.

## Owner question (F)

"Fit-to-width scaling is out" (owner, `docs/decisions.md:17`) is in the way of a bounded desktop step: keep it
absolute, or relax it to "never below a floor"? On desktop the gap is small: the 760 px panel holds about 101 cells
at 12 px and herdr's pane is 119, so about 10.3 px shows the screen exactly as drawn. A floor of 10.5 px does not
quite reach that; 10 px does. hc's 200 columns never fit, and a phone never shrinks. My view: worth having with a
10 px floor on desktop only, after task 2, since task 2 is needed below the floor anyway.

## Trial defaults

- **Rests on**: "the Screen is styled and hides the TUI's input box" (`docs/decisions.md:22-26`) and "obor web
  carries no PTY stream" (`:12-13`, reopened). Option A needs a long-lived connection, so it rests on that reopening.
- **Not touched**: the owner's parts of the reflow decision (`:14-18`): a narrow Screen reflows, Chat stays the
  phone's reading view. Fit-to-width is touched only by the owner question above.
- **New, if taken, all trial defaults**: the four row kinds and the single scroller; a list marker as a paragraph's
  prefix; held rows (input area, dialog) wrap but never join; the 10 px floor if F is taken.

## Risks

- **Pinned rows inside ui-sdk's scroll viewport.** The sticky layout is untested here. If it fights the scroll area,
  the fallback is plain: text rows get the measured width in px.
- **A wrong join on a list.** A `- ` row followed by an unrelated row at its text column that passes tests 3-5.
  Diffs are the likely case; their rows usually differ in background or start with a marker. Bounded: one merged line.
- **Reading the probe early.** Its draft may change before review. The three deciding facts are each backed by its
  live rows (21-23 pass per terminal and kind, probe lines 206-214).
