<script lang="ts" module>
  import {
    anyVerb, dismiss, sendWrite, targetKey, unresolved, type Answer, type Target, type Write, type Writes,
  } from "../client/session";
  import type { AgentRow } from "../client/types";
  import type { Dialog } from "../lib/dialog";
  import { takesText } from "./AnswerPanel.svelte";

  // Control is what the slot holds for a row, read from its verbs (can): a stopped agent's line by its lifecycle (the
  // integrator: serve starts it for its next job; a lane worker: its lane's task, started on dispatch or obor resume;
  // the lead or a role agent: obor restart, with Start when can.start), at a dialog the Answer panel (can.answer; without it the line "answer it in the terminal", with the
  // Setup link while web control is off), web control off ("off": every verb false), else the agent's own control: the
  // Resume button and box (can.resume, a lane worker on a task; "free": a lane with none), the prompt box (can.prompt),
  // or the integrator's line; "" holds nothing (no row yet, or a row whose only verb is Interrupt, in the header).
  export type Control = "" | "prompt" | "resume" | "free" | "answer" | "integrator" | "stopped" | "off";

  export function controlOf(row: AgentRow | null): Control {
    if (!row) return "";
    if (!row.status || row.status === "stopped") return "stopped";
    if (row.status === "blocked") return "answer";
    if (!anyVerb(row.can)) return "off";
    if (row.can.resume) return row.task ? "resume" : "free";
    if (row.can.prompt) return "prompt";
    return row.role === "integrator" ? "integrator" : "";
  }

  // answering is whether the slot holds the Answer panel for row: at a dialog, with can.answer.
  const answering = (row: AgentRow | null) => controlOf(row) === "answer" && !!row?.can.answer;

  // answerBoxOf is whether the Answer panel can show the agent's kept free-text answer in its box: the slot holds the
  // panel and the panel takes text on dialog (takesText, from the row's dialog.digits and dialog.text).
  export const answerBoxOf = (row: AgentRow | null, dialog: Dialog | null): boolean =>
    answering(row) && takesText(dialog, !!row?.dialog?.digits, !!row?.dialog?.text);

  // offVerbs is what web control lets the page do to an agent of role class role: the words of the "off" line.
  const offVerbs = (role: string) =>
    role === "worker" ? "resume and interrupt" : role === "integrator" ? "answer its dialogs" : "prompt and interrupt";

  // placeholderOf is the prompt box's placeholder: while the agent works, what it does with a prompt typed now (its
  // row's while_working: steers reads it after its current step, queued after its turn); idle or unknown, where it goes.
  export function placeholderOf(row: AgentRow, agent: string): string {
    if (row.status === "working" && row.while_working === "steers") return `Prompt ${agent} — it reads this after its current step`;
    if (row.status === "working" && row.while_working === "queued") return `Prompt ${agent} — it reads this after its turn`;
    return `Prompt ${agent} — typed into its pane as yours`;
  }

  // canInterruptNow is whether the header offers Interrupt: the row allows it and the agent works or waits.
  export const canInterruptNow = (row: AgentRow | null) =>
    !!row?.can.interrupt && (row.status === "working" || row.status === "blocked");

  // submit is a new send (or a retry, with its own id) of text to t from the console: the answered outcomes of other
  // targets go (the status line shows one; a done one is in the settled list already), t becomes the newest (the
  // Writes' last), and sendWrite records it on the Writes: its answer, null when nothing was sent.
  export function submit(
    get: () => Writes, set: (w: Writes) => void, write: Write, t: Target, text: string, id: string,
  ): Promise<Answer | null> {
    let w = get();
    for (const s of Object.values(w.sent)) if (targetKey(s.target) !== targetKey(t) && !unresolved(w, s.target)) w = dismiss(w, s.target);
    set({ ...w, last: targetKey(t) });
    return sendWrite(get, set, write, t, text, id);
  }
</script>

