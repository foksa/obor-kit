import { describe, expect, it } from "vitest";
import type { DialogRead } from "../client/types";
import {
  NO_MARKS, boxOpen, dialogChoices, keyMove, keysViewOf, marksOf, sameStep, steadyTakes, styled, type Dialog, type KeysView,
  type Marks,
} from "./dialog";
import type { RowQuestion } from "./question";
import { rows, type Row, type ScreenFormat } from "./sgr";

// The rule over real screens: every dialog the probe saved (docs/research/console-probes-dialogs.md, the screen's last
// 30 rows as text) and the `*-dialog` samples of the screen probe (herdr's .ansi, Rex's .vt, each beside its text read,
// and hc's text read).
const samples = import.meta.glob(["./testdata/dialogs/*.txt", "./testdata/screens/*-dialog.{ansi,vt,txt}"], {
  query: "?raw", import: "default", eager: true,
}) as Record<string, string>;
const formatOf = (name: string): ScreenFormat => (name.endsWith(".ansi") ? "ansi" : name.endsWith(".vt") ? "vt" : "text");
const read = (name: string): Row[] => {
  const s = samples[`./testdata/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  return rows(s, formatOf(name));
};
const textOf = (r: Row) => r.runs.map((x) => x.text).join("");

interface Want {
  labels: string[];
  seconds: string[];
  selected: number | null;
  from: number;
}

const claudeQ = (from: number, word: string, cap = false): Want => ({
  labels: ["Red", "Green", "Blue", "Type something.", "Chat about this"],
  seconds: [...["red", "green", "blue"].map((c) => `${word} ${cap ? c[0].toUpperCase() + c.slice(1) : c}`), "", ""],
  selected: 1, from,
});
const claudeP = (from: number, two: string, twoSecond: string): Want => ({
  labels: ["Yes", two, "Yes, and switch to auto mode · auto mode handles these prompts for you", "No"],
  seconds: ["", twoSecond, "", ""], selected: 1, from,
});
const codexP = (from: number, cmd: string, wrapped: boolean): Want => ({
  labels: [
    "Yes, proceed (y)",
    `Yes, and don't ask again for commands that start with \`${cmd}\`${wrapped ? "" : " (p)"}`,
    "No, and tell Codex what to do differently (esc)",
  ],
  seconds: ["", wrapped ? "(p)" : "", ""], selected: 1, from,
});
const codexQ = (from: number): Want => ({
  labels: ["Red", "Green", "Blue", "Other"], seconds: ["", "", "", ""], selected: 1, from,
});
// Codex's trust dialog is numbered, so the rule reads its choices; its digits do nothing (the probe), which the row's
// dialog.digits says, not the screen.
const codexT = (from: number): Want => ({
  labels: ["Trust and continue", "Back to Agent Command Center"], seconds: ["", ""], selected: 1, from,
});
const opencodeQ = (from: number, seconds: string[], selected: number | null): Want => ({
  labels: ["Red", "Green", "Blue", "Type your own answer"], seconds: [...seconds, ""],
  selected, from,
});
const choose = ["Choose red", "Choose green", "Choose blue"];

