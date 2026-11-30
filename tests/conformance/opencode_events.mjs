// node tests/conformance/opencode_events.mjs <tool> <args-json> <mcp>: the Claude Code PreToolUse events the OpenCode
// plugin's toolEvents maps one tool call to, as a JSON array ([] when the call has none). <mcp> says whether the runtime
// counts the tool as an MCP server's — its namespace is one ctx.mcp.list() reports connected, or obor's own (the
// plugin's isMCPServer); the live tier's OC-L7 passes the runtime's answer for the tool, the shared transport row a
// fixture's. Prints the events and exits 0; a plugin that does not map the call at all exits 1 with the error on
// stderr. The conformance program's shared transport row runs it once per call (tests/conformance/guard_transport.go).
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const [, , tool, argsJSON, mcp] = process.argv;
if (!tool) {
  console.error("usage: opencode_events.mjs <tool> <args-json> <mcp>");
  process.exit(2);
}
const root = path.dirname(path.dirname(path.dirname(fileURLToPath(import.meta.url)))); // the repo root
try {
  const mod = await import(pathToFileURL(path.join(root, "opencode", "obor.js")).href);
  const events = await mod.toolEvents(tool, JSON.parse(argsJSON ?? "{}"), root, "conf", () => mcp === "true");
  console.log(JSON.stringify(events));
} catch (e) {
  console.error(String(e?.message ?? e));
  process.exit(1);
}
