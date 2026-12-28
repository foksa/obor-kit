// obor's opencode plugin (design "opencode lanes"): opencode runs no Claude Code hooks, so each hook here maps
// opencode's event to the Claude Code hook event JSON and runs `<kit>/bin/obor hook <name>`. No obor rule lives here:
// the guard, the session context, the hooks' verdicts and the limit logic stay in the Go binary; this file carries them
// into opencode's prompt and events.
//
//	tool hook execute.before          → pre-tool-use (a deny throws with obor's line, which aborts the tool); opencode's
//	                                     own tools are classified one by one (the browser family by its prefix), a
//	                                     namespaced tool passes when its namespace is an MCP server the runtime reports
//	                                     connected, and a tool neither knows goes as unguarded, which the guard decides
//	a session's first event           → session-start (its context lines, appended to the system prompt by the
//	                                     session hook context)
//	session hook prompt               → user-prompt-submit (its context appended to the prompt's text) and the start's
//	                                     model (OBOR_OPENCODE_MODEL, below)
//	session.execution.succeeded       → stop; its block's reason becomes the session's next prompt (a new turn); then
//	                                     the session's wait turn
//	session.execution.failed          → stop-failure (error, error_details as Claude Code sends them); then its wait turn
//	session.execution.interrupted     → no hook; like every turn's end, it ends the session's stop loop; its wait turn
//	every turn's end                  → its root session's token file dated to now (activity), created empty when the
//	                                     session has none, content unchanged
//	form.created                      → wait start: a question (type question), its fields' titles and descriptions as text
//	form.replied, form.cancelled      → wait end, the form's id (the session's wait: a subagent's names the child's)
//	permission.asked                  → wait start: a permission (type permission), its action and resources as text
//	permission.replied                → wait end, requestID
//	session.step.ended                → one line in the session's token file (turn what: context), no hook
//	a subagent's session's events     → no hook but wait: its turn's start and end keep the record of its root session's
//	                                     running subagents (the stop's background_tasks), its turn's start, steps and
//	                                     tool calls date its own entry (active_at), and each dates that root's token
//	                                     file to now
//	session.inbox.enqueued            → nothing written or run: it names the session's location
//	the session's inbox socket       → a line obor serve posts becomes the session's prompt (below)
//
// The plugin acts on the hooks' answers (agents.Caps.HookAnswers: design "Lines to the lead"): the session prompt hook
// runs `obor hook user-prompt-submit` before admission (the hook holds admission) and appends its additionalContext to
// the prompt's text, where the model and the owner see it and the session keeps it; a stop's
// {"decision":"block","reason"} becomes ctx.session.prompt of the reason, marked metadata.obor "stop", so it starts the
// session's next turn, and the stop that ends that turn carries stop_hook_active: true (obor's stop hook then lets that
// stop through, once per loop). A prompt marked "stop" is that reason: the prompt hook runs no second reminder, so it
// starts no reminder loop (an inbox line, marked "line", is a prompt like a typed one). A failing hook leaves the
// prompt as typed, and a stop with no block lets the turn end.
//
// The session's inbox (agents.Caps.Inbox: design "Lines to the lead"): before a session's session-start the plugin
// binds a unix socket for it (inboxPath, beside its token file) and puts its path in every non-guard hook call's env
// (INBOX_VAR), so each registers it as the session's inbox (obor's inbox request, the kind's inbox_record; a record
// its SessionStart hook lost heals at the next prompt or stop), and obor serve posts the session's lines there
// (the kind's deliver: one JSON line {"type":"user","text"} per line). Each line read becomes
// ctx.session.prompt({sessionID, text, metadata: {obor: "line"}}), delivery steer (opencode's default): an idle session
// starts a turn, a busy one reads it at its next model step (a running step or tool is not interrupted), and the
// owner's half-typed draft stays (a live probe, opencode 2.2.0). The prompt hook runs user-prompt-submit for it as for
// any prompt. No socket (no HOME, a path over a unix socket's 103 bytes, a bind that fails, or no ctx.session.prompt):
// the session's hooks run without the variable, no inbox is recorded, and the lead's lines come through its hooks. The
// socket is
// removed when it closes and when the process exits, so a record naming it is no live inbox.
//
// The session files are private and pruned: `~/.obor/opencode` is 0700 and each `<session>.jsonl` 0600 (an existing dir
// or file is narrowed before this process first appends to it), so no other local user reads the session's context
// lines; a dir or file that cannot be narrowed skips the write and never throws. At plugin start the plugin deletes the
// directory's `*.jsonl` files older than 30 days (Claude Code's default cleanupPeriodDays), the session it resumes
// excepted.
//
// The start's model and effort: obor's opencode kind exports OBOR_OPENCODE_MODEL=<provider>/<model>[#<variant>]
// for the start (the type's --model, the effort as its variant). With it set, the session hook prompt switches each new
// root session of this location to it, once, before its first turn (ctx.session.switchModel); a child (a subagent's)
// is never switched (it inherits its parent's model), and without the variable no switch is made, so the owner's own
// opencode windows, which load this plugin too, keep their model. A live probe (opencode 2.2.0, a --standalone TUI in a
// pty, a fake provider): the TUI switches the session to its own pick (for a new session the variant it remembers in
// model.json first) just before it submits; the prompt hook runs after that switch and before the turn, so the turn
// runs on the plugin's model and variant, and so do the later turns (the TUI follows the session's switch). A switch on
// session.created loses: the TUI's pre-submit switch comes after it. Gated on opencode 2 and switchModel being there;
// else one line to stderr and nothing. The variable is read from the plugin's process env, which is the pane's under
// --standalone (obor's opencode base args: its own server in the pane's process).
//
// opencode v2.2 plugin API (a live probe, opencode v2.2.0: its bundled source, and an isolated `opencode serve` with its
// own HOME/XDG dirs and port, a fake provider and a logging plugin):
//   - setup(ctx) runs once per location (directory), lazily at its first request; a shared `opencode serve --service`
//     runs one instance per location in one process. ctx.location.directory is the cwd; ctx.app is {name, version,
//     channel}.
//   - ctx.event.subscribe({types}) is an async iterable of the server's events, ALL locations' (an instance sees other
//     directories' sessions): {id, type, created (ms), location?: {directory}, data: {sessionID, …}}. session.created,
//     session.inbox.enqueued and session.retry.scheduled carry the location; session.execution.* do not, so a session
//     is this location's once a located event or the (per-location) context hook names it. A session.created with
//     data.parentID is a child (a subagent's): no hook runs for it.
//   - (a) session id: every session event's data.sessionID; no session start event reaches a plugin set up after the
//     session was made, hence "first event". Storage: one SQLite database for every session, <data>/opencode.db
//     (opencode-<channel>.db off the release channels, OPENCODE_DB overrides; opencode's Y4) — no per-session file obor
//     reads: the plugin writes its own per-session token file (tokensPath) and reports that as transcript_path.
//   - (b) turn start: session.execution.started (after session.inbox.enqueued, whose item {type: "user", payload:
//     {text}} is the prompt); turn end: session.execution.succeeded | failed {error} | interrupted {reason}. No
//     session.idle (opencode 2.x emits none).
//   - (c) errors: Session.StructuredError {type, message, status?, response?: {body}, retryAfterMs?}, type one of
//     provider.rate-limit, quota, free-limit, budget-limit, model-budget-limit, auth, content-filter, invalid-request,
//     transport, timeout, internal, … A 429 does not end the turn: opencode retries it (session.retry.scheduled
//     {attempt, at, error}, up to 10 times, each wait min(retryAfterMs, 15 min)), then session.execution.failed.
//     Only that failure ends the turn, so only it is a stop-failure: a retry sends nothing.
//
// The plugin's process is the pane's agent (--standalone, obor's opencode base args: its own server in the pane's
// process), so its env is the agent's start env: obor hook gets it whole, the identity vars (OBOR_ROLE, OBOR_LANE,
// OBOR_PANE) included, as Claude's and Codex's hooks do (OC-L2).
//
// The kit is this plugin's, in every directory: each start's generated config (OPENCODE_CONFIG) names the
// launching kit's plugin package dir (<kit>/opencode, this file its main), so the kit that started the agent runs its
// hooks; no rule picks another one. kitRoot makes it the link ~/.obor/kit while that link resolves to this file's tree,
// so a running session's hooks run the tree an install put beside it, not the one the session loaded.
//
// Which directory gets the hooks: an obor start's (an identity var is set) any directory's, the Go hooks reading the
// project from the main checkout and standing down outside one, so a lane whose tree has no committed
// .obor/config.json still gets them; anyone else's only inside an obor project (a .obor/config.json at or above the
// directory), and nothing outside one. A hook's answer is the stdout it printed before HOOK_TIMEOUT_MS, a cut after it
// keeping what came before; a hook's stderr warns through the plugin's console (the guard's denials are its thrown
// lines; on an allow or a cut its stderr is a diagnostic), and so does a non-guard hook's transport failure; the guard
// allows a call only on exit 0 and denies on every other outcome (exit 2 with obor's reason; any other exit, a kill by
// a signal, a timeout or a missing binary with a repair hint), as the Hook transport contract says
// (docs/agents/kind-protocol.md).
//
// Subagents (docs/research/opencode-tool-names.md, "Subagents"): the subagent tool returns at once, so an agent that waits
// for its subagents ends its turn, and OpenCode wakes it with each one's result (a synthetic message, which passes no
// prompt hook). Each running subagent of a session, one a subagent started included, is a running entry of the stop's
// background_tasks with the time it last did something (active_at), and obor's stop hook decides what that means. The
// plugin's context has no call that lists what runs (its ctx.session.wait only blocks until a session is idle), so the
// record is of OpenCode's own session.execution.* events, read in one stream with the parent's turn ends. A worker's
// task_done while subagents run is refused once (naming the count and how to wait), then goes through; a new subagent
// or a root turn with none running resets that.
// A subagent calls no obor tool that speaks for its agent (AGENT_ONLY).
//
// A session is the agent's only when the store names no parent for it (ctx.session.get, asked once per session before
// the plugin runs session-start, binds an inbox or records it): a subagent's session, whose context hook can run before
// its session.created event, is never the agent's. A resumed session (the kind's start sets OBOR_OPENCODE_RESUME to its
// id) gets its inbox and session-start at plugin start, before any turn: no event
// names a session made before setup until its first turn. Every event carries agent_kind "opencode" (the kind's own
// word, as agy's transport sends it).
// Loaded per start from the generated config's plugins (opencode loads a package dir from an env config, not a
// plain .js file, so package.json beside this file names it); plain JS, node built-ins only.

