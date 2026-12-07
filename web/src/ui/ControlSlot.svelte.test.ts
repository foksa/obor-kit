import { mount, unmount } from "svelte";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { createClient } from "../client/api";
import {
  BLOCKED_MS, emptyWrites, noEvidence, observe, restoreWrites, settle, writeTo, type Evidence, type Writes,
} from "../lib/writes";
import type { AgentRow } from "../client/types";
import { dialogChoices } from "../lib/dialog";
import { rows as sgrRows, type Row } from "../lib/sgr";
import { submit } from "../lib/console";
import { ANSWERED_MS, DIALOG_MS, HELD, KEPT_MS, KEYED, MISMATCH, PARTIAL, SENDING } from "../lib/question";
import { refusalText } from "../client/session";
import ControlSlot from "./ControlSlot.svelte";
import {
  area, BLOCKED, button, can, click, flush, json, labels, later, lead, lost, offline, ok, outcomes, serve, stubBrowser, type,
  typeAndSend, worker, workerOn,
} from "./testkit";

// ControlSlot in jsdom, its writes through the real client on a stubbed fetch: the one control each row gets (the
// design's table), the status line's one outcome, drafts kept by their target, and Ask again with the same call id
// only for an indeterminate send; at a dialog the Answer panel on the screen's rows, its presses through the answer route;
// at a question the agent asked, the form held per question id, its Submit through the answer route, and each reply.

beforeAll(() => stubBrowser());

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  evidence = noEvidence();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function render(row: AgentRow | null, rows: Row[] = [], writes: Writes = emptyWrites()) {
  let ids = 0;
  const props = $state({
    project: "pj",
    agent: row?.name || "pj-lead",
    row,
    rows,
    dialog: dialogChoices(rows),
    stale: "",
    write: writeTo(createClient(), "pj"),
    writes,
    newId: () => `id-${++ids}`,
  });
  const target = document.body.appendChild(document.createElement("div"));
  const c = mount(ControlSlot, { target, props });
  cleanup = () => {
    unmount(c);
    target.remove();
  };
  await flush();
  return { target, props };
}

// status is a stream event as the page takes it: the slot gets the row and the status read's staleness ("": current),
// and the store observes both and settles the writes on its evidence.
let evidence: Evidence = noEvidence();
async function status(props: { row: AgentRow | null; stale: string; writes: Writes }, row: AgentRow, stale = "") {
  props.row = row;
  props.stale = stale;
  evidence = observe(evidence, row.name, row, stale, Date.now());
  props.writes = settle(props.writes, evidence, Date.now());
  await flush();
}

const dialogSample = Object.values(
  import.meta.glob("../lib/testdata/screens/herdr-claude-dialog.txt", { query: "?raw", import: "default", eager: true }),
)[0] as string;
const dialogRows = () => sgrRows(dialogSample, "text");
// blockedLead is the lead at Claude's question dialog with can.answer (dialog: digits and text, the free-text choice 4).
const blockedLead = (dialog: AgentRow["dialog"] = { type: "question", free: 4, digits: true, text: true }): AgentRow =>
  ({ ...lead({ prompt: true, interrupt: true, answer: true }, "blocked"), note: "question: Colour", dialog });
const choiceLabels = (t: Element) => [...t.querySelectorAll("button.choice .label")].map((l) => l.textContent);
const choice = (t: Element, label: string) =>
  [...t.querySelectorAll<HTMLButtonElement>("button.choice")].find((b) => b.querySelector(".label")?.textContent === label);
// openMore opens the keys face's More keys (the keypad), closed while choices are read.
async function openMore(t: Element) {
  const toggle = [...t.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "More keys");
  if (toggle?.getAttribute("aria-expanded") !== "true") await click(toggle, "More keys");
}
const freeInput = (t: Element) => t.querySelector<HTMLInputElement>("form.free input");
async function keydown(el: Element, k: string) {
  el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  await flush();
}

const control = (t: Element) => t.querySelector(".slot")?.getAttribute("data-control") ?? null;
const role = (r: string, status = "idle"): AgentRow => ({ name: "pj-" + r, role: r, status, can: can({ prompt: true, interrupt: true }) });
const integrator = (c: Parameters<typeof can>[0], status = "idle"): AgentRow =>
  ({ name: "pj-integrator", role: "integrator", status, can: can(c) });

describe("ControlSlot: the control per row", () => {
  test.each([
    ["the lead, idle", lead({ prompt: true, interrupt: true }), "prompt"],
    ["the lead, working", lead({ prompt: true, interrupt: true }, "working"), "prompt"],
    ["a role agent", role("role"), "prompt"],
    ["a drive agent, working", role("drive", "working"), "prompt"],
    ["any agent blocked at a dialog", lead({ prompt: true, interrupt: true }, "blocked"), "answer"],
    ["a worker blocked at a dialog", { ...workerOn("T-01"), status: "blocked" }, "answer"],
    ["a worker on a task", workerOn("T-01"), "resume"],
    ["a worker on no task", workerOn(null), "free"],
    ["the integrator", integrator({ answer: true }, "working"), "integrator"],
    ["a stopped agent (no pane)", { ...lead({ prompt: true }), status: undefined }, "stopped"],
    ["a stopped role agent", { ...role("role"), status: "stopped" }, "stopped"],
    ["a stopped agent, web control off", { ...lead({}), status: "stopped" }, "stopped"],
    ["the lead, web control off", lead({}), "off"],
    ["a worker, web control off", worker({}), "off"],
    ["the integrator, web control off", integrator({}), "off"],
    ["blocked, web control off", lead({}, "blocked"), "answer"],
  ] as [string, AgentRow, string][])("%s: %s", async (_, row, want) => {
    const { target } = await render(row);
    expect(control(target)).toBe(want);
  });

  test("no row yet holds nothing: no control, an empty status line", async () => {
    const { target } = await render(null);
    expect(control(target)).toBeNull();
    expect(target.querySelector("textarea")).toBeNull();
    expect(outcomes(target)).toEqual([]);
  });

  test("the prompt box: its label, the row's limit and the placeholder saying where the prompt goes", async () => {
    const { target } = await render(lead({ prompt: true, interrupt: true }));
    expect(labels(target)).toEqual(["Prompt pj-lead"]);
    expect(area(target, "Prompt pj-lead").placeholder).toBe("Prompt pj-lead — typed into its pane as yours");
    await type(target, "Prompt pj-lead", "x".repeat(81));
    expect(target.querySelector(".pcount")?.textContent?.trim()).toBe("81 / 100 bytes");
  });

  test("blocked without can.answer: the line saying to answer in the terminal, with the dialog's note, replaces the box", async () => {
    const { target } = await render({ ...lead({ prompt: true, interrupt: true }, "blocked"), note: "question: Layout" }, dialogRows());
    expect(control(target)).toBe("answer");
    expect(target.querySelector(".answer"), "no Answer panel").toBeNull();
    expect(target.querySelector(".card-line[data-tone='wait']")?.textContent).toBe(
      "Waiting at a dialog (question: Layout): answer it in the terminal.");
    expect(target.querySelector(".card-line a"), "web control on: no Setup link").toBeNull();
  });

  test("blocked with web control off: the line saying to answer in the terminal, with the Setup link, not the off line", async () => {
    const { target } = await render({ ...worker({}), status: "blocked", note: "question: Layout" }, dialogRows());
    expect(control(target)).toBe("answer");
    expect(target.querySelector(".answer"), "no Answer panel").toBeNull();
    const line = target.querySelector(".card-line[data-tone='wait']");
    expect(line?.textContent).toBe("Waiting at a dialog (question: Layout): answer it in the terminal. " +
      "Web control is off: turn web.control on under Setup → Web to answer it here.");
    expect(line?.querySelector("a")?.getAttribute("href")).toBe("#/s/pj");
    expect(target.textContent, "not the off line").not.toContain("reads only");
  });

  // each role class's verbs while web control is on (wire.WebControls), blocked at the dialog
  test.each([
    ["the lead", lead({ prompt: true, interrupt: true, answer: true, start: true }, "blocked")],
    ["a role agent", { ...role("role", "blocked"), can: can({ prompt: true, interrupt: true, answer: true, start: true }) }],
    ["a drive agent", { ...role("drive", "blocked"), can: can({ prompt: true, interrupt: true, answer: true }) }],
    ["a lane worker", { ...worker({ interrupt: true, resume: true, answer: true }), status: "blocked" }],
    ["the integrator", integrator({ answer: true }, "blocked")],
  ] as [string, AgentRow][])("%s at a dialog with can.answer gets the Answer panel", async (_, row) => {
    const { target } = await render({ ...row, note: "question: Colour", dialog: { type: "question", digits: true, text: false } }, dialogRows());
    expect(control(target)).toBe("answer");
    expect(target.querySelector(".card-line"), "no terminal line").toBeNull();
    expect(target.querySelector(".answer .note")?.textContent).toBe("question: Colour");
    expect(choiceLabels(target), "the screen's choices").toContain("Red");
  });

  test("blocked with can.answer: the Answer panel with the row's note, digits, text and free replaces the box, and the draft comes back after", async () => {
    const { target, props } = await render(lead({ prompt: true, interrupt: true, answer: true }), dialogRows());
    await type(target, "Prompt pj-lead", "my draft");
    props.row = blockedLead();
    await flush();
    expect(target.querySelector("textarea"), "no box while blocked").toBeNull();
    expect(target.querySelector(".card-line"), "no interim line").toBeNull();
    expect(target.querySelector(".answer .note")?.textContent).toBe("question: Colour");
    expect(choiceLabels(target), "digits: the screen's choices").toEqual(["Red", "Green", "Blue", "Chat about this"]);
    expect(freeInput(target)?.placeholder, "text: the free choice is a field").toBe("Type something.");
    props.row = blockedLead({ type: "question", digits: true, text: true });
    await flush();
    expect(freeInput(target), "no free choice in the row: no field").toBeNull();
    expect(choiceLabels(target)).toContain("Type something.");
    props.row = lead({ prompt: true, interrupt: true, answer: true });
    await flush();
    expect(target.querySelector(".answer"), "the panel goes with blocked").toBeNull();
    expect(area(target, "Prompt pj-lead").value).toBe("my draft");
  });

  test("a worker: a Resume button opens the Resume box, never a prompt box, and resume sends the task and the text", async () => {
    const sent = serve(ok("RESUMED T-01"));
    const { target } = await render(worker({ prompt: true, interrupt: true, resume: true }));
    expect(target.querySelector("textarea"), "closed at rest").toBeNull();
    await click(button(target, "Resume T-01…"), "Resume T-01…");
    expect(labels(target)).toEqual(["Resume T-01"]);
    expect(target.textContent).toContain("Resume T-01 — your word goes on the task (obor resume)");
    expect(button(target, "Send")).toBeUndefined();
    await typeAndSend(target, "Resume T-01", "Resume", "go on");
    expect(sent).toEqual([{ url: "/api/v1/task/resume", body: { project: "pj", task: "T-01", text: "go on", call_id: "id-1" } }]);
    expect(area(target, "Resume T-01").value, "the draft that went is emptied").toBe("");
    expect(outcomes(target)).toEqual(["RESUMED T-01"]);
  });

  test("the lines: the integrator's, a stopped agent's with its CLI twin, web control off with Setup", async () => {
    const { target, props } = await render(integrator({ answer: true }));
    expect(target.textContent).toContain("The integrator takes its work from serve: use obor resume in the terminal.");
    expect(target.textContent).not.toContain("Web control is off");
    props.row = integrator({});
    await flush();
    expect(target.textContent).toContain("Web control is off: reads only");
    expect(target.textContent).toContain("to answer its dialogs");
    props.agent = "pj-advisor";
    props.row = { name: "pj-advisor", role: "role", status: "stopped", can: can({ prompt: true }) };
    await flush();
    expect(target.textContent).toContain("pj-advisor is not running. In a shell: obor restart pj-advisor");
    props.row = worker({});
    await flush();
    expect(target.textContent).toContain("Web control is off: reads only");
    expect(target.textContent).toContain("to resume and interrupt");
    expect(target.querySelector("a")?.getAttribute("href")).toBe("#/s/pj");
  });
});

