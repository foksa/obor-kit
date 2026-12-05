import { describe, expect, it, vi } from "vitest";
import { render } from "svelte/server";
import {
  addRef, anyEffort, body, busyDropped, chip, current, DIST_RANGES, distCount, efforts, inUse, joinRef, keepEffort, move, NO_MODEL, roleModelOptions, pauseBody, show, splitRef, stage, usedBy, value,
} from "./setup";
import type { Setup } from "../client/types";
import SetupPage from "../pages/Setup.svelte";

// The Setup page reads its setup through a Live: here one that has the fixture's setup from the start.
const served = vi.hoisted(() => ({ data: null as unknown }));
vi.mock("./live.svelte", () => ({
  Live: class {
    data = served.data;
    error = "";
    start() {}
    stop() {}
  },
}));

const CLAUDE = ["low", "medium", "high", "xhigh", "max"];
const s: Setup = {
  difficulty: [{ level: "hard", types: ["opus:high"] }, { level: "medium", types: ["deepseek", "sonnet:medium"] }, { level: "simple", types: [] }],
  types: [],
  models: [
    { name: "opus", kind: "claude", model: "opus", efforts: CLAUDE, any_effort: false, paused: null },
    { name: "sonnet", kind: "claude", model: "sonnet", efforts: CLAUDE, any_effort: false, paused: null },
    { name: "haiku", kind: "claude", model: "haiku", efforts: CLAUDE, any_effort: false, paused: { until: null, reason: "quota", by: "owner" } },
    { name: "fable", kind: "claude", model: "fable", efforts: CLAUDE, any_effort: false, paused: null },
    { name: "deepseek", kind: "opencode", model: "opencode-go/deepseek", efforts: [], any_effort: true, paused: null },
    { name: "terra", kind: "codex", model: "gpt-6.1-terra", efforts: ["low", "medium", "high", "xhigh"], any_effort: false, paused: null },
  ],
  kinds: [{ name: "claude", args: [] }],
  lanes: [
    { lane: "L-01", type: "", agent: "pj-l-01", state: "free" },
    { lane: "L-02", type: "opus:high", agent: "pj-l-02", state: "working", locked: true },
    { lane: "L-03", type: "", agent: "pj-l-03", state: "free" },
  ],
  roles: [{ role: "reviewer", agent: "pj-rev", type: "terra:xhigh", status: "" }, { role: "lead", agent: "pj-lead", type: "", status: "" }],
  paused: null,
  distribution: [],
  web_control: "off",
  config_rev: "r1",
};
const name = (r: string) => r.toUpperCase();

describe("staged setup edits", () => {
  it("reads every editable key: a level's refs, a role's ref, the lanes count", () => {
    expect(current(s, "agents.difficulty.hard")).toEqual(["opus:high"]);
    expect(current(s, "agents.roles.reviewer")).toBe("terra:xhigh");
    expect(current(s, "agents.roles.lead")).toBe("");
    expect(current(s, "lanes.count")).toBe(3);
    expect(current(s, "web.control")).toBe("off");
    expect(current(s, "lane_types.opus.max")).toBeUndefined();
    expect(current(s, "agents.roles.reviewer.type")).toBeUndefined();
    expect(current(s, "difficulty.hard")).toBeUndefined(); // shape 1's names are no keys
    expect(current(s, "roles.reviewer")).toBeUndefined();
    expect(current(s, "lanes")).toBeUndefined();
    expect(current(s, "commands.check")).toBeUndefined();
  });
  it("stages a change and drops one that puts the value back", () => {
    let st = stage({}, s, "lanes.count", 2);
    st = stage(st, s, "agents.difficulty.hard", ["opus:high", "terra"]);
    expect(value(st, s, "lanes.count")).toBe(2);
    expect(value(st, s, "agents.roles.reviewer")).toBe("terra:xhigh");
    st = stage(st, s, "lanes.count", 3);
    expect(Object.keys(st)).toEqual(["agents.difficulty.hard"]);
    expect(body(st, "r1")).toEqual({ changes: [{ key: "agents.difficulty.hard", value: ["opus:high", "terra"] }], base: "r1" });
  });
  it("stages web.control and drops it back at the setup's own value", () => {
    let st = stage({}, s, "web.control", "on");
    expect(value(st, s, "web.control")).toBe("on");
    expect(body(st, s.config_rev)).toEqual({ changes: [{ key: "web.control", value: "on" }], base: "r1" });
    st = stage(st, s, "web.control", "off");
    expect(Object.keys(st)).toEqual([]);
  });
  it("moves within a list and keeps it at its ends", () => {
    expect(move(["a", "b", "c"], 2, -1)).toEqual(["a", "c", "b"]);
    expect(move(["a", "b"], 0, -1)).toEqual(["a", "b"]);
  });
  it("splits and joins model refs", () => {
    expect(splitRef("opus:high")).toEqual(["opus", "high"]);
    expect(splitRef("terra")).toEqual(["terra", ""]);
    expect(joinRef("opus", "")).toBe("opus");
    expect(joinRef("", "high")).toBe("");
  });
  it("shows values for the review", () => {
    expect([show(["a", "b"]), show([]), show(""), show(0), show(3), show(undefined)]).toEqual(["a, b", "none", "unset", "0", "3", "—"]);
  });
});

