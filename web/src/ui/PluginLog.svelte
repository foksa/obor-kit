<script lang="ts">
  // PluginLog is the last lines of a plugin's log, the newest at the bottom, read again while it follows. It stops when
  // the reader scrolls up, until they are back at the bottom, and when they press Pause, until they press Follow: the
  // lines under their eyes then stay. Go takes the stored secrets out of every line.
  import { onDestroy } from "svelte";
  import type { PluginLog } from "../client/types";
  import { api } from "../lib/client";
  import { Live } from "../lib/live.svelte";

  let { name }: { name: string } = $props();
  // svelte-ignore state_referenced_locally -- a row is one plugin's for as long as it is shown
  const live = new Live<PluginLog>((sig) => api.pluginLog(name, sig), "", 2000);
  let paused = $state<"" | "scroll" | "button">("");
  let box: HTMLElement | undefined = $state();
  let top = 0; // where the box was scrolled to last

  live.start();
  onDestroy(() => live.stop());

  function pause(how: "scroll" | "button") {
    paused = how;
    live.stop();
  }
  function follow() {
    paused = "";
    live.start();
    toEnd();
  }
  function toEnd() {
    if (!box) return;
    box.scrollTop = box.scrollHeight;
    top = box.scrollTop;
  }
  $effect(() => {
    if (live.data && !paused) toEnd();
  });
  function scrolled() {
    if (!box) return;
    const up = box.scrollTop < top;
    top = box.scrollTop;
    const atEnd = box.scrollHeight - box.clientHeight - top < 8;
    if (!paused && up && !atEnd) pause("scroll");
    else if (paused === "scroll" && atEnd) follow();
  }
</script>

{#if !live.data}
  <p class={live.error ? "bad" : "muted"}>{live.error ? "Could not read the log: " + live.error : "loading…"}</p>
{:else if !live.data.lines.length}
  <p class="muted">Nothing written yet.</p>
{:else}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -- it scrolls by keyboard -->
  <pre class="log" tabindex="0" aria-label="Log of {name}" bind:this={box} onscroll={scrolled}>{#each live.data.lines as line}<bdi>{line}</bdi>{"\n"}{/each}</pre>
{/if}
<div class="foot">
  <span class="small muted">Last 200 lines{paused ? ", paused" : ""}. Older: <code>obor plugin logs {name}</code>{#if live.data && live.error}<span class="bad"> · refresh failed: {live.error}</span>{/if}</span>
  <button class="btn" type="button" onclick={() => (paused ? follow() : pause("button"))}>{paused ? "Follow" : "Pause"}</button>
</div>

<style>
  p { margin: 0; overflow-wrap: anywhere; }
  .bad { color: var(--bad); }
  .log { margin: 0; max-height: 360px; overflow-y: auto; overscroll-behavior: contain; padding: 10px 12px; border-radius: 8px;
    border: 1px solid var(--line); background: var(--bg); font: 12px/1.6 var(--mono); color: var(--fg-2); white-space: pre-wrap; overflow-wrap: anywhere; }
  .foot { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; border-top: 1px solid var(--line-soft); padding-top: 12px; }
  .foot > span { flex: 1 1 180px; min-width: 0; overflow-wrap: anywhere; }
  @media (max-width: 700px) { .foot .btn { flex: 1 1 130px; height: var(--ui-touch); } .foot > span { flex-basis: 100%; } }
</style>
