// An agent's session as a client follows it (/api/v1): the stream's status and screen, each marked stale while its read
// is unavailable, the prose a refusal's code shows, and the writes with the client's call ids. No framework: a page
// keeps the state it is handed.
import { ApiError, type Client, type Reply, type StreamEvent } from "./api";
import type { AgentRow, ScreenText, Unavailable } from "./types";

// Session is what the stream says of one agent: its row (null: none read yet), its screen (null: none read yet), why
// each shown value is stale ("": current), and the stream's refusal at its start (null: none).
export interface Session {
  row: AgentRow | null;
  screen: string | null;
  stale: { status: string; screen: string };
  refused: { code: string; text: string } | null;
}

export const emptySession = (): Session => ({ row: null, screen: null, stale: { status: "", screen: "" }, refused: null });

// applyEvent is s after one stream event: a status or a screen is current again; an unavailable makes the read it
// names stale (the other keeps its state), as the route's contract says.
export function applyEvent(s: Session, e: StreamEvent): Session {
  switch (e.event) {
    case "status":
      return { ...s, row: e.data as AgentRow, stale: { ...s.stale, status: "" }, refused: null };
    case "screen":
      return { ...s, screen: (e.data as ScreenText).text, stale: { ...s.stale, screen: "" }, refused: null };
    case "unavailable": {
      const u = e.data as Unavailable;
      const why = u.error || u.code || "unavailable";
      if (u.read === "status") return { ...s, stale: { ...s.stale, status: why } };
      if (u.read === "screen") return { ...s, stale: { ...s.stale, screen: why } };
      return { ...s, stale: { status: why, screen: why } };
    }
  }
  return s;
}

// lost is s with the stream gone (why): both shown values are stale until their events arrive again.
export function lost(s: Session, why: string): Session {
  return { ...s, stale: { status: why, screen: why } };
}

const RETRY_MS = 3000; // a stream that ended or was refused is opened again after this

// followAgent keeps an agent's stream open until signal aborts, handing each new Session to onChange; a stream that
// ends, breaks or is refused marks both values stale (a refusal also as refused) and is opened again after retryMs.
export async function followAgent(
  client: Client, project: string, agent: string, signal: AbortSignal, onChange: (s: Session) => void,
  retryMs = RETRY_MS,
) {
  let s = emptySession();
  while (!signal.aborted) {
    try {
      await client.stream(project, agent, (e) => { s = applyEvent(s, e); onChange(s); }, signal);
      s = lost(s, "the stream ended");
    } catch (e) {
      if (signal.aborted) return;
      const err = e as ApiError;
      s = lost(s, err.message);
      if (err.code) s = { ...s, refused: { code: err.code, text: refusalText(err.code, err.message) } };
    }
    onChange(s);
    await new Promise<void>((r) => {
      const t = setTimeout(r, retryMs);
      signal.addEventListener("abort", () => { clearTimeout(t); r(); }, { once: true });
    });
  }
}

// refusalText is what a v1 refusal shows a person, by its code; a code it does not know (or none) shows the server's
// own prose.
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
    case "serve_down": return "obor serve is not running for this project.";
  }
  return error;
}

// callId is a fresh call id: one per send, so serve tells a new send from a retry of the same one.
export function callId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

// Outcome is a write's result as a control shows it: serve's reply, or the refusal's prose by code; a send whose
// answer never came carries retry, which sends it again with the same call id.
export type Outcome =
  | { ok: true; reply: string }
  | { ok: false; code: string; text: string; retry?: () => Promise<Outcome> };

// sendOnce sends write with id and turns its answer into an Outcome.
async function sendOnce(write: (id: string) => Promise<Reply>, id: string): Promise<Outcome> {
  try {
    const r = await write(id);
    return { ok: true, reply: r?.reply || "" };
  } catch (e) {
    const err = e instanceof ApiError ? e : new ApiError((e as Error).message, 0, "", true);
    const out: Outcome = { ok: false, code: err.code, text: refusalText(err.code, err.message) };
    if (err.network) out.retry = () => sendOnce(write, id);
    return out;
  }
}

// send is one write with a fresh call id (newId: callId).
export function send(write: (id: string) => Promise<Reply>, newId: () => string = callId): Promise<Outcome> {
  return sendOnce(write, newId());
}
