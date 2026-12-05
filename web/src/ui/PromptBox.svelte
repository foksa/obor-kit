<script lang="ts" module>
  // The box is one line tall at rest and grows with its text up to LINES lines; past them its text scrolls inside.
  export const LINES = 5;
  // The byte count shows from this share of the limit on.
  export const NEAR = 0.8;
</script>

<script lang="ts">
  // PromptBox is a compact multi-line text sent with its button or Cmd/Ctrl+Enter (ui-sdk's textarea and button); Enter
  // starts a new line. An empty text, or one longer than limit bytes (0: no limit), is never sent; the count against
  // the limit shows only past NEAR of it, over the box's edge so nothing moves when it comes. Under 700 px the button
  // is a touch-sized icon, still named by action. send gets the text; the box is read-only until it settles and never
  // empties itself: text is bindable, and the caller, which owns the draft, empties it. pending (a send of the
  // caller's to this box's target is not answered yet) keeps it read-only and sending nothing too; blocked (the caller
  // holds new sends to this target, and says why on its status line) sends nothing but leaves the text editable. A
  // non-empty option is a checkbox of that name beside the button (on: bindable; the caller reads it on send and turns
  // it off).
  import { Button } from "@ui-sdk/svelte/button";
  import { Checkbox, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { Field, FieldLabel } from "@ui-sdk/svelte/field";
  import { Textarea } from "@ui-sdk/svelte/textarea";
  import { tooLong } from "../client/session";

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
    option?: string;
    on?: boolean;
  }

  let {
    label, send, limit = 0, placeholder = undefined, action = "Send", disabled = false, pending = false,
    blocked = false, text = $bindable(""), option = "", on = $bindable(false),
  }: Props = $props();

  let sending = $state(false);
  const bytes = $derived(new TextEncoder().encode(text).length);
  const empty = $derived(text.trim() === "");
  const over = $derived(tooLong(text, limit));
  const near = $derived(limit > 0 && bytes > limit * NEAR);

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
    <!-- the bound in lines is inline: lh is the box's own line height, 18px its padding and borders -->
    <Textarea class="ptext" bind:value={text} {placeholder} rows={1} autoResize onkeydown={keydown}
      readOnly={sending || pending} aria-keyshortcuts="Meta+Enter Control+Enter"
      style="max-height: calc({LINES}lh + 18px); overflow-y: auto" />
  </Field>
  <span class="pcount small" class:bad={over} aria-live="polite">{#if near}{over ? "too long: " : ""}{bytes} / {limit} bytes{/if}</span>
  {#if option}
    <label class="poption small" data-slot="label">
      <Checkbox bind:checked={() => on, (v) => (on = v === true)} disabled={sending || pending || disabled}>
        <CheckboxIndicator />
      </Checkbox>
      {option}
    </label>
  {/if}
  <Button class="btn primary psend" aria-label={action} title="{action} (⌘/Ctrl+Enter)"
    disabled={empty || over || pending || blocked || disabled} onclick={submit} pendingAnnouncement="Sending">
    <span class="pword">{action}</span>
    <svg class="picon" viewBox="0 0 16 16" aria-hidden="true"><path d="M8 13V3M3.5 7.5 8 3l4.5 4.5" /></svg>
  </Button>
</div>

<style>
  .pbox { position: relative; display: flex; align-items: flex-end; gap: 8px; min-width: 0; }
  .pbox :global(.pfield) { display: flex; flex-direction: column; gap: 4px; flex: 1 1 auto; min-width: 0; }
  .pbox :global(.plabel) { font-size: 12px; color: var(--muted); }
  .pbox :global(.ptext) {
    width: 100%; min-height: var(--ui-touch); resize: none; background: var(--sunk); font: 13px/1.45 var(--mono);
    padding-block: 8px;
  }
  .pbox[data-over] :global(.ptext) { border-color: var(--bad); }
  /* the count sits on the box's top edge, over nothing that moves */
  .pcount {
    position: absolute; top: -9px; right: calc(var(--ui-touch) + 16px); padding: 0 4px; background: var(--surface);
    color: var(--muted); font-variant-numeric: tabular-nums; line-height: 16px; pointer-events: none;
  }
  .pcount:empty { padding: 0; }
  .pcount.bad { color: var(--bad); }
  .pbox :global(.psend) { flex: none; height: var(--ui-touch); }
  .poption { flex: none; align-self: center; color: var(--muted); white-space: nowrap; cursor: pointer; }
  .picon { display: none; width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  @media (max-width: 700px) {
    /* the option takes its own line over the box, so the box keeps the width */
    .pbox:has(.poption) { flex-wrap: wrap; }
    .poption { order: -1; flex-basis: 100%; justify-content: flex-end; }
    .pbox :global(.psend) { width: var(--ui-touch); padding: 0; justify-content: center; }
    .pword { display: none; }
    .picon { display: block; }
  }
</style>
