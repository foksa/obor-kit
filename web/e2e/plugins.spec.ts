// The Settings page's plugin section against obor web's own plugin routes, on the plugin files internal/web's
// e2e_plugins_test.go writes (/e2e/plugins names a set): the form's saves, refusals, edits and secrets, the switch, the
// log, each state's words, somebody else's odd text, and no sideways scroll at 390 px.
import { backend, expect, test } from "./kit";
import type { APIRequestContext, Page } from "@playwright/test";

const STORED = "never-shown"; // in each stored secret of the form set

async function ok(r: { ok(): boolean; text(): Promise<string> }) {
  expect(r.ok(), await r.text()).toBe(true);
}
const plugins = async (request: APIRequestContext, set: string) => ok(await request.post(`${backend()}/e2e/plugins`, { data: { set } }));
const record = async (request: APIRequestContext, name: string, state: string) =>
  ok(await request.post(`${backend()}/e2e/plugins/state`, { data: { name, state } }));
const log = async (request: APIRequestContext, name: string, text: string) =>
  ok(await request.post(`${backend()}/e2e/plugins/log?name=${name}`, { data: text, headers: { "Content-Type": "text/plain" } }));
// byHand writes values as the plugin's settings file, and file reads its values: a secret is { secret: "its text" }.
const byHand = async (request: APIRequestContext, name: string, values: object) =>
  ok(await request.put(`${backend()}/e2e/plugins/settings?name=${name}`, { data: JSON.stringify({ version: 1, values }), headers: { "Content-Type": "text/plain" } }));
const file = async (request: APIRequestContext, name: string) => (await (await request.get(`${backend()}/e2e/plugins/settings?name=${name}`)).json()).values;

const row = (page: Page, name: string) => page.locator(`[data-plugin="${name}"]`);

// open opens Settings at the plugin name, whose row is then open, at its log with tab.
async function open(page: Page, name: string, tab = "") {
  await page.goto(`${backend()}/#/settings/plugin/${name}${tab}`);
  await expect(row(page, name).getByRole("button", { name: `Done, ${name}` })).toBeVisible();
}

// sideways is every element that scrolls or runs past the window's right edge.
const sideways = (page: Page) => page.evaluate(() => {
  const wide = [...document.querySelectorAll<HTMLElement>("body *")].filter((e) => {
    const scrolls = e.scrollWidth > e.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(e).overflowX);
    return scrolls || (e.getClientRects().length > 0 && e.getBoundingClientRect().right > innerWidth + 1);
  });
  return { page: document.documentElement.scrollWidth, wide: wide.map((e) => `${e.tagName}.${e.className}`) };
});

test.afterEach(async ({ request }) => {
  await plugins(request, "none");
});

test("a filled form saves every kind at once, on the file, and a reload shows it", async ({ page, request }) => {
  await plugins(request, "form");
  await open(page, "form");
  const form = row(page, "form");
  const save = form.getByRole("button", { name: "Save and restart" });
  await expect(save, "no edits").toBeDisabled();
  await expect(form).toContainText("Saving restarts the plugin.");
  for (const spaced of ["form 1.2.0", "Bot token required"]) await expect(form).toContainText(spaced);
  await expect(form).toContainText("Names and descriptions below are the plugin author’s words, not obor’s.");
  await form.getByLabel("Calendar address").fill("https://calendar.example/two");
  await form.getByLabel("Minutes between checks").fill("7");
  await form.getByRole("switch", { name: "Include stopped projects" }).click();
  await form.getByRole("combobox", { name: "Colour of an entry" }).click();
  await page.getByRole("option", { name: "Amber" }).click();
  await expect(form).toContainText("4 unsaved changes");
  expect((await file(request, "form")).address, "nothing is saved before the button").toBe("https://calendar.example/one");
  await save.click();
  await expect(form.getByText(/^Saved \d\d:\d\d · restarted$/)).toBeVisible();
  await expect(save).toBeDisabled();
  expect(await file(request, "form")).toEqual({ token: { secret: `stored-token-${STORED}` }, key: { secret: `stored-key-${STORED}` },
    address: "https://calendar.example/two", minutes: 7, stopped: false, colour: "amber" });
  await page.reload();
  await expect(form.getByLabel("Minutes between checks")).toHaveValue("7");
  await expect(form.getByRole("switch", { name: "Include stopped projects" })).toHaveAttribute("aria-checked", "false");
});