describe("ControlSlot: the prompt box while it works and after an interrupt", () => {
  const REPLACE = "Replace its input line";
  // restoring is the lead, working, of a kind that restores the interrupted prompt into its input line
  const restoring = (status = "working"): AgentRow =>
    ({ ...lead({ prompt: true, interrupt: true }, status), after_interrupt: "restores", while_working: "steers" });
  const option = (t: Element) => t.querySelector<HTMLElement>(".poption [data-slot='checkbox']");
  const checked = (t: Element) => option(t)?.getAttribute("aria-checked");
  const clearOf = (b: object) => (b as { clear?: unknown }).clear;
  // interrupt is the header's Interrupt from this page, answered done
  async function interrupt(props: { writes: Writes; write: Parameters<typeof submit>[2] }, id = "id-int") {
    await submit(() => props.writes, (w) => (props.writes = w), props.write, { kind: "interrupt", agent: "pj-lead" }, "", id);
    await flush();
  }
  // reload is the page read again: the writes as saved (JSON) and restored, the slot mounted anew
  async function reload(props: { row: AgentRow | null; writes: Writes }) {
    const saved = JSON.parse(JSON.stringify(props.writes));
    cleanup?.();
    return render(props.row, [], restoreWrites(saved));
  }

  test.each([
    ["working, steers", "working", "steers", "Prompt pj-lead — it reads this after its current step"],
    ["working, queued", "working", "queued", "Prompt pj-lead — it reads this after its turn"],
    ["idle, steers", "idle", "steers", "Prompt pj-lead — typed into its pane as yours"],
  ] as const)("the placeholder: %s", async (_, status, ww, want) => {
    const { target } = await render({ ...lead({ prompt: true }, status), while_working: ww });
    expect(area(target, "Prompt pj-lead").placeholder).toBe(want);
  });

  test.each([
    ["a kind that restores, no interrupt from this page", "restores", false],
    ["an interrupt from this page, a kind that leaves the input empty", "empty", true],
  ] as const)("no replace option: %s", async (_, after, interrupted) => {
    serve(ok("INTERRUPTED pj-lead"));
    const { target, props } = await render({ ...restoring(), after_interrupt: after });
    if (interrupted) {
      await interrupt(props);
      expect(props.writes.settled.map((s) => s.target.kind), "precondition: the interrupt is done").toEqual(["interrupt"]);
    }
    expect(area(target, "Prompt pj-lead"), "precondition: the prompt box").toBeDefined();
    expect(option(target)).toBeNull();
    expect(labels(target)).toEqual(["Prompt pj-lead"]);
  });

  test("after this page's interrupt to a kind that restores: the option, off; on, one send goes with clear, then it is off", async () => {
    const sent = serve(ok("INTERRUPTED pj-lead"), ok("PROMPTED pj-lead"), ok("PROMPTED pj-lead"));
    const { target, props } = await render(restoring());
    expect(option(target), "precondition: no option before the interrupt").toBeNull();
    await interrupt(props);
    await status(props, restoring("idle"));
    expect(labels(target)).toEqual(["Prompt pj-lead", REPLACE]);
    expect(checked(target), "off by default").toBe("false");

    await click(option(target)!, REPLACE);
    expect(checked(target), "on").toBe("true");
    await typeAndSend(target, "Prompt pj-lead", "Send", "do this instead");
    expect(sent.slice(1).map((w) => [w.url, w.body.text, clearOf(w.body)])).toEqual([
      ["/api/v1/agent/prompt", "do this instead", true],
    ]);
    expect(option(target), "the replaced input ends the offer").toBeNull();

    await typeAndSend(target, "Prompt pj-lead", "Send", "and this");
    expect(clearOf(sent[2].body), "the next send keeps the input line").toBeUndefined();
  });

  test("this page's interrupt: offered on a current idle row, hidden while the status is stale, gone after a reload", async () => {
    serve(ok("INTERRUPTED pj-lead"));
    const { target, props } = await render(restoring());
    await interrupt(props);
    expect(option(target), "precondition: the row still reads working").toBeNull();
    await status(props, restoring("idle"));
    expect(labels(target), "offered").toEqual(["Prompt pj-lead", REPLACE]);

    await status(props, restoring("idle"), "status: read failed");
    expect(area(target, "Prompt pj-lead"), "precondition: the prompt box").toBeDefined();
    expect(option(target), "a stale status: in doubt").toBeNull();
    await status(props, restoring("idle"));
    expect(labels(target), "current again, the same spell").toEqual(["Prompt pj-lead", REPLACE]);

    const again = await reload(props);
    expect(again.props.writes.settled.map((s) => s.target.kind), "precondition: the interrupt is restored").toEqual(["interrupt"]);
    expect(area(again.target, "Prompt pj-lead"), "precondition: the prompt box after the reload").toBeDefined();
    expect(option(again.target), "nothing restores the offer").toBeNull();
  });

  test("a clear send's partial reply: serve's line on the status line, the draft kept, the offer over", async () => {
    const why = "prompt: pj-lead's input line was cleared (ctrl+u), then nothing was typed into its pane: term: agent blocked: permission";
    const sent = serve(ok("INTERRUPTED pj-lead"), () => json(400, { error: why }), ok("PROMPTED pj-lead"));
    const { target, props } = await render(restoring("idle"));
    await interrupt(props);
    await click(option(target)!, REPLACE);
    await typeAndSend(target, "Prompt pj-lead", "Send", "do this instead");
    expect(clearOf(sent[1].body), "precondition: sent with clear").toBe(true);

    const out = target.querySelector(".out");
    expect(out?.getAttribute("data-state")).toBe("refused");
    expect(out?.getAttribute("role")).toBe("alert");
    expect(outcomes(target)).toEqual([why]);
    expect(area(target, "Prompt pj-lead").value, "the draft stays to send again").toBe("do this instead");
    expect(option(target), "the cleared input ends the offer").toBeNull();

    await click(button(target, "Send"), "Send");
    expect(sent.slice(2).map((w) => [w.body.text, clearOf(w.body)]), "the resend types into the cleared line").toEqual([
      ["do this instead", undefined],
    ]);
  });
});

