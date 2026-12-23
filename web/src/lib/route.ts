// Routes: a hash as a page and the hash of every page a link points to. Help ("h") and Settings ("settings") are the
// pages of no project (Help's section is a README section's title, the one it opens at; Settings' id may name a project: the row it opens at, or its
// plugin a plugin, at its log with log; the route's project stays empty, so the sidebar selects none); "tasks" is a project's list of every task, "docs" its tracked markdown (the id: a doc's
// path, "" the list; the section: a heading id in that doc, "" its top), "shown" the list of what its agents showed and
// "x" one shown page (the id: the page's). An agent's console takes an optional view
// after the agent's name: "history" is its History; none, or any other word (a bookmarked "screen", "chat" or "term"),
// is its default view, the Terminal.

export type Kind = "" | "p" | "s" | "tasks" | "docs" | "shown" | "x" | "t" | "a" | "j" | "h" | "settings";
export type AgentView = "history";
export interface Route {
  kind: Kind;
  project: string;
  id: string;
  section: string;
  view?: AgentView; // the agent route's view (absent: the console's default view)
  plugin?: string; // the settings route's plugin (absent: none)
  log?: boolean; // and that it opens at the plugin's log
}

const KINDS = new Set(["", "p", "s", "tasks", "docs", "shown", "x", "t", "a", "j"]); // the kinds parseRoute splits ("h", help, is matched whole)

const dec = (s: string | undefined) => {
  try { return decodeURIComponent(s || ""); } catch { return s || ""; }
};

// parseRoute is a hash as its route: an unknown kind, or a project page with no project, is the fleet; help and
// settings have none.
// A doc's section is the "#<heading id>" after its path (href.docs encodes a "#" in the path, so the one there is the
// section's); an id no heading has is kept as given, and the page opens the doc at its top.
export function parseRoute(hash: string): Route {
  const help = /^#?\/?h(?:\/([^/#]*))?\/?$/.exec(String(hash || ""));
  if (help) return { kind: "h", project: "", id: "", section: dec(help[1]) };
  const plugin = /^#?\/?settings\/plugin\/([^/#]+)(\/log)?\/?$/.exec(String(hash || ""));
  if (plugin) return { kind: "settings", project: "", id: "", section: "", plugin: dec(plugin[1]), log: !!plugin[2] };
  const set = /^#?\/?settings(?:\/([^/#]*))?\/?$/.exec(String(hash || ""));
  if (set) return { kind: "settings", project: "", id: dec(set[1]), section: "" };
  const raw = String(hash || "").replace(/^#\/?/, "");
  const cut = raw.indexOf("#");
  const section = cut < 0 ? "" : dec(raw.slice(cut + 1));
  const parts = (cut < 0 ? raw : raw.slice(0, cut)).split("/");
  const kind = (parts[0] || "") as Kind;
  const project = dec(parts[1]);
  // a job's id keeps its slashes, encoded or not; an agent's name has none, a view may follow it
  const id = kind === "a" ? dec(parts[2]) : parts.slice(2).map(dec).join("/");
  const needsId = kind === "x" || kind === "t" || kind === "a" || kind === "j";
  if (!KINDS.has(kind) || (kind !== "" && !project) || (needsId && !id)) {
    return { kind: "", project: "", id: "", section: "" };
  }
  const r: Route = { kind, project, id, section: kind === "docs" ? section : "" };
  if (kind === "a" && parts[3] === "history") r.view = "history";
  return r;
}

const enc = encodeURIComponent;
export const href = {
  fleet: () => "#/",
  // help is the Help page, at one of README's sections (its title) when section is given
  help: (section = "") => (section ? `#/h/${enc(section)}` : "#/h"),
  // settings is the Settings page, at project's row (its Customise open) when project is given
  settings: (p = "") => (p ? `#/settings/${enc(p)}` : "#/settings"),
  // plugin is the Settings page at a plugin's row, at its log with log
  plugin: (name: string, log = false) => `#/settings/plugin/${enc(name)}` + (log ? "/log" : ""),
  project: (p: string) => `#/p/${enc(p)}`,
  setup: (p: string) => `#/s/${enc(p)}`,
  tasks: (p: string) => `#/tasks/${enc(p)}`,
  // docs is the docs page, at one doc when path is given (its slashes kept), at one section of it with section
  docs: (p: string, path = "", section = "") =>
    `#/docs/${enc(p)}` + (path ? "/" + path.split("/").map(enc).join("/") : "") + (section ? "#" + enc(section) : ""),
  shown: (p: string) => `#/shown/${enc(p)}`,
  shownPage: (p: string, id: string) => `#/x/${enc(p)}/${enc(id)}`,
  task: (p: string, t: string) => `#/t/${enc(p)}/${enc(t)}`,
  // agent is an agent's console, at one view when view is given
  agent: (p: string, a: string, view?: AgentView) => `#/a/${enc(p)}/${enc(a)}` + (view ? "/" + view : ""),
  job: (p: string, j: string) => `#/j/${enc(p)}/${enc(j)}`,
};

// pageKey is what remounts the routed page when it changes: the route and every navigation (n) for most pages, so a
// link to the shown page reads it again; the docs page keys on its project only, so moving from doc to doc keeps it
// mounted (its index's filter, folds and scroll stay); an agent's console keys on its agent, so a view is never a
// remount (its stream, drafts and sends stay).
export function pageKey(r: Route, n: number): string {
  if (r.kind === "docs") return `docs/${r.project}`;
  if (r.kind === "a") return `a/${r.project}/${r.id}`;
  return `${r.kind}/${r.project}/${r.id}/${n}`;
}
