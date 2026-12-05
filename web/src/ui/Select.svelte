<script lang="ts" module>
  export type SelectOption = string | { value: string; label: string; disabled?: boolean };
</script>

<script lang="ts">
  // Select is a choice of one option from a popup list: ui-sdk's select (a select-only combobox: the trigger opens a
  // listbox, arrows move, Enter or Space chooses, typing finds). The empty string is a value like any other; a value
  // no option holds shows the placeholder.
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
    onchange?: (v: string) => void;
  }

  let { options, value = $bindable(), label, placeholder = "", disabled = false, class: cls = "", onchange = undefined }:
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
    <SelectValue class="ui-sel-value" />
    <svg class="ui-sel-chev" width="12" height="12" viewBox="0 0 16 16" aria-hidden="true"><path d="M4 6l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"></path></svg>
  </SelectTrigger>
  <SelectContent class="ui-sel-list" sideOffset={4}>
    {#each items as o (o.value)}
      <SelectItem class="ui-sel-item" value={o.value} disabled={o.disabled}>
        {o.label}
        <SelectItemIndicator class="ui-sel-check">✓</SelectItemIndicator>
      </SelectItem>
    {/each}
  </SelectContent>
</Select>

<style>
  :global(.ui-sel) {
    display: inline-flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; border-radius: 8px;
    border: 1px solid var(--line-strong); background: var(--surface-2); color: var(--fg); font: 13px var(--mono);
    max-width: 100%; cursor: pointer; text-align: start;
  }
  :global(.ui-sel:hover:not([data-disabled])) { border-color: var(--faint); }
  :global(.ui-sel[data-disabled]) { opacity: 0.55; cursor: default; }
  :global(.ui-sel-value) { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  :global(.ui-sel-value[data-placeholder]) { color: var(--muted); }
  :global(.ui-sel-chev) { flex: none; color: var(--muted); }
  :global(.ui-sel-list) {
    min-width: var(--anchor-width); max-height: min(320px, var(--available-height)); overflow: auto; padding: 4px;
    margin: 0; border-radius: 8px; border: 1px solid var(--line-strong); background: var(--surface-2); color: var(--fg);
    box-shadow: var(--shadow); font: 13px var(--mono); outline: none;
  }
  :global(.ui-sel-item) {
    display: flex; align-items: center; gap: 12px; justify-content: space-between; padding: 6px 8px;
    border-radius: 6px; cursor: pointer; white-space: nowrap; outline: none;
  }
  :global(.ui-sel-item[data-highlighted]) { background: var(--surface-3); }
  :global(.ui-sel-item[data-selected]) { color: var(--accent); }
  :global(.ui-sel-item[data-disabled]) { color: var(--faint); cursor: default; }
  :global(.ui-sel-check) { font-size: 12px; }
</style>
