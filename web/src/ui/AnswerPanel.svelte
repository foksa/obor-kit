<script lang="ts" module>
  /** The line under the choices when no rule finds the highlighted one: a text screen, and a styled one. */
  export const UNSEEN_TEXT =
    "This terminal's screen has no colours, so the highlighted choice can't be seen. Tap a number: Enter would pick whichever is highlighted.";
  export const UNSEEN_STYLED =
    "The highlighted choice can't be told from its screen. Tap a number: Enter would pick whichever is highlighted.";

  /** The line for a press made while the last one has no answer yet: it is not sent. */
  export const NOT_SENT = "Not sent: the last press has no answer yet.";

  /** How long after serve took a press the panel waits for a screen event before it says the screen has not changed. */
  export const SCREEN_WAIT_MS = 3000;
  /** A press's line, after what was pressed: until the first screen event after the press started, then after SCREEN_WAIT_MS from serve's reply. */
  export const WAITING = " · waiting for the screen";
  export const UNCHANGED = " · sent; the screen has not changed";

  /** The line under the free row when the terminal's free row already holds text: it stays, a send adds to it. */
  export const inTerminal = (text: string) => `In the terminal: “${text}”. What you send is added after it.`;

  /** The reason line after an action serve refused mismatch: the read did not take it; the face shows serve's read now. */
  export const ACTION_MISMATCH = "The dialog was not where that goes: nothing was sent. It shows here as serve reads it now.";
  /** The reason line after an action that stopped part way, when serve's reply gives no why. */
  export const ACTION_PARTIAL = "That went in only in part: check the screen and go on by keys.";

  /** The line under the dialog's exits (More keys). */
  export const EXITS_LINE = "These leave the questions: you write the agent a reply yourself.";

  /** The press line for Space or Enter on serve's read when the highlighted row can't be read: they send nothing. */
  export const UNSEEN_KEY = "Press a choice's number: the highlight can't be seen.";
  /** The reason line while the free row's answer box is open in the terminal: Back and Next are not offered. */
  export const BOX_OPEN = "Its answer box is open in the terminal: Send, or close it there.";
  /** The reason line after a closing action serve refused unanswered: the first step with no answer, and how many
   *  more; and the button that walks to that step. */
  export const unansweredLine = (label: string, more: number) =>
    `${label}${more ? ` and ${more} more have` : " has"} no answer yet: answer ${more ? "them" : "it"}, or press Enter under More keys to send it as it is.`;
  export const goTo = (label: string) => `Go to ${label}`;
  /** Send's label when the own answer ends the dialog (the read's closing holds text). */
  export const SEND_SUBMIT = "Send and submit";

  // A desktop key's name for the answer verb: 1-9, the arrows, Enter, Esc and Space ("" for any other key).
  const DESKTOP: Record<string, string> = {
    ArrowUp: "up", ArrowDown: "down", ArrowLeft: "left", ArrowRight: "right", Enter: "enter", Escape: "esc", " ": "space",
  };
  export function desktopKey(key: string): string {
    if (/^[1-9]$/.test(key)) return key;
    return DESKTOP[key] ?? "";
  }
</script>

