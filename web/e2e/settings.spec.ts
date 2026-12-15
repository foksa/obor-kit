// The Settings page against obor web's own settings routes (the scripted backend keeps the file in a temp state home,
// and /e2e/settings writes it by hand as an editor would): a switch saves and survives a reload, a save on a revision a
// hand edit made stale shows the conflict line, a file that does not load shows the error card and no controls, and the
// click choice saves its key (the backend answers as macOS does: clicks follow it).
import { backend, expect, scripted, test } from "./kit";
import type { APIRequestContext, Page } from "@playwright/test";

// file sets the settings file by hand ("" removes it).
async function file(request: APIRequestContext, text: string) {
  const r = await request.put(`${backend()}/e2e/settings`, { data: text, headers: { "Content-Type": "text/plain" } });
  expect(r.ok(), await r.text()).toBe(true);
}

async function fileText(request: APIRequestContext): Promise<string> {
  const r = await request.get(`${backend()}/e2e/settings`);
  expect(r.ok()).toBe(true);
  return r.text();
}

async function open(page: Page) {
  await page.goto(`${backend()}/#/settings`);
  await expect(page.getByRole("heading", { level: 1, name: "Settings" })).toBeVisible();
  await expect(page.getByRole("switch", { name: "A project is idle" })).toBeVisible();
}

test.beforeEach(async ({ request }) => {
  await file(request, "");
});

test("a switch saves the file at once and survives a reload", async ({ page, request }) => {
  await scripted(request, "chat"); // a project for the table
  await open(page);
  const idle = page.getByRole("switch", { name: "A project is idle" });
  await expect(idle, "the precondition: idle is off with no file").toHaveAttribute("aria-checked", "false");
  expect(await fileText(request), "the precondition: no file yet").toBe("");
  await idle.click();
  await expect(page.getByText(/^Saved \d\d:\d\d$/)).toBeVisible();
  await expect(idle).toHaveAttribute("aria-checked", "true");
  expect(JSON.parse(await fileText(request))).toMatchObject({ notifications: { kinds: { idle: true } } });
  await page.reload();
  await expect(page.getByRole("switch", { name: "A project is idle" })).toHaveAttribute("aria-checked", "true");
});

test("a save on a revision a hand edit made stale shows the conflict line and the file as it is now", async ({ page, request }) => {
  await open(page);
  // the page's reads answer what it first read until it saves, so no poll picks the hand edit up before the click
  const first = await (await request.get(`${backend()}/api/settings`)).json();
  let saved = false;
  page.on("request", (r) => { if (r.url().endsWith("/api/settings/save")) saved = true; });
  await page.route("**/api/settings", (r) => (saved ? r.continue() : r.fulfill({ json: first })));
  await file(request, '{"notifications": {"wait_delay": 300}}\n');
  await page.getByRole("switch", { name: "A project is idle" }).click();
  await expect(page.getByText("settings.json changed since this page read it")).toBeVisible();
  await expect(page.getByText("Not saved", { exact: true })).toBeVisible();
  await expect(page.getByRole("radio", { name: "5 min" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByRole("switch", { name: "A project is idle" })).toHaveAttribute("aria-checked", "false");
  expect(JSON.parse(await fileText(request))).toEqual({ notifications: { wait_delay: 300 } });
});

test("a file that does not load shows the error card and no controls", async ({ page, request }) => {
  await scripted(request, "chat");
  await file(request, '{"notifications": {"wait_delay": }\n');
  await page.goto(`${backend()}/#/settings`);
  const card = page.getByRole("region", { name: "Notifications" });
  await expect(card).toContainText("settings.json does not load");
  await expect(card).toContainText("is not valid JSON");
  await expect(card).toContainText("Fix the file by hand");
  await expect(page.getByRole("switch")).toHaveCount(0);
  await expect(page.getByRole("radio")).toHaveCount(0);
  await expect(page.getByRole("checkbox")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Mute .*…$/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Send a test note" }), "the test note is allowed while the file is bad").toBeEnabled();
  expect(await fileText(request)).toBe('{"notifications": {"wait_delay": }\n');
});

test("the click choice saves obor web to the file", async ({ page, request }) => {
  await open(page);
  const terminal = page.getByRole("radio", { name: "the terminal" });
  await expect(terminal, "the precondition: the terminal by default with no file").toHaveAttribute("aria-checked", "true");
  await page.getByRole("radio", { name: "obor web" }).click();
  await expect(page.getByText(/^Saved \d\d:\d\d$/)).toBeVisible();
  expect(JSON.parse(await fileText(request))).toEqual({ version: 1, notifications: { click: "web" } });
});
