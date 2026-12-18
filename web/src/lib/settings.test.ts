import { describe, expect, it } from "vitest";
import type { LeftBehindProject, MuteChoice, Settings, SettingsAnswer, SettingsProjectState } from "../client/types";
import {
  choiceOptions, clickOf, delayChip, delayOf, delayOptions, delayText, headCard, heldText, hostZone, kindsText, leadHandlesOf,
  machineKind, muteChoiceText, muteText, projectChoice, quietOf, readOnlyReason, removeProject, setClick, setDelay, setKind,
  setLeadHandles, setMute, setProjectKind, setQuiet, testText, timeError,
} from "./settings";

// The defaults Go sends (settings.Defaults): idle and lead_asks off, the lead handling needs-yous, a 60 s delay, a click
// opening the terminal.
const DEFS: Settings = {
  version: 1,
  notifications: {
    kinds: { needs_you: true, dialog: true, lead_asks: false, idle: false, restart_failed: true },
    lead_handles_needs: true, wait_delay: 60, click: "terminal",
  },
};

const answer = (a: Partial<SettingsAnswer>): SettingsAnswer => ({
  path: "/home/o/.obor/settings.json", rev: "absent", warnings: [], unreadable: false, settings: {}, defaults: DEFS,
  projects: [], left_behind: [], quiet: { now: false }, zone: "CET", offset: 3600, mute_choices: [],
  notify: { backend: "app", capable: true }, click_focus: true, ...a,
});
const row = (p: Partial<SettingsProjectState>): SettingsProjectState => ({
  muted: false, mute_until: 0, kinds: { needs_you: true, dialog: true, lead_asks: false, idle: false, restart_failed: true },
  ...p,
});

describe("the shown values: the file's, else Go's default", () => {
  it.each([
    ["no file: idle off by default", {}, "idle", false],
    ["no file: needs you on by default", {}, "needs_you", true],
    ["the file turns idle on", { notifications: { kinds: { idle: true } } }, "idle", true],
    ["the file turns a default-on kind off", { notifications: { kinds: { dialog: false } } }, "dialog", false],
  ] as const)("machineKind: %s", (_, s, kind, want) => {
    expect(machineKind(s as Settings, DEFS, kind)).toBe(want);
  });

  it.each([
    ["absent: the default", {}, true, 60],
    ["set: the file's", { notifications: { lead_handles_needs: false, wait_delay: 0 } }, false, 0],
  ] as const)("leadHandlesOf and delayOf: %s", (_, s, lead, delay) => {
    expect(leadHandlesOf(s as Settings, DEFS)).toBe(lead);
    expect(delayOf(s as Settings, DEFS)).toBe(delay);
  });

  it.each([
    ["absent: the default, the terminal", {}, "terminal"],
    ["set: the file's", { notifications: { click: "web" } }, "web"],
  ] as const)("clickOf: %s", (_, s, want) => {
    expect(clickOf(s as Settings, DEFS)).toBe(want);
  });

  it.each([
    ["no object: off, the starting period", {}, { enabled: false, from: "22:00", to: "08:00" }],
    ["an object, enabled absent: on", { notifications: { quiet: { from: "23:00", to: "07:00" } } }, { enabled: true, from: "23:00", to: "07:00" }],
    ["switched off: off, its times kept", { notifications: { quiet: { enabled: false, from: "21:30", to: "06:00" } } },
      { enabled: false, from: "21:30", to: "06:00" }],
  ] as const)("quietOf: %s", (_, s, want) => {
    expect(quietOf(s as Settings)).toEqual(want);
  });

  it("projectChoice is the project's own value, machine when it has none; the first option follows the machine", () => {
    const s: Settings = { notifications: { projects: { pj: { kinds: { idle: true, restart_failed: false } } } } };
    expect(projectChoice(s, "pj", "idle")).toBe("on");
    expect(projectChoice(s, "pj", "restart_failed")).toBe("off");
    expect(projectChoice(s, "pj", "dialog")).toBe("machine");
    expect(projectChoice(s, "other", "idle")).toBe("machine");
    expect(choiceOptions(false)).toEqual([["machine", "This machine · off"], ["on", "On"], ["off", "Off"]]);
    expect(choiceOptions(true)[0][1]).toBe("This machine · on");
  });
});

