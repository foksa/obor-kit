// The browser tests (make web-e2e): e2e/*.spec.ts drive the built page (internal/web/dist, embedded in obor web)
// in the installed Chrome against obor web's own handlers with serve and the terminal scripted (internal/web's
// e2e_test.go, which e2e/setup.ts builds and starts). One worker: the tests share the backend's stream count, and
// the machine is shared with the lanes. The results go to the system's temp dir, never under web/ (its files are the
// page's source stamp).
import { defineConfig } from "@playwright/test";
import { tmpdir } from "node:os";
import { join } from "node:path";

export default defineConfig({
  testDir: "e2e",
  globalSetup: "./e2e/setup.ts",
  workers: 1,
  fullyParallel: false,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 5_000 },
  reporter: [["list"]],
  outputDir: join(tmpdir(), "obor-web-e2e"),
  use: {
    channel: "chrome",
    headless: true,
    viewport: { width: 1280, height: 800 },
    trace: "off",
  },
});
