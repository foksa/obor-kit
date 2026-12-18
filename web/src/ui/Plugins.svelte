<script lang="ts">
  // Plugins is the Settings page's plugin section: what keeps the list from being read or run from here, a row per plugin
  // in the list's order, and the command that adds one. at names the plugin whose row it opens at, at its log with log.
  import { tick } from "svelte";
  import { scrollClear } from "../lib/jump";
  import type { PluginStore } from "../lib/pluginstore.svelte";
  import Command from "./Command.svelte";
  import PluginRow from "./PluginRow.svelte";

  let { store, at = "", log = false }: { store: PluginStore; at?: string; log?: boolean } = $props();
  const a = $derived(store.live.data);

  let section: HTMLElement | undefined = $state();
  let jumped = false;
  $effect(() => {
    if (jumped || !at || !a || !section) return;
    jumped = true;
    if (!a.plugins.some((p) => p.name === at)) return;
    const form = store.form(at);
    form.open = true;
    if (log) form.tab = "log";
    void tick().then(() => {
      const row = section?.querySelector<HTMLElement>(`[data-plugin="${CSS.escape(at)}"]`);
      if (row) scrollClear(row);
    });
  });
</script>

<div class="plugins" bind:this={section}>
  {#if !a}
    <p class={store.live.error ? "none bad" : "none muted"}>{store.live.error ? "Could not load the plugins: " + store.live.error : "loading…"}</p>
  {:else}
    {#if a.error}
      <div class="banner bad"><p><strong>The plugin list does not load.</strong> <bdi>{a.error}</bdi>. Plugins that run keep running.</p></div>
    {/if}
    {#if a.runner === "other"}
      <div class="banner info"><p><strong>Another obor web runs the plugins</strong>{a.runner_pid ? ` (pid ${a.runner_pid})` : ""}. Changes here reach it.</p></div>
    {:else if a.runner === "none" && a.plugins.some((p) => p.enabled)}
      <div class="banner wait"><p><strong>Nothing runs the plugins now.</strong> If this stays, obor web's own log says why.</p></div>
    {/if}
    {#if a.plugins.length}
      <div class="card">
        {#each a.plugins as p (p.name)}<PluginRow {p} {store} />{/each}
      </div>
    {/if}
    <div class="card add">
      <div><strong>{a.plugins.length || a.error ? "Add a plugin" : "Add your first plugin"}</strong> <span class="small muted">in a terminal tab on this machine</span></div>
      <Command text="obor plugin add " placeholder="<directory or git repository>" />
      <p class="small muted">A plugin is a program that runs as you, and obor web has no login. So obor adds, updates and removes one only in a terminal, where you see what it runs before it runs.</p>
    </div>
  {/if}
</div>

<style>
  .plugins { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
  p { margin: 0; min-width: 0; overflow-wrap: anywhere; }
  .none.bad { color: var(--bad); }
  .banner strong { color: var(--c); }
  .add { display: flex; flex-direction: column; gap: 8px; padding: 14px 16px; }
</style>