<script lang="ts">
  // ControlSlot is the console's docked bottom: one status line (the send shownSend picks from the project's writes,
  // labelled with its target unless that target's control is on screen) over the one control the agent takes now
  // (controlOf). Drafts and sends live in the page's Writes, keyed by their target: a
  // resume draft stays with its task, a prompt draft waits out a dialog; while a target's last send is unresolved its
  // Send, Resume or answer sends nothing: ask again with its call id, or discard it to send anew. The prompt box's
  // placeholder says what the agent does with a prompt typed now (placeholderOf); after an interrupt sent from this page
  // to a kind that restores the interrupted prompt into its input line, it offers "Replace its input line" while
  // replaceOffered says so (the page's own record: the status read when the interrupt settled done, the status reads
  // since, row with stale as the page read it, and the prompts sent since; none of it survives a reload or a switch of
  // agent). The option sends the prompt with clear; serve's line for a cleared input with nothing typed shows as its
  // refusal, the draft kept. The Answer panel shows dialog's choices (the page reads it once from rows, the screen's
  // current rows) and presses each key as one send through the answer route, its keys held while the agent's last answer may still land; its free-text answer is the answer target's draft, emptied
  // only by a send serve took; its desktop keys press only with the focus in the console the slot docks in (its parent). A stopped agent the row may
  // start (can.start) gets Start beside its CLI twin: its recorded session resumed; after a no_session refusal (the
  // lead with none), Start fresh: a new session with its role's first prompt.
  import { untrack } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  import {
    asking, callId, draftOf, emptyWrites, sentTo, setDraft, shownSend, targetLabel, type Sent,
  } from "../client/session";
  import { tick } from "../lib/clock.svelte";
  import { replaceOffered, type StatusRead } from "../lib/replace";
  import { href } from "../lib/route";
  import type { Row } from "../lib/sgr";
  import AnswerPanel from "./AnswerPanel.svelte";
  import PromptBox from "./PromptBox.svelte";

  interface Props {
    project: string;
    agent: string;
    row: AgentRow | null;
    rows?: Row[];
    dialog?: Dialog | null;
    stale?: string;
    write: Write;
    writes?: Writes;
    newId?: () => string;
  }

  let {
    project, agent, row, rows = [], dialog = null, stale = "", write, writes = $bindable(emptyWrites()), newId = callId,
  }: Props = $props();

  const get = () => writes;
  const set = (w: Writes) => (writes = w);

  const control = $derived(controlOf(row));
  const task = $derived(control === "resume" ? row?.task || "" : "");
  const promptTo: Target = $derived({ kind: "prompt", agent });
  const resumeTo: Target = $derived({ kind: "resume", task });
  const interruptTo: Target = $derived({ kind: "interrupt", agent });
  const answeringNow = $derived(answering(row));
  const answerTo: Target = $derived({ kind: "answer", agent, keys: [] });
  const answerKey = $derived(targetKey(answerTo));
  const startTo: Target = $derived({ kind: "start", agent, fresh: false });
  // Start is the lead's or a role agent's: serve starts the integrator and a lane worker itself
  const starting = $derived(control === "stopped" && !!row?.can.start && row.role !== "integrator" && row.role !== "worker");
  // Start fresh shows once the last start was refused for no session, and stays while the last start was a fresh one
  const freshOffered = $derived.by(() => {
    const s = sentTo(writes, startTo);
    return !!s && (s.code === "no_session" || (s.target.kind === "start" && s.target.fresh));
  });
  let slotEl: HTMLElement | undefined = $state();

  // the Resume box opens on its button, and stays open while its task has a draft or a send that may still land
  let opened = $state("");
  const resumeOpen = $derived(!!task && (opened === task || draftOf(writes, resumeTo) !== "" || !!sentTo(writes, resumeTo)));

  const held = (t: Target) => unresolved(writes, t);
  const pending = (t: Target) => sentTo(writes, t)?.state === "pending";
  const send = (t: Target, text: string) => submit(get, set, write, t, text, newId());

  // The offer's record, this page's own for this agent: the interrupts begun here (call id -> prompts sent before it),
  // the call ids that are not this page's to take (found at mount, or taken already), the prompts sent, and the newest
  // interrupt that settled done here (the status read then, the prompts sent before it began) with the reads since.
  const begun = new Map<string, number>();
  let taken = new Set<string>();
  let prompts = $state(0);
  let settled = $state.raw<{ at: StatusRead; prompts: number } | null>(null);
  let reads = $state.raw<StatusRead[]>([]);
  // a switch of agent (and the mount) starts the record anew: nothing found in the writes now is this page's
  $effect.pre(() => {
    void agent;
    untrack(() => {
      begun.clear();
      taken = new Set([...Object.values(writes.sent), ...writes.settled].map((s) => s.callId));
      prompts = 0;
      settled = null;
      reads = [];
    });
  });
  // every status read after an interrupt settled
  $effect.pre(() => {
    const r: StatusRead = { row, stale };
    untrack(() => {
      if (settled) reads = [...reads, r];
    });
  });
  // an interrupt to this agent begins here (its first sight, pending), then settles done: the offer's start
  $effect.pre(() => {
    const s = sentTo(writes, interruptTo);
    const done = writes.settled.filter((d) => d.target.kind === "interrupt" && d.target.agent === agent);
    untrack(() => {
      if (s && !taken.has(s.callId) && !begun.has(s.callId)) begun.set(s.callId, prompts);
      const fresh = done.filter((d) => !taken.has(d.callId));
      for (const d of fresh) taken.add(d.callId);
      if (!fresh.length) return;
      settled = { at: { row, stale }, prompts: begun.get(fresh[0].callId) ?? 0 };
      reads = [];
    });
  });
  // "Replace its input line" goes with one send (clear), then turns off
  let replace = $state(false);
  const offered = $derived(replaceOffered(settled?.at ?? null, reads, prompts - (settled?.prompts ?? 0)));
  // it never carries over to another agent or to a later offer
  $effect.pre(() => {
    void [agent, offered];
    return () => (replace = false);
  });
  function sendPrompt(text: string) {
    const clear = offered && replace;
    replace = false;
    prompts++;
    return send(clear ? { kind: "prompt", agent, clear } : promptTo, text);
  }
  function retry(s: Sent) {
    if (s.target.kind === "prompt" && s.target.agent === agent) prompts++;
    return submit(get, set, write, s.target, s.text, s.callId);
  }
  const press = async (keys: string[], text?: string) =>
    (await submit(get, set, write, { kind: "answer", agent, keys }, text ?? "", newId()))?.state === "done";

  const shown = $derived(shownSend(writes, row));
  // The line's words: an indeterminate send says the page is asking serve again for its window, then that it waits for
  // the owner.
  const shownText = $derived.by(() => {
    if (!shown) return "";
    if (shown.state === "pending") return "sending…";
    if (shown.state === "done") return shown.reply || "sent";
    if (shown.target.kind === "start" && shown.code === "stopped") return "The project is stopped: serve starts no agent in it (obor start wakes it).";
    if (shown.state === "indeterminate") {
      return asking(shown, Math.max(tick.now, Date.now() / 1000) * 1000)
        ? "No answer yet: it may have landed. Asking serve again…"
        : "No answer yet: it may have landed.";
    }
    return shown.why;
  });
  // the outcome names its target unless that target's control is on screen now
  const labelled = $derived.by(() => {
    if (!shown) return false;
    const k = targetKey(shown.target);
    const here = [control === "prompt" ? targetKey(promptTo) : "", task ? targetKey(resumeTo) : "",
      canInterruptNow(row) ? targetKey(interruptTo) : "", answeringNow ? answerKey : "", starting ? targetKey(startTo) : ""];
    return !here.includes(k);
  });
