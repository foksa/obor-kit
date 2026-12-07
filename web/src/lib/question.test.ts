import { describe, expect, test } from "vitest";
import type { AgentRow } from "../client/types";
import {
  DIALOG_MS, KEPT_MS, askedOf, closedLine, closes, endedLine, keptFor, leftLine, lifeExpire, lifePressed, lifeStep, noLife,
  otherPageLine, questionOf, statusEnds, submittedLine, type Asked, type Life, type LifeRead, type Question, type RowQuestion,
} from "./question";
import type { DialogRead } from "../client/types";

// The Answer panel's dialog rules by table: the row's question and its word on how a question ended as the page takes
// them, the life's two holds (a word: gone at once; none: KEPT_MS), its pressed flag, and the status lines.

const single: Question = {
  header: "Release", question: "Which release?",
  options: [{ label: "v0.51.0", description: "Inside the cap" }, { label: "v0.52.0", description: "" }],
};
const rq = (...questions: Question[]): RowQuestion => ({ id: "toolu_1", questions });

const row = (status: string, question: unknown, asked?: unknown): AgentRow =>
  ({ name: "pj-lead", role: "lead", status, can: { screen: true, prompt: true, interrupt: true, resume: false, answer: true, start: false, messages: false }, question, asked } as AgentRow);
const wire = { id: "toolu_1", questions: [{ header: "Release", question: "Which release?", options: [{ label: "v0.51.0", description: "Inside the cap" }, { label: "v0.52.0", description: "" }], multi: false }] };
const nine = Array.from({ length: 9 }, (_, i) => ({ label: `o${i}`, description: "" }));

describe("questionOf", () => {
  test.each([
    ["a blocked row's question", row("blocked", wire), rq(single)],
    ["agy's: no header, no descriptions (absent keys read as empty)", row("blocked", { id: "a", questions: [{ question: "Go?", options: [{ label: "yes" }] }] }),
      { id: "a", questions: [{ header: "", question: "Go?", options: [{ label: "yes", description: "" }] }] }],
    ["none on a row that is not blocked", row("working", wire), null],
    ["none without a question", row("blocked", undefined), null],
    ["none without an id", row("blocked", { ...wire, id: "" }), null],
    ["none with no questions", row("blocked", { id: "a", questions: [] }), null],
    ["none past 8 questions", row("blocked", { id: "a", questions: Array(9).fill(wire.questions[0]) }), null],
    ["none past 8 options", row("blocked", { id: "a", questions: [{ ...wire.questions[0], options: nine }] }), null],
    ["none with an option without a label", row("blocked", { id: "a", questions: [{ ...wire.questions[0], options: [{ label: "" }] }] }), null],
    ["none with a question without text", row("blocked", { id: "a", questions: [{ ...wire.questions[0], question: "" }] }), null],
  ] as [string, AgentRow, RowQuestion | null][])("%s", (_, r, want) => {
    expect(questionOf(r)).toEqual(want);
  });
  test("none for no row", () => expect(questionOf(null)).toBeNull());
});

describe("askedOf", () => {
  test.each([
    ["closed in the terminal, on an idle row", row("idle", undefined, { id: "q1", how: "terminal", at: 1 }), { id: "q1", how: "terminal" }],
    ["answered from the web, on a blocked row", row("blocked", undefined, { id: "q1", how: "web", at: 1 }), { id: "q1", how: "web" }],
    ["none without it", row("idle", undefined), null],
    ["none without an id", row("idle", undefined, { id: "", how: "web" }), null],
    ["none with another how", row("idle", undefined, { id: "q1", how: "page" }), null],
  ] as [string, AgentRow, Asked | null][])("%s", (_, r, want) => {
    expect(askedOf(r)).toEqual(want);
  });
  test("none for no row", () => expect(askedOf(null)).toBeNull());
});

describe("keptFor", () => {
  test.each([
    ["no word: kept", false, KEPT_MS],
    ["a word: gone at once", true, 0],
  ] as [string, boolean, number][])("%s", (_, word, want) => {
    expect(keptFor(word)).toBe(want);
  });
});

