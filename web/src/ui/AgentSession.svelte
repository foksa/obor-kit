<script lang="ts">
  // AgentSession is an agent's live session: its status and note, its screen following the end, and the controls its
  // row's verbs allow: a prompt box (can.prompt), an Interrupt button (can.interrupt), and for a lane worker a Resume box
  // on its task (can.resume) instead of a prompt. A row with no control says why, from its role.
  // Drafts and sends live in the page's Writes (client/session), keyed by their target, never by the row: a resume draft
  // stays with its task (shown as ended, with Discard, once the lane is on another), and each send's outcome shows under
  // its control, or in the list below once its control is gone, until dismissed. An indeterminate send offers Retry
  // with its own call id; a refusal does not. While a target's last send is unresolved (pending or indeterminate) its
  // Send, Resume or Interrupt sends nothing: Retry it, or Dismiss it to send anew under a new call id. An ended resume
  // draft says whether it may have been sent, from its target's last send.
  import { Button } from "@ui-sdk/svelte/button";
  import {
    callId, dismiss, draftOf, emptyWrites, endedLabel, otherResumeDrafts, sendWrite, sentTo, setDraft, targetKey,
    targetLabel, unresolved, type Sent, type Session, type Target, type Write, type Writes,
  } from "../client/session";
  import { agentStatusText } from "../lib/format";
  import { href } from "../lib/route";
  import Pill from "./Pill.svelte";
  import PromptBox from "./PromptBox.svelte";
  import ScreenView from "./ScreenView.svelte";

  interface Props {
    project: string;
    agent: string;
    session: Session;
    write: Write;
    newId?: () => string;
  }

  let { project, agent, session, write, newId = callId }: Props = $props();

  let writes = $state<Writes>(emptyWrites());
  const get = () => writes;
  const set = (w: Writes) => (writes = w);

  // The role classes whose controls only web.control turns off; the integrator takes none.
  const SWITCHED = ["lead", "role", "drive", "worker"];

  const row = $derived(session.row);
  const worker = $derived(row?.role === "worker");
  const status = $derived(row?.status || "");
  const promptTo: Target = $derived({ kind: "prompt", agent });
  const interruptTo: Target = $derived({ kind: "interrupt", agent });
  const resumeTask = $derived(worker && row?.can.resume ? row.task || "" : "");
  const resumeTo: Target = $derived({ kind: "resume", task: resumeTask });
  const canPrompt = $derived(!!row?.can.prompt && !worker);
  const canInterrupt = $derived(!!row?.can.interrupt);
  const controlled = $derived(!!row && (row.can.prompt || row.can.interrupt || row.can.resume));

  const shown = $derived(new Set([
    canPrompt ? targetKey(promptTo) : "", canInterrupt ? targetKey(interruptTo) : "", resumeTask ? targetKey(resumeTo) : "",
  ].filter(Boolean)));
  const others = $derived(Object.values(writes.sent).filter((s) => !shown.has(targetKey(s.target))));
  const ended = $derived(otherResumeDrafts(writes, worker ? row?.task || "" : "").filter((d) => endedLabel(writes, d)));

  const held = (t: Target) => unresolved(writes, t);
  const pending = (t: Target) => sentTo(writes, t)?.state === "pending";
  const submit = (t: Target, text: string) => sendWrite(get, set, write, t, text, newId());
  const retry = (s: Sent) => sendWrite(get, set, write, s.target, s.text, s.callId);
</script>

