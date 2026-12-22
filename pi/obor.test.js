// node --test pi/obor.test.js: the pi extension's tool map and its hooks against a stub kit. The tests that wait on
// the extension's hook bound start when this file loads and run beside the others.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { create, errorType, inboxLines, inboxPath, kitRoot, mcpServer, piPackage, projectServers, resetOf, runningVersion, toolEvent, versionWarning, waitEvent } from "./obor.js";

const cwd = "/w/lane";
const ev = (tool_name, tool_input) => ({ hook_event_name: "PreToolUse", session_id: "s1", cwd, agent_kind: "pi", tool_name, tool_input });
const registered = ["obor", "docs-x", "docs"];

const rows = [
  ["bash is Bash with its command", "bash", { command: "git commit -m x", timeout: 5 }, ev("Bash", { command: "git commit -m x" })],
  ["bash with no command: an empty command, which the guard denies", "bash", {}, ev("Bash", { command: "" })],
  ["write is Write with file_path from path, resolved against the cwd", "write", { path: "b/c.go", content: "x" }, ev("Write", { file_path: "/w/lane/b/c.go" })],
  ["write with an absolute path", "write", { path: "/w/lane/x.md", content: "" }, ev("Write", { file_path: "/w/lane/x.md" })],
  ["write naming no file: an empty file_path, which the guard denies", "write", { content: "x" }, ev("Write", { file_path: "" })],
  ["edit is Edit with file_path from path", "edit", { path: "a.go", edits: [] }, ev("Edit", { file_path: "/w/lane/a.go" })],
  ["write with ~/ resolves from the home directory, as pi does", "write", { path: "~/.zshrc", content: "" }, ev("Write", { file_path: path.join(os.homedir(), ".zshrc") })],
  ["write with @/ keeps the @ under the cwd, as pi does", "write", { path: "@/etc/x.md", content: "" }, ev("Write", { file_path: "/w/lane/@/etc/x.md" })],
  ["write with @ relative keeps the @ in the name", "write", { path: "@src/a.go", content: "" }, ev("Write", { file_path: "/w/lane/@src/a.go" })],
  ["write with a file:// URL reads the URL", "write", { path: "file:///w/other/a.md", content: "" }, ev("Write", { file_path: "/w/other/a.md" })],
  ["write with a non-breaking space keeps it, as pi does", "write", { path: "docs/a\u00A0b.md", content: "" }, ev("Write", { file_path: "/w/lane/docs/a\u00A0b.md" })],
  ["edit with @~/ keeps the @, so ~ is not the first character", "edit", { path: "@~/x.go", edits: [] }, ev("Edit", { file_path: "/w/lane/@~/x.go" })],
  ["read is Read with file_path from path, resolved as pi resolves it", "read", { path: "@~/a.go" }, ev("Read", { file_path: "/w/lane/@~/a.go" })],
  ["grep is unguarded: it downloads rg when missing", "grep", { pattern: "x" }, ev("unguarded", { tool: "grep", why: "obor has no rule for pi tool grep: update obor" })],
  ["find is unguarded: it downloads fd when missing", "find", { pattern: "*.go" }, ev("unguarded", { tool: "find", why: "obor has no rule for pi tool find: update obor" })],
  ["ls is read-only: no event", "ls", { path: "." }, null],
  ["codemode is allowed: its inner calls reach tool_call", "codemode", { code: "x" }, null],
  ["tool_search is allowed", "tool_search", { query: "x" }, null],
  ["obor's MCP tool is the mcp event naming obor", "mcp__obor__job_next", {}, ev("mcp", { mcp_server: "obor" })],
  ["a registered server with - is matched by its spelling, the registered name sent", "mcp__docs_x__search", { q: 1 }, ev("mcp", { mcp_server: "docs-x" })],
  ["the longest registered spelling wins (docs_x over docs)", "mcp__docs_x__a__b", {}, ev("mcp", { mcp_server: "docs-x" })],
  ["a server not registered (the user's own) is the name's part up to the next __", "mcp__user__tool", {}, ev("mcp", { mcp_server: "user" })],
  ["an MCP name with no server part names none", "mcp__", {}, ev("mcp", { mcp_server: "" })],
  ["any other tool is unguarded, naming it", "web_search", { query: "x" }, ev("unguarded", { tool: "web_search", why: "obor has no rule for pi tool web_search: update obor" })],
];
for (const [name, tool, input, want] of rows) {
  test(`toolEvent: ${name}`, () => assert.deepEqual(toolEvent(tool, input, cwd, "s1", registered), want));
}

test("mcpServer: matches against the registered names, not the prefix", () => {
  assert.equal(mcpServer("mcp__a_b__t", ["a-b"]), "a-b");
  assert.equal(mcpServer("mcp__a_b__t", []), "a_b");
});

test("kitRoot: the installed kit's link while it resolves to this file's tree, else this file's dir", (t) => {
  const resolved = path.dirname(path.dirname(fs.realpathSync(new URL("./obor.js", import.meta.url))));
  const home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "obor-pi-home-")));
  t.after(() => fs.rmSync(home, { recursive: true, force: true }));
  assert.equal(kitRoot({ HOME: home }), resolved, "no link: a dev checkout's own dir");
  fs.mkdirSync(path.join(home, ".obor"));
  fs.symlinkSync(resolved, path.join(home, ".obor", "kit"));
  assert.equal(kitRoot({ HOME: home }), path.join(home, ".obor", "kit"), "a link to this file's tree: the link's path");
});

test("versionWarning: the verified pi is silent, any other names both", () => {
  assert.equal(versionWarning("1.11.0", "1.11.0"), "");
  assert.equal(versionWarning("", "1.11.0"), "");
  assert.equal(versionWarning("1.11.0", ""), "");
  assert.match(versionWarning("1.12.0", "1.11.0"), /this pi is 1\.12\.0; the extension was verified on 1\.11\.0/);
});

test("piPackage: pi's package above the launcher's entry, or a managed install's current release, and its version", (t) => {
  const base = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "obor-pi-pkg-")));
  t.after(() => fs.rmSync(base, { recursive: true, force: true }));
  const pkg = path.join(base, "node_modules", "@earendil-works", "pi-coding-agent");
  fs.mkdirSync(path.join(pkg, "dist", "bundle"), { recursive: true });
  fs.writeFileSync(path.join(pkg, "package.json"), JSON.stringify({ name: "@earendil-works/pi-coding-agent", version: "1.6.2" }));
  const entry = path.join(pkg, "dist", "bundle", "cli.js");
  fs.writeFileSync(entry, "");
  assert.equal(piPackage(entry, {}), pkg);
  assert.equal(runningVersion(entry, {}), "1.6.2");
  assert.equal(piPackage(path.join(base, "nothing"), {}), "");
  // argv[1] is the launcher's symlink (<install>/node_modules/.bin/pi), which pi's argv does not resolve: piPackage does
  const link = path.join(base, "bin", "pi");
  fs.mkdirSync(path.dirname(link), { recursive: true });
  fs.symlinkSync(entry, link);
  assert.equal(piPackage(link, {}), pkg);
  // a managed install: the launcher in <agent>/bin, its release under <agent>/install/releases/<current-version>
  const install = path.join(base, "agent", "install");
  const rel = path.join(install, "releases", "1.6.2", "node_modules", "@earendil-works", "pi-coding-agent");
  fs.mkdirSync(rel, { recursive: true });
  fs.writeFileSync(path.join(rel, "package.json"), JSON.stringify({ name: "@earendil-works/pi-coding-agent", version: "1.6.2" }));
  fs.writeFileSync(path.join(install, "current-version"), "1.6.2\n");
  const launcher = path.join(base, "agent", "bin", "pi");
  fs.mkdirSync(path.dirname(launcher), { recursive: true });
  fs.writeFileSync(launcher, "");
  assert.equal(piPackage(launcher, {}), rel);
});

