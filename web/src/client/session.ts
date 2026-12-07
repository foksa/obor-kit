// An agent's session as a client follows it (/api/v1): the stream's status and screen, each marked stale while its read
// is unavailable, and the prose a refusal's code shows. The chat the stream also carries is the chat reader's
// (chat.ts); the page's writes are lib/writes.ts's. No framework: a page keeps the state it is handed.
import { ApiError, type Client, type StreamEvent } from "./api";
import { resumeFrom, type ChatReader } from "./chat";
import type { AgentRow, ScreenText, Unavailable } from "./types";

// WARN_MS is how long a read may fail before its view says so: a serve restart or a short hiccup heals within it, and
// until then each view keeps its last value with no warning.
export const WARN_MS = 5000;

// Failure is a read that does not answer now: the prose its warning shows, its refusal code ("": none) and since when
// it fails (ms).
export interface Failure {
  why: string;
  code: string;
  since: number;
}

// failing is a read's failure after one more failed answer (code, why) at now: a read that already fails keeps the
// time its failure began, whatever the newer answer says.
export function failing(prev: Failure | null, code: string, why: string, now: number): Failure {
  return { why, code, since: prev ? prev.since : now };
}

// warning is what failure f shows at now ("": nothing): its prose once it has lasted warnMs, or at once for a refusal
// that does not heal by itself (disabled: web control off, a config that does not load).
export function warning(f: Failure | null, now: number, warnMs = WARN_MS): string {
  if (!f) return "";
  return f.code === "disabled" || now - f.since >= warnMs ? f.why : "";
}

// Session is what the stream says of one agent: its row (null: none read yet), its last screen event (its text and
// styled form; null: none read yet) and how many screen events came (screens: a new one, even with the same text, is
// a new screen), the failure of each read and of the stream itself (null: it answers), and what the views show of them
// (shown): why each value is stale ("": no warning) and the stream's refusal at its start (null: none shown).
export interface Session {
  row: AgentRow | null;
  screen: ScreenText | null;
  screens: number;
  failed: { status: Failure | null; screen: Failure | null; stream: Failure | null };
  stale: { status: string; screen: string };
  refused: { code: string; text: string } | null;
}

export const emptySession = (): Session => ({
  row: null, screen: null, screens: 0, failed: { status: null, screen: null, stream: null }, stale: { status: "", screen: "" }, refused: null,
});

// applyEvent is s after one stream event at now: any event says the stream answers; a status or a screen is current
// again (a screen counted); an unavailable makes the read it names fail (the other keeps its state), as the route's contract says. What
// the views show follows from shown.
export function applyEvent(s: Session, e: StreamEvent, now: number): Session {
  const failed = { ...s.failed, stream: null };
  switch (e.event) {
    case "status":
      return { ...s, row: e.data as AgentRow, failed: { ...failed, status: null } };
    case "screen":
      return { ...s, screen: e.data as ScreenText, screens: s.screens + 1, failed: { ...failed, screen: null } };
    case "unavailable": {
      const u = e.data as Unavailable;
      const why = u.error || u.code || "unavailable";
      if (u.read === "status") return { ...s, failed: { ...failed, status: failing(s.failed.status, u.code, why, now) } };
      if (u.read === "screen") return { ...s, failed: { ...failed, screen: failing(s.failed.screen, u.code, why, now) } };
      if (u.read === "messages") return { ...s, failed }; // the chat reader's (chatReader)
      return { ...s, failed: {
        ...failed, status: failing(s.failed.status, u.code, why, now), screen: failing(s.failed.screen, u.code, why, now),
      } };
    }
  }
  return { ...s, failed };
}

// lost is s with the stream gone at now (why, and the refusal's code when it was refused at its start): both values
// fail until the next stream's first event.
export function lost(s: Session, why: string, code: string, now: number): Session {
  return { ...s, failed: { ...s.failed, stream: failing(s.failed.stream, code, why, now) } };
}

// shown is s with what the views show at now: each value's warning is its own read's (warning), else the stream's,
// and the stream's refusal shows with the stream's warning. A failure of the status read leaves the screen's warning
// to the screen read.
export function shown(s: Session, now: number, warnMs = WARN_MS): Session {
  const stream = warning(s.failed.stream, now, warnMs);
  const f = s.failed.stream;
  return {
    ...s,
    stale: {
      status: warning(s.failed.status, now, warnMs) || stream,
      screen: warning(s.failed.screen, now, warnMs) || stream,
    },
    refused: stream && f?.code ? { code: f.code, text: refusalText(f.code, f.why) } : null,
  };
}

// statusStale is why s's row is not current now, whether its warning shows yet or not ("": current): the status
// read's failure, else the stream's. The writes' evidence reads it (observe), never the delayed warning.
export function statusStale(s: Session): string {
  return s.failed.status?.why || s.failed.stream?.why || "";
}

// nextWarning is how long from now until a failure of s that shows nothing yet would show (null: none waits).
export function nextWarning(s: Session, now: number, warnMs = WARN_MS): number | null {
  let next: number | null = null;
  for (const f of [s.failed.status, s.failed.screen, s.failed.stream]) {
    if (!f || warning(f, now, warnMs)) continue;
    const wait = f.since + warnMs - now;
    if (next === null || wait < next) next = wait;
  }
  return next;
}

