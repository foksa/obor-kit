<script lang="ts">
  // ScreenView is a screen drawn as the terminal draws it: its rows of styled runs (sgr.ts) on the terminal surface,
  // dark in both themes (.term), in a block that fills its parent's height (ui-sdk's scroll area). A text read takes
  // the same path as rows of plain runs. Rows are keyed by their content, so a new screen replaces only the rows that
  // changed and the same screen changes nothing. It follows the end (follow.ts): only the reader's own scroll up holds
  // it, never a scroll the layout causes; held, new screens are counted, not shown, and the "Live ↓" chip returns to
  // the end and shows the newest; the view back within a row of its end (scrolled there, or the held screen shrinking
  // under it) does too. Only the block's own viewport ever scrolls. A row's trailing
  // background paints it to the block's edge; a row of line glyphs is a 1 px rule; wrap breaks long rows (default: on a
  // narrow screen only), without it they scroll sideways inside the block. While `blocked`, the dialog mark rules the
  // rows of the drawn screen its dialog came from (markOf of that screen's own rows: a held screen keeps its own) in
  // the left gutter; stale marks the shown screen as old, with why. A link run (sgr.ts: http and https only)
  // is a link: on desktop a click opens a new tab, its URL the title; on a phone a tap opens LinkSheet and outlines the
  // run while it is open. Neither scrolls the block, so a tap while scrolled up keeps the hold. On a block that holds
  // fewer cells than the screen's widest row, with reflow on, each row is drawn by its kind (reflow.ts): text rows as
  // paragraphs (the rows the TUI broke at its width joined) with a hanging indent at their text column, wrapping at the
  // viewport's width; rules and blank rows at the viewport's width; grid rows keep their columns. Text, rule and blank
  // rows are pinned to the viewport, so the viewport is the one scroller and scrolls sideways only for a grid row wider
  // than it (wrap off). The input area's (chrome) and the marked dialog's rows never join. The input area is hidden
  // behind a foot bar (quoting a draft typed in the terminal)
  // until `show` (the bar's Show, bound to the ⋯ menu's switch) or while `blocked` (at a dialog, shown by the rule). Shown
  // by choice, the same bar stays under the screen ("its input box · shown") with Hide, which sets `show` off; while
  // `blocked` there is no bar. While held, a screen
  // whose drawn rows are unchanged (a status row ticking under the bar) is not counted, and a screen that changes only
  // its input area is shown at once. `copy` is bound out: the screen on view as it is drawn, as text (the ⋯ menu's Copy
  // screen).
  import { untrack } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import { followEnd, type Follow } from "../lib/follow";
  import type { Kind } from "../lib/reflow";
  import {
    copyText, heldRows, hiddenFrom, items, keyed, linkText, markOf, reflows, ruleColour, same, sameDrawing, screenRows, textOf,
    type Screen,
  } from "../lib/screen";
  import type { Row } from "../lib/sgr";
  import LinkSheet, { type Tapped } from "./LinkSheet.svelte";
  import { ScrollArea, ScrollAreaContent, ScrollAreaViewport } from "@ui-sdk/svelte/scroll-area";

  interface Props {
    screen: Screen | null;
    label: string;
    stale?: string;
    empty?: string;
    wrap?: boolean;
    reflow?: boolean;
    show?: boolean;
    blocked?: boolean;
    copy?: (() => string) | null;
  }

  let {
    screen, label, stale = "", empty = "nothing read yet", wrap = undefined, reflow = true,
    show = $bindable(false), blocked = false, copy = $bindable(null),
  }: Props = $props();

  // shown is the screen on view; newest the last screen given, and held how many screens came since shown was taken
  // (the first screen is shown as it is; take() follows the later ones); away is whether the reader scrolled away
  let newest = untrack(() => screen);
  let shown = $state.raw(newest);
  let held = $state(0);
  let away = $state(false);
  let follow: Follow | null = null;

  // drawnOf is what a screen would draw now, to compare: its rows above the hidden input area
  function drawnOf(s: Screen): string {
    const rs = screenRows(s);
    const from = hiddenFrom(s, show, blocked);
    return JSON.stringify(from === null ? rs : rs.slice(0, from));
  }

  // take follows a screen event. Held, a screen that differs from the shown one only in its input area (chrome come,
  // gone or moved) is shown at once and nothing is pending; one that differs from the last given only there, or only
  // in the hidden rows, is not counted.
  function take(s: Screen | null) {
    if (same(s, newest)) return;
    const prev = newest;
    newest = s;
    follow?.check();
    if (shown !== null && s !== null && away) {
      if (sameDrawing(shown, s)) {
        shown = s;
        held = 0;
        return;
      }
      if (prev === null || (!sameDrawing(prev, s) && drawnOf(prev) !== drawnOf(s))) held++;
      return;
    }
    catchUp();
  }

  function catchUp() {
    if (!same(shown, newest)) shown = newest;
    held = 0;
  }

  $effect(() => {
    const s = screen;
    untrack(() => take(s));
  });

  // the view follows its end while the reader has not scrolled away; back at the end (scrolled there, the held screen
  // shrinking under it, or the chip) the newest screen shows. One row is the screen font's line (the probe's height).
  $effect(() => {
    const vp = box && viewport();
    if (!vp) return;
    const f = followEnd(vp, () => probe?.getBoundingClientRect().height || 18, (a) => {
      away = a;
      if (!a) catchUp();
    });
    follow = f;
    return () => {
      f.stop();
      follow = null;
    };
  });

  // cut is the first hidden row (null: every row is drawn); the rows from it on give way to the foot bar
  const cut = $derived(hiddenFrom(shown, show, blocked));
  const shownRows = $derived(shown === null ? null : screenRows(shown));
  const drawn = $derived(shownRows === null ? null : keyed(shownRows).slice(0, cut ?? undefined));
  // the dialog's rows of the shown screen (at a dialog nothing is hidden, so they are drawn rows)
  const mark = $derived(shownRows === null ? null : markOf(shownRows, blocked));
  const marked = (i: number) => !!mark && i >= mark.from && i < mark.to;

  // view is the viewport's width in px without its scrollbar, cells how many of the screen font's cells a line of it
  // holds (0: not measured, as before a layout)
  let view = $state(0);
  let cells = $state(0);
  let box: HTMLElement | undefined = $state();
  let probe: HTMLElement | undefined = $state();
  const viewport = () => box?.querySelector<HTMLElement>("[data-slot='scroll-area-viewport']") ?? null;
  function measure() {
    const vp = viewport();
    if (!vp || !probe) return;
    const cell = probe.getBoundingClientRect().width / 10;
    const gutter = parseFloat(getComputedStyle(probe).getPropertyValue("--term-gutter")) || 0; // .term's, inside the block
    view = vp.clientWidth;
    cells = cell > 0 ? Math.floor((view - 2 * gutter) / cell) : 0;
  }
  $effect(() => {
    const vp = box && viewport();
    if (!vp) return;
    void phone.current; // the phone's font is smaller
    measure();
    const seen = new ResizeObserver(measure);
    seen.observe(vp);
    return () => seen.disconnect();
  });
  // kept is the rows that never join: the input area and the marked dialog; reflowed the screen drawn by row kind, while
  // reflow is on and the viewport holds fewer cells than the screen's widest row (null: by row). The whole screen is
  // reflowed (its width is the TUI's, the input area's rules included) and the hidden rows dropped after.
  const kept = $derived(heldRows(shown, mark));
  const reflowed = $derived(
    shownRows !== null && reflows(shownRows, reflow, cells) ? items(shownRows, kept).filter((it) => cut === null || it.i < cut) : null,
  );
  // after each drawn screen (and each change of how it is drawn): follow the end, or end a hold that landed there
  $effect(() => {
    void drawn;
    void reflowed;
    void view;
    untrack(() => follow?.check());
  });

  // copy (bound out, null once the view is gone) is the shown screen as this view draws it, as text: the held one while
  // scrolled up, with its input area hidden or shown, reflowed at the viewport's width, the dialog's rows never joined
  $effect(() => {
    copy = () => (shown === null ? "" : copyText(shown, { show, blocked, reflow, cells }));
    return () => (copy = null);
  });

  // the design's phone breakpoint (App.svelte's narrow)
  const phone = new MediaQuery("max-width: 700px");
  // tapped is the link the sheet shows, with the row (by key) and run it came from
  let tapped: { key: string; j: number; link: Tapped } | null = $state(null);

  function tap(e: MouseEvent, key: string, row: Row, j: number) {
    const link = row.runs[j].link;
    if (!phone.current || !link) return;
    e.preventDefault();
    tapped = { key, j, link: { text: linkText(row, j), href: link.href, terminal: link.terminal } };
  }
  const isTapped = (key: string, j: number) => !!tapped && tapped.key === key && tapped.j === j;