describe("ControlSlot: Start a stopped agent", () => {
  const stopped = (name: string, r: string, c: Parameters<typeof can>[0]): AgentRow =>
    ({ name, role: r, status: "stopped", can: can(c) });

  test("a stopped role agent with can.start: Start beside its CLI twin sends the start route, no fresh; the reply shows", async () => {
    const { target: before } = await render(stopped("pj-advisor", "role", { prompt: true }));
    expect(button(before, "Start pj-advisor"), "no Start without can.start").toBeUndefined();
    cleanup?.();
    const sent = serve(ok("RESTARTED pj-advisor (pane w1:p2, session s-1)"));
    const { target } = await render(stopped("pj-advisor", "role", { prompt: true, start: true }));
    expect(target.textContent, "the CLI twin stays").toContain("pj-advisor is not running. In a shell: obor restart pj-advisor");
    expect(button(target, "Start fresh"), "no Start fresh before a no_session refusal").toBeUndefined();
    await click(button(target, "Start pj-advisor"), "Start pj-advisor");
    expect(sent).toEqual([{ url: "/api/v1/agent/start", body: { project: "pj", agent: "pj-advisor", fresh: false, call_id: "id-1" } }]);
    expect(outcomes(target)).toEqual(["RESTARTED pj-advisor (pane w1:p2, session s-1)"]);
  });

  // the stopped line per lifecycle: serve starts the integrator and a lane worker, the lead and a role agent restart
  test.each([
    ["the integrator, web control on", stopped("pj-integrator", "integrator", { answer: true, start: true }),
      "pj-integrator is stopped: serve starts it for its next job."],
    ["the integrator, web control off", stopped("pj-integrator", "integrator", {}),
      "pj-integrator is stopped: serve starts it for its next job."],
    ["a lane worker on a task", { ...stopped("pj-l1", "worker", { resume: true, start: true }), task: "T-01" },
      "pj-l1 is not running: serve starts it on T-01's dispatch, or in a shell: obor resume T-01"],
    ["a lane worker on no task", stopped("pj-l1", "worker", { resume: true }),
      "pj-l1 is not running: serve starts it when a task is dispatched to its lane."],
    ["the lead", stopped("pj-lead", "lead", { prompt: true, start: true }),
      "pj-lead is not running. In a shell: obor restart pj-lead"],
    ["a role agent", stopped("pj-advisor", "role", { prompt: true, start: true }),
      "pj-advisor is not running. In a shell: obor restart pj-advisor"],
  ] as [string, AgentRow, string][])("stopped, %s: its lifecycle's line", async (_, row, want) => {
    const { target } = await render(row);
    expect(control(target)).toBe("stopped");
    expect(target.querySelector(".card-line")?.textContent?.trim().replace(/\s+/g, " ")).toBe(want);
    const restarts = row.role === "lead" || row.role === "role";
    expect(target.textContent?.includes("obor restart"), "the restart twin only for the lead or a role agent").toBe(restarts);
    expect(!!button(target, `Start ${row.name}`), "Start only for the lead or a role agent").toBe(restarts);
  });

  test("the lead with no session: no_session's line and Start fresh, which sends fresh on a new call id", async () => {
    const sent = serve(() => json(409, { error: "start: no session to resume for pj-lead", code: "no_session" }),
      ok("RESTARTED pj-lead (pane w1:p3, session new)"));
    const { target } = await render(stopped("pj-lead", "lead", { prompt: true, start: true }));
    await click(button(target, "Start pj-lead"), "Start pj-lead");
    expect(outcomes(target)).toEqual(["No session to resume: Start fresh begins a new one with its role's first prompt."]);
    await click(button(target, "Start fresh"), "Start fresh");
    expect(sent[1]).toEqual({ url: "/api/v1/agent/start", body: { project: "pj", agent: "pj-lead", fresh: true, call_id: "id-2" } });
    expect(outcomes(target)).toEqual(["RESTARTED pj-lead (pane w1:p3, session new)"]);
  });
});

describe("ControlSlot: the Answer panel's presses", () => {
  test("a digit press sends the answer route with that key and a call id; the reply shows unlabelled", async () => {
    const sent = serve(ok("ANSWERED pj-lead: 2"), ok("ANSWERED pj-lead: text"));
    const { target } = await render(blockedLead(), dialogRows());
    await click(choice(target, "Green"), "Green");
    expect(sent).toEqual([{ url: "/api/v1/agent/answer", body: { project: "pj", agent: "pj-lead", keys: ["2"], text: "", call_id: "id-1" } }]);
    expect(outcomes(target)).toEqual(["ANSWERED pj-lead: 2"]);
    const input = freeInput(target)!;
    expect(input, "the free-text field").not.toBeNull();
    input.value = "teal";
    input.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await flush();
    await click(button(target, "Send"), "Send");
    expect(sent[1]?.body, "the text goes with no keys, on its own call id").toEqual(
      { project: "pj", agent: "pj-lead", keys: [], text: "teal", call_id: "id-2" });
  });

  test("a refusal shows on the status line; not_blocked goes once a fresh status is not blocked", async () => {
    serve(() => json(409, { error: "answer: pj-lead is at no dialog; nothing is sent", code: "not_blocked" }));
    const { target, props } = await render(blockedLead(), dialogRows());
    await openMore(target);
    await click(button(target, "Esc"), "Esc");
    expect(outcomes(target)).toEqual(["The agent is not at a dialog now: nothing was pressed."]);
    expect(target.querySelector(".out")?.getAttribute("data-code")).toBe("not_blocked");
    await status(props, blockedLead());
    expect(outcomes(target), "still blocked: it stays").toEqual(["The agent is not at a dialog now: nothing was pressed."]);
    await status(props, lead({ prompt: true, interrupt: true, answer: true }, "working"));
    expect(props.writes.sent["answer pj-lead"], "the store dropped it").toBeUndefined();
    expect(outcomes(target)).toEqual([]);
  });

  test("a press while the last has no answer is not sent or said; Pressed shows on the reply; an indeterminate one holds the keys until Ask again's reply", async () => {
    const first = later();
    const sent = serve(first.answer, lost, ok("ANSWERED pj-lead: enter"), ok("ANSWERED pj-lead: esc"));
    const { target } = await render(blockedLead(), dialogRows());
    const key = (name: string) => target.querySelector<HTMLButtonElement>(`.keypad button[aria-label="${name}"]`)!;
    const pressed = () => target.querySelector(".answer .pressed")?.textContent;
    await openMore(target);
    await click(key("Right"), "Right");
    expect(sent.map((w) => w.body), "the first went").toEqual([{ project: "pj", agent: "pj-lead", keys: ["right"], text: "", call_id: "id-1" }]);
    expect(key("Enter").disabled, "the keys are held").toBe(true);
    await keydown(target, "Enter");
    expect(sent, "the second is not sent").toHaveLength(1);
    expect(pressed(), "nothing said pressed").not.toContain("Pressed");
    first.release(json(200, { reply: "ANSWERED pj-lead: right" }));
    await flush();
    expect(pressed()).toBe("Pressed → · waiting for the screen");
    await click(key("Enter"), "Enter");
    expect(sent.map((w) => w.body.call_id), "the next went after the first").toEqual(["id-1", "id-2"]);
    expect(target.querySelector("[data-state='indeterminate']"), "precondition: no answer came").not.toBeNull();
    expect(pressed(), "an answer that may have landed says nothing pressed").toBe("");
    expect(key("Esc").disabled, "it may still land: the keys stay held").toBe(true);
    await click(button(target, "Ask again"), "Ask again");
    expect(sent.map((w) => w.body.call_id), "the same call asked again").toEqual(["id-1", "id-2", "id-2"]);
    expect(outcomes(target)).toEqual(["ANSWERED pj-lead: enter"]);
    await click(key("Esc"), "Esc");
    expect(sent.map((w) => (w.body as { keys?: string[] }).keys)).toEqual([["right"], ["enter"], ["enter"], ["esc"]]);
  });

  test("a refused free-text answer is back in the field with the refusal; one serve took empties it", async () => {
    const sent = serve(() => json(409, { error: "answer: pj-lead is at no dialog; nothing is sent", code: "not_blocked" }),
      ok("ANSWERED pj-lead: text"));
    const { target, props } = await render(blockedLead(), dialogRows());
    const input = () => freeInput(target);
    input()!.value = "teal";
    input()!.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await flush();
    expect(props.writes.drafts["answer pj-lead"]?.text, "the typed answer is the target's draft").toBe("teal");
    await click(button(target, "Send"), "Send");
    expect(sent[0]?.body.text).toBe("teal");
    expect(outcomes(target)).toEqual(["The agent is not at a dialog now: nothing was pressed."]);
    expect(input()?.value, "refused: the text is back in the box").toBe("teal");
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => w.body.text)).toEqual(["teal", "teal"]);
    expect(outcomes(target)).toEqual(["ANSWERED pj-lead: text"]);
    expect(props.writes.drafts["answer pj-lead"], "taken: the draft is gone").toBeUndefined();
    expect(input()?.value, "and the field is empty").toBe("");
  });

  test("a row whose dialog takes no text (a lane worker's): no text box, the free-text choice presses its digit", async () => {
    const sent = serve(ok("ANSWERED pj-l1: 4"));
    const row: AgentRow = { ...worker({ interrupt: true, resume: true, answer: true }), status: "blocked",
      dialog: { type: "question", free: 4, digits: true, text: false } };
    const { target } = await render(row, dialogRows());
    expect(choice(target, "Type something."), "precondition: the free-text choice is on screen").toBeDefined();
    await click(choice(target, "Type something."), "Type something.");
    expect(target.querySelector("form.free"), "no text box").toBeNull();
    expect(sent.map((w) => w.body)).toEqual([{ project: "pj", agent: "pj-l1", keys: ["4"], text: "", call_id: "id-1" }]);
  });

  test("serve's read: a tap is the choose action, the free row's Send the text action, Submit answers the submit action; its done says Submitted", async () => {
    const done = () => json(200, { state: "done", why: "" });
    const sent = serve(done, done, done);
    const read: NonNullable<AgentRow["dialog"]>["read"] = {
      steps: [{ label: "Size" }, { label: "Colour" }, { label: "Submit" }], step: 2,
      choices: [{ digit: 1, label: "Red" }, { digit: 2, label: "Green" }, { digit: 3, label: "Blue" },
        { digit: 4, label: "Type something.", free: true }],
      actions: ["choose", "text", "back", "submit"],
    };
    const { target } = await render(blockedLead({ type: "question", free: 4, digits: true, text: true, read }), dialogRows());
    await click(choice(target, "Green"), "Green");
    freeInput(target)!.value = "teal";
    freeInput(target)!.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await flush();
    await click(button(target, "Send"), "Send");
    await click(button(target, "Submit answers"), "Submit answers");
    expect(sent).toEqual([
      { url: "/api/v1/agent/answer", body: { project: "pj", agent: "pj-lead", call_id: "id-1", action: "choose", digit: 2 } },
      { url: "/api/v1/agent/answer", body: { project: "pj", agent: "pj-lead", call_id: "id-2", action: "text", text: "teal" } },
      { url: "/api/v1/agent/answer", body: { project: "pj", agent: "pj-lead", call_id: "id-3", action: "submit" } },
    ]);
    expect(outcomes(target)[0]).toMatch(/^Submitted · \d\d:\d\d$/);
  });

  test("desktop keys press from inside the console the slot docks in, never from outside it", async () => {
    const sent = serve(ok("ANSWERED pj-lead: down"));
    const { target } = await render(blockedLead(), dialogRows());
    const outside = document.body.appendChild(document.createElement("button"));
    try {
      await keydown(outside, "ArrowDown");
      await keydown(outside, "1");
      expect(sent, "focus outside the console presses nothing").toEqual([]);
      const inside = target.appendChild(document.createElement("div"));
      await keydown(inside, "ArrowDown");
      expect(sent.map((w) => w.body), "focus in the console presses").toEqual(
        [{ project: "pj", agent: "pj-lead", keys: ["down"], text: "", call_id: "id-1" }]);
    } finally {
      outside.remove();
    }
  });
});

