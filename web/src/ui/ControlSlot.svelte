<script lang="ts" module>
  import type { Form } from "../lib/question";

  // forms is every question form's state for the page's life, by project, agent and question id: a question that
  // goes away for a poll and comes back, or a switch of agent and back, finds its choices, face and reply as they were.
  const forms: Record<string, Form> = $state({});
  const formKey = (project: string, agent: string, id: string) => `${project}\n${agent}\n${id}`;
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
  // refusal, the draft kept. The Answer panel shows the dialog as serve reads it (the row's dialog.read), else dialog's
  // choices (the page reads it once from rows, the screen's current rows, which give the highlight in both cases;
  // screens counts the stream's screen events, which end the panel's line on a press) and sends each key or action as
  // one send through the answer route (Submit answers' done says "Submitted"), its keys held while the agent's last
  // answer may still land; its free-text answer is the answer target's draft, emptied
  // only by a send serve took; its desktop keys press only with the focus in the console the slot docks in (its parent). A stopped agent the row may
  // start (can.start) gets Start beside its CLI twin: its recorded session resumed; after a no_session refusal (the
  // lead with none), Start fresh: a new session with its role's first prompt.
  // At a question the agent asked (the row's question), the panel shows its form by the face rule (faceOf): its state
  // is forms' entry for that question id, its Submit one send of the answers through the same answer target (so keys
  // and the form go one at a time), serve's reply to it is recorded on that entry whenever it comes, and a key pressed
  // from the panel while the row carries the question keeps that question on the keys face. A question that leaves the
  // row stays on the panel a while (keptFor: with no word on how it ended, it may come back with its id: a torn poll, a
  // working blink; once its form went in, the Answered card's dwell); a word (asked for it, a closing action from here
  // answered done, the row idle or stopped) ends it at once. When it leaves the panel (the row is not blocked, or
  // carries another question) the status line says how it ended (leftLine: answered or submitted from here, closed in
  // the terminal, answered from another page, closed), until the next status. The panel is keyed by its dialog (the
  // question's id, else the dialog's type and its blocked spell): a later dialog starts clean. A stale status keeps the
  // panel only KEPT_MS.
  import { untrack } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  import type { AnswerAction } from "../client/api";
  import type { AgentRow } from "../client/types";
  import { tick } from "../lib/clock.svelte";
  import { answering, canInterruptNow, controlOf, offVerbs, placeholderOf, submit } from "../lib/console";
  import {
    KEPT_MS, afterReply, answeredLine, askedOf, bodyOf, closes, keptFor, leftLine, newForm, pressedOn, questionOf,
    refusedLine, statusEnds, submittedLine, type Choice, type RowQuestion,
  } from "../lib/question";
  import type { Dialog } from "../lib/dialog";
  import {
    anyVerb, asking, callId, dismiss, draftOf, emptyWrites, sentTo, setDraft, shownSend, targetKey, targetLabel,
    unresolved, type Sent, type Target, type Write, type Writes,
  } from "../lib/writes";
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
    screens?: number;
    dialog?: Dialog | null;
    stale?: string;
    write: Write;
    writes?: Writes;
    newId?: () => string;
  }

  let {
    project, agent, row, rows = [], screens = 0, dialog = null, stale = "", write, writes = $bindable(emptyWrites()), newId = callId,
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
  // closedBy is the last action from here that closes its dialog (closes, on the read it was pressed on): its call id
  // and the question it was pressed at ("": none). Its done reply is a word on how that question ended (closedHere).
  let closedBy: { callId: string; q: string } | null = null;
  const closedHere = (id: string, settled: Sent[]) =>
    !!closedBy && closedBy.q === id && settled.some((d) => d.callId === closedBy?.callId && d.code !== "partial");
  const press = (keys: string[], text?: string, action?: AnswerAction) => {
    if (question) setForm(pressedOn(form ?? newForm(question)));
    const t: Target = action ? { kind: "answer", agent, keys: [], action } : { kind: "answer", agent, keys };
    const id = newId();
    if (action && closes(row?.dialog?.read ?? null, action.name)) closedBy = { callId: id, q: question?.id ?? "" };
    return submit(get, set, write, t, text ?? "", id);
  };

  // the question form: the row's question, or the one kept a while after it left the row (kept), its state here, the
  // state of its send, and its Submit
  const rowQuestion = $derived(answeringNow ? questionOf(row) : null);
  let kept = $state.raw<RowQuestion | null>(null);
  let seen: { agent: string; q: RowQuestion } | null = null; // the last question the row carried, while it carries it or is kept
  let keptBy = ""; // what set the kept question's stay: its send running, a word on how it ended, its form gone in
  let keptTimer: ReturnType<typeof setTimeout> | undefined;
  const keep = (q: RowQuestion | null, ms: number) => {
    clearTimeout(keptTimer);
    kept = q && ms > 0 ? q : null;
    if (kept && ms !== Infinity) keptTimer = setTimeout(() => {
      kept = null;
      seen = null;
    }, ms);
  };
  const question = $derived(rowQuestion ?? kept);
  const form = $derived(question ? forms[formKey(project, agent, question.id)] ?? null : null);
  const asked = $derived.by(() => {
    const s = sentTo(writes, answerTo);
    return s?.target.kind === "answer" && s.target.question ? s : null;
  });
  const formState = $derived.by(() => {
    if (form?.sent) return "sent" as const;
    if (!question || asked?.target.kind !== "answer" || asked.target.question?.id !== question.id) return "open" as const;
    return asked.state === "pending" ? "sending" as const : asked.state === "indeterminate" ? "unsure" as const : "open" as const;
  });
  // A stale status (its read fails: the row is the last one read) is no word on the dialog: the panel keeps it for
  // KEPT_MS of the page on view, then gives way to a line that says so, until a status is read again (a form that is
  // sending or went in keeps its own rules).
  let visible = $state(typeof document === "undefined" || document.visibilityState !== "hidden");
  $effect(() => {
    const onView = () => (visible = document.visibilityState !== "hidden");
    document.addEventListener("visibilitychange", onView);
    return () => document.removeEventListener("visibilitychange", onView);
  });
  const isStale = $derived(!!stale);
  let staleOut = $state(false);
  $effect(() => {
    if (!isStale) {
      staleOut = false;
      return;
    }
    if (!visible || untrack(() => staleOut)) return;
    const t = setTimeout(() => (staleOut = true), KEPT_MS);
    return () => clearTimeout(t);
  });
  const panelShown = $derived(!!row && (!staleOut || formState !== "open") && (answeringNow || !!kept));
  // The panel is keyed by its dialog, so all its state for that dialog ends with it: the question's id, else the
  // dialog's type and since when the row is blocked at it (spell: a since a second or two off, as the status's age
  // rounds, is the same spell).
  let spell = $state.raw<{ agent: string; type: string; since: number } | null>(null);
  $effect.pre(() => {
    const r = row;
    const a = agent;
    const on = answeringNow;
    untrack(() => {
      if (!on || !r) {
        spell = null;
        return;
      }
      const type = r.dialog?.type ?? "";
      const since = r.since ?? 0;
      if (spell && spell.agent === a && spell.type === type && Math.abs(since - spell.since) <= 2) return;
      spell = { agent: a, type, since };
    });
  });
  const panelKey = $derived(question ? `${agent} q ${question.id}` : `${agent} d ${spell?.type ?? ""} ${spell?.since ?? 0}`);
  const setForm = (f: Form) => {
    if (question) forms[formKey(project, agent, question.id)] = f;
  };
  function ask(choices: Choice[]) {
    if (!question) return;
    const q = question;
    setForm({ ...(form ?? newForm(q)), choices });
    void submit(get, set, write, { kind: "answer", agent, keys: [], question: bodyOf(q, choices) }, "", newId());
  }
  // serve's reply to a form's send, recorded on that question's form whenever it comes (Ask again's too)
  $effect.pre(() => {
    const s = asked;
    if (!s || s.target.kind !== "answer" || !s.target.question || s.state === "pending" || s.state === "indeterminate") return;
    const k = formKey(project, s.target.agent, s.target.question.id);
    untrack(() => {
      const f = forms[k];
      if (!f) return;
      const next = afterReply(f, s);
      if (next.sent !== f.sent || next.fallen !== f.fallen || next.keys !== f.keys) forms[k] = next;
    });
  });
  // a question that left the row stays a while (after the reply above is on its form: the stay reads it)
  $effect.pre(() => {
    const q = rowQuestion;
    const r = row;
    const a = agent;
    // the last question's send and its form: a reply to it may set the stay anew
    const s = sentTo(writes, answerTo);
    const f = seen ? forms[formKey(project, a, seen.q.id)] ?? null : null;
    const sent = !!f?.sent;
    const settled = writes.settled;
    untrack(() => {
      if (seen && seen.agent !== a) {
        seen = null;
        keep(null, 0);
      }
      if (q) {
        seen = { agent: a, q };
        keep(null, 0);
        return;
      }
      if (!seen) return;
      const prev = seen.q;
      const sending = s?.target.kind === "answer" && s.target.question?.id === prev.id &&
        (s.state === "pending" || s.state === "indeterminate");
      // a word on how it ended: asked for it, a closing action from here answered done, or a status that ends it
      const word = askedOf(r)?.id === prev.id || closedHere(prev.id, settled) || statusEnds(r?.status);
      const by = `${sending} ${word} ${sent}`;
      if (kept === prev && keptBy === by) return; // kept already, for the same reason
      keptBy = by;
      keep(prev, keptFor(f, word, sending, Date.now()));
      if (!kept) seen = null;
    });
  });
  $effect(() => () => clearTimeout(keptTimer));
  // left is the status line for a question that left, and the agent and status it was said at: shown until the status
  // changes (a repeat of the same status, its since a second off, keeps it)
  let left = $state.raw<{ text: string; agent: string; status: string } | null>(null);
  let lastQ: { agent: string; id: string; n: number } | null = null;
  $effect.pre(() => {
    const r = row;
    const q = question;
    const a = agent;
    untrack(() => {
      if (lastQ && lastQ.agent !== a) lastQ = null;
      // the question left the panel: the row is not blocked, or carries another question
      if (lastQ && q?.id !== lastQ.id && (r?.status !== "blocked" || q)) {
        const k = formKey(project, a, lastQ.id);
        const s = sentTo(writes, { kind: "answer", agent: a, keys: [] });
        // a send from here that may still land: its form's, or a key or action (its reply then says how it went)
        const pending = !!s && unresolved(writes, s.target) && s.target.kind === "answer" &&
          (!s.target.question || s.target.question.id === lastQ.id);
        const word = askedOf(r);
        const text = leftLine(forms[k] ?? null, lastQ.n, pending, word?.id === lastQ.id ? word : null, Date.now(),
          closedHere(lastQ.id, writes.settled));
        left = text ? { text, agent: a, status: r?.status ?? "" } : null;
        lastQ = null;
      }
      if (q) lastQ = { agent: a, id: q.id, n: q.questions.length };
    });
  });
  const leftShown = $derived(left && left.agent === agent && left.status === (row?.status ?? "") ? left.text : "");

  const shown = $derived(shownSend(writes, row));
  // The line's words: an indeterminate send says the page is asking serve again for its window, then that it waits for
  // the owner.
  const shownText = $derived.by(() => {
    if (!shown) return "";
    if (shown.state === "pending") return "sending…";
    const q = shown.target.kind === "answer" ? shown.target.question : undefined;
    if (q && shown.state === "done") {
      return shown.code === "partial" ? shown.reply || "Not all answers went in." : answeredLine(q.answers.length, shown.at);
    }
    if (q && shown.state === "refused" && (shown.code === "gone" || shown.code === "busy")) {
      const word = askedOf(row);
      return refusedLine(word?.id === q.id ? word : null, shown.at);
    }
    const action = shown.target.kind === "answer" ? shown.target.action : undefined;
    if (action?.name === "submit" && shown.state === "done" && shown.code !== "partial") return submittedLine(shown.at);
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
      canInterruptNow(row) ? targetKey(interruptTo) : "", panelShown ? answerKey : "", starting ? targetKey(startTo) : ""];
    return !here.includes(k);
  });
</script>

<div class="slot" data-control={control || undefined} bind:this={slotEl}>
  {#if leftShown && !(shown && (shown.state === "pending" || shown.state === "indeterminate"))}
    <p class="out" role="status" data-state="left"><span class="otext">{leftShown}</span></p>
  {:else if shown}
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

  {#if panelShown && row}
    {#key panelKey}
      <AnswerPanel note={row.note || ""} {rows} {screens} {dialog} read={row.dialog?.read ?? null} digits={!!row.dialog?.digits} text={!!row.dialog?.text}
        free={row.dialog?.free ?? 0} typed={!!row.dialog?.typed} {press}
        busy={held(answerTo)} bind:answer={() => draftOf(writes, answerTo), (v) => set(setDraft(writes, answerTo, v))}
        keysIn={() => slotEl?.parentElement} {question} {form} {formState} {agent} onform={setForm} {ask} />
    {/key}
  {:else if control === "answer" && staleOut}
    <p class="line card-line" data-tone="wait">{agent}'s status can't be read now: the dialog may have ended. Its screen shows where it is.</p>
  {:else if control === "prompt" && row}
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