// rig is the extension against a stub kit: <base>/kit/bin/obor logs each call ("<hook> <event json>") and answers per
// its mode (allow, deny, exit1, panic: an allow with a diagnostic line, block, answer, slow: an answer then six
// seconds, late: an answer then past the hook's bound, stderr: an answer and a diagnostic line, slowwait: a wait
// start sleeps a second before logging, hang: no answer, past the bound); project writes .obor/config.json (and mcp,
// the project's .agents/mcp_config.json); noBin leaves bin/obor
// out. verified writes <kit>/pi/verified-version (the pi the extension was verified on) and piVersion answers the
// running pi's version (unset: the real lookup, which finds no pi above a test's argv). env sets the start's vars:
// obor's identity vars are empty unless it names them, whatever the runner's own env
// holds. The fake pi records its handlers and MCP registrations, and fakes sendMessage's paths in pi 1.7.0
// (agent-session.js sendCustomMessage): with triggerTurn false a message is an entry at once unless pi runs
// (state.streaming), when it waits in pending until flush() (a turn's end, the run's end, a run that fails to start);
// with triggerTurn true it is a wake (wakes; a steer while streaming). state.refuse makes sendMessage throw. ctx(…) is
// a handler context of session s1 (or id) whose branch is entries; ctx.isIdle is pi's: neither streaming nor
// compacting. HOME is the rig's, so an inbox socket binds under it, never the runner's own ~/.obor; inbox() is each
// hook call's OBOR_PI_INBOX ("" unset).
function rig(t, { mode = "allow", project = true, mcp, noBin = false, env = {}, refuse = [], verified, piVersion } = {}) {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "obor-pi-"));
  t.after(() => fs.rmSync(base, { recursive: true, force: true }));
  const kit = path.join(base, "kit");
  const log = path.join(base, "log");
  if (!noBin) {
    fs.mkdirSync(path.join(kit, "bin"), { recursive: true });
    fs.writeFileSync(
      path.join(kit, "bin", "obor"),
      `#!/bin/bash
event=$(cat)
case "${mode}:$2" in slowwait:wait) case "$event" in *'"event":"start"'*) sleep 1 ;; esac ;; esac
echo "$2 OBOR_NO_SELF_HOST=$OBOR_NO_SELF_HOST $event" >> ${log}
echo "\${OBOR_PI_INBOX-}" >> ${base}/inbox
case "${mode}:$2" in
  deny:pre-tool-use) echo "obor: denied by the stub" >&2; exit 2 ;;
  exit1:pre-tool-use) echo "obor: the stub crashed" >&2; exit 1 ;;
  panic:pre-tool-use) echo "obor: recovered panic: boom" >&2 ;;
  block:stop) case "$event" in *'"stop_hook_active":true'*) ;; *) echo '{"decision":"block","reason":"obor (worker L-01): not done yet"}' ;; esac ;;
  answer:user-prompt-submit) echo '{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"obor: the lead has lines"}}' ;;
  slow:session-start) echo "obor: role worker, lane L-01"; sleep 6 ;;
  slow:stop) case "$event" in *'"stop_hook_active":true'*) sleep 6 ;; *) echo '{"decision":"block","reason":"obor (worker L-01): not done yet"}'; sleep 6 ;; esac ;;
  late:session-start) echo "obor: role worker, lane L-01"; sleep 30 ;;
  stderr:session-start) echo "obor: role worker, lane L-01"; echo "obor: session s1 not recorded (stub)" >&2 ;;
  hang:*) sleep 30 ;;
  *:session-start) echo "obor: role worker, lane L-01" ;;
esac
`,
    );
  }
  const dir = path.join(base, "lane");
  fs.mkdirSync(path.join(dir, ".obor"), { recursive: true });
  if (project) fs.writeFileSync(path.join(dir, ".obor", "config.json"), "{}");
  if (mcp) {
    fs.mkdirSync(path.join(dir, ".agents"));
    fs.writeFileSync(path.join(dir, ".agents", "mcp_config.json"), JSON.stringify({ mcpServers: mcp }));
  }
  if (verified !== undefined) {
    fs.mkdirSync(path.join(kit, "pi"), { recursive: true });
    fs.writeFileSync(path.join(kit, "pi", "verified-version"), verified + "\n");
  }
  const handlers = {};
  const servers = [];
  const notes = [];
  const state = { streaming: false, compacting: false, refuse: false };
  const entries = []; // custom messages appended to the session
  const pending = []; // custom messages pi holds while it runs
  const wakes = []; // [message, options] of each triggerTurn send
  const pi = {
    on: (name, fn) => (handlers[name] = fn),
    registerMcpServer: (name, config) => {
      if (refuse.includes(name)) throw new Error("invalid config");
      servers.push([name, config]);
    },
    sendMessage: (message, options) => {
      if (state.refuse) throw new Error("pi refused");
      if (options?.triggerTurn) return void wakes.push([message, options]);
      (state.streaming ? pending : entries).push(message);
    },
  };
  const flush = () => entries.push(...pending.splice(0));
  create(pi, {
    cwd: dir,
    kit,
    env: { ...process.env, OBOR_ROLE: "", OBOR_LANE: "", OBOR_PANE: "", HOME: base, ...env },
    ...(piVersion ? { piVersion } : {}),
  });
  const ctx = ({ id = "s1", entries = [] } = {}) => ({
    cwd: dir,
    ui: { notify: (line, level) => notes.push([level, line]) },
    isIdle: () => !state.streaming && !state.compacting,
    sessionManager: { getSessionId: () => id, getSessionFile: () => `/sessions/x_${id}.jsonl`, getBranch: () => entries },
  });
  const calls = () => (fs.existsSync(log) ? fs.readFileSync(log, "utf8").trim().split("\n") : []);
  const events = (hook) => calls().filter((l) => l.startsWith(hook + " ")).map((l) => JSON.parse(l.replace(/^\S+ \S+ /, "")));
  const inbox = () => (fs.existsSync(path.join(base, "inbox")) ? fs.readFileSync(path.join(base, "inbox"), "utf8").trim().split("\n") : []);
  const sock = (sid) => inboxPath(sid, { HOME: base });
  const lines = () => entries.map((m) => m.content);
  return { handlers, servers, notes, state, entries, pending, wakes, flush, lines, ctx, calls, events, inbox, sock, dir, kit, base };
}

