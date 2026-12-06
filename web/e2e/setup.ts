// The browser tests' global setup: builds the scripted backend (internal/web's e2e_test.go, behind the e2e build tag)
// into the system's temp dir, starts it on a free localhost port, hands its URL to the tests (WEB_E2E_URL) and
// returns the teardown that stops it. The backend stops itself after 20 minutes if a run is killed before teardown.
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "../..");

export default async function setup(): Promise<() => Promise<void>> {
  const dir = mkdtempSync(join(tmpdir(), "obor-web-e2e-"));
  const bin = join(dir, "web-e2e.test");
  const addr = join(dir, "addr");
  const go = process.env.GO || "go";
  const started = Date.now();
  execFileSync(go, ["test", "-c", "-tags", "e2e", "-o", bin, "./internal/web"], { cwd: repo, stdio: "inherit" });
  const backend = spawn(bin, ["-test.run", "^TestE2EBackend$", "-test.timeout", "20m"], {
    cwd: join(repo, "internal", "web"),
    env: { ...process.env, WEB_E2E_ADDR_FILE: addr },
    stdio: ["ignore", "ignore", "inherit"],
  });
  let exited = false;
  const gone = new Promise<void>((r) => backend.on("exit", () => {
    exited = true;
    r();
  }));
  while (!existsSync(addr) || !readFileSync(addr, "utf8").trim()) {
    if (exited) throw new Error("the e2e backend exited before it served");
    if (Date.now() - started > 120_000) {
      backend.kill("SIGTERM");
      throw new Error("the e2e backend did not serve within 2 minutes");
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  process.env.WEB_E2E_URL = readFileSync(addr, "utf8").trim();
  console.log(`e2e backend ${process.env.WEB_E2E_URL} (built and started in ${Date.now() - started} ms)`);
  return async () => {
    if (!exited) backend.kill("SIGTERM");
    await gone;
    rmSync(dir, { recursive: true, force: true });
  };
}