import { spawn } from "node:child_process";
import fs from "node:fs";
import net from "node:net";
import path from "node:path";
import { fileURLToPath } from "node:url";

// HOOK_TIMEOUT_MS bounds one `obor hook` run. A hook's Go side may wait out a serve that is down or restarting: the
// session and turn requests get 8 s (internal/app/wire/client.go's table), and user-prompt-submit and stop ask
// lead_lines, 3 s, before their turn request, so 15 s is the two waits in one hook plus its local work and process
// start — the bound Claude Code's own Stop hooks give the same commands. Each hook prints its answer before it waits
// on serve, so a cut keeps the stdout already received.
const HOOK_TIMEOUT_MS = 15000;
// AGENT_KIND is this kind's name in every event's agent_kind (kinds/opencode/kind.Name).
const AGENT_KIND = "opencode";
// PASS are opencode's tools obor knows and needs no event for: they run as they are. execute is Code Mode, the one
// tool the model calls to reach an MCP tool: its inner calls reach the hook by id and are judged there. glob
// and list only name files (read and grep go to the guard: toClaudeEvents); question, skill, webfetch and websearch
// only ask or read; classify asks a decision model for labels and writes no file; a subagent's calls reach the hook
// under the child's own session (the plugin tells a child by parentID), so subagent is no session confusion as agy's invoke_subagent is.
const PASS = new Set(["execute", "glob", "list", "skill", "question", "webfetch", "websearch", "classify", "subagent"]);

// OPENCODE_PASS are opencode's own tools (its ids opencode_*, a prefix opencode owns) that only read or rename the
// session itself (a title is the session's own metadata): opencode_list_mcp_events lists the events an MCP server
// sends. Its other own tools are classified too: the worktree and media tools are writes (OPENCODE_MAP), the session
// and automation tools that drive or schedule work are denied (OPENCODE_DENY), and the browser family is denied by its
// prefix (BROWSER_WHY), and a name none has is unguarded, as any other tool obor has no row for is (an opencode
// upgrade adds its tools here: docs/research/opencode-tool-names.md).
const OPENCODE_PASS = new Set(["opencode_worktree_list", "opencode_models", "opencode_list_mcp_resources", "opencode_read_mcp_resource", "opencode_list_mcp_events", "opencode_session_rename"]);

// OPENCODE_DENY are opencode's own tools obor denies through the guard's unguarded event, with their own why: a session
// move changes the directory the session's tools run in, and the plugin's guard cwd is the start's (the transport does
// not follow a move), so an obor agent stays where obor started it; a session start, prompt or interrupt and an
// automation are denied because obor starts and drives its own agents and a schedule would run outside serve.
const OPENCODE_DENY = new Map([
  ["opencode_session_move", "moves the session out of its directory; an obor agent stays where obor started it"],
  ["opencode_session_create", "starts another session; obor starts and drives its own agents"],
  ["opencode_session_prompt", "prompts another session; obor starts and drives its own agents"],
  ["opencode_session_interrupt", "interrupts a session and its work; obor starts and drives its own agents"],
  ["automation_create", "creates a scheduled run that would fire outside obor serve; obor starts and drives its own agents"],
  ["automation_update", "changes a scheduled run that would fire outside obor serve; obor starts and drives its own agents"],
  ["automation_list", "lists scheduled runs that fire outside obor serve; obor starts and drives its own agents"],
  ["automation_pause", "pauses a scheduled run that would fire outside obor serve; obor starts and drives its own agents"],
  ["automation_resume", "resumes a scheduled run that fires outside obor serve; obor starts and drives its own agents"],
  ["automation_delete", "deletes a scheduled run that fires outside obor serve; obor starts and drives its own agents"],
]);

// BROWSER_WHY is the one row for opencode's browser family (ids browser_*): every browser tool acts in the Chromium
// browser or Review pane of the user's OpenCode desktop app — it opens and reads pages, clicks and fills forms, uploads
// files, copies captures and profiles to the server, shows files — outside the worktree, beyond what the guard can
// check. The family is one prefix row (browser_), so a browser tool added by an opencode upgrade gets the same
// deliberate deny. Source, opencode v2.2.0: the BrowserTools.register tool definitions and the builtin browser skill in
// ~/.opencode/bin/opencode.
const BROWSER_WHY = "acts in the desktop app's in-app browser and Review pane, outside the worktree and beyond what the guard can check";

