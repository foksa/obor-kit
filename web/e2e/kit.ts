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

// Write is one write as serve got it: its method (answer, owner_prompt, ...; term: typed into the terminal view), the
// request (an answer's keys, text or action with the step the panel showed; a term write's keys, or its text and
// whether Enter followed), the step of the script it was taken at and when it arrived (unix ms).
export interface Write {
  method: string;
  req: {
    agent?: string;
    keys?: string[];
    text?: string;
    action?: string;
    digit?: number;
    step?: number;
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
// prompt box and the keys face).
export async function open(page: Page, s: Scripted, view?: "history"): Promise<void> {
  await page.goto(`${backend()}/#/a/${encodeURIComponent(s.project)}/${encodeURIComponent(s.agent)}${view ? "/" + view : ""}`);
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

// panelOf is the Answer panel's keys face on page.
export const panelOf = (page: Page) => page.getByRole("region", { name: "Answer the dialog" });

// moreKeys opens the keys face's More keys (the keypad and the dialog's exits) when it is closed, and is the face.
export async function moreKeys(page: Page) {
  const toggle = panelOf(page).getByRole("button", { name: "More keys" });
  if ((await toggle.getAttribute("aria-expanded")) !== "true") await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  return panelOf(page);
}

// clock is an "HH:MM" time as the page writes it.
export const clock = String.raw`\d\d:\d\d`;
