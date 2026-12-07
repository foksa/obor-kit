// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { followViewport } from "./viewport";

// followViewport on jsdom's document with a visual viewport stand-in: the console's height follows the keyboard only
// while a box has focus.

class FakeViewport extends EventTarget {
  height = 800;
  offsetTop = 0;
}

let stop: (() => void) | undefined;
afterEach(() => {
  stop?.();
  stop = undefined;
  document.body.replaceChildren();
});

function setup() {
  const vv = new FakeViewport();
  Object.defineProperty(window, "visualViewport", { value: vv, configurable: true });
  const box = document.body.appendChild(document.createElement("textarea"));
  const btn = document.body.appendChild(document.createElement("button"));
  stop = followViewport(window);
  return { vv, box, btn };
}

const vvh = () => document.documentElement.style.getPropertyValue("--vvh");
const vvt = () => document.documentElement.style.getPropertyValue("--vvt");

describe("followViewport", () => {
  it("sets the visual viewport's height and top while a box has focus, and follows its resizes", () => {
    const { vv, box } = setup();
    expect(vvh(), "no box focused: 100dvh").toBe("");
    vv.height = 420;
    vv.offsetTop = 30;
    box.focus();
    expect(vvh()).toBe("420px");
    expect(vvt()).toBe("30px");
    vv.height = 380;
    vv.dispatchEvent(new Event("resize"));
    expect(vvh(), "the keyboard grew").toBe("380px");
  });

  it("follows the keyboard while an editable element (the Terminal view's terminal) has focus", () => {
    const { vv, btn } = setup();
    const term = document.body.appendChild(document.createElement("div"));
    term.setAttribute("contenteditable", "true");
    term.tabIndex = 0;
    vv.height = 800;
    btn.focus();
    expect(vvh(), "a button has focus").toBe("");
    term.focus();
    expect(document.activeElement).toBe(term);
    vv.height = 430;
    vv.dispatchEvent(new Event("resize"));
    expect(vvh(), "the keyboard opened").toBe("430px");
  });

  it("clears both once focus leaves the box for something else, and on stop", () => {
    const { vv, box, btn } = setup();
    vv.height = 420;
    box.focus();
    expect(vvh()).toBe("420px");
    btn.focus();
    expect(vvh(), "a button has focus").toBe("");
    vv.dispatchEvent(new Event("resize"));
    expect(vvh(), "a resize with no box focused sets nothing").toBe("");
    box.focus();
    expect(vvh()).toBe("420px");
    stop!();
    stop = undefined;
    expect(vvh()).toBe("");
    expect(vvt()).toBe("");
  });
});
