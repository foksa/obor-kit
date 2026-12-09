// One `obor events --follow --all` child for every project, restarted with backoff when it exits. Each project
// catches up from the child's start until its caught_up line: its records before that line are applied with no
// sweep, at the line its cursor is stored and its waits are swept, and a project that never catches up is
// neither swept nor in the way of the others. A project's joined or left line drops it from the caught-up
// set again (a rejoin replays a backlog, a departed project is not swept while absent), until its next
// caught_up line puts it back.
import { parseRecord, spawnEvents } from "./feed";
import type { Obor } from "./feed";
import { handleLine, sweepWaits } from "./notify";
import type { NotifyDeps } from "./notify";

export type FollowDeps = {
  obor: Obor;
  notify: NotifyDeps;
  // sleep ends early when the signal aborts
  sleep: (ms: number, signal: AbortSignal) => Promise<void>;
  backoff?: { minMs: number; maxMs: number; healthyMs: number };
  // pollMs is how often a quiet feed is swept for waits due their push (default 30 s)
  pollMs?: number;
};

export const sleepFor = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    if (signal.aborted) return resolve();
    const t = setTimeout(done, ms);
    function done() {
      clearTimeout(t);
      signal.removeEventListener("abort", done);
      resolve();
    }
    signal.addEventListener("abort", done);
  });

// run returns when the signal aborts. A child that exits is retried after a delay that doubles up to maxMs and
// resets once an iteration lived healthyMs.
export async function run(d: FollowDeps, signal: AbortSignal): Promise<void> {
  const { minMs, maxMs, healthyMs } = d.backoff ?? { minMs: 1000, maxMs: 60_000, healthyMs: 30_000 };
  let delay = minMs;
  while (!signal.aborted) {
    const started = Date.now();
    try {
      const feed = spawnEvents(d.obor, d.notify.state.cursorArg());
      if (signal.aborted) {
        feed.kill();
        return;
      }
      const stop = () => feed.kill();
      signal.addEventListener("abort", stop);
      try {
        // Projects whose caught_up line this child has handed on; a record of any other project is catch-up.
        const caughtUp = new Set<string>();
        // Race the next feed line against the poll: a quiet feed still pushes a wait when its delay runs out.
        const pollMs = d.pollMs ?? 30_000;
        const it = feed.lines[Symbol.asyncIterator]();
        let next: Promise<IteratorResult<string>> | undefined;
        let tick: Promise<null> | undefined;
        while (!signal.aborted) {
          next ??= it.next();
          tick ??= d.sleep(pollMs, signal).then(() => null); // one poll timer, reused while lines keep winning
          const res = await Promise.race([next, tick]);
          if (res === null) {
            tick = undefined;
            if (!signal.aborted) {
              for (const name of [...caughtUp].sort()) {
                try {
                  await sweepWaits(d.notify, name);
                } catch (e) {
                  d.notify.log(String((e as Error)?.message ?? e));
                }
              }
            }
            continue;
          }
          next = undefined;
          if (res.done) break;
          const r = parseRecord(res.value);
          const name = typeof r?.project === "string" ? r.project : "";
          if (name && r?.kind === "feed" && r.step === "caught_up") caughtUp.add(name);
          if (name && r?.kind === "feed" && (r.step === "joined" || r.step === "left")) caughtUp.delete(name);
          await handleLine(res.value, d.notify, { catchUp: !(name && caughtUp.has(name)) });
        }
        void it.return?.().catch(() => {});
      } finally {
        signal.removeEventListener("abort", stop);
        feed.kill();
      }
      const code = await feed.exited;
      if (!signal.aborted) d.notify.log(`obor events exited ${code}`);
    } catch (e) {
      d.notify.log(String((e as Error)?.message ?? e));
    }
    if (signal.aborted) break;
    if (Date.now() - started >= healthyMs) delay = minMs;
    await d.sleep(delay, signal);
    delay = Math.min(delay * 2, maxMs);
  }
}
