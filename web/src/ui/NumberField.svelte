<script lang="ts">
  // NumberField is a whole number with − and + beside it: ui-sdk's number input (a spinbutton: ArrowUp and ArrowDown
  // step, Home and End go to the bounds, typing a number sets it; the buttons step and stay out of the tab order).
  // An emptied field reports nothing and goes back to its value when focus leaves.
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
    disabled?: boolean;
    class?: string;
    onchange?: (v: number) => void;
  }

  let {
    value = $bindable(), label, decrementLabel, incrementLabel, suffix = "", min = undefined, max = undefined, step = 1,
    disabled = false, class: cls = "", onchange = undefined,
  }: Props = $props();

  const ctl = createNumberInputController();

  function change(next: number | null) {
    if (next === null || next === value) return;
    value = next;
    onchange?.(next);
  }
</script>

<NumberInput {value} {min} {max} {step} {disabled} format={{ maximumFractionDigits: 0, useGrouping: false }}
  controller={ctl} onValueChange={change} onValueCommit={(v) => { if (v === null) ctl.setValue(value); }}>
  <NumberInputGroup class={cls ? "ui-num " + cls : "ui-num"}>
    <NumberInputDecrement class="btn sm ui-num-step" aria-label={decrementLabel}>−</NumberInputDecrement>
    <span class="ui-num-value">
      <NumberInputControl class="ui-num-input" aria-label={label} />{#if suffix}<span class="ui-num-suffix">{suffix}</span>{/if}
    </span>
    <NumberInputIncrement class="btn sm ui-num-step" aria-label={incrementLabel}>+</NumberInputIncrement>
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