describe("lifeStep: the panel's dialog, one owner", () => {
  const now = 50_000;
  const at = (type: "question" | "permission", since: number, id = ""): AgentRow =>
    ({ ...row("blocked", id ? { id, questions: [single] } : undefined), dialog: { type, digits: true, text: false }, since });
  const read = (r: AgentRow | null, more: Partial<LifeRead> = {}): LifeRead =>
    ({ agent: "pj-lead", row: r, stale: false, closed: "", now, ...more });
  const step = (...reads: LifeRead[]): Life => reads.reduce(lifeStep, noLife("pj-lead"));

  test("its key: the question's id, else the dialog's type and the since it started at; a since off by one keeps it", () => {
    expect(step(read(at("question", 100, "q1"))).key).toBe("pj-lead q q1");
    expect(step(read(at("permission", 100)), read(at("permission", 101))).key).toBe("pj-lead d permission 100");
    expect(step(read(at("permission", 100)), read(at("permission", 200))).key, "another spell").toBe("pj-lead d permission 200");
  });

  // the life's two holds for a question that leaves the row: a word ends it at once, none keeps it KEPT_MS
  test.each([
    ["asked for its id: a word, gone at once", row("working", undefined, { id: "q1", how: "web", at: 1 }), 0],
    ["closed in the terminal: a word, gone at once", row("working", undefined, { id: "q1", how: "terminal", at: 1 }), 0],
    ["idle: a word, gone at once", row("idle", undefined), 0],
    ["stopped: a word, gone at once", row("stopped", undefined), 0],
    ["blocked with no can.answer: a word, gone at once", { ...row("blocked", undefined), can: { ...row("blocked", undefined).can, answer: false } }, 0],
    ["working, asked for another id: no word, kept", row("working", undefined, { id: "q2", how: "web", at: 1 }), KEPT_MS],
    ["working with no word: kept", row("working", undefined), KEPT_MS],
  ] as [string, AgentRow, number][])("a recorded question that leaves, %s", (_, r, ms) => {
    const first = step(read(at("question", 100, "q1")));
    expect(first.key, "precondition: held").toBe("pj-lead q q1");
    const next = lifeStep(first, read(r));
    if (ms === 0) {
      expect(next.key, "gone").toBe("");
      return;
    }
    expect(next.key, "kept").toBe(first.key);
    expect(next.until, "for KEPT_MS").toBe(now + ms);
    expect(lifeStep(next, read(r)), "a repeat of the same read keeps the hold").toBe(next);
  });

  test.each([
    ["a question", at("question", 100, "q1"), KEPT_MS],
    ["an unrecorded question", at("question", 100), KEPT_MS],
    ["a permission dialog", at("permission", 100), DIALOG_MS],
  ] as [string, AgentRow, number][])("%s through a working blink: held, its last row kept; back blocked (since anew) the same key", (_, r, ms) => {
    const first = step(read(r));
    const held = lifeStep(first, read(row("working", undefined)));
    expect(held.key).toBe(first.key);
    expect(held.until, "the dialog hold").toBe(now + ms);
    expect(held.row, "its last row").toBe(r);
    const back = lifeStep(held, read({ ...r, since: 104 }));
    expect(back.key, "the same key").toBe(first.key);
    expect(back.until, "live again").toBe(0);
    expect(lifeExpire(held, read(row("working", undefined))).key, "the hold over: none").toBe("");
  });

  test("pressed: set by a key from here, kept through a blink with the same key, never on the next dialog", () => {
    const first = step(read(at("question", 100, "q1")));
    expect(first.pressed, "precondition: nothing pressed").toBe(false);
    const pressed = lifePressed(first);
    expect(pressed.pressed).toBe(true);
    expect(lifePressed(pressed), "a second press changes nothing").toBe(pressed);
    expect(lifePressed(noLife("pj-lead")).pressed, "no dialog: nothing to mark").toBe(false);
    const blink = lifeStep(pressed, read(row("working", undefined)));
    const back = lifeStep(blink, read(at("question", 104, "q1")));
    expect(back.key, "precondition: the same dialog").toBe(first.key);
    expect(back.pressed, "kept with the same key").toBe(true);
    const next = lifeStep(back, read(at("question", 200, "q2")));
    expect(next.key, "precondition: the next dialog").toBe("pj-lead q q2");
    expect(next.pressed, "the next dialog starts clean").toBe(false);
  });

  test("a closing action answered done ends it at once; its stale blocked row is not taken; another dialog is", () => {
    const r = at("question", 100);
    const first = step(read(r));
    const ended = lifeStep(first, read(r, { closed: first.key }));
    expect(ended.key, "ended").toBe("");
    expect(lifeStep(ended, read({ ...r }, { closed: first.key })).key, "the stale row: still none").toBe("");
    expect(lifeStep(ended, read(at("question", 300))).key, "the next dialog").toBe("pj-lead d question 300");
    const moved = lifeStep(ended, read(row("working", undefined)));
    expect(moved.ended, "the row moved on: nothing stale left").toBeNull();
  });

  test.each([["a recorded question", "q1"], ["an unrecorded question", ""]])(
    "%s, Submit in flight, the status stale: a done closing reply ends it at once; the stale row stays not shown until a fresh status shows another dialog",
    (_, id) => {
      const r = at("question", 100, id);
      const first = step(read(r));
      const stale = lifeStep(first, read(r, { stale: true }));
      expect(stale, "precondition: the stale read alone changes nothing").toBe(first);
      const ended = lifeStep(stale, read(r, { stale: true, closed: first.key }));
      expect(ended.key, "ended at once").toBe("");
      expect(ended.ended, "the ended dialog's identity kept").toEqual({ q: id, type: "question", since: 100 });
      expect(lifeStep(ended, read(r, { stale: true, closed: first.key })), "a repeat stale read: nothing").toBe(ended);
      const fresh = lifeStep(ended, read({ ...r }, { closed: first.key }));
      expect(fresh.key, "the fresh stale row: still not shown").toBe("");
      expect(fresh.ended, "its identity still kept").toEqual(ended.ended);
      const next = lifeStep(fresh, read(at("question", 300, id ? "q2" : ""), { closed: first.key }));
      expect(next.key, "a fresh status shows another dialog").toBe(id ? "pj-lead q q2" : "pj-lead d question 300");
      expect(next.ended).toBeNull();
    });

  test("a closing action started after the status went stale, answered done, ends it at once", () => {
    const r = at("permission", 100);
    const first = step(read(r));
    const stale = lifeStep(first, read(null, { stale: true }));
    expect(stale.key, "precondition: held while stale").toBe(first.key);
    const ended = lifeStep(stale, read(null, { stale: true, closed: stale.key }));
    expect(ended.key, "ended at once").toBe("");
    expect(ended.ended).toEqual({ q: "", type: "permission", since: 100 });
  });

  test("while the status is stale, a pending, refused or partial closing reply (no closed key) changes nothing", () => {
    const first = step(read(at("question", 100, "q1")));
    expect(lifeStep(first, read(at("question", 100, "q1"), { stale: true, closed: "" }))).toBe(first);
    expect(lifeStep(first, read(at("question", 100, "q1"), { stale: true, closed: "pj-lead q other" })), "another dialog's key").toBe(first);
  });

  test("a stale read changes nothing; a torn poll holds the question", () => {
    const first = step(read(at("question", 100, "q1")));
    expect(lifeStep(first, read(row("idle", undefined), { stale: true }))).toBe(first);
    const torn = lifeStep(first, read(at("question", 100)));
    expect(torn.q?.id, "the question held").toBe("q1");
    expect(torn.until).toBe(now + KEPT_MS);
    expect(lifeExpire(torn, read(at("question", 100))).key, "its hold over: the unrecorded dialog").toBe("pj-lead d question 100");
    const blank = lifeStep(first, read({ ...row("blocked", undefined), since: 100 }));
    expect(blank.key, "no dialog at all, the blocked spell's own: held").toBe(first.key);
    expect(blank.q?.id, "the question held").toBe("q1");
    expect(blank.row?.status, "the row drawn is the one read").toBe("blocked");
    const permission = step(read(at("permission", 100)));
    const permBlank = lifeStep(permission, read({ ...row("blocked", undefined), since: 100 }));
    expect(permBlank.key, "a permission's no-dialog frame: held").toBe(permission.key);
    expect(permBlank.until, "for DIALOG_MS").toBe(now + DIALOG_MS);
  });
});

