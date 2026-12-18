// The Settings page's other-devices card against GET /api/reach, each state from recorded Tailscale output that obor's
// own reader words (internal/web's e2eReach, named by /e2e/reach): what it says, the commands it offers to copy, the
// no-login warning exactly while a way in is open, and no sideways scroll at 390 px.
import { backend, expect, test } from "./kit";
import type { APIRequestContext, Locator, Page } from "@playwright/test";

const HOST = "https://mac.tailnet-abc.ts.net";
const ON = "tailscale serve --bg 6267";

interface State {
  name: string; // the recorded answer
  title: string;
  says?: string[];
  copies?: string[]; // every line with a Copy button, in order
  warning?: string; // a part of it (none: no warning shows)
}

const STATES: State[] = [
  { name: "funnel", title: "Anyone on the internet can open obor web", warning: "Anyone who finds this address has full control",
    copies: [`${HOST}/`, "tailscale funnel --https=443 off"], says: ["through tailscale funnel", "your tailnet may still have a way in"] },
  { name: "serve", title: "Your tailnet can open obor web", warning: "Every device on your tailnet can open this page and has full control",
    copies: [`${HOST}/`, "tailscale serve --https=443 off"], says: ["through tailscale serve", "Only this machine can turn it on again."] },
  { name: "listen", title: "Your tailnet can open obor web", warning: "Every device on your tailnet can open this page and has full control",
    copies: ["http://100.101.102.103:6267/"], says: ["started by hand with --listen; it ends with that process"] },
  { name: "several", title: "Anyone on the internet can open obor web", warning: "Anyone who finds this address has full control",
    copies: [`${HOST}:8443/`, `${HOST}/`, `${HOST}:10000/`, "tailscale funnel --https=8443 off", "tailscale serve --https=443 off"],
    says: [`${HOST}:10000/ is open for as long as its tailscale serve runs in a terminal`] },
  { name: "other-port", title: "Other devices cannot open obor web", copies: [ON],
    says: [`A rule forwards ${HOST}/ to port 8788`, "Check first what uses port 8788"] },
  { name: "no-rule", title: "Only this machine can open obor web", copies: [ON],
    says: [`Tailscale then forwards ${HOST}/ to obor web`, "There is no login", "HTTPS certificates"] },
  { name: "stopped", title: "Other devices cannot open obor web: Tailscale is stopped", says: [`${HOST}/ works again once Tailscale runs`] },
  { name: "stopped-funnel", title: "Other devices cannot open obor web: Tailscale is stopped", says: [`starting Tailscale opens obor web to the whole internet, at ${HOST}/`] },
  { name: "stopped-bare", title: "Only this machine can open obor web", copies: [ON], says: ["Start Tailscale first."] },
  { name: "starting", title: "Tailscale is starting", says: ["shows here in a moment"] },
  { name: "signed-out", title: "Other devices cannot open obor web: Tailscale is signed out", says: ["tailscale up"] },
  { name: "approval", title: "Other devices cannot open obor web: this machine waits for approval", says: ["admin console"] },
  { name: "not-installed", title: "Only this machine can open obor web", says: ["obor finds no Tailscale on this machine"] },
  { name: "could-not-ask", title: "Not known whether other devices can open obor web", says: ["timed out", "asks again every 30 s"] },
];

async function reach(request: APIRequestContext, state: string) {
  const r = await request.post(`${backend()}/e2e/reach`, { data: { state } });
  expect(r.ok(), await r.text()).toBe(true);
}

const devices = (page: Page) => page.getByRole("region", { name: "Other devices" });

async function open(page: Page, title: string) {
  await page.goto(`${backend()}/#/settings`);
  await expect(devices(page).getByRole("heading", { level: 3 })).toHaveText(title);
}

// uncovered is whether el is the topmost element where it shows: the sticky top bar does not cover it.
const uncovered = (el: Locator) => el.evaluate((e) => {
  const r = e.getBoundingClientRect();
  return e.contains(document.elementFromPoint(r.left + 4, r.top + r.height / 2));
});