describe("the delay", () => {
  it.each([
    [0, "At once", ""],
    [30, "30 s", "after 30 s"],
    [60, "1 min", "after 1 min"],
    [90, "90 s", "after 90 s"],
    [600, "10 min", "after 10 min"],
  ] as const)("%i s reads %s, its chip %s", (sec, text, chip) => {
    expect(delayText(sec)).toBe(text);
    expect(delayChip(sec)).toBe(chip);
  });

  it("offers the five segments, and a hand-edited value as its own sixth", () => {
    expect(delayOptions(60).map(([v]) => v)).toEqual(["0", "30", "60", "120", "300"]);
    expect(delayOptions(90)).toEqual([["0", "At once"], ["30", "30 s"], ["60", "1 min"], ["120", "2 min"], ["300", "5 min"], ["90", "90 s"]]);
  });
});

describe("times", () => {
  it.each([
    ["the browser's offset differs: the host's zone named", 3600, -18000, "host time, CET"],
    ["the same offset: no label", 3600, 3600, ""],
  ] as const)("hostZone: %s", (_, host, browser, want) => {
    expect(hostZone(answer({ zone: "CET", offset: host }), browser)).toBe(want);
  });

  it.each([
    ["a partial time", null, "08:00", "a time like 22:00"],
    ["the same as the other", "08:00", "08:00", "From and To must differ"],
    ["a whole time, not the other", "21:30", "08:00", ""],
  ] as const)("timeError: %s", (_, v, other, want) => {
    expect(timeError(v, other)).toBe(want);
  });
});

describe("projects", () => {
  it.each([
    ["not muted", row({}), "on"],
    ["muted until Go's end text", row({ muted: true, mute_until: 1, mute_until_text: "18:00" }), "muted · until 18:00"],
    ["muted with no end", row({ muted: true }), "muted"],
  ] as const)("muteText: %s", (_, p, want) => {
    expect(muteText(p)).toBe(want);
  });

  it.each([
    ["the same as the machine", row({}), {}, "as this machine"],
    ["idle on where the machine has it off", row({ kinds: { ...row({}).kinds, idle: true } }), {}, "idle on"],
    ["two kinds differ", row({ kinds: { ...row({}).kinds, idle: true, restart_failed: false } }), {}, "idle on · restart failed off"],
    ["the internet note, which is of no project", row({ kinds: { ...row({}).kinds, internet_open: false } }),
      { notifications: { kinds: { internet_open: true } } }, "as this machine"],
    ["the machine's switch moved to match", row({ kinds: { ...row({}).kinds, idle: true } }),
      { notifications: { kinds: { idle: true } } }, "as this machine"],
  ] as const)("kindsText: %s", (_, p, s, want) => {
    expect(kindsText(p, s as Settings, DEFS)).toBe(want);
  });

  it.each([
    [{ id: "1h", until: 1, until_text: "13:41", mute: "x" }, "for 1 hour"],
    [{ id: "3h", until: 1, until_text: "15:41", mute: "x" }, "for 3 hours"],
    [{ id: "quiet", until: 1, until_text: "08:00 tomorrow", mute: "x" }, "until 08:00 tomorrow"],
    [{ id: "indefinite", until: 0, mute: "on" }, "until I unmute it"],
  ] as const)("muteChoiceText %o", (c, want) => {
    expect(muteChoiceText(c as MuteChoice)).toBe(want);
  });

  it.each([
    ["a mute with no end", { name: "old", mute: "on" }, "muted until I unmute it"],
    ["a mute that ended (Go sends no end)", { name: "old", mute: "2026-12-13T09:00:00Z" }, "a mute that has ended"],
    ["kinds and a mute", { name: "old", mute: "2026-12-13T17:00:00Z", mute_until_text: "18:00", kinds: { idle: true, dialog: false } },
      "muted until 18:00 · dialog off, idle on"],
    ["nothing", { name: "old" }, ""],
  ] as const)("heldText: %s", (_, l, want) => {
    expect(heldText(l as LeftBehindProject)).toBe(want);
  });
});

