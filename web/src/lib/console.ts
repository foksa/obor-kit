// The console's control rules: which control the slot holds for a row, the words it shows with it (the prompt box's
// placeholder, the "off" line's verbs), when the header offers Interrupt, the Answer panel's free-text field, keypad
// and action words, and a send from the console onto the page's writes.
import type { AnswerAction } from "../client/api";
import type { AgentRow } from "../client/types";
import type { Choice, Dialog } from "./dialog";
import {
  anyVerb, dismiss, sendWrite, targetKey, unresolved, type Answer, type Target, type Write, type Writes,
} from "./writes";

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
export const answering = (row: AgentRow | null) => controlOf(row) === "answer" && !!row?.can.answer;

// freeChoiceOf is the choice of a dialog the page parsed (no read of serve's) that the Answer panel draws as its
// free-text field: the one whose digit is free (the row's dialog.free: serve's read of the screen), while the kind's
// dialog takes a digit and text; null when it takes neither, serve read no free-text choice, or the frame shows no
// choice with that digit (an older frame).
export const freeChoiceOf = (dialog: Dialog | null, digits: boolean, text: boolean, free: number): Choice | null =>
  (digits && text && free > 0 && dialog?.choices.find((c) => c.digit === free)) || null;

// answerBoxOf is whether the Answer panel can show the agent's kept free-text answer in its field: the slot holds the
// panel and its dialog has a free row: in serve's read (the row's dialog.read), else on dialog (freeChoiceOf, from the
// row's dialog.digits, text and free).
export const answerBoxOf = (row: AgentRow | null, dialog: Dialog | null): boolean =>
  answering(row) && (row?.dialog?.read
    ? !!row.dialog.read.choices?.some((c) => c.free)
    : !!freeChoiceOf(dialog, !!row?.dialog?.digits, !!row?.dialog?.text, row?.dialog?.free ?? 0));

// The Answer panel's keypad keys (under More keys), as the answer verb names them, with what the buttons and the
// pressed line show.
export const KEYPAD = [
  { key: "up", label: "↑", name: "Up" },
  { key: "down", label: "↓", name: "Down" },
  { key: "left", label: "←", name: "Left" },
  { key: "right", label: "→", name: "Right" },
  { key: "tab", label: "Tab", name: "Tab" },
  { key: "enter", label: "Enter", name: "Enter" },
  { key: "esc", label: "Esc", name: "Esc" },
] as const;

// actionWords is what the Answer panel's press line says of a keys-face action once serve took it.
export function actionWords(a: AnswerAction): string {
  switch (a.name) {
    case "choose": return `Chose ${a.digit ?? ""}`.trimEnd();
    case "text": return "Sent your answer";
    case "next": return "Next";
    case "back": return "Back";
    case "submit": return "Submitting";
    case "go": return `Go to step ${a.step ?? ""}`.trimEnd();
  }
}

// offVerbs is what web control lets the page do to an agent of role class role: the words of the "off" line.
export const offVerbs = (role: string) =>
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
