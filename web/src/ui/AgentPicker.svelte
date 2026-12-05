<script lang="ts" module>
  import type { AgentRow, Attention } from "../client/types";

  // Waiting is the agents serve says wait for the owner: the list feed's attention items of kind waiting, keyed by
  // project and agent (waitingOf). Serve decides it; the page never reads it off a row's status.
  export type Waiting = Set<string>;
  const key = (project: string, agent: string) => project + "\n" + agent;

  export function waitingOf(items: Attention[]): Waiting {
    return new Set(items.filter((a) => a.kind === "waiting" && a.agent).map((a) => key(a.project, a.agent!)));
  }

  const waits = (r: AgentRow, w: Waiting) => w.has(key(r.project || "", r.name));

  // Group is where an agent sits in the picker and the sidebar: waiting for the owner (serve's attention item), then by
  // its pane's status working, idle (any other status a running pane has) or stopped (no pane).
  export type Group = "waiting" | "working" | "idle" | "stopped";
  const ORDER: Group[] = ["waiting", "working", "idle", "stopped"];

  export function groupOf(r: AgentRow, w: Waiting): Group {
    if (waits(r, w)) return "waiting";
    if (!r.status || r.status === "stopped") return "stopped";
    return r.status === "working" ? "working" : "idle";
  }

  // waitWord is a waiting agent's word beside its name: "dialog" when its pane is blocked at a prompt, "waits"
  // otherwise (a wait on the owner); "" for an agent that does not wait.
  export function waitWord(r: AgentRow, w: Waiting): string {
    if (!waits(r, w)) return "";
    return r.status === "blocked" ? "dialog" : "waits";
  }

  // dotState is an agent's status dot: a waiting agent's dialog is the needs-you colour, any other wait the waiting
  // one; otherwise its pane's status.
  export function dotState(r: AgentRow, w: Waiting): string {
    if (waits(r, w)) return r.status === "blocked" ? "blocked" : "waiting";
    return r.status || "stopped";
  }

  // sortAgents is rows in their groups' order (waiting, working, idle, stopped), each group in the feed's order.
  export function sortAgents(rows: AgentRow[], w: Waiting): AgentRow[] {
    return ORDER.flatMap((g) => rows.filter((r) => groupOf(r, w) === g));
  }

  // agentsOf is the project's rows of the feed (none read yet: none).
  export const agentsOf = (rows: AgentRow[] | null, project: string): AgentRow[] =>
    (rows || []).filter((r) => r.project === project);

  // waitingOthers counts the agents waiting in every project (serve's attention items), the shown one left out.
  export function waitingOthers(items: Attention[], project: string, agent: string): number {
    return items.filter((a) => a.kind === "waiting" && a.agent && !(a.project === project && a.agent === agent)).length;
  }

  // matches is whether a filter (lower case, trimmed; "": everything) finds the row by its name, role, task or project.
  function matches(r: AgentRow, q: string): boolean {
    if (!q) return true;
    return [r.name, r.role, r.task || "", r.project || ""].some((f) => f.toLowerCase().includes(q));
  }

  // findAgent is the agent a jump text names: its exact name (any case) in the shown project, then in any project, then
  // the one agent whose name holds the text; null when none or more than one does.
  export function findAgent(rows: AgentRow[] | null, text: string, project: string): AgentRow | null {
    const q = text.trim().toLowerCase();
    if (!q) return null;
    const all = rows || [];
    const named = all.filter((r) => r.name.toLowerCase() === q);
    const exact = named.find((r) => r.project === project) || named[0];
    if (exact) return exact;
    const some = all.filter((r) => r.name.toLowerCase().includes(q));
    return some.length === 1 ? some[0] : null;
  }
</script>

<script lang="ts">
  // AgentPicker is the switcher: a filter, then the shown project's agents grouped (Waiting for you with the word,
  // Working, Idle, Stopped) and the other projects' waiting agents (any of their agents the filter names, too). Picking
  // one opens its console URL; Enter in the filter opens the first one shown. A Drawer on a phone, a Popover beside its
  // trigger elsewhere; the trigger's content is the children snippet. The rows and who waits are the list feed's, held
  // by the shell.
  import type { Snippet } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Drawer, DrawerBackdrop, DrawerContent, DrawerTitle, DrawerTrigger } from "@ui-sdk/svelte/drawer";
  import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@ui-sdk/svelte/popover";
  import { feed } from "../lib/feed.svelte";
  import { go } from "../lib/router.svelte";
  import { href } from "../lib/route";
  import { roleName } from "../lib/format";
  import Dot from "./Dot.svelte";
  import TextField from "./TextField.svelte";

  interface Props {
    project: string;
    agent?: string;
    label?: string;
    class?: string;
    children: Snippet;
  }

  let { project, agent = "", label = undefined, class: cls = "", children }: Props = $props();

  const narrow = new MediaQuery("max-width: 700px");
  let open = $state(false);
  let filter = $state("");
  $effect(() => {
    if (!open) filter = "";
  });

  const TITLES: Record<Group, string> = { waiting: "Waiting for you", working: "Working", idle: "Idle", stopped: "Stopped" };
  const q = $derived(filter.trim().toLowerCase());
  const waiting = $derived(waitingOf(feed.items));
  const groups = $derived.by(() => {
    const mine = agentsOf(feed.rows, project).filter((r) => matches(r, q));
    return ORDER.map((g) => ({ g, title: TITLES[g], rows: mine.filter((r) => groupOf(r, waiting) === g) }))
      .filter((x) => x.rows.length);
  });
  const others = $derived(sortAgents(
    (feed.rows || []).filter((r) => r.project !== project && (q ? matches(r, q) : groupOf(r, waiting) === "waiting")), waiting,
  ));
  const first = $derived(groups[0]?.rows[0] || others[0]);

  function pick(e: SubmitEvent) {
    e.preventDefault();
    if (!first) return;
    open = false;
    go(href.agent(first.project || project, first.name));
  }
