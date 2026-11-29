// node tests/conformance/pi_paths.mjs [--resolve <module>] <pi executable>: whether the pi extension's toolEvent checks
// the path pi writes (pi/obor.js's piPath) as the installed pi resolves it (its own resolveToCwd,
// dist/core/tools/path-utils.js), over the path forms toolEvent maps: relative, absolute, ~, ~/x, @, @relative, @~, a
// file:// URL and a Unicode space in a relative and an absolute name. Prints {"package", "rows", "diffs"} on stdout and
// exits 0 — the caller (tests/conformance/static.go's PI-S3) prints the FAIL; an installed pi whose package cannot be
// found, or a module that does not load, exits 2 with the reason on stderr. --resolve runs that module's resolveToCwd
// instead of the installed pi's: how a pi that moved a rule fails the row without one installed
// (tests/conformance/pi_paths_test.go).
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = path.dirname(path.dirname(path.dirname(fileURLToPath(import.meta.url)))); // the repo root

let resolveModule = "";
let piPath = "";
const args = process.argv.slice(2);
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--resolve") resolveModule = args[++i] ?? "";
  else piPath = args[i];
}
if (!resolveModule && !piPath) {
  console.error("usage: pi_paths.mjs [--resolve <module>] <pi executable>");
  process.exit(2);
}

const { piPackage, toolEvent } = await import(pathToFileURL(path.join(root, "pi", "obor.js")).href);

// resolve is the resolveToCwd under test: the module named by --resolve, or the installed pi's.
let resolve = resolveModule;
if (!resolve) {
  const dir = piPackage(piPath);
  if (!dir) {
    console.error(`pi_paths: no pi package above ${piPath}: nothing to read resolveToCwd from`);
    process.exit(2);
  }
  resolve = path.join(dir, "dist", "core", "tools", "path-utils.js");
}
let resolveToCwd;
try {
  ({ resolveToCwd } = await import(pathToFileURL(resolve).href));
} catch (e) {
  console.error(`pi_paths: ${resolve}: ${e?.message ?? e}`);
  process.exit(2);
}
if (typeof resolveToCwd !== "function") {
  console.error(`pi_paths: ${resolve} exports no resolveToCwd`);
  process.exit(2);
}

// PATHS are the path forms toolEvent resolves for a write or an edit (the guard's four steps before path.resolve).
const PATHS = [
  "src/a.go",
  "/w/lane/abs/a.go",
  "~",
  "~/.zshrc",
  "@/w/other/design.md",
  "@src/a.go",
  "@~/x.go",
  "file:///w/other/a.md",
  "docs/a\u00A0b.md",
  "/w/lane/docs/a\u00A0b.md",
  "docs/a\u2003b.md",
];
const CWD = "/w/lane";

const rows = PATHS.map((p) => ({
  path: p,
  guard: toolEvent("write", { path: p }, CWD).tool_input.file_path,
  pi: resolveToCwd(p, CWD),
}));
const diffs = rows.filter((r) => r.guard !== r.pi).map((r) => `${JSON.stringify(r.path)}: the guard checks ${r.guard}, pi writes ${r.pi}`);
console.log(JSON.stringify({ package: resolve, rows, diffs }));
