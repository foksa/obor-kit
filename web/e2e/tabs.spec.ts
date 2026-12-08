// Flow 4, three open tabs: each agent console holds two streams (its agent's and the list feed), and Chrome keeps six
// connections per host, so three tabs hold them all and a write from any of them would wait. A hidden tab lets its
// streams go after the grace (lib/client.ts HIDDEN_GRACE_MS, 5 s): with two of the three hidden past it, a write from
// the third goes out within a second.
import { expect, open, scripted, streams, test, writesWhen } from "./kit";
import type { Page } from "@playwright/test";

const GRACE_MS = 5000;

// hide makes page hidden as a background tab is: its visibility state and the event the page follows.
async function hide(page: Page) {
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "hidden" });
    Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
    document.dispatchEvent(new Event("visibilitychange"));
  });
}

test("two tabs hidden past the grace: a write from the third goes out within 1 s", async ({ context, request }) => {
  test.setTimeout(60_000);
  const s = await scripted(request, "chat");
  await expect.poll(() => streams(request), { message: "no stream open before the tabs" }).toBe(0);
  const tabs: Page[] = [];
  for (let i = 0; i < 3; i++) {
    const tab = await context.newPage();
    await open(tab, s, "history");
    await expect(tab.getByRole("textbox", { name: "Prompt " + s.agent })).toBeVisible();
    tabs.push(tab);
  }
  await expect.poll(() => streams(request), { message: "three consoles hold six streams" }).toBe(6);

  await hide(tabs[0]);
  await hide(tabs[1]);
  const hidden = Date.now();
  await expect.poll(() => streams(request), { message: "the hidden tabs let their streams go", timeout: GRACE_MS + 5000 })
    .toBe(2);
  expect(Date.now() - hidden, "not before the grace").toBeGreaterThanOrEqual(GRACE_MS - 500);

  await tabs[2].getByRole("textbox", { name: "Prompt " + s.agent }).fill("hi");
  const send = tabs[2].getByRole("button", { name: "Send", exact: true });
  await expect(send).toBeEnabled();
  const pressed = Date.now();
  await send.click();
  const [w] = await writesWhen(request, s, 1);
  expect([w.method, w.req.note]).toEqual(["owner_prompt", "hi"]);
  expect(w.at - pressed, "the write reached serve within 1 s of the press").toBeLessThan(1000);
});
