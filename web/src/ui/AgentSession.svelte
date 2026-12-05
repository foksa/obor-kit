<script lang="ts">
  // AgentSession is an agent's live session: its status and note, its screen following the end, and the controls its
  // row's verbs allow: a prompt box (can.prompt), an Interrupt button (can.interrupt), and for a lane worker a Resume box
  // on its task (can.resume) instead of a prompt. Each control shows its outcome inline: serve's reply, a refusal's prose by its
  // code, or a send whose answer never came with Retry (the same call id). The page does the sending: prompt, interrupt
  // and resume answer an Outcome.
  import { Button } from "@ui-sdk/svelte/button";
  import type { Outcome, Session } from "../client/session";
  import { agentStatusText } from "../lib/format";
  import { href } from "../lib/route";
  import Pill from "./Pill.svelte";
  import PromptBox from "./PromptBox.svelte";
  import ScreenView from "./ScreenView.svelte";

  interface Props {
    project: string;
    agent: string;
    session: Session;
    prompt: (text: string) => Promise<Outcome>;
    interrupt: () => Promise<Outcome>;
    resume: (task: string, text: string) => Promise<Outcome>;
  }

  let { project, agent, session, prompt, interrupt, resume }: Props = $props();

  type Kind = "prompt" | "resume" | "interrupt";
  let outcomes = $state<Record<Kind, Outcome | null>>({ prompt: null, resume: null, interrupt: null });
  let promptText = $state("");
  let resumeText = $state("");

  const row = $derived(session.row);
  const worker = $derived(row?.role === "worker");
  const resumeTask = $derived(worker && row?.can.resume ? row.task || "" : "");
  const status = $derived(row?.status || "");

  async function run(kind: Kind, write: () => Promise<Outcome>): Promise<boolean> {
    outcomes[kind] = null;
    const out = await write();
    outcomes[kind] = out;
    return out.ok;
  }

  async function retry(kind: Kind) {
    const again = outcomes[kind];
    if (!again || again.ok || !again.retry) return;
    const out = await again.retry();
    outcomes[kind] = out;
    if (out.ok && kind === "prompt") promptText = "";
    if (out.ok && kind === "resume") resumeText = "";
  }
</script>

{#snippet outcome(kind: Kind)}
  {@const o = outcomes[kind]}
  {#if o?.ok}
    <p class="out ok small" role="status">{o.reply || "sent"}</p>
  {:else if o}
    <p class="out bad small" role="alert" data-code={o.code || undefined}>
      <span>{o.text}</span>
      {#if o.code === "disabled"}<a href={href.setup(project)}>open Setup</a>{/if}
      {#if o.retry}<Button class="btn sm" onclick={() => retry(kind)}>Retry</Button>{/if}
    </p>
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

  {#if row}
    <div class="controls">
      {#if row.can.prompt && !worker}
        <PromptBox label="Prompt {agent}" limit={row.prompt_max || 0} bind:text={promptText}
          placeholder="Typed into its pane as yours" send={(t) => run("prompt", () => prompt(t))} />
        {@render outcome("prompt")}
      {/if}
      {#if resumeTask}
        <PromptBox label="Resume {resumeTask}" action="Resume" bind:text={resumeText}
          placeholder="Your word on the task (obor resume)" send={(t) => run("resume", () => resume(resumeTask, t))} />
        {@render outcome("resume")}
      {/if}
      {#if row.can.interrupt}
        <div class="irow">
          <Button class="btn" onclick={() => run("interrupt", interrupt)} pendingAnnouncement="Interrupting">Interrupt</Button>
          <span class="small muted">ends its turn; the agent keeps running</span>
        </div>
        {@render outcome("interrupt")}
      {:else}
        <p class="small muted off">Web control is off: reads only. Turn web.control on under <a href={href.setup(project)}>Setup → Web</a> to {worker ? "resume and interrupt" : "prompt and interrupt"}.</p>
      {/if}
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
  .off { margin: 0; }
  /* a phone: the controls stay at the bottom of the screen while the page scrolls */
  @media (max-width: 700px) {
    .session { --screen-height: 52vh; }
    .controls { position: sticky; bottom: 0; z-index: 2; border-radius: 10px 10px 0 0; box-shadow: var(--shadow); }
  }
</style>
