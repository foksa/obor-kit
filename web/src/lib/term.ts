// The terminal view's pure parts: the WebSocket of an agent's pane (obor web's /api/v1/agent/term), what its messages
// do to the terminal, a paste's framing, Shift+Enter's message, the cursor kept in view, and the key bar's keys as the
// bytes a terminal sends for them.

// termURL is the WebSocket URL of agent's pane on the page's own host (ws, or wss under https).
export function termURL(loc: { protocol: string; host: string }, project: string, agent: string): string {
  const scheme = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${loc.host}/api/v1/agent/term?project=${encodeURIComponent(project)}&agent=${encodeURIComponent(agent)}`;
}

// TermScreen is what the view's messages act on: the terminal emulator.
export interface TermScreen {
  write(data: string | Uint8Array): void;
  reset(): void;
  resize(cols: number, rows: number): void;
}

// Msg is a text message of the server: paint before bytes that redraw the screen (repaint) or come with a new size
// (0: unchanged), end when the stream ended (its error), error when a typed write was refused, fit when the view's Fit
// changed (can: the terminal can size the pane alone; note: the toggle's line; on: this view's Fit; cols and rows: the
// size the pane is held at; error: why the Fit ended or was refused).
export interface Msg {
  type: "paint" | "end" | "error" | "fit";
  repaint?: boolean;
  cols?: number;
  rows?: number;
  error?: string;
  can?: boolean;
  on?: boolean;
  note?: string;
}

// apply is one server message on screen: a binary one is the pane's bytes, a paint resets the screen for a repaint
// and resizes it to a new size; end and error come back for the view to say.
export function apply(screen: TermScreen, data: ArrayBuffer | string): Msg | null {
  if (typeof data !== "string") {
    screen.write(new Uint8Array(data));
    return null;
  }
  let m: Msg;
  try {
    m = JSON.parse(data) as Msg;
  } catch {
    return null;
  }
  if (m.type === "paint") {
    if (m.repaint) screen.reset();
    if (m.cols && m.rows) screen.resize(m.cols, m.rows);
    return null;
  }
  return m;
}

// framePaste is what the view sends for a paste: the text between bracketed paste's marks (marks inside it dropped), so
// obor web types it into the pane as one text with its newlines, never a newline as Enter. The view frames every paste
// itself: the pane's stream does not carry the pane's bracketed paste mode to the page's terminal.
export function framePaste(text: string): string {
  return "\x1b[200~" + text.replace(/\x1b\[20[01]~/g, "") + "\x1b[201~";
}

// Size is a terminal's size in cells.
export interface Size {
  cols: number;
  rows: number;
}

// fitScrollbar is the width the terminal's own scrollbar takes at the right (ghostty-web's FitAddon reserves the same).
export const fitScrollbar = 15;

// fitSize is how many cells of cellW×cellH fit a box of boxW×boxH pixels, the scrollbar's width left free: at least 2
// columns and 1 row; null while the cell or the box has no size (nothing laid out yet).
export function fitSize(boxW: number, boxH: number, cellW: number, cellH: number): Size | null {
  if (cellW <= 0 || cellH <= 0 || boxW <= 0 || boxH <= 0) return null;
  return { cols: Math.max(2, Math.floor((boxW - fitScrollbar) / cellW)), rows: Math.max(1, Math.floor(boxH / cellH)) };
}

// Fitter is the view's Fit: on, it sends the size measure gives ({"type":"fit","cols":n,"rows":n}) and sends it again
// when refit finds the box holds another size (a rotation, a resize); off, it sends {"type":"unfit"}. ended is the Fit
// ended elsewhere (the server said so, or the connection dropped): nothing is sent.
export class Fitter {
  on = false;
  private sent = "";
  constructor(private send: (msg: string) => void, private measure: () => Size | null) {}

  start(): void {
    this.on = true;
    this.sent = "";
    this.refit();
  }

  stop(): void {
    if (!this.on) return;
    this.ended();
    this.send(JSON.stringify({ type: "unfit" }));
  }

  ended(): void {
    this.on = false;
    this.sent = "";
  }

  refit(): void {
    if (!this.on) return;
    const s = this.measure();
    if (!s) return;
    const key = `${s.cols}x${s.rows}`;
    if (key === this.sent) return;
    this.sent = key;
    this.send(JSON.stringify({ type: "fit", cols: s.cols, rows: s.rows }));
  }
}

// restoreFrame is what the view sends for Restore (a text message), on a view of a pane another screen's Fit holds:
// obor web releases that Fit, the pane gets its own size back and the fitting view's toggle turns off.
export const restoreFrame = JSON.stringify({ type: "restore" });

// heldElsewhere is the size another view's Fit holds the pane at, from a fit message: null when this view's own Fit
// is on or no Fit holds the pane.
export function heldElsewhere(m: Msg): Size | null {
  return !m.on && m.cols && m.rows ? { cols: m.cols, rows: m.rows } : null;
}

// newlineFrame is what the view sends for Shift+Enter (a text message): a new line in the agent's input that sends
// nothing. A terminal's Enter, shifted or not, is a CR (a submit) in the legacy keyboard mode, so obor web types
// the key each terminal maps a new line to instead.
export const newlineFrame = JSON.stringify({ type: "newline" });

// isNewline is a keydown that is Shift+Enter (no other modifier).
export function isNewline(e: { key: string; shiftKey: boolean; ctrlKey: boolean; altKey: boolean; metaKey: boolean }): boolean {
  return e.key === "Enter" && e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey;
}

// cursorScroll is the box's scrollTop that shows the cursor's row (rowTop, rowH px down the terminal) in a box of viewH
// px scrolled to top: top itself when the row is in view, else the least scroll that brings it in.
export function cursorScroll(top: number, viewH: number, rowTop: number, rowH: number): number {
  if (rowTop < top) return rowTop;
  if (rowTop + rowH > top + viewH) return Math.max(0, rowTop + rowH - viewH);
  return top;
}

// Key is a key bar's button: its label, and the bytes a terminal sends for it or the text message the view sends
// (frame: the newline key).
export type Key = { label: string; name: string } & ({ bytes: string } | { frame: string });

// keyBar is the touch screen's key bar: the arrows, Tab, Enter, a new line (as Shift+Enter), Esc, the digits 1-9,
// Space and Ctrl-C.
export const keyBar: Key[] = [
  { label: "↑", name: "Up", bytes: "\x1b[A" },
  { label: "↓", name: "Down", bytes: "\x1b[B" },
  { label: "←", name: "Left", bytes: "\x1b[D" },
  { label: "→", name: "Right", bytes: "\x1b[C" },
  { label: "Tab", name: "Tab", bytes: "\t" },
  { label: "Enter", name: "Enter", bytes: "\r" },
  { label: "⏎ newline", name: "Newline", frame: newlineFrame },
  { label: "Esc", name: "Esc", bytes: "\x1b" },
  ...["1", "2", "3", "4", "5", "6", "7", "8", "9"].map((d) => ({ label: d, name: d, bytes: d })),
  { label: "Space", name: "Space", bytes: " " },
  { label: "^C", name: "Ctrl-C", bytes: "\x03" },
];