const assistant = (stopReason, more = {}) => ({ type: "message", message: { role: "assistant", stopReason, ...more } });

test("load: obor's MCP server (the kit's bin/obor mcp, direct) and every hook are registered", (t) => {
  const { handlers, servers, kit } = rig(t);
  assert.deepEqual(servers, [["obor", { command: path.join(kit, "bin", "obor"), args: ["mcp"], env: { OBOR_NO_SELF_HOST: "1" }, exposure: "direct" }]]);
  assert.deepEqual(Object.keys(handlers).sort(), [
    "after_provider_response",
    "agent_before_settle",
    "agent_settled",
    "before_agent_start",
    "input",
    "session_compact",
    "session_compact_failed",
    "session_shutdown",
    "session_start",
    "tool_call",
    "ui_prompt_end",
    "ui_prompt_start",
  ]);
});

test("load: the project's .agents/mcp_config.json servers are registered too, its obor entry and a disabled one left out", (t) => {
  const mcp = {
    obor: { command: "obor", args: ["mcp"] },
    "docs-x": { command: "docs-mcp", args: ["--stdio"], env: { K: "v" } },
    web: { serverUrl: "https://example.com/mcp", headers: { A: "b" } },
    off: { command: "off", disabled: true },
    broken: { args: ["x"] },
  };
  const { servers, handlers, ctx, notes } = rig(t, { mcp });
  assert.deepEqual(
    servers.map(([n]) => n),
    ["obor", "docs-x", "web"],
  );
  assert.deepEqual(servers[1][1], { exposure: "direct", command: "docs-mcp", args: ["--stdio"], env: { K: "v" } });
  assert.deepEqual(servers[2][1], { exposure: "direct", url: "https://example.com/mcp", headers: { A: "b" } });
  // The entry with neither a command nor a url warns, at the first handler that has pi's UI.
  return handlers.session_start({}, ctx()).then(() => assert.match(notes.map((n) => n[1]).join("\n"), /server broken has no command or url/));
});

test("projectServers: a missing file names none and warns nothing", (t) => {
  const warned = [];
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "obor-pi-"));
  t.after(() => fs.rmSync(base, { recursive: true, force: true }));
  assert.deepEqual(projectServers(base, (l) => warned.push(l)), []);
  assert.deepEqual(warned, []);
});

test("guard: a project server's tool reaches the guard as mcp naming the registered server", async (t) => {
  const { handlers, ctx, events, dir } = rig(t, { mcp: { "docs-x": { command: "d" } } });
  assert.equal(await handlers.tool_call({ toolName: "mcp__docs_x__search", input: { q: "x" } }, ctx()), undefined);
  assert.deepEqual(events("pre-tool-use"), [{ hook_event_name: "PreToolUse", session_id: "s1", cwd: dir, agent_kind: "pi", tool_name: "mcp", tool_input: { mcp_server: "docs-x" } }]);
});

test("guard: an allowed call runs pre-tool-use with the Claude event and answers nothing; ls runs no hook", async (t) => {
  const { handlers, ctx, calls, events, dir } = rig(t);
  fs.writeFileSync(path.join(dir, "a.go"), "package a\n");
  assert.equal(await handlers.tool_call({ toolName: "edit", input: { path: "a.go" } }, ctx()), undefined);
  assert.equal(await handlers.tool_call({ toolName: "ls", input: { path: "." } }, ctx()), undefined);
  assert.equal(calls().length, 1, calls().join("\n"));
  assert.match(calls()[0], /^pre-tool-use OBOR_NO_SELF_HOST=1 /);
  assert.deepEqual(events("pre-tool-use"), [{ hook_event_name: "PreToolUse", session_id: "s1", cwd: dir, agent_kind: "pi", tool_name: "Edit", tool_input: { file_path: dir + "/a.go" } }]);
});

test("guard: a read runs pre-tool-use and keeps its path on an allow; a deny blocks it", async (t) => {
  const allow = rig(t);
  const input = { path: "a.go" };
  assert.equal(await allow.handlers.tool_call({ toolName: "read", input }, allow.ctx()), undefined);
  assert.deepEqual(allow.events("pre-tool-use").map((e) => [e.tool_name, e.tool_input]), [["Read", { file_path: allow.dir + "/a.go" }]]);
  assert.deepEqual(input, { path: "a.go" });
  const denied = rig(t, { mode: "deny" });
  assert.equal((await denied.handlers.tool_call({ toolName: "read", input: { path: "a.go" } }, denied.ctx())).block, true);
});

test("guard: an allow writes the checked path back into the call, so pi writes that file; a deny leaves it", async (t) => {
  const allow = rig(t);
  const input = { path: "@src/a.go", content: "x" };
  assert.equal(fs.existsSync(path.join(allow.dir, "@src/a.go")), false, "precondition: the write target is a new file");
  assert.equal(await allow.handlers.tool_call({ toolName: "write", input }, allow.ctx()), undefined);
  assert.equal(input.path, path.join(allow.dir, "@src/a.go"));
  const deny = rig(t, { mode: "deny" });
  const denied = { path: "~/x.go", edits: [] };
  assert.equal((await deny.handlers.tool_call({ toolName: "edit", input: denied }, deny.ctx())).block, true);
  assert.equal(denied.path, "~/x.go");
});

test("guard: an Edit of an existing file is allowed and writes its checked path back", async (t) => {
  const { handlers, ctx, dir } = rig(t);
  const file = path.join(dir, "a.go");
  fs.writeFileSync(file, "package a\n");
  const input = { path: "a.go", edits: [] };
  assert.equal(fs.lstatSync(file).isFile(), true, "precondition: the checked path exists");
  assert.equal(await handlers.tool_call({ toolName: "edit", input }, ctx()), undefined);
  assert.equal(input.path, file);
});

test("guard: an Edit whose checked path is absent is denied when a variant exists, and input.path is unchanged", async (t) => {
  const { handlers, ctx, events, dir } = rig(t);
  const variant = path.join(dir, "a b.md");
  fs.writeFileSync(variant, "x");
  const input = { path: "a\u00A0b.md", edits: [] };
  assert.equal(fs.existsSync(path.join(dir, input.path)), false, "precondition: the checked spelling is absent");
  assert.equal(fs.existsSync(variant), true, "precondition: pi's variant spelling exists");
  const r = await handlers.tool_call({ toolName: "edit", input }, ctx());
  assert.deepEqual(r, {
    block: true,
    reason: `obor: denied: the path checked (${dir}/a\u00A0b.md) does not exist; pi's edit would try other spellings of the name, so give the exact name`,
  });
  assert.equal(input.path, "a\u00A0b.md");
  assert.equal(events("pre-tool-use")[0].tool_input.file_path, `${dir}/a\u00A0b.md`);
});

