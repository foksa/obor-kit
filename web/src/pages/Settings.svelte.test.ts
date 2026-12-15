import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import type { SettingsAnswer } from "../client/types";
import { browserOffset } from "../lib/settings";
import Settings from "./Settings.svelte";
import { flush, json, stubBrowser } from "../ui/testkit";

// The Settings page in jsdom on a stubbed /api/settings: a file that does not load shows its error card and no control
// or value, the host's zone is named where the browser's offset differs, and the click choice shows only where a click
// on a note follows it (macOS).

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.unstubAllGlobals();
});

const DEFS = {
  notifications: {
    kinds: { needs_you: true, dialog: true, lead_asks: false, idle: false, restart_failed: true },
    lead_handles_needs: true, wait_delay: 60, click: "terminal" as const,
  },
};

const answer = (a: Partial<SettingsAnswer>): SettingsAnswer => ({
  path: "/home/o/.obor/settings.json", rev: "r1", warnings: [], unreadable: false, settings: {}, defaults: DEFS,
  projects: [{ name: "pj", stopped: false, state: { muted: false, mute_until: 0, kinds: DEFS.notifications.kinds } }],
  left_behind: [], quiet: { now: false }, zone: "CET", offset: browserOffset(), mute_choices: [],
  notify: { backend: "app", capable: true }, click_focus: true, ...a,
});

async function render(a: SettingsAnswer) {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url === "/api/settings") return json(200, a);
    throw new Error("unexpected " + url);
  }));
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(Settings, { target, props: {} });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  for (let i = 0; i < 5 && !target.querySelector(".head"); i++) {
    await new Promise((r) => setTimeout(r, 0));
    await flush();
  }
  expect(target.querySelector(".head"), "precondition: the answer is shown").not.toBeNull();
  return target;
}

describe("the Settings page", () => {
  test("a file that does not load: the error card says what the serves follow, and no switch, kind, mute or left-behind row shows", async () => {
    const t = await render(answer({
      unreadable: true, error: "obor: /home/o/.obor/settings.json is not valid JSON", settings: null, defaults: null,
      projects: [{ name: "pj", stopped: false, state: null }, { name: "old", stopped: true, state: null }],
      left_behind: null, quiet: null, mute_choices: null,
    }));
    const head = t.querySelector(".head")!;
    expect(head.querySelector("h2")?.textContent).toBe("settings.json does not load");
    expect(head.querySelector("p")?.textContent).toBe(
      "obor: /home/o/.obor/settings.json is not valid JSON. Running serves keep the last settings they read. " +
      "A serve that starts before the file is fixed uses the defaults. Fix the file by hand.");
    expect(t.textContent).toContain("/home/o/.obor/settings.json");
    expect(t.querySelectorAll('[role="switch"], [role="checkbox"]').length).toBe(0);
    expect(t.querySelector("#kinds-h, #delay-h, #quiet-h")).toBeNull();
    const rows = [...t.querySelectorAll("[data-project]")];
    expect(rows.map((r) => [...r.querySelectorAll(".pname > *")].map((e) => e.textContent))).toEqual([["pj"], ["old", "stopped"]]);
    expect(rows.map((r) => r.querySelector(".pmain")?.children.length), "a row is its name alone").toEqual([1, 1]);
    expect([...t.querySelectorAll("button")].map((b) => b.textContent?.trim())).toEqual(["Send a test note"]);
    expect(t.querySelector(".left")).toBeNull();
  });

  test("the host's zone is named on the head card and beside quiet From and To where the browser's offset differs", async () => {
    const t = await render(answer({ offset: browserOffset() + 3600 }));
    expect(t.querySelector(".head .zone")?.textContent).toBe("host time, CET");
    expect(t.querySelector(".qzone")?.textContent).toBe("host time, CET");
  });

  test("the 'only when no lead is running' checkbox is found by role and name", async () => {
    const t = await render(answer({}));
    expect(t.querySelector("#kinds-h"), "precondition: the kinds section shows").not.toBeNull();
    const boxes = [...t.querySelectorAll('[role="checkbox"][aria-label="only when no lead is running"]')];
    expect(boxes.length, "one checkbox named by its visible text").toBe(1);
  });

  test("the same offset: no zone label anywhere", async () => {
    const t = await render(answer({}));
    expect(t.querySelector("#quiet-h"), "precondition: the quiet hours show").not.toBeNull();
    expect(t.textContent).not.toContain("host time");
  });

  test("the click choice: on macOS its two segments, the terminal checked by default; elsewhere no row", async () => {
    const t = await render(answer({}));
    expect(t.querySelector("#delay-h"), "precondition: the controls show").not.toBeNull();
    const group = t.querySelector('[aria-label="A click on a note opens"]');
    expect(group, "the row shows where clicks follow it").not.toBeNull();
    const radios = [...group!.querySelectorAll('[role="radio"]')];
    expect(radios.map((r) => r.textContent?.trim())).toEqual(["the terminal", "obor web"]);
    expect(radios.map((r) => r.getAttribute("aria-checked"))).toEqual(["true", "false"]);
    expect(t.textContent).toContain("Falls back to obor web when the terminal cannot be focused.");
    cleanup?.();
    const linux = await render(answer({ click_focus: false }));
    expect(linux.querySelector("#delay-h"), "precondition: the controls show").not.toBeNull();
    expect(linux.querySelector("#click-h")).toBeNull();
    expect(linux.querySelector('[aria-label="A click on a note opens"]')).toBeNull();
  });
});
