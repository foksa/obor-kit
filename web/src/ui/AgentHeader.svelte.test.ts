import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createClient } from "../client/api";
import { writeTo } from "../client/session";
import type { AgentRow } from "../client/types";
import { tick } from "../lib/clock.svelte";
import AgentHeader from "./AgentHeader.svelte";
import { reflowSaved, type Screen } from "./ScreenView.svelte";
import { button, can, click, flush, lead, ok, serve, stubBrowser, workerOn } from "./testkit";

// AgentHeader in jsdom: the status line in words (role, task chip, lane, status with its age, staleness), Interrupt
// only while the agent works or waits, one click with a mouse and two taps on a touch screen.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

async function render(
  row: AgentRow | null,
  extra: { lane?: string; stale?: string; screen?: Screen; reflow?: boolean; show?: boolean; blocked?: boolean; cells?: number } = {},
) {
  let ids = 0;
  const props = $state({
    project: "pj", agent: row?.name || "pj-lead", row, write: writeTo(createClient(), "pj"), newId: () => `id-${++ids}`,
    ...extra,
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(AgentHeader, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return { target, props };
}

const words = (t: Element) => t.querySelector(".words")?.textContent;

// The probe's saved reads (as ScreenView.svelte.test.ts).
const samples = import.meta.glob("../lib/testdata/screens/herdr-opencode-working.{ansi,txt}", {
  query: "?raw", import: "default", eager: true,
}) as Record<string, string>;
const opencode = (): Screen => ({
  text: samples["../lib/testdata/screens/herdr-opencode-working.txt"], styled: samples["../lib/testdata/screens/herdr-opencode-working.ansi"],
  format: "ansi", chrome: { from: 33, to: 40, draft: "" },
});

// copied opens the ⋯ menu and takes Copy screen, giving what the clipboard got.
async function copied(target: Element, writeText: ReturnType<typeof vi.fn>): Promise<string> {
  await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
  await click([...document.querySelectorAll<HTMLElement>("[data-slot='menu-item']")].find((e) => e.textContent?.trim() === "Copy screen"), "Copy screen");
  return writeText.mock.lastCall?.[0] as string;
}

describe("AgentHeader", () => {
  test("the status line: role, task chip and lane, the status in words with its age, and a stale status read", async () => {
    stubBrowser();
    tick.now = 1000;
    const { target, props } = await render({ ...workerOn("T-07"), since: 880 }, { lane: "L-02" });
    expect(target.querySelector("h1")?.textContent).toBe("pj-l1");
    expect(target.querySelector(".sline a.chip")?.getAttribute("href")).toBe("#/t/pj/T-07");
    expect(target.querySelector(".sline")?.textContent).toContain("worker");
    expect(target.querySelector(".sline")?.textContent).toContain("lane L-02");
    expect(words(target)).toBe("working 2m");
    props.row = { ...lead({}, "blocked"), since: 960 };
    await flush();
    expect(words(target)).toBe("waiting for you 40s");
    props.row = { ...lead({}), status: undefined };
    await flush();
    expect(words(target)).toBe("not running");
    expect(target.textContent).not.toContain("status stale");
    props.stale = "serve went away";
    await flush();
    expect(target.textContent).toContain("status stale: serve went away");
  });

  test.each([
    ["idle", lead({ interrupt: true }), false],
    ["working", lead({ interrupt: true }, "working"), true],
    ["blocked at a dialog", lead({ interrupt: true }, "blocked"), true],
    ["working, no interrupt verb", lead({ prompt: true }, "working"), false],
    ["a worker on its task", workerOn("T-01"), true],
    ["the integrator", { name: "pj-integrator", role: "integrator", status: "working", can: can({}) }, false],
  ] as [string, AgentRow, boolean][])("Interrupt shows while it can and the agent works or waits: %s", async (_, row, shown) => {
    stubBrowser();
    const { target } = await render(row);
    expect(!!button(target, "Interrupt")).toBe(shown);
  });

  test("the ⋯ menu says how the screen is read, above Copy screen", async () => {
    stubBrowser();
    const { target } = await render(lead({}), { screen: { text: "a", styled: "\x1b[1ma", format: "vt" } });
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    const label = document.querySelector("[data-slot='menu-group-label']");
    expect(label?.textContent).toBe("Screen: styled");
    expect(label?.parentElement?.textContent).toContain("Copy screen");
  });

  test("Copy screen writes the shown rows: those above the hidden input area, every row once shown or at a dialog", async () => {
    stubBrowser();
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const screen: Screen = { text: "out\nmore\n───\n❯ draft\n───\nstatus", styled: "", format: "text", chrome: { from: 2, to: 6, draft: "draft" } };
    const { target, props } = await render(lead({}), { screen });
    const copy = async () => {
      await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
      await click([...document.querySelectorAll<HTMLElement>("[data-slot='menu-item']")].find((e) => e.textContent?.trim() === "Copy screen"), "Copy screen");
    };
    await copy();
    expect(writeText).toHaveBeenLastCalledWith("out\nmore");
    props.show = true;
    await flush();
    await copy();
    expect(writeText).toHaveBeenLastCalledWith(screen.text);
    props.show = false;
    props.blocked = true;
    await flush();
    await copy();
    expect(writeText).toHaveBeenLastCalledWith(screen.text);
    expect(writeText).toHaveBeenCalledTimes(3);
  });

  test("Copy screen with reflow on and a narrow block copies a paragraph as one line: the broken URL whole, its gutter once", async () => {
    stubBrowser();
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const screen = opencode();
    expect(screen.text, "precondition: the sample breaks the URL over two rows").toContain("[probe](https://\n  ┃  example.com/sc-probe)");
    const { target } = await render(lead({}), { screen, reflow: true, cells: 50 });
    const got = (await copied(target, writeText)).split("\n");
    expect(got).toContain(
      "  ┃  Reply with only this, as Markdown: the letters SCL followed by the result of 2+3, then the link " +
        "[probe](https://example.com/sc-probe), then the file path .obor/config.json",
    );
    expect(got.join("\n")).not.toContain("https://\n");
    expect(got.join("\n"), "the hidden input area is left out").not.toContain("OpenCode Go");
    const rows = screen.text.split("\n");
    expect(rows[6].trim(), "precondition: row 6 is a gutter-only row").toBe("┃");
    expect(got[4], "rows 4-5 are line 4").toContain("[probe](https://example.com/sc-probe)");
    expect(got[4].split("┃"), "its gutter once").toHaveLength(2);
    expect(got[5], "a row that stays a row is its row: the gutter-only row after the prompt").toBe(rows[6]);
  });

  test.each([
    ["reflow off on a narrow block", false, 50],
    ["reflow on, a block as wide as the screen", true, 300],
    ["reflow on, the block not measured", true, 0],
  ])("Copy screen copies the rows: %s", async (_, reflow, cells) => {
    stubBrowser();
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const screen = opencode();
    const { target } = await render(lead({}), { screen, reflow, cells });
    expect(await copied(target, writeText)).toBe(screen.text.split("\n").slice(0, 33).join("\n"));
  });

  test("the ⋯ menu's Show its input box switch is there while the screen has one, and binds show", async () => {
    stubBrowser();
    const switchItem = () =>
      [...document.querySelectorAll<HTMLElement>("[data-slot='menu-checkbox-item']")].find((e) => e.textContent?.includes("Show its input box"));
    const { target, props } = await render(lead({}), { screen: { text: "a\nb", styled: "", format: "text" }, show: false });
    const trigger = () => target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined;
    await click(trigger(), "the ⋯ trigger");
    expect(document.querySelector("[data-slot='menu-checkbox-item']"), "precondition: the menu is open").not.toBeNull();
    expect(switchItem(), "no input box: no switch").toBeUndefined();
    await click(trigger(), "the ⋯ trigger");
    expect(document.querySelector("[data-slot='menu-checkbox-item']"), "precondition: the menu is closed").toBeNull();
    props.screen = { text: "a\nb", styled: "", format: "text", chrome: { from: 1, to: 2, draft: "" } };
    await flush();
    await click(trigger(), "the ⋯ trigger");
    expect(switchItem()?.getAttribute("aria-checked")).toBe("false");
    await click(switchItem(), "Show its input box");
    expect(props.show).toBe(true);
  });

  test("the ⋯ menu's Reflow paragraphs switch, on by default, turns reflow off and this browser keeps the choice", async () => {
    stubBrowser();
    localStorage.removeItem("obor-reflow");
    expect(reflowSaved(), "nothing kept: on").toBe(true);
    const { target, props } = await render(lead({}), { reflow: true });
    await click(target.querySelector<HTMLElement>("[aria-label='More for pj-lead']") ?? undefined, "the ⋯ trigger");
    const item = [...document.querySelectorAll<HTMLElement>("[data-slot='menu-checkbox-item']")].find((e) =>
      e.textContent?.includes("Reflow paragraphs"),
    );
    expect(item?.getAttribute("aria-checked")).toBe("true");
    await click(item, "Reflow paragraphs");
    try {
      expect(props.reflow).toBe(false);
      expect(localStorage.getItem("obor-reflow")).toBe("off");
      expect(reflowSaved()).toBe(false);
    } finally {
      localStorage.removeItem("obor-reflow");
    }
  });

  test("with a mouse one click interrupts", async () => {
    stubBrowser();
    const sent = serve(ok("INTERRUPTED pj-lead"));
    const { target } = await render(lead({ interrupt: true }, "working"));
    await click(button(target, "Interrupt"), "Interrupt");
    expect(sent).toEqual([{ url: "/api/v1/agent/interrupt", body: { project: "pj", agent: "pj-lead", call_id: "id-1" } }]);
  });

  test("on a touch screen the first tap arms Interrupt for 3 s, the second sends; an armed one lapses", async () => {
    stubBrowser((q) => q.includes("pointer: coarse"));
    const sent = serve(ok("INTERRUPTED pj-lead"));
    const { target } = await render(lead({ interrupt: true }, "working"));
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    button(target, "Interrupt").click();
    flushSync();
    expect(sent, "the first tap sends nothing").toEqual([]);
    expect(button(target, "Tap again to interrupt")?.hasAttribute("data-armed")).toBe(true);
    vi.advanceTimersByTime(3000);
    flushSync();
    expect(button(target, "Interrupt"), "lapsed").toBeDefined();
    button(target, "Interrupt").click();
    flushSync();
    button(target, "Tap again to interrupt").click();
    vi.useRealTimers();
    await flush();
    expect(sent.map((w) => w.url)).toEqual(["/api/v1/agent/interrupt"]);
    expect(button(target, "Interrupt"), "disarmed after sending").toBeDefined();
  });
});
