<script lang="ts">
  // PluginManage is what a plugin is (where it comes from, what it runs, what its author says it needs) and the commands
  // that update, restart and remove it, to copy: obor web runs none of them.
  import type { PluginRow } from "../client/types";
  import Command from "./Command.svelte";

  let { p }: { p: PluginRow } = $props();
  const needs = $derived(([["Programs", p.needs.programs], ["Network", p.needs.network], ["obor", p.needs.obor]] as const)
    .filter(([, items]) => items.length));
</script>

{#snippet fact(name: string, value: string, after = "")}
  <dt class="small muted">{name}</dt>
  <dd><bdi class="mono small">{value}</bdi>{#if after}<span class="small">{after}</span>{/if}</dd>
{/snippet}

<dl>
  {@render fact("Source", p.source)}
  {#if p.path}{@render fact("Directory", p.path)}{/if}
  {#if !p.linked}
    {#if p.ref}{@render fact("Follows", p.ref)}{:else}<dt class="small muted">Follows</dt><dd class="small">the default branch</dd>{/if}
    {@render fact("Commit", (p.commit ?? "").slice(0, 12), p.commit_date ? " · " + p.commit_date : "")}
  {/if}
  {#if p.run}{@render fact("Runs", p.run)}{/if}
</dl>
{#if p.manifest_error}<p class="small bad"><bdi>{p.manifest_error}</bdi></p>{/if}
{#if p.linked}
  <div class="banner wait"><p><strong>No fixed version.</strong> It runs whatever is in that directory at each start.{#if p.project}{" "}It lies inside the project <strong><bdi>{p.project}</bdi></strong>, whose agents can change it.{/if}</p></div>
{/if}
{#if !p.manifest_error}
  <section>
    <h3>The author says it needs</h3>
    {#if needs.length}
      <dl>{#each needs as [name, items] (name)}{@render fact(name, items.join(", "), items.includes("events --all") && name === "obor" ? " · every project’s events" : "")}{/each}</dl>
    {:else}<p class="small">Nothing named.</p>{/if}
    <p class="small muted">obor shows this and does not enforce it. The plugin runs as you: it can read your files, reach any address and run obor.</p>
    {#if p.warnings.length}<p class="small muted">In its manifest: <bdi>{p.warnings.join("; ")}</bdi></p>{/if}
  </section>
{/if}
<section>
  <h3>In a terminal tab on this machine</h3>
  {#if !p.linked}
    <Command text="obor plugin update {p.name}" />
    <p class="small muted">Shows what changed and asks before anything new runs.</p>
  {/if}
  <Command text="obor plugin restart {p.name}" />
  <Command text="obor plugin remove {p.name}" />
  <p class="small muted">Deletes its {p.linked ? "settings and data, not your directory" : "code, settings and data"}. Add <code>--keep-data</code> to keep the data.</p>
</section>

<style>
  dl { margin: 0; display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 6px 12px; }
  dd { margin: 0; min-width: 0; overflow-wrap: anywhere; }
  section { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  h3 { margin: 0; font-size: 13px; }
  p { margin: 0; min-width: 0; overflow-wrap: anywhere; }
  .bad { color: var(--bad); }
  .banner p > strong:first-child { color: var(--c); }
  @media (max-width: 700px) { dl { grid-template-columns: 92px minmax(0, 1fr); } }
</style>