describe("the file's state and the head card", () => {
  it.each([
    ["a file that loads", answer({}), ""],
    ["a load error", answer({ error: "obor: /x/settings.json is not valid JSON" }), "obor: /x/settings.json is not valid JSON"],
    ["an unknown key", answer({ warnings: ["notifications.sound: unknown key"] }), "notifications.sound: unknown key"],
  ] as const)("readOnlyReason: %s", (_, a, want) => {
    expect(readOnlyReason(a)).toBe(want);
  });

  it.each([
    ["a file that does not load first, over quiet hours: what the serves follow, in three sentences",
      answer({ unreadable: true, error: "bad JSON", quiet: { now: true, end: 1, end_text: "08:00 tomorrow" } }),
      "bad", "settings.json does not load",
      "bad JSON. Running serves keep the last settings they read. A serve that starts before the file is fixed uses the defaults. Fix the file by hand."],
    ["an unknown key", answer({ warnings: ["notifications.sound: unknown key"] }), "bad",
      "settings.json holds a key obor does not know",
      "/home/o/.obor/settings.json: notifications.sound: unknown key. Notes follow its known keys; the page is read only until it is fixed by hand."],
    ["quiet hours now, until Go's end text", answer({ quiet: { now: true, end: 1, end_text: "08:00 tomorrow" } }), "wait",
      "Quiet hours · until 08:00 tomorrow",
      "Notes wait until 08:00 tomorrow; then one note per project for what fell due and is still open. A failed restart, and obor web open to the internet, show at once."],
    ["macOS denies obor", answer({ notify: { backend: "app", capable: true, authorization: "denied" } }), "bad",
      "macOS shows no obor notes",
      "Notifications are off for obor in System Settings › Notifications › obor. Turn them on there; this page cannot."],
    ["the app takes no notes", answer({ notify: { backend: "app", capable: false } }), "bad", "The obor app takes no notes",
      "obor web finds no obor app here that can show a note; notes go on to a terminal's toast."],
    ["the app, allowed", answer({ notify: { backend: "app", capable: true, authorization: "authorized" } }), "ok",
      "Notifications are on", "through the obor app · macOS allows them"],
    ["the app, no authorization reported yet", answer({}), "ok", "Notifications are on", "through the obor app"],
    ["D-Bus", answer({ notify: { backend: "dbus" } }), "ok", "Notifications are on", "through D-Bus"],
    ["no desktop backend", answer({ notify: { backend: "" } }), "info", "No desktop notes on this machine",
      "obor knows no desktop backend here; notes go to a terminal's toast."],
  ] as const)("headCard: %s", (_, a, tone, title, text) => {
    expect(headCard(a)).toMatchObject({ tone, title, text });
  });

  it("testText names what took the note and when", () => {
    const sent = new Date(); sent.setHours(12, 44, 0, 0);
    expect(testText({ backend: "app", title: "t", body: "b" }, sent.getTime()))
      .toBe("handed to the obor app at 12:44. It tests this machine's desktop notes, not a terminal's toast.");
    expect(testText({ backend: "dbus", title: "t", body: "b" }, sent.getTime())).toMatch(/^handed to D-Bus at 12:44\./);
  });
});

describe("edits: the whole sparse document", () => {
  const base: Settings = { version: 1, notifications: { wait_delay: 30, projects: { pj: { mute: "on" } } } };

  it.each([
    ["setKind adds the kind, keeping the rest", setKind("idle", true),
      { version: 1, notifications: { wait_delay: 30, kinds: { idle: true }, projects: { pj: { mute: "on" } } } }],
    ["setLeadHandles", setLeadHandles(false),
      { version: 1, notifications: { wait_delay: 30, lead_handles_needs: false, projects: { pj: { mute: "on" } } } }],
    ["setDelay", setDelay(0), { version: 1, notifications: { wait_delay: 0, projects: { pj: { mute: "on" } } } }],
    ["setClick", setClick("web"), { version: 1, notifications: { wait_delay: 30, click: "web", projects: { pj: { mute: "on" } } } }],
    ["setQuiet off keeps its times", setQuiet({ enabled: false, from: "22:00", to: "08:00" }),
      { version: 1, notifications: { wait_delay: 30, quiet: { enabled: false, from: "22:00", to: "08:00" }, projects: { pj: { mute: "on" } } } }],
    ["setMute of another project adds its entry", setMute("b", "2026-12-13T18:00:00+01:00"),
      { version: 1, notifications: { wait_delay: 30, projects: { pj: { mute: "on" }, b: { mute: "2026-12-13T18:00:00+01:00" } } } }],
    ["unmuting the project's only value drops its entry and the empty map", setMute("pj", null),
      { version: 1, notifications: { wait_delay: 30 } }],
    ["setProjectKind keeps an explicit value", setProjectKind("pj", "dialog", true),
      { version: 1, notifications: { wait_delay: 30, projects: { pj: { mute: "on", kinds: { dialog: true } } } } }],
    ["removeProject drops the entry", removeProject("pj"), { version: 1, notifications: { wait_delay: 30 } }],
  ] as const)("%s", (_, edit, want) => {
    expect(edit(base)).toEqual(want);
  });

  it("never changes the document it is given", () => {
    const before = structuredClone(base);
    setMute("pj", null)(base);
    setKind("idle", true)(base);
    expect(base).toEqual(before);
  });

  it("a project's kind back to the machine drops what it leaves empty; an empty file stays empty", () => {
    const one: Settings = { notifications: { projects: { pj: { kinds: { idle: true } } } } };
    expect(setProjectKind("pj", "idle", null)(one)).toEqual({});
    expect(removeProject("none")({})).toEqual({});
  });
});
