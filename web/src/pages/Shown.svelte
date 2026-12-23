<script lang="ts">
  // What a project's agents showed the owner (`obor show`): one card of rows, last shown first, an unseen one marked by a
  // word.
  import { onDestroy } from "svelte";
  import { Live } from "../lib/live.svelte";
  import { api } from "../lib/client";
  import { news } from "../lib/shown";
  import type { Shown } from "../client/types";
  import ShownRow from "../ui/ShownRow.svelte";
  import Stale from "../ui/Stale.svelte";

  let { project }: { project: string } = $props();
  // svelte-ignore state_referenced_locally (the page is keyed by its route: a new project is a new page)
  const live = new Live<Shown[]>((s) => api.shown(project, s));
  live.start();
  onDestroy(() => live.stop());

  const pages = $derived(live.data || []);
  const unseen = $derived(pages.filter((p) => news(p)).length);
</script>

<div class="page">
  <header class="page-head">
    <h1>Shown to you</h1>
    {#if pages.length}
      <span class="muted small">{pages.length} {pages.length === 1 ? "page" : "pages"}{unseen ? ` · ${unseen} you have not opened` : ""}</span>
    {/if}
    <Stale error={live.data ? live.error : ""} />
  </header>

  {#if !live.data}
    <p class={live.error ? "failed" : "loading"}>{live.error ? "Could not load what was shown: " + live.error : "loading…"}</p>
  {:else if !pages.length}
    <div class="card empty">
      <strong>No agent has shown you anything here yet.</strong>
      <p>Ask one to: it runs <code>obor show &lt;file&gt;</code> and the page lists here.</p>
    </div>
  {:else}
    <ul class="card rows">
      {#each pages as p (p.id)}<ShownRow {project} page={p} />{/each}
    </ul>
  {/if}
</div>

<style>
  .rows { list-style: none; margin: 0; padding: 0; overflow: hidden; }
  .empty { display: flex; flex-direction: column; gap: 10px; padding: 20px; }
  .empty p { margin: 0; color: var(--muted); }
</style>
