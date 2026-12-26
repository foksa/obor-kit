// The API: obor web's JSON routes, typed. No framework: a page, an app or a test makes one with createClient.
import type {
  AgentDetail, AgentRow, Attention, Cursor, DocHits, DocList, DocText, Help, Machine, PluginLog, PluginsAnswer, Prompt,
  ProjectsEntry, ProjectView, Reach, Settings, SettingsAnswer, SettingsTestAnswer, Setup, Shown, ShownText, TaskDetail,
  TaskRow,
} from "./types";

export interface ClientOptions {
  // base is the obor web the routes are read from ("": the page's own origin).
  base?: string;
  // token is sent as a bearer token on every request ("": none).
  token?: string;
  // onResponse sees every response before its body is read.
  onResponse?: (r: Response) => void;
  // page is the signal of the page's lifetime, asked at each request: when it aborts, every request still open ends
  // with it (none: a request ends on its own signal only).
  page?: () => AbortSignal;
  // held is asked before a stream is (re)opened: it resolves, once the page's streams may be open, with the signal that
  // aborts when they are let go again (none: they are never let go). A stream's caller passes that signal to the
  // stream with its own; a write never carries it.
  held?: (signal: AbortSignal) => Promise<AbortSignal>;
}

export type Client = ReturnType<typeof createClient>;

// ApiError is a request that failed: the prose a person reads, the HTTP status (0: no answer), a v1 refusal's code
// ("": none), network: no answer reached the client (the request may or may not have arrived), and body, the refusal's
// JSON (null: none).
export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly code = "", readonly network = false, readonly body: unknown = null) {
    super(message);
  }
}

// Reply is a write's answer: serve's reply line.
export interface Reply {
  reply: string;
}

// INDETERMINATE is the code of a write whose answer could not be had: serve's deadline ended it unanswered (504), or
// the answer's body (a success's or a failure's) could not be read. It may have landed; a retry with the same call id gets serve's first answer.
export const INDETERMINATE = "indeterminate";

// StreamEvent is one server-sent event of a stream (/api/v1/agent/stream, /api/v1/feed/stream): its name and its JSON
// data.
export interface StreamEvent {
  event: string;
  data: unknown;
}

const enc = encodeURIComponent;

