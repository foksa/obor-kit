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
  <SegmentedControlIndicator />
  {#each opts as [v, text] (v)}
    <SegmentedControlItem value={v}><span class="txt">{text}</span></SegmentedControlItem>
  {/each}
</SegmentedControl>

<style>
  :global(.ui-seg) { flex-wrap: wrap; max-width: 100%; min-width: 0; padding: 3px; background: var(--sunk); }
  :global(.ui-seg [data-slot="segmented-control-indicator"]) {
    border: 0; border-radius: 6px; background: var(--ui-muted); transition-property: top, left, width, height;
    transition-duration: 150ms;
  }
  :global(.ui-seg [data-slot="segmented-control-indicator"]:not([data-visible])) { display: none; }
  :global(.ui-seg [data-slot="segmented-control-indicator"][data-activation-direction="none"]) { transition: none; }
  @media (prefers-reduced-motion: reduce) { :global(.ui-seg [data-slot="segmented-control-indicator"]) { transition: none; } }
  :global(.ui-seg [data-slot="segmented-control-item"]) {
    flex: none; min-width: 0; max-width: 100%; height: 26px; padding: 0 10px; border-radius: 6px; font-size: 12px;
    overflow: hidden;
  }
  :global(.ui-seg .txt) { display: block; min-width: 0; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  :global(.ui-seg[data-disabled] [data-slot="segmented-control-item"]) { opacity: 1; } /* the group's 0.5 dims it once */
  :global(.ui-seg.compact) { flex-wrap: nowrap; gap: 0; }
  :global(.ui-seg.compact [data-slot="segmented-control-item"]) { padding: 0 7px; flex: 1 1 auto; }
</style>