<script lang="ts">
  // AnswerPanel answers the dialog an agent waits at from the page. It has two faces (faceOf): the form (QuestionForm)
  // while the row carries the question the agent asked (question) at its start and its form (form, the slot's state
  // for that question id) has not given way to the keys, and while its send runs or went in (formState); its choices,
  // Keys and Submit go to onform and ask. Otherwise the keys face, top to bottom:
  //   - the head: "Waiting at a question" (with the step of serve's read, "· 2 of 3") and Form at the right while the
  //     question's form can come back (live at the dialog's start, held past it), or "Waiting at a dialog" and the
  //     terminal's note;
  //   - the reason line: a closing action refused unanswered (the first step serve reads with no answer, and Go to it
  //     while the read offers go and it is not the step shown: there the line alone), else an action's (refused
  //     mismatch, or stopped part way), else the open answer box's (boxOpen), else the form's (a reply's, or the held
  //     form's);
  //   - the step strip (several steps): serve's steps, the answered ones ticked, "–" on one with no answer before the
  //     step shown or named by an unanswered refusal, the current one outlined; it never presses;
  //   - the choices (keysViewOf): serve's read of the step (read, the row's dialog.read: its words, ticks and free row),
  //     else the page's parse of the screen (dialog, while digits says the dialog takes one: Codex, a permission
  //     dialog). A tap is the choose action on serve's read, the choice's digit on the page's. The free row is a field
  //     with Send: a tap only puts the caret in it; Send (or Enter) sends the text as the text action on serve's read
  //     ("Send and submit" while it ends the dialog), bare on the page's (where text and free say the dialog takes
  //     one); typed says the terminal's row holds text.
  //     The terminal's highlight (the page's read of rows: a glyph, else a style; marksOf keeps it while a frame on the
  //     same step shows none) is marked on its row, in a slot every row keeps; where none can be read, a line says so;
  //   - the action bar on serve's read: Back and Next (on a dialog of several steps, live only while the read offers
  //     them: disabled at the ends) and Submit answers (only while offered);
  //   - More keys, a disclosure: the keypad (↑ ↓ ← → Tab Enter Esc) and the dialog's exits (Claude's "Chat about this"),
  //     each pressed as one key; closed while choices are read, open when nothing is.
  //   - the press line.
  // The height rule: the face's height only grows while the same dialog is up (its question id), until the owner
  // closes More keys; a frame that drops the dialog, one serve no longer reads, or one with fewer choices on the same
  // step is ignored for HOLD_MS (steadyTakes), so a repaint changes only the ticks and the highlight. Choices are keyed
  // by step and digit.
  // Presses go one at a time: while one has no answer from press (or busy says the last answer may still land) the
  // keys, choices, actions and Send are disabled, and a desktop key sends nothing and says so. Once press says serve
  // took it, the panel says what was pressed until the first screen event after the press started (screens, the
  // page's count of its stream's screen events, taken before press: one with the same text counts, and one that came
  // before the reply clears the line at the reply); with none in SCREEN_WAIT_MS from the reply it says the press was
  // sent and the screen has not changed, until the next screen event. answer is the free row's text: bindable and
  // never emptied here (its owner empties it once serve took it). On desktop, with the focus outside a box (and inside
  // keysIn's element when given, or on no element at all): on serve's read 1-9, Space, Enter, ← and → are its actions
  // by the key table (keyMove), Space and Enter only after the first screen event that follows an ↑ or ↓ pressed from
  // here, and ↑ ↓ Esc go to the dialog; on the page's read 1-9 press the choices (the free row's digit focuses its
  // field), and the arrows, Enter and Esc go to the dialog. Buttons draw in the page's tokens, never the terminal's
  // colours. While the form shows, no key goes to the dialog from here.
  import { untrack } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  import type { AnswerAction } from "../client/api";
  import type { DialogRead, ReadAction } from "../client/types";
  import { KEYPAD, actionWords } from "../lib/console";
  import {
    HOLD_MS, NO_MARKS, boxOpen, keyMove, keysViewOf, marksOf, sameStep, steadyTakes, stepLabel, styled, unansweredSteps,
    type Dialog, type FaceChoice, type KeysView, type Marks, type PageKey,
  } from "../lib/dialog";
  import {
    faceOf, formLive, formOffered, newForm, reasonOf, toForm, type Choice as Picked, type Form, type RowQuestion,
  } from "../lib/question";
  import type { Row } from "../lib/sgr";
  import type { Answer } from "../lib/writes";
  import QuestionForm from "./QuestionForm.svelte";
  import TextField from "./TextField.svelte";

  interface Props {
    note?: string;
    rows: Row[];
    screens: number;
    dialog: Dialog | null;
    read?: DialogRead | null;
    digits: boolean;
    text: boolean;
    free?: number;
    typed?: boolean;
    // press sends keys (then text), or an action (a text action with its text): serve's answer (null: not sent)
    press: (keys: string[], text?: string, action?: AnswerAction) => Promise<Answer | null>;
    busy?: boolean;
    answer?: string;
    keysIn?: () => Element | null | undefined;
    question?: RowQuestion | null;
    form?: Form | null;
    formState?: "open" | "sending" | "unsure" | "sent";
    agent: string;
    onform?: (f: Form) => void;
    ask?: (choices: Picked[]) => void;
  }

  let {
    note = "", rows, screens, dialog, read = null, digits, text, free = 0, typed = false, press, busy = false,
    answer = $bindable(""), keysIn, question = null, form = null, formState = "open", agent, onform = () => {},
    ask = () => {},
  }: Props = $props();

  const face = $derived(faceOf(question, form, formState === "sending" || formState === "unsure"));
  const shownForm = $derived(question ? form ?? newForm(question) : null);

  // the dialog as read now, and as the face draws it (steadyTakes): a frame that drops it is ignored for HOLD_MS
  const cur = $derived(keysViewOf(read, question, dialog, digits, text, free));
  let shown = $state.raw<{ view: KeysView | null; marks: Marks }>({ view: null, marks: NO_MARKS });
  let droppedAt = $state<number | null>(null);
  const take = (v: KeysView | null, page: Dialog | null) => {
    const same = !!v && !!shown.view && sameStep(v, shown.view);
    shown = { view: v, marks: marksOf(shown.marks, same, page) };
    droppedAt = null;
  };
  $effect.pre(() => {
    const v = cur;
    const page = dialog;
    untrack(() => {
      if (steadyTakes(shown.view, v)) take(v, page);
      else if (droppedAt === null) droppedAt = Date.now();
    });
  });
  $effect(() => {
    const at = droppedAt;
    if (at === null) return;
    const t = setTimeout(() => take(cur, dialog), Math.max(0, at + HOLD_MS - Date.now()));
    return () => clearTimeout(t);
  });
  const view = $derived(shown.view);
  const offers = (a: ReadAction) => !!view?.served && view.actions.includes(a);
  const choices = $derived(view?.choices ?? []);
  const freeRow = $derived(choices.find((c) => c.free) ?? null);
  const unseen = $derived(choices.length && shown.marks.blind ? (styled(rows) ? UNSEEN_STYLED : UNSEEN_TEXT) : "");
  const several = $derived((view?.steps.length ?? 0) > 1);
  const headStep = $derived(view?.served && several && view.step > 0 ? ` · ${view.step} of ${view.steps.length}` : "");
  const bar = $derived(!!view?.served && (several || offers("next") || offers("back") || offers("submit")));

  // a press is in flight from here (sending), or the last answer may still land (busy): nothing else goes
  let sending = $state(false);
  const held = $derived(busy || sending);

  // the reason line: a closing action refused unanswered (refusal: the steps serve's read had with no answer then, until
  // the next send; the line names those that still have none, Go to the first unless it is shown), else an action's reply (until the next
  // send), else the open answer box's, else the form's
  let actionReason = $state("");
  let refusal = $state.raw<number[] | null>(null);
  const stillOpen = $derived(refusal && view ? refusal.filter((i) => view.steps[i]?.answered === false) : []);
  const unanswered = $derived.by(() => {
    if (!refusal || !view) return "";
    if (stillOpen.length) return unansweredLine(stepLabel(view, stillOpen[0]), stillOpen.length - 1);
    return refusal.length ? "" : unansweredLine("A question", 0);
  });
  const reason = $derived(actionReason || (view && boxOpen(view) ? BOX_OPEN : "") || reasonOf(question, form));

  // Space and Enter wait after an ↑ or ↓ pressed from here: arrowFrom is the screen event count at that press, and they
  // send nothing until the first screen event after it (the highlight they would act on is the old row's till then)
  let arrowFrom = $state<number | null>(null);
  const arrowWait = $derived(arrowFrom !== null && arrowFrom === screens);

  // More keys: open by the owner's choice, else while nothing is read
  let more = $state<boolean | null>(null);
  const moreOpen = $derived(more ?? !view);

  // the height rule: the face's height only grows while the same dialog (question id) is up; the owner closing More
  // keys starts it again
  let section: HTMLElement | undefined = $state();
  let minH = $state(0);
  const dialogKey = $derived(question?.id ?? "");
  $effect.pre(() => {
    void dialogKey;
    untrack(() => {
      minH = 0;
      more = null;
    });
  });
  $effect(() => {
    const el = section;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      const h = el.offsetHeight;
      if (h > minH) minH = h;
    });
    ro.observe(el);
    return () => ro.disconnect();
  });
  function toggleMore() {
    if (moreOpen) minH = 0;
    more = !moreOpen;
  }

  // said is the line under the keys and the screen event count it was said at: shown until the next screen event;
  // late is its line once SCREEN_WAIT_MS passed with no screen event ("": it stays as it is)
  let said = $state.raw<{ what: string; on: number; late: string } | null>(null);
  const saying = $derived(said && said.on === screens ? said.what : "");
  $effect(() => {
    const s = said;
    if (!s || !s.late || s.on !== screens) return;
    const t = setTimeout(() => (said = { ...s, what: s.late, late: "" }), SCREEN_WAIT_MS);
    return () => clearTimeout(t);
  });

  // send is one press (keys, a bare text, or an action): nothing while held; "what" is said once serve took it.
  async function send(keys: string[], what: string, typedText?: string, action?: AnswerAction): Promise<boolean> {
    if (held) {
      said = { what: NOT_SENT, on: screens, late: "" };
      return false;
    }
    sending = true;
    actionReason = "";
    refusal = null;
    const from = screens; // counted at the press's start: a screen event may reach the page before the reply does
    if (keys.length === 1 && (keys[0] === "up" || keys[0] === "down")) arrowFrom = from;
    let a: Answer | null = null;
    try {
      a = action ? await press(keys, typedText, action) : typedText === undefined ? await press(keys) : await press(keys, typedText);
    } finally {
      sending = false;
    }
    const ok = a?.state === "done";
    if (action && a) {
      if (a.state === "refused" && a.code === "mismatch") actionReason = ACTION_MISMATCH;
      else if (a.state === "refused" && a.code === "unanswered") refusal = view ? unansweredSteps(view) : [];
      else if (ok && a.code === "partial") actionReason = a.reply || ACTION_PARTIAL;
    }
    said = ok && screens === from ? { what: what + WAITING, on: screens, late: what + UNCHANGED } : null;
    return ok;
  }

  const labelOf = (key: string) => KEYPAD.find((k) => k.key === key)?.label ?? key;
  const pressKey = (key: string) => send([key], `Pressed ${labelOf(key)}`);
  const act = (a: AnswerAction) => send([], actionWords(a), undefined, a);

  function choose(c: FaceChoice) {
    if (!view?.served) {
      void pressKey(String(c.digit));
      return;
    }
    if (offers("choose")) void act({ name: "choose", digit: c.digit });
  }

  const textOffered = $derived(view?.served ? offers("text") : !!freeRow);
  async function sendText(e: SubmitEvent) {
    e.preventDefault();
    if (!answer.trim() || !textOffered) return;
    if (view?.served) await send([], actionWords({ name: "text" }), answer, { name: "text" });
    else await send([], "Sent your answer", answer);
  }
  const focusFree = () => section?.querySelector<HTMLInputElement>("form.free input")?.focus();

  // A key typed outside a box: on serve's read the key table's action (onRead), on the page's that key; Enter or Space
  // on a button or link is that control's own click.
  function keydown(e: KeyboardEvent) {
    if (face === "form") return;
    if (e.defaultPrevented || e.isComposing || e.metaKey || e.ctrlKey || e.altKey) return;
    const target = e.target instanceof HTMLElement ? e.target : null;
    if (target?.closest("input, textarea, select, [contenteditable]:not([contenteditable='false'])")) return;
    const scope = keysIn?.();
    if (keysIn && target !== document.body && !(scope && target && scope.contains(target))) return;
    const key = desktopKey(e.key);
    if (!key) return;
    if ((key === "enter" || key === "space") && target?.closest("button, a")) return;
    if (view?.served && key !== "up" && key !== "down" && key !== "esc") {
      onRead(e, view, key as PageKey);
      return;
    }
    if (key === "space") return;
    if (/^[1-9]$/.test(key)) {
      const c = choices.find((x) => String(x.digit) === key);
      if (!c) return;
      e.preventDefault();
      if (c.free) focusFree(); // the free row's digit focuses its field: it sends nothing
      else choose(c);
      return;
    }
    e.preventDefault();
    void pressKey(key);
  }

  // onRead is a page key on serve's read v: its move by the key table; Space and Enter send nothing while an ↑ or ↓
  // pressed from here has had no screen event since.
  function onRead(e: KeyboardEvent, v: KeysView, key: PageKey) {
    if ((key === "space" || key === "enter") && arrowWait) {
      e.preventDefault();
      return;
    }
    const m = keyMove(v, key, shown.marks.lit);
    if (m.do === "none") return;
    e.preventDefault();
    if (m.do === "act") void act(m.action);
    else if (m.do === "focus") focusFree();
    else said = { what: UNSEEN_KEY, on: screens, late: "" };
  }
