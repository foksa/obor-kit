// One `obor events --follow --all` child for every project, restarted with backoff when it exits. On a (re)start
// with saved cursors a catch-up run first replays the records past them up to the feed's end, with no sweep in
// between; the sweep once it is done pushes the waits still open at that boundary.
import { spawnEvents } from "./feed";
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

// run returns when the signal aborts. A child that exits (or a failed catch-up) is retried after a delay that
// doubles up to maxMs and resets once an iteration lived healthyMs.
export async function run(d: FollowDeps, signal: AbortSignal): Promise<void> {
  const { minMs, maxMs, healthyMs } = d.backoff ?? { minMs: 1000, maxMs: 60_000, healthyMs: 30_000 };
  let delay = minMs;
  while (!signal.aborted) {
    const started = Date.now();
    try {
      // The catch-up boundary: with saved cursors, first replay the records past them up to the feed's end
      // (the run without --follow exits there), with no sweep before any of them. A first run has no cursors
      // and starts the follow at `end`, so nothing is replayed.
      const cursor = d.notify.state.cursorArg();
      if (cursor !== "end") {
        const feed = spawnEvents(d.obor, cursor, false);
        const stop = () => feed.kill();
        signal.addEventListener("abort", stop);
        try {
          for await (const line of feed.lines) {
            if (signal.aborted) break;
            await handleLine(line, d.notify, { catchUp: true });
          }
        } finally {
          signal.removeEventListener("abort", stop);
          feed.kill();
        }
        if (signal.aborted) return; // shut down during the catch-up: spawn no follow child
        const code = await feed.exited;
        if (signal.aborted) return;
        if (code !== 0) throw new Error(`obor events exited ${code}`);
      }
      if (signal.aborted) return;
      const feed = spawnEvents(d.obor, d.notify.state.cursorArg(), true);
      if (signal.aborted) {
        feed.kill();
        return;
      }
      const stop = () => feed.kill();
      signal.addEventListener("abort", stop);
      try {
        // The sweep once the catch-up is done (a first run has no waits, so it pushes nothing).
        try {
          await sweepWaits(d.notify);
        } catch (e) {
          d.notify.log(String((e as Error)?.message ?? e));
        }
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
              try {
                await sweepWaits(d.notify);
              } catch (e) {
                d.notify.log(String((e as Error)?.message ?? e));
              }
            }
            continue;
          }
          next = undefined;
          if (res.done) break;
          await handleLine(res.value, d.notify);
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