test("a refused save keeps the edits, says what each setting needs and goes to the first", async ({ page, request }) => {
  await plugins(request, "form");
  await open(page, "form");
  const form = row(page, "form");
  const before = await file(request, "form");
  const address = form.getByLabel("Calendar address");
  const minutes = form.getByLabel("Minutes between checks");
  await minutes.fill("61");
  await address.fill("");
  await form.getByRole("button", { name: "Save and restart" }).click();
  await expect(form.getByText("Nothing was saved: 2 settings need a change.")).toBeVisible();
  await expect(address).toBeFocused();
  await expect(address).toHaveAttribute("aria-invalid", "true");
  await expect(address).toHaveAccessibleDescription(/Required/);
  await expect(minutes).toHaveAccessibleDescription(/Must be 1 to 60/);
  await expect(minutes).toHaveValue("61");
  expect(await file(request, "form")).toEqual(before);
  await minutes.fill("soon");
  await expect(form.getByText("Must be 1 to 60")).toHaveCount(0);
  await form.getByRole("button", { name: "Save and restart" }).click();
  await expect(minutes).toHaveAccessibleDescription(/Not a number/);
  await form.getByRole("button", { name: "Discard" }).click();
  await expect(address).toHaveValue("https://calendar.example/one");
  await expect(form.getByText("Not a number")).toHaveCount(0);
});

test("an edit stays through a refresh and a closed row; a file changed meanwhile is said, and Save mine keeps both", async ({ page, request }) => {
  await plugins(request, "form");
  await open(page, "form");
  const form = row(page, "form");
  await form.getByLabel("Title before each entry").fill("mine: ");
  await byHand(request, "form", { ...(await file(request, "form")), address: "https://calendar.example/theirs" });
  await expect(form.getByLabel("Calendar address"), "a refresh shows the other field's new value").toHaveValue("https://calendar.example/theirs");
  await expect(form.getByLabel("Title before each entry")).toHaveValue("mine: ");
  await expect(form).toContainText("These settings changed since you opened them");
  await form.getByRole("button", { name: "Done, form" }).click();
  await expect(form).toContainText("unsaved changes");
  await form.getByRole("button", { name: "Open, form" }).click();
  await expect(form.getByLabel("Title before each entry")).toHaveValue("mine: ");
  await form.getByRole("button", { name: "Save mine" }).click();
  await expect(form.getByText(/^Saved /)).toBeVisible();
  expect(await file(request, "form")).toMatchObject({ address: "https://calendar.example/theirs", prefix: "mine: " });
});

test("a plugin's form is locked while it saves, another's is not, and a failed request unlocks it with the edits", async ({ page, request }) => {
  await plugins(request, "pair");
  await open(page, "form");
  await row(page, "second").getByRole("button", { name: "Open, second" }).click();
  const form = row(page, "form");
  const second = row(page, "second");
  const controls = [
    form.getByLabel("Calendar address"), form.getByLabel("Minutes between checks"), form.getByRole("switch", { name: "Include stopped projects" }),
    form.getByRole("combobox", { name: "Colour of an entry" }), form.getByRole("button", { name: "Replace Bot token…" }),
    form.getByRole("button", { name: "Keep Private key" }), form.getByRole("button", { name: "Discard" }), form.getByRole("button", { name: "Save and restart" }),
  ];
  let held!: (go: boolean) => void; // false: the request fails, true: it goes on to obor web
  let sent = 0;
  await page.route("**/api/plugins/save", (r) => {
    sent++;
    void new Promise<boolean>((done) => (held = done)).then((go) => (go ? r.continue() : r.abort()));
  });
  await form.getByLabel("Calendar address").fill("https://calendar.example/two");
  await form.getByLabel("Minutes between checks").fill("7");
  await form.getByRole("switch", { name: "Include stopped projects" }).click();
  await form.getByRole("button", { name: "Clear Private key" }).click();
  await second.getByLabel("Chat id").fill("43");
  for (const c of controls) await expect(c, "precondition: usable before the save").toBeEnabled();
  await form.getByRole("button", { name: "Save and restart" }).click();
  await expect.poll(() => sent, { message: "the save was sent and is held" }).toBe(1);
  for (const c of controls) await expect(c).toBeDisabled();
  await expect(form.getByText("Saving…")).toBeVisible();
  await expect(second.getByLabel("Chat id"), "another plugin's form").toBeEnabled();
  await expect(second.getByLabel("Chat id")).toHaveValue("43");
  await expect(form.getByRole("switch", { name: "form" }), "the plugin's on/off switch").toBeEnabled();
  await expect(form.getByRole("radio", { name: "Log" })).toBeEnabled();

  await second.getByLabel("Chat id").focus();
  held(false); // the request fails: nothing is known, and the edits are as they were
  await expect(form.getByText("Saving…")).toHaveCount(0);
  for (const c of controls) await expect(c).toBeEnabled();
  await expect(form.getByLabel("Calendar address")).toHaveValue("https://calendar.example/two");
  await expect(second.getByLabel("Chat id"), "the focus the person put elsewhere stays").toBeFocused();
  await expect(form.getByLabel("Minutes between checks")).toHaveValue("7");
  await expect(form.getByRole("switch", { name: "Include stopped projects" })).toHaveAttribute("aria-checked", "false");
  await expect(form).toContainText("Cleared when you save");
  await expect(form).toContainText("Maybe not saved");
  expect((await file(request, "form")).minutes, "nothing was saved").toBeUndefined();

  await form.getByLabel("Minutes between checks").press("Enter");
  await expect.poll(() => sent).toBe(2);
  for (const c of controls) await expect(c).toBeDisabled();
  held(true);
  await expect(form.getByText("Saving…")).toHaveCount(0);
  await expect(form.getByText(/^Saved /)).toBeVisible();
  await expect(form.getByLabel("Minutes between checks"), "the focus returns to where it was").toBeFocused();
  for (const c of controls.slice(0, 4)) await expect(c, "enabled after the answer").toBeEnabled();
  await expect(form.getByLabel("Minutes between checks")).toHaveValue("7");
  await expect(form.getByRole("switch", { name: "Include stopped projects" })).toHaveAttribute("aria-checked", "false");
});

