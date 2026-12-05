<script lang="ts">
  // An agent's console: a viewport-tall grid of its header, the view switch, strips (only while true), the view and
  // the docked control slot; the page never scrolls, only the screen and History scroll inside. The view comes from
  // the route (Screen, or History: what it is on, its long-running processes, the jobs and briefs it was sent, the
  // lines posted to it, its recorded sessions, and resume drafts whose task ended) and switching it never remounts the
  // console. On a wide screen a rail beside the screen shows the agent's facts, its latest lines and first processes:
  // a short form that never scrolls, the History link at its foot.
  import { onDestroy, onMount } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  import { Tabs, TabsList, TabsPanel, TabsTab } from "@ui-sdk/svelte/tabs";
  import {
    emptySession, endedLabel, followAgent, otherResumeDrafts, setDraft, type Session,
  } from "../client/session";
  import { pageWrites } from "../lib/writes.svelte";
  import AgentHeader from "../ui/AgentHeader.svelte";
  import ControlSlot from "../ui/ControlSlot.svelte";
  import ScreenView, { reflowSaved, screenLine } from "../ui/ScreenView.svelte";
  import { Live } from "../lib/live.svelte";
  import Stale from "../ui/Stale.svelte";
  import { api } from "../lib/client";
  import { go } from "../lib/router.svelte";
  import { href, type AgentView } from "../lib/route";
  import { followViewport } from "../lib/viewport";
  import { human, unixOf } from "../lib/format";
  import type { AgentDetail } from "../client/types";
  import Section from "../ui/Section.svelte";
  import Linked from "../ui/Linked.svelte";
  import Rel from "../ui/Rel.svelte";
  import Prompt from "../ui/Prompt.svelte";
  import Background from "../ui/Background.svelte";

  let { project, id, view = undefined }: { project: string; id: string; view?: AgentView } = $props();
  // svelte-ignore state_referenced_locally (the page is keyed by its project and agent: another is a new page)
  const live = new Live<AgentDetail>((s) => api.agent(project, id, s), project);
  live.start();
  const a = $derived(live.data);

  let session = $state<Session>(emptySession());
  const stream = new AbortController();
  // The console's writes live in this project's store for the tab's life: drafts, sends and their re-asks outlast
  // the page (a reload restores the writes from this tab's sessionStorage) and a switch of agent keeps both agents'.
  // The header (Interrupt) and the slot bind its writes; the page only feeds it each stream event's status read, and
  // subscribes its agent's evidence while it lives: the last page of an agent makes that evidence stale.
  // svelte-ignore state_referenced_locally (the page is keyed by its project and agent)
  const page = pageWrites(project);
  // svelte-ignore state_referenced_locally (the page is keyed by its project and agent)
  void followAgent(api, project, id, stream.signal, (s) => {
    session = s;
    page.observe(id, s.row, s.stale.status);
  });
  onMount(() => {
    page.subscribe(id);
    return followViewport();
  });
  onDestroy(() => {
    live.stop();
    stream.abort();
    page.unsubscribe(id);
  });

  const row = $derived(session.row);
  // the ⋯ menu's "Reflow paragraphs": on unless this browser kept it off
  let reflow = $state(reflowSaved());
  // the screen's input box shown (its foot bar's Show and the ⋯ menu's switch) for this page's life; nothing is hidden
  // at a dialog
  let showChrome = $state(false);
  // the screen on view as ScreenView draws it, as text (null while the screen view is not there): Copy screen copies it
  let copyScreen: (() => string) | null = $state(null);
  const blocked = $derived(row?.status === "blocked");
  // Chat shows once the agent has messages to read; until then its route shows the screen
  const tab = $derived(view === "history" ? "history" : "screen");
  const pick = (v: string | null) => go(href.agent(project, id, v === "history" ? "history" : undefined));
  const count = $derived(a ? a.jobs.length + a.briefs.length + a.lines.length : 0);
  // the rail is a short form that never scrolls: its newest lines and first processes; History holds them all
  const RAIL_LINES = 3;
  const RAIL_PROCESSES = 2;
  const ended = $derived(otherResumeDrafts(page.writes, row?.role === "worker" ? row.task || "" : "").filter((d) => endedLabel(page.writes, d)));
</script>

