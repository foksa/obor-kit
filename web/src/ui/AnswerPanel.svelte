<script lang="ts" module>
  /** The line under the choices when no rule finds the selected one: a text screen, and a styled one. */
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

  /** The line in the free-text box when the terminal's free-text choice already holds text: it stays, a send adds to it. */
  export const inTerminal = (text: string) => `In the terminal: ${text} — a text you send is added after it.`;

  // A desktop key's name for the answer verb: 1-9, the arrows, Enter and Esc ("" for any other key).
  const DESKTOP: Record<string, string> = {
    ArrowUp: "up", ArrowDown: "down", ArrowLeft: "left", ArrowRight: "right", Enter: "enter", Escape: "esc",
  };
  export function desktopKey(key: string): string {
    if (/^[1-9]$/.test(key)) return key;
    return DESKTOP[key] ?? "";
  }
</script>

<script lang="ts">
  // AnswerPanel answers the dialog an agent waits at from the page: its head ("Waiting at a dialog" and the terminal's
  // note), the numbered choices of dialog (read once from the screen's rows, dialog.ts) as 48 px buttons that press their digit, each
  // with its second line, the selected one marked (or the line saying it can't be seen), and a keypad (↑ ↓ ← → Enter
  // Esc) that is always there. digits (the row's dialog.digits) says the kind's dialog takes a digit: without it the
  // panel is the keypad alone. text and free (dialog.text and dialog.free, the server's word: free is the digit of the
  // free-text choice it read on the screen) let that choice, its button or its digit key, open a one-line box, sent as
  // the answer's text; a frame with no choice of that digit has no box. The box stays open while it holds text. typed
  // (dialog.typed) says the terminal's free-text choice already holds text: the box says so, and that a sent text is
  // added after it; nothing here clears it. answer is bindable and never emptied here: its owner
  // empties it once serve took it. Presses go one at a time: while one has no answer from press (or busy says the
  // last answer may still land) the keys and Send are disabled, and a desktop key sends nothing and says so. Once
  // press says serve took it, the panel says what was pressed until the first screen event after the press started
  // (screens, the page's count of its stream's screen events, taken before press: one with the same text counts, and
  // one that came before the reply clears the line at the reply), whether or not the screen changed; with none in
  // SCREEN_WAIT_MS from the reply it says the press was sent and the screen has not changed, until the next screen event.
  // On desktop, with the focus
  // outside a box (and inside keysIn's element when given, or on no element at all), the keys 1-9, the arrows, Enter
  // and Esc press too, but the free-text choice's digit, which opens its box. Buttons draw in the page's tokens, never the terminal's colours.
  // The choices stack in one column on every width.
  // The panel has two faces (faceOf): the form face (QuestionForm) while the row carries the question the agent asked
  // (question) with its dialog at its start and its form (form, the slot's state for that question id) has not given
  // way to the keys, and while its send runs or went in (formState); its choices, Keys and Submit go to onform and ask.
  // Otherwise the keys face above, headed "Waiting at a question" with Form at the right while the question's form
  // can come back: live while the dialog is at its start, held while it is past it; the reason line says why the keys
  // face shows (a reply's reason, or the held form's line); with no question, "Waiting at a dialog" and the terminal's
  // note. While the form shows, no key goes to the dialog from here.
  import { Button } from "@ui-sdk/svelte/button";
  import { KEYPAD, freeChoiceOf } from "../lib/console";
  import { styled, type Choice, type Dialog } from "../lib/dialog";
  import {
    faceOf, formLive, formOffered, newForm, reasonOf, toForm, type Choice as Picked, type Form, type RowQuestion,
  } from "../lib/question";
  import type { Row } from "../lib/sgr";
  import QuestionForm from "./QuestionForm.svelte";
  import TextField from "./TextField.svelte";

  interface Props {
    note?: string;
    rows: Row[];
    screens: number;
    dialog: Dialog | null;
    digits: boolean;
    text: boolean;
    free?: number;
    typed?: boolean;
    // press sends keys (then text): true once serve took it
    press: (keys: string[], text?: string) => Promise<boolean>;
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
    note = "", rows, screens, dialog, digits, text, free = 0, typed = false, press, busy = false, answer = $bindable(""), keysIn,
    question = null, form = null, formState = "open", agent, onform = () => {}, ask = () => {},
  }: Props = $props();

  const face = $derived(faceOf(question, form, formState === "sending" || formState === "unsure"));
  const shownForm = $derived(question ? form ?? newForm(question) : null);
  const reason = $derived(reasonOf(question, form));

  const choices = $derived(digits && dialog ? dialog.choices : []);
  const unseen = $derived(choices.length && dialog?.selected === null ? (styled(rows) ? UNSEEN_STYLED : UNSEEN_TEXT) : "");

  // the free-text box: opened on its choice (by digit, 0: closed), and open while it holds text
  const freeChoice = $derived(freeChoiceOf(dialog, digits, text, free));
  let typing = $state(0);
  const boxOpen = $derived(!!freeChoice && (answer !== "" || freeChoice.digit === typing));

  // a press is in flight from here (sending), or the last answer may still land (busy): nothing else goes
  let sending = $state(false);
  const held = $derived(busy || sending);

  // said is the line under the keypad and the screen event count it was said at: shown until the next screen event;
  // late is its line once SCREEN_WAIT_MS passed with no screen event ("": it stays as it is)
  let said = $state.raw<{ what: string; on: number; late: string } | null>(null);
  const saying = $derived(said && said.on === screens ? said.what : "");
  $effect(() => {
    const s = said;
    if (!s || !s.late || s.on !== screens) return;
    const t = setTimeout(() => (said = { ...s, what: s.late, late: "" }), SCREEN_WAIT_MS);
    return () => clearTimeout(t);
  });

  // send is one press: nothing while held; "what" is said once serve took it.
  async function send(keys: string[], what: string, typed?: string): Promise<boolean> {
    if (held) {
      said = { what: NOT_SENT, on: screens, late: "" };
      return false;
    }
    sending = true;
    const from = screens; // counted at the press's start: a screen event may reach the page before the reply does
    let ok = false;
    try {
      ok = typed === undefined ? await press(keys) : await press(keys, typed);
    } finally {
      sending = false;
    }
    said = ok && screens === from ? { what: what + WAITING, on: screens, late: what + UNCHANGED } : null;
    return ok;
  }

  const labelOf = (key: string) => KEYPAD.find((k) => k.key === key)?.label ?? key;
  const pressKey = (key: string) => send([key], `Pressed ${labelOf(key)}`);
  const opens = (c: Choice) => freeChoice?.digit === c.digit;

  function choose(c: Choice) {
    if (opens(c)) {
      typing = typing === c.digit ? 0 : c.digit;
      return;
    }
    void pressKey(String(c.digit));
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!answer.trim()) return;
    if (await send([], "Sent your answer", answer)) typing = 0;
  }

  // A key typed outside a box presses that key; Enter on a button or link is that control's own click.
  function keydown(e: KeyboardEvent) {
    if (face === "form") return;
    if (e.defaultPrevented || e.isComposing || e.metaKey || e.ctrlKey || e.altKey) return;
    const target = e.target instanceof HTMLElement ? e.target : null;
    if (target?.closest("input, textarea, select, [contenteditable]:not([contenteditable='false'])")) return;
    const scope = keysIn?.();
    if (keysIn && target !== document.body && !(scope && target && scope.contains(target))) return;
    const key = desktopKey(e.key);
    if (!key) return;
    if (key === "enter" && target?.closest("button, a")) return;
    if (/^[1-9]$/.test(key) && !choices.some((c) => String(c.digit) === key)) return;
    e.preventDefault();
    if (freeChoice && key === String(freeChoice.digit)) {
      typing = freeChoice.digit; // the free-text choice's digit opens its box: it sends nothing
      return;
    }
    void pressKey(key);
  }
