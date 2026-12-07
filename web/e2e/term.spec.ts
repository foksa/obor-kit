// The Terminal view on the scripted pane: obor web's socket paints the script's frame as the pane's screen, and what is
// typed in it reaches the pane (serve's record: a write of method term) and moves the script, whose next frame the
// socket paints.
import { expect, open, record, scripted, test, writesWhen } from "./kit";
import type { Page } from "@playwright/test";

// paints is the text of every binary message the page's terminal socket gets, in order (the pane's bytes).
function paints(page: Page): string[] {
  const got: string[] = [];
  const text = new TextDecoder();
  page.on("websocket", (ws) => {
    if (!ws.url().includes("/api/v1/agent/term")) return;
    ws.on("framereceived", (f) => {
      if (typeof f.payload !== "string") got.push(text.decode(f.payload));
    });
  });
  return got;
}

test("Terminal: the step's frame is painted; Down on the key bar is serve's term write {keys: [down]}, and the next step's frame is painted", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  const got = paints(page);
  await open(page, s, "term");
  const view = page.locator(".term-view");
  await expect(view).toHaveAttribute("data-state", "live");
  await expect.poll(() => got.at(-1) ?? "", { message: "the first paint: the highlight on Red" }).toContain("❯ 1. Red");
  expect((await record(request, s)).writes, "nothing typed before the key").toEqual([]);

  await page.getByRole("button", { name: "Keys", exact: true }).click();
  await page.getByRole("toolbar", { name: "Keys" }).getByRole("button", { name: "Down", exact: true }).click();
  const [w] = await writesWhen(request, s, 1);
  expect(w.method).toBe("term");
  expect(w.req.keys).toEqual(["down"]);
  expect(w.step, "typed at the first step").toBe(0);
  await expect.poll(() => got.at(-1) ?? "", { message: "the repaint: the highlight on Green" }).toContain("❯ 2. Green");
  expect((await record(request, s)).step, "the script moved by the key").toBe(1);
});
