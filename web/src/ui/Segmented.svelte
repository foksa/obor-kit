<script lang="ts">
  // Segmented is a choice of a few options as a row of buttons: ui-sdk's segmented control (a radio group, one tab
  // stop, arrow keys move and check).
  import {
    SegmentedControl,
    SegmentedControlIndicator,
    SegmentedControlItem,
  } from "@ui-sdk/svelte/segmented-control";

  let { options, value = $bindable(), label, disabled = false, compact = false, onchange = undefined }:
    { options: (string | [string, string])[]; value: string; label: string; disabled?: boolean; compact?: boolean;
      onchange?: (v: string) => void } = $props();
  const opts = $derived(options.map((o) => (Array.isArray(o) ? o : [o, o])));

  function change(next: string | null) {
    if (next === null) return;
    value = next;
    onchange?.(next);
  }
</script>

<SegmentedControl class={compact ? "ui-seg compact" : "ui-seg"} aria-label={label} {value} {disabled}
  onValueChange={change}>
  <SegmentedControlIndicator class="ui-seg-ind" />
  {#each opts as [v, text] (v)}
    <SegmentedControlItem class="ui-seg-item" value={v}>{text}</SegmentedControlItem>
  {/each}
</SegmentedControl>

<style>
  :global(.ui-seg) {
    position: relative; isolation: isolate; display: inline-flex; flex-wrap: wrap; gap: 2px; padding: 3px;
    border-radius: 8px; background: var(--sunk); border: 1px solid var(--line);
  }
  :global(.ui-seg-ind) {
    position: absolute; z-index: -1; border-radius: 6px; background: var(--surface-3);
    top: var(--segmented-control-indicator-top); left: var(--segmented-control-indicator-left);
    width: var(--segmented-control-indicator-width); height: var(--segmented-control-indicator-height);
    transition-property: top, left, width, height; transition-duration: 150ms;
  }
  :global(.ui-seg-ind:not([data-visible])) { display: none; }
  :global(.ui-seg-ind[data-activation-direction="none"]) { transition: none; }
  @media (prefers-reduced-motion: reduce) { :global(.ui-seg-ind) { transition: none; } }
  :global(.ui-seg-item) {
    height: 26px; padding: 0 10px; border: 0; border-radius: 6px; background: transparent; color: var(--muted);
    font-size: 12px; font-weight: 500; cursor: pointer;
  }
  :global(.ui-seg-item:hover:not([data-disabled])) { color: var(--fg); }
  :global(.ui-seg-item[data-checked]) { color: var(--fg); }
  :global(.ui-seg.compact) { flex-wrap: nowrap; gap: 0; }
  :global(.ui-seg.compact .ui-seg-item) { padding: 0 7px; flex: 1 1 auto; }
  :global(.ui-seg-item[data-disabled]) { cursor: default; opacity: 0.6; }
</style>
