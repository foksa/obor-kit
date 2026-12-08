<script lang="ts">
  // SentRow is one of the owner's sends as History lists it: its time, its verb (and where it was sent from), its
  // outcome, then its text, a long one folded with "Show all" and never scrolling inside, or only its length in bytes
  // (as serve stores it: a fact keeps no text, so no character count) when the text is not kept. An answer is worded
  // with its keys, the named ones as arrows and words ("answered: ↓ Enter", below it only the free text typed with them,
  // or that text's length), a start as "started" or "started fresh"; this page's sends and serve's are worded alike.
  import Rel from "./Rel.svelte";
  import Folded from "./Folded.svelte";
  let { verb, text = "", len = 0, outcome = "", at, source = "", call = "", keys = [], fresh = false }: {
    verb: string; text?: string; len?: number; outcome?: string; at: number; source?: string; call?: string;
    keys?: string[]; fresh?: boolean;
  } = $props();
  const KEYS: Record<string, string> = { up: "↑", down: "↓", left: "←", right: "→", tab: "Tab", enter: "Enter", esc: "Esc" };
  const label = (k: string) => KEYS[k] ?? k;
  const word = $derived(
    verb === "answer" ? (keys.length ? `answered: ${keys.map(label).join(" ")}` : "answered")
    : verb === "start" ? (fresh ? "started fresh" : "started")
    : verb,
  );
  // longer than Folded's 420 px fold: over 22 rows of 12px/1.45 text, or a long run that wraps into them (as Prompt)
  const long = $derived(text.split("\n").length > 22 || text.length > 2400);
</script>

<div class="sent" data-call={call || undefined}>
  <span class="muted small mono"><Rel {at} /></span>
  <div class="sbody">
    <span><strong class="verb">{word}</strong>{#if source}{" "}<span class="muted small source">from {source}</span>{/if}{#if outcome}{" "}<span class="muted small">·</span>{" "}<span class="muted small outcome">{outcome}</span>{/if}</span>
    {#if text}<Folded {long}><pre class="stext">{text}</pre></Folded>{:else if len}<span class="muted small len">{len} {len === 1 ? "byte" : "bytes"}</span>{/if}
  </div>
</div>

<style>
  .sent {
    display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 12px; padding: 9px 16px; border-bottom: 1px solid var(--line-soft);
    font-size: 13px; overflow-wrap: anywhere;
  }
  .sent:last-child { border-bottom: 0; }
  .sbody { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .stext {
    margin: 0; padding: 6px 8px; border-radius: 6px; background: var(--sunk); font: 12px/1.45 var(--mono);
    white-space: pre-wrap; overflow-wrap: anywhere;
  }
  .sbody :global(button.more) { margin-top: 6px; align-self: flex-start; }
</style>