test.afterEach(async ({ request }) => {
  await reach(request, "no-rule");
});

for (const s of STATES) {
  test(`${s.name}: its words, its commands, the warning only while open, no sideways scroll at 390 px`, async ({ page, request }) => {
    await reach(request, s.name);
    await open(page, s.title);
    const card = devices(page);
    await expect(card).toContainText("this machine always has http://127.0.0.1:6267/");
    for (const text of s.says ?? []) await expect(card).toContainText(text);
    const copy = card.getByRole("button", { name: /^Copy / });
    expect(await copy.evaluateAll((b) => b.map((e) => e.getAttribute("aria-label")))).toEqual((s.copies ?? []).map((c) => `Copy ${c}`));
    const warning = card.getByText("No login.", { exact: true });
    if (s.warning) {
      await expect(warning).toBeVisible();
      await expect(card).toContainText(s.warning);
    } else await expect(warning).toHaveCount(0);
    await expect(page.getByRole("img", { name: "open to the internet" }), "the jump row's dot").toHaveCount(s.title.startsWith("Anyone") ? 1 : 0);

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(card.getByRole("heading", { level: 3 })).toBeVisible();
    const wide = await page.evaluate(() => {
      const main = [...document.querySelectorAll<HTMLElement>("body *")];
      const sideways = main.filter((e) => e.scrollWidth > e.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(e).overflowX));
      return { page: document.documentElement.scrollWidth, sideways: sideways.map((e) => e.className) };
    });
    expect(wide).toEqual({ page: 390, sideways: [] });
    for (const b of await copy.all()) expect((await b.boundingBox())!.height, "a Copy button's height").toBeGreaterThanOrEqual(44);
  });
}

test("Copy puts the address and the off command on the clipboard", async ({ page, request, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await reach(request, "serve");
  await open(page, "Your tailnet can open obor web");
  for (const text of [`${HOST}/`, "tailscale serve --https=443 off"]) {
    await devices(page).getByRole("button", { name: `Copy ${text}`, exact: true }).click();
    await expect(devices(page).getByRole("button", { name: "Copied" }).first()).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(text);
  }
});

test("the window's focus reads the state again: a rule turned off in a terminal is gone", async ({ page, request }) => {
  await reach(request, "funnel");
  await open(page, "Anyone on the internet can open obor web");
  await reach(request, "no-rule");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(devices(page).getByRole("heading", { level: 3 })).toHaveText("Only this machine can open obor web");
  await expect(devices(page).getByText("No login.", { exact: true })).toHaveCount(0);
});

test("each group fails by itself, and the jump row goes to the card", async ({ page, request }) => {
  await reach(request, "broken");
  await page.goto(`${backend()}/#/settings`);
  await expect(devices(page)).toContainText("Could not read whether other devices can open obor web: scripted failure");
  await expect(page.getByRole("switch", { name: "A project is idle" }), "the notifications still work").toBeEnabled();
  const heading = page.getByRole("heading", { name: "Other devices" });
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 500 });
    await page.getByRole("navigation", { name: "On this page" }).getByRole("link", { name: "Other devices" }).click();
    await expect(heading).toBeFocused();
    await expect(heading).toBeInViewport();
    expect(await uncovered(heading), `the heading is clear of the top bar at ${width} px`).toBe(true);
  }
  expect(page.url()).toBe(`${backend()}/#/settings`);
});

test("the card's Help link opens Help at README's Other devices", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page, "Only this machine can open obor web");
  await devices(page).getByRole("link", { name: "Help, Other devices" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Help" })).toBeVisible();
  const section = page.getByRole("region", { name: "Other devices" });
  await expect(section).toBeInViewport();
  expect(await uncovered(section.getByRole("heading", { name: "Other devices" })), "clear of the top bar").toBe(true);
  await expect(section).toContainText("Enable HTTPS certificates for the tailnet once");
});
