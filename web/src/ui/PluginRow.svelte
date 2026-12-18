<script lang="ts">
  // PluginRow is one plugin: its switch, what its author calls it, its state with obor's reason and what to do about it,
  // and, open, its settings, its log and what it is. Every text of the author is plain text in an element of its own.
  import type { PluginRow } from "../client/types";
  import type { PluginStore, Tab } from "../lib/pluginstore.svelte";
  import { reasonPieces, stateTone } from "../lib/plugins";
  import Command from "./Command.svelte";
  import Pieces from "./Pieces.svelte";
  import Pill from "./Pill.svelte";
  import PluginForm from "./PluginForm.svelte";
  import PluginLog from "./PluginLog.svelte";
  import PluginManage from "./PluginManage.svelte";
  import Segmented from "./Segmented.svelte";
  import Toggle from "./Toggle.svelte";

  let { p, store }: { p: PluginRow; store: PluginStore } = $props();
  const f = $derived(store.form(p.name));
  const tone = $derived(stateTone(p.state));
  const version = $derived(p.linked ? "linked" : p.version);
  const tabs: [Tab, string][] = [["settings", "Settings"], ["log", "Log"], ["manage", "Manage"]];

  function showLog() {
    f.open = true;
    f.tab = "log";
  }
</script>

<div class="row t-{tone}" class:needs={p.needs_you} data-plugin={p.name} data-state={p.state}>
  <div class="main">
    <span class="switch"><Toggle checked={f.switching ?? p.enabled} label={p.name} disabled={f.switching !== null} onchange={(on) => store.enable(p, on)} /></span>
    <div class="what">
      <div><strong><bdi>{p.name}</bdi></strong>{#if version}{" "}<bdi class="small muted mono">{version}</bdi>{/if}{#if f.count(p)}{" "}<span class="small unsaved">unsaved changes</span>{/if}</div>
      {#if p.description}<div class="desc small muted"><bdi>{p.description}</bdi></div>{/if}
    </div>
    <div class="state" aria-live="polite">
      <div><Pill text={p.state} {tone} /></div>
      {#if p.reason}<span class="reason small muted"><Pieces pieces={reasonPieces(p.reason, p.settings)} /></span>{/if}
    </div>
    <button class="btn open" class:ghost={!f.open} type="button" aria-expanded={f.open} aria-controls="plugin-{p.name}"
      aria-label="{f.open ? 'Done' : 'Open'}, {p.name}" onclick={() => (f.open = !f.open)}>{f.open ? "Done" : "Open"}</button>
  </div>

  {#if f.switchError}<div class="note"><div class="banner bad" role="alert"><p>{f.switchError}</p></div></div>{/if}
  {#if p.missing_program}
    <div class="note"><div class="banner bad"><p>Install <code><bdi>{p.missing_program}</bdi></code> in one of the directories obor web looks in, then switch the plugin off and on.{#if p.program_path}{" "}They are: <span class="mono small">{p.program_path}</span>{/if}</p></div></div>
  {:else if p.state === "failing"}
    <div class="note"><div class="banner bad">
      <p>{#if p.last_line}Last line: <bdi class="mono small">{p.last_line}</bdi>{:else}It wrote no output.{/if}</p>
      <button class="btn" type="button" onclick={showLog}>Show the log</button>
    </div></div>
  {:else if p.state === "changed on disk"}
    <div class="note">
      <div class="banner bad"><p>obor does not run code you did not approve. This fetches the files again and asks you:</p></div>
      <Command text="obor plugin update {p.name}" />
    </div>
  {/if}

  {#if f.open}
    <div class="panel" id="plugin-{p.name}">
      <Segmented label="What to show of {p.name}" options={tabs} value={f.tab} onchange={(v) => (f.tab = v as Tab)} />
      {#if f.tab === "settings"}<PluginForm {p} {store} />
      {:else if f.tab === "log"}<PluginLog name={p.name} />
      {:else}<PluginManage {p} />{/if}
    </div>
  {/if}
</div>

<style>
  .row { border-top: 1px solid var(--line-soft); }
  .row:first-child { border-top: 0; border-top-left-radius: 9px; border-top-right-radius: 9px; }
  .row:last-child { border-bottom-left-radius: 9px; border-bottom-right-radius: 9px; }
  .t-wait { --c: var(--wait); } .t-bad { --c: var(--bad); }
  .needs { box-shadow: inset 3px 0 0 var(--c); }
  .main { display: grid; grid-template-columns: 34px minmax(0, 1fr) minmax(0, 290px) auto; gap: 14px; align-items: start; padding: 12px 16px; }
  .what, .state { min-width: 0; overflow-wrap: anywhere; }
  .desc { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; }
  .unsaved { color: var(--accent); white-space: nowrap; }
  .state { display: flex; flex-direction: column; gap: 4px; }
  .open { height: 28px; width: 64px; }
  .note { display: flex; flex-direction: column; gap: 8px; padding: 0 16px 14px; }
  .note p { flex: 1 1 240px; min-width: 0; margin: 0; overflow-wrap: anywhere; }
  .panel { display: flex; flex-direction: column; align-items: stretch; gap: 14px; padding: 14px 16px 16px;
    border-top: 1px solid var(--line-soft); background: var(--sunk); border-bottom-left-radius: inherit; border-bottom-right-radius: inherit; }
  .needs .panel { margin-left: 3px; }
  .panel > :global(.ui-seg) { align-self: flex-start; background: var(--surface-2); }
  @media (max-width: 700px) {
    .main { grid-template-columns: minmax(0, 1fr) auto; grid-template-areas: "what switch" "state state" "open open"; gap: 10px; padding: 12px 14px; }
    .switch { grid-area: switch; }
    .what { grid-area: what; }
    .state { grid-area: state; }
    .open { grid-area: open; width: 100%; }
    .open, .note .btn { height: var(--ui-touch); }
    .open.ghost { border-color: var(--line-strong); background: var(--surface-2); color: var(--fg); }
    .desc { -webkit-line-clamp: 3; line-clamp: 3; }
    .note { padding: 0 14px 12px; }
    .note .btn { width: 100%; }
    .panel { padding: 14px; }
    .panel > :global(.ui-seg) { align-self: stretch; flex-wrap: nowrap; }
    .panel > :global(.ui-seg [data-slot="segmented-control-item"]) { flex: 1 1 0; height: 40px; padding: 0 4px; font-size: 13px; }
  }
</style>