</script>

{#snippet runsOf(key: string, row: Row)}{#each row.runs as run, j (j)}{#if run.link}<a
  href={run.link.href} target="_blank" rel="noopener noreferrer" title={run.link.href}
  style:color={run.fg} style:background-color={run.bg} class:b={run.bold} class:i={run.italic}
  data-tapped={isTapped(key, j) ? "" : undefined} onclick={(e) => tap(e, key, row, j)}>{run.text}</a
  >{:else}<span style:color={run.fg} style:background-color={run.bg} class:b={run.bold} class:i={run.italic}
  class:u={run.underline}>{run.text}</span>{/if}{/each}{/snippet}
{#snippet line(key: string, row: Row, i: number, kind?: Kind)}<div class="row" data-kind={kind} data-painted={row.painted ? "" : undefined}
  data-rule={row.rule ? "" : undefined} data-mark={marked(i) ? "" : undefined} style:background-color={row.painted}
  style:--rule={row.rule ? ruleColour(row) : undefined}
>{#if row.rule}<span class="rule-text">{textOf(row)}</span>{:else}{@render runsOf(key, row)}{/if}</div>{/snippet}

<div class="screen" bind:this={box} data-stale={stale ? "" : undefined} data-wrap={wrap === undefined ? undefined : String(wrap)}
  data-reflow={reflowed ? "" : undefined}>
  <ScrollArea class="screen-area term">
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached by keyboard to scroll it) -->
    <ScrollAreaViewport class="screen-viewport" role="region" aria-label={label} tabindex={0}>
      <ScrollAreaContent class="screen-content">
        <span class="cell-probe" aria-hidden="true" bind:this={probe}>0000000000</span>
        {#if drawn === null}
          <p class="screen-empty">{empty}</p>
        {:else if reflowed}
          <div class="screen-rows" style:--view={view ? `${view}px` : undefined}>
            {#each reflowed as { key, row, i, kind, para } (key)}{#if para}<div class="row para" data-kind="text"
              data-painted={row.painted ? "" : undefined} data-mark={marked(i) ? "" : undefined} style:background-color={row.painted}
              style:--col="{para.column}ch">{@render runsOf(key, row)}</div
            >{:else}{@render line(key, row, i, kind)}{/if}{/each}
          </div>
        {:else}
          <div class="screen-rows">
            {#each drawn as { key, row }, i (key)}{@render line(key, row, i)}{/each}
          </div>
        {/if}
      </ScrollAreaContent>
    </ScrollAreaViewport>
    <Button class="btn sm screen-end" data-visible={away ? "" : undefined} inert={!away} onclick={() => follow?.toEnd()}
      >Live ↓{held ? ` · ${held} ${held === 1 ? "update" : "updates"}` : ""}</Button>
    {#if stale}<p class="screen-stale" role="status"><span class="ld"></span><span>screen not read: {stale}</span></p>{/if}
  </ScrollArea>
  {#if shown?.chrome && !blocked}
    <div class="foot term" data-draft={cut !== null && shown.chrome.draft ? "" : undefined} data-shown={cut === null ? "" : undefined}>
      {#if cut === null}<p class="foot-text">its input box · shown</p>
      {:else if shown.chrome.draft}<p class="foot-text">its input box: “<span class="draft">{shown.chrome.draft}</span>” ·</p>
      {:else}<p class="foot-text">its input box and status rows · hidden</p>{/if}
      <Button class="btn sm ghost foot-show" onclick={() => (show = cut === null ? false : true)}>{cut === null ? "Hide" : "Show"}</Button>
    </div>
  {/if}
</div>
<LinkSheet link={tapped?.link ?? null} onclose={() => (tapped = null)} />

<style>
  /* the block takes its parent's height; the chips sit over it, so nothing around it moves when they come and go. Its
     border is the page's --line; inside it the terminal surface (.term) holds the dark tokens in both themes */
  .screen {
    display: flex; flex-direction: column; height: 100%; min-width: 0; min-height: 0; border: 1px solid var(--line);
    border-radius: 10px; overflow: clip;
  }
  .screen[data-stale] { border-color: color-mix(in srgb, var(--wait) 45%, var(--line)); }
  .screen :global(.screen-area) {
    position: relative; flex: 1 1 0; min-width: 0; min-height: 0; background: var(--term-bg); overflow: clip;
  }
  /* the outer border owns the edge: ui-sdk's root keeps no border or radius of its own inside it, and its content no
     inset, so a row reaches the surface's edge */
  .screen :global(.screen-area[data-slot="scroll-area"]) { border: 0; border-radius: 0; }
  .screen :global(.screen-content[data-slot="scroll-area-content"]) { padding: 0; }
  /* no scroll anchoring: a row a redraw moves never scrolls the viewport (follow.ts) */
  .screen :global(.screen-viewport) {
    width: 100%; height: 100%; overflow: auto; overscroll-behavior: contain; overflow-anchor: none;
  }
  /* rows reach both edges, their gutter (--term-gutter) inside them, so a painted row fills it; the dialog mark sits in
     the left one */
  .screen-rows {
    padding: 10px 0; font: 12px/1.5 var(--mono); color: var(--term-fg); white-space: pre; width: max-content;
    min-width: 100%;
  }
  .row { position: relative; min-height: 1.5em; padding: 0 var(--term-gutter); }
  .screen[data-wrap="true"] .screen-rows { white-space: pre-wrap; overflow-wrap: anywhere; width: auto; }
  @media (max-width: 700px) {
    .screen-rows, .cell-probe { font-size: 11.5px; }
    .screen:not([data-wrap="false"]) .screen-rows { white-space: pre-wrap; overflow-wrap: anywhere; width: auto; }
  }
  .b { font-weight: 600; }
  .i { font-style: italic; }
  .u { text-decoration: underline 1px; text-underline-offset: 2px; }
  /* a link: underlined in its run's own colour, a printed URL with none in --term-link; visited looks the same */
  .row a { color: var(--term-link); text-decoration: underline 1px; text-underline-offset: 2px; cursor: pointer; }
  .row a:hover { text-decoration-thickness: 2px; }
  .row a[data-tapped] { outline: 2px solid var(--accent); outline-offset: 1px; border-radius: 2px; }
  /* a row of line glyphs: one 1 px rule in their colour across the block, its text kept (copied, not seen) */
  .row[data-rule] { height: 1.5em; overflow: hidden; white-space: pre; }
  .rule-text { color: transparent; }
  .row[data-rule]::after {
    content: ""; position: absolute; left: var(--term-gutter); right: var(--term-gutter); top: 50%; height: 1px; background: var(--rule, var(--term-fg));
  }
  /* the dialog mark: a 2 px rule in the gutter; the tint only where the row has no painted background */
  .row[data-mark]::before {
    content: ""; position: absolute; top: 0; bottom: 0; left: 2px; width: 2px; background: var(--wait);
  }
  .row[data-mark]:not([data-painted]) { background: color-mix(in srgb, var(--wait) var(--tint), transparent); }
  /* reflowed, one scroller: a text, rule or blank row is pinned to the viewport's width (--view, measured), so it
     neither moves nor widens the scroll; a grid row keeps its columns and is the only row that scrolls sideways (wrap
     off). A paragraph wraps at its spaces with a hanging indent at its text column (--col, in cells), breaking a word
     only when it is longer than the line */
  .screen[data-reflow] .row:not([data-kind="grid"]) { position: sticky; left: 0; box-sizing: border-box; width: var(--view, 100%); }
  .row.para {
    white-space: pre-wrap; overflow-wrap: break-word; padding-left: calc(var(--term-gutter) + var(--col));
    text-indent: calc(-1 * var(--col));
  }
  /* one cell of the screen's font, measured: how many cells a line of the block holds */
  .cell-probe { position: absolute; visibility: hidden; white-space: pre; font: 12px/1.5 var(--mono); pointer-events: none; }
  .screen[data-stale] .screen-rows { opacity: 0.6; }
  .screen-empty { margin: 0; padding: 10px 12px; color: var(--muted); font-size: 13px; }
  .screen :global(.screen-end) { position: absolute; right: 10px; bottom: 10px; display: none; }
  .screen :global(.screen-end[data-visible]) { display: inline-flex; }
  .screen-stale {
    position: absolute; top: 8px; right: 10px; max-width: calc(100% - 20px); display: flex; align-items: center; gap: 6px;
    margin: 0; padding: 2px 8px; border-radius: 999px; font-size: 12px; color: var(--wait); background: var(--surface);
    border: 1px solid color-mix(in srgb, var(--wait) 45%, var(--line)); overflow-wrap: anywhere;
  }
  .ld { width: 7px; height: 7px; border-radius: 50%; background: var(--wait); flex: none; }
  /* the input area's bar, hidden or shown: a 28 px bar at the block's foot under a dashed hairline, on the terminal surface;
     a draft is quoted on one line, cut with an ellipsis inside its quotes */
  .foot {
    display: flex; align-items: center; gap: 8px; flex: none; height: 28px; padding: 0 4px 0 var(--term-gutter);
    background: var(--term-bg); border-top: 1px dashed var(--line-strong); font-size: 12px;
  }
  .foot-text { display: flex; min-width: 0; margin: 0; white-space: nowrap; color: var(--faint); }
  .foot[data-draft] .foot-text { color: var(--fg-2); }
  .draft { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .foot :global(.foot-show) { flex: none; }
</style>
