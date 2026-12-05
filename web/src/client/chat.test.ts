// An agent's chat as the client holds it: the transcript's rows from the stream's message events and the pages read
// back before them, kept to one session and reset.
import { describe, expect, it } from "vitest";
import { applyMessage, applyPage, emptyChat, nextPage, pageFailed, resumeFrom } from "./chat";
import type { MessageEvent, MessageRow, MessagesPage } from "./types";

// The chat reader's rule: a scripted sequence of stream events (ev) and pages (page, with the reset count it was asked
// in: "now" the chat's at that step), each step checked by the rows held, the next page's offset and the resume point.
const row = (off: number, text: string, role = "assistant"): MessageRow => ({ role, text, off });
type Step =
  | { ev: MessageEvent }
  | { page: MessagesPage; asked?: "now" | "before" };
type Want = { texts: string[]; next: number | null; paged?: boolean; from?: { from?: number; session?: string } };

describe("the chat reader's rule", () => {
  const first: Step = { ev: { agent: "a", session: "s1", messages: [], end: 300 } };
  const tail: Step = { page: { session: "s1", messages: [row(100, "A"), row(200, "B")], start: 100, end: 300 } };
  const cases: [string, [Step, Want][]][] = [
    ["first the stream's end, then the page back from it", [
      [first, { texts: [], next: 300, paged: false, from: { from: 300, session: "s1" } }],
      [tail, { texts: ["A", "B"], next: 100, paged: true }],
    ]],
    ["appended events add at the end and move the resume point; a page back still goes before the first row", [
      [first, { texts: [], next: 300 }],
      [{ ev: { agent: "a", session: "s1", messages: [row(300, "C", "user")], end: 350 } }, { texts: ["C"], next: 300 }],
      [tail, { texts: ["A", "B", "C"], next: 100, from: { from: 350, session: "s1" } }],
      [{ ev: { agent: "a", session: "s1", messages: [], end: 350 } }, { texts: ["A", "B", "C"], next: 100 }],
    ]],
    ["a reset clears the rows and starts again at its end; a page asked before it is dropped", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100 }],
      [{ ev: { agent: "a", session: "s1", messages: [], end: 80, reset: true } }, { texts: [], next: 80, paged: false, from: { from: 80, session: "s1" } }],
      [{ page: { session: "s1", messages: [row(0, "old")], start: 0, end: 80 }, asked: "before" }, { texts: [], next: 80, paged: false }],
      [{ page: { session: "s1", messages: [row(0, "new")], start: 0, end: 80 } }, { texts: ["new"], next: null, paged: true }],
    ]],
    ["another session is a reset: its page is read, the old session's is dropped", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100 }],
      [{ ev: { agent: "a", session: "s2", messages: [], end: 40 } }, { texts: [], next: 40, from: { from: 40, session: "s2" } }],
      [{ page: { session: "s1", messages: [row(0, "s1")], start: 0, end: 40 } }, { texts: [], next: 40, paged: false }],
      [{ page: { session: "s2", messages: [row(0, "s2")], start: 0, end: 40 } }, { texts: ["s2"], next: null }],
    ]],
    ["paging stops at start 0", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100 }],
      [{ page: { session: "s1", messages: [row(0, "Z", "user")], start: 0, end: 100 } }, { texts: ["Z", "A", "B"], next: null }],
    ]],
    ["a first event at end 0 is already paged: the rows that come append, nothing to page back", [
      [{ ev: { agent: "a", session: "s1", messages: [], end: 0 } }, { texts: [], next: null, paged: true, from: { from: 0, session: "s1" } }],
      [{ ev: { agent: "a", session: "s1", messages: [row(0, "hi", "user")], end: 30 } }, { texts: ["hi"], next: null, paged: true, from: { from: 30, session: "s1" } }],
    ]],
    ["a reset to an empty transcript is already paged: the rows that come append, nothing to page back", [
      [first, { texts: [], next: 300 }],
      [tail, { texts: ["A", "B"], next: 100, paged: true }],
      [{ ev: { agent: "a", session: "s1", messages: [], end: 0, reset: true } }, { texts: [], next: null, paged: true, from: { from: 0, session: "s1" } }],
      [{ ev: { agent: "a", session: "s1", messages: [row(0, "again", "user")], end: 40 } }, { texts: ["again"], next: null, paged: true }],
    ]],
    ["a page that does not end where the rows start is dropped", [
      [first, { texts: [], next: 300 }],
      [{ page: { session: "s1", messages: [row(0, "X")], start: 0, end: 250 } }, { texts: [], next: 300, paged: false }],
    ]],
  ];
  it.each(cases)("%s", (_, steps) => {
    let c = emptyChat();
    expect(nextPage(c), "precondition: nothing to page before the stream's end").toBeNull();
    expect(resumeFrom(c), "precondition: no resume point").toEqual({});
    let gen = c.gen;
    for (const [i, [step, want]] of steps.entries()) {
      if ("ev" in step) c = applyMessage(c, step.ev);
      else c = applyPage(c, step.page, step.asked === "before" ? gen : c.gen);
      gen = "ev" in step && step.ev.reset ? gen : c.gen;
      expect(c.rows.map((r) => r.text), `step ${i}: rows`).toEqual(want.texts);
      expect(nextPage(c), `step ${i}: next page`).toBe(want.next);
      if (want.paged !== undefined) expect(c.paged, `step ${i}: paged`).toBe(want.paged);
      if (want.from) expect(resumeFrom(c), `step ${i}: resume point`).toEqual(want.from);
    }
  });

  it("pageFailed marks the chat's own reset only", () => {
    const c = applyMessage(emptyChat(), first.ev);
    expect(pageFailed(c, c.gen, "no answer").failed).toBe("no answer");
    expect(pageFailed(c, c.gen - 1, "no answer")).toBe(c);
  });
});