// HELD is why a stream let go with its hidden page reads stale.
const HELD = "the page is hidden: its stream is let go";

const RETRY_MS = 3000; // a stream that ended or was refused is opened again after this

// followAgent keeps an agent's stream open until signal aborts, handing each new Session to onChange (shown, and again
// when a failure has lasted warnMs); a stream that ends, breaks or is refused fails both values (a refusal also
// shows as refused) and is opened again after retryMs. With a chat reader the stream wants messages too, from the
// reader's end and session once it has them, and hands the reader its events: its rows are stale while the stream's
// failure shows, current again with the next stream's first event.
export async function followAgent(
  client: Client, project: string, agent: string, signal: AbortSignal, onChange: (s: Session) => void,
  retryMs = RETRY_MS, chat?: ChatReader, warnMs = WARN_MS,
) {
  let s = emptySession();
  let chatStale = "";
  let timer: ReturnType<typeof setTimeout> | undefined;
  const show = () => {
    clearTimeout(timer);
    timer = undefined;
    if (signal.aborted) return;
    const now = Date.now();
    s = shown(s, now, warnMs);
    const why = warning(s.failed.stream, now, warnMs);
    if (chat && why !== chatStale) {
      chatStale = why;
      chat.stale(why);
    }
    onChange(s);
    const wait = nextWarning(s, now, warnMs);
    if (wait !== null) timer = setTimeout(show, wait);
  };
  signal.addEventListener("abort", () => clearTimeout(timer), { once: true });
  while (!signal.aborted) {
    // A hidden page lets the stream go: it waits here, the session as it was, until the page is visible again.
    const hold = await client.held(signal);
    if (signal.aborted) return;
    let first = true;
    const on = (e: StreamEvent) => {
      if (chat && first) {
        chatStale = "";
        chat.stale("");
      }
      first = false;
      if (chat?.event(e)) {
        if (s.failed.stream) {
          s = { ...s, failed: { ...s.failed, stream: null } };
          show();
        }
        return;
      }
      s = applyEvent(s, e, Date.now());
      show();
    };
    const from = chat ? resumeFrom(chat.chat) : {};
    try {
      await client.stream(
        project, agent, on, AbortSignal.any([signal, hold]), chat ? ["status", "screen", "messages"] : undefined, from.from,
        from.session,
      );
      if (!hold.aborted) s = lost(s, "the stream ended", "", Date.now());
    } catch (e) {
      if (signal.aborted) return;
      if (!hold.aborted) {
        const err = e as ApiError;
        s = lost(s, err.message, err.code ?? "", Date.now());
      }
    }
    if (hold.aborted) {
      // The hold's end leaves the last values on screen with no warning, but the status is old from now: the writes'
      // evidence reads it stale (statusStale) until the next stream's first event.
      s = lost(s, HELD, "", Date.now());
      onChange(s);
      continue;
    }
    show();
    await new Promise<void>((r) => {
      const t = setTimeout(r, retryMs);
      signal.addEventListener("abort", () => { clearTimeout(t); r(); }, { once: true });
    });
  }
}

// refusalText is what a v1 refusal shows a person, by its code; serve_down shows the server's own prose (serve not
// running, or cut off from its terminal), and so does a code it does not know (or none). internal/web's types_test.go
// holds every code the server sends to a case here.
export function refusalText(code: string, error: string): string {
  switch (code) {
    case "blocked": return "Waiting at a dialog: answer it in the terminal.";
    case "disabled": return "Web control is off for this project: turn web.control on under Setup → Web.";
    case "stopped": return "The agent is not running.";
    case "no_agent": return "No such agent here: " + error;
    case "not_identified": return "obor cannot tell which pane runs this agent now: " + error;
    case "worker": return "A lane worker takes no typed prompt: use Resume on its task.";
    case "integrator": return "The integrator takes no prompt or interrupt: obor resume its task in a shell.";
    case "too_long": return "Too long for the terminal to type in one prompt: shorten it, or put the rest in a file and name it.";
    case "serve_down": return error || "obor serve is not running for this project.";
    case "no_project": return "No such project here: " + error;
    case "bad_request": return "obor web cannot take this request: " + error;
    case "unreadable": return "obor cannot read this now: " + error;
    case "no_messages": return "No chat to read for this agent: " + error;
    case "not_blocked": return "The agent is not at a dialog now: nothing was pressed.";
    case "bad_key": return "That key is not one this dialog takes: nothing was pressed.";
    case "no_text": return "This dialog takes no typed answer: tap a choice or a key.";
    case "gone": return "The question closed before the first key: nothing was sent.";
    case "busy": return "Another answer is going into its pane: nothing was sent from here.";
    case "mismatch": return "The dialog changed before the first key: nothing was sent.";
    case "unanswered": return "A question has no answer yet: nothing was sent.";
    case "running": return "The agent runs already: nothing was started.";
    case "no_session": return "No session to resume: Start fresh begins a new one with its role's first prompt.";
    case "no_type": return "Its role has no model set (roles.<role> under Setup): no pane was placed. " + error;
    case "lane": return "A lane's agent starts by its dispatch, not from here.";
    case "failed": return "The start failed: " + error;
    case "indeterminate": return "No answer came: it may still land. Ask again sends the same call, never twice.";
  }
  return error;
}