const dialogs: [string, Want | null][] = [
  // the probe's dialogs
  ["dialogs/claude-herdr-question.txt", claudeQ(17, "Choose", true)],
  ["dialogs/claude-hc-question.txt", claudeQ(17, "Choose")],
  ["dialogs/claude-rex-question.txt", claudeQ(11, "Choose")],
  ["dialogs/claude-herdr-permission.txt", claudeP(22, "Yes, and always allow access to", "/tmp/obc-dlg-1675516341/w/claude-3 from this project")],
  ["dialogs/claude-hc-permission.txt", claudeP(23, "Yes, and always allow access to /private/tmp/obd-619655915/w/claude-3 from this project", "")],
  ["dialogs/claude-rex-permission.txt", claudeP(16, "Yes, and always allow access to /private/tmp/obdr-2687581892/w/claude-3", "from this project")],
  ["dialogs/claude-herdr-trust.txt", null],
  ["dialogs/claude-hc-trust.txt", null],
  ["dialogs/claude-rex-trust.txt", null],
  ["dialogs/codex-herdr-permission.txt", codexP(22, "touch perm-1.txt", false)],
  ["dialogs/codex-hc-permission.txt", codexP(22, "touch perm-1.txt", false)],
  ["dialogs/codex-rex-permission.txt", codexP(15, "touch perm-1.txt", true)],
  ["dialogs/codex-herdr-question.txt", null], // held behind ⇧←: a bulleted list, no choices on screen
  ["dialogs/codex-hc-question.txt", codexQ(22)],
  ["dialogs/codex-rex-question.txt", codexQ(15)],
  ["dialogs/codex-herdr-trust.txt", codexT(4)],
  ["dialogs/codex-hc-trust.txt", codexT(4)],
  ["dialogs/codex-rex-trust.txt", codexT(4)],
  ["dialogs/opencode-herdr-question.txt", opencodeQ(18, ["Prefer the colour red", "Prefer the colour green", "Prefer the colour blue"], null)],
  ["dialogs/opencode-hc-question.txt", opencodeQ(18, ["Prefer red", "Prefer green", "Prefer blue"], null)],
  ["dialogs/opencode-rex-question.txt", opencodeQ(11, ["The colour red.", "The colour green.", "The colour blue."], null)],
  ["dialogs/opencode-herdr-permission.txt", null], // one row: Allow once  Always allow  Reject
  ["dialogs/opencode-hc-permission.txt", null],
  ["dialogs/opencode-rex-permission.txt", null],
  ["dialogs/agy-herdr-permission.txt", {
    labels: [
      "Yes, run command", "Yes, and always allow in this conversation for commands that start with 'touch'",
      "Yes, and always allow for commands that start with 'touch' (Persist to settings.json)", "No, cancel",
    ],
    seconds: ["", "", "", ""], selected: 1, from: 21,
  }],
  ["dialogs/agy-herdr-question.txt", {
    labels: ["Red", "Green", "Blue", "Write-in..."], seconds: ["", "", "", ""], selected: 1, from: 21,
  }],
  ["dialogs/agy-herdr-trust.txt", null],
  ["dialogs/agy-hc-trust.txt", null],
  ["dialogs/agy-rex-trust.txt", null],
  // no dialog: pi's numbered list in prose reads as choices; the caller reads choices only while the agent is blocked
  ["dialogs/pi-hc-no-dialog-prose-list.txt", {
    labels: ["read - Read file contents", "bash - Execute bash commands", "edit - Edit files", "write - Write files"],
    seconds: ["", "", "", ""], selected: null, from: 4,
  }],
  // the screen probe's dialogs: the first choice is selected on each, read from a glyph on every terminal (Claude,
  // Codex) or from the style of a styled read (OpenCode); OpenCode's text reads show none
  ["screens/herdr-claude-dialog.ansi", { ...claudeQ(27, "Choose"), seconds: [...choose.map((s) => s + "."), "", ""] }],
  ["screens/herdr-claude-dialog.txt", { ...claudeQ(27, "Choose"), seconds: [...choose.map((s) => s + "."), "", ""] }],
  ["screens/rex-claude-dialog.vt", claudeQ(11, "Select")],
  ["screens/rex-claude-dialog.txt", claudeQ(11, "Select")],
  ["screens/hc-claude-dialog.txt", { ...claudeQ(107, "Choose"), seconds: [...choose.map((s) => s + "."), "", ""] }],
  ["screens/herdr-codex-dialog.ansi", codexP(32, "touch sc-probe-file", false)],
  ["screens/herdr-codex-dialog.txt", codexP(32, "touch sc-probe-file", false)],
  ["screens/rex-codex-dialog.vt", codexP(15, "touch sc-probe-file", true)],
  ["screens/rex-codex-dialog.txt", codexP(15, "touch sc-probe-file", true)],
  ["screens/hc-codex-dialog.txt", codexP(112, "touch sc-probe-file", false)],
  ["screens/herdr-opencode-dialog.ansi", opencodeQ(27, choose, 1)],
  ["screens/herdr-opencode-dialog.txt", opencodeQ(27, choose, null)],
  ["screens/rex-opencode-dialog.vt", opencodeQ(11, choose, 1)],
  ["screens/rex-opencode-dialog.txt", opencodeQ(11, choose, null)],
  ["screens/hc-opencode-dialog.txt", opencodeQ(107, ["Red", "Green", "Blue"], null)],
];

