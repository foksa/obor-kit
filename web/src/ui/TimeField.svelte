<script lang="ts">
  // TimeField is a time of day, "HH:MM" on a 24-hour clock: ui-sdk's time input (an hour and a minute spinbutton,
  // typed or stepped with the arrows). What is typed is committed only when focus leaves the field or on Enter, never
  // per keystroke: commit answers why it saves nothing ("": it saved), and a refused or partial time stays in the field
  // with that message. A new value from outside replaces what the field shows.
  import { untrack } from "svelte";
  import { TimeInput, createTimeInputController } from "@ui-sdk/svelte/time-input";

  let { value, label, disabled = false, commit }:
    { value: string; label: string; disabled?: boolean; commit: (v: string | null) => string } = $props();

  const ctl = createTimeInputController();
  // svelte-ignore state_referenced_locally (the start value; later values arrive through the effect below)
  let draft = $state<string | null>(value);
  let message = $state("");
  let root: HTMLElement | undefined = $state();

  $effect(() => {
    const v = value;
    untrack(() => {
      draft = v;
      message = "";
      sent = null;
      if (ctl.getValue() !== v) ctl.setValue(v);
    });
  });

  // sent is the draft last committed and accepted, while the value it asked for is on its way
  let sent: string | null = null;

  function done() {
    if (draft === value || (draft !== null && draft === sent)) {
      message = "";
      return;
    }
    message = commit(draft);
    sent = message ? null : draft;
  }

  function onfocusout(e: FocusEvent) {
    if (root && e.relatedTarget instanceof Node && root.contains(e.relatedTarget)) return;
    done();
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key !== "Enter") return;
    e.preventDefault();
    done();
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions (Enter and the focus leaving come up from the time input's spinbuttons) -->
<span class="ui-time" bind:this={root} {onfocusout} {onkeydown}>
  <TimeInput controller={ctl} defaultValue={value} hourCycle={24} {disabled} aria-label={label}
    aria-invalid={message ? "true" : undefined} onValueChange={(v) => (draft = v)} />
  {#if message}<span class="ui-time-msg small" role="status">{message}</span>{/if}
</span>

<style>
  .ui-time { display: inline-flex; flex-direction: column; gap: 4px; min-width: 0; }
  .ui-time :global([data-slot="time-input"]) { height: 30px; font-family: var(--mono); }
  .ui-time-msg { color: var(--bad); }
  @media (max-width: 700px) {
    .ui-time :global([data-slot="time-input"]) { height: 44px; align-self: stretch; justify-content: center; font-size: 15px; }
  }
</style>
