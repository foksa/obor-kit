<script lang="ts" module>
  // Mark is a range of the screen's lines, [from, to), 0-based: the lines a dialog's choices came from.
  export type Mark = { from: number; to: number };

  // parts splits text around mark: the lines before it, the marked lines and the lines after it (null: no mark, or one
  // that holds no line of text).
  export function parts(text: string, mark: Mark | null): [string, string, string] | null {
    if (!mark) return null;
    const lines = text.split("\n");
    const from = Math.max(0, mark.from);
    const to = Math.min(lines.length, mark.to);
    if (from >= to) return null;
    return [lines.slice(0, from).join("\n"), lines.slice(from, to).join("\n"), lines.slice(to).join("\n")];
  }
</script>

<script lang="ts">
  // ScreenView is a screen's text in a monospace block that fills its parent's height (ui-sdk's scroll area,
  // stickToEnd). At the end it follows: a new screen replaces the text in place, and the same text changes nothing.
  // Scrolled up, it holds: new screens are counted, not shown, and the "Live ↓" chip (the scroll area's end button)
  // returns to the end and shows the newest; scrolling back to the end does too. Only the block's own viewport ever
  // scrolls. wrap breaks long lines (default: on a narrow screen only); without it they scroll sideways inside the
  // block. mark rules the lines a dialog's choices came from; stale marks the shown text as old, with why.
  import { untrack } from "svelte";
  import {
    createScrollAreaController, ScrollArea, ScrollAreaContent, ScrollAreaScrollToEnd, ScrollAreaViewport,
  } from "@ui-sdk/svelte/scroll-area";

  interface Props {
    text: string | null;
    label: string;
    stale?: string;
    empty?: string;
    wrap?: boolean;
    mark?: Mark | null;
  }

  let { text, label, stale = "", empty = "nothing read yet", wrap = undefined, mark = null }: Props = $props();

  const area = createScrollAreaController();
  // shown is the text on screen; newest the last text given, and held how many screens came since shown was taken
  // (the first text is shown as it is; take() follows the later ones)
  let newest = untrack(() => text);
  let shown = $state(newest);
  let held = $state(0);

  const following = () => area.isSticking() || area.isAtEnd();

  function take(t: string | null) {
    if (t === newest) return;
    newest = t;
    if (shown !== null && t !== null && !following()) {
      held++;
      return;
    }
    catchUp();
  }

  function catchUp() {
    shown = newest;
    held = 0;
  }

  $effect(() => {
    const t = text;
    untrack(() => take(t));
  });

  // the reader is back at the end (scrolled there, or the chip took them): the newest screen shows
  function scrolled() {
    if (held && following()) catchUp();
  }

  const split = $derived(shown === null ? null : parts(shown, mark));
</script>

<div class="screen" data-stale={stale ? "" : undefined} data-wrap={wrap === undefined ? undefined : String(wrap)}>
  <ScrollArea stickToEnd controller={area} class="screen-area">
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached by keyboard to scroll it) -->
    <ScrollAreaViewport class="screen-viewport" role="region" aria-label={label} tabindex={0} onscroll={scrolled}>
      <ScrollAreaContent>
        {#if shown === null}
          <p class="screen-empty">{empty}</p>
        {:else if split}
          <pre class="screen-text">{#if split[0]}<span class="screen-part">{split[0]}</span>{/if}<span class="screen-part screen-mark">{split[1]}</span>{#if split[2]}<span class="screen-part">{split[2]}</span>{/if}</pre>
        {:else}
          <pre class="screen-text">{shown}</pre>
        {/if}
      </ScrollAreaContent>
    </ScrollAreaViewport>
    <ScrollAreaScrollToEnd class="btn sm screen-end">Live ↓{held ? ` · ${held} ${held === 1 ? "update" : "updates"}` : ""}</ScrollAreaScrollToEnd>
    {#if stale}<p class="screen-stale" role="status"><span class="ld"></span><span>screen not read: {stale}</span></p>{/if}
  </ScrollArea>
</div>

<style>
  /* the block takes its parent's height; the chips sit over it, so nothing around it moves when they come and go */
  .screen { display: flex; flex-direction: column; height: 100%; min-width: 0; min-height: 0; }
  .screen :global(.screen-area) {
    position: relative; flex: 1 1 0; min-width: 0; min-height: 0; border: 1px solid var(--line); border-radius: 10px;
    background: var(--sunk); overflow: clip;
  }
  .screen[data-stale] :global(.screen-area) { border-color: color-mix(in srgb, var(--wait) 45%, var(--line)); }
  .screen :global(.screen-viewport) { width: 100%; height: 100%; overflow: auto; overscroll-behavior: contain; }
  .screen-text {
    margin: 0; padding: 10px 12px; font: 12px/1.5 var(--mono); color: var(--fg-2); white-space: pre; width: max-content;
    min-width: 100%;
  }
  .screen[data-wrap="true"] .screen-text { white-space: pre-wrap; overflow-wrap: anywhere; width: auto; }
  @media (max-width: 700px) {
    .screen-text { font-size: 11.5px; }
    .screen:not([data-wrap="false"]) .screen-text { white-space: pre-wrap; overflow-wrap: anywhere; width: auto; }
  }
  .screen-part { display: block; }
  .screen-mark {
    margin-inline-start: -8px; padding-inline-start: 6px; border-inline-start: 2px solid var(--wait);
    background: color-mix(in srgb, var(--wait) var(--tint), transparent);
  }
  .screen[data-stale] .screen-text { opacity: 0.6; }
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
