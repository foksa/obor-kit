<script lang="ts" module>
  export type SelectOption = string | { value: string; label: string; disabled?: boolean };
</script>

<script lang="ts">
  // Select is a choice of one option from a popup list: ui-sdk's select (a select-only combobox: the trigger opens a
  // listbox, arrows move, Enter or Space chooses, typing finds). The empty string is a value like any other; a value
  // no option holds shows the placeholder. wrap shows each option whole in the list, on several lines when it is long.
  import {
    Select,
    SelectContent,
    SelectItem,
    SelectItemIndicator,
    SelectTrigger,
    SelectValue,
  } from "@ui-sdk/svelte/select";

  interface Props {
    options: SelectOption[];
    value: string;
    label: string;
    placeholder?: string;
    disabled?: boolean;
    class?: string;
    wrap?: boolean;
    onchange?: (v: string) => void;
  }

  let { options, value = $bindable(), label, placeholder = "", disabled = false, class: cls = "", wrap = false, onchange = undefined }:
    Props = $props();
  const items = $derived(options.map((o) => (typeof o === "string" ? { value: o, label: o, disabled: false } : { disabled: false, ...o })));
  const selected = $derived(items.some((o) => o.value === value) ? value : null);

  function change(next: string | null) {
    if (next === null || next === value) return;
    value = next;
    onchange?.(next);
  }
</script>

<Select {items} value={selected} {placeholder} {disabled} onValueChange={change}>
  <SelectTrigger class={cls ? "ui-sel " + cls : "ui-sel"} aria-label={label}>
    <SelectValue />
  </SelectTrigger>
  <SelectContent class={wrap ? "ui-sel-list wrap" : "ui-sel-list"} sideOffset={4}>
    {#each items as o (o.value)}
      <SelectItem value={o.value} disabled={o.disabled}>
        {o.label}
        <SelectItemIndicator />
      </SelectItem>
    {/each}
  </SelectContent>
</Select>

<style>
  /* web.css draws the chevron and the check (--ui-icon-*); what differs from it is below. */
  :global(.ui-sel) { --ui-icon-size: 12px; min-width: 0; max-width: 100%; font-family: var(--ui-font-mono); }
  :global(.ui-sel:hover:not([data-disabled])) { border-color: var(--faint); }
  :global(.ui-sel [data-slot="select-value"]) { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  :global(.ui-sel-list) {
    max-height: min(320px, var(--available-height)); border-color: var(--line-strong); border-radius: var(--ui-radius);
    font-family: var(--ui-font-mono);
  }
  :global(.ui-sel-list [data-slot="select-item"]) { gap: 12px; border-radius: 6px; cursor: pointer; white-space: nowrap; }
  :global(.ui-sel-list.wrap) { max-width: min(480px, calc(100vw - 16px)); font-family: inherit; }
  :global(.ui-sel-list.wrap [data-slot="select-item"]) { height: auto; min-height: 32px; padding-block: 6px; white-space: normal; overflow-wrap: anywhere; }
  :global(.ui-sel-list [data-slot="select-item"][data-selected]) { color: var(--ui-primary); }
  :global(.ui-sel-list [data-slot="select-item-indicator"]) { --ui-icon-size: 12px; }
</style>
