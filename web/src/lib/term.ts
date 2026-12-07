// The terminal view's pure parts: the WebSocket of an agent's pane (obor web's /api/v1/agent/term), what its messages
// do to the terminal and which end waits for the agent's row, a paste's framing, Shift+Enter's message, Fit's size and
// its toggle across reconnects, the cursor kept in view, the key bar's keys and a soft keyboard's edits as the bytes a
// terminal sends for them, the link under a tap or a click, a wheel or a drag as the scroll the view asks the terminal
// for, a click or a tap (and a wheel over a program that takes the mouse) as the mouse message the view sends, and
// the terminal's cells read once per drawn frame.

// termURL is the WebSocket URL of agent's pane on the page's own host (ws, or wss under https).
export function termURL(loc: { protocol: string; host: string }, project: string, agent: string): string {
  const scheme = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${loc.host}/api/v1/agent/term?project=${encodeURIComponent(project)}&agent=${encodeURIComponent(agent)}`;
}

// TermScreen is what the view's messages act on: the terminal emulator.
export interface TermScreen {
  write(data: string | Uint8Array): void;
  resize(cols: number, rows: number): void;
}

// Msg is a text message of the server: paint before bytes that redraw the screen (repaint) or come with a new size
// (0: unchanged), end when the stream ended or the socket was refused (its code, none for a stream's end, and its
// error), error when a typed write was refused, fit when the view's Fit changed (can: the terminal can size the pane
// alone; note: the toggle's line; on: this view's Fit; cols and rows: the size the pane is held at; error: why the Fit
// ended or was refused), scroll where the pane's view is in the terminal (back: rows above the bottom) or why a scroll
// was refused (error), mouse which mouse reports the pane's program takes (on: presses and releases; motion: moves with
// a button held too) or why a mouse message was refused (error).
export interface Msg {
  type: "paint" | "end" | "error" | "fit" | "scroll" | "mouse";
  repaint?: boolean;
  cols?: number;
  rows?: number;
  code?: string;
  error?: string;
  can?: boolean;
  on?: boolean;
  note?: string;
  back?: number;
  motion?: boolean;
}

// apply is one server message on screen: a binary one is the pane's bytes, written, then eraseSaved (what they
// scrolled off the screen erased: the view keeps no history); a paint resizes the screen to a new size, then for a
// repaint writes fullReset, which clears whatever the resize moved; every text message comes back for the view (a
// repaint is a stream's first paint after a connect; end, error, fit and scroll it says).
export function apply(screen: TermScreen, data: ArrayBuffer | string): Msg | null {
  if (typeof data !== "string") {
    screen.write(new Uint8Array(data));
    screen.write(eraseSaved);
    return null;
  }
  let m: Msg;
  try {
    m = JSON.parse(data) as Msg;
  } catch {
    return null;
  }
  if (m.type === "paint") {
    if (m.cols && m.rows) screen.resize(m.cols, m.rows);
    if (m.repaint) screen.write(fullReset);
  }
  return m;
}

// fullReset is how the view resets its terminal for a repaint, written into it: RIS (the screen, its modes and style)
// and the scrollback erased (the view keeps none: scrollback). Never ghostty-web's reset(): it frees its wasm terminal and makes a new one, and
// ghostty-web 0.4's wasm reuses the freed memory badly: a new terminal resized moves rows of the freed one's text into
// its scrollback (a screen of old text, broken where the width changed), and one filled after a big one was freed
// writes out of bounds. One terminal for the view's life has neither.
export const fullReset = "\x1bc\x1b[3J";

// scrollback is the terminal's scrollback option, the least ghostty takes: the view keeps no history of its own (the
// terminal owns scrolling: a wheel or a drag scrolls the pane there, Scroller), and shows the pane's stream alone.
// ghostty's limit is bytes, and 0 is no limit at all; 1 holds about a page, which apply erases after each write
// (eraseSaved).
export const scrollback = 1;

// eraseSaved erases what scrolled off the screen (ED 3), written after each of the pane's bytes.
export const eraseSaved = "\x1b[3J";

// waitsForRow is whether an end message's code waits for the agent's row to change before the view connects again:
// no such agent (no_agent) stays so until the row says otherwise; any other end (the stream ended, the pane unreadable)
// connects again after a pause.
export function waitsForRow(code?: string): boolean {
  return code === "no_agent";
}

// Row is what the view reads of the agent's row: its status and whether obor web may type to it (can.answer: every
// class has it while web.control is on, so it is off exactly when web.control is off).
export interface Row {
  status?: string;
  can: { answer: boolean };
}

// closedLine is the line the view shows in the terminal's place, with no socket opened, when the row says there is
// nothing to connect to: a stopped agent has no pane. "" when the view connects (no row read yet included, and
// web.control off: the view streams the pane read-only).
export function closedLine(row: Row | null | undefined, agent: string): string {
  if (!row) return "";
  if (row.status === "stopped") return `${agent} is stopped: its terminal opens when it starts.`;
  return "";
}

// viewOnly is whether the row lets obor web write nothing into its agent (web.control off): the terminal view streams
// the pane and shows viewOnlyLine in its bar, with the key bar and Fit off.
export function viewOnly(row: Row | null | undefined): boolean {
  return !!row && !row.can.answer && row.status !== "stopped";
}

// viewOnlyLine is the bar's line on a view-only terminal: what is typed or clicked there reaches no pane.
export const viewOnlyLine = "web.control is off: view only";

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

// fitSize is how many cells of cellW×cellH fit a box of boxW×boxH pixels (fractional, as laid out), the scrollbar's
// width left free: whole cells only, so the rows never take more than boxH; at least 2 columns and 1 row; null while
// the cell or the box has no size (nothing laid out yet).
export function fitSize(boxW: number, boxH: number, cellW: number, cellH: number): Size | null {
  if (cellW <= 0 || cellH <= 0 || boxW <= 0 || boxH <= 0) return null;
  return { cols: Math.max(2, Math.floor((boxW - fitScrollbar) / cellW)), rows: Math.max(1, Math.floor(boxH / cellH)) };
}

// Laid is an element's size as laid out, in pixels: its border box (getBoundingClientRect's, fractional; a scrollbar
// showing in it changes nothing) and what its padding and border take across (x: left and right) and down (y: top and
// bottom).
export interface Laid {
  w: number;
  h: number;
  x: number;
  y: number;
}

// fitArea is the room Fit sizes the pane to, in pixels: inside the padding and border of the box's width and the
// view's height with no dock, whatever dock is up now; a phone's keyboard keeps the room it takes (the console is the
// screen above it). A dock beside the box gives its width back (region: the box and the dock together), a dock under
// it its height, and a key bar the open dock hides takes its row back from the height. The box then scrolls to the
// cursor's row, and wide the rows under the dock's column scroll sideways.
export function fitArea(a: { box: Laid; region: Laid; dock: "beside" | "under" | null; keybar: number }): { w: number; h: number } {
  const across = a.dock === "beside" ? a.region : a.box;
  const down = a.dock === "under" ? a.region : a.box;
  return { w: across.w - across.x, h: down.h - down.y - a.keybar };
}

// Fitter is the view's Fit: on, it sends the size measure gives ({"type":"fit","cols":n,"rows":n}) and sends it again
// when refit finds the room holds another size (a rotation, a window resize); off, it sends {"type":"unfit"}. want is
// the owner's choice, starting as the view's default, kept across a lost connection (dropped: the connection's Fit
// ended with it, nothing is sent) so resume fits after a connection's first paint; ended is the Fit ended elsewhere
// (the server said so: another view took it, or `obor fit off` released it), which ends the choice too.
export class Fitter {
  on = false;
  private sent = "";
  constructor(private send: (msg: string) => void, private measure: () => Size | null, public want = false) {}

  start(): void {
    this.want = true;
    this.on = true;
    this.sent = "";
    this.refit();
  }

  stop(): void {
    this.want = false;
    if (!this.on) return;
    this.dropped();
    this.send(JSON.stringify({ type: "unfit" }));
  }

  ended(): void {
    this.want = false;
    this.dropped();
  }

  dropped(): void {
    this.on = false;
    this.sent = "";
  }

  resume(): void {
    if (this.want && !this.on) this.start();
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

// ctrlV is the byte a terminal sends for Ctrl+V. isCtrlV is a keydown that is Ctrl+V alone (by its key's place, so on
// any layout): ghostty-web leaves it to the browser as a paste, which a Mac's browser never makes of Ctrl+V (⌘V is
// its paste), so the view sends the byte itself, as ghostty does; a program reads its own clipboard on it (Claude
// Code an image). Ctrl+Shift+V stays the browser's paste.
export const ctrlV = "\x16";
export function isCtrlV(e: { code: string; shiftKey: boolean; ctrlKey: boolean; altKey: boolean; metaKey: boolean }): boolean {
  return e.code === "KeyV" && e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey;
}

// softInput is the bytes a terminal sends for an edit a phone's soft keyboard makes in the terminal's input box (a
// beforeinput event's inputType and data), null for one the terminal takes another way. A soft keyboard sends no key
// event per letter (or one with keyCode 229, which the terminal skips): its text, Return and Backspace arrive as
// edits only. A key the terminal took as a keydown never makes an edit, and a composition's text the terminal takes at
// its end (compositionend), so neither is typed twice. The view takes every edit it types (the input box stays empty).
export function softInput(type: string, data: string | null): string | null {
  switch (type) {
    case "insertText":
      return data || null;
    case "insertLineBreak":
    case "insertParagraph":
      return "\r";
    case "deleteContentBackward":
      return "\x7f";
  }
  return null;
}

// Cell and Cells are what cacheCells reads of ghostty-web's wasm terminal (its public GhosttyTerminal API): the
// viewport's cells in one read, a row of them, its size, the render state's update, and what changes the cells.
export interface Cells<C extends object> {
  readonly cols: number;
  readonly rows: number;
  update(): unknown;
  getViewport(): C[];
  getLine(y: number): C[] | null;
  write(data: string | Uint8Array): void;
  resize(cols: number, rows: number): void;
}

// cacheCells makes term's row reads share one read of its viewport's cells until the task ends or the cells change (a
// write, a resize). ghostty-web's renderer reads each row it draws with getLine, which copies and parses the whole
// viewport every time: a repaint of n rows read n viewports, the cost of a phone's slow terminal. A row read is a copy
// of its cells, as getLine's is.
export function cacheCells<C extends object>(term: Cells<C>): void {
  let cells: C[] | null = null;
  const drop = () => {
    cells = null;
  };
  const write = term.write.bind(term);
  const resize = term.resize.bind(term);
  term.write = (data) => {
    drop();
    write(data);
  };
  term.resize = (cols, rows) => {
    drop();
    resize(cols, rows);
  };
  term.getLine = (y) => {
    if (y < 0 || y >= term.rows) return null;
    if (!cells) {
      term.update();
      cells = term.getViewport();
      queueMicrotask(drop);
    }
    const at = y * term.cols;
    return cells.slice(at, at + term.cols).map((c) => ({ ...c }));
  };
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

// keyBar is the touch screen's key bar, one row that scrolls sideways: the arrows, Tab, Enter, a new line (as
// Shift+Enter), Esc, the digits 1-9, Space and Ctrl-C.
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

// keysShown is the key bar's keys: while a phone's keyboard is open it has the digits and Space, so the bar drops them.
export function keysShown(keyboard: boolean): Key[] {
  return keyboard ? keyBar.filter((k) => !/^[1-9]$/.test(k.name) && k.name !== "Space") : keyBar;
}

// bufferRow is the buffer line (0: the top of the scrollback) shown at the viewport's row y: scrollback lines of
// scrollback, the viewport scrolled back viewportY lines (fractional while it scrolls).
export function bufferRow(y: number, scrollback: number, viewportY: number): number {
  return scrollback - Math.floor(viewportY) + y;
}

// rowText is a buffer line's text from its cells' code points, one UTF-16 unit per column so an index is a column: an
// empty or control cell is a space, a code point past the BMP a "?" (a URL is ASCII).
export function rowText(codes: number[]): string {
  return codes.map((c) => (c < 32 ? " " : c > 0xffff ? "?" : String.fromCharCode(c))).join("");
}

// linkPattern is a printed http or https URL (ghostty-web's own pattern, its other schemes left out); trailing
// punctuation is the sentence's, not the URL's.
const linkPattern = /https?:\/\/[\w\-.~:/?#@!$&*+,;=%]+/g;
const trailing = /[.,;!?)\]]+$/;

// urlAt is the printed http(s) URL of text that covers column col, null when none does.
export function urlAt(text: string, col: number): string | null {
  for (const m of text.matchAll(linkPattern)) {
    const url = m[0].replace(trailing, "");
    if (url.length > 8 && col >= m.index && col < m.index + url.length) return url;
  }
  return null;
}

// dragLines is a one-finger drag on the terminal as its scroll: the drag so far (acc px, carried between moves) and
// this move's dy px make whole rows of cellH px; lines is the scroll's rows (a finger moving down scrolls back:
// negative), acc what is left of a row.
export function dragLines(acc: number, dy: number, cellH: number): { lines: number; acc: number } {
  const total = acc + dy;
  const rows = Math.trunc(total / cellH);
  return { lines: rows === 0 ? 0 : -rows, acc: total - rows * cellH };
}

// boxScrolls is whether a drag of dy px (or a wheel of -dy) goes to the box's own scroll (the box is taller than it
// shows: under a dock or a phone's keyboard, or the pane is larger than the box) rather than to the terminal's scroll:
// while the box can still move that way.
export function boxScrolls(dy: number, box: { top: number; height: number; client: number }): boolean {
  return dy > 0 ? box.top > 0 : box.top + box.client < box.height - 1;
}

// touchPan is the terminal's touch-action: the browser pans a drag on it only the ways the box itself can still move
// (sideways always; up or down while the box can: boxScrolls), so a drag the view takes for the terminal's scroll is
// the view's from its first move, and the browser starts no pan of its own with nothing to scroll (Android Chrome's
// stretch of the box). A pinch stays the page's zoom. pan-up and pan-down are Chrome's: a browser without them drops
// the value and pans as before.
export function touchPan(box: { top: number; height: number; client: number }): string {
  const up = boxScrolls(1, box), down = boxScrolls(-1, box);
  const y = up && down ? " pan-y" : up ? " pan-up" : down ? " pan-down" : "";
  return `pan-x${y} pinch-zoom`;
}

// wheelLines is a wheel event as its scroll: the wheel so far (acc px, carried between events) and this event's deltaY
// in its deltaMode (0 pixels, 1 lines, 2 pages of rows) make whole rows of cellH px; lines is the scroll's rows (a
// wheel up scrolls back: negative), acc what is left of a row.
export function wheelLines(acc: number, deltaY: number, deltaMode: number, cellH: number, rows: number): { lines: number; acc: number } {
  const px = deltaMode === 1 ? deltaY * cellH : deltaMode === 2 ? deltaY * cellH * rows : deltaY;
  const total = acc + px;
  const n = Math.trunc(total / cellH);
  return { lines: n, acc: total - n * cellH };
}

// scrollFrame is what the view sends to scroll the pane lines rows in the terminal (a text message): back for lines
// < 0, toward the bottom for lines > 0. bottomFrame brings the pane back to the live screen.
export function scrollFrame(lines: number): string {
  return JSON.stringify({ type: "scroll", lines });
}
export const bottomFrame = JSON.stringify({ type: "bottom" });

// scrollEvery is the least time between two scroll messages (ms); flingSteps and flingDecay shape a fling: its most
// steps, and what each step leaves of the speed.
export const scrollEvery = 50, flingSteps = 10, flingDecay = 0.85;

// Scroller gathers a wheel's or a drag's rows and sends them as one scroll message at most every "every" ms (a wheel
// or a finger fires an event per frame, each a round trip to the terminal otherwise): the first rows go at once, the
// rest of the interval's at its end. While the socket has not sent what it holds (busy: a slow link), the rows wait in
// the one unsent step and go together once it has: a drag never queues more than one step. fling continues a drag
// released at speed with a few decaying steps; a touch (stopFling) or stop ends it. frame is the message of a step's
// rows (scrollFrame; the wheel over a program that takes the mouse: its wheelFrame).
export class Scroller {
  private rows = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private last = -Infinity;
  private flinger: ReturnType<typeof setTimeout> | undefined;
  constructor(
    private send: (msg: string) => void,
    private every = scrollEvery,
    private now = () => Date.now(),
    private busy = () => false,
    private frame: (lines: number) => string = scrollFrame,
  ) {}

  add(lines: number): void {
    if (!lines) return;
    this.rows += lines;
    if (this.timer !== undefined) return;
    const wait = this.last + this.every - this.now();
    if (wait <= 0) {
      this.flush();
      return;
    }
    this.timer = setTimeout(() => this.flush(), wait);
  }

  flush(): void {
    clearTimeout(this.timer);
    this.timer = undefined;
    if (!this.rows) return;
    if (this.busy()) {
      this.timer = setTimeout(() => this.flush(), this.every);
      return;
    }
    this.last = this.now();
    const n = this.rows;
    this.rows = 0;
    this.send(this.frame(n));
  }

  // fling continues the scroll at speed rows per ms (the finger's at its release, flingSpeed): a step every "every"
  // ms of the rows the speed covers in it, the speed cut by flingDecay after each, until a step would be under half a
  // row or after flingSteps steps
  fling(speed: number): void {
    this.stopFling();
    let v = speed, acc = 0, n = 0;
    const step = () => {
      this.flinger = undefined;
      if (n++ >= flingSteps || Math.abs(v * this.every) < 0.5) return;
      acc += v * this.every;
      const rows = Math.trunc(acc);
      acc -= rows;
      v *= flingDecay;
      this.add(rows);
      this.flinger = setTimeout(step, this.every);
    };
    step();
  }

  stopFling(): void {
    clearTimeout(this.flinger);
    this.flinger = undefined;
  }

  stop(): void {
    this.stopFling();
    clearTimeout(this.timer);
    this.timer = undefined;
    this.rows = 0;
  }
}

export const flingWindow = 100, flingMin = 0.3;

// flingSpeed is a drag's speed at the finger's release, in rows per ms toward the bottom (a finger moving down scrolls
// back: negative), from its moves (t ms, y px) of the last flingWindow ms before the release at lift: 0 (no fling)
// when they span under 16 ms, the finger rested before the release, or it moved slower than flingMin px per ms.
export function flingSpeed(moves: { t: number; y: number }[], lift: number, cellH: number): number {
  const recent = moves.filter((m) => lift - m.t <= flingWindow);
  const first = recent[0], last = recent.at(-1);
  if (!first || !last || last.t - first.t < 16 || lift - last.t > 50) return 0;
  const v = (last.y - first.y) / (last.t - first.t);
  return Math.abs(v) < flingMin ? 0 : -v / cellH;
}

// Cell is a cell of the terminal's screen, 1-based, as a terminal's mouse reports name it.
export type Cell = { col: number; row: number };

// mouseCell is the cell under a point px, py pixels from the screen's top left, in cells of cellW×cellH on a screen of
// cols×rows; a point past an edge is the edge's cell (a drag or a release outside the screen, as a terminal reports
// it).
export function mouseCell(px: number, py: number, cellW: number, cellH: number, cols: number, rows: number): Cell {
  const clamp = (v: number, n: number) => Math.min(n, Math.max(1, v));
  return { col: clamp(Math.floor(px / cellW) + 1, cols), row: clamp(Math.floor(py / cellH) + 1, rows) };
}

// mouseButton is a mouse event's button as a terminal reports it (0 left, 1 middle, 2 right), null for any other.
export function mouseButton(button: number): number | null {
  return button >= 0 && button <= 2 ? button : null;
}

// Mods are the modifiers a terminal's mouse report carries (Shift is the view's own: it keeps the view's selection).
export type Mods = { altKey: boolean; ctrlKey: boolean };

// modsOf is the modifiers of a mouse or wheel event, only those held (none: an empty object).
function modsOf(m?: Mods): { alt?: true; ctrl?: true } {
  return { ...(m?.altKey ? { alt: true } : {}), ...(m?.ctrlKey ? { ctrl: true } : {}) };
}

// mouseFrame is what the view sends for a mouse event on a cell with the modifiers held (a text message): obor web
// hands it to the pane's program where the program asked for mouse reports, and drops it elsewhere.
export function mouseFrame(button: number, action: "press" | "release" | "motion", at: Cell, mods?: Mods): string {
  return JSON.stringify({ type: "mouse", button, action, col: at.col, row: at.row, ...modsOf(mods) });
}

// wheelFrame is what the view sends for a wheel of lines rows (up: negative) over a cell, while the pane's program
// takes the mouse (a text message): obor web hands it the wheel's reports at that cell, as a terminal emulator does.
export function wheelFrame(lines: number, at: Cell, mods?: Mods): string {
  return JSON.stringify({ type: "mouse", action: "wheel", lines, col: at.col, row: at.row, ...modsOf(mods) });
}
