import { describe, expect, test } from "vitest";
import type { AgentRow } from "../client/types";
import {
  ANSWERED_MS, DIALOG_MS, HELD, KEPT_MS, KEYED, MISMATCH, PARTIAL, afterReply, answered, answeredLine, answeredRows, askedOf, bodyOf,
  closedLine, closes, endedLine, faceOf, firstUnanswered, formHead, formLive, formOffered, keptFor, leftLine, newForm,
  lifeExpire, lifeStep, noLife, otherPageLine, pick, pickOwn, pressedOn, questionOf, reasonOf, refusedLine, statusEnds, toForm, typeOwn, unansweredLine,
  type Asked, type Choice, type Form, type Life, type LifeRead, type Question, type RowQuestion,
} from "./question";
import type { DialogRead } from "../client/types";

// The question form's rules by table: the row's question and its word on how a question ended as the page takes them,
// the choices a tap or typing makes, when the form is complete and the line before Submit, the verb's body, the
// Answered card's rows, the face, serve's replies on a form, how long a question that left stays, and the status lines.

const single: Question = {
  header: "Release", question: "Which release?", multi: false, own: true,
  options: [{ label: "v0.51.0", description: "Inside the cap" }, { label: "v0.52.0", description: "" }],
};
const multi: Question = {
  header: "Kinds", question: "Which kinds?", multi: true, own: true,
  options: [{ label: "Claude", description: "" }, { label: "OpenCode", description: "" }, { label: "agy", description: "" }],
};
const noOwn: Question = { ...single, header: "", own: false };
const rq = (...questions: Question[]): RowQuestion => ({ id: "toolu_1", start: true, questions });
const past = (q: RowQuestion): RowQuestion => ({ ...q, start: false });
const none: Choice = { options: [], text: "", own: false };
const c = (options: number[], text = "", own = false): Choice => ({ options, text, own });

const row = (status: string, question: unknown, asked?: unknown): AgentRow =>
  ({ name: "pj-lead", role: "lead", status, can: { screen: true, prompt: true, interrupt: true, resume: false, answer: true, start: false, messages: false }, question, asked } as AgentRow);
const wire = { id: "toolu_1", start: true, questions: [{ header: "Release", question: "Which release?", options: [{ label: "v0.51.0", description: "Inside the cap" }, { label: "v0.52.0", description: "" }], multi: false, own: true }] };
const nine = Array.from({ length: 9 }, (_, i) => ({ label: `o${i}`, description: "" }));