describe("ControlSlot: the status line and the writes", () => {
  test("a disabled refusal shows its prose with a Setup link", async () => {
    serve(() => json(403, { error: "web.control is off", code: "disabled" }));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const disabled = target.querySelector("[data-code='disabled']");
    expect(disabled?.textContent).toContain("turn web.control on under Setup → Web");
    expect(disabled?.querySelector("a")?.getAttribute("href")).toBe("#/s/pj");
  });

  test("a resume draft stays with its task: on T-02 the box is empty, and T-01's draft is never sent to T-02", async () => {
    const sent = serve(ok("RESUMED T-02"));
    const { target, props } = await render(workerOn("T-01"));
    await click(button(target, "Resume T-01…"), "Resume T-01…");
    await type(target, "Resume T-01", "for T-01");
    props.row = workerOn("T-02");
    await flush();
    await click(button(target, "Resume T-02…"), "Resume T-02…");
    expect(area(target, "Resume T-02").value, "T-02 starts empty").toBe("");
    await typeAndSend(target, "Resume T-02", "Resume", "for T-02");
    expect(sent.map((w) => [w.body.task, w.body.text])).toEqual([["T-02", "for T-02"]]);
    props.row = workerOn("T-01");
    await flush();
    expect(area(target, "Resume T-01").value, "T-01's draft is kept, its box open").toBe("for T-01");
  });

  test("a send that failed (network) and is retried keeps the owner's edits made since", async () => {
    const sent = serve(offline, ok("PROMPTED pj-lead"));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(target.querySelector("[data-state='indeterminate']")?.textContent).toContain("No answer yet: it may have landed. Asking serve again…");
    await type(target, "Prompt pj-lead", "hi, and more");
    await click(button(target, "Ask again"), "Ask again");
    expect(sent.map((w) => [w.body.call_id, w.body.text])).toEqual([["id-1", "hi"], ["id-1", "hi"]]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
    expect(area(target, "Prompt pj-lead").value).toBe("hi, and more");
  });

  test("an indeterminate answer offers Ask again with the same call id, and its reply empties the unchanged box", async () => {
    const sent = serve(lost, ok("PROMPTED pj-lead"));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-state='indeterminate']");
    expect(out?.getAttribute("data-code")).toBe("indeterminate");
    expect(out?.textContent).toContain("it may have landed");
    await click(button(target, "Ask again"), "Ask again");
    expect(sent.map((w) => w.body.call_id)).toEqual(["id-1", "id-1"]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
    expect(area(target, "Prompt pj-lead").value).toBe("");
  });

  test("the re-ask line says it may have landed and asks serve again, with Ask again and Discard", async () => {
    const sent = serve(lost, ok("PROMPTED pj-lead"));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-state='indeterminate']");
    expect(out?.textContent).toContain("No answer yet: it may have landed. Asking serve again…");
    expect(button(target, "Ask again")).toBeDefined();
    expect(button(target, "Discard")).toBeDefined();
    await click(button(target, "Discard"), "Discard");
    expect(outcomes(target), "the line goes").toEqual([]);
    expect(sent.map((w) => w.body.call_id), "Discard sends nothing").toEqual(["id-1"]);
  });

  test("a blocked refusal shows until the Answer line takes over: no Ask again, the text kept, Send live once the dialog ended", async () => {
    const sent = serve(() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }), ok("PROMPTED pj-lead"));
    const { target, props } = await render(lead({ prompt: true }, "working"));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(sent.length, "the send went").toBe(1);
    expect(outcomes(target), "the waiting refusal shows").toEqual([BLOCKED]);
    expect(button(target, "Ask again"), "a refusal is not asked again").toBeUndefined();
    await status(props, lead({ prompt: true }, "blocked"));
    expect(outcomes(target), "the Answer line says it while blocked").toEqual([]);
    expect(target.textContent).toContain(BLOCKED);
    await status(props, lead({ prompt: true }, "working"));
    expect(props.writes.sent["prompt pj-lead"], "the dialog ended: the store dropped it").toBeUndefined();
    expect(outcomes(target), "cleared").toEqual([]);
    expect(area(target, "Prompt pj-lead").value, "the refused text stays").toBe("hi");
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => w.body.call_id), "Send is live: a new call").toEqual(["id-1", "id-2"]);
  });

  test("a blocked refusal shows on the status line while the row still works, its draft kept", async () => {
    serve(() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }));
    const { target, props } = await render(lead({ prompt: true }, "working"));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    await status(props, lead({ prompt: true }, "working"));
    expect(props.writes.sent["prompt pj-lead"]?.blockedSeen, "not blocked seen").toBeUndefined();
    expect(outcomes(target)).toEqual([BLOCKED]);
    expect(target.querySelector("[data-code='blocked']")?.getAttribute("data-state")).toBe("refused");
    expect(area(target, "Prompt pj-lead").value, "the draft stays").toBe("hi");
  });

  test("the row's blocked status gives the Answer line the refusal's place, and blocked seen keeps it there while the status is unavailable", async () => {
    serve(() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }));
    const { target, props } = await render(lead({ prompt: true }, "working"));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target)).toEqual([BLOCKED]);
    props.row = lead({ prompt: true }, "blocked");
    await flush();
    expect(props.writes.sent["prompt pj-lead"]?.blockedSeen, "the store has not settled yet").toBeUndefined();
    expect(control(target)).toBe("answer");
    expect(outcomes(target), "the row is blocked: the refusal leaves the status line").toEqual([]);
    expect(target.querySelector(".card-line[data-tone='wait']")?.textContent).toContain("Waiting at a dialog");
    await status(props, lead({ prompt: true }, "blocked"));
    expect(props.writes.sent["prompt pj-lead"]?.blockedSeen, "a fresh blocked row: blocked seen").toBe(true);
    await status(props, lead({ prompt: true }, "working"), "obor serve is not running");
    expect(props.writes.sent["prompt pj-lead"], "status unavailable: the store keeps it").toBeDefined();
    expect(outcomes(target), "blocked seen: still hidden though the row is not blocked").toEqual([]);
  });

  test("the blocked state ending clears the refusal and makes Send live, the draft kept", async () => {
    const sent = serve(() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }), ok("PROMPTED pj-lead"));
    const { target, props } = await render(lead({ prompt: true }, "working"));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target)).toEqual([BLOCKED]);
    await status(props, lead({ prompt: true }, "blocked"));
    expect(control(target)).toBe("answer");
    await status(props, lead({ prompt: true }, "working"));
    expect(outcomes(target), "cleared").toEqual([]);
    expect(area(target, "Prompt pj-lead").value, "the draft stays").toBe("hi");
    expect(button(target, "Send").disabled, "Send is live").toBe(false);
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => w.body.call_id), "a new send goes").toEqual(["id-1", "id-2"]);
  });

  test("with no blocked row, the refusal clears at the first fresh non-blocked status after 5 s", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-05T10:00:00Z"));
    serve(() => json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }));
    const { target, props } = await render(lead({ prompt: true }, "working"));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(outcomes(target)).toEqual([BLOCKED]);
    await status(props, lead({ prompt: true }, "working"));
    expect(outcomes(target), "still waiting inside 5 s").toEqual([BLOCKED]);
    vi.setSystemTime(new Date(Date.now() + BLOCKED_MS));
    await status(props, lead({ prompt: true }, "working"), "obor serve is not running");
    expect(outcomes(target), "status unavailable after 5 s: still waiting").toEqual([BLOCKED]);
    await status(props, lead({ prompt: true }, "working"));
    expect(outcomes(target), "the next fresh status after 5 s clears it").toEqual([]);
    expect(button(target, "Send").disabled, "Send is live").toBe(false);
  });

  test("a resume answered after its task ended shows its outcome, labelled, until dismissed", async () => {
    const held = later();
    serve(held.answer);
    const { target, props } = await render(workerOn("T-01"));
    await click(button(target, "Resume T-01…"), "Resume T-01…");
    await typeAndSend(target, "Resume T-01", "Resume", "go on");
    props.row = workerOn(null);
    await flush();
    expect(outcomes(target)).toEqual(["Resume T-01: sending…"]);
    held.release(json(200, { reply: "RESUMED T-01" }));
    await flush();
    expect(outcomes(target)).toEqual(["Resume T-01: RESUMED T-01"]);
    await click(button(target, "Dismiss"), "Dismiss");
    expect(outcomes(target)).toEqual([]);
  });

  test("a send pending when web control turns off shows its outcome once answered", async () => {
    const held = later();
    serve(held.answer);
    const { target, props } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    props.row = lead({});
    await flush();
    expect(target.querySelector("textarea"), "the control is gone").toBeNull();
    expect(outcomes(target)).toEqual(["Prompt pj-lead: sending…"]);
    held.release(json(200, { reply: "PROMPTED pj-lead" }));
    await flush();
    expect(outcomes(target)).toEqual(["Prompt pj-lead: PROMPTED pj-lead"]);
  });

  test("a 200 whose body cannot be read is indeterminate: Retry, and the draft kept", async () => {
    const broken = () => new Response(new ReadableStream({ start(c) { c.error(new Error("connection reset")); } }), { status: 200 });
    serve(broken);
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-state='indeterminate']");
    expect(out?.getAttribute("data-code")).toBe("indeterminate");
    expect(button(target, "Ask again")).toBeDefined();
    expect(target.querySelector("[data-state='done']"), "never a success").toBeNull();
    expect(area(target, "Prompt pj-lead").value).toBe("hi");
  });

  test("a 504 whose body cannot be read is indeterminate: Retry sends the same call id", async () => {
    const broken = () => new Response(new ReadableStream({ start(c) { c.error(new Error("connection reset")); } }), { status: 504 });
    const sent = serve(broken, ok("PROMPTED pj-lead"));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector(".out[role='alert']");
    expect(out?.getAttribute("data-state"), "indeterminate, not refused").toBe("indeterminate");
    expect(out?.getAttribute("data-code")).toBe("indeterminate");
    await click(button(target, "Ask again"), "Ask again");
    expect(sent.map((w) => [w.body.call_id, w.body.text])).toEqual([["id-1", "hi"], ["id-1", "hi"]]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
  });

  test("a 400 with a readable refusal code is refused: no Ask again", async () => {
    serve(() => json(400, { error: "pj-lead takes no prompt", code: "worker" }));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    const out = target.querySelector("[data-code='worker']");
    expect(out?.getAttribute("data-state")).toBe("refused");
    expect(out?.textContent).toContain("A lane worker takes no typed prompt");
    expect(button(target, "Ask again"), "a refusal is not asked again").toBeUndefined();
  });

  test("an indeterminate prompt disables Send; Dismiss then Send sends a new call id", async () => {
    const sent = serve(lost, ok("PROMPTED pj-lead"));
    const { target } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(target.querySelector("[data-state='indeterminate']")).not.toBeNull();
    expect(area(target, "Prompt pj-lead").value, "the draft stays to send anew").toBe("hi");
    expect(button(target, "Send").disabled, "Send is disabled").toBe(true);
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => w.body.call_id), "pressing Send sends nothing").toEqual(["id-1"]);

    await click(button(target, "Discard"), "Discard");
    expect(button(target, "Send").disabled, "Send is enabled again").toBe(false);
    await click(button(target, "Send"), "Send");
    expect(sent.map((w) => [w.body.call_id, w.body.text])).toEqual([["id-1", "hi"], ["id-2", "hi"]]);
    expect(outcomes(target)).toEqual(["PROMPTED pj-lead"]);
  });

  test("the status line shows one outcome: the newest, unless an older send may still land, which waits in its place", async () => {
    serve(offline, ok("RESUMED T-02"), () => json(400, { error: "no", code: "worker" }));
    const { target, props } = await render(workerOn("T-01"));
    await click(button(target, "Resume T-01…"), "Resume T-01…");
    await typeAndSend(target, "Resume T-01", "Resume", "one");
    props.row = workerOn("T-02");
    await flush();
    await click(button(target, "Resume T-02…"), "Resume T-02…");
    await typeAndSend(target, "Resume T-02", "Resume", "two");
    const waits = outcomes(target);
    expect(waits.length, "one line").toBe(1);
    expect(waits[0], "T-01 may have landed: it waits, labelled").toContain("Resume T-01: ");
    await click(button(target, "Discard"), "Discard");
    expect(outcomes(target), "then the newest").toEqual(["RESUMED T-02"]);

    props.row = workerOn("T-03");
    await flush();
    await click(button(target, "Resume T-03…"), "Resume T-03…");
    await typeAndSend(target, "Resume T-03", "Resume", "three");
    expect(outcomes(target), "the newest replaces the settled one").toEqual(["A lane worker takes no typed prompt: use Resume on its task."]);
    await click(button(target, "Dismiss"), "Dismiss");
    expect(outcomes(target), "the replaced outcome does not come back").toEqual([]);
  });
  test("on B's page, B blocked: A's late blocked refusal shows, labelled with A", async () => {
    const held = later();
    serve(held.answer);
    const { target, props } = await render(lead({ prompt: true }, "working"));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    props.agent = "pj-b";
    await status(props, { ...lead({ prompt: true }, "blocked"), name: "pj-b" });
    expect(control(target), "precondition: B's Answer line").toBe("answer");
    held.release(json(409, { error: "prompt: pj-lead is blocked", code: "blocked" }));
    await flush();
    expect(outcomes(target)).toEqual(["Prompt pj-lead: " + BLOCKED]);
  });

  test("a done send, then a send to another target: the first is in the settled list once", async () => {
    serve(ok("PROMPTED pj-lead"), ok("RESUMED T-01"));
    const { target, props } = await render(lead({ prompt: true }));
    await typeAndSend(target, "Prompt pj-lead", "Send", "hi");
    expect(props.writes.sent["prompt pj-lead"]?.state, "precondition: done").toBe("done");
    const t = { kind: "resume", task: "T-01" } as const;
    await submit(() => props.writes, (w) => (props.writes = w), props.write, t, "go on", "id-9");
    expect(props.writes.sent["prompt pj-lead"], "its line went").toBeUndefined();
    expect(props.writes.last).toBe("resume T-01");
    expect(props.writes.settled.map((s) => s.callId)).toEqual(["id-9", "id-1"]);
  });
});