</script>

{#snippet row(r: AgentRow)}
  {@const word = waitWord(r, waiting)}
  <li>
    <a class="pick" href={href.agent(r.project || project, r.name)} aria-current={r.project === project && r.name === agent ? "page" : undefined}
      onclick={() => (open = false)}>
      <Dot state={dotState(r, waiting)} />
      <span class="nm mono ell">{r.name}</span>
      {#if word}<span class="word">{word}</span>{/if}
      <span class="meta ell">{r.project !== project ? r.project + " · " : ""}{roleName(r.role)}{r.task ? " · " + r.task : ""}</span>
    </a>
  </li>
{/snippet}

{#snippet body()}
  <form class="filter" onsubmit={pick}>
    <TextField bind:value={filter} label="Filter agents" placeholder="Filter agents, or any project" />
  </form>
  <div class="groups">
    {#each groups as x (x.g)}
      <section data-group={x.g}>
        <h3 class="lbl">{x.title}</h3>
        <ul>{#each x.rows as r (r.name)}{@render row(r)}{/each}</ul>
      </section>
    {/each}
    {#if others.length}
      <section data-group="others">
        <h3 class="lbl">Other projects</h3>
        <ul>{#each others as r (r.project + "/" + r.name)}{@render row(r)}{/each}</ul>
      </section>
    {/if}
    {#if !groups.length && !others.length}
      <p class="none">{feed.rows === null ? feed.error || "Reading the agents…" : q ? "No agent matches." : "No agents here."}</p>
    {/if}
  </div>
{/snippet}

<!-- The panel is mounted on the body, so a trigger inside a heading never holds the list in its text. -->
{#if narrow.current}
  <Drawer bind:open container={document.body}>
    <DrawerTrigger class={cls} aria-label={label}>{@render children()}</DrawerTrigger><DrawerBackdrop /><DrawerContent class="agent-picker">
      <DrawerTitle class="lbl">Agents</DrawerTitle>
      {@render body()}
    </DrawerContent>
  </Drawer>
{:else}
  <Popover bind:open container={document.body}>
    <PopoverTrigger class={cls} aria-label={label}>{@render children()}</PopoverTrigger><PopoverContent class="agent-picker" side="bottom" align="start">
      <PopoverTitle class="lbl">Agents</PopoverTitle>
      {@render body()}
    </PopoverContent>
  </Popover>
{/if}

<style>
  :global(.agent-picker[data-slot="popover-content"]) { width: 340px; max-height: min(70vh, 520px); }
  :global(.agent-picker[data-slot="drawer-content"]) { max-height: 85dvh; padding: 16px 16px calc(16px + env(safe-area-inset-bottom)); }
  :global(.agent-picker) { display: flex; flex-direction: column; gap: 10px; }
  .filter { flex: none; }
  .groups { display: flex; flex-direction: column; gap: 10px; overflow-y: auto; min-height: 0; }
  section { display: flex; flex-direction: column; gap: 2px; }
  h3 { margin: 0; padding: 0 8px 2px; }
  ul { list-style: none; margin: 0; padding: 0; }
  .pick {
    display: flex; align-items: center; gap: 8px; min-height: 32px; padding: 0 8px; border-radius: 7px;
    color: var(--fg-2); font-size: 13px; min-width: 0;
  }
  .pick:hover, .pick:focus-visible { background: var(--surface-3); color: var(--fg); text-decoration: none; }
  .pick[aria-current] { background: var(--surface-3); color: var(--fg); font-weight: 500; }
  .nm { flex: none; max-width: 60%; }
  .word { color: var(--wait); font-size: 12px; }
  .meta { margin-left: auto; color: var(--muted); font-size: 12px; }
  .none { margin: 0; padding: 4px 8px; color: var(--muted); font-size: 12px; }
  @media (pointer: coarse) { .pick { min-height: var(--ui-touch); } }
</style>
