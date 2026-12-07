<script lang="ts">
  // AgentHeader is the console's head: back to the project, the agent's name with its status dot (the button that opens
  // the AgentPicker, with a badge counting the other agents waiting in every project, from the list feed), one status line
  // (role class, task chip and lane for a lane agent, the status in words with its age, and the status read's
  // staleness), Interrupt while it can (canInterruptNow: two taps on a touch screen, one click elsewhere) and the ⋯
  // menu (how the screen is read, copy the screen's shown rows as text, the "Reflow paragraphs" switch, the "Show its
  // input box" switch while the screen has one, the other view). Interrupt's send goes on the page's Writes, beside the
  // slot's. The reflow switch binds `reflow` and keeps the choice in this browser; the input box switch binds `show`
  // (ScreenView's, for this page's life). Copy screen writes what `copy` gives (ScreenView's, bound out: the screen on
  // view as it is drawn, the held one while scrolled up) and is off while no screen view is there to copy. Copy last
  // 200 lines writes the pane's last 200 lines as text, read when taken (the screen route's text read, scrollback
  // included): what the terminal's selection cannot reach.
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import {
    Menu, MenuCheckboxItem, MenuContent, MenuGroup, MenuGroupLabel, MenuItem, MenuItemIndicator, MenuTrigger,
  } from "@ui-sdk/svelte/menu";
  import type { AgentRow } from "../client/types";
  import { agentWords, waitingOthers } from "../lib/agents";
  import { tick } from "../lib/clock.svelte";
  import { api } from "../lib/client";
  import { canInterruptNow, submit } from "../lib/console";
  import { feed } from "../lib/feed.svelte";
  import { href, type AgentView } from "../lib/route";
  import { saveReflow, screenLine, type Screen } from "../lib/screen";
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
    screen?: Screen | null;
    view?: AgentView;
    writes?: Writes;
    newId?: () => string;
    reflow?: boolean;
    show?: boolean;
    copy?: (() => string) | null;
  }

  let {
    project, agent, row, write, lane = "", stale = "", screen = null, view = undefined,
    writes = $bindable(emptyWrites()), newId = callId, reflow = $bindable(true),
    show = $bindable(false), copy = null,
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

  function act(value: string) {
    if (value === "copy" && copy) void navigator.clipboard?.writeText(copy());
    if (value === "lines") void copyLines().catch(() => {});
  }

  // copyLines copies the pane's last copyLineCount lines, read now; where the clipboard takes a pending item (Safari
  // takes a write only within the tap) the read goes in as one
  const copyLineCount = 200;
  async function copyLines() {
    const text = api.screen(project, agent, undefined, copyLineCount).then((s) => s.text);
    if (typeof ClipboardItem !== "undefined" && navigator.clipboard?.write) {
      const blob = text.then((t) => new Blob([t], { type: "text/plain" }));
      await navigator.clipboard.write([new ClipboardItem({ "text/plain": blob })]);
      return;
    }
    await navigator.clipboard?.writeText(await text);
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
    <Menu onAction={act} presentation="auto">
      <MenuTrigger class="btn ghost more" aria-label="More for {agent}">⋯</MenuTrigger>
      <MenuContent>
        <MenuGroup>
          {#if screen}<MenuGroupLabel class="form">{screenLine(screen)}</MenuGroupLabel>{/if}
          <MenuItem value="copy" disabled={screen === null || !copy}>Copy screen</MenuItem>
          <MenuItem value="lines">Copy last 200 lines</MenuItem>
          <MenuCheckboxItem value="reflow" bind:checked={reflow} onCheckedChange={saveReflow}>
            <MenuItemIndicator keepMounted>
              <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M3 8.5l3 3 7-7"></path></svg>
            </MenuItemIndicator>
            Reflow paragraphs
          </MenuCheckboxItem>
          {#if screen?.chrome}
            <MenuCheckboxItem value="show" bind:checked={show}>
              <MenuItemIndicator keepMounted>
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M3 8.5l3 3 7-7"></path></svg>
              </MenuItemIndicator>
              Show its input box
            </MenuCheckboxItem>
          {/if}
        </MenuGroup>
        <MenuItem>
          {#snippet render({ props })}
            {#if view === "history"}<a {...props} href={href.agent(project, agent, "screen")}>Screen</a>
            {:else}<a {...props} href={href.agent(project, agent, "history")}>History</a>{/if}
          {/snippet}
        </MenuItem>
      </MenuContent>
    </Menu>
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
  :global(.form[data-slot="menu-group-label"]) { color: var(--muted); font-size: 12px; font-weight: 400; }
  .acts :global(.btn.interrupt[data-armed]) { border-color: var(--bad); color: var(--bad); }
  .acts :global(.btn.more) { width: var(--ui-touch); height: var(--ui-touch); padding: 0; font-size: 18px; }
  @media (min-width: 701px) {
    .back { display: none; }
    .ahead { min-height: 0; padding: 12px 0 8px; }
    .acts :global(.btn.more) { width: 32px; height: 32px; }
  }
  @media (pointer: coarse) { .acts :global(.btn.interrupt) { height: var(--ui-touch); } }
</style>