// asking is the lead at a question it asked (id), its dialog at its start or past it: Colour, a single choice with an
// own answer, and Size, a multi-select with none.
const asking = (id: string, start = true): AgentRow => ({
  ...blockedLead(),
  question: {
    id,
    start,
    questions: [
      { header: "Colour", question: "Which colour?", multi: false, own: true, options: [{ label: "Red", description: "" }, { label: "Green", description: "" }] },
      { header: "Size", question: "Which size?", multi: true, own: false, options: [{ label: "S", description: "" }, { label: "L", description: "" }] },
    ],
  },
} as AgentRow);
// ended is the lead working after question id ended, with the word how (none: no word).
const ended = (id: string, how?: "web" | "terminal"): AgentRow =>
  ({ ...lead({ prompt: true, interrupt: true, answer: true }, "working"), ...(how ? { asked: { id, how, at: 1 } } : {}) });
const fieldsets = (t: Element) => [...t.querySelectorAll("fieldset")];
const radioIn = (t: Element, q: number, i: number) => fieldsets(t)[q]?.querySelectorAll<HTMLElement>('[data-slot="radio"]')[i];
const boxIn = (t: Element, q: number, i: number) => fieldsets(t)[q]?.querySelectorAll<HTMLElement>('[data-slot="checkbox"]')[i];
const checked = (el: HTMLElement | undefined) => !!el?.hasAttribute("data-checked");
const formOn = (t: Element) => !!t.querySelector(".qform");
async function fill(t: Element) {
  await click(radioIn(t, 0, 1), "Green");
  await click(boxIn(t, 1, 1), "L");
}
const TIME = /\d\d:\d\d$/;
// wait advances the faked clock and timers by ms and lets the slot draw
async function wait(ms: number) {
  vi.advanceTimersByTime(ms);
  await flush();
}

