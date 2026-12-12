// The start page: "/" on a machine with no obor project shows README's first steps, and stays on them when a project
// registers, until the reader leaves; on a phone's width nothing scrolls sideways. The scripted backend's projects are
// every test's, so page.route answers the reads that say what the machine has; README's text is the backend's own.
import { backend, expect, test } from "./kit";
import type { Page } from "@playwright/test";

// machine answers the page's reads of the machine's projects; what it returns registers myapp, served, with a merged
// task.
async function machine(page: Page): Promise<() => void> {
  const myapp = {
    name: "myapp", root: "/w/myapp", up: true, busy: 0, working: 0, free: 2, needs_you: 0, queue: 0, running: [], roles: [],
    waiting: [], background: 0, lanes: [], events: [],
  };
  let projects: unknown[] = [];
  await page.route("**/api/projects", (r) => r.fulfill({ json: projects }));
  await page.route("**/api/machine", (r) => r.fulfill({ json: { running: projects.length, stopped: [] } }));
  await page.route("**/api/cursor?*", (r) => r.fulfill({ json: { seq: 1 } }));
  await page.route("**/api/view?*", (r) => r.fulfill({ json: { lead: { role: "lead", agent: "myapp-lead", status: "idle" } } }));
  await page.route("**/api/tasks?*", (r) => r.fulfill({ json: [{ task: "T-1", state: "merged" }] }));
  return () => { projects = [myapp]; };
}

test("no project: the steps show at /, stay when a project registers, and All projects shows the list", async ({ page }) => {
  const register = await machine(page);
  await page.goto(backend() + "/");
  const steps = page.getByRole("region", { name: "First steps" });
  await expect(steps.getByRole("heading", { level: 3 })).toHaveCount(5);
  await expect(steps).toContainText("0 of 5 done");
  await expect(page.getByRole("navigation", { name: "obor" })).toContainText("none yet");

  register();
  await expect(steps).toContainText("5 of 5 done", { timeout: 15_000 });
  await expect(steps.getByRole("link", { name: "T-1 is merged" })).toHaveAttribute("href", "#/t/myapp/T-1");
  await expect(page.getByRole("link", { name: "Open myapp" })).toBeVisible();

  await page.getByRole("navigation", { name: "obor" }).getByRole("link", { name: "Fleet" }).click();
  await expect(steps, "a click on Fleet does not end the steps").toContainText("5 of 5 done");
  await page.getByRole("button", { name: "All projects" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Fleet" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Projects" }).getByRole("link", { name: "myapp" })).toBeVisible();
  await expect(steps).toHaveCount(0);
});

test("390 px wide: the steps fit, nothing scrolls sideways, and Copy is a full touch target", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const register = await machine(page);
  const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  await page.goto(backend() + "/");
  const copy = page.getByRole("button", { name: "Copy obor init" });
  await expect(copy).toBeVisible();
  expect((await copy.boundingBox())!.height).toBe(44);
  expect(await sideways()).toBe(0);

  register();
  await expect(page.getByRole("link", { name: "Open myapp" })).toBeVisible({ timeout: 15_000 });
  expect(await sideways()).toBe(0);
});
