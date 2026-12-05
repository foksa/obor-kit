<script lang="ts" module>
  import { rows, type Row, type ScreenFormat } from "../lib/sgr";
  import { reflow as paragraphs, screenWidth, type Kind, type Paragraph, type Range } from "../lib/reflow";
  import { dialogChoices } from "../lib/dialog";
  import type { ScreenText } from "../client/types";

  // Screen is what the view draws: a screen event's text, and its styled form with that form's format (ansi, vt or
  // text; a text read has no styled form), and the TUI's input area when its kind's rule found it.
  export type Screen = Pick<ScreenText, "text" | "styled" | "format" | "chrome">;

  // The ⋯ menu's "Reflow paragraphs" is on unless this browser kept it off (every access may throw: then it is on, and
  // a choice lasts this page only).
  const REFLOW_KEY = "obor-reflow";
  export function reflowSaved(): boolean {
    try { return localStorage.getItem(REFLOW_KEY) !== "off"; } catch { return true; }
  }
  export function saveReflow(on: boolean) {
    try { localStorage.setItem(REFLOW_KEY, on ? "on" : "off"); } catch { /* kept for this page only */ }
  }

  // screenRows is the one drawing path: a styled read's rows from its styled form, any other's from its text.
  export function screenRows(s: Screen): Row[] {
    const format = s.format === "ansi" || s.format === "vt" ? (s.format as ScreenFormat) : "text";
    return format !== "text" && s.styled ? rows(s.styled, format) : rows(s.text, "text");
  }

  // screenLine is the agent's facts line on how its screen is read ("": no screen read yet).
  export function screenLine(s: Screen | null): string {
    if (!s) return "";
    return (s.format === "ansi" || s.format === "vt") && s.styled ? "Screen: styled" : "Screen: text (hc gives no colours)";
  }

  // hiddenFrom is the first row the view hides: the input area's top while the screen has one, it is not shown and the
  // agent is not at a dialog (null: nothing is hidden).
  export function hiddenFrom(s: Screen | null, show: boolean, blocked: boolean): number | null {
    return s?.chrome && !show && !blocked ? s.chrome.from : null;
  }

  // shownText is the screen's text by row: every row, or the rows above its hidden input area.
  function shownText(s: Screen, show: boolean, blocked: boolean): string {
    const from = hiddenFrom(s, show, blocked);
    return from === null ? s.text : s.text.split("\n").slice(0, from).join("\n");
  }

  // markOf is the rows of a screen the dialog mark rules, [from, to) of rs, the screen's own rows: its dialog's range
  // while the agent is blocked (null: not blocked, or no dialog read from rs). Each screen's mark is its own rows'.
  const markOf = (rs: Row[], blocked: boolean): Range | null => (blocked ? dialogChoices(rs)?.range ?? null : null);

  // heldRows is the rows that never join when the screen reflows: its input area and the marked dialog.
  const heldRows = (s: Screen | null, mark: Range | null): Range[] => [s?.chrome, mark].filter((r): r is Range => !!r);

  // reflows is whether the rows are drawn reflowed: reflow on, and the block (cells wide; 0: not measured) narrower
  // than the screen's widest row.
  const reflows = (rs: Row[], on: boolean, cells: number) => on && cells > 0 && cells < screenWidth(rs);

  // Drawn is how the view draws a screen: the input area shown or not, at a dialog (its dialog marked), the reflow
  // switch and the block's width in cells (0: not measured).
  export type Drawn = { show: boolean; blocked: boolean; reflow: boolean; cells: number };

  // copyText is the screen as the view draws it, as text (the ⋯ menu's Copy screen): reflowed, a paragraph of rows that
  // joined is one line (its prefix once, its rows' text joined as drawn) and every other row is its row; otherwise the
  // rows. The hidden input area's rows are left out.
  export function copyText(s: Screen, d: Drawn): string {
    const rs = screenRows(s);
    if (!reflows(rs, d.reflow, d.cells)) return shownText(s, d.show, d.blocked);
    const to = hiddenFrom(s, d.show, d.blocked) ?? rs.length;
    const lines = s.text.split("\n");
    const out: string[] = [];
    for (const b of paragraphs(rs, heldRows(s, markOf(rs, d.blocked)))) {
      if (!("paragraph" in b)) {
        if (b.at >= to) break;
        out.push(lines[b.at] ?? textOf(rs[b.at]));
        continue;
      }
      const p = b.paragraph;
      if (p.from >= to) break;
      const joined = [...p.prefix, ...p.runs].map((run) => run.text).join("");
      out.push(p.to - p.from > 1 ? joined : (lines[p.from] ?? joined));
    }
    return out.join("\n");
  }

  const sameDrawing = (a: Screen, b: Screen) => a.text === b.text && a.styled === b.styled && a.format === b.format;
  const sameChrome = (a: Screen["chrome"], b: Screen["chrome"]) =>
    a === b || (!!a && !!b && a.from === b.from && a.to === b.to && a.draft === b.draft);
  const same = (a: Screen | null, b: Screen | null) =>
    a === b || (!!a && !!b && sameDrawing(a, b) && sameChrome(a.chrome, b.chrome));

  // keyed gives each row a key from its content (and its place among equal rows): a repaint keeps every unchanged
  // row's element and replaces only the rows that changed.
  function keyed(rs: Row[]): { key: string; row: Row }[] {
    const seen = new Map<string, number>();
    return rs.map((row) => {
      const sig = JSON.stringify(row);
      const n = seen.get(sig) ?? 0;
      seen.set(sig, n + 1);
      return { key: `${n}:${sig}`, row };
    });
  }

  // Item is one drawn element of a reflowed screen: a paragraph of text rows (its prefix and text as one row of runs)
  // starting at row i, or row i of another kind as the TUI drew it.
  type Item = { key: string; row: Row; i: number; kind: Kind; para?: Paragraph };

  // items is a screen reflowed: paragraphs keyed by their content, rows by keyed's keys (an unchanged row keeps its
  // element), the input area's and the dialog's rows never joined.
  function items(rs: Row[], held: Range[]): Item[] {
    const keys = keyed(rs);
    const seen = new Map<string, number>();
    return paragraphs(rs, held).map((b) => {
      if (!("paragraph" in b)) return { ...keys[b.at], i: b.at, kind: b.kind };
      const p = b.paragraph;
      const sig = JSON.stringify(p);
      const n = seen.get(sig) ?? 0;
      seen.set(sig, n + 1);
      const row: Row = p.painted ? { runs: [...p.prefix, ...p.runs], painted: p.painted, rule: false } : { runs: [...p.prefix, ...p.runs], rule: false };
      return { key: `p${n}:${sig}`, row, i: p.from, kind: "text", para: p };
    });
  }

  // ruleColour is a rule row's colour: its glyphs' foreground (undefined: the surface's).
  const ruleColour = (r: Row) => r.runs.find((run) => run.fg && run.text.trim())?.fg;
  function textOf(r: Row): string {
    return r.runs.map((run) => run.text).join("");
  }

  // linkText is the text a link has in its row: run j and the runs beside it that carry the same link.
  function linkText(r: Row, j: number): string {
    const l = r.runs[j].link;
    const sameLink = (k: number) => {
      const o = r.runs[k]?.link;
      return !!l && !!o && o.href === l.href && o.terminal === l.terminal && o.id === l.id;
    };
    let from = j;
    let to = j;
    while (sameLink(from - 1)) from--;
    while (sameLink(to + 1)) to++;
    return r.runs.slice(from, to + 1).map((run) => run.text).join("");
  }