describe("dialogChoices over real screens", () => {
  it("covers every saved dialog and every dialog sample", () => {
    const listed = new Set(dialogs.map(([n]) => n));
    const all = Object.keys(samples).map((k) => k.replace("./testdata/", ""));
    expect(all.length).toBe(45);
    expect(all.filter((n) => !listed.has(n))).toEqual([]);
  });

  it.each(dialogs)("%s", (name, want) => {
    const rs = read(name);
    expect(rs.length).toBeGreaterThan(5);
    const got = dialogChoices(rs);
    if (want === null) {
      expect(got).toBeNull();
      return;
    }
    expect(got).not.toBeNull();
    const d = got!;
    expect(d.choices.map((c) => c.label)).toEqual(want.labels);
    expect(d.choices.map((c) => c.digit)).toEqual(want.labels.map((_, i) => i + 1));
    expect(d.choices.map((c) => c.second)).toEqual(want.seconds);
    expect(d.choices.map((c) => /^\D*\d\. /.test(textOf(rs[c.row]).replace("┃", "")))).toEqual(want.labels.map(() => true));
    expect(d.selected).toBe(want.selected);
    expect(d.range).toEqual({ from: want.from, to: rs.length });
  });

  it("the styled reads are styled and the text reads are not", () => {
    for (const name of dialogs.map(([n]) => n)) expect(styled(read(name)), name).toBe(!name.endsWith(".txt"));
  });
});

// Rows built by hand: the cases no sample has.
const plain = { bold: false, dim: false, italic: false, underline: false, inverse: false };
const row = (...runs: [string, string?][]): Row => ({ runs: runs.map(([text, fg]) => ({ text, ...plain, ...(fg ? { fg } : {}) })), rule: false });
const rule: Row = { runs: [{ text: "────", ...plain }], rule: true };

describe("dialogChoices on hand-made rows", () => {
  it("the last run of choices is the dialog: an earlier numbered list is not", () => {
    const d = dialogChoices([row(["1. old"]), row(["2. list"]), row(["prose"]), row([""]), row(["Pick one"]), row(["1. A"]), row(["2. B"])]);
    expect(d?.choices.map((c) => c.label)).toEqual(["A", "B"]);
    expect(d?.range).toEqual({ from: 4, to: 7 });
  });

  it("a number out of order ends the run; a rule between two choices does not", () => {
    const d = dialogChoices([row(["1. A"]), rule, row(["2. B"]), row(["4. D"]), row(["3. C"])]);
    expect(d?.choices.map((c) => c.label)).toEqual(["A", "B"]);
  });

  it("a row indented no deeper than the digit is no second line, and ends the run", () => {
    const d = dialogChoices([row(["  1. A"]), row(["     a"]), row(["  b"]), row(["  2. B"])]);
    expect(d?.choices.map((c) => [c.label, c.second])).toEqual([["A", "a"]]);
  });

  it("two glyphs select none", () => {
    const d = dialogChoices([row(["❯ 1. A"]), row(["❯ 2. B"]), row(["  3. C"])]);
    expect(d?.selected).toBeNull();
  });

  it("style selects only the one odd row among three or more", () => {
    const a = "#61afef", g = "#abb2bf";
    expect(dialogChoices([row(["1. A", g]), row(["2. B", a]), row(["3. C", g])])?.selected).toBe(2);
    expect(dialogChoices([row(["1. A", a]), row(["2. B", g])])?.selected).toBeNull();
    expect(dialogChoices([row(["1. A", a]), row(["2. B", g]), row(["3. C", "#ffffff"])])?.selected).toBeNull();
    expect(dialogChoices([row(["1. A", g]), row(["2. B", g]), row(["3. C", g])])?.selected).toBeNull();
  });

  it("no numbered row: no dialog", () => {
    expect(dialogChoices([row(["> Yes, I trust this folder"]), row(["  No, exit"])])).toBeNull();
    expect(dialogChoices([])).toBeNull();
  });
});

