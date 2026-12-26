import { describe, expect, test } from "vitest";
import { deleteWords, FRAME_POLICY, framed, imageLetter, imageNames, kindWord, lineCount, news, pick, repoPath, sizeText, startsWrapped, titleHeading } from "./shown";
import type { Shown } from "../client/types";

describe("a shown page's words", () => {
  test.each([
    ["never opened", 1, 0, "new"],
    ["never opened, shown again", 3, 0, "new"],
    ["opened, shown again since", 3, 2, "updated"],
    ["opened as it is", 3, 3, ""],
  ])("news: %s", (_, rev, seen_rev, want) => {
    expect(news({ rev, seen_rev })).toBe(want);
  });

  test.each<[Shown["kind"], string, string]>([
    ["image", "/r/a.png", "image"],
    ["markdown", "/r/a.md", "markdown"],
    ["html", "/r/a.html", "HTML page"],
    ["text", "/r/a.ts", "code"],
    ["text", "/r/a.log", "text"],
  ])("kindWord: %s %s", (kind, path, want) => {
    expect(kindWord({ kind, path })).toBe(want);
  });

  test("kindWord: a page of several images says how many", () => {
    const im = { type: "image/png", path: "/r/a.png", bytes: 1 };
    expect(kindWord({ kind: "images", path: "", images: [im, im, im, im] })).toBe("4 images");
  });

  test("imageLetter: A for the first, L for the twelfth", () => {
    expect([0, 1, 11].map(imageLetter)).toEqual(["A", "B", "L"]);
  });

  test.each([
    ["different names", ["/r/a.png", "/s/b.png"], ["a.png", "b.png"]],
    ["two equal names: their folders too, the third alone", ["/r/one/a.png", "/r/two/a.png", "/r/two/b.png"], ["one/a.png", "two/a.png", "b.png"]],
    ["equal folders too: as many as tell them apart", ["/r/x/out/a.png", "/r/y/out/a.png"], ["x/out/a.png", "y/out/a.png"]],
    ["the same file twice", ["/r/one/a.png", "/r/one/a.png"], ["one/a.png", "one/a.png"]],
  ])("imageNames: %s", (_, paths, want) => {
    expect(imageNames(paths)).toEqual(want);
  });

  test.each([[0, "0 B"], [1023, "1023 B"], [1024, "1 KB"], [18_500, "18 KB"], [1024 * 1024 - 1, "1.0 MB"], [1_468_006, "1.4 MB"]])(
    "sizeText: %i", (n, want) => {
      expect(sizeText(n)).toBe(want);
    });

  test.each([["", 0], ["a", 1], ["a\n", 1], ["a\nb", 2], ["a\n\n", 2]])("lineCount: %j", (text, want) => {
    expect(lineCount(text)).toBe(want);
  });
});

test.each([
  ["/r/notes.txt", true], ["/r/serve.LOG", true], ["/r/Makefile", true], ["/r/.gitignore", true], ["/r.d/LICENSE", true],
  ["/r/term.ts", false], ["/r/a.json", false], ["/r/.eslintrc.json", false], ["/r/a.txt.gz", false],
])("startsWrapped: %s is %s", (path, want) => {
  expect(startsWrapped(path)).toBe(want);
});

test.each([
  ["under the main checkout", "/w/pj/docs/a.md", "/w/pj", "docs/a.md"],
  ["under a lane", "/w/pj-wt/L-01/web/a.png", "/w/pj", "web/a.png"],
  ["beside them", "/w/pj2/a.md", "/w/pj", "/w/pj2/a.md"],
  ["a file in the lanes' folder itself", "/w/pj-wt/a.md", "/w/pj", "/w/pj-wt/a.md"],
  ["the root not known yet", "/w/pj/a.md", "", "/w/pj/a.md"],
])("repoPath: %s", (_, path, root, want) => {
  expect(repoPath(path, root)).toBe(want);
});

test.each([
  ["the first heading's words", "intro\n\n# Own links\n\n## The rule", "Own links", "h-own-links"],
  ["--title named the page", "# Own links", "Something else", ""],
  ["no level-1 heading", "## The rule", "a.md", ""],
  ["a heading in a code block", "```\n# Own links\n```", "Own links", ""],
  ["a title the store cut at 200 characters", "# " + "é".repeat(250), "é".repeat(200), "h-section"],
  ["a control character the store took out", "# Own\u0007 links", "Own links", "h-own-links"],
])("titleHeading: %s", (_, text, title, want) => {
  expect(titleHeading(text, title)).toBe(want);
});

describe("framed", () => {
  const META = `<meta http-equiv="Content-Security-Policy" content="${FRAME_POLICY}">`;

  test("the policy lets the file run its own scripts and load nothing from an address", () => {
    expect(FRAME_POLICY).toBe("default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; webrtc 'block'; " +
      "style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:");
    expect(FRAME_POLICY, "it would end the attribute").not.toContain('"');
  });

  test.each([
    ["a whole page", "<!doctype html><html><head><title>x</title></head><body>x</body></html>"],
    ["a comment left open", "<!-- <p>x"],
    ["a policy of its own", `<meta http-equiv="Content-Security-Policy" content="default-src *">`],
    ["text that closes a tag", `"><script>x()</script>`],
    ["nothing", ""],
  ])("%s: the policy comes first, the file after it unchanged", (_, html) => {
    expect(framed(html)).toBe(META + html);
  });
});

test("deleteWords says which files a delete takes: all, all but those that stay, or none; one page in the singular", () => {
  const page = (stays: number, images = 0) => ({ stays, images: images ? Array.from({ length: images }, () => ({ type: "image/png", path: "/a.png", bytes: 1 })) : undefined });
  const where = "in a project or outside the temp folders";
  for (const [pages, want] of [
    [[page(0), page(0)], "obor deletes its copies and the agents' files. This cannot be undone."],
    [[page(1), page(0), page(2, 4)], `obor deletes its copies and the agents' files. 3 files ${where} stay. This cannot be undone.`],
    [[page(1), page(1)], `obor deletes its copies. 2 files ${where} stay. This cannot be undone.`],
    [[page(0)], "obor deletes its copy and the agent's file. This cannot be undone."],
    [[page(1)], `obor deletes its copy. 1 file ${where} stays. This cannot be undone.`],
    [[page(1, 4)], `obor deletes its copies and the agent's files. 1 file ${where} stays. This cannot be undone.`],
  ] as const) expect(deleteWords([...pages])).toBe(want);
});

test("pick gives a row, or every row between it and the one clicked before, the state it gets, and leaves the others", () => {
  const order = ["a", "b", "c", "d", "e"];
  for (const [ticked, id, on, from, want] of [
    ["e", "b", true, "", "be"],
    ["be", "b", false, "", "e"],
    ["b", "d", true, "b", "bcd"],
    ["d", "b", true, "d", "bcd"],
    ["abcde", "d", false, "b", "ae"],
    ["b", "b", false, "b", ""],
    ["a", "c", true, "gone", "ac"],
  ] as const) {
    const before = new Set(ticked);
    expect([...pick(before, order, id, on, from)].sort().join(""), `${ticked}: ${id} ${on} from ${from}`).toBe(want);
    expect([...before].join(""), "the old set is not changed").toBe(ticked);
  }
});