describe("ControlSlot: the question form", () => {
  test("its state is held per question id: past its start the keys face with Form held, back at its start the form as it was; a new id starts anew, Keys keeps one on the keys face", async () => {
    const { target, props } = await render(asking("g1-a"), dialogRows());
    expect(formOn(target), "at its start: the form").toBe(true);
    await click(radioIn(target, 0, 1), "Green");
    expect(checked(radioIn(target, 0, 1))).toBe(true);

    await status(props, asking("g1-a", false));
    expect(formOn(target), "past its start: the keys face").toBe(false);
    expect(choiceLabels(target).length).toBeGreaterThan(0);
    expect(button(target, "Form")?.disabled, "Form held").toBe(true);
    expect(target.querySelector(".reason")?.textContent).toBe(HELD);
    expect(outcomes(target), "still blocked: nothing said").toEqual([]);
    await status(props, asking("g1-a"));
    expect(formOn(target), "back at its start: the form by itself").toBe(true);
    expect(checked(radioIn(target, 0, 1)), "the choice as it was").toBe(true);

    await status(props, asking("g1-b"));
    expect(formOn(target), "another id: a form").toBe(true);
    expect(checked(radioIn(target, 0, 1)), "a new form, nothing chosen").toBe(false);
    expect(outcomes(target)[0], "the first question closed with no word").toMatch(/^Closed · \d\d:\d\d$/);
    await click(button(target, "Keys"), "Keys");
    expect(formOn(target), "Keys: the keys face").toBe(false);
    expect(button(target, "Form")?.disabled, "Form live at its start").toBe(false);
    await status(props, asking("g1-b", false));
    await status(props, asking("g1-b"));
    expect(formOn(target), "the owner chose Keys: back at its start it stays on the keys").toBe(false);

    await status(props, asking("g1-a"));
    expect(checked(radioIn(target, 0, 1)), "back to the first: its form and choice").toBe(true);
    await status(props, asking("g1-b"));
    expect(formOn(target), "the second kept its face").toBe(false);
    await click(button(target, "Form"), "Form");
    expect(formOn(target), "Form: the form").toBe(true);
  });

  test("a key pressed from the keys face past its start keeps the question there when its dialog is back at its start", async () => {
    serve(ok("ANSWERED pj-lead (1)"));
    const { target, props } = await render(asking("press-1", false), dialogRows());
    expect(formOn(target), "precondition: the keys face").toBe(false);
    expect(target.querySelector(".reason")?.textContent, "precondition: no key from here yet").toBe(HELD);
    await click(target.querySelector<HTMLButtonElement>("button.choice") ?? undefined, "choice 1");
    expect(target.querySelector(".reason")?.textContent, "a key from here: the page's line").toBe(KEYED);
    await status(props, asking("press-1"));
    expect(formOn(target), "a key from here: the keys face stays").toBe(false);
    expect(button(target, "Form")?.disabled, "with Form live").toBe(false);
  });

  test("a question that leaves with no word stays 3 s: back with its id, its form and choices never left; gone for good, the line says it closed", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const { target, props } = await render(asking("blink-1"), dialogRows());
    await click(radioIn(target, 0, 1), "Green");
    await status(props, blockedLead()); // a poll with no question, still blocked
    expect(formOn(target), "kept: the form").toBe(true);
    await wait(KEPT_MS - 500);
    await status(props, asking("blink-1"));
    expect(formOn(target)).toBe(true);
    expect(checked(radioIn(target, 0, 1)), "its choice as it was").toBe(true);

    await status(props, ended("blink-1")); // working, no word
    expect(formOn(target), "kept while not blocked").toBe(true);
    expect(outcomes(target), "nothing said yet").toEqual([]);
    await wait(KEPT_MS);
    expect(formOn(target), "gone after 3 s").toBe(false);
    expect(target.querySelector("textarea"), "the prompt box").not.toBeNull();
    expect(outcomes(target)[0]).toMatch(/^Closed · \d\d:\d\d$/);
  });

  test("Submit sends the question's id and answers through the answer route; sending, then done: the Answered card, kept 2 s after the question leaves, then the prompt box with its draft", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const reply = later();
    const sent = serve(reply.answer);
    const { target, props } = await render(lead({ prompt: true, interrupt: true, answer: true }, "working"), dialogRows());
    await type(target, "Prompt pj-lead", "my draft");
    await status(props, asking("done-1"));
    await fill(target);
    await click(button(target, "Submit"), "Submit");
    expect(sent).toEqual([{ url: "/api/v1/agent/answer", body: {
      project: "pj", agent: "pj-lead", call_id: "id-1", question: "done-1",
      answers: [{ options: [1], text: "" }, { options: [1], text: "" }],
    } }]);
    expect(target.querySelector(".qform [role=status]")?.textContent).toBe(SENDING);
    expect(fieldsets(target).every((f) => (f as HTMLFieldSetElement).disabled), "the choices stay, disabled").toBe(true);
    await status(props, asking("done-1", false)); // the walk moves the dialog past its start
    expect(formOn(target), "while it sends: the form").toBe(true);
    expect(checked(radioIn(target, 0, 1))).toBe(true);

    reply.release(json(200, { state: "done" }));
    await flush();
    expect(target.querySelector(".answered"), "the Answered card").not.toBeNull();
    expect(outcomes(target)[0]).toMatch(/^Answered 2 questions · /);
    expect(outcomes(target)[0]).toMatch(TIME);

    await status(props, ended("done-1", "web"));
    expect(target.querySelector(".answered"), "kept after the question left").not.toBeNull();
    await wait(ANSWERED_MS);
    expect(target.querySelector(".answered")).toBeNull();
    expect(area(target, "Prompt pj-lead").value, "the prompt box with its draft").toBe("my draft");
    expect(outcomes(target)[0]).toMatch(/^Answered 2 questions · /);
    await status(props, lead({ prompt: true, interrupt: true, answer: true }, "idle"));
    expect(outcomes(target), "the next status clears it").toEqual([]);
  });

  test("the dialog closes before serve's reply: the form stays sending until it, then the Answered card for 2 s", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const reply = later();
    serve(reply.answer);
    const { target, props } = await render(asking("race-1"), dialogRows());
    await fill(target);
    await click(button(target, "Submit"), "Submit");
    await status(props, ended("race-1", "web"));
    await wait(KEPT_MS + 1000);
    expect(target.querySelector(".qform [role=status]")?.textContent, "still sending, past every stay").toBe(SENDING);
    reply.release(json(200, { state: "done" }));
    await flush();
    expect(target.querySelector(".answered"), "the Answered card").not.toBeNull();
    await wait(ANSWERED_MS);
    expect(target.querySelector(".answered")).toBeNull();
    expect(target.querySelector("textarea"), "the prompt box").not.toBeNull();
    expect(outcomes(target)[0]).toMatch(/^Answered 2 questions · /);
  });

  test.each([
    ["partial: the keys face with its reason, serve's why on the line, no Form; no form again", () => json(200, { state: "partial", why: "the dialog changed after 2 keys" }),
      PARTIAL, "the dialog changed after 2 keys", false, false],
    ["mismatch: the keys face with its reason, Form held; the form back at its start", () => json(409, { error: "answer: the screen disagrees", code: "mismatch" }),
      MISMATCH, refusalText("mismatch", ""), true, true],
    ["gone: closed in the terminal, no reason, no Form", () => json(409, { error: "answer: no such question", code: "gone" }), "", "closed", false, false],
    ["busy reads as gone", () => json(409, { error: "answer: another answer runs", code: "busy" }), "", "closed", false, false],
  ] as [string, () => Response, string, string, boolean, boolean][])("%s", async (name, answer, reason, line, offered, back) => {
    serve(answer);
    const id = "reply-" + name.split(":")[0];
    const { target, props } = await render(asking(id), dialogRows());
    await fill(target);
    await click(button(target, "Submit"), "Submit");
    await status(props, asking(id, false)); // the dialog past its start, as the reply found or left it
    expect(formOn(target), "the keys face").toBe(false);
    expect(target.querySelector(".answer .head strong")?.textContent).toBe("Waiting at a question");
    expect(target.querySelector(".reason")?.textContent ?? "").toBe(reason);
    expect(!!button(target, "Form"), "Form").toBe(offered);
    if (offered) expect(button(target, "Form")?.disabled, "held").toBe(true);
    if (line === "closed") expect(outcomes(target)[0]).toMatch(/^Closed in the terminal · \d\d:\d\d$/);
    else expect(outcomes(target)).toEqual([line]);
    await status(props, asking(id));
    expect(formOn(target), "back at its start").toBe(back);
  });

  test("how it ended: closed in the terminal goes at once with its line, kept until the status changes; answered from another page says so unless a key went from here", async () => {
    const { target, props } = await render(asking("closed-1"), dialogRows());
    await click(radioIn(target, 0, 0), "Red");
    await status(props, ended("closed-1", "terminal"));
    expect(formOn(target), "the panel goes at once").toBe(false);
    expect(target.querySelector("textarea")).not.toBeNull();
    expect(outcomes(target)[0]).toMatch(/^Closed in the terminal · \d\d:\d\d$/);
    await status(props, { ...ended("closed-1", "terminal"), since: 99 });
    expect(outcomes(target)[0], "the same status again keeps the line").toMatch(/^Closed in the terminal · /);
    await status(props, lead({ prompt: true, interrupt: true, answer: true }, "idle"));
    expect(outcomes(target), "the next status clears it").toEqual([]);

    await status(props, asking("other-1"));
    await status(props, ended("other-1", "web"));
    expect(formOn(target)).toBe(false);
    expect(outcomes(target)[0]).toMatch(/^Answered from another page · \d\d:\d\d$/);

    serve(ok("ANSWERED pj-lead (1)"));
    await status(props, asking("keys-1", false));
    await click(target.querySelector<HTMLButtonElement>("button.choice") ?? undefined, "choice 1");
    await status(props, ended("keys-1", "web"));
    expect(outcomes(target).filter((o) => o?.startsWith("Answered from")), "a key from here: not another page").toEqual([]);
  });

  test("a Submit refused gone, the row saying another page answered it: the line says so", async () => {
    serve(() => json(409, { error: "answer: no such question", code: "gone" }));
    const { target, props } = await render(asking("raced-1"), dialogRows());
    await fill(target);
    await click(button(target, "Submit"), "Submit");
    expect(outcomes(target)[0], "no word yet: closed in the terminal").toMatch(/^Closed in the terminal · /);
    await status(props, { ...blockedLead(), asked: { id: "raced-1", how: "web", at: 1 } } as AgentRow);
    expect(outcomes(target)[0]).toMatch(/^Answered from another page · \d\d:\d\d$/);
  });
});