// The keys face's rules: its view of a dialog (serve's read, else the page's parse), when a new frame is drawn at
// once, and the marks a frame gives.
describe("keysViewOf", () => {
  const read: DialogRead = {
    steps: [{ label: "Colour" }, { label: "Fruits", answered: true }, { label: "Submit" }], step: 2,
    choices: [{ digit: 1, label: "Apple", ticked: true, row: 18 }, { digit: 2, label: "Banana", row: 20 },
      { digit: 3, label: "Type something", free: true, row: 24 }],
    actions: ["choose", "text", "next", "back", "submit"], exits: [{ digit: 5, label: "Chat about this", row: 27 }],
  };
  const question: RowQuestion = {
    id: "q",
    questions: [
      { header: "Colour", question: "Which colour?", options: [{ label: "Red", description: "Warm" }] },
      { header: "Fruits", question: "Which fruits?",
        options: [{ label: "Apple", description: "Crisp" }, { label: "Banana", description: "Soft" }] },
    ],
  };
  const page: Dialog = {
    choices: [{ digit: 1, label: "Yes", second: "", row: 3 }, { digit: 2, label: "No", second: "and say why", row: 4 },
      { digit: 3, label: "Other", second: "", row: 5 }],
    selected: 1, range: { from: 0, to: 6 },
  };

  it.each([
    ["serve's read with the posted question: its descriptions and its text, multi from a tick", read, question, {
      served: true, step: 2, question: "Which fruits?", multi: true, actions: read.actions, closing: [], open: false, exits: [{ digit: 5, label: "Chat about this" }],
      steps: [{ label: "Colour", answered: undefined }, { label: "Fruits", answered: true }, { label: "Submit", answered: undefined }],
      choices: [{ digit: 1, label: "Apple", second: "Crisp", ticked: true, free: false },
        { digit: 2, label: "Banana", second: "Soft", ticked: false, free: false },
        { digit: 3, label: "Type something", second: "", ticked: false, free: true }],
    }],
    ["serve's read with the posted question: multi the read's", { ...read, multi: false }, question, {
      served: true, step: 2, question: "Which fruits?", multi: false, actions: read.actions, closing: [], open: false, exits: [{ digit: 5, label: "Chat about this" }],
      steps: [{ label: "Colour", answered: undefined }, { label: "Fruits", answered: true }, { label: "Submit", answered: undefined }],
      choices: [{ digit: 1, label: "Apple", second: "Crisp", ticked: true, free: false },
        { digit: 2, label: "Banana", second: "Soft", ticked: false, free: false },
        { digit: 3, label: "Type something", second: "", ticked: false, free: true }],
    }],
    ["serve's read with no question: no descriptions, no text, multi from a tick", read, null, {
      served: true, step: 2, question: "", multi: true, actions: read.actions, closing: [], open: false, exits: [{ digit: 5, label: "Chat about this" }],
      steps: [{ label: "Colour", answered: undefined }, { label: "Fruits", answered: true }, { label: "Submit", answered: undefined }],
      choices: [{ digit: 1, label: "Apple", second: "", ticked: true, free: false },
        { digit: 2, label: "Banana", second: "", ticked: false, free: false },
        { digit: 3, label: "Type something", second: "", ticked: false, free: true }],
    }],
    ["serve's read whose labels are not the question's step: no descriptions, no text", { ...read, step: 1 }, question, {
      served: true, step: 1, question: "", multi: true, actions: read.actions, closing: [], open: false, exits: [{ digit: 5, label: "Chat about this" }],
      steps: [{ label: "Colour", answered: undefined }, { label: "Fruits", answered: true }, { label: "Submit", answered: undefined }],
      choices: [{ digit: 1, label: "Apple", second: "", ticked: true, free: false },
        { digit: 2, label: "Banana", second: "", ticked: false, free: false },
        { digit: 3, label: "Type something", second: "", ticked: false, free: true }],
    }],
    ["a bare read (the Submit tab): no choices, no actions", { step: 3 }, null, {
      served: true, step: 3, question: "", multi: false, actions: [], closing: [], exits: [], open: false, steps: [], choices: [],
    }],
  ] as [string, DialogRead, RowQuestion | null, KeysView][])("%s", (_, r, q, want) => {
    expect(keysViewOf(r, q, page, true, true, 3)).toEqual(want);
  });

  it("no read: the page's parse while the dialog takes a digit, its free row the one serve names while it takes text", () => {
    const view = keysViewOf(null, null, page, true, true, 3);
    expect(view).toEqual({
      served: false, step: 0, question: "", multi: false, actions: [], closing: [], exits: [], open: false, steps: [],
      choices: [{ digit: 1, label: "Yes", second: "", ticked: false, free: false },
        { digit: 2, label: "No", second: "and say why", ticked: false, free: false },
        { digit: 3, label: "Other", second: "", ticked: false, free: true }],
    });
    expect(keysViewOf(null, null, page, true, false, 3)?.choices.some((c) => c.free), "no text: no free row").toBe(false);
    expect(keysViewOf(null, null, page, false, true, 3), "no digits: nothing read").toBeNull();
    expect(keysViewOf(null, null, null, true, true, 3), "no parse: nothing read").toBeNull();
  });

  it("boxOpen is serve's open: the free row's answer box in the terminal, never the page's parse", () => {
    const v = keysViewOf(read, question, page, true, true, 3)!;
    expect(boxOpen(v), "serve's read keeps it closed").toBe(false);
    expect(boxOpen({ ...v, open: true }), "serve says it is open").toBe(true);
    expect(boxOpen({ ...v, open: true, served: false }), "the page's parse reads no box").toBe(false);
  });
});

