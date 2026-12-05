import { describe, expect, it } from "vitest";
import { dialogChoices, styled, type SelectedBy } from "./dialog";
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
  by: SelectedBy;
  free: number | null;
  from: number;
}

const claudeQ = (from: number, word: string, cap = false): Want => ({
  labels: ["Red", "Green", "Blue", "Type something.", "Chat about this"],
  seconds: [...["red", "green", "blue"].map((c) => `${word} ${cap ? c[0].toUpperCase() + c.slice(1) : c}`), "", ""],
  selected: 1, by: "glyph", free: 4, from,
});
const claudeP = (from: number, two: string, twoSecond: string): Want => ({
  labels: ["Yes", two, "Yes, and switch to auto mode · auto mode handles these prompts for you", "No"],
  seconds: ["", twoSecond, "", ""], selected: 1, by: "glyph", free: null, from,
});
const codexP = (from: number, cmd: string, wrapped: boolean): Want => ({
  labels: [
    "Yes, proceed (y)",
    `Yes, and don't ask again for commands that start with \`${cmd}\`${wrapped ? "" : " (p)"}`,
    "No, and tell Codex what to do differently (esc)",
  ],
  seconds: ["", wrapped ? "(p)" : "", ""], selected: 1, by: "glyph", free: null, from,
});
const codexQ = (from: number): Want => ({
  labels: ["Red", "Green", "Blue", "Other"], seconds: ["", "", "", ""], selected: 1, by: "glyph", free: 4, from,
});
// Codex's trust dialog is numbered, so the rule reads its choices; its digits do nothing (the probe), which the row's
// dialog.digits says, not the screen.
const codexT = (from: number): Want => ({
  labels: ["Trust and continue", "Back to Agent Command Center"], seconds: ["", ""], selected: 1, by: "glyph", free: null, from,
});
const opencodeQ = (from: number, seconds: string[], selected: number | null): Want => ({
  labels: ["Red", "Green", "Blue", "Type your own answer"], seconds: [...seconds, ""],
  selected, by: selected ? "style" : "none", free: 4, from,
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
    seconds: ["", "", "", ""], selected: 1, by: "glyph", free: null, from: 21,
  }],
  // agy's write-in takes no typed text until it is selected: no free-text choice
  ["dialogs/agy-herdr-question.txt", {
    labels: ["Red", "Green", "Blue", "Write-in..."], seconds: ["", "", "", ""], selected: 1, by: "glyph", free: null, from: 21,
  }],
  ["dialogs/agy-herdr-trust.txt", null],
  ["dialogs/agy-hc-trust.txt", null],
  ["dialogs/agy-rex-trust.txt", null],
  // no dialog: pi's numbered list in prose reads as choices; the caller reads choices only while the agent is blocked
  ["dialogs/pi-hc-no-dialog-prose-list.txt", {
    labels: ["read - Read file contents", "bash - Execute bash commands", "edit - Edit files", "write - Write files"],
    seconds: ["", "", "", ""], selected: null, by: "none", free: null, from: 4,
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
    expect([d.selected, d.by]).toEqual([want.selected, want.by]);
    expect(d.choices.filter((c) => c.free).map((c) => c.digit)).toEqual(want.free === null ? [] : [want.free]);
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
    expect([d?.selected, d?.by]).toEqual([null, "none"]);
  });

  it("style selects only the one odd row among three or more", () => {
    const a = "#61afef", g = "#abb2bf";
    expect(dialogChoices([row(["1. A", g]), row(["2. B", a]), row(["3. C", g])])?.selected).toBe(2);
    expect(dialogChoices([row(["1. A", a]), row(["2. B", g])])?.by).toBe("none");
    expect(dialogChoices([row(["1. A", a]), row(["2. B", g]), row(["3. C", "#ffffff"])])?.by).toBe("none");
    expect(dialogChoices([row(["1. A", g]), row(["2. B", g]), row(["3. C", g])])?.by).toBe("none");
  });

  it("no numbered row: no dialog", () => {
    expect(dialogChoices([row(["> Yes, I trust this folder"]), row(["  No, exit"])])).toBeNull();
    expect(dialogChoices([])).toBeNull();
  });
});
