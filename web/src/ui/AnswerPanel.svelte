<script lang="ts" module>
  // The keypad's keys, as the answer verb names them, with what the buttons and the pressed line show.
  export const KEYPAD = [
    { key: "up", label: "↑", name: "Up" },
    { key: "down", label: "↓", name: "Down" },
    { key: "left", label: "←", name: "Left" },
    { key: "right", label: "→", name: "Right" },
    { key: "enter", label: "Enter", name: "Enter" },
    { key: "esc", label: "Esc", name: "Esc" },
  ] as const;

  /** The line under the choices when no rule finds the selected one: a text screen, and a styled one. */
  export const UNSEEN_TEXT =
    "This terminal's screen has no colours, so the highlighted choice can't be seen. Tap a number: Enter would pick whichever is highlighted.";
  export const UNSEEN_STYLED =
    "The highlighted choice can't be told from its screen. Tap a number: Enter would pick whichever is highlighted.";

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
  // note), the numbered choices read from the screen's rows (dialog.ts) as 48 px buttons that press their digit, each
  // with its second line, the selected one marked (or the line saying it can't be seen), and a keypad (↑ ↓ ← → Enter
  // Esc) that is always there. digits (the row's dialog.digits) says the kind's dialog takes a digit: without it the
  // panel is the keypad alone. text (dialog.text) lets a free-text choice open a one-line box, sent as the answer's
  // text. After a press the panel says so until the next screen. On desktop, with the focus outside a box (and inside
  // keysIn's element when given, or on no element at all), the keys 1-9, the arrows, Enter and Esc press too. Buttons
  // draw in the page's tokens, never the terminal's colours.
  import { Button } from "@ui-sdk/svelte/button";
  import { dialogChoices, styled, type Choice } from "../lib/dialog";
  import type { Row } from "../lib/sgr";
  import TextField from "./TextField.svelte";

  interface Props {
    note?: string;
    rows: Row[];
    digits: boolean;
    text: boolean;
    press: (keys: string[], text?: string) => unknown;
    keysIn?: () => Element | null | undefined;
  }

  let { note = "", rows, digits, text, press, keysIn }: Props = $props();

  const dialog = $derived(dialogChoices(rows));
  const choices = $derived(digits && dialog ? dialog.choices : []);
  const unseen = $derived(choices.length && dialog?.selected === null ? (styled(rows) ? UNSEEN_STYLED : UNSEEN_TEXT) : "");

  // the free-text box: open on its choice (by digit, 0: closed), its text
  let typing = $state(0);
  let answer = $state("");
  const boxOpen = $derived(text && choices.some((c) => c.free && c.digit === typing));

  // pressed is what the last press sent and the screen it was sent on: shown until the next screen comes
  let pressed = $state.raw<{ what: string; on: Row[] } | null>(null);
  const waiting = $derived(pressed && pressed.on === rows ? pressed.what : "");

  function send(keys: string[], what: string, typed?: string) {
    pressed = { what, on: rows };
    if (typed === undefined) press(keys);
    else press(keys, typed);
  }

  const labelOf = (key: string) => KEYPAD.find((k) => k.key === key)?.label ?? key;
  const pressKey = (key: string) => send([key], `Pressed ${labelOf(key)}`);

  function choose(c: Choice) {
    if (text && c.free) {
      typing = typing === c.digit ? 0 : c.digit;
      return;
    }
    pressKey(String(c.digit));
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!answer.trim()) return;
    send([], "Sent your answer", answer);
    answer = "";
    typing = 0;
  }

  // A key typed outside a box presses that key; Enter on a button or link is that control's own click.
  function keydown(e: KeyboardEvent) {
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
    pressKey(key);
  }
</script>

<svelte:window onkeydown={keydown} />

<section class="answer" aria-label="Answer the dialog">
  <p class="head"><strong>Waiting at a dialog</strong>{#if note}<span class="note">{note}</span>{/if}</p>

  {#if choices.length}
    <div class="choices">
      {#each choices as c (c.digit)}
        {@const selected = dialog?.selected === c.digit}
        <Button class="btn choice" data-selected={selected ? "" : undefined} aria-expanded={text && c.free ? typing === c.digit : undefined}
          onclick={() => choose(c)}>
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
        <Button class="btn primary" type="submit" disabled={!answer.trim()}>Send</Button>
      </form>
    {/if}
    {#if unseen}<p class="unseen">{unseen}</p>{/if}
    <p class="hint">The choices are read from the screen: a tap presses that key, nothing else.</p>
  {/if}

  <div class="keypad" role="group" aria-label="Keys">
    {#each KEYPAD as k (k.key)}
      <Button class="btn key" aria-label={k.name} onclick={() => pressKey(k.key)}>{k.label}</Button>
    {/each}
  </div>

  <p class="pressed" role="status">{waiting ? `${waiting} · waiting for the screen` : ""}</p>
</section>

<style>
  .answer { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; margin: 0; color: var(--wait); font-size: 13px; }
  .note { color: var(--fg-2); overflow-wrap: anywhere; }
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
  .unseen { margin: 0; color: var(--fg-2); font-size: 12px; }
  .hint { margin: 0; color: var(--faint); font-size: 12px; }
  .keypad { display: flex; flex-wrap: wrap; gap: 6px; }
  .answer :global(.btn.key) { min-width: var(--ui-touch); height: var(--ui-touch); justify-content: center; }
  .pressed { height: 18px; margin: 0; overflow: hidden; color: var(--muted); font-size: 12px; line-height: 18px; white-space: nowrap; text-overflow: ellipsis; }
  /* desktop: choices and keypad in one row */
  @media (min-width: 700px) {
    .choices { flex-direction: row; flex-wrap: wrap; }
    .answer :global(.btn.choice) { width: auto; flex: 1 1 200px; }
  }
</style>
