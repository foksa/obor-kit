<script lang="ts" module>
  import { rows, type Row, type ScreenFormat } from "../lib/sgr";
  import type { ScreenText } from "../client/types";

  // Mark is a range of the screen's rows, [from, to), 0-based: the rows a dialog's choices came from.
  export type Mark = { from: number; to: number };

  // Screen is what the view draws: a screen event's text, and its styled form with that form's format (ansi, vt or
  // text; a text read has no styled form).
  export type Screen = Pick<ScreenText, "text" | "styled" | "format">;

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

  const same = (a: Screen | null, b: Screen | null) =>
    a === b || (!!a && !!b && a.text === b.text && a.styled === b.styled && a.format === b.format);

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

  // ruleColour is a rule row's colour: its glyphs' foreground (undefined: the surface's).
  const ruleColour = (r: Row) => r.runs.find((run) => run.fg && run.text.trim())?.fg;
  const textOf = (r: Row) => r.runs.map((run) => run.text).join("");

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
  // narrow screen only), without it they scroll sideways inside the block. mark rules the rows a dialog's choices came
  // from in the left gutter; stale marks the shown screen as old, with why. A link run (sgr.ts: http and https only)
  // is a link: on desktop a click opens a new tab, its URL the title; on a phone a tap opens LinkSheet and outlines the
  // run while it is open. Neither scrolls the block, so a tap while scrolled up keeps the hold.
  import { untrack } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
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
    mark?: Mark | null;
  }

  let { screen, label, stale = "", empty = "nothing read yet", wrap = undefined, mark = null }: Props = $props();

  const area = createScrollAreaController();
  // shown is the screen on view; newest the last screen given, and held how many screens came since shown was taken
  // (the first screen is shown as it is; take() follows the later ones)
  let newest = untrack(() => screen);
  let shown = $state.raw(newest);
  let held = $state(0);

  const following = () => area.isSticking() || area.isAtEnd();

  function take(s: Screen | null) {
    if (same(s, newest)) return;
    newest = s;
    if (shown !== null && s !== null && !following()) {
      held++;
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

  const drawn = $derived(shown === null ? null : keyed(screenRows(shown)));
  const marked = (i: number) => !!mark && i >= mark.from && i < mark.to;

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

<div class="screen" data-stale={stale ? "" : undefined} data-wrap={wrap === undefined ? undefined : String(wrap)}>
  <ScrollArea stickToEnd controller={area} class="screen-area term">
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached by keyboard to scroll it) -->
    <ScrollAreaViewport class="screen-viewport" role="region" aria-label={label} tabindex={0} onscroll={scrolled}>
      <ScrollAreaContent class="screen-content">
        {#if drawn === null}
          <p class="screen-empty">{empty}</p>
        {:else}
          <div class="screen-rows">
            {#each drawn as { key, row }, i (key)}
              <div class="row" data-painted={row.painted ? "" : undefined} data-rule={row.rule ? "" : undefined}
                data-mark={marked(i) ? "" : undefined} style:background-color={row.painted}
                style:--rule={row.rule ? ruleColour(row) : undefined}
              >{#if row.rule}<span class="rule-text">{textOf(row)}</span>{:else}{#each row.runs as run, j (j)}{#if run.link}<a
                href={run.link.href} target="_blank" rel="noopener noreferrer" title={run.link.href}
                style:color={run.fg} style:background-color={run.bg} class:b={run.bold} class:i={run.italic}
                data-tapped={isTapped(key, j) ? "" : undefined} onclick={(e) => tap(e, key, row, j)}>{run.text}</a
                >{:else}<span style:color={run.fg} style:background-color={run.bg} class:b={run.bold} class:i={run.italic}
                class:u={run.underline}>{run.text}</span>{/if}{/each}{/if}</div>
            {/each}
          </div>
        {/if}
      </ScrollAreaContent>
    </ScrollAreaViewport>
    <ScrollAreaScrollToEnd class="btn sm screen-end">Live ↓{held ? ` · ${held} ${held === 1 ? "update" : "updates"}` : ""}</ScrollAreaScrollToEnd>
    {#if stale}<p class="screen-stale" role="status"><span class="ld"></span><span>screen not read: {stale}</span></p>{/if}
  </ScrollArea>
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
    .screen-rows { font-size: 11.5px; }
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
</style>