// browserTool reports whether tool is one of the browser family's ids.
function browserTool(tool) {
  return String(tool ?? "").startsWith("browser_");
}

// AGENT_ONLY are obor's MCP tools that speak for the agent itself: its job, and the report that submits its task.
const AGENT_ONLY = new Set(["obor_job_next", "obor_task_done"]);

// taskDoneRefusal is the one line a root session's task_done is refused with while n subagents still run.
function taskDoneRefusal(n) {
  const one = n === 1;
  return `obor: ${n} subagent${one ? "" : "s"} still ${one ? "runs" : "run"}: end the turn to wait for ${one ? "its result" : "their results"} (each result wakes this session), then call task_done; or call task_done again now to submit without ${one ? "it" : "them"}`;
}

// denyWhy is the row's own why for a tool obor denies (OPENCODE_DENY's exact row, or the browser family's prefix row):
// "" for a tool with no deny row.
function denyWhy(tool) {
  return OPENCODE_DENY.get(tool) ?? (browserTool(tool) ? BROWSER_WHY : "");
}

// The kit a session runs: ~/.obor/kit (process env's HOME) when the link resolves to this file's kit (the installed
// kit), so a session follows the next install's tree; else this file's real path, two levels up (a dev checkout).
export function kitRoot(env = process.env) {
  const resolved = path.dirname(path.dirname(fs.realpathSync(fileURLToPath(import.meta.url))));
  const link = env.HOME ? path.join(env.HOME, ".obor", "kit") : "";
  try {
    return link && fs.realpathSync(link) === resolved ? link : resolved;
  } catch {
    return resolved;
  }
}

// inProject: a directory at or above dir holds .obor/config.json.
function inProject(dir) {
  for (let d = path.resolve(dir); ; d = path.dirname(d)) {
    if (fs.existsSync(path.join(d, ".obor", "config.json"))) return true;
    if (path.dirname(d) === d) return false;
  }
}

// IDENTITY are the vars an obor start sets from the agent's identity (agents.RoleVar, LaneVar, PaneVar); one of them
// means obor started this opencode, so its tree and its project need not agree.
const IDENTITY = ["OBOR_ROLE", "OBOR_LANE", "OBOR_PANE"];

// oborStarted reports whether obor started the opencode running this plugin.
function oborStarted(env) {
  return IDENTITY.some((k) => String(env?.[k] ?? "") !== "");
}

