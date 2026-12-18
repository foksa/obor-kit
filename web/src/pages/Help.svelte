<script lang="ts">
  // The Help page: the first steps, how to install obor and set up a project (the kit's README, read by obor web at each
  // request), then every obor command by group with a filter box (the table `obor help` prints).
  import { onDestroy, tick } from "svelte";
  import { api } from "../lib/client";
  import { scrollClear } from "../lib/jump";
  import type { Help } from "../client/types";
  import HelpView from "../ui/HelpView.svelte";

  // section is the README section the page opens at, by its title ("": its top).
  let { section = "" }: { section?: string } = $props();

  let help: Help | null = $state(null);
  let error = $state("");
  const ctl = new AbortController();
  api.help(ctl.signal).then((h) => (help = h), (e) => { if (!ctl.signal.aborted) error = String(e?.message || e); });
  onDestroy(() => ctl.abort());
  $effect(() => {
    if (help && section) void tick().then(() => { const el = document.getElementById(section); if (el) scrollClear(el); });
  });
</script>

<div class="page">
  <div class="page-head"><h1>Help</h1><span class="small muted">the first steps, how to set up a project, and every obor command</span></div>
  {#if help}<HelpView {help} />
  {:else}<p class={error ? "failed" : "loading"}>{error ? "Could not load the help: " + error : "loading…"}</p>{/if}
</div>