// pi normalizes the path written back a second time, so the checked path must be its own fixed point.
test("guard: a file:// URL whose path holds a Unicode space is allowed and written back as checked", async (t) => {
  const { handlers, ctx, events, dir } = rig(t);
  const input = { path: "file://" + dir + "/a%C2%A0b.txt", content: "x" };
  assert.equal(await handlers.tool_call({ toolName: "write", input }, ctx()), undefined);
  assert.equal(input.path, `${dir}/a\u00A0b.txt`);
  assert.equal(events("pre-tool-use")[0].tool_input.file_path, `${dir}/a\u00A0b.txt`);
});

test("guard: exit 2 blocks with obor's line as the reason", async (t) => {
  const { handlers, ctx, events } = rig(t, { mode: "deny" });
  assert.deepEqual(await handlers.tool_call({ toolName: "bash", input: { command: "git push" } }, ctx()), { block: true, reason: "obor: denied by the stub" });
  assert.equal(events("pre-tool-use")[0].tool_input.command, "git push");
});

// An allow's stderr is a diagnostic (a recovered panic's line), shown in pi's UI; the call still goes through.
test("guard: an allow's stderr warns and blocks nothing", async (t) => {
  const { handlers, ctx, notes } = rig(t, { mode: "panic" });
  assert.equal(await handlers.tool_call({ toolName: "bash", input: { command: "ls" } }, ctx()), undefined);
  assert.deepEqual(notes, [["warning", "obor: recovered panic: boom"]]);
});

test("guard: a transport failure blocks (no bin/obor, or any exit but 0 and 2)", async (t) => {
  const missing = rig(t, { noBin: true });
  const r = await missing.handlers.tool_call({ toolName: "bash", input: { command: "ls" } }, missing.ctx());
  assert.equal(r.block, true);
  assert.match(r.reason, /^obor: guard unavailable \(no .*\/bin\/obor; the installed kit is ~\/\.obor\/kit\); denied — run: make -C /);
  const crashed = rig(t, { mode: "exit1" });
  const r2 = await crashed.handlers.tool_call({ toolName: "write", input: { path: "x" } }, crashed.ctx());
  assert.equal(r2.block, true);
  assert.match(r2.reason, /^obor: guard failed \(exit 1: obor: the stub crashed\); denied/);
  assert.equal(crashed.events("pre-tool-use").length, 1);
});

test("waitEvent: the probe's captured pi dialog events map to obor hook wait's start and end input", () => {
  const dir = fileURLToPath(new URL("../tests/conformance/testdata/waits", import.meta.url));
  const files = fs.readdirSync(dir).filter((f) => /^pi-.*-events\.jsonl$/.test(f)).sort();
  assert.ok(files.length > 0, "precondition: the probe's pi captures exist");
  let starts = 0, ends = 0;
  for (const file of files) {
    for (const line of fs.readFileSync(path.join(dir, file), "utf8").split("\n")) {
      if (!line.trim()) continue;
      const rec = JSON.parse(line);
      const got = waitEvent(rec.name, rec.data, cwd, "s1");
      if (rec.name === "ui_prompt_start") {
        starts++;
        assert.deepEqual(got, { cwd, session_id: "s1", event: "start", id: "", type: "question", text: `${rec.data.kind}: ${rec.data.title}` }, file);
      } else if (rec.name === "ui_prompt_end") {
        ends++;
        assert.deepEqual(got, { cwd, session_id: "s1", event: "end", id: "", type: "", text: "" }, file);
      } else {
        assert.equal(got, null, `${file}: ${rec.name} is not a wait event`);
      }
    }
  }
  assert.ok(starts >= 3 && ends >= 3, `the captures have the starts and ends: ${starts} starts, ${ends} ends`);
  assert.deepEqual(waitEvent("ui_prompt_start", { kind: "custom" }, cwd, "s1"), { cwd, session_id: "s1", event: "start", id: "", type: "question", text: "custom" });
  assert.deepEqual(waitEvent("ui_prompt_start", { title: "Paint the wall?" }, cwd, "s1"), { cwd, session_id: "s1", event: "start", id: "", type: "question", text: "Paint the wall?" });
});

test("ui_prompt_start/end: a dialog's start and end post obor hook wait's input in event order", async (t) => {
  const { handlers, ctx, events, dir } = rig(t, { mode: "slowwait" });
  const start = { type: "ui_prompt_start", reason: "ui_prompt", kind: "select", title: "Which colour do you prefer?" };
  const end = { type: "ui_prompt_end", reason: "ui_prompt", kind: "select", title: "Which colour do you prefer?" };
  await Promise.all([handlers.ui_prompt_start(start, ctx()), handlers.ui_prompt_end(end, ctx())]);
  assert.deepEqual(events("wait"), [
    { cwd: dir, session_id: "s1", event: "start", id: "", type: "question", text: "select: Which colour do you prefer?" },
    { cwd: dir, session_id: "s1", event: "end", id: "", type: "", text: "" },
  ]);
});

test("ui_prompt_start: a wait hook that did not run warns once and answers nothing", async (t) => {
  const { handlers, ctx, notes } = rig(t, { noBin: true });
  assert.equal(await handlers.ui_prompt_start({ type: "ui_prompt_start", kind: "select", title: "Which?" }, ctx()), undefined);
  assert.deepEqual(notes.map((n) => n[0]), ["warning"]);
  assert.match(notes[0][1], /^obor: the wait hook failed \(no .*\/bin\/obor; the installed kit is ~\/\.obor\/kit\); obor may not have recorded it — run: make -C .* build$/);
});

test("session_start: session-start with the session id, its file as transcript_path and agent_kind pi; a fresh start is startup", async (t) => {
  const { handlers, ctx, events, dir } = rig(t, { env: { OBOR_PI_RESUME: undefined } });
  await handlers.session_start({ reason: "startup" }, ctx());
  assert.deepEqual(events("session-start"), [{ hook_event_name: "SessionStart", session_id: "s1", transcript_path: "/sessions/x_s1.jsonl", cwd: dir, agent_kind: "pi", source: "startup" }]);
});

test("session_start: OBOR_PI_RESUME naming the session tells a resume, though pi's reason says startup", async (t) => {
  const { handlers, ctx, events } = rig(t, { env: { OBOR_PI_RESUME: "s1" } });
  await handlers.session_start({ reason: "startup" }, ctx());
  await handlers.session_start({ reason: "new" }, ctx({ id: "s2" }));
  assert.deepEqual(
    events("session-start").map((e) => [e.session_id, e.source]),
    [
      ["s1", "resume"],
      ["s2", "startup"],
    ],
  );
});

test("session_start: a pi other than the verified one warns once; the verified one warns nothing", async (t) => {
  const other = rig(t, { verified: "1.11.0", piVersion: () => "1.12.0" });
  await other.handlers.session_start({}, other.ctx());
  const versions = () => other.notes.map((n) => n[1]).filter((line) => /verified on 1\.11\.0/.test(line));
  assert.equal(versions().length, 1, "one warning at the session's start");
  assert.equal(other.notes[0][0], "warning");
  assert.match(versions()[0], /this pi is 1\.12\.0; the extension was verified on 1\.11\.0/);
  await other.handlers.session_start({}, other.ctx({ id: "s2" }));
  assert.equal(versions().length, 1, "one warning per process, not per session");

  const verified = rig(t, { verified: "1.11.0", piVersion: () => "1.11.0" });
  await verified.handlers.session_start({}, verified.ctx());
  assert.deepEqual(verified.notes, []);
});

