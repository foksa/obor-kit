// State: per project (keyed by its name), the feed cursor (the seq of the last record handled) and the owner
// waits still pending or sent but unanswered, by agent and the wait's since. One file, written atomically
// (temp file, then rename); every write is synchronous, so handling never interleaves one.
import { existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";

export type Sent = { id: number; text: string };

// PendingWait is one agent's wait on the owner: what its message says, since when (the fact's ts, epoch ms),
// and the message sent for it once it was pushed (absent while pending).
export type PendingWait = {
  agent: string;
  task?: string;
  pane?: string;
  dialog?: string;
  note?: string;
  since: string;
  ts: number;
  sent?: Sent;
};

export type ProjectState = { cursor: number; waits: Record<string, PendingWait> };
type File = { projects: Record<string, ProjectState> };

// waitKey is a wait's key in a project's waits: its agent and its since.
export const waitKey = (agent: string, since: string) => `${agent}|${since}`;

export const defaultStatePath = () => join(homedir(), ".obor", "mods", "needs-you-telegram", "state.json");

export class State {
  private data: File;
  constructor(private path: string) {
    this.data = { projects: {} };
    if (existsSync(path)) {
      // A state file that does not parse stops the start: a guess would resend or skip waits.
      const parsed = JSON.parse(readFileSync(path, "utf8"));
      if (parsed && typeof parsed === "object" && parsed.projects) {
        // The map key is the project's name (the name an entry carries, when it carries one); the entry stores none.
        const projects: Record<string, ProjectState> = {};
        for (const [key, p] of Object.entries(parsed.projects as Record<string, ProjectState & { name?: unknown }>)) {
          const name = typeof p.name === "string" && p.name ? p.name : key;
          delete p.name;
          p.waits ??= {};
          delete (p as Record<string, unknown>).open;
          projects[name] = p;
        }
        this.data = { projects };
      }
    }
  }

  project(name: string): ProjectState | undefined {
    return this.data.projects[name];
  }

  projectNames(): string[] {
    return Object.keys(this.data.projects).sort();
  }

  // cursorArg is the `--after` value for `obor events --all`: `end` with no saved cursors to name, else one
  // `<name>=<seq>` per project, comma-joined in name order, leaving out a name holding a `,`.
  cursorArg(): string {
    const names = this.projectNames().filter((n) => !n.includes(","));
    return names.length ? names.map((n) => `${n}=${this.data.projects[n].cursor}`).join(",") : "end";
  }

  setCursor(name: string, cursor: number): void {
    const p = (this.data.projects[name] ??= { cursor, waits: {} });
    p.cursor = cursor;
    this.save();
  }

  waits(name: string): Record<string, PendingWait> {
    return { ...(this.data.projects[name]?.waits ?? {}) };
  }

  addWait(name: string, key: string, wait: PendingWait): void {
    const p = this.data.projects[name];
    if (!p) throw new Error(`state: no project ${name}`);
    (p.waits ??= {})[key] = wait;
    this.save();
  }

  // markSent records the message a pending wait was pushed as: it stays until its ended fact edits it.
  markSent(name: string, key: string, sent: Sent): void {
    const p = this.data.projects[name];
    const w = p?.waits?.[key];
    if (!w) return;
    w.sent = sent;
    this.save();
  }

  // takeWait removes and returns one pending or sent wait.
  takeWait(name: string, key: string): PendingWait | undefined {
    const p = this.data.projects[name];
    const w = p?.waits?.[key];
    if (w) {
      delete p.waits[key];
      this.save();
    }
    return w;
  }

  private save(): void {
    mkdirSync(dirname(this.path), { recursive: true, mode: 0o700 });
    const tmp = `${this.path}.tmp`;
    writeFileSync(tmp, JSON.stringify(this.data, null, 1), { mode: 0o600 });
    renameSync(tmp, this.path);
  }
}
