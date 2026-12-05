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
    <NumberInputDecrement class="btn sm" aria-label={decrementLabel}>
      {#snippet render({ props })}<button {...props} tabindex={0} disabled={disabled}></button>{/snippet}
    </NumberInputDecrement>
    <span class="ui-num-value">
      <NumberInputControl aria-label={label} role="spinbutton" aria-valuenow={value}
        aria-valuemin={min} aria-valuemax={max} />{#if suffix}<span class="ui-num-suffix">{suffix}</span>{/if}
    </span>
    <NumberInputIncrement class="btn sm" aria-label={incrementLabel}>
      {#snippet render({ props })}<button {...props} tabindex={0} disabled={disabled}></button>{/snippet}
    </NumberInputIncrement>
  </NumberInputGroup>
</NumberInput>

<style>
  /* web.css draws the minus and plus (--ui-icon-*) and joins the parts into one box; here they stay apart, obor's
    buttons beside a bare number */
  :global(.ui-num) { display: flex; align-items: center; gap: 6px; }
  :global(.ui-num :is([data-slot="number-input-decrement"], [data-slot="number-input-increment"])) {
    --ui-icon-size: 12px; width: 30px; padding: 0;
  }
  :global(.ui-num-value) {
    display: inline-flex; align-items: baseline; justify-content: center; gap: 0.5ch; min-width: 64px; padding: 4px 6px;
    border: 1px solid transparent; border-radius: 6px; font: 13px var(--mono); color: var(--fg);
  }
  :global(.ui-num [data-slot="number-input-control"]) {
    field-sizing: content; min-width: 1ch; width: 3ch; height: auto; margin: 0; padding: 0; border: 0;
    background: transparent; color: inherit; font: inherit; text-align: end;
  }
  @supports (field-sizing: content) { :global(.ui-num [data-slot="number-input-control"]) { width: auto; } }
  :global(.ui-num-value:focus-within) { outline: 2px solid var(--accent); outline-offset: 2px; }
  :global(.ui-num [data-slot="number-input-control"]:focus-visible) { outline: none; }
</style>
