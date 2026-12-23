<script lang="ts">
  // ShownFrame is an HTML file an agent showed, in a frame that cannot reach obor web: sandboxed with scripts alone (no
  // origin of its own, so no page, storage or API of obor web; no top navigation, tab, form, dialog or download), its text
  // the srcdoc behind lib/shown's policy, and obor web's own frame-src keeps it from another address. obor web listens to no
  // message from it. WebKit still lets its script take the tab back in its history, which shows the page nothing. The bar
  // with the agent's name is outside the frame, where the page cannot draw. A new revision is a new frame: a changed srcdoc
  // would add a step to the browser's Back.
  import { framed } from "../lib/shown";
  import ShownIcon from "./ShownIcon.svelte";

  let { html, agent, rev }: { html: string; agent: string; rev: number } = $props();
  const name = $derived(agent ? `Page made by ${agent}` : "Page shown with obor show");
</script>

<section class="sframe" aria-label={name}>
  <div class="bar">
    <ShownIcon kind="html" />
    <span>{#if agent}Page made by <span class="mono">{agent}</span>{:else}{name}{/if}</span>
    <span class="not">not part of obor web · no network</span>
  </div>
  {#key rev}<iframe title={name} sandbox="allow-scripts" srcdoc={framed(html)}></iframe>{/key}
</section>

<style>
  .sframe {
    display: flex; flex-direction: column; height: calc(100vh - var(--top, 64px) - 32px); height: calc(100dvh - var(--top, 64px) - 32px);
    min-height: 320px; border: 2px solid var(--line-strong); border-radius: 10px; overflow: hidden;
  }
  .bar {
    flex: none; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; padding: 8px 12px; font-size: 12px;
    color: var(--fg-2); background: var(--surface-3); border-bottom: 1px solid var(--line-strong);
  }
  .not { margin-left: auto; color: var(--muted); }
  /* a page that sets no colours is drawn as on an empty browser tab, in the dark theme too */
  iframe { flex: 1; min-height: 0; width: 100%; border: 0; background: var(--ui-page); color-scheme: light; }
  @media (max-width: 860px) { .sframe { margin: 0 -8px; height: calc(100vh - var(--top, 64px) - 16px); height: calc(100dvh - var(--top, 64px) - 16px); } }
</style>
