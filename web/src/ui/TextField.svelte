<script lang="ts">
  // TextField is a line of text: ui-sdk's input, named by its label (shown beside it in a field, or as its
  // aria-label). oninput hears every edit; onchange the committed text, when Enter or leaving the field ends an edit.
  import { Field, FieldLabel } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";

  interface Props {
    value: string;
    label: string;
    showLabel?: boolean;
    placeholder?: string;
    title?: string;
    required?: boolean;
    disabled?: boolean;
    class?: string;
    oninput?: (v: string) => void;
    onchange?: (v: string) => void;
  }

  let {
    value = $bindable(), label, showLabel = false, placeholder = undefined, title = undefined, required = false,
    disabled = false, class: cls = "", oninput = undefined, onchange = undefined,
  }: Props = $props();
  const inputClass = $derived(cls ? "ui-input " + cls : "ui-input");

  function edit(next: string) {
    value = next;
    oninput?.(next);
  }
  const commit = (e: Event) => onchange?.((e.currentTarget as HTMLInputElement).value);
</script>

{#if showLabel}
  <Field class="ui-field" {disabled}>
    <FieldLabel class="ui-field-label">{label}</FieldLabel>
    <Input class={inputClass} {value} {placeholder} {title} {required} {disabled} onValueChange={edit} onchange={commit} />
  </Field>
{:else}
  <Input class={inputClass} aria-label={label} {value} {placeholder} {title} {required} {disabled} onValueChange={edit}
    onchange={commit} />
{/if}

<style>
  :global(.ui-field) { display: inline-flex; align-items: center; gap: 8px; }
  :global(.ui-field-label) { font-size: 12px; color: var(--muted); }
  :global(.ui-input) {
    height: 32px; width: 240px; max-width: 60vw; padding: 0 10px; border-radius: 8px; border: 1px solid var(--line-strong);
    background: var(--sunk); color: var(--fg);
  }
</style>
