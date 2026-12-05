import { describe, expect, test } from "vitest";
import { screenLine, type Screen } from "./screen";

// The screen's rules apart from the view that draws them: the facts line on how the screen is read.
describe("screenLine", () => {
  test.each([
    ["herdr's ansi", { text: "a", styled: "\x1b[1ma", format: "ansi" }, "Screen: styled"],
    ["Rex's vt", { text: "a", styled: "\x1b[1ma", format: "vt" }, "Screen: styled"],
    ["a text read", { text: "a", styled: "", format: "text" }, "Screen: text (hc gives no colours)"],
    ["none read yet", null, ""],
  ] as [string, Screen | null, string][])("the facts line: %s", (_, s, want) => {
    expect(screenLine(s)).toBe(want);
  });
});