describe("questionOf", () => {
  test.each([
    ["a blocked row's question at its start", row("blocked", wire), rq(single)],
    ["past its start", row("blocked", { ...wire, start: false }), past(rq(single))],
    ["a start that is not true is false", row("blocked", { ...wire, start: "yes" }), past(rq(single))],
    ["agy's: no header, no descriptions (absent keys read as empty)", row("blocked", { id: "a", start: true, questions: [{ question: "Go?", options: [{ label: "yes" }], multi: false, own: true }] }),
      { id: "a", start: true, questions: [{ header: "", question: "Go?", options: [{ label: "yes", description: "" }], multi: false, own: true }] }],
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

describe("choices", () => {
  test.each([
    ["a single choice's tap holds that option alone", pick(single, c([0]), 1), c([1])],
    ["a single choice's tap deselects the own row and keeps its text", pick(single, c([], "mine", true), 0), c([0], "mine", false)],
    ["a multi-select's tap checks an option, in order", pick(multi, c([2]), 0), c([0, 2])],
    ["a multi-select's tap on a checked option unchecks it", pick(multi, c([0, 2]), 2), c([0])],
    ["typing in a single choice selects the own row and drops the option", typeOwn(single, c([1]), "x"), c([], "x", true)],
    ["typing in a multi-select checks the own row and keeps the options", typeOwn(multi, c([1]), "x"), c([1], "x", true)],
    ["an emptied text deselects the own row", typeOwn(multi, c([1], "x", true), ""), c([1], "", false)],
    ["the own radio selects it in a single choice", pickOwn(single, c([0], "t")), c([], "t", true)],
    ["the own checkbox toggles it in a multi-select", pickOwn(multi, c([0], "t", true)), c([0], "t", false)],
  ] as [string, Choice, Choice][])("%s", (_, got, want) => {
    expect(got).toEqual(want);
  });
});

describe("answered", () => {
  test.each([
    ["nothing", single, none, false],
    ["an option", single, c([1]), true],
    ["own text", single, c([], "mine", true), true],
    ["blank own text", single, c([], "  ", true), false],
    ["text left unselected", single, c([], "mine", false), false],
    ["own text where the question takes none", noOwn, c([], "mine", true), false],
    ["a multi-select with nothing checked", multi, none, false],
    ["a multi-select with one checked", multi, c([2]), true],
    ["a multi-select with own text alone", multi, c([], "x", true), true],
  ] as [string, Question, Choice, boolean][])("%s: %s", (_, q, ch, want) => {
    expect(answered(q, ch)).toBe(want);
  });
});

describe("the line before Submit", () => {
  test.each([
    ["every question answered: no line", rq(single, multi), [c([0]), c([1])], -1, ""],
    ["the first without an answer, by header", rq(single, multi), [c([0]), none], 1, "Kinds has no answer yet"],
    ["one without a header, counted", rq(noOwn), [none], 0, "1 question has no answer yet"],
    ["several without headers, counted from the first", rq(noOwn, { ...multi, header: "" }), [none, none], 0, "2 questions have no answer yet"],
  ] as [string, RowQuestion, Choice[], number, string][])("%s", (_, q, ch, first, line) => {
    expect(firstUnanswered(q, ch)).toBe(first);
    expect(unansweredLine(q, ch)).toBe(line);
  });
});

describe("bodyOf", () => {
  test.each([
    ["an option per question", rq(single, multi), [c([1]), c([0, 2])], [{ options: [1], text: "" }, { options: [0, 2], text: "" }]],
    ["a single choice's own answer goes as text alone", rq(single), [c([], "mine", true)], [{ options: [], text: "mine" }]],
    ["a multi-select's own answer goes with its ticks", rq(multi), [c([1], "also", true)], [{ options: [1], text: "also" }]],
    ["text left unselected does not go", rq(single), [c([0], "left", false)], [{ options: [0], text: "" }]],
    ["no text where the question takes none", rq(noOwn), [c([1], "x", true)], [{ options: [1], text: "" }]],
  ] as [string, RowQuestion, Choice[], { options: number[]; text: string }[]][])("%s", (_, q, ch, answers) => {
    expect(bodyOf(q, ch)).toEqual({ id: "toolu_1", answers });
  });
});

describe("answeredRows", () => {
  test.each([
    ["the chosen labels by header", rq(single, multi), [c([1]), c([0, 2])], [{ name: "Release", answer: "v0.52.0" }, { name: "Kinds", answer: "Claude, agy" }]],
    ["an own answer marked, after the ticks", rq(multi), [c([1], "pi", true)], [{ name: "Kinds", answer: "OpenCode, pi (your own)" }]],
    ["a single choice's own answer alone", rq(single), [c([], "v1", true)], [{ name: "Release", answer: "v1 (your own)" }]],
    ["no header: the question's text", rq(noOwn), [c([0])], [{ name: "Which release?", answer: "v0.51.0" }]],
  ] as [string, RowQuestion, Choice[], { name: string; answer: string }[]][])("%s", (_, q, ch, want) => {
    expect(answeredRows(q, ch)).toEqual(want);
  });
});

describe("the face", () => {
  const f = (over: Partial<Form>): Form => ({ ...newForm(rq(single)), ...over });
  test.each([
    // [name, question, form, sending, face, Form shown, Form live, reason line]
    ["at its start with no form yet: the form", rq(single), null, false, "form", true, true, ""],
    ["at its start, its form open: the form", rq(single), f({}), false, "form", true, true, ""],
    ["past its start: the keys, Form held with its line", past(rq(single)), f({}), false, "keys", true, false, HELD],
    ["past its start, no form yet: the same", past(rq(single)), null, false, "keys", true, false, HELD],
    ["no question: the keys, no Form", null, null, false, "keys", false, false, ""],
    ["the owner chose Keys, at its start: the keys, Form live", rq(single), f({ keys: true }), false, "keys", true, true, ""],
    ["the owner chose Keys, past its start: Form held", past(rq(single)), f({ keys: true }), false, "keys", true, false, HELD],
    ["a key pressed from here, past its start: Form held with the page's line", past(rq(single)), pressedOn(f({})), false, "keys", true, false, KEYED],
    ["a key pressed from here, back at its start: the keys, Form live", rq(single), pressedOn(f({})), false, "keys", true, true, ""],
    ["mismatch, past its start: the keys, its reason, Form held", past(rq(single)), f({ fallen: "mismatch" }), false, "keys", true, false, MISMATCH],
    ["mismatch, back at its start: the form by itself", rq(single), f({ fallen: "mismatch" }), false, "form", true, true, ""],
    ["partial: the keys, its reason, no Form", rq(single), f({ fallen: "partial" }), false, "keys", false, false, PARTIAL],
    ["closed: the keys, no Form, no line", rq(single), f({ fallen: "closed" }), false, "keys", false, false, ""],
    ["its send runs, past its start: the form", past(rq(single)), f({}), true, "form", true, false, HELD],
    ["went in, past its start: the form (the Answered card)", past(rq(single)), f({ sent: true }), false, "form", false, false, ""],
  ] as [string, RowQuestion | null, Form | null, boolean, string, boolean, boolean, string][])("%s", (_, q, form, sending, face, offered, live, reason) => {
    expect(faceOf(q, form, sending)).toBe(face);
    expect(formOffered(q, form)).toBe(offered);
    expect(formLive(q, form)).toBe(live);
    expect(reasonOf(q, form)).toBe(reason);
  });
  test("Form turns back to the form; a mismatch's reason goes with it, a partial stays", () => {
    expect(toForm(f({ keys: true, pressed: true }))).toEqual(f({ pressed: true }));
    expect(toForm(f({ keys: true, fallen: "mismatch" }))).toEqual(f({}));
    expect(toForm(f({ fallen: "partial" }))).toEqual(f({ fallen: "partial" }));
  });
});

describe("afterReply", () => {
  const f: Form = { ...newForm(rq(single)), choices: [c([1])] };
  test.each([
    ["done: sent, when", { state: "done", code: "" }, { ...f, sent: true, at: 7 }, ""],
    ["partial: the keys with its reason", { state: "done", code: "partial" }, { ...f, fallen: "partial" }, PARTIAL],
    ["mismatch: the keys with its reason while past its start", { state: "refused", code: "mismatch" }, { ...f, fallen: "mismatch" }, MISMATCH],
    ["gone: closed, the choices dropped", { state: "refused", code: "gone" }, { ...f, fallen: "closed", choices: [none] }, ""],
    ["busy: as gone", { state: "refused", code: "busy" }, { ...f, fallen: "closed", choices: [none] }, ""],
    ["another refusal: as it was (the held form's line)", { state: "refused", code: "not_blocked" }, f, HELD],
    ["no answer yet: as it was", { state: "indeterminate", code: "" }, f, HELD],
  ] as [string, { state: string; code: string }, Form, string][])("%s (the dialog past its start)", (_, r, want, reason) => {
    const got = afterReply(f, { ...r, at: 7 });
    expect(got).toEqual(want);
    expect(reasonOf(past(rq(single)), got)).toBe(reason);
  });
});

describe("keptFor", () => {
  const now = 10_000;
  const sent = (at: number): Form => ({ ...newForm(rq(single)), sent: true, at });
  test.each([
    ["no word: kept", null, false, false, KEPT_MS],
    ["no word, its form went in: kept", sent(now), false, false, KEPT_MS],
    ["its send has no answer yet: until it has, word or none", null, true, true, Infinity],
    ["a word, nothing sent: gone at once", null, true, false, 0],
    ["a word, its form went in just now: the Answered card's dwell", sent(now), true, false, ANSWERED_MS],
    ["a word, its form went in 1.5 s ago: what is left", sent(now - 1500), true, false, ANSWERED_MS - 1500],
    ["a word, its form went in long ago: gone at once", sent(now - 9000), true, false, 0],
  ] as [string, Form | null, boolean, boolean, number][])("%s", (_, form, word, sending, want) => {
    expect(keptFor(form, word, sending, now)).toBe(want);
  });
});

describe("lifeStep: the panel's dialog, one owner", () => {
  const now = 50_000;
  const at = (type: "question" | "permission", since: number, id = ""): AgentRow =>
    ({ ...row("blocked", id ? { id, start: true, questions: [single] } : undefined), dialog: { type, digits: true, text: false }, since });
  const read = (r: AgentRow | null, more: Partial<LifeRead> = {}): LifeRead =>
    ({ agent: "pj-lead", row: r, stale: false, closed: "", form: null, sending: false, now, ...more });
  const step = (...reads: LifeRead[]): Life => reads.reduce(lifeStep, noLife("pj-lead"));

  test("its key: the question's id, else the dialog's type and the since it started at; a since off by one keeps it", () => {
    expect(step(read(at("question", 100, "q1"))).key).toBe("pj-lead q q1");
    expect(step(read(at("permission", 100)), read(at("permission", 101))).key).toBe("pj-lead d permission 100");
    expect(step(read(at("permission", 100)), read(at("permission", 200))).key, "another spell").toBe("pj-lead d permission 200");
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
      const stale = lifeStep(first, read(r, { stale: true, sending: !!id, form: id ? newForm(questionOf(r)!) : null }));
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
  const f = (over: Partial<Form>): Form => ({ ...newForm(rq(single)), ...over });
  test("each line says the time", () => {
    expect(answeredLine(1, at)).toBe("Answered · 14:03");
    expect(answeredLine(2, at)).toBe("Answered 2 questions · 14:03");
    expect(closedLine(at)).toBe("Closed in the terminal · 14:03");
    expect(otherPageLine(at)).toBe("Answered from another page · 14:03");
    expect(endedLine(at)).toBe("Closed · 14:03");
  });
  test("a form refused gone or busy: answered from another page when the row says so, else closed in the terminal", () => {
    expect(refusedLine({ id: "toolu_1", how: "web" }, at)).toBe("Answered from another page · 14:03");
    expect(refusedLine({ id: "toolu_1", how: "terminal" }, at)).toBe("Closed in the terminal · 14:03");
    expect(refusedLine(null, at)).toBe("Closed in the terminal · 14:03");
  });
  test("the form's head: who asks, and how many when more than one", () => {
    expect(formHead("ob-lead", 1)).toBe("ob-lead asks you");
    expect(formHead("ob-lead", 2)).toBe("ob-lead asks you · 2 questions");
  });
  const terminal: Asked = { id: "toolu_1", how: "terminal" };
  const web: Asked = { id: "toolu_1", how: "web" };
  test.each([
    ["sent from here: answered", f({ sent: true }), 2, false, web, "Answered 2 questions · 14:03"],
    ["a send that may still land: nothing", f({}), 1, true, terminal, ""],
    ["closed in the terminal", f({}), 1, false, terminal, "Closed in the terminal · 14:03"],
    ["closed in the terminal after the owner chose Keys", f({ keys: true }), 1, false, terminal, "Closed in the terminal · 14:03"],
    ["answered from the web, nothing sent here: another page", f({}), 1, false, web, "Answered from another page · 14:03"],
    ["answered from the web after a gone or busy here: another page", f({ fallen: "closed" }), 1, false, web, "Answered from another page · 14:03"],
    ["answered from the web, never touched here: another page", null, 1, false, web, "Answered from another page · 14:03"],
    ["answered from the web after a key from here: nothing", pressedOn(f({})), 1, false, web, ""],
    ["no word, its form showed: closed", f({}), 1, false, null, "Closed · 14:03"],
    ["no word, fallen closed: closed", f({ fallen: "closed" }), 1, false, null, "Closed · 14:03"],
    ["no word, the owner chose Keys: closed", f({ keys: true }), 1, false, null, "Closed · 14:03"],
    ["no word, fallen with a reason: closed", f({ fallen: "partial" }), 1, false, null, "Closed · 14:03"],
  ] as [string, Form | null, number, boolean, Asked | null, string][])("left: %s", (_, form, n, pending, asked, want) => {
    expect(leftLine(form, n, pending, asked, at, false)).toBe(want);
  });
  test.each([
    ["a closing action from here answered done: submitted", f({}), false, web, "Submitted · 14:03"],
    ["submitted, with no word", f({}), false, null, "Submitted · 14:03"],
    ["submitted, but a send may still land: nothing", f({}), true, null, ""],
    ["submitted, its form went in: answered", f({ sent: true }), false, null, "Answered · 14:03"],
  ] as [string, Form, boolean, Asked | null, string][])("left, closed from here: %s", (_, form, pending, asked, want) => {
    expect(leftLine(form, 1, pending, asked, at, true)).toBe(want);
  });
});
