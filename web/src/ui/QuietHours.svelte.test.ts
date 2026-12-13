import { settle } from "@ui-sdk/core/testing";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test } from "vitest";
import QuietHours from "./QuietHours.svelte";

// QuietHours in jsdom: a switch and From and To (no weekday controls), the switch keeping the times, and a time that is
// partial or equal to the other refused in its field.

beforeAll(() => {
  Element.prototype.getAnimations = () => [];
  Element.prototype.scrollIntoView = function () {};
});

type Period = { enabled: boolean; from: string; to: string };

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

async function render(p: Period, disabled = false) {
  const changes: Period[] = [];
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(QuietHours, { target, props: { ...p, disabled, onchange: (x: Period) => changes.push(x) } });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  flushSync();
  await settle();
  const sw = target.querySelector<HTMLElement>('[role="switch"]');
  expect(sw, "the switch").not.toBeNull();
  const field = (name: string) => target.querySelector<HTMLElement>(`[role="group"][aria-label="${name}"]`)!;
  const spins = (name: string) => [...field(name).querySelectorAll<HTMLInputElement>('[role="spinbutton"]')];
  return { target, sw: sw!, field, spins, changes };
}

const flush = async () => { flushSync(); await settle(); };
async function key(el: Element, k: string) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  await flush();
}

describe("QuietHours", () => {
  test("is the switch named Quiet hours and a From and a To field, nothing for weekdays", async () => {
    const { target, sw, field } = await render({ enabled: true, from: "22:00", to: "08:00" });
    expect(sw.getAttribute("aria-label")).toBe("Quiet hours");
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(field("Quiet from")).not.toBeNull();
    expect(field("Quiet to")).not.toBeNull();
    expect(target.querySelectorAll('[role="switch"], [role="checkbox"]').length).toBe(1);
    expect(target.textContent).toContain("At 08:00, one note per project");
  });

  test("turning it off keeps the times; off, the times are disabled", async () => {
    const on = await render({ enabled: true, from: "22:00", to: "08:00" });
    on.sw.click();
    await flush();
    expect(on.changes).toEqual([{ enabled: false, from: "22:00", to: "08:00" }]);
    cleanup?.();
    cleanup = undefined;
    const off = await render({ enabled: false, from: "21:30", to: "06:00" });
    for (const s of [...off.spins("Quiet from"), ...off.spins("Quiet to")]) {
      expect(s.disabled || s.getAttribute("aria-disabled") === "true").toBe(true);
    }
    off.sw.click();
    await flush();
    expect(off.changes).toEqual([{ enabled: true, from: "21:30", to: "06:00" }]);
  });

  test("a new From commits the whole period", async () => {
    const { spins, changes } = await render({ enabled: true, from: "22:00", to: "08:00" });
    spins("Quiet from")[0].focus();
    await key(spins("Quiet from")[0], "ArrowUp");
    await key(spins("Quiet from")[0], "Enter");
    expect(changes).toEqual([{ enabled: true, from: "23:00", to: "08:00" }]);
  });

  test("a To equal to From changes nothing and says why in its field", async () => {
    const { field, spins, changes } = await render({ enabled: true, from: "09:00", to: "08:00" });
    spins("Quiet to")[0].focus();
    await key(spins("Quiet to")[0], "ArrowUp");
    await key(spins("Quiet to")[0], "Enter");
    expect(changes).toEqual([]);
    expect(field("Quiet to").parentElement?.querySelector('[role="status"]')?.textContent).toBe("From and To must differ");
  });

  test("disabled: the switch and both fields are disabled", async () => {
    const { sw, spins } = await render({ enabled: true, from: "22:00", to: "08:00" }, true);
    expect(sw.hasAttribute("data-disabled")).toBe(true);
    for (const s of [...spins("Quiet from"), ...spins("Quiet to")]) {
      expect(s.disabled || s.getAttribute("aria-disabled") === "true").toBe(true);
    }
  });
});
