<script lang="ts">
  // An agent's console: a viewport-tall grid of its header, the view switch, strips (only while true), the view and
  // the docked control slot; the page never scrolls, only the screen, Chat and History scroll inside. The view comes
  // from the route (Screen; Chat, the agent's transcript, while it has messages to read; or History: what it is on, its
  // long-running processes, the jobs and briefs it was sent, the lines posted to it, its recorded sessions, the owner's
  // sends to it (this page's, and every source's), and its kept drafts: resume drafts whose task ended and a kept
  // free-text answer the Answer panel does not show, each with Copy and Discard; or Terminal: the pane in a terminal
  // emulator, typed into directly, the docked slot out of sight) and switching it never remounts the console. With no view in the route a phone shows Chat
  // when the agent has messages, otherwise (and on a desktop) the Screen. The Screen view takes the console's full
  // width on every screen size. The Terminal's Full screen shows that view alone (data-full: no header, view switch or
  // strips, nor App's bars). On a phone, while a box has the focus (its keyboard is open), the header is one line (the
  // agent's name and status) and the view switch hides.
  import { onDestroy, onMount } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import { Tabs, TabsList, TabsPanel, TabsTab } from "@ui-sdk/svelte/tabs";
  import { chatReader, type Chat } from "../client/chat";
  import { emptySession, followAgent, statusStale, type Session } from "../client/session";
  import { answerBoxOf } from "../lib/console";
  import { reflowSaved, screenRows } from "../lib/screen";
  import {
    answerDraftLabel, answerDraftOf, endedLabel, otherResumeDrafts, setDraft, targetKey,
  } from "../lib/writes";
  import { dialogChoices } from "../lib/dialog";
  import { pageWrites } from "../lib/writes.svelte";
  import AgentHeader from "../ui/AgentHeader.svelte";
  import ChatView from "../ui/ChatView.svelte";
  import ControlSlot from "../ui/ControlSlot.svelte";
  import ScreenView from "../ui/ScreenView.svelte";
  import TermView from "../ui/TermView.svelte";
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
  import SentRow from "../ui/SentRow.svelte";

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
  // the agent's transcript as chat: the stream's message events and the pages read back before them
  // svelte-ignore state_referenced_locally (the page is keyed by its project and agent)
  const reader = chatReader(api, project, id, stream.signal, (c) => (chat = c));
  let chat = $state.raw<Chat>(reader.chat);
  // svelte-ignore state_referenced_locally (the page is keyed by its project and agent)
  void followAgent(api, project, id, stream.signal, (s) => {
    session = s;
    page.observe(id, s.row, statusStale(s));
  }, undefined, reader);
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
  // the Terminal view's full screen (its Full screen button; each browser keeps it): the console shows the view alone
  let termFull = $state(false);
  // the screen on view as ScreenView draws it, as text (null while the screen view is not there): Copy screen copies it
  let copyScreen: (() => string) | null = $state(null);
  const blocked = $derived(row?.status === "blocked");
  // the screen's current rows, read only at a dialog, and the dialog read from them once: the Answer panel's choices
  // and History's kept answer go by it
  const dialogRows = $derived(blocked && session.screen ? screenRows(session.screen) : []);
  const dialog = $derived(dialogChoices(dialogRows));
  // Chat shows once the agent has messages to read (until then its route shows the screen), and is a phone's default
  // view then (the design's 700 px breakpoint); a pick of the default view leaves the view out of the route
  const phone = new MediaQuery("max-width: 700px");
  const chatOn = $derived(!!row?.can.messages);
  const home = $derived(phone.current && chatOn ? "chat" : "screen");
  const tab = $derived(view === "history" || view === "term" ? view : view === "screen" ? "screen" : view === "chat" && chatOn ? "chat" : home);
  const pick = (v: string | null) => {
    const to = v === "history" || v === "chat" || v === "term" ? v : "screen";
    go(href.agent(project, id, to === home ? undefined : to));
  };
  const count = $derived(a ? a.jobs.length + a.briefs.length + a.lines.length : 0);
  // "Sent from this page": this page's settled sends to this agent, newest first: a prompt, interrupt or answer to it,
  // or a resume of the task it is on now or that serve says reached it (the detail's sends name its call id)
  const calls = $derived(new Set((a?.sent ?? []).map((s) => s.call).filter(Boolean)));
  const mine = $derived(page.writes.settled.filter((s) => s.target.kind === "resume"
    ? s.target.task === (row?.task || a?.task) || calls.has(s.callId)
    : s.target.agent === id).sort((x, y) => y.at - x.at));
  // "Sent by the owner": the detail's sends from every source (CLI and web), newest first, less those listed above
  const ours = $derived(new Set(mine.map((s) => s.callId)));
  const owners = $derived((a?.sent ?? []).filter((s) => !s.call || !ours.has(s.call)));
  const ended = $derived(otherResumeDrafts(page.writes, row?.role === "worker" ? row.task || "" : "").filter((d) => endedLabel(page.writes, d)));
  // the Answer panel shows the kept answer only in its free-text box (answerBoxOf)
  const answerDraft = $derived(answerBoxOf(row, dialog) ? null : answerDraftOf(page.writes, id));
  // "Kept drafts": the resume drafts whose task ended, then the kept answer the panel does not show
  const unsent = $derived([
    ...ended.map((d) => ({ d, label: endedLabel(page.writes, d) })),
    ...(answerDraft ? [{ d: answerDraft, label: answerDraftLabel(page.writes, answerDraft) }] : []),
  ]);
