<script lang="ts">
  // ScreenView is a screen's text in a monospace block that follows its end (ui-sdk's scroll area, stickToEnd): new
  // lines stay in view until the reader scrolls up, and the end button brings them back. Long lines scroll inside the
  // block, never the page. stale marks the shown text as old, with why.
  import { ScrollArea, ScrollAreaContent, ScrollAreaScrollToEnd, ScrollAreaViewport } from "@ui-sdk/svelte/scroll-area";

  let { text, label, stale = "", empty = "nothing read yet" }:
    { text: string | null; label: string; stale?: string; empty?: string } = $props();
</script>

<div class="screen" data-stale={stale ? "" : undefined}>
  <ScrollArea stickToEnd class="screen-area">
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached by keyboard to scroll it) -->
    <ScrollAreaViewport class="screen-viewport" role="region" aria-label={label} tabindex={0}>
      <ScrollAreaContent>
        {#if text === null}<p class="screen-empty">{empty}</p>{:else}<pre class="screen-text">{text}</pre>{/if}
      </ScrollAreaContent>
    </ScrollAreaViewport>
    <ScrollAreaScrollToEnd class="btn sm screen-end">to the end ↓</ScrollAreaScrollToEnd>
  </ScrollArea>
  {#if stale}<p class="screen-stale" role="status"><span class="ld"></span><span>stale: {stale}</span></p>{/if}
</div>

<style>
  .screen { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .screen :global(.screen-area) {
    position: relative; min-width: 0; height: var(--screen-height, 420px); border: 1px solid var(--line);
    border-radius: 10px; background: var(--sunk); overflow: hidden;
  }
  .screen[data-stale] :global(.screen-area) { border-color: color-mix(in srgb, var(--wait) 45%, var(--line)); }
  .screen :global(.screen-viewport) { width: 100%; height: 100%; overflow: auto; overscroll-behavior: contain; }
  .screen-text {
    margin: 0; padding: 10px 12px; font: 12px/1.5 var(--mono); color: var(--fg-2); white-space: pre; width: max-content;
    min-width: 100%;
  }
  .screen[data-stale] .screen-text { opacity: 0.6; }
  .screen-empty { margin: 0; padding: 10px 12px; color: var(--muted); font-size: 13px; }
  .screen :global(.screen-end) { position: absolute; right: 10px; bottom: 10px; display: none; }
  .screen :global(.screen-end[data-visible]) { display: inline-flex; }
  .screen-stale { display: flex; align-items: center; gap: 6px; margin: 0; font-size: 12px; color: var(--wait); overflow-wrap: anywhere; }
  .ld { width: 7px; height: 7px; border-radius: 50%; background: var(--wait); flex: none; }
</style>
