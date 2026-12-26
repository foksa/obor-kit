// The browser tests' kit: a scripted project of a named scenario on the backend (setup.ts), the agent's console
// opened on it, and the backend's record: the writes serve got, the script's step, and the open stream connections.
import { expect, type APIRequestContext, type Page } from "@playwright/test";

export { expect, test } from "@playwright/test";

// backend is the scripted backend's URL (setup.ts).
export function backend(): string {
  const url = process.env.WEB_E2E_URL;
  if (!url) throw new Error("WEB_E2E_URL is not set: run the tests through playwright.config.ts (make web-e2e)");
  return url;
}

export interface Scripted {
  project: string;
  agent: string;
}

// Write is one write as serve got it: its method (owner_prompt, ...; term: typed into the terminal view), the request
// (a prompt's text as note; a term write's keys, or its text and whether Enter followed), the step of the script it
// was taken at and when it arrived (unix ms).
export interface Write {
  method: string;
  req: {
    agent?: string;
    keys?: string[];
    text?: string;
    note?: string;
    source?: string;
    submit?: boolean;
  };
  step: number;
  at: number;
}

// scripted makes a new scripted project of scenario (internal/web's e2eScenario).
export async function scripted(request: APIRequestContext, scenario: string): Promise<Scripted> {
  const r = await request.post(`${backend()}/e2e/new`, { data: { scenario } });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as Scripted;
}

// open opens the agent's console of s in page, on its Terminal view (history: its History, where the slot shows the
// prompt box).
export async function open(page: Page, s: Scripted, view?: "history"): Promise<void> {
  await page.goto(`${backend()}/#/a/${encodeURIComponent(s.project)}/${encodeURIComponent(s.agent)}${view ? "/" + view : ""}`);
}

// insets simulates the screen's safe-area insets (a Home Screen app on an iPhone or iPad) on app.css's
// --sat/--sar/--sab/--sal, which the browsers here leave 0 (their env(safe-area-inset-*)).
export async function insets(page: Page, i: { [k in "--sat" | "--sar" | "--sab" | "--sal"]?: string }): Promise<void> {
  await page.evaluate((i) => { for (const [k, v] of Object.entries(i)) document.documentElement.style.setProperty(k, v); }, i);
}

// iosKeyboard is an iPhone's keyboard opening on the focused box: iOS leaves the page (the layout viewport, 100dvh)
// as it is and only the visual viewport shrinks to the screen above the keyboard, the --vvh the console follows
// (lib/viewport.ts). Neither browser here does that, so it waits for the focus to set --vvh, then sets it px shorter.
export async function iosKeyboard(page: Page, px: number): Promise<void> {
  const vvh = () => page.evaluate(() => document.documentElement.style.getPropertyValue("--vvh"));
  await expect.poll(vvh, { message: "the precondition: the focus set --vvh" }).not.toBe("");
  await page.evaluate((px) => document.documentElement.style.setProperty("--vvh", `${innerHeight - px}px`), px);
}

// record is what s's serve got so far and the script's step.
export async function record(request: APIRequestContext, s: Scripted): Promise<{ writes: Write[]; step: number }> {
  const r = await request.get(`${backend()}/e2e/writes?project=${encodeURIComponent(s.project)}`);
  expect(r.ok(), await r.text()).toBe(true);
  return await r.json();
}

// writesWhen waits until s's serve got n writes, and is them.
export async function writesWhen(request: APIRequestContext, s: Scripted, n: number): Promise<Write[]> {
  let got: Write[] = [];
  await expect.poll(async () => (got = (await record(request, s)).writes).length, { message: `${n} writes` }).toBe(n);
  return got;
}

// step moves s's script one step on with no write (a new frame).
export async function step(request: APIRequestContext, s: Scripted): Promise<number> {
  const r = await request.post(`${backend()}/e2e/step?project=${encodeURIComponent(s.project)}`);
  expect(r.ok(), await r.text()).toBe(true);
  return ((await r.json()) as { step: number }).step;
}

// streams is how many stream connections (agent streams and list feeds) are open on the backend now.
export async function streams(request: APIRequestContext): Promise<number> {
  const r = await request.get(`${backend()}/e2e/streams`);
  expect(r.ok(), await r.text()).toBe(true);
  return ((await r.json()) as { open: number }).open;
}

interface ShowFile { file: string; text?: string; base64?: string }

// show shows a file of project as an agent does (internal/shown's Put), or with more several images as one page: its
// page's id, revision and file's path. The same file again is the page's next revision. With scratch the file lies in a
// temp folder outside every project.
export async function show(
  request: APIRequestContext,
  b: ShowFile & { project: string; more?: ShowFile[]; title?: string; agent?: string; task?: string; ago?: number; scratch?: boolean },
): Promise<{ id: string; rev: number; path: string }> {
  const r = await request.post(`${backend()}/e2e/show`, { data: { agent: "pj-l1", ...b } });
  expect(r.ok(), await r.text()).toBe(true);
  return await r.json();
}

// shownURL is a shown page's address.
export const shownURL = (project: string, id: string) => `${backend()}/#/x/${encodeURIComponent(project)}/${id}`;
