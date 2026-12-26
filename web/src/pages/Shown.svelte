<script lang="ts">
  // What a project's agents showed the owner (`obor show`): one card of rows, last shown first, an unseen one marked by a
  // word. A checkbox on each row and the bar above them delete several at once: only a page the owner ticked is ever
  // ticked, so one that arrives meanwhile is not.
  import { onDestroy, untrack } from "svelte";
  import { Checkbox, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { Live } from "../lib/live.svelte";
  import { api } from "../lib/client";
  import { news, pick, sizeText } from "../lib/shown";
  import { topBar } from "../lib/topbar.svelte";
  import type { Shown } from "../client/types";
  import ShownDelete from "../ui/ShownDelete.svelte";
  import ShownRow from "../ui/ShownRow.svelte";
  import Stale from "../ui/Stale.svelte";

  let { project }: { project: string } = $props();
  // svelte-ignore state_referenced_locally (the page is keyed by its route: a new project is a new page)
  const live = new Live<Shown[]>((s) => api.shown(project, s));
  live.start();
  onDestroy(() => live.stop());
  const bar = topBar();

  const pages = $derived(live.data || []);
  const unseen = $derived(pages.filter((p) => news(p)).length);

  let ticked = $state.raw<ReadonlySet<string>>(new Set());
  let clicked = ""; // the row whose checkbox was clicked last: a Shift+click's other end
  const chosen = $derived(pages.filter((p) => ticked.has(p.id)));
  // An id that left the list is dropped, not hidden: a later page may draw the same id.
  $effect(() => {
    const there = new Set(pages.map((p) => p.id));
    untrack(() => {
      if ([...ticked].some((id) => !there.has(id))) ticked = new Set([...ticked].filter((id) => there.has(id)));
      if (!there.has(clicked)) clicked = "";
    });
  });

  function tick(id: string, on: boolean, shift: boolean) {
    ticked = pick(ticked, pages.map((p) => p.id), id, on, shift ? clicked : "");
    clicked = id;
  }

  // The list is read again after a failure too: part of the pages may be gone.
  async function remove(ids: string[]) {
    try {
      await api.shownDelete({ project, ids });
    } finally {
      live.read().catch(() => { /* marked stale */ });
    }
  }
</script>

<div class="page" style="--top: {bar.h}px">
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
    <div class="list">
      <div class="bar">
        <label class="all" data-slot="label">
          <Checkbox checked={chosen.length === pages.length || (chosen.length ? "indeterminate" : false)}
            onCheckedChange={(on, d) => { d.cancel(); ticked = new Set(on === true ? pages.map((p) => p.id) : []); }}>
            <CheckboxIndicator />
          </Checkbox>
          Select all
        </label>
        <span class="count small" aria-live="polite">
          {#if chosen.length}{chosen.length} selected · {sizeText(chosen.reduce((sum, p) => sum + p.bytes, 0))}{/if}
        </span>
        <ShownDelete ids={chosen.map((p) => p.id)} {remove} ondeleted={() => (ticked = new Set())} />
      </div>
      <ul class="card rows">
        {#each pages as p (p.id)}
          <ShownRow {project} page={p} ticked={ticked.has(p.id)} onpick={(on, shift) => tick(p.id, on, shift)} />
        {/each}
      </ul>
    </div>
  {/if}
</div>

<style>
  .empty { display: flex; flex-direction: column; gap: 10px; padding: 20px; }
  .empty p { margin: 0; color: var(--muted); }
  /* over the rows' links (1), under the top bar (5); its checkbox stands over the rows' */
  .bar {
    position: sticky; top: var(--top); z-index: 4; display: flex; align-items: center; gap: 14px; padding: 8px 0 8px 17px;
    background: var(--bg);
  }
  .bar .all { align-items: center; gap: 14px; min-height: 32px; color: var(--fg-2); cursor: pointer; white-space: nowrap; }
  .bar .all :global([data-slot="checkbox"]) { margin: 0; }
  .count { flex: 1; min-width: 0; color: var(--muted); font-variant-numeric: tabular-nums; }
  .bar :global(.btn[data-disabled]) { opacity: 0.5; cursor: default; }
  .bar :global(.btn[data-disabled]:hover) { border-color: var(--line-strong); }
  @media (max-width: 860px) {
    .bar .all { min-height: var(--ui-touch); }
    .bar .all :global([data-slot="checkbox"]) { width: 20px; height: 20px; }
    .bar :global(.btn) { height: var(--ui-touch); }
  }
</style>