</script>

<svelte:window onkeydown={keydown} />

{#if face === "form" && question && shownForm}
  <QuestionForm {question} choices={shownForm.choices} {agent} state={formState} at={shownForm.at} held={held}
    onchoices={(choices) => onform({ ...shownForm, choices })} onkeys={() => onform({ ...shownForm, keys: true })}
    onsubmit={() => ask(shownForm.choices)} />
{:else}
<section class="answer" aria-label="Answer the dialog">
  {#if question}
    <p class="head"><strong>Waiting at a question</strong>
      {#if formOffered(question, form) && shownForm}
        <Button class="btn quiet toform" disabled={!formLive(question, form)} onclick={() => onform(toForm(shownForm))}>Form</Button>
      {/if}
    </p>
    {#if reason}<p class="reason">{reason}</p>{/if}
  {:else}
    <p class="head"><strong>Waiting at a dialog</strong>{#if note}<span class="note">{note}</span>{/if}</p>
  {/if}

  {#if choices.length}
    <div class="choices">
      {#each choices as c (c.digit)}
        {@const selected = dialog?.selected === c.digit}
        <Button class="btn choice" data-selected={selected ? "" : undefined} aria-expanded={opens(c) ? boxOpen : undefined}
          disabled={held && !opens(c)} onclick={() => choose(c)}>
          <span class="num">{c.digit}</span>
          <span class="words">
            <span class="label">{c.label}</span>
            {#if c.second}<span class="second">{c.second}</span>{/if}
          </span>
          {#if selected}<span class="sel">selected</span>{/if}
        </Button>
      {/each}
    </div>
    {#if boxOpen}
      <form class="free" onsubmit={submit}>
        <TextField bind:value={answer} label="Your answer" placeholder="Your answer" class="freebox" />
        <Button class="btn primary" type="submit" disabled={held || !answer.trim()}>Send</Button>
      </form>
      {#if typed && freeChoice}<p class="typed">{inTerminal(freeChoice.label)}</p>{/if}
    {/if}
    {#if unseen}<p class="unseen">{unseen}</p>{/if}
    <p class="hint">The choices are read from the screen: a tap presses that key, nothing else.</p>
  {/if}

  <div class="keypad" role="group" aria-label="Keys">
    {#each KEYPAD as k (k.key)}
      <Button class="btn key" aria-label={k.name} disabled={held} onclick={() => pressKey(k.key)}>{k.label}</Button>
    {/each}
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
  .choices { display: flex; flex-direction: column; gap: 6px; }
  .answer :global(.btn.choice) {
    display: flex; align-items: center; gap: 10px; width: 100%; min-height: var(--ui-touch-lg); height: auto;
    padding: 6px 12px; text-align: start; white-space: normal;
  }
  .answer :global(.btn.choice[data-selected]) { border-color: var(--accent); }
  .num {
    display: inline-grid; place-items: center; flex: none; width: 24px; height: 24px; border: 1px solid var(--line-strong);
    border-radius: 50%; font-family: var(--mono); font-size: 12px;
  }
  .answer :global(.btn.choice[data-selected] .num) { background: var(--accent); border-color: var(--accent); color: var(--accent-fg); }
  .words { display: flex; flex-direction: column; min-width: 0; flex: 1; }
  .label { color: var(--fg); overflow-wrap: anywhere; }
  .second { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
  .sel { flex: none; color: var(--accent); font-size: 12px; }
  .free { display: flex; gap: 6px; align-items: center; }
  .free :global(.freebox) { flex: 1; width: auto; max-width: none; height: var(--ui-touch); }
  .free :global(.btn) { height: var(--ui-touch); }
  .typed { margin: 0; color: var(--fg-2); font-size: 12px; overflow-wrap: anywhere; }
  .unseen { margin: 0; color: var(--fg-2); font-size: 12px; }
  .hint { margin: 0; color: var(--faint); font-size: 12px; }
  .keypad { display: flex; flex-wrap: wrap; gap: 6px; }
  .answer :global(.btn.key) { min-width: var(--ui-touch); height: var(--ui-touch); justify-content: center; }
  .pressed { height: 18px; margin: 0; overflow: hidden; color: var(--muted); font-size: 12px; line-height: 18px; white-space: nowrap; text-overflow: ellipsis; }
</style>
