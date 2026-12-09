// One `obor events --follow` child per project, restarted with backoff, and the supervisor that rereads
// `obor projects` to pick up a new project and drop a gone one.
import { feedEnd, listProjects, spawnFeed } from "./feed";
import type { Obor, Project } from "./feed";
import { handleLine } from "./notify";
import type { NotifyDeps } from "./notify";

export type FollowDeps = {
  obor: Obor;
  notify: NotifyDeps;
  // sleep ends early when the signal aborts
  sleep: (ms: number, signal: AbortSignal) => Promise<void>;
  backoff?: { minMs: number; maxMs: number; healthyMs: number };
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

// followProject returns when the signal aborts. A child that exits, or a failed read of the feed's end, is retried
// after a delay that doubles up to maxMs and resets once a child lived healthyMs.
export async function followProject(proj: Project, d: FollowDeps, signal: AbortSignal): Promise<void> {
  const { minMs, maxMs, healthyMs } = d.backoff ?? { minMs: 1000, maxMs: 60_000, healthyMs: 30_000 };
  const log = (m: string) => d.notify.log(`${proj.name}: ${m}`);
  let delay = minMs;
  while (!signal.aborted) {
    const started = Date.now();
    try {
      if (!d.notify.state.project(proj.path)) {
        // first run of a project: start at the feed's end, no backlog
        const end = await feedEnd(d.obor, proj.path);
        if (signal.aborted) return; // shut down (or dropped) during the scan: spawn nothing, record no cursor
        d.notify.state.setCursor(proj.path, proj.name, end);
      }
      const feed = spawnFeed(d.obor, proj.path, d.notify.state.project(proj.path)!.cursor);
      if (signal.aborted) {
        feed.kill();
        return;
      }
      const stop = () => feed.kill();
      signal.addEventListener("abort", stop);
      try {
        for await (const line of feed.lines) await handleLine(proj, line, d.notify);
      } finally {
        signal.removeEventListener("abort", stop);
        feed.kill();
      }
      const code = await feed.exited;
      if (!signal.aborted) log(`obor events exited ${code}`);
    } catch (e) {
      log(String((e as Error)?.message ?? e));
    }
    if (signal.aborted) break;
    if (Date.now() - started >= healthyMs) delay = minMs;
    await d.sleep(delay, signal);
    delay = Math.min(delay * 2, maxMs);
  }
}

// run follows every project `obor projects` lists, rereading it each refreshMs, until the signal aborts.
export async function run(d: FollowDeps & { refreshMs: number }, signal: AbortSignal): Promise<void> {
  const running = new Map<string, { stop: AbortController; done: Promise<void> }>();
  while (!signal.aborted) {
    try {
      const projects = await listProjects(d.obor);
      if (signal.aborted) break; // shut down during discovery: register no follower (the running ones were aborted)
      const live = new Set(projects.map((p) => p.path));
      for (const [path, f] of running) {
        if (!live.has(path)) {
          d.notify.log(`project ${path} is gone: stopped`);
          f.stop.abort();
          running.delete(path);
        }
      }
      for (const p of projects) {
        if (running.has(p.path)) continue;
        if (signal.aborted) break;
        d.notify.log(`following ${p.name} (${p.path}, serve ${p.serve})`);
        const stop = new AbortController();
        signal.addEventListener("abort", () => stop.abort());
        running.set(p.path, { stop, done: followProject(p, d, stop.signal) });
      }
    } catch (e) {
      d.notify.log(`obor projects: ${String((e as Error)?.message ?? e)}`);
    }
    await d.sleep(d.refreshMs, signal);
  }
  await Promise.all([...running.values()].map((f) => f.done));
}
