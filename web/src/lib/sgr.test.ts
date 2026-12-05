import { describe, expect, it } from "vitest";
import { MIN_CONTRAST, contrast, palette, rows, termVars, type Row, type Run, type ScreenFormat } from "./sgr";

// The probe's saved reads (docs/research/console-probes-screen.md): each terminal's styled form (herdr .ansi, Rex .vt)
// beside its text form (.txt) of the same screen; hc has the text form only.
const samples = import.meta.glob("./testdata/screens/*.{ansi,vt,txt}", { query: "?raw", import: "default", eager: true }) as Record<
  string,
  string
>;
const sample = (name: string): string => {
  const s = samples[`./testdata/screens/${name}`];
  if (s === undefined) throw new Error(`no sample ${name}`);
  return s;
};
const names = Object.keys(samples).map((k) => k.replace("./testdata/screens/", ""));
const formatOf = (name: string): ScreenFormat => (name.endsWith(".ansi") ? "ansi" : name.endsWith(".vt") ? "vt" : "text");
const textOf = (row: Row) => row.runs.map((r) => r.text).join("");
const read = (name: string) => rows(sample(name), formatOf(name));
const rowWith = (rs: Row[], pattern: RegExp): Row => {
  const found = rs.filter((r) => pattern.test(textOf(r)));
  if (found.length !== 1) throw new Error(`${found.length} rows match ${pattern}`);
  return found[0];
};
const runOf = (row: Row, text: string): Run => {
  const run = row.runs.find((r) => r.text.trim() === text);
  if (!run) throw new Error(`no run ${JSON.stringify(text)} in ${JSON.stringify(textOf(row))}`);
  return run;
};
const plain = { bold: false, dim: false, italic: false, underline: false, inverse: false };
const rgb = (hex: string): [number, number, number] => {
  const v = parseInt(hex.slice(1), 16);
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255];
};

// Sample rows whose two reads (styled, then text) caught a spinner at another frame (as internal/app/shellpane's
// TestStripEverySampleIsItsText): such a row may differ from its text in that one glyph.
const spinnerRows: Record<string, number[]> = { "rex-claude-working.vt": [16], "rex-opencode-working.vt": [1, 13], "rex-pi-working.vt": [20] };
const spinner = (ch: string) => "✻✽✶✳✢·*".includes(ch) || (ch.codePointAt(0)! >= 0x2800 && ch.codePointAt(0)! <= 0x28ff);
const oneFrameApart = (a: string, b: string) => {
  const [ra, rb] = [[...a], [...b]];
  if (ra.length !== rb.length) return false;
  const diff = ra.map((ch, i) => [ch, rb[i]]).filter(([x, y]) => x !== y);
  return diff.length === 1 && spinner(diff[0][0]) && spinner(diff[0][1]);
};