// RV-354 #4: a multi-select with no tick and no posted question reads as one by the read's multi, so Enter moves on
// and Space toggles; a single choice's keys are unchanged.
describe("keyMove on serve's read with no question", () => {
  const read = (multi: boolean): DialogRead => ({
    steps: [{ label: "Colour" }, { label: "Fruits" }, { label: "Submit" }], step: 2, multi,
    choices: [{ digit: 1, label: "Apple", row: 18 }, { digit: 2, label: "Banana", row: 20 },
      { digit: 3, label: "Type something", free: true, row: 24 }],
    actions: ["choose", "text", "next", "back", "submit"],
  });
  const viewOf = (r: DialogRead) => {
    const v = keysViewOf(r, null, null, true, true, 3);
    if (!v) throw new Error("no view of a read");
    expect(v.choices.some((c) => c.ticked), "precondition: no row ticked").toBe(false);
    return v;
  };

  it("an empty multi-select: Enter is next, Space toggles the highlighted row", () => {
    const v = viewOf(read(true));
    expect(v.multi).toBe(true);
    expect(keyMove(v, "enter", 2)).toEqual({ do: "act", action: { name: "next" } });
    expect(keyMove(v, "space", 2)).toEqual({ do: "act", action: { name: "choose", digit: 2 } });
  });

  it("a single choice: Enter chooses the highlighted row, Space does nothing", () => {
    const v = viewOf(read(false));
    expect(v.multi).toBe(false);
    expect(keyMove(v, "enter", 2)).toEqual({ do: "act", action: { name: "choose", digit: 2 } });
    expect(keyMove(v, "space", 2)).toEqual({ do: "none" });
  });

  it("a read that says no multi beats a tick; one that does not say falls back to the tick", () => {
    const ticked = (r: DialogRead): DialogRead => ({ ...r, choices: r.choices?.map((c) => ({ ...c, ticked: c.digit === 1 })) });
    expect(keysViewOf(ticked(read(false)), null, null, true, true, 3)?.multi).toBe(false);
    const { multi: _, ...older } = ticked(read(true));
    expect(keysViewOf(older, null, null, true, true, 3)?.multi).toBe(true);
    const { multi: __, ...olderEmpty } = read(true);
    expect(keysViewOf(olderEmpty, null, null, true, true, 3)?.multi).toBe(false);
  });
});

