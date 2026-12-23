// The browser tests (make web-e2e): e2e/*.spec.ts drive the built page (internal/web/dist, embedded in obor web)
// in Playwright's Chromium against obor web's own handlers with serve and the terminal scripted (internal/web's
// e2e_test.go, which e2e/setup.ts builds and starts), and e2e/phone.spec.ts on two phones: an Android one (Playwright's
// Chromium with the Galaxy S9+ profile, which also runs e2e/android.spec.ts: a composing keyboard's input) and
// an iPhone (Playwright's WebKit with the iPhone profile, which also runs e2e/hostile.spec.ts: the sandbox is the
// browser's, so both engines prove it). One worker: the tests share the backend's stream count, and
// the machine is shared with the lanes. The results go to the system's temp dir, never under web/ (its files are the
// page's source stamp).
import { defineConfig, devices, webkit } from "@playwright/test";
import { existsSync, readdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

// webkitBuild is the WebKit the phone tests run: Playwright's own build when it is installed, else the newest WebKit
// build installed beside it (undefined: Playwright's own, whose absence its launch error names).
function webkitBuild(): string | undefined {
  const own = webkit.executablePath();
  if (existsSync(own)) return undefined;
  const cache = dirname(dirname(own));
  const builds = existsSync(cache) ? readdirSync(cache).filter((d) => /^webkit-\d+$/.test(d)) : [];
  builds.sort((a, b) => Number(b.slice(7)) - Number(a.slice(7)));
  const run = builds.map((d) => join(cache, d, "pw_run.sh")).find((p) => existsSync(p));
  return run;
}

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
  use: { trace: "off" },
  projects: [
    {
      name: "chrome",
      testIgnore: ["phone.spec.ts", "android.spec.ts"],
      use: { channel: "chromium", headless: true, viewport: { width: 1280, height: 800 } },
    },
    {
      name: "android",
      testMatch: ["phone.spec.ts", "android.spec.ts"],
      use: { ...devices["Galaxy S9+"], channel: "chromium", headless: true },
    },
    {
      name: "iphone",
      testMatch: ["phone.spec.ts", "hostile.spec.ts"],
      use: { ...devices["iPhone 15"], headless: true, launchOptions: { executablePath: webkitBuild() } },
    },
  ],
});
