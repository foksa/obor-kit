<script lang="ts" module>
  import type { Waiting } from "../client/types";

  // actOf is what a waiting agent's row offers: Resume for a lane worker that waits on the owner's word (interrupted,
  // not at a dialog), Answer for the rest (its console brings the Answer panel up while the agent is blocked).
  export const actOf = (w: Waiting): "Answer" | "Resume" =>
    w.role === "worker" && !w.blocked && !!w.waits ? "Resume" : "Answer";
</script>

<script lang="ts">
  // WaitRow is one agent waiting for the owner in a project's "Needs you": the agent, its role and lane, since when,
  // its note (the pane's, or serve's why), and the one action, a link to its console.
  import { href } from "../lib/route";
  import { roleName } from "../lib/format";
  import Dot from "./Dot.svelte";
  import AgentLink from "./AgentLink.svelte";
  import Note from "./Note.svelte";
  import Rel from "./Rel.svelte";

  let { project, w }: { project: string; w: Waiting } = $props();
  const act = $derived(actOf(w));
  const since = $derived(w.since || w.waits_since);
  const note = $derived(w.note || w.waits_why || "");
</script>

<div class="wrow" data-agent={w.agent}>
  <div class="whead">
    <Dot tone="wait" title="waiting for you" />
    <AgentLink {project} agent={w.agent} />
    <span class="muted small">{roleName(w.role)}{#if w.lane} · <span class="mono">{w.lane}</span>{/if}</span>
    <span class="end">
      {#if since}<span class="muted small"><Rel at={since} mode="for" /></span>{/if}
      <a class="btn sm primary" href={href.agent(project, w.agent)}>{act}</a>
    </span>
  </div>
  <Note text={note} />
</div>

<style>
  .wrow { padding: 14px 16px; border-bottom: 1px solid var(--line-soft); display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .wrow:last-child { border-bottom: 0; }
  .whead { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; min-width: 0; }
  .end { display: inline-flex; align-items: center; gap: 10px; margin-left: auto; }
  .end .btn { display: inline-flex; align-items: center; min-height: var(--ui-touch); }
  @media (min-width: 701px) { .end .btn { min-height: 0; } }
</style>