describe("steadyTakes, sameStep", () => {
  const view = (over: Partial<KeysView>): KeysView => ({
    served: true, steps: [], step: 1, question: "", multi: false, actions: [], closing: [], exits: [], open: false,
    choices: [1, 2, 3].map((d) => ({ digit: d, label: `c${d}`, second: "", ticked: false, free: false })), ...over,
  });
  const fewer = view({ choices: view({}).choices.slice(0, 2) });
  const page = (labels: string[]) => view({ served: false, step: 0,
    choices: labels.map((label, i) => ({ digit: i + 1, label, second: "", ticked: false, free: false })) });

  it.each([
    ["a first view", null, view({}), true],
    ["the same step, as many choices (a tick, the highlight)", view({}), view({ multi: true }), true],
    ["the same step, more choices", fewer, view({}), true],
    ["another step, fewer choices", view({}), view({ step: 2, choices: [] }), true],
    ["serve's read after the page's", page(["Yes", "No"]), view({}), true],
    ["the page's parse of another dialog, fewer choices", page(["Red", "Green", "Blue"]), page(["Yes", "No"]), true],
    ["no dialog", view({}), null, false],
    ["the same step, fewer choices", view({}), fewer, false],
    ["a frame serve no longer reads, the page parsing it", view({}), page(["c1", "c2", "c3"]), false],
    ["the page's parse of the same dialog, fewer choices", page(["Red", "Green", "Blue"]), page(["Red", "Green"]), false],
  ] as [string, KeysView | null, KeysView | null, boolean][])("%s", (_, shown, cur, want) => {
    expect(steadyTakes(shown, cur)).toBe(want);
  });

  it("serve's reads by step number; the page's by their first choice's words", () => {
    expect(sameStep(view({}), view({ choices: [] }))).toBe(true);
    expect(sameStep(view({}), view({ step: 2 }))).toBe(false);
    expect(sameStep(page(["Red"]), page(["Red", "Green"]))).toBe(true);
    expect(sameStep(page(["Red"]), page(["Yes"]))).toBe(false);
    expect(sameStep(view({}), page(["c1", "c2", "c3"]))).toBe(false);
  });
});

describe("marksOf", () => {
  const parsed = (selected: number | null): Dialog => ({
    choices: [{ digit: 1, label: "A", second: "", row: 0 }, { digit: 2, label: "B", second: "", row: 1 }], selected,
    range: { from: 0, to: 2 },
  });
  it.each([
    ["the frame's highlight", NO_MARKS, false, parsed(2), { lit: 2, blind: false }],
    ["a frame with choices and no highlight: blind", { lit: 1, blind: false }, true, parsed(null), { lit: null, blind: true }],
    ["no parse on the same step keeps the last marks", { lit: 1, blind: false }, true, null, { lit: 1, blind: false }],
    ["no parse on another step: none", { lit: 1, blind: true }, false, null, NO_MARKS],
  ] as [string, Marks, boolean, Dialog | null, Marks][])("%s", (_, prev, same, page, want) => {
    expect(marksOf(prev, same, page)).toEqual(want);
  });
});