describe("statusEnds and closes", () => {
  test.each([
    ["idle", true], ["stopped", true], [undefined, true], ["", true], ["working", false], ["blocked", false],
  ] as [string | undefined, boolean][])("status %s ends the dialog: %s", (status, want) => {
    expect(statusEnds(status)).toBe(want);
  });
  test.each([
    ["no closing list: submit closes", null, "submit", true],
    ["no closing list: next does not", null, "next", false],
    ["the read's list: text closes", { closing: ["text"] }, "text", true],
    ["the read's list: submit not in it", { closing: ["text"] }, "submit", false],
  ] as [string, object | null, string, boolean][])("%s", (_, read, name, want) => {
    expect(closes(read as DialogRead | null, name)).toBe(want);
  });
});

describe("status lines", () => {
  const at = new Date(2026, 11, 6, 14, 3).getTime();
  test("each line says the time", () => {
    expect(submittedLine(at)).toBe("Submitted · 14:03");
    expect(closedLine(at)).toBe("Closed in the terminal · 14:03");
    expect(otherPageLine(at)).toBe("Answered from another page · 14:03");
    expect(endedLine(at)).toBe("Closed · 14:03");
  });
  const terminal: Asked = { id: "toolu_1", how: "terminal" };
  const web: Asked = { id: "toolu_1", how: "web" };
  test.each([
    // [name, pressed, pending, asked, closed, line]
    ["a send that may still land: nothing", false, true, terminal, false, ""],
    ["a send that may still land, closed from here: nothing", true, true, null, true, ""],
    ["a closing action from here answered done: submitted", true, false, web, true, "Submitted · 14:03"],
    ["submitted, with no word", false, false, null, true, "Submitted · 14:03"],
    ["closed in the terminal", false, false, terminal, false, "Closed in the terminal · 14:03"],
    ["closed in the terminal after a key from here", true, false, terminal, false, "Closed in the terminal · 14:03"],
    ["answered from the web, no key from here: another page", false, false, web, false, "Answered from another page · 14:03"],
    ["answered from the web after a key from here: nothing", true, false, web, false, ""],
    ["no word: closed", false, false, null, false, "Closed · 14:03"],
    ["no word after a key from here: closed", true, false, null, false, "Closed · 14:03"],
  ] as [string, boolean, boolean, Asked | null, boolean, string][])("left: %s", (_, pressed, pending, asked, closed, want) => {
    expect(leftLine(pressed, pending, asked, at, closed)).toBe(want);
  });
});
