// The Terminal on an Android phone's composing keyboard (the android project: Chrome with the Galaxy S9+ profile). Gboard
// and the Samsung keyboard send no key per letter: a word is a composition, typed when it ends (here Chrome's own IME
// input, Input.imeSetComposition letter by letter then Input.insertText for the commit), and a space or Return is an
// edit (insertText).
import { expect, open, scripted, test, writesWhen } from "./kit";

test("Terminal: a composing keyboard's words and spaces are typed once each, and the input box is emptied after each word", async ({ page, request }) => {
  const s = await scripted(request, "keys");
  await open(page, s, "term");
  await expect(page.locator(".term-view")).toHaveAttribute("data-state", "live");
  await expect(page.locator(".term-view canvas")).toBeVisible();
  const input = page.locator(".term-view .screen textarea");
  await page.tap(".term-view canvas", { position: { x: 40, y: 40 } });
  await expect(input, "the tap focused the terminal's input box").toBeFocused();
  const ime = await page.context().newCDPSession(page);
  // word composes w letter by letter and commits it
  const word = async (w: string) => {
    for (let i = 1; i <= w.length; i++) await ime.send("Input.imeSetComposition", { text: w.slice(0, i), selectionStart: i, selectionEnd: i });
    await expect(input, "the composition is in the box while it lasts").toHaveValue(w);
    await ime.send("Input.insertText", { text: w });
    await expect(input, "emptied after the word: nothing left to compose again").toHaveValue("");
  };

  await word("hello");
  await ime.send("Input.insertText", { text: " " });
  await word("world");
  const writes = await writesWhen(request, s, 3);
  expect(writes.map((w) => w.method)).toEqual(["term", "term", "term"]);
  expect(writes.map((w) => w.req.text ?? w.req.keys), "each word and the space, once").toEqual(["hello", ["space"], "world"]);
});
