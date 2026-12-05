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
    <FieldLabel>{label}</FieldLabel>
    <Input class={inputClass} {value} {placeholder} {title} {required} {disabled} onValueChange={edit} onchange={commit} />
  </Field>
{:else}
  <Input class={inputClass} aria-label={label} {value} {placeholder} {title} {required} {disabled} onValueChange={edit}
    onchange={commit} />
{/if}

<style>
  :global(.ui-field) { display: inline-flex; flex-direction: row; align-items: center; gap: 8px; }
  :global(.ui-field [data-slot="field-label"]) { color: var(--ui-muted-foreground); font-weight: 400; }
  :global(.ui-input) { width: 240px; max-width: 60vw; background: var(--sunk); font-size: inherit; }
</style>
