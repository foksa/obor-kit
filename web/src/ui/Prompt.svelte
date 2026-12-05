<script lang="ts">
  // Prompt is one prompt serve sent an agent (a job, a brief): its header, and its text, open or closed; an open long
  // text folds with "Show all" and never scrolls inside (the page around it scrolls).
  import { unixOf } from "../lib/format";
  import { href } from "../lib/route";
  import type { Prompt } from "../client/types";
  import Rel from "./Rel.svelte";
  import AgentLink from "./AgentLink.svelte";
  import Folded from "./Folded.svelte";
  let { project, p, open = false, showTask = false }: { project: string; p: Prompt; open?: boolean; showTask?: boolean } = $props();
  const text = $derived(String(p.text || ""));
  const lines = $derived(text.split("\n").length);
  // longer than Folded's 420 px fold: over 22 rows of 12px/1.55 text, or a long run that wraps into them
  const long = $derived(lines > 22 || text.length > 2400);
</script>

<details open={open || lines <= 14}>
  <summary>
    <span class="chev" aria-hidden="true">▸</span>
    {#if p.job}<strong class="mono">{p.job}</strong>{:else}<strong>{p.kind}</strong>{/if}
    <span class="muted small">{p.agent}{showTask && p.task ? " · " + p.task : ""} · <Rel at={unixOf(p.ts)} /> · {lines} lines</span>
  </summary>
  <div class="body"><Folded {long}><pre class="text">{p.text}</pre></Folded></div>
  <div class="links small">
    {#if p.job}<a href={href.job(project, p.job)}>open</a>{/if}
    {#if p.agent}<AgentLink {project} agent={p.agent} />{/if}
  </div>
</details>

<style>
  details { border-bottom: 1px solid var(--line-soft); }
  details:last-child { border-bottom: 0; }
  summary { list-style: none; display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; padding: 12px 16px; cursor: pointer; }
  summary::-webkit-details-marker { display: none; }
  .chev { color: var(--muted); transition: transform 0.15s; display: inline-block; }
  details[open] .chev { transform: rotate(90deg); }
  .body { border-top: 1px solid var(--line-soft); background: var(--sunk); }
  .body :global(button.more) { margin: 0 16px 10px; }
  .links { display: flex; gap: 12px; padding: 8px 16px 12px; }
</style>