</script>

<div class="slot" data-control={control || undefined} bind:this={slotEl}>
  {#if shown}
    {@const label = labelled ? targetLabel(shown.target) + ": " : ""}
    {@const bad = shown.state === "refused" || shown.state === "indeterminate"}
    <p class="out" class:bad role={bad ? "alert" : "status"} data-state={shown.state} data-code={shown.code || undefined}>
      <span class="otext">{label}{shownText}</span>
      {#if shown.code === "disabled"}<a href={href.setup(project)}>open Setup</a>{/if}
      {#if shown.state === "indeterminate"}<Button class="btn sm" onclick={() => retry(shown)}>Ask again</Button>{/if}
      {#if shown.state !== "pending"}<Button class="btn sm" onclick={() => set(dismiss(writes, shown.target))}>{shown.state === "indeterminate" ? "Discard" : "Dismiss"}</Button>{/if}
    </p>
  {:else}
    <p class="out" role="status"></p>
  {/if}

  {#if control === "prompt" && row}
    <PromptBox label="Prompt {agent}" limit={row.prompt_max || 0} pending={pending(promptTo)} blocked={held(promptTo)}
      bind:text={() => draftOf(writes, promptTo), (v) => set(setDraft(writes, promptTo, v))}
      placeholder={placeholderOf(row, agent)} option={offered ? "Replace its input line" : ""} bind:on={replace}
      send={sendPrompt} />
  {:else if control === "resume"}
    {#if resumeOpen}
      {#key task}
        <p class="line small">Resume {task} — your word goes on the task (obor resume)</p>
        <PromptBox label="Resume {task}" action="Resume" pending={pending(resumeTo)} blocked={held(resumeTo)}
          bind:text={() => draftOf(writes, resumeTo), (v) => set(setDraft(writes, resumeTo, v))}
          placeholder="Your word on the task (obor resume)" send={(t) => send(resumeTo, t)} />
        <p class="line small muted">A lane worker takes no typed prompt: Resume puts your word on its task.</p>
      {/key}
    {:else}
      <Button class="btn touch" onclick={() => (opened = task)}>Resume {task}…</Button>
    {/if}
  {:else if answeringNow && row}
    <AnswerPanel note={row.note || ""} {rows} {dialog} digits={!!row.dialog?.digits} text={!!row.dialog?.text} {press}
      busy={held(answerTo)} bind:answer={() => draftOf(writes, answerTo), (v) => set(setDraft(writes, answerTo, v))}
      keysIn={() => slotEl?.parentElement} />
  {:else if control === "answer" && row}
    <p class="line card-line" data-tone="wait">
      Waiting at a dialog{row.note ? ` (${row.note})` : ""}: answer it in the terminal.{#if !anyVerb(row.can)}{" "}Web control is off: turn web.control on under <a href={href.setup(project)}>Setup → Web</a> to answer it here.{/if}
    </p>
  {:else if control === "stopped" && row?.role === "integrator"}
    <p class="line card-line">{agent} is stopped: serve starts it for its next job.</p>
  {:else if control === "stopped" && row?.role === "worker"}
    <p class="line card-line">
      {#if row.task}{agent} is not running: serve starts it on {row.task}'s dispatch, or in a shell: <code>obor resume {row.task}</code>{:else}{agent} is not running: serve starts it when a task is dispatched to its lane.{/if}
    </p>
  {:else if control === "stopped"}
    <p class="line card-line">{agent} is not running. In a shell: <code>obor restart {agent}</code></p>
    {#if starting}
      <div class="starts">
        <Button class="btn touch" disabled={held(startTo)} onclick={() => send(startTo, "")}>Start {agent}</Button>
        {#if freshOffered}
          <Button class="btn touch" disabled={held(startTo)} onclick={() => send({ ...startTo, fresh: true }, "")}>Start fresh</Button>
        {/if}
      </div>
    {/if}
  {:else if control === "integrator"}
    <p class="line small muted">The integrator takes its work from serve: use obor resume in the terminal.</p>
  {:else if control === "off"}
    <p class="line small muted">Web control is off: reads only. Turn web.control on under <a href={href.setup(project)}>Setup → Web</a> to {offVerbs(row?.role || "")}.</p>
  {:else if control === "free"}
    <p class="line small muted">No task on this lane: nothing to resume.</p>
  {/if}
</div>

<style>
  .slot {
    display: flex; flex-direction: column; gap: 6px; min-width: 0; padding: 6px 12px 10px;
    border-top: 1px solid var(--line); background: var(--surface);
  }
  /* the status line: one fixed line, newest wins, so nothing under it moves */
  .out {
    display: flex; align-items: center; gap: 8px; height: 18px; margin: 0; overflow: hidden; font-size: 12px;
    line-height: 18px; color: var(--muted); white-space: nowrap;
  }
  .out.bad { color: var(--bad); }
  .otext { overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .out :global(.btn.sm) { height: 18px; padding: 0 6px; font-size: 11px; flex: none; }
  .line { margin: 0; overflow-wrap: anywhere; }
  .card-line { padding: 10px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--sunk); font-size: 13px; }
  .card-line[data-tone="wait"] { border-color: color-mix(in srgb, var(--wait) 45%, var(--line)); color: var(--wait); }
  .slot :global(.btn.touch) { height: var(--ui-touch); align-self: flex-start; }
  .starts { display: flex; flex-wrap: wrap; gap: 8px; }
  /* the box's label is its placeholder here; it stays its accessible name */
  .slot :global(.plabel) {
    position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap;
  }
</style>
