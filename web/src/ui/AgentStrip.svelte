<script lang="ts" module>
  import type { AgentRow } from "../client/types";

  // waits is whether an agent waits for the owner: at a dialog (blocked) or on the owner's word (serve's waits).
  const waits = (r: AgentRow) => r.status === "blocked" || !!r.waits;
  const rank = (r: AgentRow) => (waits(r) ? 0 : r.status === "working" ? 1 : 2);

  // stripOf is the running agents as the strip shows them: waiting first, then working, then idle (the rest), each
  // group in serve's order; a stopped agent (or one with no pane) is not running.
  export const stripOf = (rows: AgentRow[]): AgentRow[] =>
    rows.filter((r) => r.status && r.status !== "stopped").sort((a, b) => rank(a) - rank(b));
</script>

<script lang="ts">
  // AgentStrip is a project's running agents as one row of cards, each a link to its console with the agent's role,
  // its task and its status in words; on a narrow screen the row scrolls sideways (the strip's own scroll).
  import { href } from "../lib/route";
  import { WAITING, agentStatusText, dur, roleName, tone } from "../lib/format";
  import { tick } from "../lib/clock.svelte";
  import Dot from "./Dot.svelte";

  let { project, rows }: { project: string; rows: AgentRow[] } = $props();
  const shown = $derived(stripOf(rows));
  const ageOf = (at: number | undefined) => (at ? Math.max(0, Math.max(tick.now, Date.now() / 1000) - at) : undefined);
  function words(r: AgentRow): string {
    if (r.status === "blocked") return agentStatusText(r.status, ageOf(r.since));
    if (r.waits) {
      const age = ageOf(r.waits_since);
      return age ? WAITING + " " + dur(age) : WAITING;
    }
    return agentStatusText(r.status);
  }
</script>

{#if shown.length}
  <ul class="strip" aria-label="Agents">
    {#each shown as r (r.name)}
      <li><a class="card acard" href={href.agent(project, r.name)} data-agent={r.name} data-waits={waits(r) || undefined}>
        <span class="aname mono ell">{r.name}</span>
        <span class="muted small ell">{roleName(r.role)}{#if r.task} · <span class="mono">{r.task}</span>{/if}</span>
        <span class="st small"><Dot tone={waits(r) ? "wait" : tone(r.status)} /><span class="ell">{words(r)}</span></span>
      </a></li>
    {/each}
  </ul>
{:else}
  <p class="muted small none">No agent runs now.</p>
{/if}

<style>
  .strip {
    display: flex; gap: 10px; overflow-x: auto; min-width: 0; max-width: 100%; margin: 0; padding: 0 0 4px;
    list-style: none; overscroll-behavior-x: contain;
  }
  .strip li { flex: 0 0 200px; min-width: 0; display: flex; }
  .acard {
    flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; padding: 10px 12px;
    color: var(--fg); text-decoration: none; min-height: var(--ui-touch);
  }
  .acard[data-waits] { border-color: color-mix(in srgb, var(--wait) 50%, var(--line)); }
  .aname { font-weight: 600; font-size: 13px; }
  .st { display: flex; align-items: center; gap: 6px; min-width: 0; color: var(--fg-2); }
  .acard[data-waits] .st { color: var(--wait); }
  .none { margin: 0; }
</style>
