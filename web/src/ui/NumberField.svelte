<script lang="ts">
  // NumberField is a number with − and + beside it: ui-sdk's number input (ArrowUp and ArrowDown step, Home and End go
  // to the bounds, typing a number sets it), its native text input exposed as a spinbutton, both buttons in the tab
  // order. An integer field steps by whole steps only (Alt with an arrow too) and reports no fraction while typing;
  // ui-sdk snaps the typed text to the step when it commits. An emptied field reports nothing and goes back to its
  // value when focus leaves.
  import {
    NumberInput,
    NumberInputControl,
    NumberInputDecrement,
    NumberInputGroup,
    NumberInputIncrement,
    createNumberInputController,
  } from "@ui-sdk/svelte/number-input";

  interface Props {
    value: number;
    label: string;
    decrementLabel: string;
    incrementLabel: string;
    suffix?: string;
    min?: number;
    max?: number;
    step?: number;
    integer?: boolean;
    disabled?: boolean;
    class?: string;
    onchange?: (v: number) => void;
  }

  let {
    value = $bindable(), label, decrementLabel, incrementLabel, suffix = "", min = undefined, max = undefined, step = 1,
    integer = false, disabled = false, class: cls = "", onchange = undefined,
  }: Props = $props();

  const ctl = createNumberInputController();
  const format = $derived(integer ? { maximumFractionDigits: 0, useGrouping: false } : { useGrouping: false });

  function change(next: number | null) {
    if (next === null || next === value) return;
    if (integer && !Number.isInteger(next)) return;
    value = next;
    onchange?.(next);
  }
</script>

<NumberInput {value} {min} {max} {step} smallStep={integer ? step : undefined} {disabled} {format}
  controller={ctl} onValueChange={change} onValueCommit={(v) => { if (v === null) ctl.setValue(value); }}>
  <NumberInputGroup class={cls ? "ui-num " + cls : "ui-num"}>
    <!-- ui-sdk keeps the step buttons out of the tab order (the input's arrows step too); here Tab reaches them. At a
      bound a button is aria-disabled only: natively disabled, it would drop the focus of the key press that got there -->
    <NumberInputDecrement class="btn sm ui-num-step" aria-label={decrementLabel}>
      {#snippet render({ props })}<button {...props} tabindex={0} disabled={disabled}>−</button>{/snippet}
    </NumberInputDecrement>
    <span class="ui-num-value">
      <NumberInputControl class="ui-num-input" aria-label={label} role="spinbutton" aria-valuenow={value}
        aria-valuemin={min} aria-valuemax={max} />{#if suffix}<span class="ui-num-suffix">{suffix}</span>{/if}
    </span>
    <NumberInputIncrement class="btn sm ui-num-step" aria-label={incrementLabel}>
      {#snippet render({ props })}<button {...props} tabindex={0} disabled={disabled}>+</button>{/snippet}
    </NumberInputIncrement>
  </NumberInputGroup>
</NumberInput>

<style>
  :global(.ui-num) { display: flex; align-items: center; gap: 6px; }
  :global(.ui-num .ui-num-step) { width: 30px; padding: 0; }
  :global(.ui-num-step[data-disabled]) { opacity: 0.5; cursor: default; }
  :global(.ui-num-value) {
    display: inline-flex; align-items: baseline; justify-content: center; gap: 0.5ch; min-width: 64px; padding: 4px 6px;
    border: 1px solid transparent; border-radius: 6px; font: 13px var(--mono); color: var(--fg);
  }
  :global(.ui-num-input) {
    field-sizing: content; min-width: 1ch; width: 3ch; padding: 0; border: 0; background: transparent; color: inherit;
    font: inherit; text-align: end;
  }
  @supports (field-sizing: content) { :global(.ui-num-input) { width: auto; } }
  :global(.ui-num-value:focus-within) { outline: 2px solid var(--accent); outline-offset: 2px; }
  :global(.ui-num-input:focus-visible) { outline: none; }
</style>
