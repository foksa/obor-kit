import { describe, expect, it } from "vitest";
import { cellWidth, kinds, reflow, screenWidth, type Block, type Kind, type Paragraph, type Range } from "./reflow";
import { rows, type Row, type ScreenFormat } from "./sgr";

// The rule over the probe's saved reads (docs/research/console-probes-screen.md): herdr's .ansi, Rex's .vt and hc's
// text reads, with each sample's input area as its kind's chrome rule finds it (kinds/*/kind/chrome_test.go) and each
// dialog sample's marked rows (from the last paragraph before the first numbered choice to the end).
const samples = import.meta.glob("./testdata/screens/*.{ansi,vt,txt}", { query: "?raw", import: "default", eager: true }) as Record<
  string,
  string
>;
const sample = (name: string): string => {
  const s = samples[`./testdata/screens/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  return s;
};
const formatOf = (name: string): ScreenFormat => (name.endsWith(".ansi") ? "ansi" : name.endsWith(".vt") ? "vt" : "text");
const read = (name: string) => rows(sample(name), formatOf(name));
const textOf = (r: { runs: { text: string }[] }) => r.runs.map((x) => x.text).join("");
const baseOf = (name: string) => name.replace(/\.(ansi|vt|txt)$/, "");

// each screen once: herdr's and Rex's styled reads, hc's text reads
const screens = Object.keys(samples)
  .map((k) => k.replace("./testdata/screens/", ""))
  .filter((n) => /\.(ansi|vt)$/.test(n) || (n.startsWith("hc-") && n.endsWith(".txt")))
  .sort();

// chrome: the input area's rows, [from, to) 0-based, as the kinds' rules find them
const chrome: Record<string, [number, number]> = {
  "herdr-claude-idle": [35, 41], "herdr-claude-working": [35, 41], "herdr-claude-draft-1": [35, 41], "herdr-claude-draft-3": [33, 41],
  "hc-claude-idle": [115, 120], "hc-claude-working": [115, 120], "rex-claude-idle": [19, 24], "rex-claude-working": [19, 24],
  "herdr-codex-idle": [35, 41], "herdr-codex-working": [35, 41], "herdr-codex-draft-1": [35, 41], "herdr-codex-draft-3": [33, 41],
  "hc-codex-idle": [116, 120], "hc-codex-working": [116, 120], "rex-codex-idle": [19, 24], "rex-codex-working": [19, 24],
  "herdr-opencode-idle": [33, 40], "herdr-opencode-working": [33, 40], "herdr-opencode-home": [20, 40],
  "herdr-opencode-draft-1": [33, 40], "herdr-opencode-draft-3": [31, 40], "hc-opencode-idle": [113, 119],
  "hc-opencode-working": [113, 119], "rex-opencode-idle": [17, 24], "rex-opencode-working": [17, 24],
  "herdr-pi-idle": [35, 41], "herdr-pi-working": [35, 41], "herdr-pi-draft-1": [35, 41], "herdr-pi-draft-3": [33, 41],
  "hc-pi-idle": [115, 120], "hc-pi-working": [115, 120], "rex-pi-idle": [19, 24], "rex-pi-working": [19, 24],
  "herdr-claude-answer-list": [30, 35],
};
// dialog: the first marked row (0-based); the mark runs to the screen's end
const dialog: Record<string, number> = {
  "herdr-claude-dialog": 27, "herdr-codex-dialog": 32, "herdr-opencode-dialog": 27, "hc-claude-dialog": 107,
  "hc-codex-dialog": 112, "hc-opencode-dialog": 107, "rex-claude-dialog": 11, "rex-codex-dialog": 15, "rex-opencode-dialog": 11,
};
const keptOf = (name: string, rs: Row[]): Range[] => {
  const base = baseOf(name);
  const kept: Range[] = [];
  if (chrome[base]) kept.push({ from: chrome[base][0], to: chrome[base][1] });
  if (dialog[base] !== undefined) kept.push({ from: dialog[base], to: rs.length });
  return kept;
};
const blocksOf = (name: string): { rs: Row[]; bs: Block[] } => {
  const rs = read(name);
  return { rs, bs: reflow(rs, keptOf(name, rs)) };
};
const paragraphs = (bs: Block[]): Paragraph[] => bs.flatMap((b) => ("paragraph" in b ? [b.paragraph] : []));
// joins are the pairs of rows A-B (1-based) that are one paragraph
const joins = (bs: Block[]): string[] =>
  paragraphs(bs).flatMap((p) => Array.from({ length: p.to - p.from - 1 }, (_, k) => `${p.from + k + 1}-${p.from + k + 2}`));
// paragraphAt is the paragraph that holds row n (1-based); undefined: the row is drawn as a row
const paragraphAt = (bs: Block[], n: number) => paragraphs(bs).find((p) => n - 1 >= p.from && n - 1 < p.to);
const isRow = (bs: Block[], n: number) => bs.some((b) => "at" in b && b.at === n - 1);
// alone is whether row n (1-based) joins nothing: a row of another kind, or a text row that is a paragraph of its own
const alone = (bs: Block[], n: number) => isRow(bs, n) || bs.some((b) => "paragraph" in b && b.paragraph.from === n - 1 && b.paragraph.to === n);
const runsText = (p: Paragraph) => p.runs.map((r) => r.text).join("");

// Every sample's joins (the design's list, docs/ui/agent-control.md "Change list by file"); every sample not listed
// has none. The draft samples hold the idle samples' wrapped prompt above their box, and herdr-pi-working's prompt
// sits at rows 5-6 and 22-23 of the sample.
const expected: Record<string, string[]> = {
  "herdr-claude-answer-list": ["10-11", "11-12", "15-16", "17-18", "19-20", "26-27"],
  "herdr-claude-dialog": ["3-4", "14-15", "23-24"],
  "herdr-claude-idle": ["7-8"],
  "herdr-claude-working": ["7-8", "18-19"],
  "herdr-codex-dialog": ["7-8"],
  "herdr-codex-idle": ["6-7"],
  "herdr-codex-working": ["6-7", "15-16"],
  "herdr-codex-draft-1": ["8-9"],
  "herdr-codex-draft-3": ["8-9"],
  "herdr-opencode-dialog": ["2-3", "19-20"],
  "herdr-opencode-idle": ["5-6"],
  "herdr-opencode-working": ["5-6", "14-15"],
  "herdr-opencode-draft-1": ["5-6"],
  "herdr-opencode-draft-3": ["5-6"],
  "herdr-pi-idle": ["12-13"],
  "herdr-pi-working": ["5-6", "22-23"],
  "herdr-pi-draft-1": ["12-13"],
  "herdr-pi-draft-3": ["12-13"],
  "rex-claude-dialog": ["7-8"],
  "rex-claude-idle": ["12-13", "13-14"],
  "rex-claude-working": ["1-2", "2-3", "9-10", "17-18"],
  "rex-codex-dialog": ["3-4"],
  "rex-codex-idle": ["11-12"],
  "rex-codex-working": ["2-3", "11-12"],
  "rex-opencode-dialog": ["3-4"],
  "rex-opencode-idle": ["7-8", "8-9"],
  "rex-opencode-working": ["6-7"],
  "rex-pi-idle": ["3-4"],
  "rex-pi-working": ["2-3"],
  "hc-pi-idle": ["34-35"],
  "hc-pi-working": ["34-35"],
};

describe("reflow over the probe's samples", () => {
  it("finds every screen and the inputs it is tested with", () => {
    expect(screens).toHaveLength(46);
    for (const base of [...Object.keys(chrome), ...Object.keys(dialog), ...Object.keys(expected)]) {
      expect(screens.map(baseOf), base).toContain(base);
    }
  });

  it.each(screens)("%s: its joins are exactly the listed ones", (name) => {
    expect(joins(blocksOf(name).bs)).toEqual(expected[baseOf(name)] ?? []);
  });
});

// The design's table of hard cases ("Cases the samples show, and the rule's answer"), one test per row.
describe("the hard cases", () => {
  it("prompts on a painted band (Claude, Codex, OpenCode) join and keep the band", () => {
    for (const [name, a] of [["herdr-claude-working.ansi", 7], ["herdr-codex-working.ansi", 6], ["herdr-opencode-working.ansi", 5]] as const) {
      const { rs, bs } = blocksOf(name);
      expect(rs[a - 1].painted, `${name}: precondition, a band`).toBeTruthy();
      const p = paragraphAt(bs, a)!;
      expect(p && [p.from, p.to], name).toEqual([a - 1, a + 1]);
      expect(p.painted, name).toBe(rs[a - 1].painted);
      const textBg = rs[a - 1].runs[rs[a - 1].runs.length - 1].bg;
      expect(textBg, `${name}: precondition, the text sits on a background`).toBeTruthy();
      expect(p.runs.every((r) => r.bg === textBg), `${name}: every run of its text on the band`).toBe(true);
    }
  });

  it("herdr-codex-working 6-7: a link on one side of the join and plain text on the other joins", () => {
    const { rs, bs } = blocksOf("herdr-codex-working.ansi");
    expect(rs[5].runs.some((r) => r.link), "precondition: row 6 has no link").toBe(false);
    expect(rs[6].runs.some((r) => r.link?.href === "https://example.com/sc-probe"), "precondition: row 7 starts with the link").toBe(true);
    expect(joins(bs)).toContain("6-7");
    expect(runsText(paragraphAt(bs, 6)!)).toContain("the link probe (https://example.com/sc-probe), then");
  });

  it("herdr-opencode-working 5-6: a URL broken after // joins with no space and links whole", () => {
    const { rs, bs } = blocksOf("herdr-opencode-working.ansi");
    expect(textOf(rs[4])).toMatch(/\[probe\]\(https:\/\/$/);
    expect(rs[4].runs.some((r) => r.link) || rs[5].runs.some((r) => r.link), "precondition: neither part links").toBe(false);
    const p = paragraphAt(bs, 5)!;
    expect(runsText(p)).toContain("[probe](https://example.com/sc-probe), then");
    const link = p.runs.filter((r) => r.link);
    expect(link.map((r) => [r.text, r.link!.href])).toEqual([["https://example.com/sc-probe", "https://example.com/sc-probe"]]);
  });

  it("herdr-opencode-working 13-22: a gutter-only row ends the paragraph, and the gutter glyph's style must match", () => {
    const { rs, bs } = blocksOf("herdr-opencode-working.ansi");
    expect(joins(bs).filter((j) => +j.split("-")[0] >= 13 && +j.split("-")[0] <= 22)).toEqual(["14-15"]);
    for (const n of [13, 16, 20, 22]) expect(isRow(bs, n), `row ${n}: gutter only`).toBe(true);
    const gutter = (r: Row) => r.runs.find((x) => x.text === "┃")!;
    expect(gutter(rs[13]).fg, "precondition: the prompt's purple gutter is not the tool block's").not.toBe(gutter(rs[20]).fg);
    // row 15 with the tool block's gutter colour no longer continues row 14
    const recoloured = { ...rs[14], runs: rs[14].runs.map((x) => (x.text === "┃" ? { ...x, fg: gutter(rs[20]).fg } : x)) };
    const changed = [...rs.slice(0, 14), recoloured, ...rs.slice(15)];
    expect(joins(reflow(changed, keptOf("herdr-opencode-working", rs)))).not.toContain("14-15");
  });

  it("herdr-claude-working 22-23: same text column, but A ends at column 20: rows", () => {
    const { bs } = blocksOf("herdr-claude-working.ansi");
    expect(paragraphAt(bs, 22)!.column, "precondition: the same text column").toBe(paragraphAt(bs, 23)!.column);
    expect(joins(bs)).not.toContain("22-23");
  });

  it("rex-claude-working 17-18: a no-break space after ⎿ counts as a space: joins", () => {
    const { rs, bs } = blocksOf("rex-claude-working.vt");
    expect(textOf(rs[16])).toContain("⎿ \u00a0Tip");
    expect(joins(bs)).toContain("17-18");
    expect(paragraphAt(bs, 17)!.column).toBe(5);
  });

  it("Codex's status rows (herdr 38-39, Rex 22-23): the input area never joins; … ends a row too", () => {
    // Rex's row 23 in row 22's body colour (in the sample their colours differ, so test 5 keeps them apart too): the
    // rows pass every other test, and the input area still keeps them rows
    const rex = read("rex-codex-working.vt");
    const body = rex[21].runs.reduce((a, b) => (b.text.length > a.text.length ? b : a)).fg;
    const recoloured = [...rex.slice(0, 22), { ...rex[22], runs: rex[22].runs.map((r) => ({ ...r, fg: body })) }, ...rex.slice(23)];
    expect(joins(reflow(recoloured)), "precondition: they join outside the input area").toContain("22-23");
    expect(joins(reflow(recoloured, keptOf("rex-codex-working", rex)))).not.toContain("22-23");
    expect(joins(blocksOf("rex-codex-working.vt").bs)).not.toContain("22-23");
    const herdr = read("herdr-codex-working.ansi");
    expect(textOf(herdr[38])).toMatch(/…$/);
    expect(joins(reflow(herdr)), "herdr's B is cut, input area or not").not.toContain("38-39");
  });

  it("herdr-codex-dialog 1: an earlier prompt cut at the top ends in …: it joins nothing but wraps (a text row)", () => {
    const { rs, bs } = blocksOf("herdr-codex-dialog.ansi");
    expect(textOf(rs[0])).toMatch(/\[probe\]\(https:\/\/exa…$/);
    expect(paragraphAt(bs, 1)).toMatchObject({ from: 0, to: 1 });
  });

  it("herdr-claude-dialog 23-40, rex-codex-dialog 19-22: the prompt above the dialog joins; the dialog's rows never join, its text rows wrap", () => {
    const claude = blocksOf("herdr-claude-dialog.ansi").bs;
    expect(joins(claude)).toContain("23-24");
    for (let n = 25; n <= 40; n++) expect(alone(claude, n), `herdr-claude-dialog row ${n}`).toBe(true);
    expect(paragraphAt(claude, 30), "the ❯ 1. Red row wraps: a paragraph of its own").toMatchObject({ from: 29, to: 30, column: 5 });
    const { rs, bs } = blocksOf("rex-codex-dialog.vt");
    expect(textOf(rs[19])).toMatch(/^ {2}2\. Yes, and don't ask/);
    for (let n = 19; n <= 22; n++) expect(alone(bs, n), `rex-codex-dialog row ${n}`).toBe(true);
  });

  it("herdr-pi-working: its thinking's list items are paragraphs, the marker their prefix; its prompt (no band, indent 1) joins", () => {
    const { rs, bs } = blocksOf("herdr-pi-working.ansi");
    expect(textOf(rs[9])).toMatch(/^ 1\. The letters/);
    for (const n of [10, 11, 12]) {
      const p = paragraphAt(bs, n);
      expect(p, `row ${n}`).toMatchObject({ from: n - 1, to: n, column: 4 });
      expect(textOf({ runs: p!.prefix }), `row ${n}`).toBe(` ${n - 9}. `);
    }
    for (const a of [5, 22]) {
      expect(paragraphAt(bs, a), `prompt row ${a}`).toMatchObject({ from: a - 1, to: a + 1, column: 1 });
      expect(paragraphAt(bs, a)!.painted).toBeUndefined();
    }
  });

  it("herdr-claude-draft-3 35-37: the owner's own line breaks are the input area, and short rows fail anyway", () => {
    const rs = read("herdr-claude-draft-3.ansi");
    expect(textOf(rs[34])).toBe("❯\u00a0SCD draft one");
    expect(joins(reflow(rs, keptOf("herdr-claude-draft-3", rs)))).toEqual([]);
    expect(joins(reflow(rs)).filter((j) => ["35-36", "36-37"].includes(j))).toEqual([]);
  });

  it("herdr-shell 4-7, rex-shell 2-10: a row that fills the last column never joins: each wraps on its own", () => {
    for (const [name, filled] of [["herdr-shell.ansi", [4, 5, 6]], ["rex-shell.vt", [2, 4, 5, 7, 8, 9]]] as const) {
      const { rs, bs } = blocksOf(name);
      for (const n of filled) {
        expect([...textOf(rs[n - 1])].length, `${name} row ${n}: precondition, it fills the screen`).toBe(screenWidth(rs));
        expect(paragraphAt(bs, n), `${name} row ${n}`).toMatchObject({ from: n - 1, to: n });
      }
      expect(joins(bs), name).toEqual([]);
    }
  });

  it("rex-shell 11-12: output ending at 43 before a prompt whose first word would not fit is no wrap (A < ¾ W)", () => {
    // the text read: no inverse run makes row 11 painted, so the width test alone decides
    const rs = read("rex-shell.txt");
    const [a, b] = [textOf(rs[10]), textOf(rs[11])];
    expect([a.length, b.split(" ")[0].length, screenWidth(rs)], "precondition: 43 + 1 + 34 > 80 - 4").toEqual([43, 34, 80]);
    expect(joins(reflow(rs))).not.toContain("11-12");
  });

  it("hc-shell 2: hc's 278-column row is the widest and fills the last column: no join", () => {
    const { rs, bs } = blocksOf("hc-shell.txt");
    expect(screenWidth(rs)).toBe(278);
    expect([...textOf(rs[1])].length).toBe(278);
    expect(alone(bs, 2)).toBe(true);
    expect(joins(bs)).toEqual([]);
  });

  it("hc-claude-working 13, 19: nothing wrapped, so each text row is a paragraph of one row with its hanging indent", () => {
    const { bs } = blocksOf("hc-claude-working.txt");
    expect(joins(bs)).toEqual([]);
    for (const n of [13, 19]) {
      const p = paragraphAt(bs, n)!;
      expect(p, `row ${n}`).toMatchObject({ from: n - 1, to: n, column: 2 });
      expect(textOf({ runs: p.prefix })).toBe("❯ ");
    }
  });

  it("Claude's logo rows (block glyphs on a black background) stay rows on every terminal", () => {
    let checked = 0;
    for (const name of screens.filter((n) => n.includes("-claude-"))) {
      const { rs, bs } = blocksOf(name);
      rs.forEach((r, i) => {
        if (!textOf(r).includes("▐▛")) return;
        checked++;
        expect(isRow(bs, i + 1), `${name} row ${i + 1}`).toBe(true);
      });
    }
    expect(checked, "precondition: logo rows").toBeGreaterThan(3);
  });

  it("each row's kind on the samples: blank, rule, grid (logo, box drawing, an aligned gap, a selection bar), text", () => {
    const cases: [string, Record<number, Kind>][] = [
      ["herdr-claude-working.ansi", { 1: "blank", 2: "grid", 3: "grid", 4: "grid", 7: "text", 8: "text", 22: "text", 36: "rule", 37: "text", 39: "text" }],
      ["herdr-opencode-working.ansi", { 5: "text", 13: "blank", 38: "grid", 39: "grid" }],
      ["herdr-codex-dialog.ansi", { 1: "text", 14: "grid", 36: "grid", 37: "text" }],
    ];
    const codex = read("herdr-codex-dialog.ansi");
    expect(codex[35].runs.some((r) => r.inverse || r.bg), "precondition: Codex's selected choice is painted").toBe(true);
    for (const [name, want] of cases) {
      const ks = kinds(read(name));
      for (const [n, k] of Object.entries(want)) expect(ks[+n - 1], `${name} row ${n}`).toBe(k);
    }
  });

  it("herdr-claude-answer-list (the owner's case, 119 columns): each list item wraps under its text and joins its continuation", () => {
    const { rs, bs } = blocksOf("herdr-claude-answer-list.ansi");
    expect(screenWidth(rs)).toBe(119);
    for (const [a, words] of [[15, "Links: on desktop"], [17, "Reflow: on a narrow"], [19, "Hidden input box: the agent's"]] as const) {
      expect(textOf(rs[a - 1]), `precondition: row ${a} is an item`).toMatch(/^ {2}- /);
      const p = paragraphAt(bs, a)!;
      expect(p, `row ${a}`).toMatchObject({ from: a - 1, to: a + 1, column: 4 });
      expect(textOf({ runs: p.prefix })).toBe("  - ");
      expect(runsText(p).startsWith(words), `row ${a}`).toBe(true);
      expect(p.runs[0].bold, `row ${a}: its bold label kept`).toBe(true);
    }
    expect(runsText(paragraphAt(bs, 15)!)).toBe("Links: on desktop a link opens a new tab; on a phone it opens a sheet with the URL, Open and Copy, and Cancel closes it.");
    for (const n of [23, 24]) expect(paragraphAt(bs, n), `row ${n}: a one-row item`).toMatchObject({ from: n - 1, to: n, column: 4 });
    expect(paragraphAt(bs, 14), "the line before the items stays apart").toMatchObject({ from: 13, to: 14 });
  });

  it("OpenCode on herdr and Rex: W counts the painted ground (119, 80), the text ends short of it, and the prompt joins", () => {
    for (const [name, w, a] of [["herdr-opencode-working.ansi", 119, 5], ["rex-opencode-working.vt", 80, 6]] as const) {
      const { rs, bs } = blocksOf(name);
      expect(screenWidth(rs), name).toBe(w);
      expect([...textOf(rs[a - 1])].length, `${name}: precondition, the text ends before W`).toBeLessThan(w);
      expect(rs[a - 1].fill, `${name}: precondition, a painted edge`).toBeGreaterThan(0);
      expect(joins(bs), name).toContain(`${a}-${a + 1}`);
    }
  });
});

// The rule on rows built for one test each: the width W, the paragraph's text and its join.
describe("reflow", () => {
  const ESC = "\x1b";
  const ansi = (...lines: string[]) => rows(lines.join("\r\n"), "ansi");
  const text = (...lines: string[]) => rows(lines.join("\n"), "text");
  const ruler = "x".repeat(44); // W = 44: a row passes ¾ W past 33, and a word fits after it up to 40

  it("W is the widest row: wide characters take two cells, a painted row's trailing cells count", () => {
    expect(cellWidth("a")).toBe(1);
    expect(cellWidth("界")).toBe(2);
    expect(screenWidth(text("ab", "界界界"))).toBe(6);
    expect(screenWidth(ansi(`ab${ESC}[48;5;4m      ${ESC}[0m`, "abc"))).toBe(8);
  });

  it("a paragraph is the first row's prefix and one text joined by one plain space on its background", () => {
    const rs = ansi(
      `${ESC}[1m❯${ESC}[0m one two three four five six seven eight`,
      `  nine ten`,
      ruler + "  ",
    );
    const [p] = paragraphs(reflow(rs));
    expect(p).toMatchObject({ from: 0, to: 2, column: 2 });
    expect(p.prefix.map((r) => [r.text, r.bold])).toEqual([["❯", true], [" ", false]]);
    expect(runsText(p)).toBe("one two three four five six seven eight nine ten");
  });

  it("test 5: a bold word at the join does not count, another body style or background does", () => {
    const a = `one two three four five six seven ${ESC}[1meight${ESC}[0m`;
    expect(joins(reflow(ansi(a, "nine ten", ruler)))).toEqual(["1-2"]);
    expect(joins(reflow(ansi(a, `${ESC}[31mnine ten${ESC}[0m`, ruler)))).toEqual([]);
    expect(joins(reflow(ansi(a, `${ESC}[44mnine ten${ESC}[0m`, ruler)))).toEqual([]);
  });

  it("an OSC 8 link with one id on both rows is one link, and the joining space is in no link", () => {
    const open = `${ESC}]8;id=7;https://example.com/a${ESC}\\`;
    const close = `${ESC}]8;;${ESC}\\`;
    const rs = ansi(`one two three four five six seven ${open}eight${close}`, `${open}nine${close} ten`, ruler);
    const [p] = paragraphs(reflow(rs));
    expect(p.to).toBe(2);
    const linked = p.runs.filter((r) => r.link);
    expect(linked.map((r) => [r.text, r.link!.href, r.link!.id])).toEqual([
      ["eight", "https://example.com/a", "7"],
      ["nine", "https://example.com/a", "7"],
    ]);
    expect(p.runs.find((r) => r.text === " " && !r.link), "the space between them").toBeTruthy();
  });

  it("a mark or a list marker never continues a paragraph; held rows never join but wrap", () => {
    expect(joins(reflow(text("one two three four five six seven eight", "• nine ten", ruler)))).toEqual([]);
    expect(joins(reflow(text("one two three four five six seven eight", "- nine ten", ruler)))).toEqual([]);
    const rs = text("one two three four five six seven eight", "nine ten", ruler);
    expect(joins(reflow(rs)), "precondition: they join").toEqual(["1-2"]);
    const bs = reflow(rs, [{ from: 1, to: 2 }]);
    expect(joins(bs)).toEqual([]);
    expect(paragraphAt(bs, 2), "the held row: a paragraph of its own").toMatchObject({ from: 1, to: 2 });
  });

  it("a list item is a paragraph: its marker the prefix, its text column after it, its continuation at that column joined", () => {
    const bs = reflow(text("1. one two three four five six seven", "   eight nine", ruler));
    expect(joins(bs)).toEqual(["1-2"]);
    const p = paragraphAt(bs, 1)!;
    expect(p).toMatchObject({ from: 0, to: 2, column: 3 });
    expect(textOf({ runs: p.prefix })).toBe("1. ");
    expect(runsText(p)).toBe("one two three four five six seven eight nine");
    expect(joins(reflow(text("1. one two three four five six seven", "eight nine", ruler))), "B at the marker's column").toEqual([]);
  });

  it("tables, boxes, rules and blank rows are rows of their kind; a text row is a paragraph", () => {
    const rs = text("a   b", "│ box │", "────", "", "  ┃", "a row cut…", ruler);
    const want: Kind[] = ["grid", "grid", "rule", "blank", "blank", "text"];
    expect(kinds(rs).slice(0, 6)).toEqual(want);
    const bs = reflow(rs);
    expect(bs.slice(0, 5).map((b) => "at" in b && b.kind)).toEqual(want.slice(0, 5));
    expect(paragraphAt(bs, 6)).toMatchObject({ from: 5, to: 6 });
  });
});
