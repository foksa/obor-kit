import { describe, expect, it } from "vitest";
import type { Reach } from "../client/types";
import { reachTone, waysIn } from "./reach";

const reach = (r: Partial<Reach>): Reach => ({ state: "no-rule", title: "t", reason: "", addresses: [], on: "", ...r });
const serve = { address: "https://m.ts.net", kind: "serve", off: "a" } as const;
const funnel = { address: "https://m.ts.net:8443", kind: "funnel", off: "b" } as const;
const listen = { address: "http://100.67.51.2:6267", kind: "listen", off: "" } as const;

describe("the other-devices card", () => {
  it.each([
    ["funnel", {}, "bad"], ["serve", {}, "ok"], ["listen", {}, "ok"], ["other-port", {}, "wait"], ["no-rule", {}, "idle"], ["starting", {}, "info"],
    ["signed-out", {}, "wait"], ["not-installed", {}, "idle"], ["could-not-ask", {}, "wait"],
    ["stopped", { addresses: [serve] }, "wait"], ["stopped", { on_note: "then" }, "idle"],
  ] as const)("reachTone: %s %o", (state, r, want) => {
    expect(reachTone(reach({ state, ...r } as Partial<Reach>))).toBe(want);
  });

  it("waysIn: the internet's first while a way in is open, none while the rules are only in place", () => {
    expect(waysIn(reach({ state: "funnel", warning: "w", addresses: [serve, funnel, listen] }))).toEqual([funnel, serve, listen]);
    expect(waysIn(reach({ state: "listen", warning: "w", addresses: [listen] }))).toEqual([listen]);
    expect(waysIn(reach({ state: "stopped", addresses: [serve] }))).toEqual([]);
  });
});
