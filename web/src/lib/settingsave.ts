// The Settings page's saves: each change posts the whole sparse document with the revision the page last read, one
// save at a time (a change made while one runs waits for its answer and is made on the document it saved). A read the
// page's poll started before or during a save shows the save's answer instead, so a poll never undoes a change. A
// conflict (409: the file changed since the page read it) reads the file again and drops the changes still waiting,
// including any made while it reads; an answer that may or may not have saved reads the file again before the next
// save and drops any made while it reads.
import { ApiError } from "../client/api";
import type { Settings } from "../client/types";
import type { Edit } from "./settings";

interface Answer {
  rev: string;
  settings: Settings | null; // null: the file does not load
}

export type SaveState =
  | { kind: "" } // nothing saved yet
  | { kind: "saving" }
  | { kind: "saved"; at: number } // ms
  | { kind: "conflict"; text: string }
  | { kind: "error"; text: string };

export interface SaverHost<A extends Answer> {
  // current is the answer the page shows (null before the first read).
  current(): A | null;
  // show makes a newer answer the page's.
  show(a: A): void;
  read(): Promise<A>;
  save(base: string, doc: Settings): Promise<A>;
  // changed reports the save state and the changes not saved yet (the page shows them applied).
  changed(state: SaveState, pending: Edit[]): void;
  now?: () => number;
}

// CONFLICT is the line a conflict shows when the file was read again.
const CONFLICT_HEAD =
  "settings.json changed since this page read it (a hand edit or another tab). Your change was not saved";
export const CONFLICT = `${CONFLICT_HEAD}; the page shows the file as it is now.`;
// READ_FAILED follows a failed save whose read-again failed: the shown values are the last read's, not the file's now.
const READ_FAILED = "the file could not be read again and the values shown may be out of date";
const CONFLICT_STALE = `${CONFLICT_HEAD}; ${READ_FAILED}.`;

// withDropped adds the changes dropped while a failed save was reconciled to text's line.
function withDropped(text: string, dropped: number): string {
  if (!dropped) return text;
  const later = `${dropped} later change${dropped === 1 ? "" : "s"} ${dropped === 1 ? "was" : "were"} not saved.`;
  return text.endsWith(".") ? `${text} ${later}` : `${text}. ${later}`;
}

export class Saver<A extends Answer> {
  private edits: Edit[] = [];
  private running = false;
  private epoch = 0; // moves when a save starts and when it ends
  private stale = false; // a failed read-again: read the file before the next save

  constructor(private host: SaverHost<A>) {}

  // change queues edit as the next save.
  change(edit: Edit) {
    this.edits.push(edit);
    this.report({ kind: "saving" });
    if (!this.running) void this.run();
  }

  // guard is a read for the poll: its answer, or the page's own when a save ran or started meanwhile.
  async guard(load: () => Promise<A>): Promise<A> {
    const epoch = this.epoch;
    const busy = this.running;
    const a = await load();
    const cur = this.host.current();
    if ((busy || this.running || epoch !== this.epoch) && cur) return cur;
    return a;
  }

  private report(state: SaveState) {
    this.host.changed(state, [...this.edits]);
  }

  private async run() {
    this.running = true;
    this.epoch++;
    try {
      while (this.edits.length) {
        if (this.stale) {
          try {
            this.host.show(await this.host.read());
            this.stale = false;
          } catch (e) {
            this.edits = [];
            this.report({ kind: "error", text: `not saved: the file could not be read again (${(e as Error).message})` });
            return;
          }
        }
        const cur = this.host.current();
        if (!cur?.settings) {
          this.edits = [];
          this.report({ kind: "error", text: cur ? "not saved: the file does not load" : "not saved: the page has not read the file yet" });
          return;
        }
        try {
          const a = await this.host.save(cur.rev, this.edits[0](cur.settings));
          if (!a || typeof a.rev !== "string") throw new ApiError("obor web's answer could not be read", 200, "", true);
          this.host.show(a);
          this.edits.shift();
          this.report(this.edits.length ? { kind: "saving" } : { kind: "saved", at: (this.host.now ?? Date.now)() });
        } catch (e) {
          this.edits = [];
          await this.failed(e);
          return;
        }
      }
    } finally {
      this.running = false;
      this.epoch++;
    }
  }

  private async failed(e: unknown) {
    const err = e instanceof ApiError ? e : null;
    let conflict = false;
    let text: string;
    if (err?.status === 409) {
      conflict = true;
      try {
        this.host.show(await this.host.read());
        text = CONFLICT;
      } catch {
        this.stale = true;
        text = CONFLICT_STALE;
      }
    } else if (err?.status === 400) {
      text = `not saved: ${err.message}`;
    } else {
      // no answer, an unreadable one or a server error: the file may or may not have changed
      this.stale = true;
      let unread = false;
      try {
        this.host.show(await this.host.read());
        this.stale = false;
      } catch { unread = true; /* read again before the next save */ }
      text = unread
        ? `maybe not saved: ${(e as Error).message}; ${READ_FAILED}`
        : `maybe not saved: ${(e as Error).message}; the page shows the file as it is now`;
    }
    const dropped = this.edits.length;
    this.edits = [];
    text = withDropped(text, dropped);
    this.report(conflict ? { kind: "conflict", text } : { kind: "error", text });
  }
}
