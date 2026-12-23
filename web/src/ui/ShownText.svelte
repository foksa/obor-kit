<script lang="ts">
  // ShownText is a whole text or code file: its lines numbered and long ones scrolling in the box, or wrapped with no
  // numbers. pre is the text's own element, for a copy by hand.
  import { lineCount } from "../lib/shown";

  let { text, wrap, pre = $bindable() }: { text: string; wrap: boolean; pre?: HTMLElement } = $props();
  const numbers = $derived(wrap ? "" : Array.from({ length: Math.max(1, lineCount(text)) }, (_, i) => i + 1).join("\n"));
</script>

<div class="card code" class:wrap>
  {#if !wrap}<pre class="nums" aria-hidden="true">{numbers}</pre>{/if}
  <pre class="body" bind:this={pre}>{text}</pre>
</div>

<style>
  .code { display: flex; overflow: auto; font: 12px/1.6 var(--mono); }
  pre { margin: 0; font: inherit; }
  .nums {
    position: sticky; left: 0; flex: none; padding: 14px 12px 14px 16px; text-align: right; color: var(--muted);
    background: var(--surface); border-right: 1px solid var(--line-soft); user-select: none; -webkit-user-select: none;
  }
  .body { flex: 1; padding: 14px 16px; color: var(--fg-2); }
  .wrap .body { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