</script>

<svelte:window onkeydown={keydown} />

{#if face === "form" && question && shownForm}
  <QuestionForm {question} choices={shownForm.choices} {agent} state={formState} at={shownForm.at} held={held}
    onchoices={(choices) => onform({ ...shownForm, choices })} onkeys={() => onform({ ...shownForm, keys: true })}
    onsubmit={() => ask(shownForm.choices)} />
{:else}
<section class="answer" aria-label="Answer the dialog" bind:this={section} style:min-height={minH ? `${minH}px` : undefined}>
  {#if question || view?.served}
    <p class="head"><strong>Waiting at a question{headStep}</strong>
      {#if question && formOffered(question, form) && shownForm}
        <Button class="btn quiet toform" disabled={!formLive(question, form)} onclick={() => onform(toForm(shownForm))}>Form</Button>
      {/if}
    </p>
  {:else}
    <p class="head"><strong>Waiting at a dialog</strong>{#if note}<span class="note">{note}</span>{/if}</p>
  {/if}
  {#if unanswered && view}
    <p class="reason">{unanswered}
      {#if stillOpen.length && stillOpen[0] + 1 !== view.step && offers("go")}
        <Button class="btn quiet goto" disabled={held} onclick={() => act({ name: "go", step: stillOpen[0] + 1 })}>{goTo(stepLabel(view, stillOpen[0]))}</Button>
      {/if}
    </p>
  {:else if reason}<p class="reason">{reason}</p>{/if}

  {#if view && several}
    <ol class="steps" aria-label="Steps">
      {#each view.steps as s, i (i)}
        {@const none = s.answered === false && (i + 1 < view.step || stillOpen.includes(i))}
        <li class="step" aria-current={i + 1 === view.step ? "step" : undefined} data-answered={s.answered ? "" : undefined}
          data-unanswered={none ? "" : undefined}>
          <span class="done" class:none aria-label={s.answered ? "answered" : none ? "no answer" : undefined}>{s.answered ? "✓" : none ? "–" : ""}</span>{stepLabel(view, i)}
        </li>
      {/each}
    </ol>
  {/if}

  {#if view && choices.length}
    <div class="choices">
      {#each choices as c (`${view.step}:${c.digit}`)}
        {@const lit = shown.marks.lit === c.digit}
        {#if c.free}
          <form class="free" data-highlighted={lit ? "" : undefined} onsubmit={sendText}>
            <span class="num">{c.digit}</span>
            <TextField bind:value={answer} label="Your answer" placeholder={c.label || "Your answer"} class="freebox" />
            <Button class="btn primary send" type="submit" disabled={held || !textOffered || !answer.trim()}>{view.closing.includes("text") ? SEND_SUBMIT : "Send"}</Button>
            <span class="sel">{lit ? "highlighted" : ""}</span>
          </form>
        {:else}
          <Button class="btn choice" data-highlighted={lit ? "" : undefined} aria-pressed={view.multi ? c.ticked : undefined}
            disabled={held || (view.served && !offers("choose"))} onclick={() => choose(c)}>
            {#if view.multi}<span class="tick" aria-hidden="true">{c.ticked ? "☑" : "☐"}</span>{/if}
            <span class="num">{c.digit}</span>
            <span class="words">
              <span class="label">{c.label}</span>
              {#if c.second}<span class="second">{c.second}</span>{/if}
            </span>
            <span class="sel">{lit ? "highlighted" : ""}</span>
          </Button>
        {/if}
      {/each}
    </div>
    {#if typed && freeRow}<p class="typed">{inTerminal(freeRow.label)}</p>{/if}
    {#if unseen}<p class="unseen">{unseen}</p>{/if}
  {/if}

  {#if bar}
    <div class="actions" role="group" aria-label="Actions">
      {#if several || offers("back")}
        <Button class="btn act" aria-label="Back" disabled={held || !offers("back")} onclick={() => act({ name: "back" })}>‹ Back</Button>
      {/if}
      {#if several || offers("next")}
        <Button class="btn act" aria-label="Next" disabled={held || !offers("next")} onclick={() => act({ name: "next" })}>Next ›</Button>
      {/if}
      {#if offers("submit")}
        <Button class="btn primary act submit" disabled={held} onclick={() => act({ name: "submit" })}>Submit answers</Button>
      {/if}
    </div>
  {/if}

  <div class="more">
    <Button class="btn quiet moretoggle" aria-expanded={moreOpen} onclick={toggleMore}>More keys</Button>
    {#if moreOpen}
      <div class="keypad" role="group" aria-label="Keys">
        {#each KEYPAD as k (k.key)}
          <Button class="btn key" aria-label={k.name} disabled={held} onclick={() => pressKey(k.key)}>{k.label}</Button>
        {/each}
      </div>
      {#if view?.exits.length}
        <div class="exits" role="group" aria-label="Leave the questions">
          {#each view.exits as x (x.digit)}
            <Button class="btn exit" disabled={held} onclick={() => pressKey(String(x.digit))}><span class="num">{x.digit}</span>{x.label}</Button>
          {/each}
        </div>
        <p class="hint">{EXITS_LINE}</p>
      {/if}
    {/if}
  </div>

  <p class="pressed" role="status">{saying}</p>
</section>
{/if}

<style>
  .answer { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; margin: 0; color: var(--wait); font-size: 13px; }
  .note { color: var(--fg-2); overflow-wrap: anywhere; }
  .answer :global(.btn.toform) { margin-left: auto; height: 32px; border-color: transparent; background: transparent; }
  .reason { margin: 0; color: var(--fg-2); font-size: 12px; overflow-wrap: anywhere; }
  .steps { display: flex; gap: 6px; height: 28px; margin: 0; padding: 0; overflow: hidden; list-style: none; }
  .step {
    display: inline-flex; align-items: center; gap: 4px; min-width: 0; padding: 0 10px; border: 1px solid var(--line);
    border-radius: 14px; color: var(--fg-2); font-size: 12px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .step[aria-current] { border-color: var(--accent); color: var(--fg); }
  /* the answered mark's slot is kept on every step, so a step answered moves nothing */
  .done { flex: none; width: 10px; color: var(--ok); }
  .done.none { color: var(--wait); }
  .answer :global(.btn.goto) { height: 24px; padding: 0 6px; border-color: transparent; background: transparent; font-size: 12px; }
  .choices { display: flex; flex-direction: column; gap: 6px; }
  .answer :global(.btn.choice) {
    display: flex; align-items: center; gap: 10px; width: 100%; min-height: var(--ui-touch-lg); height: auto;
    padding: 6px 12px; text-align: start; white-space: normal;
  }
  .answer :global(.btn.choice[data-highlighted]) { border-color: var(--info); }
  .tick { flex: none; width: 16px; color: var(--fg); font-size: 14px; }
  .num {
    display: inline-grid; place-items: center; flex: none; width: 24px; height: 24px; border: 1px solid var(--line-strong);
    border-radius: 50%; font-family: var(--mono); font-size: 12px;
  }
  .words { display: flex; flex-direction: column; min-width: 0; flex: 1; }
  .label { color: var(--fg); overflow-wrap: anywhere; }
  .second { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
  .sel { flex: none; width: 72px; color: var(--info); font-size: 12px; text-align: end; }
  .free {
    display: flex; align-items: center; gap: 10px; min-height: var(--ui-touch-lg); padding: 0 12px;
    border: 1px solid var(--line); border-radius: 8px;
  }
  .free[data-highlighted] { border-color: var(--info); }
  .free :global(.freebox) { flex: 1; width: auto; min-width: 0; max-width: none; height: 36px; }
  .free :global(.btn.send) { flex: none; height: 36px; }
  .typed { margin: 0; color: var(--fg-2); font-size: 12px; overflow-wrap: anywhere; }
  .unseen { margin: 0; color: var(--fg-2); font-size: 12px; }
  .actions { display: flex; align-items: center; gap: 6px; height: var(--ui-touch); }
  .answer :global(.btn.act) { height: var(--ui-touch); }
  .answer :global(.btn.act.submit) { margin-left: auto; }
  .more { display: flex; flex-direction: column; gap: 6px; }
  .answer :global(.btn.moretoggle) {
    align-self: flex-start; height: 28px; padding: 0 6px; border-color: transparent; background: transparent; font-size: 12px;
  }
  .keypad, .exits { display: flex; flex-wrap: wrap; gap: 6px; }
  .answer :global(.btn.key) { min-width: var(--ui-touch); height: var(--ui-touch); justify-content: center; }
  .answer :global(.btn.exit) { display: inline-flex; align-items: center; gap: 8px; height: var(--ui-touch); }
  .hint { margin: 0; color: var(--faint); font-size: 12px; }
  .pressed { height: 18px; margin: 0; overflow: hidden; color: var(--muted); font-size: 12px; line-height: 18px; white-space: nowrap; text-overflow: ellipsis; }
</style>