// keysAt is the lead blocked at a question dialog serve reads (read) since a time (epoch seconds), carrying question
// id past its start ("": no question held).
const keysAt = (id: string, read: NonNullable<AgentRow["dialog"]>["read"], since = 100): AgentRow => {
  const row: AgentRow = { ...blockedLead({ type: "question", free: 0, digits: true, text: true, read }), since };
  return id ? { ...row, question: asking(id, false).question } : row;
};
// fruits is serve's read at step 2 of 3, a multi-select of n rows with the first `ticked` ticked, offering actions.
const fruits = (n: number, ticked: number, actions: ReadActions = ["choose", "back", "next"]) => ({
  steps: [{ label: "Colour" }, { label: "Fruits" }, { label: "Submit" }], step: 2,
  choices: ["Apple", "Banana", "Cherry", "Date"].slice(0, n).map((label, i) => ({ digit: i + 1, label, ticked: i < ticked })),
  actions,
});
type ReadActions = NonNullable<NonNullable<NonNullable<AgentRow["dialog"]>["read"]>["actions"]>;
const panel = (t: Element) => t.querySelector(".answer");
const ticks = (t: Element) => t.querySelectorAll('button.choice[aria-pressed="true"]').length;
const moreOpen = (t: Element) => button(t, "More keys")?.getAttribute("aria-expanded") === "true";
const pressLine = (t: Element) => t.querySelector(".answer .pressed")?.textContent ?? "";
const working = () => lead({ prompt: true, interrupt: true, answer: true }, "working");
const idle = () => lead({ prompt: true, interrupt: true, answer: true }, "idle");