</script>

<script lang="ts">
  // ScreenView is a screen drawn as the terminal draws it: its rows of styled runs (sgr.ts) on the terminal surface,
  // dark in both themes (.term), in a block that fills its parent's height (ui-sdk's scroll area, stickToEnd). A text
  // read takes the same path as rows of plain runs. Rows are keyed by their content, so a new screen replaces only the
  // rows that changed and the same screen changes nothing. At the end it follows; scrolled up, it holds: new screens
  // are counted, not shown, and the "Live ↓" chip (the scroll area's end button) returns to the end and shows the
  // newest; scrolling back to the end does too. Only the block's own viewport ever scrolls. A row's trailing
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
  // until `show` (the bar's Show, bound to the ⋯ menu's switch) or while `blocked` (at a dialog); while held, a screen
  // whose drawn rows are unchanged (a status row ticking under the bar) is not counted, and a screen that changes only
  // its input area is shown at once. `copy` is bound out: the screen on view as it is drawn, as text (the ⋯ menu's Copy
  // screen).
  import { untrack } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import LinkSheet, { type Tapped } from "./LinkSheet.svelte";
  import {
    createScrollAreaController, ScrollArea, ScrollAreaContent, ScrollAreaScrollToEnd, ScrollAreaViewport,
  } from "@ui-sdk/svelte/scroll-area";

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

  const area = createScrollAreaController();
  // shown is the screen on view; newest the last screen given, and held how many screens came since shown was taken
  // (the first screen is shown as it is; take() follows the later ones)
  let newest = untrack(() => screen);
  let shown = $state.raw(newest);
  let held = $state(0);

  const following = () => area.isSticking() || area.isAtEnd();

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
    if (shown !== null && s !== null && !following()) {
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

  // the reader is back at the end (scrolled there, or the chip took them): the newest screen shows
  function scrolled() {
    if (held && following()) catchUp();
  }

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
  <ScrollArea stickToEnd controller={area} class="screen-area term">
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached by keyboard to scroll it) -->
    <ScrollAreaViewport class="screen-viewport" role="region" aria-label={label} tabindex={0} onscroll={scrolled}>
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
    <ScrollAreaScrollToEnd class="btn sm screen-end">Live ↓{held ? ` · ${held} ${held === 1 ? "update" : "updates"}` : ""}</ScrollAreaScrollToEnd>
    {#if stale}<p class="screen-stale" role="status"><span class="ld"></span><span>screen not read: {stale}</span></p>{/if}
  </ScrollArea>
  {#if cut !== null && shown?.chrome}
    <div class="foot term" data-draft={shown.chrome.draft ? "" : undefined}>
      {#if shown.chrome.draft}<p class="foot-text">its input box: “<span class="draft">{shown.chrome.draft}</span>” ·</p>
      {:else}<p class="foot-text">its input box and status rows · hidden</p>{/if}
      <Button class="btn sm ghost foot-show" onclick={() => (show = true)}>Show</Button>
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
  .screen :global(.screen-viewport) { width: 100%; height: 100%; overflow: auto; overscroll-behavior: contain; }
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
  /* the hidden input area's place: a 28 px bar at the block's foot under a dashed hairline, on the terminal surface;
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
