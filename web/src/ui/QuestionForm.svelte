<script lang="ts">
  // QuestionForm is the Answer panel's form face: the question an agent asked through its tool, headed by who asks
  // (agent) and how many questions, one fieldset per
  // question in the agent's order (its header over the legend when there are two or more), each option a whole-row
  // radio (single choice) or checkbox (multi-select) with its description under the label, and the own answer's row
  // last (only where the question takes one: typing selects it). A tap only selects; nothing goes until Submit, which
  // waits for every question (the line before it names the first one without an answer). Enter in the own answer's
  // field never submits (there is no form element to submit); ⌘/Ctrl+Enter and the button do, only while the dialog is
  // at its start (question.start: serve's walk starts only there). The line under the head says Submit types the
  // answers into the dialog. While its send has no answer or may have landed (state), the sections stay as chosen,
  // disabled, and the foot is one status line; once it went in (sent), the Answered card takes the form's box: when
  // (at, ms), each question's name and its answer, and that agent carries on.
  // Questions and labels are plain text and wrap. On a phone the sections scroll inside at most 70 % of the console's
  // height (all of it but the header and the slot's status line while the own answer's field has focus), on a desktop
  // 60 %, side by side in columns at least 260 px wide; the foot stays. held (another answer to the agent may still
  // land) holds Submit too.
  import { Button } from "@ui-sdk/svelte/button";
  import { Checkbox, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { Input } from "@ui-sdk/svelte/input";
  import { Radio, RadioGroup, RadioIndicator } from "@ui-sdk/svelte/radio";
  import {
    FORM_LINE, SENDING, UNSURE, answeredRows, carriesOn, firstUnanswered, formHead, hhmm, pick, pickOwn, typeOwn, unansweredLine,
    type Choice, type Question, type RowQuestion,
  } from "../lib/question";

  interface Props {
    question: RowQuestion;
    choices: Choice[];
    agent: string;
    // open: the owner chooses; sending: its send has no answer yet; unsure: it may have landed; sent: it went in
    state?: "open" | "sending" | "unsure" | "sent";
    at?: number;
    held?: boolean;
    onchoices: (c: Choice[]) => void;
    onkeys: () => void;
    onsubmit: () => void;
  }

  let { question, choices, agent, state = "open", at = 0, held = false, onchoices, onkeys, onsubmit }: Props = $props();

  const uid = $props.id();
  const several = $derived(question.questions.length > 1);
  const open = $derived(state === "open");
  const complete = $derived(firstUnanswered(question, choices) < 0);
  const waiting = $derived(unansweredLine(question, choices));
  const foot = $derived(state === "sending" ? SENDING : state === "unsure" ? UNSURE : "");
  const answers = $derived(state === "sent" ? answeredRows(question, choices) : []);

  const choiceAt = (i: number): Choice => choices[i] ?? { options: [], text: "", own: false };
  function change(i: number, next: Choice) {
    if (!open) return;
    onchoices(question.questions.map((_, j) => (j === i ? next : choiceAt(j))));
  }
  const radioValue = (c: Choice): string | null => (c.own ? "own" : c.options.length ? String(c.options[0]) : null);
  function radio(i: number, q: Question, v: string | null) {
    if (v === null) return;
    change(i, v === "own" ? pickOwn(q, choiceAt(i)) : pick(q, choiceAt(i), Number(v)));
  }
  function check(i: number, q: Question, opt: number, on: boolean) {
    if (choiceAt(i).options.includes(opt) !== on) change(i, pick(q, choiceAt(i), opt));
  }
  function checkOwn(i: number, q: Question, on: boolean) {
    if (choiceAt(i).own !== on) change(i, pickOwn(q, choiceAt(i)));
  }
  const ownLabel = (q: Question) => {
    const name = q.header || (several ? q.question : "");
    return name ? `${name}: your own answer` : "Your own answer";
  };

  function submit() {
    if (open && question.start && complete && !held) onsubmit();
  }

  // Enter in a field never submits; ⌘/Ctrl+Enter anywhere in the form does.
  function keydown(e: KeyboardEvent) {
    if (e.key !== "Enter" || e.isComposing) return;
    if (e.metaKey || e.ctrlKey) {
      e.preventDefault();
      submit();
      return;
    }
    if (e.target instanceof HTMLInputElement) e.preventDefault();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions (the keys belong to the fields and buttons inside) -->
<section class="qform" aria-label="Answer the questions" onkeydown={keydown} data-state={state}>
  {#if state === "sent"}
  <div class="answered">
    <p class="ahead"><span class="check" aria-hidden="true">✓</span>Answered · {hhmm(at)}</p>
    <dl class="arows">
      {#each answers as a, i (i)}
        <div class="arow"><dt>{a.name}</dt><dd>{a.answer}</dd></div>
      {/each}
    </dl>
    <p class="carry">{carriesOn(agent)}</p>
  </div>
  {:else}
  <div class="scroll">
    <div class="top">
      <strong class="head">{formHead(agent, question.questions.length)}</strong>
      <span class="formline">{FORM_LINE}</span>
    </div>
    <div class="sections" class:dim={!open}>
      {#each question.questions as q, i (i)}
        {@const c = choiceAt(i)}
        <fieldset class="q" disabled={!open}>
          <legend id="{uid}-q{i}">
            {#if several && q.header}<span class="qhead">{q.header}</span>{/if}
            <span class="qtext">{q.question}</span>
          </legend>
          {#if q.multi}
            {#each q.options as o, j (j)}
              <label class="opt" data-on={c.options.includes(j) ? "" : undefined} data-slot="label">
                <Checkbox checked={c.options.includes(j)} onCheckedChange={(v) => check(i, q, j, v === true)}>
                  <CheckboxIndicator />
                </Checkbox>
                <span class="words"><span class="label">{o.label}</span>{#if o.description}<span class="desc">{o.description}</span>{/if}</span>
              </label>
            {/each}
            {#if q.own}
              <div class="opt own" data-on={c.own ? "" : undefined}>
                <Checkbox checked={c.own} aria-label={ownLabel(q)} onCheckedChange={(v) => checkOwn(i, q, v === true)}>
                  <CheckboxIndicator />
                </Checkbox>
                <Input class="ownbox" aria-label={ownLabel(q)} placeholder="Your own answer" value={c.text}
                  data-off={c.own ? undefined : ""} onValueChange={(v: string) => change(i, typeOwn(q, choiceAt(i), v))} />
              </div>
            {/if}
          {:else}
            <RadioGroup class="radios" aria-labelledby="{uid}-q{i}" value={radioValue(c)} onValueChange={(v) => radio(i, q, v)}>
              {#each q.options as o, j (j)}
                <label class="opt" data-on={!c.own && c.options[0] === j ? "" : undefined} data-slot="label">
                  <Radio value={String(j)}><RadioIndicator /></Radio>
                  <span class="words"><span class="label">{o.label}</span>{#if o.description}<span class="desc">{o.description}</span>{/if}</span>
                </label>
              {/each}
              {#if q.own}
                <div class="opt own" data-on={c.own ? "" : undefined}>
                  <Radio value="own" aria-label={ownLabel(q)}><RadioIndicator /></Radio>
                  <Input class="ownbox" aria-label={ownLabel(q)} placeholder="Your own answer" value={c.text}
                    data-off={c.own ? undefined : ""} onValueChange={(v: string) => change(i, typeOwn(q, choiceAt(i), v))} />
                </div>
              {/if}
            </RadioGroup>
          {/if}
        </fieldset>
      {/each}
    </div>
  </div>

  <div class="foot">
    {#if foot}
      {#if state === "sending"}<span class="spin" aria-hidden="true"></span>{/if}
      <span class="sending" role="status">{foot}</span>
    {:else}
      <Button class="btn quiet keys" onclick={onkeys}>Keys</Button>
      <span class="gap"></span>
      {#if waiting}<span class="waiting">{waiting}</span>{/if}
      <Button class="btn primary submit" disabled={!question.start || !complete || held} aria-keyshortcuts="Meta+Enter Control+Enter" onclick={submit}>Submit</Button>
    {/if}
  </div>
  {/if}
</section>

<style>
  .qform {
    display: flex; flex-direction: column; min-width: 0; min-height: 0;
    max-height: calc(var(--vvh, 100dvh) * 0.7);
  }
  .scroll { display: flex; flex-direction: column; gap: 14px; min-height: 0; overflow-y: auto; overscroll-behavior: contain; }
  .top { display: flex; flex-direction: column; gap: 2px; }
  .head { color: var(--wait); font-size: 13px; }
  .formline { color: var(--muted); font-size: 12px; }
  .answered { display: flex; flex-direction: column; gap: 8px; min-width: 0; overflow-y: auto; }
  .ahead { display: flex; align-items: center; gap: 6px; margin: 0; color: var(--fg); font-size: 14px; font-weight: 600; }
  .check { color: var(--ok); }
  .arows { display: flex; flex-direction: column; gap: 4px; margin: 0; }
  .arow { display: flex; flex-wrap: wrap; gap: 4px 10px; font-size: 13px; }
  .arow dt { color: var(--muted); }
  .arow dd { margin: 0; color: var(--fg); overflow-wrap: anywhere; white-space: pre-wrap; }
  .carry { margin: 0; color: var(--fg-2); font-size: 12px; }
  /* one column on a phone; on a desktop one per question, at least 260 px wide, wrapping when narrower */
  .sections { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr)); gap: 14px 20px; align-items: start; }
  .sections.dim { opacity: 0.6; }
  .q { display: flex; flex-direction: column; gap: 6px; min-width: 0; margin: 0; padding: 0; border: 0; }
  legend { display: flex; flex-direction: column; padding: 0; margin-bottom: 6px; }
  .qhead { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
  .qtext { color: var(--fg); font-size: 14px; font-weight: 600; overflow-wrap: anywhere; white-space: pre-wrap; }
  .qform :global(.radios) { display: flex; flex-direction: column; gap: 6px; }
  .opt {
    display: flex; align-items: center; gap: 10px; min-height: var(--ui-touch-lg); padding: 6px 12px;
    border: 1px solid var(--line-strong); border-radius: 10px; background: var(--surface); cursor: pointer;
  }
  .opt[data-on] { border-color: var(--accent); }
  .opt.own { cursor: text; }
  .words { display: flex; flex-direction: column; min-width: 0; flex: 1; }
  .label { color: var(--fg); font-size: 14px; overflow-wrap: anywhere; white-space: pre-wrap; }
  .desc { margin-top: 2px; color: var(--muted); font-size: 12px; overflow-wrap: anywhere; white-space: pre-wrap; }
  .qform :global(.ownbox) {
    flex: 1; min-width: 0; height: 30px; padding: 0; border: 0; background: transparent; box-shadow: none;
    color: var(--fg); font-size: 14px;
  }
  .qform :global(.ownbox[data-off]) { color: var(--muted); }
  .foot { display: flex; flex: none; align-items: center; gap: 8px; min-height: var(--ui-touch); padding-top: 10px; margin-top: 10px; border-top: 1px solid var(--line); }
  .gap { flex: 1; }
  .waiting { color: var(--muted); font-size: 12px; text-align: end; }
  .qform :global(.btn.keys) { height: var(--ui-touch); border-color: transparent; background: transparent; }
  .qform :global(.btn.submit) { height: var(--ui-touch); }
  .sending { flex: 1; color: var(--fg-2); font-size: 13px; }
  .spin {
    flex: none; width: 16px; height: 16px; border: 2px solid var(--accent); border-right-color: transparent;
    border-radius: 50%; animation: spin 0.9s linear infinite;
  }
  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
  /* a phone with its keyboard up: while its field has focus the form takes the console's height but the agent's
     header, the view switch and the slot's status line (the screen above is not needed while typing) */
  @media (max-width: 700px) {
    .qform:has(:global(.ownbox:focus)) { max-height: calc(var(--vvh, 100dvh) - 150px); }
  }
  @media (min-width: 701px) {
    .qform { max-height: calc(var(--vvh, 100dvh) * 0.6); }
    .opt { min-height: var(--ui-touch); }
  }
</style>