test("a secret is replaced, cancelled and cleared, and no stored one reaches the page", async ({ page, request }) => {
  await plugins(request, "form");
  const bodies: Promise<string>[] = [];
  page.on("response", (r) => { if (r.url().includes("/api/plugins")) bodies.push(r.text().catch(() => "")); });
  await open(page, "form");
  const form = row(page, "form");
  const token = form.getByLabel("Bot token", { exact: true });
  await expect(form.getByText("obor never shows a stored secret")).toHaveCount(2);
  await expect(form.getByRole("button", { name: "Clear Bot token" }), "a required one has no Clear").toHaveCount(0);

  await form.getByRole("button", { name: "Replace Bot token…" }).click();
  await expect(token).toBeFocused();
  await expect(form).toContainText("The stored one stays until you save");
  await token.fill("typed-1");
  await expect(token).toHaveAttribute("type", "password");
  await form.getByRole("button", { name: "Show Bot token" }).click();
  await expect(token).toHaveAttribute("type", "text");
  await form.getByRole("button", { name: "Cancel replacing Bot token" }).click();
  await expect(token).toHaveCount(0);
  await expect(form.getByRole("button", { name: "Save and restart" }), "cancelled: no edit").toBeDisabled();

  await form.getByRole("button", { name: "Replace Bot token…" }).click();
  await token.fill("typed-2");
  await form.getByRole("button", { name: "Clear Private key" }).click();
  await expect(form).toContainText("2 unsaved changes");
  await form.getByRole("button", { name: "Save and restart" }).click();
  await expect(form.getByText(/^Saved /)).toBeVisible();
  const saved = await file(request, "form");
  expect(saved.token).toEqual({ secret: "typed-2" });
  expect(saved).not.toHaveProperty("key");
  await expect(form.getByRole("button", { name: "Replace Bot token…" })).toBeVisible();
  await expect(form.getByLabel("Private key", { exact: true })).toHaveValue("");

  await form.getByRole("radio", { name: "Log" }).click();
  await expect(form.getByLabel("Log of form")).toContainText("following 6 projects");
  const all = (await Promise.all(bodies)).join("\n") + (await page.content());
  expect(bodies.length, "the precondition: answers were read").toBeGreaterThan(2);
  for (const secret of ["stored-key", "typed-1", "typed-2"]) expect(all).not.toContain(secret);
});