describe("the Setup page's controls", () => {
  it("labels a level's chip as model · effort, the model alone at its kind's effort", () => {
    expect(chip("opus:high")).toBe("opus · high");
    expect(chip("deepseek")).toBe("deepseek");
  });
  it("adds a ref to a level once, and nothing for no model", () => {
    const list = ["deepseek", "sonnet:medium"];
    expect(addRef(list, "opus:high")).toEqual(["deepseek", "sonnet:medium", "opus:high"]);
    expect(addRef(list, "sonnet")).toEqual(["deepseek", "sonnet:medium", "sonnet"]); // another effort is another ref
    expect(addRef(list, "sonnet:medium")).toBe(list);
    expect(addRef(list, "")).toBe(list);
  });
  it("offers a model's kind's efforts, none for a kind that sets its own or an unknown model", () => {
    expect(efforts(s, "terra")).toEqual(["low", "medium", "high", "xhigh"]);
    expect(efforts(s, "deepseek")).toEqual([]);
    expect(efforts(s, "nope")).toEqual([]);
  });
  it("takes any typed effort for a model whose kind lists none, never for one with a list, none or an unknown model", () => {
    const plain = { ...s, models: [...s.models, { name: "plain", kind: "x", model: "", efforts: [], any_effort: false, paused: null }] };
    expect(efforts(plain, "deepseek")).toEqual([]);
    expect(anyEffort(plain, "deepseek")).toBe(true);
    expect(anyEffort(plain, "terra")).toBe(false);
    expect(anyEffort(plain, "plain")).toBe(false);
    expect(anyEffort(plain, "nope")).toBe(false);
  });
  it("keeps the chosen effort over a model change when the new model takes it, else the kind's own", () => {
    const plain = { ...s, models: [...s.models, { name: "plain", kind: "x", model: "", efforts: [], any_effort: false, paused: null }] };
    expect(keepEffort(plain, "opus", "xhigh")).toBe("xhigh"); // in the new model's list
    expect(keepEffort(plain, "terra", "max")).toBe(""); // not in it
    expect(keepEffort(plain, "deepseek", "max")).toBe("max"); // the kind lists none: any typed effort
    expect(keepEffort(plain, "deepseek", " high ")).toBe("high"); // typed: trimmed
    expect(keepEffort(plain, "deepseek", "  ")).toBe("");
    expect(keepEffort(plain, "plain", "high")).toBe(""); // the kind takes no effort
    expect(keepEffort(plain, "nope", "high")).toBe("");
  });
  it("names what uses each model, staged edits in", () => {
    const u = usedBy({}, s, name);
    expect(u).toEqual({ opus: ["hard"], deepseek: ["medium"], sonnet: ["medium"], terra: ["REVIEWER"] });
    const st = stage(stage({}, s, "agents.roles.lead", "opus:medium"), s, "agents.difficulty.hard", []);
    expect(usedBy(st, s, name).opus).toEqual(["LEAD"]);
  });
  it("lists the models in use and a paused one, in the config's order", () => {
    expect(inUse(s, usedBy({}, s, name)).map((m) => m.name)).toEqual(["opus", "sonnet", "haiku", "deepseek", "terra"]);
  });
  it("names the lanes a lower count drops that hold a task", () => {
    expect(busyDropped(s, 3)).toEqual([]);
    expect(busyDropped(s, 2)).toEqual([]); // L-03 is free
    expect(busyDropped(s, 1)).toEqual(["L-02"]);
    expect(busyDropped(s, 0)).toEqual(["L-02"]);
  });
  it("posts a model's pause with its reason and duration, and its clear", () => {
    expect(pauseBody("sonnet", false, " quota ", "3h")).toEqual({ model: "sonnet", reason: "quota", for: "3h" });
    expect(pauseBody("sonnet", false, "quota", "until cleared")).toEqual({ model: "sonnet", reason: "quota", for: "" });
    expect(pauseBody("sonnet", true)).toEqual({ model: "sonnet", clear: true });
    expect(pauseBody("", false, "lunch", "1h")).toEqual({ model: "", reason: "lunch", for: "1h" });
  });
});

describe("the Setup page's web.control row", () => {
  it("renders the control with the config's switch", () => {
    served.data = s;
    const html = render(SetupPage, { props: { project: "pj" } }).body;
    expect(html).toContain("web.control");
    expect(html).toContain('aria-label="Web control"');
    expect(html).toContain(">off<");
  });
});

describe("a role's model select", () => {
  it("offers a disabled placeholder first and no empty option while the role has no model", () => {
    const [none] = splitRef(current(s, "agents.roles.lead") as string);
    expect(none).toBe(""); // precondition: the lead has no model
    const opts = roleModelOptions(["opus", "sonnet"], none);
    expect(opts[0]).toEqual({ value: "", label: NO_MODEL, disabled: true });
    expect(opts.slice(1).map((o) => o.value)).toEqual(["opus", "sonnet"]);
    expect(opts.slice(1).some((o) => o.value === "" || o.disabled)).toBe(false);
  });
  it("offers only the models once the role names one", () => {
    const opts = roleModelOptions(["opus", "sonnet"], "opus");
    expect(opts.map((o) => o.value)).toEqual(["opus", "sonnet"]);
    expect(opts.some((o) => o.value === "" || o.label === NO_MODEL)).toBe(false);
  });
});

describe("the distribution's ranges (T-1089)", () => {
  it("labels the long range by what it counts: the dispatches the log still keeps, not every one ever made", () => {
    expect(DIST_RANGES).toEqual(["7 days", "kept"]);
    const c = { level: "hard", type: "opus:high", recent: 2, all: 5 };
    expect(distCount(c, "7 days")).toBe(2);
    expect(distCount(c, "kept")).toBe(5);
  });
});
