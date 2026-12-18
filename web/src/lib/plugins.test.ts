import { describe, expect, it } from "vitest";
import type { PluginRow, PluginSetting } from "../client/types";
import {
  changesText, choiceOf, choiceOptions, editsOf, hintOf, idleText, needYouText, onOf, reasonPieces, saveLabel, savedText, saveOf,
  stateTone, textOf, withEdit, type Edits,
} from "./plugins";

const setting = (s: Partial<PluginSetting>): PluginSetting => ({ key: "k", title: "K", type: "string", required: false, set: false, ...s });
const row = (p: Partial<PluginRow>): PluginRow => ({
  name: "x", version: "1", description: "", linked: false, source: "", enabled: true, state: "running", reason: "", needs_you: false, on_save: "restart", run: "",
  needs: { programs: [], network: [], obor: [] }, warnings: [], settings: [], installation: "i1", rev: "r1", ...p,
});

describe("plugin states", () => {
  it("colours each state, an unknown one grey", () => {
    const tones = ["running", "restarting", "stopping", "disabled", "needs settings", "cannot start", "failing", "changed on disk", "new"].map(stateTone);
    expect(tones).toEqual(["ok", "info", "info", "idle", "wait", "bad", "bad", "bad", "idle"]);
  });
  it("words the count of the plugins that need the owner", () => {
    const need = row({ needs_you: true });
    expect(needYouText([need, row({}), need])).toBe("2 need you");
    expect(needYouText([need])).toBe("1 needs you");
    expect(needYouText([row({})])).toBe("");
  });
  it("marks the author's titles in a reason, the longer one first", () => {
    const settings = [setting({ title: "Chat" }), setting({ key: "id", title: "Chat id" }), setting({ key: "raw", title: "" })];
    expect(reasonPieces("Chat id, raw and one more", settings)).toEqual([
      { text: "Chat id", theirs: true }, { text: ", " }, { text: "raw", theirs: true }, { text: " and one more" }]);
    expect(reasonPieces("exit 1", settings)).toEqual([{ text: "exit 1" }]);
  });
});

describe("a setting's field", () => {
  it("shows the edit, else the stored value, else the default where the control has no empty form", () => {
    const text = setting({ value: "v", default: "d" });
    expect([textOf(text, "e"), textOf(text, ""), textOf(text, undefined), textOf(setting({ default: "d" }), undefined)]).toEqual(["e", "", "v", ""]);
    const on = setting({ type: "boolean", default: true });
    expect([onOf(on, undefined), onOf({ ...on, value: false }, undefined), onOf(on, false), onOf(setting({ type: "boolean" }), undefined)])
      .toEqual([true, false, false, false]);
    const choice = setting({ type: "choice", default: "a" });
    expect([choiceOf(choice, undefined), choiceOf({ ...choice, value: "b" }, undefined), choiceOf(choice, "c")]).toEqual(["a", "b", "c"]);
  });
  it("offers Not set for a choice that is neither required nor has a default", () => {
    const s = setting({ type: "choice", choices: [{ value: "a", title: "A" }] });
    expect(choiceOptions(s).map((o) => o.label)).toEqual(["Not set", "A"]);
    expect(choiceOptions({ ...s, required: true }).map((o) => o.label)).toEqual(["A"]);
    expect(choiceOptions({ ...s, default: "a" }).map((o) => o.label)).toEqual(["A"]);
  });
  it("says its range and what empty means", () => {
    const line = (s: Partial<PluginSetting>) => hintOf(setting(s)).map((p) => p.text).join("");
    expect(line({ type: "number", min: 1, max: 60, default: 5 })).toBe("1 to 60 · empty uses the default, 5");
    expect(line({ type: "number", min: 1 })).toBe("1 or more");
    expect(line({ type: "number", max: 9 })).toBe("9 or less");
    expect(line({ type: "number", default: 0 })).toBe("Empty uses the default, 0");
    expect(line({ default: "obor: " })).toBe("Empty uses the default, “obor: ”");
    expect(line({ type: "boolean", default: false })).toBe("Default: off");
    expect(line({ type: "choice", default: "a", choices: [{ value: "a", title: "Grey" }] })).toBe("Default: Grey");
    expect(line({})).toBe("");
  });
});