describe("ControlSlot: when the dialog ends", () => {
  test("a row going idle mid-dialog drops the panel and its ticks at once, with the line that it closed", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const { target, props } = await render(keysAt("idle-1", fruits(4, 2)), dialogRows());
    expect(panel(target), "precondition: the keys face").not.toBeNull();
    expect(ticks(target), "precondition: two ticks").toBe(2);
    await status(props, idle());
    expect(panel(target), "gone at once, no hold").toBeNull();
    expect(ticks(target), "its ticks with it").toBe(0);
    expect(target.querySelector("textarea"), "the prompt box").not.toBeNull();
    expect(outcomes(target)[0]).toMatch(/^Closed · \d\d:\d\d$/);
  });

  test("a working blink with no word keeps the panel and its state; back blocked, the same panel", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const { target, props } = await render(keysAt("blink-2", fruits(4, 2)), dialogRows());
    await openMore(target);
    expect(moreOpen(target), "precondition: More keys open").toBe(true);
    await status(props, working());
    expect(panel(target), "kept while working with no word").not.toBeNull();
    expect(moreOpen(target), "its state kept").toBe(true);
    await wait(KEPT_MS - 500);
    await status(props, keysAt("blink-2", fruits(4, 2)));
    expect(panel(target)).not.toBeNull();
    expect(moreOpen(target), "the same panel: More keys still open").toBe(true);
    expect(ticks(target)).toBe(2);
  });

  test("a second dialog after the first starts with no ticks, press line or More keys carried", async () => {
    serve(() => json(200, { state: "done", why: "" }));
    const { target, props } = await render(keysAt("", fruits(4, 2), 100), dialogRows());
    await click(choice(target, "Cherry"), "Cherry");
    await openMore(target);
    expect(ticks(target), "precondition: the first dialog's ticks").toBe(2);
    expect(pressLine(target), "precondition: its press line").not.toBe("");
    expect(moreOpen(target), "precondition: More keys open").toBe(true);
    // the next dialog, at the same step with fewer rows (a frame the first one's steady view would hold)
    await status(props, keysAt("", fruits(3, 0), 200));
    expect(choiceLabels(target)).toEqual(["Apple", "Banana", "Cherry"]);
    expect(ticks(target), "no ticks carried").toBe(0);
    expect(pressLine(target), "no press line carried").toBe("");
    expect(moreOpen(target), "More keys closed again").toBe(false);
  });

  test("a since a second off is the same dialog: its state stays", async () => {
    const { target, props } = await render(keysAt("", fruits(4, 2), 100), dialogRows());
    await openMore(target);
    await status(props, keysAt("", fruits(4, 2), 101));
    expect(moreOpen(target), "the same panel").toBe(true);
  });

  test("a pending Submit answers with the row idle shows only the status line, then Submitted", async () => {
    const reply = later();
    serve(reply.answer);
    const { target, props } = await render(keysAt("pend-1", fruits(4, 2, ["choose", "back", "submit"])), dialogRows());
    await click(button(target, "Submit answers"), "Submit answers");
    await status(props, idle());
    expect(panel(target), "no keys face").toBeNull();
    expect(target.querySelector(".out[data-state='left']"), "no line on how it ended").toBeNull();
    expect(outcomes(target)).toEqual(["Answer pj-lead: sending…"]);
    reply.release(json(200, { state: "done", why: "" }));
    await flush();
    expect(panel(target)).toBeNull();
    expect(outcomes(target)[0]).toMatch(/^Answer pj-lead: Submitted · \d\d:\d\d$/);
  });

  test.each([["a held question", "sub-1"], ["an unrecorded question", ""]])(
    "a closing action from here answered done ends %s at once while its row still reads blocked: the stale row is not shown, the next dialog shows",
    async (_, id) => {
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
      const reply = later();
      serve(reply.answer);
      const row = keysAt(id, fruits(4, 2, ["choose", "back", "submit"]));
      const { target, props } = await render(row, dialogRows());
      await click(button(target, "Submit answers"), "Submit answers");
      expect(panel(target), "precondition: its reply not in, the panel").not.toBeNull();
      reply.release(json(200, { state: "done", why: "" }));
      await flush();
      expect(panel(target), "gone at once on the done reply").toBeNull();
      expect(outcomes(target)[0], "the status line says it went").toMatch(/^Submitted · \d\d:\d\d$/);
      await status(props, { ...row }); // the stale blocked row, read again
      expect(panel(target), "the stale row is not shown").toBeNull();
      expect(target.querySelector(".card-line"), "nor the terminal's line").toBeNull();
      await status(props, working());
      expect(panel(target)).toBeNull();
      // the line on how it ended is a held question's (leftLine); an unrecorded dialog's done line settles away
      if (id) expect(outcomes(target)[0]).toMatch(/^Submitted · \d\d:\d\d$/);
      await status(props, keysAt(id ? "sub-2" : "", fruits(3, 0), 300));
      expect(panel(target), "the next dialog shows").not.toBeNull();
      expect(choiceLabels(target)).toEqual(["Apple", "Banana", "Cherry"]);
      expect(ticks(target), "and starts clean").toBe(0);
    });

  test("a closing action answered done ends the panel even when the next dialog follows without a status between", async () => {
    serve(() => json(200, { state: "done", why: "" }));
    const { target, props } = await render(keysAt("", fruits(4, 2, ["choose", "back", "submit"]), 100), dialogRows());
    await click(button(target, "Submit answers"), "Submit answers");
    expect(panel(target), "precondition: ended").toBeNull();
    await status(props, keysAt("", fruits(3, 0), 200));
    expect(panel(target), "another spell of the same type is another dialog").not.toBeNull();
    expect(ticks(target)).toBe(0);
  });

  test.each([
    ["pending", () => new Promise<Response>(() => {})],
    ["refused", () => json(409, { error: "answer: the screen disagrees", code: "mismatch" })],
    ["partial", () => json(200, { state: "partial", why: "the dialog changed after 1 key" })],
  ] as [string, () => Response | Promise<Response>][])("a closing action's %s reply is no word: the panel stays with its state", async (_, answer) => {
    serve(answer as () => Response);
    const { target } = await render(keysAt("stay-1", fruits(4, 2, ["choose", "back", "submit"])), dialogRows());
    await openMore(target);
    await click(button(target, "Submit answers"), "Submit answers");
    expect(panel(target), "the panel stays").not.toBeNull();
    expect(moreOpen(target), "the same panel").toBe(true);
  });

  test.each([
    ["idle", () => idle()],
    ["stopped", () => ({ ...idle(), status: "stopped" })],
    ["asked for it (closed in the terminal)", () => ended("end-1", "terminal")],
    ["asked for it (another page)", () => ended("end-1", "web")],
  ] as [string, () => AgentRow][])("%s ends the panel at once, no hold", async (_, next) => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const { target, props } = await render(keysAt("end-1", fruits(4, 2)), dialogRows());
    expect(panel(target), "precondition: the panel").not.toBeNull();
    await status(props, next());
    expect(panel(target), "gone at once").toBeNull();
  });

  test("an unrecorded question through a working blink: kept, back blocked (its since anew) the same panel; gone after KEPT_MS", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const { target, props } = await render(keysAt("", fruits(4, 2), 100), dialogRows());
    await openMore(target);
    expect(moreOpen(target), "precondition: More keys open").toBe(true);
    await status(props, working());
    expect(panel(target), "kept while working with no word").not.toBeNull();
    expect(moreOpen(target), "its state kept").toBe(true);
    expect(ticks(target), "drawn from its last read").toBe(2);
    await wait(KEPT_MS - 500);
    await status(props, keysAt("", fruits(4, 2), 103));
    expect(moreOpen(target), "the same panel: More keys still open").toBe(true);
    await status(props, working());
    await wait(KEPT_MS);
    expect(panel(target), "gone after the hold").toBeNull();
    expect(target.querySelector("textarea"), "the prompt box").not.toBeNull();
  });

  test("a permission dialog through a working blink: kept, back blocked the same panel; gone after DIALOG_MS", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const permission = (since: number): AgentRow =>
      ({ ...blockedLead({ type: "permission", digits: true, text: false }), note: "permission: Bash", since });
    const { target, props } = await render(permission(100), dialogRows());
    await openMore(target);
    expect(moreOpen(target), "precondition: More keys open").toBe(true);
    await status(props, working());
    expect(panel(target), "kept while working with no word").not.toBeNull();
    expect(target.querySelector(".answer .note")?.textContent, "its last row's note").toBe("permission: Bash");
    await wait(DIALOG_MS - 500);
    await status(props, permission(102));
    expect(moreOpen(target), "the same panel: More keys still open").toBe(true);
    await status(props, working());
    await wait(DIALOG_MS);
    expect(panel(target), "gone after the dialog hold").toBeNull();
  });
});

describe("RV-353 probes", () => {
  test("no-record dialog survives a working blink", async () => {
    const { target, props } = await render(keysAt("", fruits(4, 2)), dialogRows());
    await openMore(target);
    await status(props, working());
    expect(panel(target)).not.toBeNull();
    expect(moreOpen(target)).toBe(true);
  });
  test("done closing action ends the still-blocked panel", async () => {
    serve(() => json(200, { state: "done", why: "" }));
    const { target } = await render(keysAt("probe-close", fruits(4, 2, ["choose", "back", "submit"])), dialogRows());
    await click(button(target, "Submit answers"), "Submit answers");
    expect(panel(target)).toBeNull();
  });
});

describe("ControlSlot: a stale status", () => {

  test("a stale status keeps the panel KEPT_MS, then says the status can't be read; a fresh status brings it back", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const row = keysAt("stale-1", fruits(4, 2));
    const { target, props } = await render(row, dialogRows());
    await status(props, row, "serve does not answer");
    expect(panel(target), "kept a while").not.toBeNull();
    await wait(KEPT_MS);
    expect(panel(target), "the frozen row's panel goes").toBeNull();
    expect(target.querySelector(".card-line")?.textContent).toBe(
      "pj-lead's status can't be read now: the dialog may have ended. Its screen shows where it is.");
    await status(props, row);
    expect(panel(target), "a status read again: the panel").not.toBeNull();
  });

  test.each([["a recorded question", "stale-sub-1"], ["an unrecorded question", ""]])(
    "%s, Submit in flight, the status stale: a done reply ends the panel at once; the stale row stays hidden until a fresh status shows another dialog",
    async (_, id) => {
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
      const reply = later();
      serve(reply.answer);
      const row = keysAt(id, fruits(4, 2, ["choose", "back", "submit"]));
      const { target, props } = await render(row, dialogRows());
      await click(button(target, "Submit answers"), "Submit answers");
      await status(props, row, "status read unavailable");
      expect(panel(target), "precondition: in flight, stale, the panel").not.toBeNull();
      reply.release(json(200, { state: "done", why: "" }));
      await flush();
      expect(panel(target), "gone at once on the done reply").toBeNull();
      expect(target.querySelector(".card-line"), "no line in its place").toBeNull();
      await wait(KEPT_MS);
      expect(target.querySelector(".card-line"), "past the stale hold: still nothing (it ended)").toBeNull();
      await status(props, { ...row }); // a fresh status, the stale blocked row
      expect(panel(target), "the stale row is not shown").toBeNull();
      await status(props, keysAt(id ? "stale-sub-2" : "", fruits(3, 0), 300));
      expect(panel(target), "a fresh status shows another dialog").not.toBeNull();
      expect(choiceLabels(target)).toEqual(["Apple", "Banana", "Cherry"]);
    });

  test("a closing action started after the status went stale, answered done, ends the panel at once", async () => {
    const reply = later();
    serve(reply.answer);
    const row = keysAt("stale-late-1", fruits(4, 2, ["choose", "back", "submit"]));
    const { target, props } = await render(row, dialogRows());
    await status(props, row, "status read unavailable");
    expect(panel(target), "precondition: stale, the panel held").not.toBeNull();
    await click(button(target, "Submit answers"), "Submit answers");
    expect(panel(target), "precondition: its reply not in, the panel").not.toBeNull();
    reply.release(json(200, { state: "done", why: "" }));
    await flush();
    expect(panel(target), "gone at once on the done reply").toBeNull();
  });

  test.each([
    ["pending", () => new Promise<Response>(() => {})],
    ["refused", () => json(409, { error: "answer: the screen disagrees", code: "mismatch" })],
    ["partial", () => json(200, { state: "partial", why: "the dialog changed after 1 key" })],
  ] as [string, () => Response | Promise<Response>][])("while the status is stale, a closing action's %s reply keeps the stale hold", async (_, answer) => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    serve(answer as () => Response);
    const row = keysAt("stale-stay-1", fruits(4, 2, ["choose", "back", "submit"]));
    const { target, props } = await render(row, dialogRows());
    await openMore(target);
    await status(props, row, "status read unavailable");
    await click(button(target, "Submit answers"), "Submit answers");
    await flush();
    expect(panel(target), "the panel stays").not.toBeNull();
    expect(moreOpen(target), "the same panel").toBe(true);
    await wait(KEPT_MS);
    expect(panel(target), "the stale hold ends it").toBeNull();
    expect(target.querySelector(".card-line")?.textContent).toBe(
      "pj-lead's status can't be read now: the dialog may have ended. Its screen shows where it is.");
  });
});
