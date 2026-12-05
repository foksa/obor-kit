// The prompt box's "Replace its input line" offer as one rule of a page's life. After an interrupt, a kind that
// restores the interrupted prompt puts it back into the agent's input line; the offer lets the owner's next prompt clear
// that line first. It is page state, never saved: it begins when an interrupt sent from this page settles done, and
// ends at the first sign that the restored input is gone or that the page cannot know (fail-closed).
import type { AgentRow } from "../client/types";

// StatusRead is one read of the agent's status as the page took it: its row (null: none read yet) and why the read is
// not current ("": current).
export interface StatusRead {
  row: AgentRow | null;
  stale: string;
}

// SPELL_JITTER is how far (seconds) one status spell's since may differ between reads: serve derives it from whole
// seconds of now and of the status's age.
const SPELL_JITTER = 1;

const settledStatus = (status: string) => status === "idle" || status === "done";
const otherSpell = (a: number, b: number) => Math.abs(a - b) > SPELL_JITTER;

// replaceOffered is whether the prompt box offers "Replace its input line", from the status read current when this
// page's interrupt settled done (at: null while none has), the status reads since, oldest first, and the number of
// prompts this page sent since that interrupt began (accepted or not: each one consumed or cleared the restored input).
//
// The row at the interrupt's settle names the kind's after_interrupt: only restores offers. Each current read since
// then must keep the agent where the interrupt left it: idle or done in one status spell (the first such read's since;
// a since that moves is a new spell: the agent restarted). Before that spell is read, a working read of the spell the
// interrupt ended (the row at the settle, working, and the same since) is that spell read late; any other status ends
// the offer: working (the input was submitted), blocked, stopped or none (a restart). A stale read or no row is no
// evidence: it ends nothing, and while the newest read is one the offer waits for a current idle or done row.
export function replaceOffered(at: StatusRead | null, since: StatusRead[], prompts: number): boolean {
  if (!at?.row || at.row.after_interrupt !== "restores" || prompts > 0) return false;
  const ended = at.row.status === "working" ? (at.row.since ?? 0) : null;
  let spell: number | null = null;
  for (const r of [at, ...since]) {
    if (r.stale !== "" || !r.row) continue;
    const status = r.row.status ?? "";
    const s = r.row.since ?? 0;
    if (settledStatus(status)) {
      if (spell === null) spell = s;
      else if (otherSpell(s, spell)) return false;
      continue;
    }
    if (spell === null && status === "working" && ended !== null && !otherSpell(s, ended)) continue;
    return false;
  }
  const newest = since.length ? since[since.length - 1] : at;
  return spell !== null && newest.stale === "" && !!newest.row;
}