function shellQuote(s) {
  return "'" + String(s).replace(/'/g, "'\\''") + "'";
}

// resolveFile is p resolved against cwd, or "" for an empty p (a write naming no file, which the guard denies).
function resolveFile(cwd, p) {
  return p ? path.resolve(cwd, p) : "";
}

// patchPaths: the files a patch text (opencode's patch / apply_patch tool) adds, updates, deletes or moves to, read the
// way opencode 2.0.23 reads them (lines trimmed, CRLF and indented headers count). A non-empty patch naming no file
// throws: obor cannot guard what it cannot read.
const PATCH_HEADERS = ["*** Add File:", "*** Update File:", "*** Delete File:", "*** Move to:"];
export function patchPaths(text) {
  const out = [];
  for (const raw of String(text ?? "").split("\n")) {
    const line = raw.replace(/\r$/, "").trim();
    const h = PATCH_HEADERS.find((h) => line.startsWith(h));
    const p = h ? line.slice(h.length).trim() : "";
    if (p) out.push(p);
  }
  if (out.length === 0 && String(text ?? "").trim()) throw new Error("obor: cannot read the patch's files; denied");
  return out;
}

// preToolUse is one Claude Code PreToolUse event for an opencode call of toolName.
function preToolUse(toolName, input, cwd, sessionID) {
  return { hook_event_name: "PreToolUse", session_id: sessionID ?? "", cwd, agent_kind: AGENT_KIND, tool_name: toolName, tool_input: input };
}

// toClaudeEvents maps one opencode tool call to the Claude Code PreToolUse events obor checks: [] when the tool has
// no Claude twin. opencode 1.x names the shell tool bash and takes filePath; 2.x names it shell and takes path.
export function toClaudeEvents(tool, args, cwd, sessionID) {
  args = args ?? {};
  const ev = (name, input) => preToolUse(name, input, cwd, sessionID);
  const file = (p) => resolveFile(cwd, p);
  switch (tool) {
    case "bash":
    case "shell": {
      const dir = args.workdir ?? args.cwd;
      const command = args.command ?? "";
      // the cd goes before a command only when there is one: no command is the guard's empty-command deny, not a bare cd
      return [ev("Bash", { command: dir && command !== "" ? `cd ${shellQuote(dir)} && ${command}` : command })];
    }
    case "edit":
    case "multiedit":
      return [ev("Edit", { file_path: file(args.filePath ?? args.path) })];
    case "write":
      return [ev("Write", { file_path: file(args.filePath ?? args.path) })];
    case "read":
      return [ev("Read", { file_path: file(args.filePath ?? args.path) })];
    case "grep":
      return [ev("Grep", { path: file(args.path) })];
    case "patch":
    case "apply_patch": {
      const paths = patchPaths(args.patchText ?? args.patch);
      // no path: a write naming no file, which the guard denies
      return paths.length > 0 ? paths.map((p) => ev("Edit", { file_path: file(p) })) : [ev("Edit", { file_path: "" })];
    }
  }
  return [];
}

// connectedServers are the MCP servers a runtime's ctx.mcp.list() reports connected, by their names: the one source of
// which namespaces are MCP servers, so a server any config layer names (the start's inline OPENCODE_CONFIG_CONTENT
// included) needs no second reader. A server that is disabled, failed, pending or needs auth offers no tool to call.
export function connectedServers(list) {
  const out = new Set();
  for (const s of Array.isArray(list) ? list : []) if (s?.name && s.status?.status === "connected") out.add(s.name);
  return out;
}

// unguarded is the event for a tool name obor has no row for: the guard decides it (a deny naming the tool for every
// agent but the owner's own). why is the transport's reason: a row's own for a deliberate deny (OPENCODE_DENY), the
// generic one naming a tool the table lacks.
function unguarded(tool, cwd, sessionID, why = `obor has no rule for OpenCode tool ${tool}: update obor`) {
  return preToolUse("unguarded", { tool, why }, cwd, sessionID);
}

// mediaEvents maps opencode's media tools (generate_image, generate_video): an explicit path is the guard's Write event
// for the file the tool saves (relative to the session directory or absolute). With no path (missing or empty) the tool
// would save it in the session's temp folder, outside the worktree, so the plugin denies it with its own why naming the
// tool's argument path (the guard's empty-file_path refusal names file_path, which the model cannot map back to path);
// the temp folder stays never allowed.
function mediaEvents(tool, example, args, ev, cwd) {
  if (!args.path) throw new Error(`${tool} needs a path in the worktree: pass path, for example path: "${example}"`);
  return [ev("Write", { file_path: resolveFile(cwd, args.path) })];
}

// OPENCODE_MAP are opencode's own tools obor checks as an event: the guard's shell event for the git command a worktree
// tool runs (worktree_create adds a worktree; worktree_remove removes one, --force discarding its modified and untracked
// files; the target is path, or the argument the tool calls it — name for a create, directory for a remove, opencode
// 2.2), and mediaEvents' mapping for the file an image or video tool saves.
const OPENCODE_MAP = new Map([
  ["opencode_worktree_create", (args, ev) => [ev("Bash", { command: `git worktree add ${shellQuote(args.path ?? args.name ?? "")}` })]],
  ["opencode_worktree_remove", (args, ev) => [ev("Bash", { command: `git worktree ${args.force ? "remove --force" : "remove"} ${shellQuote(args.path ?? args.directory ?? "")}` })]],
  ["generate_image", (args, ev, cwd) => mediaEvents("generate_image", "diagram.png", args, ev, cwd)],
  ["generate_video", (args, ev, cwd) => mediaEvents("generate_video", "clip.mp4", args, ev, cwd)],
]);

// hasRow reports whether obor's table has a row for one of opencode's own tools: a PASS row, a DENY row (the browser
// family's prefix row included), or one OPENCODE_MAP maps. A name with none goes to the guard as unguarded, naming it;
// the live tier's OC-L7 asks, so a row that deliberately denies is classified, not a drift WARN.
export function hasRow(tool) {
  return OPENCODE_PASS.has(tool) || denyWhy(tool) !== "" || OPENCODE_MAP.has(tool);
}

// opencodeEvents is one of opencode's own tools as the events obor checks: none for a tool that only reads or renames
// the session; OPENCODE_MAP's event for a worktree or media tool; the guard's unguarded event with the row's own why
// for a tool obor denies (OPENCODE_DENY, or the browser family's prefix row); and the unguarded event naming a tool the
// table lacks.
function opencodeEvents(tool, args, cwd, sessionID) {
  if (OPENCODE_PASS.has(tool)) return [];
  const deny = denyWhy(tool);
  if (deny) return [unguarded(tool, cwd, sessionID, deny)];
  const map = OPENCODE_MAP.get(tool);
  return map ? map(args, (name, input) => preToolUse(name, input, cwd, sessionID), cwd) : [unguarded(tool, cwd, sessionID)];
}

// toolEvents is one opencode tool call as the events obor checks: [] for a tool that needs no event (PASS, opencode's
// own read tools and its session rename and list_mcp_events), toClaudeEvents' mapping for a tool it maps, opencodeEvents
// for opencode's own tools (the opencode_* ids, the browser family, the automation rows and the mapped worktree and
// media tools), and [] for a namespaced tool the isMCPServer lookup counts as an MCP server's (obor's own, or one the
// runtime reports connected, connectedServers). The hook gives an inner call of execute an id and never its namespace,
// and a prefix says nothing (obor_foo_bar is obor's foo_bar or a server obor_foo's bar), so the lookup is exact. Any
// other name goes to the guard as unguarded, so an opencode update that adds a tool shows as a named deny for obor's
// agents, never a silent bypass.
export async function toolEvents(tool, args, cwd, sessionID, isMCPServer = () => false) {
  if (PASS.has(tool)) return [];
  if (String(tool ?? "").startsWith("opencode_") || denyWhy(tool) !== "" || OPENCODE_MAP.has(tool)) return opencodeEvents(tool, args ?? {}, cwd, sessionID);
  const evs = toClaudeEvents(tool, args, cwd, sessionID);
  if (evs.length > 0 || (await isMCPServer(tool))) return evs;
  return [unguarded(tool, cwd, sessionID)];
}

// tokensPath is a session's token file, in the state dir the kind's manifest names (kinds/opencode/kind.TranscriptGlob):
// ${HOME}/.obor/opencode/<session>.jsonl. The plugin appends one line per root session's step; turn what: context
// reads its last line. "" without HOME: no file to name.
export function tokensPath(sid, env = process.env) {
  if (!env.HOME) return "";
  return path.join(env.HOME, ".obor", "opencode", sid + ".jsonl");
}

// SESSION_DIR_MODE and SESSION_FILE_MODE are the session state's permissions: only its owner reads the session's
// context lines and times inside.
const SESSION_DIR_MODE = 0o700;
const SESSION_FILE_MODE = 0o600;
const privateDirs = new Set(); // session dirs this process made private
const privateFiles = new Set(); // session files this process narrowed

// openSession makes a session's token file private and returns it for the caller's write: its directory 0700 (created
// if missing, narrowed if wider) and the file 0600 (created if missing, an existing one narrowed before this process's
// first append). The inbox socket keeps its own handling (bindInbox). A mode this process cannot set throws: the
// caller skips its write, so nothing another local user could read is appended.
function openSession(file) {
  const dir = path.dirname(file);
  if (!privateDirs.has(dir)) {
    fs.mkdirSync(dir, { recursive: true, mode: SESSION_DIR_MODE });
    fs.chmodSync(dir, SESSION_DIR_MODE);
    privateDirs.add(dir);
  }
  if (!privateFiles.has(file)) {
    if (fs.existsSync(file)) fs.chmodSync(file, SESSION_FILE_MODE);
    else fs.writeFileSync(file, "", { mode: SESSION_FILE_MODE, flag: "wx" });
    privateFiles.add(file);
  }
  return file;
}

// PRUNE_AGE_MS is how old a session file must be for the plugin's start to delete it: 30 days, Claude Code's default
// cleanupPeriodDays (the files hold a session's context lines).
const PRUNE_AGE_MS = 30 * 24 * 60 * 60 * 1000;

// pruneSessions deletes the session directory's *.jsonl files older than PRUNE_AGE_MS at plugin start, except keep's (the
// session this process resumed, which is about to be appended to). A failed read or delete is logged, never thrown: a
// file left behind is tried again at the next start. Other files (the inbox sockets) stay.
function pruneSessions(dir, keep) {
  let names;
  try {
    names = fs.readdirSync(dir);
  } catch (e) {
    if (e?.code !== "ENOENT") console.error(`obor: old session files in ${dir} not pruned (${e?.message ?? e})`);
    return;
  }
  const cutoff = Date.now() - PRUNE_AGE_MS;
  for (const name of names) {
    if (!name.endsWith(".jsonl") || (keep && name === keep + ".jsonl")) continue;
    const file = path.join(dir, name);
    try {
      if (fs.statSync(file).mtimeMs >= cutoff) continue;
      fs.unlinkSync(file);
    } catch (e) {
      if (e?.code !== "ENOENT") console.error(`obor: old session file ${file} not pruned (${e?.message ?? e})`);
    }
  }
}

// RESUME_VAR names the session a start resumes (kinds/opencode/kind.ResumeVar): the kind's start sets it on a resume
// and unsets it on a fresh start. The plugin's hooks run in a server process opencode spawns, whose argv carries no
// --session but whose env is the TUI's.
const RESUME_VAR = "OBOR_OPENCODE_RESUME";

// INBOX_VAR names the session's inbox socket in the session-start hook's env (kinds/opencode/kind.InboxVar, the
// manifest's inbox_record).
const INBOX_VAR = "OBOR_OPENCODE_INBOX";

// KIT_LINK is the installed kit's link: the place a repair line sends a session whose kit tree an install removed.
const KIT_LINK = "~/.obor/kit";

// SOCKET_MAX is the longest unix socket path every platform binds (macOS's sun_path is 104 bytes, its NUL included).
const SOCKET_MAX = 103;

// inboxPath is a session's inbox socket, beside its token file: ${HOME}/.obor/opencode/<session>.sock. "" without HOME
// or when the path is longer than SOCKET_MAX bytes: no socket to bind.
export function inboxPath(sid, env = process.env) {
  if (!env.HOME) return "";
  const p = path.join(env.HOME, ".obor", "opencode", sid + ".sock");
  return Buffer.byteLength(p) <= SOCKET_MAX ? p : "";
}

// inboxLines is the texts of an inbox connection's bytes: one JSON line {"type":"user","text"} each; a line that does
// not parse, or names no text, is none.
export function inboxLines(data) {
  const out = [];
  for (const line of String(data ?? "").split("\n")) {
    try {
      const o = JSON.parse(line);
      if (o?.type === "user" && typeof o.text === "string" && o.text !== "") out.push(o.text);
    } catch {}
  }
  return out;
}

// bound are the inbox sockets this process listens on, removed at its exit: one set and one exit handler for the
// process, whichever copy of this module bound them.
const BOUND = Symbol.for("obor.opencode.inboxes");
const bound =
  globalThis[BOUND] ??
  (globalThis[BOUND] = (() => {
    const set = new Set();
    process.on("exit", () => {
      for (const p of set) {
        try {
          fs.unlinkSync(p);
        } catch {}
      }
    });
    return set;
  })());

// bindInbox listens on file for session id's lines: each becomes prompt({sessionID, text, metadata: {obor: "line"}})
// once the poster's connection ends, then the connection is closed (the poster waits for that). A stale file at the
// path is removed first (a session's socket is its own: a resumed session binds its path again). Resolves to file once
// listening, or "" (one line to warn) when it cannot bind; a socket that closes or fails later is removed. The server
// keeps no process alive.
export function bindInbox(file, id, prompt, warn = (line) => console.error(line)) {
  if (!file || typeof prompt !== "function") return Promise.resolve("");
  return new Promise((resolve) => {
    const gone = () => {
      bound.delete(file);
      try {
        fs.unlinkSync(file);
      } catch {}
    };
    const server = net.createServer((conn) => {
      conn.setEncoding("utf8");
      let data = "";
      conn.on("data", (b) => (data += b));
      conn.on("error", () => {});
      conn.on("end", async () => {
        for (const text of inboxLines(data)) {
          try {
            await prompt({ sessionID: id, text, metadata: { obor: "line" } });
          } catch (e) {
            warn(`obor: a line for session ${id} was not prompted: ${e?.message ?? e}`);
          }
        }
        conn.end();
      });
    });
    let listening = false;
    server.on("error", (e) => {
      if (listening) return gone();
      warn(`obor: session ${id}'s inbox ${file} not bound (${e?.message ?? e}); its lines come through its hooks`);
      resolve("");
    });
    server.on("close", gone);
    try {
      fs.mkdirSync(path.dirname(file), { recursive: true });
      fs.rmSync(file, { force: true });
    } catch {}
    server.listen(file, () => {
      listening = true;
      bound.add(file);
      server.unref();
      resolve(file);
    });
  });
}

// claudeError is Claude Code's StopFailure error for an opencode error (Session.StructuredError): rate_limit for a
// usage or rate limit (a quota only when it names its reset), billing_error for a spent quota or budget, … unknown.
const CLAUDE_ERRORS = {
  "provider.rate-limit": "rate_limit",
  "provider.free-limit": "rate_limit",
  "provider.budget-limit": "billing_error",
  "provider.model-budget-limit": "billing_error",
  "provider.auth": "authentication_failed",
  "provider.invalid-request": "invalid_request",
  "provider.content-filter": "invalid_request",
  "provider.internal": "server_error",
  "provider.timeout": "server_error",
  "provider.transport": "server_error",
};
export function claudeError(err) {
  if (err?.type === "provider.quota") return err.retryAfterMs > 0 ? "rate_limit" : "billing_error";
  return CLAUDE_ERRORS[err?.type] ?? "unknown";
}

// errorDetails is StopFailure's error_details for an opencode error seen at created (ms): its message and type, and
// "|<epoch>" when it names its reset (retryAfterMs), the form the Go side reads a reset from (agents.ResetIn).
export function errorDetails(err, created) {
  let s = `${err?.message ?? ""} (${err?.type ?? "unknown"})`.trim();
  if (err?.retryAfterMs > 0 && created > 0) s += "|" + Math.floor((created + err.retryAfterMs) / 1000);
  return s;
}

// promptContext is a user-prompt-submit hook's answer: its additionalContext ("" when it has none or does not parse).
export function promptContext(stdout) {
  try {
    const c = JSON.parse(String(stdout ?? "")).hookSpecificOutput?.additionalContext;
    return typeof c === "string" ? c.trim() : "";
  } catch {
    return "";
  }
}

// stopBlock is a stop hook's answer: the reason it blocks with ("" when it does not block or does not parse).
export function stopBlock(stdout) {
  try {
    const o = JSON.parse(String(stdout ?? ""));
    return o?.decision === "block" && typeof o.reason === "string" ? o.reason.trim() : "";
  } catch {
    return "";
  }
}

// The opencode events the plugin reads (a session's first event or hook names it; a turn's start runs no hook: the
// prompt hook reports the user's prompt, its answer included, and a turn's end only ends its stop loop). An inbox event
// names its session's location. A turn's start and a tool's call matter for a subagent's session only: the first says it
// runs, both are activity. A text event is not read.
const EVENT_TYPES = [
  "session.created",
  "session.inbox.enqueued",
  "session.execution.started",
  "session.execution.succeeded",
  "session.execution.failed",
  "session.execution.interrupted",
  "session.step.ended",
  "session.tool.called",
  "form.created",
  "form.replied",
  "form.cancelled",
  "permission.asked",
  "permission.replied",
];

// WAIT_TYPES are the five events of OpenCode's dialog waits (the probe P2, docs/research/dialog-waits-by-hook.md): a
// question's form (created with its fields; replied or cancelled by its id) and a permission (asked; replied by its
// request id). They reach `obor hook wait`; the turn ends close a wait by its session (the plugin's stop and
// stop-failure hooks post their own turn too; an interrupted turn posts none, and a child runs no other hook).
const WAIT_TYPES = new Set(["form.created", "form.replied", "form.cancelled", "permission.asked", "permission.replied"]);

// TURN_ENDS are opencode's turn endings: each ends any stop loop the session has, whatever the outcome (a continuation
// that failed or was interrupted leaves no loop, so the next independent turn's stop is a new one).
const TURN_ENDS = new Set(["session.execution.succeeded", "session.execution.failed", "session.execution.interrupted"]);

// waitInput is one `obor hook wait` event: its cwd and session, its event (start, end or turn) and, on a start, its
// id, type (question or permission) and text.
function waitInput(cwd, session, event, more = {}) {
  return { cwd, session_id: session, event, ...more };
}

function waitText(v) {
  return typeof v === "string" ? v.trim() : "";
}

// questionWaitText is a question form's fields' titles and descriptions as its wait text: each field "title:
// description", the fields joined "; ".
function questionWaitText(fields) {
  const parts = [];
  for (const f of Array.isArray(fields) ? fields : []) {
    const text = [waitText(f?.title), waitText(f?.description)].filter(Boolean).join(": ");
    if (text) parts.push(text);
  }
  return parts.join("; ");
}

// permissionWaitText is a permission's action and resources as its wait text: "action: resource, …".
function permissionWaitText(action, resources) {
  const list = (Array.isArray(resources) ? resources : []).map(waitText).filter(Boolean).join(", ");
  return [waitText(action), list].filter(Boolean).join(": ");
}

// waitEvents are the `obor hook wait` calls of one of OpenCode's five dialog events (docs/research/dialog-waits-by-hook.md):
// form.created starts a question whose text is its fields' titles and descriptions; form.replied and form.cancelled
// end it by the form's id; permission.asked starts a permission whose text is its action and resources;
// permission.replied ends it by the request's id. An event from another location is no call; a subagent's ask is
// kept, named by the child's own session (a child is not dropped as its other events are). null for any other event.
function waitEvents(e, cwd, known) {
  const t = e?.type;
  if (!WAIT_TYPES.has(t)) return null;
  const d = e?.data ?? {};
  const form = d.form ?? {};
  const session = t === "form.created" ? form.sessionID : d.sessionID;
  if (!session) return [];
  const dir = e?.location?.directory;
  if (dir ? path.resolve(dir) !== cwd : !known(session)) return [];
  switch (t) {
    case "form.created":
      return [{ name: "wait", event: waitInput(cwd, session, "start", { id: form.id ?? "", type: "question", text: questionWaitText(form.fields) }) }];
    case "form.replied":
    case "form.cancelled":
      return [{ name: "wait", event: waitInput(cwd, session, "end", { id: d.id ?? "" }) }];
    case "permission.asked":
      return [{ name: "wait", event: waitInput(cwd, session, "start", { id: d.id ?? "", type: "permission", text: permissionWaitText(d.action, d.resources) }) }];
    case "permission.replied":
      return [{ name: "wait", event: waitInput(cwd, session, "end", { id: d.requestID ?? "" }) }];
  }
  return [];
}

// CHILD_ACTIVITY are the events that say a running subagent did something: its entry's active_at.
const CHILD_ACTIVITY = new Set(["session.execution.started", "session.step.ended", "session.tool.called"]);

// sessionHooks is the state of one location's sessions (which are its, the turn a stop's block began) and turns each
// opencode event into the Claude hook calls it means: [{name, event}], appending a root session's step to its token
// file as a side effect. child(id, parent) names a subagent's session and its parent. prompt(id, text) is a user
// prompt's user-prompt-submit call; block(id) records a stop's block, so the session's next stop ends that turn
// (stop_hook_active). transcriptOf(id) is a session's token file (tokensPath); start(id) is a session's session-start
// call.
export function sessionHooks(cwd, transcriptOf) {
  const mine = new Map(); // session → this location's (true) or another's (false)
  const parents = new Map(); // subagent session → its parent: no hook
  const running = new Map(); // subagent session whose turn runs → when it last did something (epoch seconds)
  const refused = new Set(); // root sessions whose task_done was refused once since the last reset
  const stopping = new Set(); // sessions whose stop loop a block began: the next stop ends its turn
  const base = (name, id) => ({ hook_event_name: name, session_id: id, transcript_path: transcriptOf(id), cwd, agent_kind: AGENT_KIND });
  const own = (id) => {
    if (id && !parents.has(id)) mine.set(id, true);
  };
  const isMine = (id) => mine.get(id) === true && !parents.has(id);
  const rootOf = (id) => {
    while (parents.has(id)) id = parents.get(id);
    return id;
  };
  // subagents are the running subagents under root session id, at any depth, as a Stop event's background_tasks.
  const subagents = (id) =>
    [...running].filter(([c]) => rootOf(c) === id).map(([c, at]) => ({ id: c, type: "subagent", status: "running", active_at: at }));

  // step appends a root session's step to its token file: tokens is the prompt side (input + cache read + cache write,
  // the sum obor reads from Claude's transcript) and at the step's time. A failed write leaves the last line: it is no
  // turn to fail.
  function step(id, tk, created) {
    const file = transcriptOf(id);
    if (!file || !tk) return;
    const tokens = (tk.input ?? 0) + (tk.cache?.read ?? 0) + (tk.cache?.write ?? 0);
    try {
      fs.appendFileSync(openSession(file), JSON.stringify({ type: "context", tokens, at: new Date(created || Date.now()).toISOString() }) + "\n");
    } catch {}
  }

  // touch dates a root session's token file to now, its content unchanged, and creates it empty when the session has
  // none yet: obor reads a role agent's done time and a waiting agent's activity from that file's mtime. A turn's end is
  // activity even when its first turn failed before any model step (its last step wrote nothing, or there was none), and
  // so is what a running subagent does.
  function touch(id) {
    const file = transcriptOf(id);
    if (!file) return;
    try {
      openSession(file);
      const now = new Date();
      fs.utimesSync(file, now, now);
    } catch {}
  }

  // event returns the hook calls one event means (setup runs session-start before a session's first).
  function event(e) {
    const waits = waitEvents(e, cwd, (session) => mine.get(session) === true);
    if (waits !== null) return waits;
    const d = e?.data ?? {};
    const id = d.sessionID;
    if (!id) return [];
    if (e.type === "session.created" && d.parentID) {
      parents.set(id, d.parentID);
      refused.delete(rootOf(id));
    }
    if (e.location?.directory) mine.set(id, path.resolve(e.location.directory) === cwd);
    // A turn event closes the wait its own session names, a child's included: a child runs no other hook, and its
    // own turn is the one that ends its wait, never its parent's (P2 d).
    const turn = TURN_ENDS.has(e.type) && mine.get(id) === true ? [{ name: "wait", event: waitInput(cwd, id, "turn") }] : [];
    if (parents.has(id)) {
      const starts = e.type === "session.execution.started";
      if (starts) refused.delete(rootOf(id));
      if (starts || (running.has(id) && CHILD_ACTIVITY.has(e.type))) running.set(id, Math.floor(Date.now() / 1000));
      if (TURN_ENDS.has(e.type)) running.delete(id);
      if (isMine(rootOf(id))) touch(rootOf(id));
    }
    if (!isMine(id)) return turn;
    // A root turn with no subagent running resets the one task_done refusal.
    if (TURN_ENDS.has(e.type) && subagents(id).length === 0) refused.delete(id);
    // A stop loop's state ends with its turn, in one place and on every outcome: only a succeeded turn's stop reports
    // the loop it ends; a failure or an interruption leaves none for the next independent turn.
    const looping = TURN_ENDS.has(e.type) && stopping.delete(id);
    // A turn's end is the session's activity, whatever its outcome.
    if (TURN_ENDS.has(e.type)) touch(id);
    const calls = [];
    switch (e.type) {
      case "session.execution.succeeded":
        calls.push({ name: "stop", event: { ...base("Stop", id), stop_hook_active: looping, background_tasks: subagents(id) } });
        break;
      case "session.execution.failed":
        calls.push({ name: "stop-failure", event: { ...base("StopFailure", id), error: claudeError(d.error), error_details: errorDetails(d.error, e.created) } });
        break;
      case "session.step.ended":
        step(id, d.tokens, e.created);
        break;
    }
    return calls.concat(turn);
  }
  return {
    event,
    own,
    child: (id, parent) => {
      parents.set(id, parent);
      mine.delete(id);
    },
    isMine,
    isChild: (id) => parents.has(id),
    // taskDone returns how many subagents run when root session id's task_done must be refused (0 when it goes through):
    // the first call while any run is refused once, and the next goes through until a new subagent begins or a root
    // turn with none running resets it.
    taskDone: (id) => {
      const n = subagents(id).length;
      if (n === 0 || refused.has(id)) return 0;
      refused.add(id);
      return n;
    },
    start: (id) => ({ name: "session-start", event: { ...base("SessionStart", id), source: "startup" } }),
    prompt: (id, text) => ({ name: "user-prompt-submit", event: { ...base("UserPromptSubmit", id), prompt: text } }),
    block: (id) => stopping.add(id),
  };
}

// MODEL_VAR names the start's model for the plugin (agents/opencode.ModelVar).
const MODEL_VAR = "OBOR_OPENCODE_MODEL";

// modelRef is opencode's Model.Ref for <provider>/<model>[#<variant>]: {providerID, id, variant?}; null for "" or a
// value without a provider and a model.
export function modelRef(value) {
  const [ref, variant] = String(value ?? "").trim().split("#", 2);
  const i = ref.indexOf("/");
  if (i <= 0 || i === ref.length - 1) return null;
  return { providerID: ref.slice(0, i), id: ref.slice(i + 1), ...(variant ? { variant } : {}) };
}

// modelSwitch is the session prompt hook that switches each new root session to value (OBOR_OPENCODE_MODEL), once:
// null when value is empty, and, after one line to warn, when it is malformed or this opencode is not 2.x with
// ctx.session.switchModel. isChild(id) is what the session events know of a child; a session the store names a parent
// of (ctx.session.get, through lookup) is one too. A failed switch warns and leaves the turn to run.
export function modelSwitch(ctx, value, isChild = () => false, warn = (line) => console.error(line), lookup = (a) => ctx.session.get(a)) {
  if (!value) return null;
  const model = modelRef(value);
  if (!model) {
    warn(`obor: ${MODEL_VAR}=${value} is not provider/model[#variant]; the model is opencode's own`);
    return null;
  }
  const version = String(ctx.app?.version ?? "");
  if (version.split(".")[0] !== "2" || typeof ctx.session?.switchModel !== "function") {
    warn(`obor: opencode ${version || "unknown"} has no session.switchModel (2.x); ${MODEL_VAR} is not applied`);
    return null;
  }
  const seen = new Set();
  return async (p) => {
    const id = p?.sessionID;
    if (!id || seen.has(id)) return;
    seen.add(id);
    try {
      if (isChild(id)) return;
      const info = typeof ctx.session.get === "function" ? await lookup({ sessionID: id }) : null;
      if (info?.parentID) return;
      await ctx.session.switchModel({ sessionID: id, model });
    } catch (e) {
      warn(`obor: switching session ${id} to ${value} failed: ${e?.message ?? e}`);
    }
  };
}

// hookEnv is the plugin's env (the agent's, identity included: see the top), plus OBOR_NO_SELF_HOST (the kit's own
// build runs) and a call's own variables (more: session-start's inbox).
function hookEnv(more = {}, env = process.env) {
  return { ...env, OBOR_NO_SELF_HOST: "1", ...more };
}

// runHook runs `bin/obor hook <name>` with the event on stdin (more: variables added to its env), cut after ms:
// {code, signal, stdout, stderr} (code is null when a signal ended the process), or {failed: why}.
function runHook(kit, name, event, cwd, more, ms = HOOK_TIMEOUT_MS) {
  const bin = path.join(kit, "bin", "obor");
  if (!fs.existsSync(bin)) return Promise.resolve({ failed: `no ${bin}; the installed kit is ${KIT_LINK}` });
  return new Promise((resolve) => {
    let stdout = "", stderr = "", done = false;
    const finish = (r) => {
      if (!done) {
        done = true;
        clearTimeout(timer);
        resolve(r);
      }
    };
    const child = spawn("bash", [bin, "hook", name], { cwd, env: hookEnv(more), detached: true });
    const timer = setTimeout(() => {
      try {
        process.kill(-child.pid, "SIGKILL");
      } catch {}
      finish({ failed: `obor hook ${name} timed out after ${ms / 1000} s`, stdout, stderr });
    }, ms);
    child.stdout.on("data", (b) => (stdout += b));
    child.stderr.on("data", (b) => (stderr += b));
    child.on("error", (e) => finish({ failed: String(e) }));
    child.on("close", (code, signal) => finish({ code, signal, stdout, stderr }));
    child.stdin.on("error", () => {});
    child.stdin.end(JSON.stringify(event));
  });
}

// hookDiagnostics warns a hook's non-empty stderr lines, one line each, through the plugin's console.
function hookDiagnostics(r) {
  for (const line of String(r.stderr ?? "").split("\n")) if (line.trim()) console.error(line.trim());
}

// reportHook runs a non-guard hook and resolves to its answer: the stdout it printed, kept when a cut ended it after
// that ("" when it exited nonzero or printed nothing). The lines on its stderr (a refusal or a warning, on exit 0 too)
// are shown as diagnostics, and so is one actionable line when the hook did not run at all.
async function reportHook(kit, name, event, cwd, more) {
  const r = await runHook(kit, name, event, cwd, more);
  hookDiagnostics(r);
  if (r.failed) console.error(`obor: the ${name} hook failed (${r.failed}); obor may not have recorded it — run: make -C ${kit} build`);
  return r.code !== 0 && !r.failed ? "" : (r.stdout ?? "");
}

// setup is the opencode 2.x entry (its runtime context; the published 1.18 types do not describe it): the guard
// (tool hook execute.before), the session context and inbox (session hook context, session-start), the prompt's
// answer and the start's model (session hook prompt) and the session events (event.subscribe).
async function setup(ctx) {
  const model = process.env[MODEL_VAR];
  const resumed = process.env[RESUME_VAR] ?? "";
  const env = { ...process.env };
  const cwd = ctx.location?.directory || process.cwd();
  // obor's own start: the Go hooks find the project (the main checkout, through the git common dir) and stand down
  // outside one, so the plugin does not gate on the directory's tree, which in a lane may lack the uncommitted config.
  if (!inProject(cwd) && !oborStarted(env)) return;
  const kit = kitRoot();
  if (env.HOME) pruneSessions(path.join(env.HOME, ".obor", "opencode"), resumed);
  const sessions = sessionHooks(path.resolve(cwd), (id) => tokensPath(id, env));
  const context = new Map(); // session → its session-start run: the context text
  const inboxes = new Map(); // session → its bound inbox socket

  // inboxOf is the session's inbox record for a hook call (more: variables added to its env): the socket its
  // session-start bound, so every non-guard hook call (session-start, user-prompt-submit, stop, stop-failure) names it.
  const inboxOf = (id) => (inboxes.has(id) ? { [INBOX_VAR]: inboxes.get(id) } : {});

  // started runs session-start once per session (its first event, context or prompt call), before any other hook of it,
  // with the session's inbox bound first and named in its env (none bound: no variable).
  const prompt = typeof ctx.session?.prompt === "function" ? (a) => ctx.session.prompt(a) : null;
  const started = (id) => {
    if (!context.has(id)) {
      const s = sessions.start(id);
      const run = bindInbox(inboxPath(id, env), id, prompt)
        .then((sock) => {
          if (sock) inboxes.set(id, sock);
          return reportHook(kit, s.name, s.event, cwd, sock ? { [INBOX_VAR]: sock } : {});
        })
        .then((s) => s.trim());
      context.set(id, run);
    }
    return context.get(id);
  };

  // lookup is ctx.session.get, once per session (a failed call is forgotten: the next one asks again).
  const infos = new Map();
  const lookup = ({ sessionID }) => {
    if (!infos.has(sessionID)) {
      infos.set(sessionID, Promise.resolve(ctx.session.get({ sessionID })).catch((e) => (infos.delete(sessionID), Promise.reject(e))));
    }
    return infos.get(sessionID);
  };
  // adopt resolves to whether id is the agent's session: this location's and with no parent in the store. A session
  // with a parent is a child, never recorded or bound; one the store cannot answer for now is not the agent's yet.
  const verdicts = new Map();
  const adopt = (id) => {
    if (!id || sessions.isChild(id)) return Promise.resolve(false);
    if (!verdicts.has(id)) {
      verdicts.set(
        id,
        (typeof ctx.session?.get === "function" ? lookup({ sessionID: id }) : Promise.resolve(null)).then(
          (info) => {
            if (info?.parentID) sessions.child(id, info.parentID);
            else sessions.own(id);
            return !info?.parentID;
          },
          (e) => {
            verdicts.delete(id);
            console.error(`obor: session ${id} not read (${e?.message ?? e}); not the agent's yet`);
            return false;
          },
        ),
      );
    }
    return verdicts.get(id).then((root) => root && sessions.isMine(id));
  };

  // names is ctx.tool.list()'s id → namespace (exact: a prefix says nothing) and servers is ctx.mcp.list()'s connected
  // names (connectedServers), the runtime's one word on which namespaces are MCP servers. Both are read once, on the
  // first name the mapping does not know, because the hook names an inner call of execute by id alone. obor's own
  // namespace is always a server's, whatever the list says; a list that cannot be read names no other, and the next
  // call asks it again.
  let names = null;
  let servers = null;
  const isMCPServer = async (id) => {
    if (!names) {
      try {
        names = new Map(((await ctx.tool.list()) ?? []).filter((t) => t?.id && t.options?.namespace).map((t) => [t.id, t.options.namespace]));
      } catch (e) {
        console.error(`obor: OpenCode's tool list not read (${e?.message ?? e}); ${id} goes to the guard as unguarded`);
        return false;
      }
    }
    const ns = names.get(id);
    if (ns === "obor") return true;
    if (ns === undefined) return false;
    if (!servers) {
      try {
        if (typeof ctx.mcp?.list !== "function") throw new Error("the plugin context has no mcp.list");
        const { data } = (await ctx.mcp.list()) ?? {};
        servers = connectedServers(data);
      } catch (e) {
        console.error(`obor: OpenCode's MCP servers not read (${e?.message ?? e}); ${id} goes to the guard as unguarded`);
        return false;
      }
    }
    return servers.has(ns);
  };

  // guard throws obor's line when obor denies one of the call's events: only exit 0 allows. A tool of AGENT_ONLY runs in
  // the agent's own session alone.
  await ctx.tool.hook("execute.before", async (call) => {
    if (AGENT_ONLY.has(call.tool) && !(await adopt(call.sessionID))) {
      if (sessions.isChild(call.sessionID)) throw new Error(`obor: ${call.tool} is not a subagent's to call: the agent that started you reports itself; end with your result as your reply`);
      throw new Error(`obor: session ${call.sessionID} not read, so ${call.tool} is denied: call it again`);
    }
    if (call.tool === "obor_task_done") {
      const n = sessions.taskDone(call.sessionID);
      if (n > 0) throw new Error(taskDoneRefusal(n));
    }
    for (const ev of await toolEvents(call.tool, call.input, cwd, call.sessionID, isMCPServer)) {
      const r = await runHook(kit, "pre-tool-use", ev, cwd);
      // A guard's stderr is a diagnostic on its allow and on a cut; on a denial it is the thrown line, below.
      if (r.code === 0 || r.failed) hookDiagnostics(r);
      if (r.failed) throw new Error(`obor: guard unavailable (${r.failed}); denied — run: make -C ${kit} build`);
      if (r.code === 2) throw new Error(r.stderr.trim() || "obor: denied");
      if (r.code !== 0) {
        const how = r.signal ? `killed by ${r.signal}` : `exit ${r.code}`;
        throw new Error(`obor: guard failed (${how}${r.stderr.trim() ? ": " + r.stderr.trim().split("\n")[0] : ""}); denied — run: make -C ${kit} build`);
      }
    }
  });
  // context: the hook runs per location, so its session is this location's.
  await ctx.session.hook("context", async (c) => {
    if (!(await adopt(c.sessionID))) return;
    const text = await started(c.sessionID);
    if (text && Array.isArray(c.system)) c.system.push({ type: "text", text });
  });
  // prompt: the user-prompt-submit answer on the prompt's text, and the start's model before a new root session's
  // first turn (OBOR_OPENCODE_MODEL).
  const switchModel = modelSwitch(ctx, model, sessions.isChild, undefined, lookup);
  await ctx.session.hook("prompt", async (p) => {
    if (switchModel) await switchModel(p);
    const id = p?.sessionID;
    if (!id || p.metadata?.obor === "stop") return; // a stop's reason: no second reminder
    if (!(await adopt(id))) return;
    await started(id);
    const text = typeof p.prompt?.text === "string" ? p.prompt.text : "";
    const ask = sessions.prompt(id, text);
    const more = promptContext(await reportHook(kit, ask.name, ask.event, cwd, inboxOf(id)));
    if (more && typeof p.prompt?.text === "string") p.prompt.text += "\n\n" + more;
  });

  // stopAnswer acts on a stop's answer (its stdout): a block's reason becomes the session's next prompt, marked as
  // obor's own, and the stop that ends that turn then carries stop_hook_active. No prompt call, or a failed one: the
  // turn ends.
  const stopAnswer = async (id, answer) => {
    const reason = stopBlock(answer);
    if (!reason || typeof ctx.session?.prompt !== "function") return;
    try {
      await ctx.session.prompt({ sessionID: id, text: reason, metadata: { obor: "stop" } });
      sessions.block(id);
    } catch (e) {
      console.error(`obor: the stop's line for session ${id} did not go: ${e?.message ?? e}`);
    }
  };

  // A resumed session (the start's OBOR_OPENCODE_RESUME) is bound and started now: no event names it until its first turn, and
  // its lines must reach it before that. It goes through the same check as any session. A failure leaves the first
  // turn's hooks to start it.
  if (resumed) adopt(resumed).then((root) => root && started(resumed)).catch(() => {});

  // The session events, one at a time in their order; an opencode without event.subscribe keeps its tool, context and
  // prompt hooks.
  if (typeof ctx.event?.subscribe !== "function") return;
  (async () => {
    for await (const e of ctx.event.subscribe({ types: EVENT_TYPES })) {
      const calls = sessions.event(e);
      if (calls.length === 0) continue;
      const id = e.data?.sessionID;
      // A wait call reports the session it names, a subagent's own too, and needs no session-start or adopted root.
      if (calls.some((c) => c.name !== "wait")) {
        if (!(await adopt(id))) continue;
        await started(id);
      }
      for (const c of calls) {
        if (c.name === "wait") {
          await reportHook(kit, c.name, c.event, cwd);
          continue;
        }
        const a = await reportHook(kit, c.name, c.event, cwd, inboxOf(id));
        if (c.name === "stop") await stopAnswer(c.event.session_id, a);
      }
    }
  })().catch(() => {});
}

export default {
  id: "obor.opencode",
  setup,
};