// post writes lines to an inbox socket and waits for the server to close the connection.
const post = (file, lines) =>
  new Promise((resolve, reject) => {
    const c = net.connect(file, () => c.end(lines.join("\n") + "\n"));
    c.on("error", reject);
    c.on("data", () => {});
    c.on("close", resolve);
  });
const line = (text) => JSON.stringify({ type: "user", text });

test("inboxPath: a session's socket under ~/.obor/pi; none without HOME or over a unix socket's 103 bytes", () => {
  assert.equal(inboxPath("s1", { HOME: "/h" }), "/h/.obor/pi/s1.sock");
  assert.equal(inboxPath("s1", {}), "", "no HOME");
  const home = "/" + "h".repeat(103 - "/.obor/pi/s1.sock".length - 1);
  assert.equal(Buffer.byteLength(inboxPath("s1", { HOME: home })), 103, "precondition: 103 bytes bind");
  assert.equal(inboxPath("s1", { HOME: home + "x" }), "", "104 bytes: none");
});

test("inboxLines: one text per user line; a line that does not parse or names no text is none", () => {
  assert.deepEqual(inboxLines(line("[obor other] one") + "\n" + line("two\nrows") + "\n"), ["[obor other] one", "two\nrows"]);
  assert.deepEqual(inboxLines('not json\n{"type":"auth","token":"x"}\n{"type":"user"}\n{"type":"user","text":""}\n'), []);
});

const WAKE = { customType: "obor-wake", content: "[obor inbox] obor lines arrived above: read them and act on them.", display: false };
const entry = (text) => ({ customType: "obor-line", content: text, display: true });
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// The session-start hook of each session runs with its own socket in OBOR_PI_INBOX (bound before the hook, so the
// record names a live socket); each line posted there is handed to pi once as a custom message with triggerTurn false,
// which an idle pi appends at once, and one wake (triggerTurn true) per post starts the turn.
test("inbox: a socket bound per session and named in its session-start's env; an idle session's lines are entries at once and one wake starts its turn", async (t) => {
  const { handlers, ctx, inbox, sock, entries, wakes } = rig(t);
  await handlers.session_start({}, ctx());
  await handlers.session_start({}, ctx({ id: "s2" }));
  assert.deepEqual(inbox(), [sock("s1"), sock("s2")], "one session-start per session, each with its own socket");
  for (const id of ["s1", "s2"]) assert.ok(fs.statSync(sock(id)).isSocket(), `${id}'s socket is bound`);
  assert.deepEqual([entries, wakes], [[], []], "precondition: nothing handed before a post");
  await post(sock("s1"), [line("[obor other] hi"), "garbage", line("[obor] needs-you T-1")]);
  assert.deepEqual(entries, [entry("[obor other] hi"), entry("[obor] needs-you T-1")], "each line an entry once, in order; one that does not parse is none");
  assert.deepEqual(wakes, [[WAKE, { triggerTurn: true }]], "one wake for the post, not one per line");
});

// Every hook call of the session names its inbox, not only session-start's: obor records a record its SessionStart
// hook lost (a start it did not reach) at the session's next hook, so its lines go to the inbox and not its hooks.
test("inbox: a session's stop and prompt hooks name its socket too", async (t) => {
  const { handlers, ctx, inbox, sock } = rig(t);
  await handlers.session_start({}, ctx());
  await handlers.agent_before_settle({ entries: [] }, ctx()); // stop
  await handlers.before_agent_start({ messageType: "user", prompt: "go" }, ctx()); // user-prompt-submit
  assert.deepEqual(inbox(), [sock("s1"), sock("s1"), sock("s1")], "session-start, stop and prompt each name the socket");
});

// A busy pi holds the lines in its own queue and appends them at its turn's end; a run whose turn made no tool call
// ends without another model call, so the lines owe one wake, sent at agent_settled (pi is idle there), once.
test("inbox: a busy session's lines wait in pi's queue until its turn ends; no wake while busy, one at agent_settled", async (t) => {
  const { handlers, ctx, sock, state, entries, pending, wakes, flush, lines } = rig(t);
  await handlers.session_start({}, ctx());
  state.streaming = true;
  await post(sock("s1"), [line("one")]);
  await post(sock("s1"), [line("two")]);
  assert.deepEqual(entries, [], "nothing appended while pi runs");
  assert.deepEqual(pending.map((m) => m.content), ["one", "two"], "pi holds each line once");
  assert.deepEqual(wakes, [], "no wake while busy");
  flush(); // the turn's tool results are in (or the run ended)
  assert.deepEqual(lines(), ["one", "two"]);
  await handlers.agent_before_settle({ entries: [] }, ctx());
  assert.deepEqual(wakes, [], "no wake before the run settles");
  state.streaming = false;
  await handlers.agent_settled({ aborted: false }, ctx());
  assert.deepEqual(wakes, [[WAKE, { triggerTurn: true }]], "one wake at agent_settled for both posts");
  await handlers.agent_settled({ aborted: false }, ctx());
  assert.equal(wakes.length, 1, "a settle with no new lines wakes nothing");
});

// A run that fails to start (_startRun's catch: no model, a compaction that failed) flushes the lines pi held; it
// emits no agent_settled, so the owed wake goes with the next post into the idle session, still one.
test("inbox: a run that fails to start keeps its held lines (pi flushes them); the owed wake goes once pi is idle", async (t) => {
  const { handlers, ctx, sock, state, wakes, flush, lines } = rig(t);
  await handlers.session_start({}, ctx());
  state.streaming = true; // a run is starting
  await post(sock("s1"), [line("held")]);
  assert.deepEqual(lines(), [], "precondition: pi holds it");
  flush(); // the run's prepare threw
  state.streaming = false;
  assert.deepEqual(lines(), ["held"], "the line is an entry");
  assert.deepEqual(wakes, [], "no wake was sent while busy");
  await post(sock("s1"), [line("next")]);
  assert.deepEqual(lines(), ["held", "next"]);
  assert.deepEqual(wakes, [[WAKE, { triggerTurn: true }]], "one wake for both");
});

// pi appends a line at once while it compacts outside a run (it is not streaming), but it is not idle: the wake goes
// on the tick after the compaction's end, when pi has cleared its compaction state.
test("inbox: a line during a compaction is an entry at once; its wake goes after the compaction ends, once", async (t) => {
  const { handlers, ctx, sock, state, wakes, lines } = rig(t);
  await handlers.session_start({}, ctx());
  state.compacting = true;
  await post(sock("s1"), [line("[obor] needs-you T-1")]);
  assert.deepEqual(lines(), ["[obor] needs-you T-1"]);
  assert.deepEqual(wakes, [], "no wake while pi compacts");
  await handlers.session_compact({ reason: "manual" }, ctx());
  state.compacting = false;
  await sleep(20);
  assert.deepEqual(wakes, [[WAKE, { triggerTurn: true }]]);
  await handlers.session_compact_failed({ reason: "manual" }, ctx());
  await sleep(20);
  assert.equal(wakes.length, 1, "a compaction's end with no new lines wakes nothing");
});

