// State: per project, the feed cursor (the seq of the last record handled) and the messages sent for needs-yous
// still open, by task. One file, written atomically (temp file, then rename); every write is synchronous, so
// concurrent followers in this process never interleave one.
import { existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";

export type Sent = { id: number; text: string };
export type ProjectState = { name: string; cursor: number; open: Record<string, Sent[]> };
type File = { projects: Record<string, ProjectState> };

// A task keeps at most this many open messages: a task that never gets an unblocked fact (a nightly, the disk) must
// not grow the file without bound.
const MAX_OPEN_PER_TASK = 5;

export const defaultStatePath = () => join(homedir(), ".obor", "mods", "needs-you-telegram", "state.json");

export class State {
  private data: File;
  constructor(private path: string) {
    this.data = { projects: {} };
    if (existsSync(path)) {
      // A state file that does not parse stops the start: a guess would resend or skip needs-yous.
      const parsed = JSON.parse(readFileSync(path, "utf8"));
      if (parsed && typeof parsed === "object" && parsed.projects) this.data = parsed;
    }
  }

  // Keyed by the project's path: the name is for display.
  project(path: string): ProjectState | undefined {
    return this.data.projects[path];
  }

  setCursor(path: string, name: string, cursor: number): void {
    const p = (this.data.projects[path] ??= { name, cursor, open: {} });
    p.name = name;
    p.cursor = cursor;
    this.save();
  }

  addOpen(path: string, task: string, sent: Sent): void {
    const p = this.data.projects[path];
    if (!p) throw new Error(`state: no project ${path}`);
    const list = (p.open[task] ??= []);
    list.push(sent);
    if (list.length > MAX_OPEN_PER_TASK) list.splice(0, list.length - MAX_OPEN_PER_TASK);
    this.save();
  }

  // takeOpen removes and returns the task's open messages.
  takeOpen(path: string, task: string): Sent[] {
    const p = this.data.projects[path];
    const list = p?.open[task] ?? [];
    if (p && list.length > 0) {
      delete p.open[task];
      this.save();
    }
    return list;
  }

  private save(): void {
    mkdirSync(dirname(this.path), { recursive: true, mode: 0o700 });
    const tmp = `${this.path}.tmp`;
    writeFileSync(tmp, JSON.stringify(this.data, null, 1), { mode: 0o600 });
    renameSync(tmp, this.path);
  }
}
