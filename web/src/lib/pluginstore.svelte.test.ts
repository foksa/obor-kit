import { afterEach, describe, expect, test, vi } from "vitest";
import { ApiError } from "../client/api";
import type { PluginRow, PluginsAnswer } from "../client/types";
import { PluginStore, type PluginApi } from "./pluginstore.svelte";

// The plugin section's store on a scripted API: a read never undoes a write or an edit, and each answer of a save.

const row = (p: Partial<PluginRow> = {}): PluginRow => ({
  name: "x", version: "1", description: "", linked: false, source: "", enabled: true, state: "running", reason: "", needs_you: false, on_save: "restart", run: "",
  needs: { programs: [], network: [], obor: [] }, warnings: [], rev: "r1",
  settings: [
    { key: "a", title: "A", type: "string", required: true, set: true, value: "one" },
    { key: "b", title: "B", type: "string", required: false, set: false },
    { key: "s", title: "S", type: "secret", required: false, set: true },
  ], ...p,
});
const answer = (p: Partial<PluginRow> = {}): PluginsAnswer => ({ runner: "here", plugins: [row(p)] });
const withA = (value: string, rev: string) => answer({ rev, settings: row().settings.map((s) => (s.key === "a" ? { ...s, value } : s)) });

let store: PluginStore | undefined;
afterEach(() => store?.live.stop());

// started is a store that has read first.
async function started(api: Partial<PluginApi>, first = answer()) {
  const reads = vi.fn(async () => first);
  const full = { plugins: reads, pluginsSave: vi.fn(), pluginsEnable: vi.fn(), ...api } as PluginApi;
  store = new PluginStore(full, () => new Date(2026, 11, 18, 12, 44).getTime());
  store.live.start();
  await vi.waitFor(() => expect(store!.live.data).not.toBeNull());
  const p = () => store!.live.data!.plugins[0];
  return { store, api: full, reads, p, form: store.form("x"), edit: (key: string, v: string | null) => store!.form("x").edit(p(), p().settings.find((s) => s.key === key)!, v) };
}

