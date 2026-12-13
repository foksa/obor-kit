import { describe, expect, it } from "vitest";
import { ApiError } from "../client/api";
import type { Settings } from "../client/types";
import { setDelay, setKind } from "./settings";
import { CONFLICT, Saver, type SaveState } from "./settingsave";

// The page's saves against a stub obor web: each save and read is held until the test answers it, so the order of a
// save, a change made meanwhile and a poll's read is the test's.
type A = { rev: string; settings: Settings };

function deferred<T>() {
  let resolve!: (v: T) => void, reject!: (e: unknown) => void;
  const p = new Promise<T>((a, b) => ((resolve = a), (reject = b)));
  return { p, resolve, reject };
}

function rig(start: A | null = { rev: "r1", settings: {} }) {
  let shown = start;
  const saves: { base: string; doc: Settings; d: ReturnType<typeof deferred<A>> }[] = [];
  const reads: ReturnType<typeof deferred<A>>[] = [];
  const states: SaveState[] = [];
  let pending = 0;
  const saver = new Saver<A>({
    current: () => shown,
    show: (a) => (shown = a),
    read: () => { const d = deferred<A>(); reads.push(d); return d.p; },
    save: (base, doc) => { const d = deferred<A>(); saves.push({ base, doc, d }); return d.p; },
    changed: (s, p) => { states.push(s); pending = p.length; },
    now: () => 1000,
  });
  return { saver, saves, reads, states, shown: () => shown, pending: () => pending };
}

const flush = () => new Promise((r) => setTimeout(r, 0));

