<script lang="ts">
  // PromptBox is a multi-line text sent with its button or Cmd/Ctrl+Enter (ui-sdk's textarea and button); Enter starts a
  // new line. An empty text, or one longer than limit bytes (0: no limit), is never sent; the count against the limit is
  // shown. send gets the text; the box is read-only until it settles and never empties itself: text is bindable, and
  // the caller, which owns the draft, empties it. pending (a send of the caller's to this box's target is not answered
  // yet) keeps it read-only and sending nothing too; blocked (the caller holds new sends to this target, and says why
  // beside it) sends nothing but leaves the text editable.
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldLabel } from "@ui-sdk/svelte/field";
  import { Textarea } from "@ui-sdk/svelte/textarea";

  interface Props {
    label: string;
    send: (text: string) => Promise<unknown>;
    limit?: number;
    placeholder?: string;
    action?: string;
    disabled?: boolean;
    pending?: boolean;
    blocked?: boolean;
    text?: string;
  }

  let {
    label, send, limit = 0, placeholder = undefined, action = "Send", disabled = false, pending = false,
    blocked = false, text = $bindable(""),
  }: Props = $props();

  let sending = $state(false);
  const bytes = $derived(new TextEncoder().encode(text).length);
  const empty = $derived(text.trim() === "");
  const over = $derived(limit > 0 && bytes > limit);
  const why = $derived(empty ? "" : over ? `too long: the terminal types at most ${limit} bytes in one prompt` : "");

  // ui-sdk's submitShortcut "mod+enter" takes one modifier by platform; Cmd and Ctrl both send here.
  function keydown(e: KeyboardEvent) {
    if (e.key !== "Enter" || !(e.metaKey || e.ctrlKey) || e.isComposing) return;
    e.preventDefault();
    void submit();
  }

  async function submit() {
    if (empty || over || sending || pending || blocked || disabled) return;
    sending = true;
    try {
      await send(text);
    } finally {
      sending = false;
    }
  }
</script>

<div class="pbox" data-over={over ? "" : undefined}>
  <Field class="pfield" {disabled}>
    <FieldLabel class="plabel">{label}</FieldLabel>
    <Textarea class="ptext" bind:value={text} {placeholder} autoResize onkeydown={keydown} readOnly={sending || pending} />
  </Field>
  <div class="prow">
    <span class="pcount small" class:bad={over} aria-live="polite">
      {#if limit > 0}{bytes} / {limit} bytes{:else if bytes}{bytes} bytes{/if}
    </span>
    {#if why}<span class="pwhy small" role="alert">{why}</span>{/if}
    <span class="pkeys small muted">⌘/Ctrl+Enter</span>
    <Button class="btn primary" disabled={empty || over || pending || blocked || disabled} onclick={submit} pendingAnnouncement="Sending">{action}</Button>
  </div>
</div>

<style>
  .pbox { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .pbox :global(.pfield) { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  .pbox :global(.plabel) { font-size: 12px; color: var(--muted); }
  .pbox :global(.ptext) {
    width: 100%; min-height: 64px; max-height: 40vh; resize: vertical; background: var(--sunk); font: 13px/1.45 var(--mono);
  }
  .pbox[data-over] :global(.ptext) { border-color: var(--bad); }
  .prow { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; }
  .pcount { color: var(--muted); font-variant-numeric: tabular-nums; }
  .pcount.bad, .pwhy { color: var(--bad); }
  .pkeys { margin-left: auto; }
  @media (hover: none) { .pkeys { display: none; } .prow :global(.btn) { margin-left: auto; } }
</style>
