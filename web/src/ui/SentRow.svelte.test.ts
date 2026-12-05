import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, test } from "vitest";
import SentRow from "./SentRow.svelte";

// SentRow in jsdom: the owner's answers and starts worded as a person reads them.

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
});

function render(props: Record<string, unknown>) {
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(SentRow, { target, props: { at: 1_765_000_000, ...props } as never });
  flushSync();
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  return target;
}

describe("SentRow", () => {
  test("an answer is worded with its keys as the keypad shows them and its text's length, never its text", () => {
    const row = render({ verb: "answer", keys: ["down", "enter", "2"], len: 4, outcome: "ANSWERED pj-a (down, enter, 2)" });
    expect(row.querySelector(".sent"), "precondition: the row renders").not.toBeNull();
    expect(row.querySelector(".verb")?.textContent).toBe("answered: ↓ Enter 2");
    expect(row.querySelector(".len")?.textContent, "its text's length").toBe("4 characters");
    expect(row.querySelector(".stext"), "no text shown").toBeNull();
    expect(row.querySelector(".outcome")?.textContent).toBe("ANSWERED pj-a (down, enter, 2)");
  });

  test("a start is worded started, a fresh one started fresh", () => {
    const plain = render({ verb: "start", source: "cli" });
    expect(plain.querySelector(".verb")?.textContent).toBe("started");
    expect(plain.querySelector(".source")?.textContent).toBe("from cli");
    cleanup?.();
    const fresh = render({ verb: "start", fresh: true });
    expect(fresh.querySelector(".verb")?.textContent).toBe("started fresh");
  });

  test("the other verbs keep their word", () => {
    expect(render({ verb: "interrupt" }).querySelector(".verb")?.textContent).toBe("interrupt");
  });
});