export function createClient(opts: ClientOptions = {}) {
  const base = (opts.base || "").replace(/\/+$/, "");
  const token = opts.token || "";

  // open is the response to path, ok or not; an answer that never came is a network ApiError (an abort stays itself).
  // The request ends when its own signal or the page's (opts.page) aborts.
  async function open(path: string, init: RequestInit): Promise<Response> {
    if (token) init.headers = { ...(init.headers as Record<string, string>), Authorization: `Bearer ${token}` };
    const page = opts.page?.();
    if (page) init.signal = init.signal ? AbortSignal.any([init.signal, page]) : page;
    let r: Response;
    try {
      r = await fetch(base + path, init);
    } catch (e) {
      if (init.signal?.aborted) throw e;
      throw new ApiError(`could not reach obor web: ${(e as Error).message}`, 0, "", true);
    }
    opts.onResponse?.(r);
    return r;
  }

  // refused is a response that is not ok as its ApiError: its {error, code} when it has one.
  async function refused(r: Response): Promise<ApiError> {
    let body: { error?: string; code?: string } | null = null;
    try { body = await r.json(); } catch { body = null; }
    return new ApiError(body?.error || `${r.status} ${r.statusText}`, r.status, body?.code || "", false, body);
  }

  async function send<T>(path: string, init: RequestInit): Promise<T> {
    const r = await open(path, init);
    if (!r.ok) throw await refused(r);
    let body: unknown = null;
    try { body = await r.json(); } catch { body = null; }
    return body as T;
  }

  // stream reads path's server-sent events into on until the stream ends (it returns) or signal aborts; a refusal at
  // its start, or a connection lost on the way, is thrown.
  async function stream(path: string, on: (e: StreamEvent) => void, signal?: AbortSignal): Promise<void> {
    const r = await open(path, { cache: "no-store", signal, headers: { Accept: "text/event-stream" } });
    if (!r.ok) throw await refused(r);
    if (!r.body) throw new ApiError("the stream has no body", r.status);
    const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
    let buf = "";
    for (;;) {
      let chunk: ReadableStreamReadResult<string>;
      try {
        chunk = await reader.read();
      } catch (e) {
        if (signal?.aborted) throw e;
        throw new ApiError(`the stream broke: ${(e as Error).message}`, 0, "", true);
      }
      if (chunk.done) return;
      buf += chunk.value.replace(/\r\n/g, "\n");
      let cut: number;
      while ((cut = buf.indexOf("\n\n")) >= 0) {
        const ev = parseEvent(buf.slice(0, cut));
        buf = buf.slice(cut + 2);
        if (ev) on(ev);
      }
    }
  }

  const get = <T>(path: string, signal?: AbortSignal) => send<T>(path, { cache: "no-store", signal });

  const postInit = (body: unknown): RequestInit => ({
    method: "POST", cache: "no-store", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });

  // post sends body to a write route; its error is serve's refusal (or why obor web refused it).
  const post = <T>(path: string, body: unknown) => send<T>(path, postInit(body));

  // write sends body to a v1 write route: serve's reply, or its refusal. An answer whose body it cannot read is an
  // indeterminate ApiError, whatever its status: a success with no readable reply is never a silent success (the call
  // may have landed with a reply worth reading), and a failure with no readable {error, code} proves no refusal (a 504
  // whose body was lost, or a proxy's page, may follow a call that landed). Only obor web's own JSON refuses.
  async function write(path: string, body: unknown): Promise<Reply> {
    const r = await open(path, postInit(body));
    let got: { reply?: unknown; error?: unknown; code?: unknown } | null = null;
    try { got = await r.json(); } catch { got = null; }
    if (typeof got !== "object") got = null;
    if (r.ok && typeof got?.reply === "string") return { reply: got.reply };
    const error = typeof got?.error === "string" ? got.error : null;
    const code = typeof got?.code === "string" ? got.code : null;
    if (!r.ok && (error !== null || code !== null)) {
      throw new ApiError(error || `${r.status} ${r.statusText}`, r.status, code || "");
    }
    throw new ApiError(`obor web's answer (${r.status}) could not be read`, r.status, INDETERMINATE);
  }

  const shownAt = (p: string, id: string, rev: number, n?: number) =>
    `?project=${enc(p)}&id=${enc(id)}&rev=${rev}${n ? `&n=${n}` : ""}`;

  return {
    held: (signal: AbortSignal) => (opts.held ? opts.held(signal) : Promise.resolve(new AbortController().signal)),
    projects: (s?: AbortSignal) => get<ProjectsEntry[]>("/api/projects", s),
    machine: (s?: AbortSignal) => get<Machine>("/api/machine", s),
    view: (p: string, s?: AbortSignal) => get<ProjectView>(`/api/view?project=${enc(p)}`, s),
    setup: (p: string, s?: AbortSignal) => get<Setup>(`/api/setup?project=${enc(p)}`, s),
    tasks: (p: string, s?: AbortSignal) => get<TaskRow[]>(`/api/tasks?project=${enc(p)}`, s),
    docs: (p: string, s?: AbortSignal) => get<DocList>(`/api/docs?project=${enc(p)}`, s),
    doc: (p: string, path: string, s?: AbortSignal) => get<DocText>(`/api/doc?project=${enc(p)}&path=${enc(path)}`, s),
    docsearch: (p: string, q: string, s?: AbortSignal) =>
      get<DocHits>(`/api/docsearch?project=${enc(p)}&q=${enc(q)}`, s),
    // The files agents showed the owner: a project's list, last shown first; a page's text at a revision (markdown, text
    // and HTML); an image's address at a revision, for an <img> (n: its number on a page of several, from 1), and whether
    // obor web has it there (a throw: no); and the two writes.
    shown: (p: string, s?: AbortSignal) => get<Shown[]>(`/api/shown?project=${enc(p)}`, s),
    shownText: (p: string, id: string, rev: number, s?: AbortSignal) => get<ShownText>(`/api/shown/text${shownAt(p, id, rev)}`, s),
    shownImage: (p: string, id: string, rev: number, n?: number) => `${base}/api/shown/image${shownAt(p, id, rev, n)}`,
    shownImageThere: (p: string, id: string, rev: number, n?: number, s?: AbortSignal) =>
      send<unknown>(`/api/shown/image${shownAt(p, id, rev, n)}`, { method: "HEAD", cache: "no-store", signal: s }),
    shownSeen: (b: { project: string; id: string; rev: number }) => post<unknown>("/api/shown/seen", b),
    shownDelete: (b: { project: string; ids: string[] }) => post<unknown>("/api/shown/delete", b),
    task: (p: string, t: string, s?: AbortSignal) => get<TaskDetail>(`/api/task?project=${enc(p)}&task=${enc(t)}`, s),
    agent: (p: string, a: string, s?: AbortSignal) => get<AgentDetail>(`/api/agent?project=${enc(p)}&agent=${enc(a)}`, s),
    job: (p: string, j: string, s?: AbortSignal) => get<Prompt>(`/api/job?project=${enc(p)}&job=${enc(j)}`, s),
    help: (s?: AbortSignal) => get<Help>("/api/help", s),
    cursor: (p: string, s?: AbortSignal) => get<Cursor>(`/api/cursor?project=${enc(p)}`, s),
    // config sends the owner's staged setup edits; pause pauses or clears the project (model "") or a model.
    config: (p: string, body: unknown) => post<{ reply: string }>(`/api/config?project=${enc(p)}`, body),
    pause: (p: string, body: unknown) => post<unknown>(`/api/pause?project=${enc(p)}`, body),
    // The machine settings: the file and the machine around it, a save of the whole sparse document on the revision the
    // page read (409: the file changed since; 400: a document the file does not take), and a test note through the
    // desktop backend.
    settings: (s?: AbortSignal) => get<SettingsAnswer>("/api/settings", s),
    settingsSave: (b: { base: string; settings: Settings }) => post<SettingsAnswer>("/api/settings/save", b),
    // The plugins: each with its state, manifest and settings; a save of one plugin's changed settings on the revision the
    // page read (409: the plugins as they are now in the error's body; 400: PluginSaveRefusal); a switch on or off; and
    // the last lines of a plugin's log.
    plugins: (s?: AbortSignal) => get<PluginsAnswer>("/api/plugins", s),
    pluginsSave: (b: { name: string; base: string; set: Record<string, unknown>; clear: string[] }) =>
      post<PluginsAnswer>("/api/plugins/save", b),
    pluginsEnable: (b: { name: string; enabled: boolean }) => post<PluginsAnswer>("/api/plugins/enable", b),
    pluginLog: (name: string, s?: AbortSignal) => get<PluginLog>(`/api/plugins/log?name=${enc(name)}`, s),
    // reach is whether other devices can open this obor web, and how (the Settings page's Other devices).
    reach: (s?: AbortSignal) => get<Reach>("/api/reach", s),
    settingsTest: () => post<SettingsTestAnswer>("/api/settings/test", {}),
    // The agent-session API (v1): the agents (one project's, or the machine's when p is empty), what needs the owner,
    // the two streams (the agent stream asked for its status alone), and the writes, each with the client's call id (a
    // retry with the same id gets serve's first answer).
    agents: (p?: string, s?: AbortSignal) =>
      get<AgentRow[]>(p ? `/api/v1/agents?project=${enc(p)}` : "/api/v1/agents", s),
    attention: (s?: AbortSignal) => get<Attention[]>("/api/v1/attention", s),
    stream: (p: string, a: string, on: (e: StreamEvent) => void, s?: AbortSignal) =>
      stream(`/api/v1/agent/stream?project=${enc(p)}&agent=${enc(a)}&want=status`, on, s),
    // feed is the list feed: every project's agents and attention, sent when they change (events agents and attention).
    feed: (on: (e: StreamEvent) => void, s?: AbortSignal) => stream("/api/v1/feed/stream", on, s),
    // clear replaces the agent's input line first (the slot's "replace the input"); absent keeps its draft and types
    // after it.
    prompt: (b: { project: string; agent: string; text: string; call_id: string; clear?: boolean }) =>
      write("/api/v1/agent/prompt", b),
    interrupt: (b: { project: string; agent: string; call_id: string }) => write("/api/v1/agent/interrupt", b),
    resume: (b: { project: string; task: string; text: string; call_id: string }) => write("/api/v1/task/resume", b),
    // start starts a stopped lead or role agent: its recorded session resumed, or a new one with its role's first
    // prompt (fresh).
    start: (b: { project: string; agent: string; fresh?: boolean; call_id: string }) => write("/api/v1/agent/start", b),
  };
}

// parseEvent is one server-sent event block (its lines up to the blank line): null for a comment or one without data.
function parseEvent(block: string): StreamEvent | null {
  let event = "message";
  const data: string[] = [];
  for (const line of block.split("\n")) {
    if (line.startsWith("event:")) event = line.slice(6).trim();
    else if (line.startsWith("data:")) data.push(line.slice(5).replace(/^ /, ""));
  }
  if (!data.length) return null;
  try {
    return { event, data: JSON.parse(data.join("\n")) };
  } catch {
    return null;
  }
}
