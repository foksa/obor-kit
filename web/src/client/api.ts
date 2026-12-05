// The API: obor web's JSON routes, typed. No framework: a page, an app or a test makes one with createClient.
import type {
  AgentDetail, Cursor, DocHits, DocList, DocText, EventsPage, Help, Prompt, ProjectsEntry, ProjectView, Setup, TaskDetail, TaskRow,
} from "./types";

export interface ClientOptions {
  // base is the obor web the routes are read from ("": the page's own origin).
  base?: string;
  // token is sent as a bearer token on every request ("": none).
  token?: string;
  // onResponse sees every response before its body is read.
  onResponse?: (r: Response) => void;
}

export type Client = ReturnType<typeof createClient>;

const enc = encodeURIComponent;

export function createClient(opts: ClientOptions = {}) {
  const base = (opts.base || "").replace(/\/+$/, "");
  const token = opts.token || "";

  async function send<T>(path: string, init: RequestInit): Promise<T> {
    if (token) init.headers = { ...(init.headers as Record<string, string>), Authorization: `Bearer ${token}` };
    const r = await fetch(base + path, init);
    opts.onResponse?.(r);
    let body: unknown = null;
    try { body = await r.json(); } catch { body = null; }
    if (!r.ok) throw new Error((body as { error?: string } | null)?.error || `${r.status} ${r.statusText}`);
    return body as T;
  }

  const get = <T>(path: string, signal?: AbortSignal) => send<T>(path, { cache: "no-store", signal });

  // post sends body to a write route; its error is serve's refusal (or why obor web refused it).
  const post = <T>(path: string, body: unknown) =>
    send<T>(path, {
      method: "POST", cache: "no-store", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });

  return {
    projects: (s?: AbortSignal) => get<ProjectsEntry[]>("/api/projects", s),
    view: (p: string, s?: AbortSignal) => get<ProjectView>(`/api/view?project=${enc(p)}`, s),
    setup: (p: string, s?: AbortSignal) => get<Setup>(`/api/setup?project=${enc(p)}`, s),
    tasks: (p: string, s?: AbortSignal) => get<TaskRow[]>(`/api/tasks?project=${enc(p)}`, s),
    docs: (p: string, s?: AbortSignal) => get<DocList>(`/api/docs?project=${enc(p)}`, s),
    doc: (p: string, path: string, s?: AbortSignal) => get<DocText>(`/api/doc?project=${enc(p)}&path=${enc(path)}`, s),
    docsearch: (p: string, q: string, s?: AbortSignal) =>
      get<DocHits>(`/api/docsearch?project=${enc(p)}&q=${enc(q)}`, s),
    task: (p: string, t: string, s?: AbortSignal) => get<TaskDetail>(`/api/task?project=${enc(p)}&task=${enc(t)}`, s),
    agent: (p: string, a: string, s?: AbortSignal) => get<AgentDetail>(`/api/agent?project=${enc(p)}&agent=${enc(a)}`, s),
    job: (p: string, j: string, s?: AbortSignal) => get<Prompt>(`/api/job?project=${enc(p)}&job=${enc(j)}`, s),
    help: (s?: AbortSignal) => get<Help>("/api/help", s),
    cursor: (p: string, s?: AbortSignal) => get<Cursor>(`/api/cursor?project=${enc(p)}`, s),
    events: (p: string, since: number, s?: AbortSignal) =>
      get<EventsPage>(`/api/events?project=${enc(p)}&since=${since}`, s),
    // config sends the owner's staged setup edits; pause pauses or clears the project (model "") or a model.
    config: (p: string, body: unknown) => post<{ reply: string }>(`/api/config?project=${enc(p)}`, body),
    pause: (p: string, body: unknown) => post<unknown>(`/api/pause?project=${enc(p)}`, body),
  };
}
