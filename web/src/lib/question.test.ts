import { describe, expect, test } from "vitest";
import type { AgentRow } from "../client/types";
import {
  MISMATCH, PARTIAL, afterReply, answered, answeredLine, bodyOf, closedLine, faceOf, firstUnanswered, formOffered,
  leftLine, newForm, pick, pickOwn, questionOf, reasonOf, typeOwn, unansweredLine, type Choice, type Form, type Question,
  type RowQuestion,
} from "./question";

// The question form's rules by table: the row's question as the page takes it, the choices a tap or typing makes,
// when the form is complete and the line before Submit, the verb's body, the face, serve's replies on a form, and the
// status lines.

const single: Question = {
  header: "Release", question: "Which release?", multi: false, own: true,
  options: [{ label: "v0.51.0", description: "Inside the cap" }, { label: "v0.52.0", description: "" }],
};
const multi: Question = {
  header: "Kinds", question: "Which kinds?", multi: true, own: true,
  options: [{ label: "Claude", description: "" }, { label: "OpenCode", description: "" }, { label: "agy", description: "" }],
};
const noOwn: Question = { ...single, header: "", own: false };
const rq = (...questions: Question[]): RowQuestion => ({ id: "toolu_1", questions });
const none: Choice = { options: [], text: "", own: false };
const c = (options: number[], text = "", own = false): Choice => ({ options, text, own });

const row = (status: string, question: unknown): AgentRow =>
  ({ name: "pj-lead", role: "lead", status, can: { screen: true, prompt: true, interrupt: true, resume: false, answer: true, start: false, messages: false }, question } as AgentRow);
const wire = { id: "toolu_1", questions: [{ header: "Release", question: "Which release?", options: [{ label: "v0.51.0", description: "Inside the cap" }, { label: "v0.52.0", description: "" }], multi: false, own: true }] };
const nine = Array.from({ length: 9 }, (_, i) => ({ label: `o${i}`, description: "" }));

describe("questionOf", () => {
  test.each([
    ["a blocked row's question", row("blocked", wire), rq(single)],
    ["agy's: no header, no descriptions (absent keys read as empty)", row("blocked", { id: "a", questions: [{ question: "Go?", options: [{ label: "yes" }], multi: false, own: true }] }),
      { id: "a", questions: [{ header: "", question: "Go?", options: [{ label: "yes", description: "" }], multi: false, own: true }] }],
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

describe("the face", () => {
  const f = (over: Partial<Form>): Form => ({ ...newForm(rq(single)), ...over });
  test.each([
    ["a question with no form yet: the form", rq(single), null, "form", true],
    ["a question whose form is open: the form", rq(single), f({}), "form", true],
    ["no question: the keys, no Form", null, null, "keys", false],
    ["the owner chose Keys: the keys, with Form", rq(single), f({ keys: true }), "keys", true],
    ["a fallen form: the keys, no Form", rq(single), f({ fallen: "mismatch" }), "keys", false],
  ] as [string, RowQuestion | null, Form | null, string, boolean][])("%s", (_, q, form, face, offered) => {
    expect(faceOf(q, form)).toBe(face);
    expect(formOffered(q, form)).toBe(offered);
  });
});

describe("afterReply", () => {
  const f: Form = { ...newForm(rq(single)), choices: [c([1])] };
  test.each([
    ["done: sent", { state: "done", code: "" }, { ...f, sent: true }, ""],
    ["partial: the keys with its reason", { state: "done", code: "partial" }, { ...f, fallen: "partial" }, PARTIAL],
    ["mismatch: the keys with its reason", { state: "refused", code: "mismatch" }, { ...f, fallen: "mismatch" }, MISMATCH],
    ["gone: closed, the choices dropped", { state: "refused", code: "gone" }, { ...f, fallen: "closed", choices: [none] }, ""],
    ["busy: as gone", { state: "refused", code: "busy" }, { ...f, fallen: "closed", choices: [none] }, ""],
    ["another refusal: as it was", { state: "refused", code: "not_blocked" }, f, ""],
    ["no answer yet: as it was", { state: "indeterminate", code: "" }, f, ""],
  ] as [string, { state: string; code: string }, Form, string][])("%s", (_, r, want, reason) => {
    const got = afterReply(f, r);
    expect(got).toEqual(want);
    expect(reasonOf(got)).toBe(reason);
  });
});

describe("status lines", () => {
  const at = new Date(2026, 11, 6, 14, 3).getTime();
  const f = (over: Partial<Form>): Form => ({ ...newForm(rq(single)), ...over });
  test("answered and closed say the time", () => {
    expect(answeredLine(1, at)).toBe("Answered · 14:03");
    expect(answeredLine(2, at)).toBe("Answered 2 questions · 14:03");
    expect(closedLine(at)).toBe("Closed in the terminal · 14:03");
  });
  test.each([
    ["sent from here: answered", f({ sent: true }), 2, false, "Answered 2 questions · 14:03"],
    ["fallen closed: closed", f({ fallen: "closed" }), 1, false, "Closed in the terminal · 14:03"],
    ["its form showed, nothing sent: closed", f({}), 1, false, "Closed in the terminal · 14:03"],
    ["never touched (no form yet): closed", null, 1, false, "Closed in the terminal · 14:03"],
    ["a send that may still land: nothing", f({}), 1, true, ""],
    ["the owner chose Keys: nothing", f({ keys: true }), 1, false, ""],
    ["fallen with a reason: nothing", f({ fallen: "partial" }), 1, false, ""],
  ] as [string, Form | null, number, boolean, string][])("left: %s", (_, form, n, pending, want) => {
    expect(leftLine(form, n, pending, at)).toBe(want);
  });
});