{#snippet outcome(s: Sent | null, labelled: boolean)}
  {#if s}
    {@const label = labelled ? targetLabel(s.target) + ": " : ""}
    {#if s.state === "pending"}
      <p class="out small muted" role="status" data-state="pending"><span class="otext">{label}sending…</span></p>
    {:else if s.state === "done"}
      <p class="out ok small" role="status" data-state="done">
        <span class="otext">{label}{s.reply || "sent"}</span>
        <Button class="btn sm" onclick={() => set(dismiss(writes, s.target))}>Dismiss</Button>
      </p>
    {:else}
      <p class="out bad small" role="alert" data-state={s.state} data-code={s.code || undefined}>
        <span class="otext">{label}{s.why}</span>
        {#if s.code === "disabled"}<a href={href.setup(project)}>open Setup</a>{/if}
        {#if s.state === "indeterminate"}<Button class="btn sm" onclick={() => retry(s)}>Retry</Button>{/if}
        <Button class="btn sm" onclick={() => set(dismiss(writes, s.target))}>Dismiss</Button>
      </p>
      {#if s.state === "indeterminate" && !labelled}
        <p class="small muted held" role="status">the last send may have landed: Retry, or Dismiss to send anew</p>
      {/if}
    {/if}
  {/if}
{/snippet}

<div class="session">
  <div class="shead">
    {#if row}
      <Pill state={status || "idle"} text={status ? agentStatusText(status) : "no pane"} />
      <span class="small muted">{row.role}{#if row.task} · {row.task}{/if}</span>
    {:else}
      <Pill state="idle" text="no session" />
    {/if}
    {#if session.stale.status}<span class="sstale small" role="status">status stale: {session.stale.status}</span>{/if}
  </div>
  {#if row?.note}<p class="snote small">{row.note}</p>{/if}
  {#if session.refused && !row}<p class="out bad small" role="alert" data-code={session.refused.code}>{session.refused.text}</p>{/if}

  <ScreenView text={session.screen} label="Screen of {agent}" stale={session.stale.screen} />

  {#if row || others.length || ended.length}
    <div class="controls">
      {#if row}
        {#if canPrompt}
          <PromptBox label="Prompt {agent}" limit={row.prompt_max || 0} pending={pending(promptTo)} blocked={held(promptTo)}
            bind:text={() => draftOf(writes, promptTo), (v) => set(setDraft(writes, promptTo, v))}
            placeholder="Typed into its pane as yours" send={(t) => submit(promptTo, t)} />
          {@render outcome(sentTo(writes, promptTo), false)}
        {/if}
        {#if resumeTask}
          {#key resumeTask}
            <PromptBox label="Resume {resumeTask}" action="Resume" pending={pending(resumeTo)} blocked={held(resumeTo)}
              bind:text={() => draftOf(writes, resumeTo), (v) => set(setDraft(writes, resumeTo, v))}
              placeholder="Your word on the task (obor resume)" send={(t) => submit(resumeTo, t)} />
          {/key}
          {@render outcome(sentTo(writes, resumeTo), false)}
        {/if}
        {#if canInterrupt}
          <div class="irow">
            <Button class="btn" disabled={held(interruptTo)} onclick={() => submit(interruptTo, "")}
              pendingAnnouncement="Interrupting">Interrupt</Button>
            <span class="small muted">ends its turn; the agent keeps running</span>
          </div>
          {@render outcome(sentTo(writes, interruptTo), false)}
        {/if}
        {#if !controlled}
          {#if row.role === "integrator"}
            <p class="small muted off">The integrator takes its work from serve: use obor resume in the terminal.</p>
          {:else if SWITCHED.includes(row.role)}
            <p class="small muted off">Web control is off: reads only. Turn web.control on under <a href={href.setup(project)}>Setup → Web</a> to {worker ? "resume and interrupt" : "prompt and interrupt"}.</p>
          {:else}
            <p class="small muted off">No web control for this agent: reads only.</p>
          {/if}
        {/if}
      {/if}
      {#each others as s (targetKey(s.target))}{@render outcome(s, true)}{/each}
      {#each ended as d (targetKey(d.target))}
        <div class="ended">
          <p class="small muted">{endedLabel(writes, d)}.</p>
          <pre class="etext">{d.text}</pre>
          <Button class="btn sm" onclick={() => set(setDraft(writes, d.target, ""))}>Discard</Button>
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .session { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
  .shead { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; }
  .snote { margin: 0; color: var(--muted); overflow-wrap: anywhere; }
  .sstale { color: var(--wait); overflow-wrap: anywhere; }
  .controls {
    display: flex; flex-direction: column; gap: 8px; padding: 12px; border: 1px solid var(--line); border-radius: 10px;
    background: var(--surface);
  }
  .irow { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; }
  .out { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; margin: 0; overflow-wrap: anywhere; }
  .out.ok { color: var(--muted); }
  .out.bad { color: var(--bad); }
  .off, .held { margin: 0; }
  .ended { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; }
  .ended p { margin: 0; }
  .etext {
    flex: 1 1 100%; margin: 0; padding: 6px 8px; border-radius: 6px; background: var(--sunk); font: 12px/1.45 var(--mono);
    white-space: pre-wrap; overflow-wrap: anywhere; max-height: 20vh; overflow: auto;
  }
  /* a phone: the controls stay at the bottom of the screen while the page scrolls */
  @media (max-width: 700px) {
    .session { --screen-height: 52vh; }
    .controls { position: sticky; bottom: 0; z-index: 2; border-radius: 10px 10px 0 0; box-shadow: var(--shadow); }
  }
</style>
