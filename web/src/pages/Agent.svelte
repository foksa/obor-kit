<script lang="ts">
  // An agent's console: a viewport-tall grid of its header, the view switch, strips (only while true), the view and
  // the docked control slot; the page never scrolls, only the views scroll inside. The view comes from the route:
  // the Terminal (the default: the pane in a terminal emulator, typed into directly) or History (what it showed the
  // owner, what it is on, its long-running processes, the jobs and briefs it was sent, the lines posted to it, its recorded sessions, the owner's
  // sends to it from every source, and its kept drafts: resume drafts whose task ended, each with Copy and Discard), and
  // switching it never remounts the console. A dialog is answered in the Terminal (keys typed or
  // clicked there). On the Terminal the slot shows only what the terminal cannot do: a stopped agent's Start and a
  // worker's Resume (whenever its row has one), else its status line alone while a send is pending, refused or
  // unanswered. The page follows the agent's stream for its status alone. The Terminal's Full screen
  // shows that view alone (data-full: no header, view switch, strips or slot, nor App's bars). The view switch's row links
  // the agent's newest page that the owner has not opened: a tap on a link in the terminal opens nothing while the
  // agent's program takes the mouse. On a phone, while a box has the focus (its keyboard is open), the header is one
  // line (the agent's name and status) and the view switch hides, but for that link.
  import { onDestroy, onMount } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  import { Tabs, TabsList, TabsPanel, TabsTab } from "@ui-sdk/svelte/tabs";
  import { emptySession, followAgent, statusStale, type Session } from "../client/session";
  import { endedLabel, otherResumeDrafts, setDraft, targetKey } from "../lib/writes";
  import { pageWrites } from "../lib/writes.svelte";
  import AgentHeader from "../ui/AgentHeader.svelte";
  import ControlSlot from "../ui/ControlSlot.svelte";
  import TermView from "../ui/TermView.svelte";
  import { Live } from "../lib/live.svelte";
  import Stale from "../ui/Stale.svelte";
  import { api } from "../lib/client";
  import { go } from "../lib/router.svelte";
  import { href, type AgentView } from "../lib/route";
  import { followViewport } from "../lib/viewport";
  import { human, unixOf } from "../lib/format";
  import { news } from "../lib/shown";
  import type { AgentDetail, Shown } from "../client/types";
  import Section from "../ui/Section.svelte";
  import Linked from "../ui/Linked.svelte";
  import Rel from "../ui/Rel.svelte";
  import Prompt from "../ui/Prompt.svelte";
  import Background from "../ui/Background.svelte";
  import SentRow from "../ui/SentRow.svelte";
  import ShownRow from "../ui/ShownRow.svelte";

  let { project, id, view = undefined }: { project: string; id: string; view?: AgentView } = $props();
  // svelte-ignore state_referenced_locally (the page is keyed by its project and agent: another is a new page)
  const live = new Live<AgentDetail>((s) => api.agent(project, id, s), project);
  live.start();
  const a = $derived(live.data);
  // What the agent showed, last shown first; a failed read leaves the section and the link as they were (absent at
  // first).
  // svelte-ignore state_referenced_locally (keyed by its project and agent, as above)
  const shownLive = new Live<Shown[]>((s) => api.shown(project, s));
  shownLive.start();
  const pages = $derived((shownLive.data || []).filter((p) => p.agent === id));
  const unseen = $derived(pages.find((p) => news(p)));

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
    page.observe(id, s.row, statusStale(s));
  });
  onMount(() => {
    page.subscribe(id);
    return followViewport();
  });
  onDestroy(() => {
    live.stop();
    shownLive.stop();
    stream.abort();
    page.unsubscribe(id);
  });

  const row = $derived(session.row);
  // the Terminal view's full screen (its Full screen button; each browser keeps it): the console shows the view alone
  let termFull = $state(false);
  // the Terminal is the default view: its pick leaves the view out of the route
  const tab = $derived(view === "history" ? "history" : "term");
  const pick = (v: string | null) => go(href.agent(project, id, v === "history" ? "history" : undefined));
  const count = $derived(a ? a.jobs.length + a.briefs.length + a.lines.length : 0);
  // one row of "Sent by the owner": its fields are SentRow's own, from the detail's send or this page's settled one
  interface Row {
    verb: string; text?: string; len?: number; outcome?: string; at: number; source?: string; call?: string;
    keys?: string[]; fresh?: boolean;
  }
  // "Sent by the owner": every send to this agent, newest first, each call id once: this page's settled sends (a
  // prompt, interrupt or start of it, or a resume of the task it is on now or that serve says reached it) and the
  // detail's sends from every source (CLI and web) that the page does not already list. A settled send serve recorded
  // takes serve's time (a retry's is its confirmation, not the first try's), its text and reply staying the page's;
  // one serve has not recorded yet keeps the page's time
  const calls = $derived(new Map((a?.sent ?? []).filter((s) => s.call).map((s) => [s.call!, unixOf(s.ts)])));
  const mine = $derived(page.writes.settled.filter((s) => s.target.kind === "resume"
    ? s.target.task === (row?.task || a?.task) || calls.has(s.callId)
    : s.target.agent === id));
  const ours = $derived(new Set(mine.map((s) => s.callId)));
  const sent = $derived<Row[]>([
    ...mine.map((s) => ({
      verb: s.target.kind, text: s.text, outcome: s.reply, at: calls.get(s.callId) || s.at / 1000, source: "web", call: s.callId,
      fresh: s.target.kind === "start" && s.target.fresh,
    })),
    ...(a?.sent ?? []).filter((s) => !s.call || !ours.has(s.call)).map((s) => ({
      verb: s.verb, text: s.text, len: s.len, outcome: s.reply, at: unixOf(s.ts), source: s.source, call: s.call,
      keys: s.keys, fresh: s.fresh,
    })),
  ].sort((x, y) => y.at - x.at));
  // "Kept drafts": the resume drafts whose task ended
  const ended = $derived(otherResumeDrafts(page.writes, row?.role === "worker" ? row.task || "" : "").filter((d) => endedLabel(page.writes, d)));
  const unsent = $derived(ended.map((d) => ({ d, label: endedLabel(page.writes, d) })));