describe("Saver", () => {
  it("posts the whole document on the shown revision and shows the save's answer", async () => {
    const r = rig({ rev: "r1", settings: { notifications: { wait_delay: 30 } } });
    r.saver.change(setKind("idle", true));
    expect(r.states).toEqual([{ kind: "saving" }]);
    expect(r.pending()).toBe(1);
    expect(r.saves.map((s) => [s.base, s.doc])).toEqual([["r1", { notifications: { wait_delay: 30, kinds: { idle: true } } }]]);
    r.saves[0].d.resolve({ rev: "r2", settings: r.saves[0].doc });
    await flush();
    expect(r.shown()?.rev).toBe("r2");
    expect(r.states.at(-1)).toEqual({ kind: "saved", at: 1000 });
    expect(r.pending()).toBe(0);
  });

  it("saves nothing on a file that does not load: no document to make the change on", async () => {
    const shown = { rev: "bad", settings: null };
    const saves: Settings[] = [];
    const states: SaveState[] = [];
    const saver = new Saver<{ rev: string; settings: Settings | null }>({
      current: () => shown,
      show: () => {},
      read: () => Promise.resolve(shown),
      save: (_, doc) => { saves.push(doc); return Promise.resolve(shown); },
      changed: (s) => states.push(s),
    });
    saver.change(setKind("idle", true));
    await flush();
    expect(states[0], "precondition: the change was taken").toEqual({ kind: "saving" });
    expect(saves).toEqual([]);
    expect(states.at(-1)).toEqual({ kind: "error", text: "not saved: the file does not load" });
  });

  it("serializes: a change made during a save waits for its answer and is made on the document it saved", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(1);
    expect(r.pending()).toBe(2);
    r.saves[0].d.resolve({ rev: "r2", settings: r.saves[0].doc });
    await flush();
    expect(r.saves.length).toBe(2);
    expect(r.saves[1].base).toBe("r2");
    expect(r.saves[1].doc).toEqual({ notifications: { kinds: { idle: true }, wait_delay: 0 } });
    expect(r.states.at(-1)).toEqual({ kind: "saving" });
    r.saves[1].d.resolve({ rev: "r3", settings: r.saves[1].doc });
    await flush();
    expect(r.states.at(-1)).toEqual({ kind: "saved", at: 1000 });
  });

  it("a poll's read begun before or during a save shows the save's answer; one begun after shows its own", async () => {
    const r = rig();
    const stale = deferred<A>();
    const polled = r.saver.guard(() => stale.p); // begun before the save
    r.saver.change(setKind("idle", true));
    r.saves[0].d.resolve({ rev: "r2", settings: r.saves[0].doc });
    await flush();
    stale.resolve({ rev: "r1", settings: {} });
    expect((await polled).rev).toBe("r2");
    const fresh = await r.saver.guard(() => Promise.resolve({ rev: "r9", settings: {} }));
    expect(fresh.rev).toBe("r9");
  });

  it("a conflict reads the file again, shows it, says so and drops the changes still waiting", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saver.change(setDelay(0));
    r.saves[0].d.reject(new ApiError("the settings file changed since it was read", 409));
    await flush();
    expect(r.reads.length).toBe(1);
    r.reads[0].resolve({ rev: "hand", settings: { notifications: { wait_delay: 300 } } });
    await flush();
    expect(r.shown()).toEqual({ rev: "hand", settings: { notifications: { wait_delay: 300 } } });
    expect(r.states.at(-1)).toEqual({ kind: "conflict", text: CONFLICT });
    expect(r.saves.length).toBe(1);
    expect(r.pending()).toBe(0);
  });

  it("a change made during a conflict's refetch is dropped and named, not stranded as pending", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saves[0].d.reject(new ApiError("the settings file changed since it was read", 409));
    await flush();
    expect(r.reads.length).toBe(1);
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(1);
    r.reads[0].resolve({ rev: "hand", settings: { notifications: { wait_delay: 300 } } });
    await flush();
    expect(r.saves.length).toBe(1);
    expect(r.shown()).toEqual({ rev: "hand", settings: { notifications: { wait_delay: 300 } } });
    expect(r.states.at(-1)).toEqual({
      kind: "conflict",
      text: "settings.json changed since this page read it (a hand edit or another tab). Your change was not saved; the page shows the file as it is now. 1 later change was not saved.",
    });
    expect(r.pending()).toBe(0);
  });

  it("a change after a conflict's refetch completes is saved against the refetched revision", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saves[0].d.reject(new ApiError("the settings file changed since it was read", 409));
    await flush();
    r.reads[0].resolve({ rev: "hand", settings: { notifications: { wait_delay: 300 } } });
    await flush();
    expect(r.states.at(-1)).toEqual({ kind: "conflict", text: CONFLICT });
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(2);
    expect(r.saves[1].base).toBe("hand");
    expect(r.saves[1].doc).toEqual({ notifications: { wait_delay: 0 } });
    r.saves[1].d.resolve({ rev: "r-after", settings: r.saves[1].doc });
    await flush();
    expect(r.states.at(-1)).toEqual({ kind: "saved", at: 1000 });
    expect(r.pending()).toBe(0);
  });

  it("a conflict whose refetch fails drops a later change, names the failed read and stale values, and reads again before the next save", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saves[0].d.reject(new ApiError("the settings file changed since it was read", 409));
    await flush();
    expect(r.reads.length).toBe(1);
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(1);
    r.reads[0].reject(new ApiError("could not reach obor web: Failed to fetch", 0, "", true));
    await flush();
    expect(r.shown()?.rev).toBe("r1");
    expect(r.states.at(-1)).toEqual({
      kind: "conflict",
      text: "settings.json changed since this page read it (a hand edit or another tab). Your change was not saved; the file could not be read again and the values shown may be out of date. 1 later change was not saved.",
    });
    expect(r.pending()).toBe(0);
    expect(r.saves.length).toBe(1);
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(1); // the read comes first
    expect(r.reads.length).toBe(2);
    r.reads[1].resolve({ rev: "hand", settings: { notifications: { wait_delay: 300 } } });
    await flush();
    expect(r.saves.length).toBe(2);
    expect(r.saves[1].base).toBe("hand");
    expect(r.saves[1].doc).toEqual({ notifications: { wait_delay: 0 } });
    r.saves[1].d.resolve({ rev: "r-after", settings: r.saves[1].doc });
    await flush();
    expect(r.states.at(-1)).toEqual({ kind: "saved", at: 1000 });
    expect(r.pending()).toBe(0);
  });

  it("a refused document shows the server's error and reads nothing", async () => {
    const r = rig();
    r.saver.change(setDelay(9999));
    r.saves[0].d.reject(new ApiError("invalid settings: wait_delay 9999 is out of 0..3600", 400));
    await flush();
    expect(r.states.at(-1)).toEqual({ kind: "error", text: "not saved: invalid settings: wait_delay 9999 is out of 0..3600" });
    expect(r.reads.length).toBe(0);
  });

  it("an uncertain answer reads the file again; when that read fails too, the next save reads first", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saves[0].d.reject(new ApiError("could not reach obor web: Failed to fetch", 0, "", true));
    await flush();
    expect(r.reads.length).toBe(1);
    r.reads[0].reject(new ApiError("could not reach obor web: Failed to fetch", 0, "", true));
    await flush();
    expect(r.shown()?.rev).toBe("r1");
    expect(r.states.at(-1)).toEqual({
      kind: "error", text: "maybe not saved: could not reach obor web: Failed to fetch; the file could not be read again and the values shown may be out of date",
    });
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(1); // the read comes first
    expect(r.reads.length).toBe(2);
    r.reads[1].resolve({ rev: "r5", settings: { notifications: { kinds: { idle: true } } } });
    await flush();
    expect(r.saves.length).toBe(2);
    expect(r.saves[1].base).toBe("r5");
    expect(r.saves[1].doc).toEqual({ notifications: { kinds: { idle: true }, wait_delay: 0 } });
  });

  it("a change made during an uncertain answer's refetch is dropped and named, not stranded as pending", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saves[0].d.reject(new ApiError("could not reach obor web: Failed to fetch", 0, "", true));
    await flush();
    expect(r.reads.length).toBe(1);
    r.saver.change(setDelay(0));
    expect(r.saves.length).toBe(1);
    r.reads[0].resolve({ rev: "r2", settings: {} });
    await flush();
    expect(r.saves.length).toBe(1);
    expect(r.shown()?.rev).toBe("r2");
    expect(r.states.at(-1)).toEqual({
      kind: "error",
      text: "maybe not saved: could not reach obor web: Failed to fetch; the page shows the file as it is now. 1 later change was not saved.",
    });
    expect(r.pending()).toBe(0);
  });

  it("an answer it cannot read counts as uncertain", async () => {
    const r = rig();
    r.saver.change(setKind("idle", true));
    r.saves[0].d.resolve(null as unknown as A);
    await flush();
    expect(r.reads.length).toBe(1);
    r.reads[0].resolve({ rev: "r2", settings: {} });
    await flush();
    expect(r.shown()?.rev).toBe("r2");
    expect(r.states.at(-1)?.kind).toBe("error");
  });
});
