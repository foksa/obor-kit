<script lang="ts">
  // AgentHeader is the console's head: back to the project, the agent's name with its status dot (the button that opens
  // the AgentPicker, with a badge counting the other agents waiting in every project, from the list feed), one status line
  // (role class, task chip and lane for a lane agent, the status in words with its age, and the status read's
  // staleness), and Interrupt while it can (canInterruptNow: two taps on a touch screen, one click elsewhere).
  // Interrupt's send goes on the page's Writes, beside the slot's.
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import type { AgentRow } from "../client/types";
  import { agentWords, waitingOthers } from "../lib/agents";
  import { tick } from "../lib/clock.svelte";
  import { canInterruptNow, submit } from "../lib/console";
  import { feed } from "../lib/feed.svelte";
  import { href } from "../lib/route";
  import { callId, emptyWrites, unresolved, type Target, type Write, type Writes } from "../lib/writes";
  import AgentPicker from "./AgentPicker.svelte";
  import Dot from "./Dot.svelte";
  import TaskLink from "./TaskLink.svelte";

  interface Props {
    project: string;
    agent: string;
    row: AgentRow | null;
    write: Write;
    lane?: string;
    stale?: string;
    writes?: Writes;
    newId?: () => string;
  }

  let {
    project, agent, row, write, lane = "", stale = "", writes = $bindable(emptyWrites()), newId = callId,
  }: Props = $props();

  const ARM_MS = 3000; // a first tap on a touch screen arms Interrupt this long
  const touch = new MediaQuery("pointer: coarse");

  const status = $derived(row?.status || "");
  const words = $derived(agentWords(row, tick.now));

  const waiting = $derived(waitingOthers(feed.items, project, agent));
  const switchLabel = $derived(
    `Switch agent: ${agent}` + (waiting ? `, ${waiting} other${waiting === 1 ? "" : "s"} waiting` : ""),
  );

  const interruptTo: Target = $derived({ kind: "interrupt", agent });
  let armed = $state(false);
  let disarm: ReturnType<typeof setTimeout> | undefined;
  function interrupt() {
    if (touch.current && !armed) {
      armed = true;
      disarm = setTimeout(() => (armed = false), ARM_MS);
      return;
    }
    clearTimeout(disarm);
    armed = false;
    void submit(() => writes, (w) => (writes = w), write, interruptTo, "", newId());
  }
</script>

<header class="ahead">
  <a class="back btn ghost" href={href.project(project)} aria-label="Back to {project}">
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M10 3L5 8l5 5"></path></svg>
  </a>
  <div class="who">
    <h1 class="name mono"><AgentPicker {project} {agent} label={switchLabel} class="switch"><Dot state={status || "idle"} title={words} />{agent}{#if waiting}<span class="waiting" aria-hidden="true">{waiting}</span>{/if}</AgentPicker></h1>
    <p class="sline small">
      {#if row}<span class="muted">{row.role}</span>{/if}
      {#if row?.task}<TaskLink {project} task={row.task} chip />{/if}
      {#if lane}<span class="muted">lane <span class="mono">{lane}</span></span>{/if}
      <span class="words" data-status={status || undefined} title={row?.note || undefined}>{words}</span>
      {#if stale}<span class="stale" role="status">status stale: {stale}</span>{/if}
    </p>
  </div>
  <div class="acts">
    {#if canInterruptNow(row)}
      <Button class="btn interrupt" data-armed={armed ? "" : undefined} disabled={unresolved(writes, interruptTo)}
        onclick={interrupt} pendingAnnouncement="Interrupting">{armed ? "Tap again to interrupt" : "Interrupt"}</Button>
    {/if}
  </div>
</header>

<style>
  .ahead { display: flex; align-items: center; gap: 10px; min-width: 0; padding: 8px 12px; min-height: 60px; }
  .back { width: var(--ui-touch); height: var(--ui-touch); padding: 0; flex: none; }
  .who { display: flex; flex-direction: column; gap: 2px; min-width: 0; flex: 1; }
  .name { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 16px; font-weight: 600; min-width: 0; }
  .name :global(.switch) {
    display: inline-flex; align-items: center; gap: 8px; min-width: 0; max-width: 100%; padding: 2px 6px; margin-left: -6px;
    border: 0; border-radius: 7px; background: transparent; color: inherit; font: inherit; cursor: pointer;
  }
  .name :global(.switch:hover), .name :global(.switch[data-open]) { background: var(--surface-2); }
  .waiting {
    font: 600 11px var(--sans); padding: 1px 7px; border-radius: 999px; color: var(--wait);
    background: color-mix(in srgb, var(--wait) var(--tint), transparent);
  }
  .sline { display: flex; align-items: center; gap: 4px 8px; margin: 0; min-width: 0; white-space: nowrap; overflow: hidden; }
  .words { color: var(--fg-2); }
  .words[data-status="blocked"] { color: var(--wait); }
  .stale { color: var(--wait); overflow: hidden; text-overflow: ellipsis; }
  .acts { display: flex; align-items: center; gap: 6px; flex: none; }
  .acts :global(.btn.interrupt[data-armed]) { border-color: var(--bad); color: var(--bad); }
  @media (min-width: 701px) {
    .back { display: none; }
    .ahead { min-height: 0; padding: 12px 0 8px; }
  }
  @media (pointer: coarse) { .acts :global(.btn.interrupt) { height: var(--ui-touch); } }
</style>