<Tabs class="agent-console" value={tab} onValueChange={pick}>
  <AgentHeader {project} agent={id} {row} write={page.write} lane={a?.lane || ""} stale={session.stale.status} screen={session.screen}
    view={view === "history" ? "history" : undefined} bind:writes={page.writes} bind:reflow bind:show={showChrome} copy={copyScreen} />

  <div class="switch">
    <TabsList class="tabs" aria-label="View">
      <TabsTab value="screen">Screen</TabsTab>
      <TabsTab value="history">History{#if count}<span class="count">{count}</span>{/if}</TabsTab>
    </TabsList>
    {#if row?.role === "worker" && row.task}<a class="small spec" href={href.task(project, row.task)}>{row.task} spec →</a>{/if}
  </div>

  <div class="strips">
    {#if session.refused}<p class="strip" role="alert" data-code={session.refused.code}>{session.refused.text}</p>{/if}
  </div>

  <div class="body" data-rail={tab === "screen" ? "" : undefined}>
    <TabsPanel value="screen" class="pane screen-pane">
      <ScreenView screen={session.screen} label="Screen of {id}" stale={session.stale.screen} {reflow}
        bind:show={showChrome} {blocked} bind:copy={copyScreen} />
    </TabsPanel>
    <TabsPanel value="history" class="pane history-pane">
      {#if ended.length}
        <Section title="Drafts not sent" count={ended.length}>
          <div class="card">
            {#each ended as d (d.target.kind === "resume" ? d.target.task : "")}
              <div class="ended">
                <p class="small muted">{endedLabel(page.writes, d)}.</p>
                <pre class="etext">{d.text}</pre>
                <Button class="btn sm" onclick={() => (page.writes = setDraft(page.writes, d.target, ""))}>Discard</Button>
              </div>
            {/each}
          </div>
        </Section>
      {/if}
      {#if !a}
        <p class={live.error ? "failed" : "loading"}>{live.error ? "Could not load this agent: " + live.error : "loading…"}</p>
      {:else}
        <Stale error={live.error} />
        {#if a.background?.length}
          <Section title="Long-running processes" count={a.background.length}>
            <div class="card pad"><Background list={a.background} /></div>
          </Section>
        {/if}
        {#if a.jobs.length}
          <Section title="Jobs" count={a.jobs.length}>
            <div class="card">{#each a.jobs as j, i (j.seq)}<Prompt {project} p={j} open={i === 0 && j.text.length < 6000} showTask />{/each}</div>
          </Section>
        {/if}
        {#if a.briefs.length}
          <Section title="Briefs" count={a.briefs.length}>
            <div class="card">{#each a.briefs as j, i (j.seq)}<Prompt {project} p={j} open={i === 0} showTask />{/each}</div>
          </Section>
        {/if}
        {#if a.lines.length}
          <Section title="Lines sent" count={a.lines.length}>
            <div class="card">
              {#each a.lines as l (l.seq)}
                <div class="line"><span class="muted small mono"><Rel at={unixOf(l.ts)} /></span>
                  <span>{#if l.from}<span class="muted small">{l.from} </span>{/if}<Linked {project} text={l.line} /></span></div>
              {/each}
            </div>
          </Section>
        {/if}
        {#if a.sessions.length}
          <Section title="Sessions" count={a.sessions.length}>
            <div class="card">
              {#each a.sessions as s (s.id)}
                <div class="sess">
                  <span class="mono small" title={s.id}>{s.id.slice(0, 8)}</span>
                  <div class="sbody">
                    <span>{s.kind || ""}{#if s.task} · <a class="mono" href={href.task(project, s.task)}>{s.task}</a>{/if}{s.lane ? " · " + s.lane : ""}{#if s.pane}<span class="muted small"> pane {s.pane}</span>{/if}</span>
                    {#if s.transcript}<span class="muted small mono ell" title={s.transcript}>{human(s.transcript)}</span>{/if}
                  </div>
                  <span class="muted small">started <Rel at={s.started} /></span>
                  <span class="muted small r">{#if s.last_write}wrote <Rel at={s.last_write} />{/if}</span>
                </div>
              {/each}
            </div>
          </Section>
        {/if}
        {#if !a.jobs.length && !a.briefs.length && !a.lines.length && !a.sessions.length}
          <p class="muted">Nothing recorded for this agent yet.</p>
        {/if}
      {/if}
    </TabsPanel>
    {#if tab === "screen"}
      <aside class="rail" aria-label="About {id}">
        <div class="rail-body">
          <Section title="Agent">
            <div class="card pad small">
              <dl class="facts">
                <dt>role</dt><dd>{row?.role || "—"}</dd>
                {#if row?.task || a?.task}<dt>task</dt><dd><a class="mono" href={href.task(project, row?.task || a?.task || "")}>{row?.task || a?.task}</a></dd>{/if}
                {#if a?.lane}<dt>lane</dt><dd class="mono">{a.lane}</dd>{/if}
                <dt>status</dt><dd>{row?.status || a?.status || "no pane"}{#if row?.since} · <Rel at={row.since} />{/if}</dd>
                {#if row?.note}<dt>note</dt><dd>{row.note}</dd>{/if}
              </dl>
              {#if session.screen}<p class="form muted">{screenLine(session.screen)}</p>{/if}
            </div>
          </Section>
          {#if a?.lines.length}
            <Section title="Lines posted to it" count={a.lines.length}>
              <div class="card">
                {#each a.lines.slice(0, RAIL_LINES) as l (l.seq)}
                  <div class="rline small"><span class="muted mono"><Rel at={unixOf(l.ts)} /></span> <Linked {project} text={l.line} /></div>
                {/each}
              </div>
            </Section>
          {/if}
          {#if a?.background?.length}
            <Section title="Long-running processes" count={a.background.length}>
              <div class="card pad"><Background list={a.background.slice(0, RAIL_PROCESSES)} />
                {#if a.background.length > RAIL_PROCESSES}<p class="more small muted">and {a.background.length - RAIL_PROCESSES} more in History</p>{/if}
              </div>
            </Section>
          {/if}
        </div>
        <a class="small rail-foot" href={href.agent(project, id, "history")}>History: jobs, briefs, lines, sessions →</a>
      </aside>
    {/if}
  </div>

  <ControlSlot {project} agent={id} {row} write={page.write} bind:writes={page.writes} />
</Tabs>

<style>
  /* the console fills what App's shell gives it (the viewport's height on this route) and never scrolls itself */
  :global(.agent-console) {
    display: grid; grid-template-rows: auto auto auto minmax(0, 1fr) auto; flex: 1 1 auto; width: 100%; min-height: 0;
    max-width: 1600px; margin: 0 auto; padding: 0 28px; overflow: hidden;
  }
  .switch { display: flex; align-items: center; gap: 12px; min-width: 0; padding: 0 12px; border-bottom: 1px solid var(--line-soft); }
  .switch :global(.tabs) { display: flex; gap: 4px; }
  .switch :global([data-slot="tabs-tab"]) {
    height: 36px; padding: 0 10px; border: 0; border-bottom: 2px solid transparent; border-radius: 0; background: none;
    color: var(--muted); font-size: 13px; cursor: pointer;
  }
  .switch :global([data-slot="tabs-tab"][data-selected]) { color: var(--fg); border-bottom-color: var(--accent); }
  .count { margin-left: 6px; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .spec { margin-left: auto; white-space: nowrap; }
  .strips { display: flex; flex-direction: column; min-width: 0; }
  .strip {
    margin: 6px 12px 0; padding: 6px 10px; border-radius: 8px; font-size: 12px; overflow-wrap: anywhere; color: var(--bad);
    background: color-mix(in srgb, var(--bad) var(--tint), transparent);
  }
  .body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; min-height: 0; padding: 8px 0; }
  .body :global(.pane) { min-height: 0; min-width: 0; height: 100%; }
  .body :global(.pane[hidden]) { display: none; }
  .body :global(.history-pane) {
    display: flex; flex-direction: column; gap: 22px; overflow-y: auto; overscroll-behavior: contain; padding: 4px 12px 16px;
  }
  .rail { display: none; }
  @media (min-width: 1100px) {
    .body[data-rail] { grid-template-columns: minmax(0, 1fr) 320px; }
    /* the rail never scrolls: what does not fit is clipped, the History link stays at its foot */
    .rail { display: flex; flex-direction: column; gap: 12px; min-height: 0; overflow: clip; }
  }
  .rail-body { display: flex; flex-direction: column; gap: 18px; flex: 0 1 auto; min-height: 0; overflow: clip; }
  .rail-foot { flex: none; }
  .more { margin: 4px 0 0; }
  .facts { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 6px 12px; margin: 0; }
  .facts dt { color: var(--muted); }
  .facts dd { margin: 0; overflow-wrap: anywhere; }
  .form { margin: 8px 0 0; }
  /* a rail line: two lines at most */
  .rline {
    padding: 7px 12px; border-bottom: 1px solid var(--line-soft); overflow-wrap: anywhere;
    display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden;
  }
  .rline:last-child { border-bottom: 0; }
  .pad { padding: 12px 16px; }
  .ended { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; padding: 10px 16px; }
  .ended p { margin: 0; }
  .etext {
    flex: 1 1 100%; margin: 0; padding: 6px 8px; border-radius: 6px; background: var(--sunk); font: 12px/1.45 var(--mono);
    white-space: pre-wrap; overflow-wrap: anywhere;
  }
  .line { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 12px; padding: 9px 16px; border-bottom: 1px solid var(--line-soft); font-size: 13px; overflow-wrap: anywhere; }
  .line:last-child, .sess:last-child { border-bottom: 0; }
  .sess { display: grid; grid-template-columns: 80px minmax(0, 1fr) auto auto; gap: 14px; align-items: center; padding: 10px 16px; border-bottom: 1px solid var(--line-soft); font-size: 13px; }
  .sbody { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .r { text-align: right; min-width: 90px; }
  @media (max-width: 860px) { :global(.agent-console) { padding: 0; } }
  @media (max-width: 700px) {
    .sess { grid-template-columns: 70px minmax(0, 1fr); }
    .body { padding: 6px 8px; }
    /* the keyboard is open: the view switch gives its row to the screen */
    :global(.agent-console:has(textarea:focus)) .switch { display: none; }
  }
</style>
