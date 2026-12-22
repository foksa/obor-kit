// node tests/conformance/opencode_events.mjs <tool> <args-json> <mcp>: the Claude Code PreToolUse events the OpenCode
// plugin's toolEvents maps one tool call to, as a JSON array ([] when the call has none). <mcp> says whether the runtime
// counts the tool as an MCP server's — its namespace is one ctx.mcp.list() reports connected, or obor's own (the
// plugin's isMCPServer); the live tier's OC-L7 passes the runtime's answer for the tool, the shared transport row a
// fixture's. Prints the events and exits 0; a plugin row that refuses the call with its own why (toolEvents throws a
// plain Error, as the media tools do with no path) exits 3 with the why on stderr, which the live tier's OC-L7 takes as
// the row's decision; anything else that fails (a plugin that does not load, bad arguments, or another error class such
// as a TypeError from a broken mapper) exits 1 with the error on stderr. The conformance program's shared transport row
// runs it once per call (tests/conformance/guard_transport.go).
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const [, , tool, argsJSON, mcp] = process.argv;
if (!tool) {
  console.error("usage: opencode_events.mjs <tool> <args-json> <mcp>");
  process.exit(2);
}
const root = path.dirname(path.dirname(path.dirname(fileURLToPath(import.meta.url)))); // the repo root
let mod, args;
try {
  mod = await import(pathToFileURL(path.join(root, "opencode", "obor.js")).href);
  args = JSON.parse(argsJSON ?? "{}");
} catch (e) {
  console.error(String(e?.message ?? e));
  process.exit(1);
}
let events;
try {
  events = await mod.toolEvents(tool, args, root, "conf", () => mcp === "true");
} catch (e) {
  console.error(String(e?.message ?? e));
  process.exit(e?.constructor === Error ? 3 : 1);
}
console.log(JSON.stringify(events));