describe("the plugin store", () => {
  test("opens a plugin that needs settings when it is first seen, and no other", async () => {
    const { store, form } = await started({}, answer({ state: "needs settings" }));
    expect(form.open).toBe(true);
    form.open = false;
    await store.live.read();
    expect(form.open, "a later read opens nothing").toBe(false);
    const running = await started({});
    expect(running.form.open).toBe(false);
  });

  test("a save sends the edits on the shown revision, and ends them", async () => {
    const save = vi.fn(async () => withA("two", "r2"));
    const { store, p, form, edit } = await started({ pluginsSave: save });
    edit("a", "two");
    edit("s", "typed");
    expect(form.count(p())).toBe(2);
    expect(await store.save(p())).toBe("");
    expect(save).toHaveBeenCalledWith({ name: "x", base: "r1", set: { a: "two", s: "typed" }, clear: [] });
    expect(form.count(p())).toBe(0);
    expect(form.result).toEqual({ kind: "saved", text: "Saved 12:44 · restarted" });
    expect(JSON.stringify([form.edits, form.errors, store.live.data]), "a typed secret is gone").not.toContain("typed");
  });

  test("a read that began before a write shows the write's answer", async () => {
    const { store, reads, p, edit } = await started({ pluginsSave: async () => withA("two", "r2") });
    let late!: (a: PluginsAnswer) => void;
    reads.mockImplementationOnce(() => new Promise((r) => (late = r)));
    const read = store.live.read();
    edit("a", "two");
    await store.save(p());
    late(answer());
    await read;
    expect([p().rev, p().settings[0].value]).toEqual(["r2", "two"]);
  });

  test("a refresh keeps the edit, shows the other fields' new values and says the file changed", async () => {
    const { store, reads, p, form, edit } = await started({});
    edit("b", "mine");
    reads.mockResolvedValueOnce(withA("theirs", "r2"));
    await store.live.read();
    expect(form.edits).toEqual({ b: "mine" });
    expect(p().settings[0].value).toBe("theirs");
    expect(form.changedElsewhere(p())).toBe(true);
    form.discard();
    expect(form.changedElsewhere(p())).toBe(false);
  });

  test("409: the answer in the refusal is shown, the edits kept, and the next save goes on the new revision", async () => {
    const save = vi.fn().mockRejectedValueOnce(new ApiError("409 Conflict", 409, "", false, withA("theirs", "r2"))).mockResolvedValueOnce(withA("theirs", "r3"));
    const { store, p, form, edit } = await started({ pluginsSave: save });
    edit("b", "mine");
    await store.save(p());
    expect([p().rev, form.edits, form.changedElsewhere(p()), form.result]).toEqual(["r2", { b: "mine" }, true, null]);
    await store.save(p(), true);
    expect(save.mock.calls[1][0].base).toBe("r2");
    expect(form.count(p())).toBe(0);
  });

  test("a save after a refresh that moved the revision sends the one the edits began on, Save mine the shown one", async () => {
    const save = vi.fn().mockRejectedValue(new ApiError("409 Conflict", 409, "", false, withA("theirs", "r2")));
    const { store, reads, p, edit } = await started({ pluginsSave: save });
    edit("b", "mine");
    reads.mockResolvedValueOnce(withA("theirs", "r2"));
    await store.live.read();
    expect(p().rev, "precondition: the refresh moved it").toBe("r2");
    await store.save(p());
    await store.save(p(), true);
    expect(save.mock.calls.map(([b]) => b.base)).toEqual(["r1", "r2"]);
  });

  test("400: each setting's message and the first one refused, until that setting is edited", async () => {
    const body = { error: "Nothing was saved: 2 settings need a change.", errors: { b: "Not a number", a: "Required" } };
    const { store, p, form, edit } = await started({ pluginsSave: async () => { throw new ApiError(body.error, 400, "", false, body); } });
    edit("a", "");
    edit("b", "x");
    expect(await store.save(p()), "in the form's order").toBe("a");
    expect(form.errors).toEqual(body.errors);
    expect(form.result).toEqual({ kind: "refused", text: body.error });
    edit("a", "y");
    expect(form.errors).toEqual({ b: "Not a number" });
    expect(form.edits).toEqual({ a: "y", b: "x" });
  });

  test("no answer: the file is read again, and an edit it does not hold stays as maybe not saved", async () => {
    const lost = () => Promise.reject(new ApiError("could not reach obor web: x", 0, "", true));
    const { store, reads, p, form, edit } = await started({ pluginsSave: lost });
    edit("a", "two");
    edit("s", "typed");
    reads.mockResolvedValueOnce(withA("two", "r2"));
    await store.save(p());
    expect(form.edits, "a holds; the secret cannot be told").toEqual({ s: "typed" });
    expect(form.result).toMatchObject({ kind: "maybe", text: expect.stringContaining("Maybe not saved: could not reach obor web") });
    expect(form.changedElsewhere(p())).toBe(false);
    form.discard();
    edit("a", "three");
    reads.mockResolvedValueOnce(withA("three", "r3"));
    await store.save(p());
    expect(form.result, "everything holds").toMatchObject({ kind: "saved" });
  });

  test("a switch shows the position asked for, and a refusal says so", async () => {
    let done!: (a: PluginsAnswer) => void;
    const enable = vi.fn().mockImplementationOnce(() => new Promise((r) => (done = r))).mockRejectedValueOnce(new ApiError("no", 403));
    const { store, p, form } = await started({ pluginsEnable: enable });
    const off = store.enable(p(), false);
    expect(form.switching).toBe(false);
    done(answer({ enabled: false, state: "stopping" }));
    await off;
    expect([form.switching, p().enabled]).toEqual([null, false]);
    await store.enable(p(), true);
    expect(form.switchError).toBe("Not switched on: no");
  });
});