describe("rows over the probe's samples", () => {
  const styled = names.filter((n) => !n.endsWith(".txt"));
  it("finds every sample", () => {
    expect(styled).toHaveLength(33);
    expect(names.filter((n) => n.startsWith("hc-"))).toHaveLength(12);
  });

  // herdr's text read ends each row with "\n" where its ansi read separates rows by "\r\n", so the rows compared end
  // at the last non-blank one on both sides.
  it.each(styled)("%s: the rows' text is the .txt sample, row for row", (name) => {
    expect(sample(name)).toContain("\x1b[");
    const got = read(name).map(textOf);
    while (got.length && got[got.length - 1] === "") got.pop();
    const want = sample(name.replace(/\.(ansi|vt)$/, ".txt")).replace(/\n+$/, "").split("\n");
    expect(got.length).toBe(want.length);
    want.forEach((w, i) => {
      if (got[i] !== w && spinnerRows[name]?.includes(i + 1) && oneFrameApart(got[i], w)) return;
      expect(got[i], `row ${i + 1}`).toBe(w);
    });
  });

  it.each(names.filter((n) => n.startsWith("hc-")))("%s: a text sample gives its rows as plain runs", (name) => {
    const rs = read(name);
    expect(rs.map(textOf).join("\n")).toBe(sample(name).split("\n").map((r) => r.replace(/ +$/, "")).join("\n"));
    expect(rs.some((r) => r.runs.length > 0)).toBe(true);
    for (const r of rs) {
      expect(r.painted).toBeUndefined();
      for (const run of r.runs) {
        expect(run).toMatchObject(plain);
        expect(run.fg).toBeUndefined();
        expect(run.bg).toBeUndefined();
        if (run.link) expect(run.link.terminal).toBe(false); // a printed URL, linked
      }
    }
  });

  it.each(["herdr-claude-dialog.ansi", "rex-claude-dialog.vt"])("%s: Claude's selected choice in its colour", (name) => {
    const rs = read(name);
    const selected = rowWith(rs, /^❯ 1\. Red$/);
    expect(runOf(selected, "❯").fg).toBe("#b1b9f9");
    expect(runOf(selected, "Red").fg).toBe("#b1b9f9");
    const other = rowWith(rs, /^ {2}2\. Green$/);
    expect(other.runs.map((r) => r.fg)).not.toContain("#b1b9f9");
    expect(runOf(other, "2.").fg).toBe("#999999");
  });

  it.each(["herdr-codex-dialog.ansi", "rex-codex-dialog.vt"])("%s: Codex's selected choice is one bold, inverse line", (name) => {
    const rs = read(name);
    const selected = rowWith(rs, /^› 1\. Yes, proceed \(y\)$/);
    expect(selected.runs).toHaveLength(1);
    expect(selected.runs[0]).toMatchObject({ bold: true, inverse: true, fg: "var(--term-bg)", bg: "var(--term-fg)" });
    expect(selected.painted).toBe("var(--term-fg)");
    const other = rowWith(rs, /^ {2}3\. No, and tell Codex/);
    expect(other.runs.some((r) => r.inverse)).toBe(false);
  });

  // In the samples OpenCode's choice rows share one background (33;37;43, in a row painted 40;44;52); the selected
  // choice shows by its number and label in the accent (97;175;239), the others' in grey.
  it.each(["herdr-opencode-dialog.ansi", "rex-opencode-dialog.vt"])("%s: OpenCode's selected choice by style alone", (name) => {
    const rs = read(name);
    const selected = rowWith(rs, /^ {2}┃ {2}1\. Red$/);
    const other = rowWith(rs, /^ {2}┃ {2}2\. Green$/);
    expect(selected.painted).toBe("#282c34");
    expect(runOf(selected, "Red")).toMatchObject({ fg: "#61afef", bg: "#21252b" });
    expect(runOf(selected, "1.").fg).toBe("#61afef");
    expect(runOf(other, "Green")).toMatchObject({ fg: "#abb2bf", bg: "#21252b" });
    expect(runOf(other, "2.").fg).not.toBe("#61afef");
  });

  const terminalLinks = (name: string) => read(name).flatMap((r) => r.runs.filter((run) => run.link?.terminal));
  it.each([
    ["rex-claude-idle.vt", 1],
    ["rex-codex-idle.vt", 2],
    ["rex-pi-idle.vt", 4],
  ] as const)("%s: Rex's OSC 8 links kept", (name, count) => {
    const links = terminalLinks(name);
    expect(links).toHaveLength(count);
    for (const l of links) expect(l).toMatchObject({ text: "probe", link: { href: "https://example.com/sc-probe", terminal: true } });
  });
  it("Rex keeps Claude's link id and colour", () => {
    expect(terminalLinks("rex-claude-idle.vt")[0]).toMatchObject({ fg: "var(--term-12)", link: { id: "1rpmt5g" } });
  });

  it("herdr's reads carry no OSC 8 link; a URL Claude printed is linked from the text", () => {
    const herdr = styled.filter((n) => n.startsWith("herdr-"));
    expect(herdr).toHaveLength(21);
    for (const n of herdr) expect(terminalLinks(n), n).toEqual([]);
    const row = rowWith(read("herdr-claude-idle.ansi"), /^ {2}probe \(https:/);
    expect(row.runs.map((r) => r.text)).toEqual(["  probe (", "https://example.com/sc-probe", ")"]);
    expect(row.runs[1].link).toEqual({ href: "https://example.com/sc-probe", terminal: false });
  });
});

describe("rows, case by case", () => {
  const ESC = "\x1b";
  const one = (s: string, format: ScreenFormat = "ansi") => {
    const rs = rows(s, format);
    expect(rs).toHaveLength(1);
    return rs[0];
  };

  it("a reset mid-row ends the style and the colours", () => {
    const r = one(`${ESC}[1;3;4;38;5;1;48;5;0mred${ESC}[0mplain${ESC}[mbare`);
    expect(r.runs).toEqual([
      { text: "red", fg: "var(--term-1)", bg: "var(--term-0)", bold: true, dim: false, italic: true, underline: true, inverse: false },
      { text: "plainbare", ...plain },
    ]);
  });

  it("the 16 colours by name in every encoding, the 256 cube and greys, truecolour as sent", () => {
    const r = one(`${ESC}[31ma${ESC}[91mb${ESC}[38;5;9mc${ESC}[38;5;196md${ESC}[38;5;67me${ESC}[38;5;244mf${ESC}[38;2;177;185;249mg${ESC}[38:2::1:2:3;102mh${ESC}[39;49mi`);
    expect(r.runs.map((x) => [x.text, x.fg, x.bg])).toEqual([
      ["a", "var(--term-1)", undefined],
      ["bc", "var(--term-9)", undefined],
      ["d", "#ff0000", undefined],
      ["e", "#5f87af", undefined],
      ["f", "#808080", undefined],
      ["g", "#b1b9f9", undefined],
      ["h", expect.stringMatching(/^#/), "var(--term-10)"],
      ["i", undefined, undefined],
    ]);
    expect(termVars()).toMatchObject({ "--term-bg": "#121416", "--term-fg": "#c9ced6", "--term-1": "#f26d6d", "--term-15": "#e6e8eb" });
    expect(Object.keys(termVars())).toHaveLength(19);
  });

  it("inverse swaps foreground and background after defaults resolve; 27 undoes it", () => {
    const r = one(`${ESC}[7mbar${ESC}[38;5;1;48;2;10;20;30mswap${ESC}[27mback`);
    expect(r.runs.map((x) => [x.text, x.fg, x.bg, x.inverse])).toEqual([
      ["bar", "var(--term-bg)", "var(--term-fg)", true],
      ["swap", "#0a141e", "var(--term-1)", true],
      ["back", "var(--term-1)", "#0a141e", false],
    ]);
  });

  it("dim mixes the foreground 60 % into its background; 22 ends bold and dim", () => {
    const r = one(`${ESC}[1;2;38;2;255;255;255mdim${ESC}[22mfull`);
    // 0.6·255 + 0.4·(18, 20, 22) = (160, 161, 162)
    expect(r.runs[0]).toMatchObject({ text: "dim", fg: "#a0a1a2", dim: true, bold: true });
    expect(r.runs[1]).toMatchObject({ text: "full", fg: "#ffffff", dim: false, bold: false });
  });

  it("an unknown SGR is ignored, the known ones beside it kept; other sequences are dropped, never text", () => {
    const r = one(`${ESC}[5;1;9;8;53mx${ESC}[?25l${ESC}[2J${ESC}]0;title\x07${ESC}(By${ESC}[12;3H`);
    expect(r.runs).toEqual([{ text: "xy", ...plain, bold: true }]);
  });

  it("Rex's CSI n C is n spaces with no background or style", () => {
    const r = one(`${ESC}[1;48;5;4ma${ESC}[3Cb`, "vt");
    expect(r.runs.map((x) => [x.text, x.bg, x.bold])).toEqual([
      ["a", "var(--term-4)", true],
      ["   ", undefined, false],
      ["b", "var(--term-4)", true],
    ]);
  });

  it("rows end at \\n, a \\r is dropped, and the style carries across rows", () => {
    const rs = rows(`${ESC}[38;5;2mone\r\ntwo\n\nfour`, "vt");
    expect(rs.map(textOf)).toEqual(["one", "two", "", "four"]);
    expect(rs[1].runs[0].fg).toBe("var(--term-2)");
    expect(rs[2].runs).toEqual([]);
  });

  it("a printed URL is linked without its trailing punctuation or unmatched bracket", () => {
    const r = one(`see https://example.com/a_(b)?q=1). and (http://x.org/p], 'https://y.io/z'! ftp://no.pe`);
    const links = r.runs.filter((x) => x.link);
    expect(links.map((x) => x.text)).toEqual(["https://example.com/a_(b)?q=1", "http://x.org/p", "https://y.io/z"]);
    expect(links.every((x) => x.link?.terminal === false)).toBe(true);
    expect(textOf(r)).toBe(`see https://example.com/a_(b)?q=1). and (http://x.org/p], 'https://y.io/z'! ftp://no.pe`);
  });

  it("a printed URL across runs links each part and keeps their styles", () => {
    const r = one(`go ${ESC}[1mhttps://exa${ESC}[22mmple.com/x.`);
    expect(r.runs.map((x) => [x.text, x.bold, x.link?.href])).toEqual([
      ["go ", false, undefined],
      ["https://exa", true, "https://example.com/x"],
      ["mple.com/x", false, "https://example.com/x"],
      [".", false, undefined],
    ]);
  });

  it("a URL inside an OSC 8 run is not linked twice", () => {
    const r = one(`${ESC}]8;id=7;https://a.example/t${ESC}\\https://b.example/shown${ESC}]8;;${ESC}\\ after`, "vt");
    expect(r.runs).toEqual([
      { text: "https://b.example/shown", ...plain, link: { href: "https://a.example/t", terminal: true, id: "7" } },
      { text: " after", ...plain },
    ]);
  });

  it("an OSC 8 link to file:// stays text and its URI is dropped; BEL ends it too", () => {
    const r = one(`${ESC}]8;;file:///Users/x/.obor/config.json\x07config.json${ESC}]8;;\x07 and ${ESC}]8;;https://ok.example/\x07ok${ESC}]8;;\x07`, "vt");
    expect(r.runs).toEqual([
      { text: "config.json and ", ...plain },
      { text: "ok", ...plain, link: { href: "https://ok.example/", terminal: true } },
    ]);
    expect(JSON.stringify(r)).not.toContain("file:");
  });

  it("the guard lifts a dark-on-dark foreground to 3:1 and leaves box and block glyphs as sent", () => {
    const r = one(`${ESC}[38;2;30;34;40;48;2;18;20;22m┃ low ▀▀${ESC}[0m${ESC}[38;5;0m█`);
    expect(contrast(rgb("#1e2228"), rgb(palette.bg))).toBeLessThan(MIN_CONTRAST); // the precondition: it starts low
    const [edge, word, block, solid] = r.runs;
    expect([edge.text, word.text, block.text, solid.text]).toEqual(["┃", " low ", "▀▀", "█"]);
    expect(edge.fg).toBe("#1e2228");
    expect(block.fg).toBe("#1e2228");
    expect(solid.fg).toBe("var(--term-0)"); // no letter: not lifted
    expect(word.fg).toMatch(/^#[0-9a-f]{6}$/);
    const ratio = contrast(rgb(word.fg!), [18, 20, 22]);
    expect(ratio).toBeGreaterThanOrEqual(MIN_CONTRAST);
    expect(ratio).toBeLessThan(MIN_CONTRAST + 0.3); // lifted to 3:1, not to white
  });

  it("the guard keeps deliberate grey and the hue of what it lifts", () => {
    expect(one(`${ESC}[38;2;153;153;153mgrey`).runs[0].fg).toBe("#999999");
    const blue = one(`${ESC}[38;2;20;30;90mblue`).runs[0].fg!;
    const [r, g, b] = rgb(blue);
    expect(b).toBeGreaterThan(r);
    expect(b).toBeGreaterThan(g);
    expect(contrast([r, g, b], rgb(palette.bg))).toBeGreaterThanOrEqual(MIN_CONTRAST);
  });

  it("a row of line glyphs and spaces is a rule; one with text is not", () => {
    expect(one(`${ESC}[38;2;136;136;136m──────── ════${ESC}[0m`).rule).toBe(true);
    expect(one("━━━━▀▀▄▄╌╌").rule).toBe(true);
    expect(one("── ⠦ Working ──").rule).toBe(false);
    expect(one("╹▀▀▀▀").rule).toBe(false);
    expect(one("").rule).toBe(false);
  });

  it("a row whose trailing spaces carry a background is painted in it, the spaces dropped and counted", () => {
    const r = one(`${ESC}[48;2;55;55;55m❯ hi      ${ESC}[0m`);
    expect(r.painted).toBe("#373737");
    expect(r.fill).toBe(6);
    expect(textOf(r)).toBe("❯ hi");
    const bare = one(`hi${ESC}[48;2;55;55;55m${ESC}[0m   `);
    expect(bare.painted).toBeUndefined();
    expect(textOf(bare)).toBe("hi");
    const empty = one(`${ESC}[48;5;4m    `);
    expect(empty).toEqual({ runs: [], painted: "var(--term-4)", fill: 4, rule: false });
  });
});