test("a pasted secret with a line break is refused with the command that keeps it", async ({ page, request, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await plugins(request, "form");
  await open(page, "form");
  const form = row(page, "form");
  await form.getByRole("button", { name: "Replace Private key…" }).click();
  await page.evaluate(() => navigator.clipboard.writeText("BEGIN\nabc\nEND"));
  await page.keyboard.press("ControlOrMeta+V");
  await expect(form.getByText("This has line breaks, which this box would lose.")).toBeVisible();
  await expect(form.getByLabel("Private key", { exact: true })).toHaveValue("");
  await form.getByRole("button", { name: "Copy obor plugin set form key <" }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText()), "without the placeholder").toBe("obor plugin set form key < ");
});

test("the switch turns a plugin off and on, and its settings stay", async ({ page, request }) => {
  await plugins(request, "form");
  await page.goto(`${backend()}/#/settings`);
  const form = row(page, "form");
  const toggle = form.getByRole("switch", { name: "form" });
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  const before = await file(request, "form");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-checked", "false");
  await expect(form, "the supervisor still ends it").toHaveAttribute("data-state", "stopping");
  await record(request, "form", "disabled");
  await expect(form).toHaveAttribute("data-state", "disabled");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(form).toContainText("starting");
  await record(request, "form", "running");
  await expect(form).toContainText(/since \d\d:\d\d today/);
  expect(await file(request, "form")).toEqual(before);
});

test("the log follows, and stops at a scroll up and at Pause", async ({ page, request }) => {
  await plugins(request, "form");
  await log(request, "form", Array.from({ length: 80 }, (_, i) => `line ${i}`).join("\n") + "\n");
  await open(page, "form", "/log");
  const box = page.getByLabel("Log of form");
  const atEnd = () => box.evaluate((e) => e.scrollHeight - e.clientHeight - e.scrollTop < 8);
  await expect(box).toContainText("send failed: 401, token •••");
  expect(await atEnd()).toBe(true);
  await log(request, "form", "line new\n");
  await expect(box).toContainText("line new");
  await expect.poll(atEnd, { message: "it follows" }).toBe(true);

  await box.hover();
  await page.mouse.wheel(0, -300);
  await expect(row(page, "form").getByRole("button", { name: "Follow" })).toBeVisible();
  const at = await box.evaluate((e) => e.scrollTop);
  await log(request, "form", "line while reading\n");
  await page.waitForTimeout(2500); // past a read's interval
  await expect(box).not.toContainText("line while reading");
  expect(await box.evaluate((e) => e.scrollTop), "the lines under the reader stay").toBe(at);
  await row(page, "form").getByRole("button", { name: "Follow" }).click();
  await expect(box).toContainText("line while reading");
  await expect.poll(atEnd).toBe(true);

  await row(page, "form").getByRole("button", { name: "Pause" }).click();
  await log(request, "form", "line while paused\n");
  await page.waitForTimeout(2500);
  await expect(box).not.toContainText("line while paused");
});

test("each state has its words and what to do; the four that need the owner are counted, and only needs settings is open", async ({ page, request }) => {
  await plugins(request, "states");
  await page.goto(`${backend()}/#/settings`);
  const says: Record<string, string[]> = {
    running: ["running", "today"], restarting: ["exit 1 at", "starts again in"], stopping: ["stopping"], disabled: ["disabled"],
    "needs-settings": ["needs settings", "Chat id is not set", "1 required setting is empty.", "Save and start"],
    "cannot-start": ["bun is not on obor web's PATH", "bun is not on obor web's PATH; directories /usr/bin, /bin, /usr/sbin, /sbin; "],
    "another-obor": ["it needs obor 99.0.0 or later"],
    failing: ["exit 1, 7 restarts · tries again every 60 s", "Last line: Unauthorized: the bot token was refused"],
    changed: ["3 files differ from 3f9c2ab · not started", "obor plugin update changed"],
  };
  for (const [name, texts] of Object.entries(says)) {
    await expect(row(page, name)).toBeVisible();
    for (const text of texts) await expect(row(page, name)).toContainText(text);
  }
  await expect(page.locator("[data-plugin]")).toHaveCount(Object.keys(says).length);
  await expect(page.getByRole("button", { name: /^Done, / })).toHaveCount(1);
  await expect(page.getByRole("navigation", { name: "On this page" })).toContainText("5 need you");
  await row(page, "failing").getByRole("button", { name: "Show the log" }).click();
  await expect(row(page, "failing")).toContainText("Nothing written yet.");
  await row(page, "running").getByRole("button", { name: "Open, running" }).click();
  await row(page, "running").getByRole("radio", { name: "Manage" }).click();
  await expect(row(page, "running")).toContainText("3f9c2ab1d04e · 18 Dec 2026");
  await expect(row(page, "running").getByRole("button", { name: /^Copy / })).toHaveCount(3);
  await row(page, "failing").getByRole("radio", { name: "Manage" }).click();
  await expect(row(page, "failing")).toContainText("No fixed version.");
  await expect(row(page, "failing").getByRole("button", { name: "Copy obor plugin update failing" })).toHaveCount(0);
});