// The wake's run is obor's prompt: user-prompt-submit reports the wake's text (tagged `[obor `, so no wrong-tab
// guard) and its context goes in the run's hidden message, as for a typed prompt.
test("inbox: the wake's run reports user-prompt-submit with the wake's text and gets its context", async (t) => {
  const { handlers, ctx, events } = rig(t, { mode: "answer" });
  await handlers.session_start({}, ctx());
  const r = await handlers.before_agent_start({ messageType: "custom", message: { role: "custom", ...WAKE } }, ctx());
  assert.deepEqual(r, { message: { customType: "obor", content: "obor: role worker, lane L-01\n\nobor: the lead has lines", display: false } });
  assert.deepEqual(events("user-prompt-submit").map((e) => e.prompt), [WAKE.content]);
});

test("inbox: a sendMessage pi refuses warns per line and the post still ends; the session's next post goes", async (t) => {
  const { handlers, ctx, sock, state, notes, lines, wakes } = rig(t);
  await handlers.session_start({}, ctx());
  state.refuse = true;
  await post(sock("s1"), [line("a"), line("b")]);
  assert.deepEqual(
    notes.map((n) => n[1]),
    ["obor: a line for session s1 was not handed to pi: pi refused", "obor: a line for session s1 was not handed to pi: pi refused", "obor: the inbox's wake failed (pi refused); its lines are in the session"],
  );
  state.refuse = false;
  await post(sock("s1"), [line("c")]);
  assert.deepEqual(lines(), ["c"]);
  assert.equal(wakes.length, 1);
});

test("inbox: a stale file at the socket's path is replaced; the socket is removed at the session's shutdown", async (t) => {
  const { handlers, ctx, sock } = rig(t);
  fs.mkdirSync(path.dirname(sock("s1")), { recursive: true });
  fs.writeFileSync(sock("s1"), "stale");
  await handlers.session_start({}, ctx());
  assert.ok(fs.statSync(sock("s1")).isSocket(), "precondition: bound over the stale file");
  await handlers.session_shutdown({ reason: "quit" }, ctx());
  assert.equal(fs.existsSync(sock("s1")), false, "the shutdown removed the socket");
});