describe("edits", () => {
  it("are none where they leave what is stored", () => {
    const leaves = (s: Partial<PluginSetting>, v: string | boolean | null) => withEdit({}, setting(s), v);
    expect(leaves({ value: "v" }, "v")).toEqual({});
    expect(leaves({ value: "v" }, "")).toEqual({ k: "" });
    expect(leaves({ type: "number", value: 5 }, "5")).toEqual({});
    expect(leaves({ type: "boolean", default: true }, true)).toEqual({});
    expect(leaves({ type: "boolean" }, false), "a switch never set can be set to off").toEqual({ k: false });
    expect(leaves({ type: "choice", default: "a" }, "a")).toEqual({});
    expect(leaves({ type: "secret", set: true }, "")).toEqual({});
    expect(leaves({ type: "secret", set: true }, null)).toEqual({ k: null });
    expect(leaves({ type: "secret" }, null)).toEqual({});
    expect(leaves({ type: "number", value: 99, problem: "Must be 1 to 60" }, "99"), "a refused value has no edit that leaves it").toEqual({ k: "99" });
    expect(withEdit({ k: "x", other: "y" }, setting({ value: "v" }), "v")).toEqual({ other: "y" });
  });
  it("save the values by kind, a number as one only when its text is one, and empty ones as keys to clear", () => {
    const settings = [setting({ key: "t" }), setting({ key: "e" }), setting({ key: "n", type: "number" }), setting({ key: "bad", type: "number" }),
      setting({ key: "hex", type: "number" }), setting({ key: "b", type: "boolean" }), setting({ key: "s", type: "secret" }),
      setting({ key: "gone", type: "secret", set: true })];
    const edits: Edits = { t: " v ", e: "", n: " 1.5 ", bad: "soon", hex: "0x10", b: false, s: "new", gone: null, unknown: "x" };
    expect(saveOf(settings, edits)).toEqual({ set: { t: " v ", n: 1.5, bad: "soon", hex: "0x10", b: false, s: "new" }, clear: ["e", "gone"] });
    expect(editsOf([settings[0]], edits)).toEqual({ t: " v " });
  });
  it("are none for a setting named as something every object inherits, until it is edited", () => {
    const settings = ["constructor", "__proto__"].map((key) => setting({ key }));
    expect(Object.keys(editsOf(settings, {}))).toEqual([]);
    expect(saveOf(settings, {})).toEqual({ set: {}, clear: [] });
    const edits = settings.reduce<Edits>((e, s) => withEdit(e, s, "v"), {});
    expect(Object.entries(editsOf(settings, edits))).toEqual([["constructor", "v"], ["__proto__", "v"]]);
    expect(JSON.stringify(saveOf(settings, edits).set)).toBe('{"constructor":"v","__proto__":"v"}');
  });
});

describe("the form's foot", () => {
  it("says what a save does to the plugin", () => {
    const needs = row({ on_save: "start" });
    const off = row({ on_save: undefined });
    expect([row({}), needs, off].map(saveLabel)).toEqual(["Save and restart", "Save and start", "Save"]);
    expect([row({}), needs, off].map((p) => savedText(p, "12:44"))).toEqual(["Saved 12:44 · restarted", "Saved 12:44 · started", "Saved 12:44"]);
    expect(idleText(row({}))).toBe("Saving restarts the plugin.");
    expect(idleText(off)).toBe("The plugin is off. Saving does not start it.");
    expect(idleText(needs)).toBe("Saving starts the plugin.");
    expect([1, 2].map((empty_required) => idleText({ ...needs, empty_required }))).toEqual(["1 required setting is empty.", "2 required settings are empty."]);
    expect([changesText(1), changesText(2)]).toEqual(["1 unsaved change", "2 unsaved changes"]);
  });
});
