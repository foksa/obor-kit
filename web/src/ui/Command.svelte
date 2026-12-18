<script lang="ts">
  // Command is a line to copy: a command to run, or with prose a text to paste. placeholder is what the reader fills in
  // after it, shown and not copied: a shell would read its < as a redirect. A browser gives the page no clipboard
  // on a plain http address that is not localhost: Copy then selects the text, so the reader copies it by hand.
  import { onDestroy } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  let { text, prose = false, placeholder = "" }: { text: string; prose?: boolean; placeholder?: string } = $props();

  let line: HTMLElement | undefined = $state();
  let copied = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      if (line) getSelection()?.selectAllChildren(line);
      return;
    }
    copied = true;
    clearTimeout(timer);
    timer = setTimeout(() => (copied = false), 1500);
  }
</script>

<div class="command">
  <span class="line" class:mono={!prose}><span bind:this={line}>{text}</span>{#if placeholder}<span class="muted">{placeholder}</span>{/if}</span>
  <Button class="btn copy" data-copied={copied ? "" : undefined} aria-label={copied ? "Copied" : "Copy " + text} onclick={copy}>{copied ? "Copied" : "Copy"}</Button>
</div>

<style>
  .command {
    display: flex; align-items: center; gap: 10px; max-width: 620px; padding: 6px 6px 6px 14px; border-radius: 8px;
    background: var(--sunk); border: 1px solid var(--line);
  }
  .line { flex: 1; min-width: 0; overflow-wrap: anywhere; white-space: pre-wrap; color: var(--fg); line-height: 1.5; }
  .line.mono { font-size: 13px; }
  .command :global(.copy) { flex: none; min-width: 66px; }
  .command :global(.copy[data-copied]) { color: var(--ok); }
  @media (max-width: 860px) { .command :global(.copy) { height: var(--ui-touch); } }
</style>
