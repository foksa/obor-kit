<script lang="ts" module>
  import {
    dismiss, isBlockedRefusal, sendWrite, targetKey, unresolved, type Sent, type Target, type Write, type Writes,
  } from "../client/session";
  import type { AgentRow } from "../client/types";

  // Control is what the slot holds for a row: the prompt box (lead, role, drive), the Resume button and box (a lane
  // worker on a task; "free": a lane with none), the interim Answer line (blocked at a dialog), or a line: the
  // integrator's, a stopped agent's, web control off ("off" for the role classes it switches, "readonly" for others);
  // "" holds nothing (no row yet, or a row whose only verb is Interrupt, in the header).
  export type Control = "" | "prompt" | "resume" | "free" | "answer" | "integrator" | "stopped" | "off" | "readonly";

  // The role classes whose controls only web.control turns off; the integrator takes none.
  const SWITCHED = ["lead", "role", "drive", "worker"];

  export function controlOf(row: AgentRow | null): Control {
    if (!row) return "";
    if (row.role === "integrator") return "integrator";
    if (!row.status || row.status === "stopped") return "stopped";
    if (!(row.can.prompt || row.can.interrupt || row.can.resume)) return SWITCHED.includes(row.role) ? "off" : "readonly";
    if (row.status === "blocked") return "answer";
    if (row.role === "worker") return row.task && row.can.resume ? "resume" : "free";
    return row.can.prompt ? "prompt" : "";
  }

  // canInterruptNow is whether the header offers Interrupt: the row allows it and the agent works or waits.
  export const canInterruptNow = (row: AgentRow | null) =>
    !!row?.can.interrupt && (row.status === "working" || row.status === "blocked");

  const open = (s: Sent) => s.state === "pending" || s.state === "indeterminate";

  // statusShows is whether the status line may show s beside row: a blocked refusal only until the Answer line speaks
  // for it (the row is blocked, or the store marked it blockedSeen); the store's settle decides when it goes.
  const statusShows = (s: Sent, row: AgentRow | null): boolean =>
    !isBlockedRefusal(s) || (!s.blockedSeen && row?.status !== "blocked");

  // shownSend is the one send the status line shows beside row: the newest (last's) unless another may still land,
  // which then waits for the owner in its place.
  export function shownSend(w: Writes, last: Target | null, row: AgentRow | null): Sent | null {
    const all = Object.values(w.sent).filter((s) => statusShows(s, row));
    const newest = last ? all.find((s) => targetKey(s.target) === targetKey(last)) ?? null : null;
    const waiting = all.filter(open);
    if (newest && (open(newest) || !waiting.length)) return newest;
    return waiting[0] ?? newest;
  }

  // submit is a new send (or a retry, with its own id) of text to t from the console: the settled outcomes of other
  // targets go (the status line shows one), t becomes the newest, and sendWrite records it on the Writes.
  export function submit(
    get: () => Writes, set: (w: Writes) => void, setLast: (t: Target) => void, write: Write, t: Target, text: string,
    id: string,
  ): Promise<void> {
    let w = get();
    for (const s of Object.values(w.sent)) if (targetKey(s.target) !== targetKey(t) && !unresolved(w, s.target)) w = dismiss(w, s.target);
    set(w);
    setLast(t);
    return sendWrite(get, set, write, t, text, id);
  }
</script>

<script lang="ts">
  // ControlSlot is the console's docked bottom: one status line (the newest outcome of the page's sends) over the one
  // control the agent takes now (controlOf). Drafts and sends live in the page's Writes, keyed by their target: a
  // resume draft stays with its task; while a target's last send is unresolved its Send or Resume sends nothing:
  // ask again with its call id, or discard it to send anew.
  import { Button } from "@ui-sdk/svelte/button";
  import { asking, callId, draftOf, emptyWrites, sentTo, setDraft, targetLabel } from "../client/session";
  import { tick } from "../lib/clock.svelte";
  import { href } from "../lib/route";
  import PromptBox from "./PromptBox.svelte";

  interface Props {
    project: string;
    agent: string;
    row: AgentRow | null;
    write: Write;
    writes?: Writes;
    last?: Target | null;
    newId?: () => string;
  }

  let {
    project, agent, row, write, writes = $bindable(emptyWrites()), last = $bindable(null), newId = callId,
  }: Props = $props();

  const get = () => writes;
  const set = (w: Writes) => (writes = w);
  const setLast = (t: Target) => (last = t);

  const control = $derived(controlOf(row));
  const task = $derived(control === "resume" ? row?.task || "" : "");
  const promptTo: Target = $derived({ kind: "prompt", agent });
  const resumeTo: Target = $derived({ kind: "resume", task });
  const interruptTo: Target = $derived({ kind: "interrupt", agent });

  // the Resume box opens on its button, and stays open while its task has a draft or a send that may still land
  let opened = $state("");
  const resumeOpen = $derived(!!task && (opened === task || draftOf(writes, resumeTo) !== "" || !!sentTo(writes, resumeTo)));

  const held = (t: Target) => unresolved(writes, t);
  const pending = (t: Target) => sentTo(writes, t)?.state === "pending";
  const send = (t: Target, text: string) => submit(get, set, setLast, write, t, text, newId());
  const retry = (s: Sent) => submit(get, set, setLast, write, s.target, s.text, s.callId);

  const shown = $derived(shownSend(writes, last, row));
  // The line's words: an indeterminate send says the page is asking serve again for its window, then that it waits for
  // the owner.
  const shownText = $derived.by(() => {
    if (!shown) return "";
    if (shown.state === "pending") return "sending…";
    if (shown.state === "done") return shown.reply || "sent";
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
      canInterruptNow(row) ? targetKey(interruptTo) : ""];
    return !here.includes(k);
  });
</script>

<div class="slot" data-control={control || undefined}>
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
      placeholder="Prompt {agent} — typed into its pane as yours" send={(t) => send(promptTo, t)} />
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
  {:else if control === "answer"}
    <p class="line card-line" data-tone="wait">Waiting at a dialog{row?.note ? ` (${row.note})` : ""}: answer it in the terminal.</p>
  {:else if control === "stopped"}
    <p class="line card-line">{agent} is not running. In a shell: <code>obor restart {agent}</code></p>
  {:else if control === "integrator"}
    <p class="line small muted">The integrator takes its work from serve: use obor resume in the terminal.</p>
  {:else if control === "off"}
    <p class="line small muted">Web control is off: reads only. Turn web.control on under <a href={href.setup(project)}>Setup → Web</a> to {row?.role === "worker" ? "resume and interrupt" : "prompt and interrupt"}.</p>
  {:else if control === "readonly"}
    <p class="line small muted">No web control for this agent: reads only.</p>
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
  /* the box's label is its placeholder here; it stays its accessible name */
  .slot :global(.plabel) {
    position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap;
  }
</style>