test("no plugin, a list that does not load, and an obor web that does not run them", async ({ page, request }) => {
  await page.goto(`${backend()}/#/settings`);
  const section = page.getByRole("region", { name: "Plugins" });
  await expect(section).toContainText("Add your first plugin");
  await plugins(request, "broken");
  await expect(section).toContainText("The plugin list does not load.");
  await expect(section).toContainText("plugins.json");
  await expect(section).toContainText("Plugins that run keep running.");
  await expect(page.getByRole("switch", { name: "A project is idle" }), "the rest of the page works").toBeEnabled();
  await plugins(request, "other");
  await expect(section).toContainText("Another obor web runs the plugins (pid 4121). Changes here reach it.");
});

test("somebody else's text stays text: no markup, its own direction, the author's words labelled", async ({ page, request }) => {
  await plugins(request, "odd");
  await page.goto(`${backend()}/#/settings`);
  const odd = page.locator("[data-plugin]");
  await expect(odd).toContainText("<b>Important</b> see [our site](https://example.com) for help");
  await expect(odd.locator("b, a[href*='example.com']")).toHaveCount(0);
  await expect(odd).toContainText("This setting has no title; obor shows its key");
  await expect(odd).toContainText("Not set · goes to this plugin, not to obor");
  for (const text of ["عنوان الخادم", "obor needs your macOS password"]) {
    const reason = odd.locator(".reason bdi", { hasText: text });
    await expect(reason, "the author's title is isolated in obor's reason").toHaveCount(1);
  }
});

for (const set of ["form", "states", "odd", "broken", "other", "none"]) {
  test(`${set}: nothing scrolls sideways at 390 px, and the buttons and fields are 44 px high`, async ({ page, request }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await plugins(request, set);
    await page.goto(`${backend()}/#/settings`);
    const section = page.getByRole("region", { name: "Plugins" });
    await expect(section.getByRole("button", { name: "Copy obor plugin add" })).toBeVisible();
    const closed = section.getByRole("button", { name: /^Open, / });
    for (let left = await closed.count(); left > 0; left--) {
      await closed.first().click(); // it is then no closed row
      await expect(closed).toHaveCount(left - 1);
    }
    const rows = await page.locator("[data-plugin]").count();
    await expect(section.getByRole("radio", { name: "Settings" }), "every row is open").toHaveCount(rows);
    expect(await sideways(page)).toEqual({ page: 390, wide: [] });
    const low = await section.locator("button:not([role=switch], [role=radio]), input:not([aria-hidden])").evaluateAll((all) =>
      all.filter((e) => e.getClientRects().length && e.getBoundingClientRect().height < 44).map((e) => e.getAttribute("aria-label") || e.textContent));
    expect(low).toEqual([]);
    for (const tab of ["Log", "Manage"]) {
      for (const r of await section.getByRole("radio", { name: tab }).all()) await r.click();
      await expect(section.getByRole("radio", { name: tab, checked: true })).toHaveCount(rows);
      expect(await sideways(page), tab).toEqual({ page: 390, wide: [] });
    }
  });
}

test("a long choice is cut in its box and whole in the list at 390 px", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await plugins(request, "odd");
  await page.goto(`${backend()}/#/settings`);
  const choice = page.getByRole("combobox", { name: "region" });
  await choice.click();
  const option = page.getByRole("option", { name: /^EU-WEST-1/ });
  await expect(option).toBeVisible();
  const whole = await option.evaluate((e) => ({ over: e.scrollWidth - e.clientWidth, right: e.getBoundingClientRect().right <= innerWidth }));
  expect(whole).toEqual({ over: 0, right: true });
});

test("a long form's foot sticks to the window's bottom while it has edits", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 600 });
  await plugins(request, "form");
  await open(page, "form");
  const save = row(page, "form").getByRole("button", { name: "Save and restart" });
  await expect(save).not.toBeInViewport();
  await row(page, "form").getByLabel("Calendar address").fill("x");
  await expect(save).toBeInViewport({ ratio: 1 });
});