// No socket: a bind that fails warns once and the session-start hook runs without the variable, so no inbox is
// recorded and the lead's lines stay typed.
test("bind failure: one warning and the session-start hook runs without the variable; the lines stay typed", async (t) => {
  const { handlers, ctx, inbox, sock, notes } = rig(t);
  const dir = path.dirname(sock("s1"));
  fs.mkdirSync(path.dirname(dir), { recursive: true });
  fs.writeFileSync(dir, "not a directory");
  await handlers.session_start({}, ctx());
  assert.equal(fs.existsSync(sock("s1")), false);
  assert.deepEqual(inbox(), [""], "the hook ran with no inbox in its env");
  assert.equal(notes.length, 1);
  assert.match(notes[0][1], /^obor: session s1's inbox .* not bound \(.*\); its lines stay typed$/);
  await handlers.before_agent_start({ messageType: "user", prompt: "go" }, ctx());
  assert.equal(notes.length, 1, "the failed bind warns once, not per hook");
});

test("user-prompt-submit: input's raw text at the run's start; the session's and the prompt's context in one hidden message", async (t) => {
  const { handlers, ctx, events } = rig(t, { mode: "answer" });
  await handlers.session_start({}, ctx());
  assert.equal(await handlers.input({ text: "/skill:obor-lead handoff", source: "interactive" }, ctx()), undefined);
  const first = await handlers.before_agent_start({ messageType: "user", prompt: "<the expanded skill>" }, ctx());
  assert.deepEqual(first, { message: { customType: "obor", content: "obor: role worker, lane L-01\n\nobor: the lead has lines", display: false } });
  // The session's context goes with its first run only.
  const second = await handlers.before_agent_start({ messageType: "user", prompt: "next" }, ctx());
  assert.deepEqual(second, { message: { customType: "obor", content: "obor: the lead has lines", display: false } });
  assert.deepEqual(
    events("user-prompt-submit").map((e) => [e.hook_event_name, e.prompt]),
    [
      ["UserPromptSubmit", "/skill:obor-lead handoff"],
      ["UserPromptSubmit", "next"],
    ],
  );
  assert.equal(events("session-start").length, 1);
});

test("user-prompt-submit: a custom run (the stop's own continuation) runs no hook; a busy line gets its context on its text", async (t) => {
  const { handlers, ctx, events } = rig(t, { mode: "answer" });
  assert.equal(await handlers.before_agent_start({ messageType: "custom", message: {} }, ctx()), undefined);
  assert.equal(events("user-prompt-submit").length, 0);
  const r = await handlers.input({ text: "also this", source: "interactive", streamingBehavior: "steer" }, ctx());
  assert.deepEqual(r, { action: "transform", text: "also this\n\nobor: the lead has lines", images: undefined });
  assert.deepEqual(events("user-prompt-submit").map((e) => e.prompt), ["also this"]);
});

test("stop: a block appends a custom_message and continues; the next settle carries stop_hook_active true and ends", async (t) => {
  const { handlers, ctx, events } = rig(t, { mode: "block" });
  const kept = { type: "custom_message", customType: "other", content: "x" };
  const r = await handlers.agent_before_settle({ entries: [kept] }, ctx({ entries: [assistant("stop")] }));
  assert.deepEqual(r, { entries: [kept, { type: "custom_message", customType: "obor-stop", content: "obor (worker L-01): not done yet", display: true }], continue: true });
  assert.equal(await handlers.agent_before_settle({ entries: [] }, ctx({ entries: [assistant("stop")] })), undefined);
  assert.deepEqual(events("stop").map((e) => [e.hook_event_name, e.stop_hook_active, e.transcript_path]), [
    ["Stop", false, "/sessions/x_s1.jsonl"],
    ["Stop", true, "/sessions/x_s1.jsonl"],
  ]);
});

test("stop: without a block the run settles, stop_hook_active false; agent_settled ends a continuation it did not see end", async (t) => {
  const plain = rig(t);
  assert.equal(await plain.handlers.agent_before_settle({ entries: [] }, plain.ctx()), undefined);
  assert.deepEqual(plain.events("stop").map((e) => e.stop_hook_active), [false]);
  // A blocked stop whose continuation was aborted (no agent_before_settle): the next independent stop is a new one.
  const b = rig(t, { mode: "block" });
  assert.equal((await b.handlers.agent_before_settle({ entries: [] }, b.ctx())).continue, true);
  await b.handlers.agent_settled({ aborted: true }, b.ctx());
  assert.equal((await b.handlers.agent_before_settle({ entries: [] }, b.ctx())).continue, true);
  assert.deepEqual(b.events("stop").map((e) => e.stop_hook_active), [false, false]);
});

test("stop-failure: a run whose last assistant message ended on an error runs stop-failure with its errorMessage, and no stop", async (t) => {
  const { handlers, ctx, events, dir } = rig(t, { mode: "block" });
  const entries = [assistant("toolUse"), { type: "message", message: { role: "toolResult" } }, assistant("error", { errorMessage: "You have hit your ChatGPT usage limit (plus plan). Try again in ~12 min." })];
  assert.equal(await handlers.agent_before_settle({ entries: [] }, ctx({ entries })), undefined);
  await handlers.agent_settled({ aborted: false }, ctx({ entries }));
  assert.deepEqual(events("stop"), []);
  assert.deepEqual(events("stop-failure"), [
    { hook_event_name: "StopFailure", session_id: "s1", transcript_path: "/sessions/x_s1.jsonl", cwd: dir, agent_kind: "pi", error: "unknown", error_details: "You have hit your ChatGPT usage limit (plus plan). Try again in ~12 min." },
  ]);
});

// resetOf: the latest time among the reset headers present, each form read (a retry-after as seconds or milliseconds
// from now, or its HTTP date), its header name's case ignored; a value that does not parse is ignored; "" when no form
// parses.
test("resetOf: each header form, the latest reset wins, a case-ignored name, an HTTP date and an unparsable value", () => {
  const now = Date.parse("2026-11-29T15:00:00Z");
  assert.equal(resetOf({ "anthropic-ratelimit-tokens-reset": "2026-11-29T15:30:06Z" }, now), "2026-11-29T15:30:06Z");
  assert.equal(resetOf({ "Anthropic-RateLimit-Requests-Reset": "2026-11-29T15:01:00Z" }, now), "2026-11-29T15:01:00Z");
  assert.equal(resetOf({ "anthropic-ratelimit-unified-reset": "1796143200" }, now), "2026-12-01T16:40:00Z");
  assert.equal(resetOf({ "retry-after": "120" }, now), "2026-11-29T15:02:00Z");
  assert.equal(resetOf({ "retry-after-ms": "120000" }, now), "2026-11-29T15:02:00Z");
  assert.equal(resetOf({ "retry-after": "Sun, 29 Nov 2026 15:02:00 GMT" }, now), "2026-11-29T15:02:00Z");
  assert.equal(resetOf({ "anthropic-ratelimit-unified-reset": "soon", "anthropic-ratelimit-tokens-reset": "2026-11-29T15:30:06Z" }, now), "2026-11-29T15:30:06Z");
  assert.equal(resetOf({ "anthropic-ratelimit-unified-reset": "1796143200", "anthropic-ratelimit-tokens-reset": "2026-11-29T15:30:06Z" }, now), "2026-12-01T16:40:00Z", "the subscription's quota is the latest");
  assert.equal(resetOf({ "anthropic-ratelimit-tokens-reset": "2026-11-29T15:00:05Z", "retry-after": "600" }, now), "2026-11-29T15:10:00Z", "a later retry-after outlasts the token bucket's reset");
  assert.equal(resetOf({ "retry-after": "600", "anthropic-ratelimit-unified-reset": "1796143200" }, now), "2026-12-01T16:40:00Z", "a later subscription quota outlasts retry-after");
  assert.equal(resetOf({}, now), "");
  assert.equal(resetOf({ "retry-after": "later" }, now), "");
});

// errorType: the provider error body's type; a message that is no JSON body names none.
test("errorType: the body's error.type, else none", () => {
  assert.equal(errorType(`429 {"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`), "rate_limit_error");
  assert.equal(errorType("connection refused"), "");
  assert.equal(errorType(`429 {"type":"error"`), "");
  assert.equal(errorType(""), "");
});

// after_provider_response fires before the turn's message and its agent_settled, so a run that ended on an error is
// reported with the reset that error response's headers named, in the form kinds/pi/kind/turn.go reads first, and the
// provider's error type in place of "unknown".
test("stop-failure: an error response's reset header (each form) goes in error_details, its type in error", async (t) => {
  const details = `429 {"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit."}}`;
  const entries = [assistant("error", { errorMessage: details })];
  const cases = [
    ["the token buckets' RFC 3339", { "anthropic-ratelimit-tokens-reset": "2026-11-29T15:30:06Z" }, () => "2026-11-29T15:30:06Z"],
    ["a subscription's epoch", { "anthropic-ratelimit-unified-reset": "1796143200" }, () => "2026-12-01T16:40:00Z"],
    [
      "retry-after's seconds",
      { "retry-after": "120" },
      (reset) => {
        const ms = Date.parse(reset) - Date.now();
        assert.ok(ms > 110000 && ms <= 120000, `reset ${reset} is ${ms} ms from now`);
        return reset;
      },
    ],
  ];
  for (const [name, headers, reset] of cases) {
    const { handlers, ctx, events } = rig(t);
    await handlers.after_provider_response({ status: 429, headers }, ctx({ entries }));
    await handlers.agent_settled({ aborted: false }, ctx({ entries }));
    const [ev] = events("stop-failure");
    assert.equal(ev.error, "rate_limit_error", name);
    const want = reset(ev.error_details.match(/\[obor reset (\S+)\]$/)?.[1] ?? "");
    assert.equal(ev.error_details, `${details} [obor reset ${want}]`, name);
  }
});

// A response that is not an error clears the last error response's reset, and a stop-failure with no reset response
// keeps the old details and error.
test("stop-failure: no error response's reset keeps the details as they were; a success clears an earlier one", async (t) => {
  const plain = rig(t);
  const details = "429 {\"type\":\"error\",\"error\":{\"type\":\"rate_limit_error\"}}";
  const entries = [assistant("error", { errorMessage: details })];
  await plain.handlers.after_provider_response({ status: 429, headers: {} }, plain.ctx({ entries }));
  await plain.handlers.agent_settled({ aborted: false }, plain.ctx({ entries }));
  assert.deepEqual(plain.events("stop-failure").map((e) => [e.error, e.error_details]), [["rate_limit_error", details]]);
  const cleared = rig(t);
  await cleared.handlers.after_provider_response({ status: 429, headers: { "anthropic-ratelimit-tokens-reset": "2026-11-29T15:30:06Z" } }, cleared.ctx({ entries }));
  await cleared.handlers.after_provider_response({ status: 200, headers: { "anthropic-ratelimit-tokens-reset": "2026-11-29T15:30:06Z" } }, cleared.ctx({ entries }));
  await cleared.handlers.agent_settled({ aborted: false }, cleared.ctx({ entries }));
  assert.deepEqual(cleared.events("stop-failure").map((e) => e.error_details), [details]);
});

// A 429 whose text names no error type is still a limit: pi's Codex provider rethrows the retry delay alone, so the
// settled error is "rate_limit" (kinds/pi/kind/turn.go's limitRE matches it).
test("stop-failure: an error after a 429 whose text names no type reports rate_limit", async (t) => {
  const { handlers, ctx, events } = rig(t);
  const details = "Server requested 120s retry delay (max: 60s)";
  const entries = [assistant("error", { errorMessage: details })];
  await handlers.after_provider_response({ status: 429, headers: {} }, ctx({ entries }));
  await handlers.agent_settled({ aborted: false }, ctx({ entries }));
  assert.deepEqual(events("stop-failure").map((e) => [e.error, e.error_details]), [["rate_limit", details]]);
});

test("stop-failure: a run that ended well runs none", async (t) => {
  const { handlers, ctx, calls } = rig(t);
  await handlers.agent_settled({ aborted: false }, ctx({ entries: [assistant("error"), assistant("stop")] }));
  assert.deepEqual(calls(), []);
});

// A hook's answer is printed before the Go side waits on serve (session-start's context, stop's block): the
// extension's bound is past those waits, so six seconds after the answer still delivers it (RV-284 finding 1).
test("a hook that prints its answer then waits six seconds still delivers it: session-start's context and stop's block", async (t) => {
  const { handlers, ctx } = rig(t, { mode: "slow" });
  const [start, stop] = await Promise.all([
    handlers.before_agent_start({ messageType: "user", prompt: "go" }, ctx()),
    handlers.agent_before_settle({ entries: [] }, ctx({ entries: [assistant("stop")] })),
  ]);
  assert.deepEqual(start, { message: { customType: "obor", content: "obor: role worker, lane L-01", display: false } });
  assert.deepEqual(stop, {
    entries: [{ type: "custom_message", customType: "obor-stop", content: "obor (worker L-01): not done yet", display: true }],
    continue: true,
  });
});

// A hook's diagnostics reach pi's UI, on exit 0 too, and stdout stays the answer (RV-284 finding 2).
test("session_start: a hook's stderr on exit 0 warns in pi's UI; its stdout stays the answer", async (t) => {
  const { handlers, ctx, notes } = rig(t, { mode: "stderr" });
  const r = await handlers.before_agent_start({ messageType: "user", prompt: "go" }, ctx());
  assert.deepEqual(r, { message: { customType: "obor", content: "obor: role worker, lane L-01", display: false } });
  assert.deepEqual(notes, [["warning", "obor: session s1 not recorded (stub)"]]);
});

// A non-guard hook that did not run at all is one actionable warning; the guard's own failure stays its block answer.
test("a non-guard hook's transport failure gives one actionable warning; the guard still blocks", async (t) => {
  const { handlers, ctx, notes, kit } = rig(t, { noBin: true });
  assert.equal(await handlers.session_start({}, ctx()), undefined);
  assert.deepEqual(notes, [["warning", `obor: the session-start hook failed (no ${path.join(kit, "bin", "obor")}; the installed kit is ~/.obor/kit); obor may not have recorded it — run: make -C ${kit} build`]]);
  const r = await handlers.tool_call({ toolName: "bash", input: { command: "ls" } }, ctx());
  assert.equal(r.block, true);
  assert.equal(notes.length, 1, "the guard's failure is its block's reason, not a second warning");
});

test("a throwing handler does not escape: it warns, the guard blocks, the others answer nothing", async (t) => {
  const { handlers, notes } = rig(t, { mode: "block" });
  const notes0 = notes.length;
  const bad = { cwd: "/nowhere", ui: { notify: (line, level) => notes.push([level, line]) }, sessionManager: { getSessionId: () => { throw new Error("boom"); } } };
  const r = await handlers.tool_call({ toolName: "bash", input: { command: "ls" } }, bad);
  assert.deepEqual(r, { block: true, reason: "obor: guard failed (boom); denied" });
  for (const name of ["session_start", "session_shutdown", "input", "before_agent_start", "agent_before_settle", "agent_settled"]) {
    assert.equal(await handlers[name]({ messageType: "user", text: "x" }, bad), undefined, name);
  }
  assert.equal(notes.length - notes0, 7);
  assert.match(notes.at(-1)[1], /^obor: the agent_settled handler failed: boom$/);
});

test("a registration pi refuses warns and is no registered name", async (t) => {
  const { servers, handlers, ctx, notes, events } = rig(t, { mcp: { docs: { command: "d" } }, refuse: ["docs"] });
  assert.deepEqual(servers.map(([n]) => n), ["obor"]);
  await handlers.session_start({}, ctx());
  assert.match(notes.map((n) => n[1]).join("\n"), /MCP server docs not registered: invalid config/);
  // docs is not a registered name: its tool's server is the name's part, as for any server the extension did not add.
  await handlers.tool_call({ toolName: "mcp__docs__q", input: {} }, ctx());
  assert.equal(events("pre-tool-use")[0].tool_input.mcp_server, "docs");
});

test("outside an obor project, a start with no identity var registers nothing: every hook is a no-op", (t) => {
  const { handlers, servers } = rig(t, { project: false });
  assert.deepEqual(handlers, {});
  assert.deepEqual(servers, []);
});

test("an obor start in a tree with no .obor/config.json registers and runs the hooks: the Go hook finds the project", async (t) => {
  const { handlers, servers, ctx, events, dir } = rig(t, { project: false, env: { OBOR_ROLE: "worker", OBOR_LANE: "L-01" } });
  assert.equal(fs.existsSync(path.join(dir, ".obor", "config.json")), false, "the tree has no config");
  assert.deepEqual(servers.map(([n]) => n), ["obor"]);
  await handlers.session_start({}, ctx());
  const got = events("session-start");
  assert.equal(got.length, 1, JSON.stringify(got));
  assert.equal(got[0].cwd, dir);
});

// The two probes below run past the extension's hook bound, so they start when this file loads and run beside the
// other tests; their tests only collect the results. Each probe's rig is removed by its test.
function probe(mode, run) {
  const cleanups = [];
  const r = rig({ after: (fn) => cleanups.push(fn) }, { mode });
  return run(r).then((got) => ({ ...got, cleanup: () => cleanups.forEach((fn) => fn()) }));
}

const hanging = probe("hang", async ({ handlers, ctx }) => {
  const t0 = Date.now();
  const r = await handlers.tool_call({ toolName: "bash", input: { command: "ls" } }, ctx());
  return { r, ms: Date.now() - t0 };
});

const late = probe("late", async ({ handlers, ctx, notes }) => ({
  r: await handlers.before_agent_start({ messageType: "user", prompt: "go" }, ctx()),
  notes,
}));

test("guard: past its deadline a hook's call blocks (fails closed) with the timeout and the repair hint", async (t) => {
  const { r, ms, cleanup } = await hanging;
  t.after(cleanup);
  assert.equal(r.block, true);
  assert.match(r.reason, /^obor: guard unavailable \(obor hook pre-tool-use timed out after 15 s\); denied — run: make -C /);
  assert.ok(ms >= 14900 && ms < 25000, `${ms} ms`);
});

test("a cut past the deadline keeps the answer already printed and warns that it failed", async (t) => {
  const { r, notes, cleanup } = await late;
  t.after(cleanup);
  assert.deepEqual(r, { message: { customType: "obor", content: "obor: role worker, lane L-01", display: false } });
  assert.deepEqual(notes.map((n) => n[0]), ["warning"]);
  assert.match(notes[0][1], /^obor: the session-start hook failed \(obor hook session-start timed out after 15 s\); obor may not have recorded it — run: make -C .* build$/);
});