</script>

<Tabs class="agent-console" data-view={tab} data-full={tab === "term" && termFull ? "" : undefined} value={tab} onValueChange={pick}>
  <AgentHeader {project} agent={id} {row} write={page.write} lane={a?.lane || ""} stale={session.stale.status} screen={session.screen}
    view={view === "history" ? "history" : undefined} bind:writes={page.writes} bind:reflow bind:show={showChrome} copy={copyScreen} />

  <div class="switch">
    <TabsList class="tabs" aria-label="View">
      <TabsTab value="screen">Screen</TabsTab>
      {#if chatOn}<TabsTab value="chat">Chat</TabsTab>{/if}
      <TabsTab value="history">History{#if count}<span class="count">{count}</span>{/if}</TabsTab>
      <TabsTab value="term">Terminal</TabsTab>
    </TabsList>
    {#if row?.role === "worker" && row.task}<a class="small spec" href={href.task(project, row.task)}>{row.task} spec →</a>{/if}
  </div>

  <div class="strips">
    {#if session.refused}<p class="strip" role="alert" data-code={session.refused.code}>{session.refused.text}</p>{/if}
  </div>

  <div class="body">
    <TabsPanel value="screen" class="pane screen-pane">
      <ScreenView screen={session.screen} label="Screen of {id}" stale={session.stale.screen} {reflow}
        bind:show={showChrome} {blocked} bind:copy={copyScreen} />
    </TabsPanel>
    {#if chatOn}
      <TabsPanel value="chat" class="pane chat-pane">
        <ChatView {chat} {project} label="Chat of {id}" more={reader.more} {blocked} answer={() => pick("screen")} />
      </TabsPanel>
    {/if}
    <TabsPanel value="history" class="pane history-pane">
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
        {#if mine.length}
          <Section title="Sent from this page" count={mine.length}>
            <div class="card">
              {#each mine as s (s.callId)}
                <SentRow verb={s.target.kind} text={s.text} outcome={s.reply} at={s.at / 1000} call={s.callId}
                  keys={s.target.kind === "answer" ? s.target.keys : []} fresh={s.target.kind === "start" && s.target.fresh} />
              {/each}
            </div>
          </Section>
        {/if}
        {#if owners.length}
          <Section title="Sent by the owner" count={owners.length}>
            <div class="card">
              {#each owners as s}
                <SentRow verb={s.verb} text={s.text} len={s.len} outcome={s.reply} at={unixOf(s.ts)} source={s.source} call={s.call}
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
        {#if !a.jobs.length && !a.briefs.length && !a.lines.length && !a.sessions.length && !mine.length && !owners.length}
          <p class="muted">Nothing recorded for this agent yet.</p>
        {/if}
      {/if}
    </TabsPanel>
    <TabsPanel value="term" class="pane term-pane">
      {#if tab === "term"}<TermView {project} agent={id} {row} bind:full={termFull} />{/if}
    </TabsPanel>
  </div>

  <ControlSlot {project} agent={id} {row} stale={statusStale(session)} rows={dialogRows} screens={session.screens} {dialog} write={page.write} bind:writes={page.writes} />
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
  /* the view and the slot keep their rows when a row above them is hidden (the view switch, while a phone types) */
  .body { grid-row: 4; display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; min-height: 0; padding: 8px 0; }
  :global(.agent-console > .slot) { grid-row: 5; }
  .body :global(.pane) { min-height: 0; min-width: 0; height: 100%; }
  .body :global(.pane[hidden]) { display: none; }
  .body :global(.history-pane) {
    display: flex; flex-direction: column; gap: 22px; overflow-y: auto; overscroll-behavior: contain; padding: 4px 12px 16px;
  }
  /* the terminal view types into the pane itself: the slot stays mounted (its drafts), out of sight */
  :global(.agent-console[data-view="term"] > .slot) { display: none; }
  /* the Terminal's full screen: the view alone, edge to edge (App's shell hides its bars) */
  :global(.agent-console[data-full]) { max-width: none; padding: 0; }
  :global(.agent-console[data-full] > .ahead), :global(.agent-console[data-full]) :is(.switch, .strips) { display: none; }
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
  @media (max-width: 860px) { :global(.agent-console) { padding: 0; } }
  @media (max-width: 700px) {
    .sess { grid-template-columns: 70px minmax(0, 1fr); }
    .body { padding: 6px 8px; }
    /* the keyboard is open (a box has the focus): the view switch gives its row to the view, and the header is one
       line, the agent's name and its status (App's shell hides its own bar) */
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus)) .switch { display: none; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead) { min-height: 0; padding: 4px 12px; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead :is(.back, .acts)) { display: none; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead .who) {
      flex-direction: row; align-items: center; gap: 8px;
    }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead .name) { font-size: 14px; }
    :global(.agent-console:has(textarea:focus, [contenteditable="true"]:focus) > .ahead .sline > :not(.words)) { display: none; }
  }
</style>