</script>

<Tabs class="agent-console" data-view={tab} data-full={tab === "term" && termFull ? "" : undefined} value={tab} onValueChange={pick}>
  <AgentHeader {project} agent={id} {row} write={page.write} lane={a?.lane || ""} stale={session.stale.status}
    bind:writes={page.writes} />

  <div class="switch">
    <TabsList class="tabs" aria-label="View">
      <TabsTab value="term">Terminal</TabsTab>
      <TabsTab value="history">History{#if count}<span class="count">{count}</span>{/if}</TabsTab>
    </TabsList>
    {#if unseen}
      <!-- the mousedown keeps the focus: a phone's keyboard closing would move the link from under the tap -->
      <span class="shown small"><a class="ell" href={href.shownPage(project, unseen.id)} title={unseen.title}
        onmousedown={(e) => e.preventDefault()}>Shown: {unseen.title} →</a></span>
    {/if}
    {#if row?.role === "worker" && row.task}<a class="small spec" href={href.task(project, row.task)}>{row.task} spec →</a>{/if}
  </div>

  <div class="strips">
    {#if session.refused}<p class="strip" role="alert" data-code={session.refused.code}>{session.refused.text}</p>{/if}
  </div>

  <div class="body">
    <TabsPanel value="term" class="pane term-pane">
      {#if tab === "term"}<TermView {project} agent={id} {row} bind:full={termFull} />{/if}
    </TabsPanel>
    <TabsPanel value="history" class="pane history-pane">
      {#if pages.length}
        <Section title="Shown" count={pages.length}>
          <ul class="card rows">{#each pages as p (p.id)}<ShownRow {project} page={p} />{/each}</ul>
        </Section>
      {/if}
      {#if unsent.length}
        <Section title="Kept drafts" count={unsent.length}>
          <div class="card">
            {#each unsent as { d, label } (targetKey(d.target))}
              <div class="ended">
                <p class="small muted">{label}.</p>
                <pre class="etext">{d.text}</pre>
                <Button class="btn sm" onclick={() => void navigator.clipboard?.writeText(d.text)}>Copy</Button>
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
        {#if sent.length}
          <Section title="Sent by the owner" count={sent.length}>
            <div class="card">
              {#each sent as s}
                <SentRow verb={s.verb} text={s.text} len={s.len} outcome={s.outcome} at={s.at} source={s.source} call={s.call}
                  keys={s.keys} fresh={s.fresh} />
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
        {#if !a.jobs.length && !a.briefs.length && !a.lines.length && !a.sessions.length && !sent.length && !pages.length}
          <p class="muted">Nothing recorded for this agent yet.</p>
        {/if}
      {/if}
    </TabsPanel>
  </div>

  <ControlSlot {project} agent={id} {row} stale={statusStale(session)} write={page.write} bind:writes={page.writes}
    terminal={tab === "term"} />
</Tabs>

<style>
  /* the console fills what App's shell gives it (the viewport's height on this route) and never scrolls itself */
  /* --foot is the bottom safe-area inset (app.css), in Full screen and out of it: the slot, the Keys row and the
     terminal's last row keep above the home indicator, unless a keyboard covers it (the screen above it, --vvh, is
     shorter by more) */
  :global(.agent-console) {
    --foot: max(0px, calc(var(--sab) - (100dvh - var(--vvh, 100dvh))));
    display: grid; grid-template-rows: auto auto auto minmax(0, 1fr) auto; flex: 1 1 auto; width: 100%; min-height: 0;
    max-width: 1600px; margin: 0 auto; padding: 0 28px var(--foot); overflow: hidden;
  }
  .switch { display: flex; align-items: center; gap: 12px; min-width: 0; padding: 0 12px; border-bottom: 1px solid var(--line-soft); }
  .switch :global(.tabs) { display: flex; gap: 4px; }
  .switch :global([data-slot="tabs-tab"]) {
    height: 36px; padding: 0 10px; border: 0; border-bottom: 2px solid transparent; border-radius: 0; background: none;
    color: var(--muted); font-size: 13px; cursor: pointer;
  }
  .switch :global([data-slot="tabs-tab"][data-selected]) { color: var(--fg); border-bottom-color: var(--accent); }
  .count { margin-left: 6px; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .shown { flex: 1 1 96px; min-width: 0; display: flex; justify-content: flex-end; }
  .shown a { padding-block: 9px; }
  .spec { margin-left: auto; white-space: nowrap; }
  .strips { display: flex; flex-direction: column; min-width: 0; }
  .strip {
    margin: 6px 12px 0; padding: 6px 10px; border-radius: 8px; font-size: 12px; overflow-wrap: anywhere; color: var(--bad);
    background: color-mix(in srgb, var(--bad) var(--tint), transparent);
  }
  /* the view and the slot keep their rows when a row above them is hidden (the view switch, while a phone types) */
  .body { grid-row: 4; display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; min-height: 0; padding: 8px 0; }
  :global(.agent-console > .slot) { grid-row: 5; }
  .body :global(.pane) { min-height: 0; min-width: 0; height: 100%; }
  .body :global(.pane[hidden]) { display: none; }
  /* the Terminal takes all the height below the view switch: its bar is the view's first row */
  .body :global(.term-pane) { padding-block-start: 0; }
  .body :global(.history-pane) {
    display: flex; flex-direction: column; gap: 22px; overflow-y: auto; overscroll-behavior: contain; padding: 4px 12px 16px;
  }
  /* the Terminal's full screen: the view alone, edge to edge (App's shell hides its bars) */
  /* edge to edge but the safe-area insets (app.css; App's shell keeps the sides): the bar below the status bar, the
     last row above the home indicator (--foot) */
  :global(.agent-console[data-full]) { max-width: none; padding: var(--sat) 0 var(--foot) 0; }
  :global(.agent-console[data-full] > :is(.ahead, .slot)), :global(.agent-console[data-full]) :is(.switch, .strips) { display: none; }
  :global(.agent-console[data-full]) .body, :global(.agent-console[data-full] .term-pane) { padding: 0; }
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
  @media (max-width: 860px) { :global(.agent-console) { padding: 0 0 var(--foot); } }
  @media (max-width: 700px) {
    .sess { grid-template-columns: 70px minmax(0, 1fr); }
    .body { padding: 6px 8px; }
    /* no room for the tabs, the link to an unseen page and the spec's: the spec's takes a second line */
    .switch { flex-wrap: wrap; row-gap: 0; }
    .switch .spec { padding-block: 9px; }
    /* the keyboard is open (a box has the focus): the view switch gives its row to the view, but for the link to an
       unseen page (a tap on a link in the terminal focuses it while the program takes the mouse), and the header is one
       line, the agent's name and its status (App's shell hides its own bar, so the header is the top: it keeps below
       the status bar, the top safe-area inset; Full screen hides it and pads by the inset itself) */
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus)) .switch:not(:has(.shown)) { display: none; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus)) .switch > :global(:not(.shown)) { display: none; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead) {
      min-height: 0; padding: calc(4px + var(--sat)) 12px 4px;
    }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead :is(.back, .acts)) { display: none; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead .who) {
      flex-direction: row; align-items: center; gap: 8px;
    }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead .name) { font-size: 14px; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead .sline > :not(.words)) { display: none; }
  }
</style>
