<script lang="ts">
  // The terminal view: the agent's pane in a real terminal emulator (ghostty's, compiled to wasm: ghostty-web), fed by
  // obor web's WebSocket of the pane (a first paint, then live bytes) at the pane's size, which Fit makes the visible
  // box's. The view keeps no history of its own (its terminal keeps no scrollback): the terminal owns scrolling. A
  // wheel, or a one-finger drag on a touch screen, on the terminal (where the box itself has nowhere left to move that
  // way) asks obor web to scroll the pane in the terminal (Scroller: the rows gathered, one message at most every
  // 50 ms and none while the socket still holds the last; a drag released at speed flings on a few decaying steps),
  // for every viewer of it, the herdr app too, and the stream shows the scrolled view; a full-screen program
  // that takes the wheel scrolls its own content. On a touch screen the browser pans the terminal only the ways the box
  // can still move (touchPan), so a drag the view takes is its own from its first move, and the box has no overscroll
  // effect (no stretch at its edge). While the terminal says the pane is scrolled back, "↓ Live" at the
  // box's foot brings it back to the live screen. Without Fit the pane keeps its own size: the box is the scroll area,
  // both ways, never scaled, and the page never scrolls.
  //
  // The bar: the connection ("Live", "Connecting…", "Reconnecting…" with the reason the server's end message gave),
  // the status line the page gives (status), Fit, Keys and Full screen. Full screen (full, which the page binds: it
  // hides all but the view; each browser keeps the choice, as Fit's) gives the view the whole screen, the browser's own
  // full screen too where the browser allows it, and refits once with Fit on; Exit full screen ends both. A lost connection connects again after a pause (1 s,
  // doubling to 10 s) with a fresh first paint, and at once when the page comes back after 5 s hidden (a phone's lock
  // drops the socket); no such agent (no_agent) waits for the agent's row to change instead. A row that says the agent
  // is stopped opens no socket: its line stands in the box's place. With web.control off the socket streams the pane
  // read-only: the bar says "web.control is off: view only", the key bar is off and Fit cannot be turned on (a Fit
  // already on still turns off, and Restore still releases another screen's). While not live a key typed or pressed
  // says "Not typed: reconnecting" and the key bar is disabled. The bar's red line (a refusal) clears on the next key
  // typed, or after 5 s.
  //
  // Fit (off until the owner turns it on; each browser keeps the choice) asks obor web to hold the pane at the size of
  // the room the view has with no dock (fitArea): a rotation, a window resize or a phone's keyboard opening or closing
  // (the window's resize where the keyboard resizes the page, Android's interactive-widget=resizes-content; the visual
  // viewport's where it does not, iOS) refits once it has settled, to the box above the keyboard, and so does a row above
  // or under the box changing its height, keyboard open or not; Fit measures the box as laid out, with its own line already above it; a dock does not (the
  // box scrolls to the cursor's row instead, and wide the rows under the dock's column scroll sideways). The owner's choice outlives a lost
  // connection: Fit comes back after the next first paint, unless another view took the Fit or `obor fit off`
  // released it meanwhile; a Fit ended elsewhere also turns this browser's choice off, so the next view does not fit
  // again. Its line says what else a Fit moves in the terminal's own window, or why this terminal cannot. A pane another screen's Fit holds shows that size with Restore, which releases that Fit.
  //
  // What is typed goes to the pane as the bytes a terminal sends, a paste as one bracketed paste (its newlines no
  // Enter), Shift+Enter as a new line in the agent's input (never a submit); the key bar (one row that scrolls
  // sideways, shown by default on a touch screen) has the keys a phone's keyboard lacks, the digits and Space only
  // while that keyboard is closed. A phone's keyboard shrinks the box to the screen above it with the cursor's row in
  // view, kept there as the cursor moves and on each key typed. The side that takes the keys is outlined. The keys go into the terminal's input box (ghostty-web's textarea),
  // which the view keeps on the cursor's cell, invisible, at 16 px (a smaller font makes iOS zoom the page in on
  // focus); a click or a tap focuses it. A soft keyboard types by edits in that box, with no key event per letter: the
  // view sends each edit as the bytes it stands for (softInput), before ghostty-web's host cancels it unread.
  //
  // The dock: the page's control for the agent (dock, its keys face while the agent waits at a dialog) goes beside the
  // box (an open dock on a view 1000 px or wider, a 380 px column) or under it. While an open dock is there the key
  // bar hides, and on a touch screen a tap on the terminal does not focus it (the keyboard would collapse the dock):
  // the dock's Type calls focus. A printed http(s) URL is a link: a click opens it in a new tab (its URL the title on
  // hover), a tap on a touch screen opens LinkSheet first. ghostty-web loads only when the view opens; its renderer
  // reads the terminal's cells once per drawn frame (cacheCells), not once per row.
  //
  // The mouse, as a terminal emulator hands it on: a press and its release (a tap: both, at the tapped cell) go to obor
  // web as mouse messages at the cell under the pointer with Alt and Ctrl as held, a drag's moves too while the pane's
  // program takes motion, and the wheel while it takes the mouse (at the pointer's cell, so the program's own selection
  // grows with its scroll);
  // obor web hands them to a program that asked for mouse reports and drops them elsewhere, and says which reports the
  // program takes (at the connect, after each click, and on its own when that changes). Each press goes with the mode
  // the view believed (its drag's moves and its release with the press's): one sent under the mode off is the view's own
  // selection (or a tap), which obor web hands to no program; it answers with the mode, and the next press goes by
  // it. While the program takes them a click is the program's: no selection of
  // the view's own, no link opened, no link sheet for a tap (the terminal's input box still takes the focus). Shift
  // keeps the view's own: a Shift+click or drag selects and sends nothing. A press whose release will not come (the
  // window loses the focus, a menu of the page's opens) ends with a release at its last cell.
  import { flushSync, onDestroy, onMount, tick, untrack, type Snippet } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import {
    apply, bufferRow, closedLine, ctrlV, cursorScroll, fitArea, fitSize, Fitter, framePaste, heldElsewhere, isCtrlV, isNewline,
    keysShown, newlineFrame, restoreFrame, rowText, termURL, urlAt, waitsForRow, dragLines, boxScrolls, scrollback, Scroller,
    wheelLines, bottomFrame, cacheCells, softInput, scrollEvery, flingSpeed, flingWindow, mouseButton, mouseCell, mouseFrame,
    viewOnly, viewOnlyLine, wheelFrame, touchPan,
  } from "../lib/term";
  import type { Cell, Cells, Laid, Row, Size } from "../lib/term";
  import type { EndCode } from "../client/types";
  import LinkSheet, { type Tapped } from "./LinkSheet.svelte";

  let { project, agent, row = undefined, status = "", dock = undefined, dockOpen = false, full = $bindable(false) }: {
    project: string;
    agent: string;
    row?: Row | null;
    status?: string;
    dock?: Snippet;
    dockOpen?: boolean;
    full?: boolean;
  } = $props();

  type Line = { length: number; getCell(x: number): { getCode(): number } | undefined };
  type Term = { write(d: string | Uint8Array): void; resize(c: number, r: number): void;
    open(el: HTMLElement): void; focus(): void; dispose(): void; onData(cb: (d: string) => void): unknown;
    attachCustomKeyEventHandler(h: (e: KeyboardEvent) => boolean): void; cols?: number; rows?: number;
    onCursorMove?: (cb: () => void) => unknown; getViewportY?(): number; hasSelection?(): boolean;
    renderer?: { getMetrics(): { width: number; height: number } }; textarea?: HTMLTextAreaElement;
    wasmTerm?: Cells<object>;
    buffer?: { active: { cursorX?: number; cursorY: number; length?: number; getLine?(y: number): Line | undefined } } };

  const besideAt = 1000; // an open dock goes beside the box from this view width
  const hiddenLong = 5000; // back after this long hidden: connect again at once
  const noteFor = 5000; // the bar's red line clears after this long (or on the next key typed)

  let root: HTMLDivElement;
  let region: HTMLDivElement;
  let host: HTMLDivElement;
  let box: HTMLDivElement;
  let dockEl = $state<HTMLDivElement | null>(null);
  let keysEl = $state<HTMLDivElement | null>(null);
  let phase = $state<"loading" | "connecting" | "live" | "lost" | "waiting" | "closed">("loading");
  let reason = $state("");
  let note = $state("");
  const touch = new MediaQuery("pointer: coarse");
  // svelte-ignore state_referenced_locally (the key bar starts shown on a touch screen; the toggle owns it after)
  let keys = $state(touch.current);
  let fit = $state(false);
  let fitCan = $state(false);
  let fitNote = $state("");
  let held = $state<Size | null>(null);
  let wide = $state(false);
  let focused = $state(false);
  let scrolled = $state(false);
  // the terminal's touch-action (touchPan): kept as the box scrolls or it or the terminal resizes
  let pan = $state(touchPan({ top: 0, height: 0, client: 0 }));
  const panNow = () => (pan = touchPan({ top: box.scrollTop, height: box.scrollHeight, client: box.clientHeight }));
  let tapped = $state<Tapped | null>(null);
  // which mouse reports the pane's program takes, as obor web last said (at the connect, after each mouse message, and
  // on its own when that changes); the press a release or a drag belongs to, with the mode it went under
  let mouseOn = false;
  let mouseMotion = false;
  let pressed: (Cell & { button: number; on: boolean }) | null = null;
  let touchedAt = 0;
  let keybarH = 0;
  let term: Term | null = null;
  let input: HTMLTextAreaElement | null = null;
  let ws: WebSocket | null = null;
  let fresh = false;
  let endCode: EndCode | undefined;
  let gone = false;
  let wait = 1000;
  let hiddenAt = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let noteTimer: ReturnType<typeof setTimeout> | undefined;
  let refitTimer: ReturnType<typeof setTimeout> | undefined;
  let watch: ResizeObserver | null = null;
  const encode = new TextEncoder();

  const closed = $derived(closedLine(row, agent));
  const noWrite = $derived(viewOnly(row));
  const rowKey = $derived(row ? `${row.status}|${row.can.answer}` : "");
  const dockSide = $derived<"beside" | "under" | null>(dock ? (dockOpen && wide ? "beside" : "under") : null);
  const keyboard = $derived(touch.current && focused);
  const keyRow = $derived(keysShown(keyboard));
  const keyBarShown = $derived(keys && !(dock && dockOpen));

  // focus puts the keys in the terminal's input box: the dock's Type (on a touch screen a tap on the terminal does not,
  // while the dock is open). Never ghostty-web's own focus: it focuses the box's host, where a soft keyboard's edits are
  // cancelled.
  export function focus() {
    if (input) input.focus();
    else term?.focus();
  }

  // placeInput keeps the terminal's input box on the cursor's cell (a phone keeps the focused box in view: the keyboard
  // opens with the cursor's row on screen), the size of a cell; a style already in place is not written again
  function placeInput() {
    const m = term?.renderer?.getMetrics();
    const b = term?.buffer?.active;
    if (!input || !m || !b) return;
    const at: Record<string, string> = { position: "absolute", left: `${(b.cursorX ?? 0) * m.width}px`,
      top: `${b.cursorY * m.height}px`, width: `${m.width}px`, height: `${m.height}px` };
    for (const [k, v] of Object.entries(at)) if (input.style.getPropertyValue(k) !== v) input.style.setProperty(k, v);
  }

  // typed sends a soft keyboard's edit in the input box as its bytes (softInput), taken on the way down: ghostty-web's
  // host cancels every edit, so a keyboard with no key event per letter would type nothing
  function typed(e: Event) {
    const d = softInput((e as InputEvent).inputType, (e as InputEvent).data);
    if (d === null) return;
    e.preventDefault();
    send(d);
  }

  // say puts text on the bar's red line ("": none) until the next key typed, or noteFor
  function say(text: string) {
    clearTimeout(noteTimer);
    note = text;
    if (text) noteTimer = setTimeout(() => (note = ""), noteFor);
  }

  // send types data into the pane, while the connection is open: typed bytes go as a binary message, the cursor's row
  // brought into the box (a phone's keyboard open: the row typed on stays on screen); a key typed clears the bar's line
  function send(data: string) {
    say("");
    if (ws?.readyState === WebSocket.OPEN) ws.send(encode.encode(data));
    else say("Not typed: reconnecting.");
    keepCursor();
  }

  // control sends a control message (a text message: Fit, a new line), while the connection is open; a new line is a
  // key typed, so it clears the bar's line
  function control(msg: string) {
    if (msg === newlineFrame) say("");
    if (ws?.readyState === WebSocket.OPEN) ws.send(msg);
    else if (msg === newlineFrame) say("Not typed: reconnecting.");
  }

  // measure is the size in cells that fits the room the view has with no dock, above a phone's keyboard (fitArea), from
  // the box as laid out: the scrollbars the pane's size shows now take none of it, and a fractional height is not
  // rounded up
  function measure() {
    const m = term?.renderer?.getMetrics();
    if (!m) return null;
    const a = fitArea({ box: laid(box), region: laid(region), dock: dockSide, keybar: keys && !keyBarShown ? keybarH : 0 });
    return fitSize(a.w, a.h, m.width, m.height);
  }

  // laid is el's border box and what its padding and border take (Laid)
  function laid(el: HTMLElement): Laid {
    const r = el.getBoundingClientRect();
    const s = getComputedStyle(el);
    const px = (...sides: string[]) => sides.reduce((n, p) => n + (parseFloat(s.getPropertyValue(p)) || 0), 0);
    return {
      w: r.width, h: r.height,
      x: px("padding-left", "padding-right", "border-left-width", "border-right-width"),
      y: px("padding-top", "padding-bottom", "border-top-width", "border-bottom-width"),
    };
  }

  // fitNow turns this view's Fit on through on (start, or resume after a first paint) with its row in the bar (the
  // toggle pressed, Fit's line) already on the page, so the room measured is the box under that row and the first size
  // sent is the one that fits
  function fitNow(on: () => void) {
    fit = true;
    flushSync();
    on();
    fit = fitter.on;
  }

  // fitKey keeps the owner's Fit in this browser: "on" once the owner turned it on, "off" once turned off again; Fit
  // is off in a browser that never turned it on (a pane is never resized without the owner's toggle)
  const fitKey = "obor.term.fit";
  function fitSaved(): boolean {
    try {
      return localStorage.getItem(fitKey) === "on";
    } catch {
      return false;
    }
  }
  function fitSave(on: boolean) {
    try {
      localStorage.setItem(fitKey, on ? "on" : "off");
    } catch {
      // no storage: the choice lasts this view
    }
  }

  const fitter = new Fitter(control, measure, fitSaved());

  // the wheel's and the drag's rows go to the terminal as scroll messages (Scroller), held while the socket has not
  // sent the last (a slow link)
  const scroller = new Scroller(control, scrollEvery, () => Date.now(), () => (ws?.bufferedAmount ?? 0) > 0);

  // keepCursor scrolls the box to the cursor's row while the terminal has focus or a dock is there (a phone's keyboard
  // or the dock took the room below)
  function keepCursor() {
    const m = term?.renderer?.getMetrics();
    const y = term?.buffer?.active.cursorY;
    if (!m || y === undefined || !(dock || host.contains(document.activeElement))) return;
    box.scrollTop = cursorScroll(box.scrollTop, box.clientHeight, y * m.height, m.height);
  }

  function toggleFit() {
    if (fitter.on) fitter.stop();
    else fitNow(() => fitter.start());
    fit = fitter.on;
    fitSave(fitter.want);
  }

  // fullKey keeps the owner's Full screen in this browser, as fitKey keeps Fit: "on" once turned on, "off" once off
  const fullKey = "obor.term.full";
  function fullSaved(): boolean {
    try {
      return localStorage.getItem(fullKey) === "on";
    } catch {
      return false;
    }
  }
  function fullSave(on: boolean) {
    try {
      localStorage.setItem(fullKey, on ? "on" : "off");
    } catch {
      // no storage: the choice lasts this view
    }
  }

  // toggleFull turns the view's full screen on or off (the page hides all but the view: full), the browser's own full
  // screen with it where the browser allows it (Android Chrome then hides its URL bar; the press is the gesture it
  // asks for), and refits once to the new box while Fit is on
  async function toggleFull() {
    full = !full;
    fullSave(full);
    const doc = document as Document & { fullscreenElement?: Element | null };
    if (full) void Promise.resolve(document.documentElement.requestFullscreen?.()).catch(() => {});
    else if (doc.fullscreenElement) void Promise.resolve(document.exitFullscreen?.()).catch(() => {});
    await tick();
    requestAnimationFrame(() => fitter.refit());
  }

  // drop ends the connection without connecting again (the row closed the view, or the page reconnects at once): its
  // Fit ended with it, the owner's choice kept
  function drop() {
    clearTimeout(timer);
    const sock = ws;
    ws = null;
    sock?.close();
    fitter.dropped();
    scroller.stop();
    wheeler.stop();
    fit = false;
    held = null;
    scrolled = false;
    mouseOff();
  }

  function connect() {
    if (gone || !term) return;
    if (closed) {
      phase = "closed";
      return;
    }
    phase = "connecting";
    endCode = undefined;
    let opened = false;
    let ended = false;
    // svelte-ignore state_referenced_locally (the view is keyed by its project and agent)
    const sock = new WebSocket(termURL(location, project, agent));
    sock.binaryType = "arraybuffer";
    ws = sock;
    fresh = true;
    sock.onopen = () => {
      opened = true;
      phase = "live";
      reason = "";
      say("");
    };
    sock.onmessage = (e: MessageEvent) => {
      if (!term || ws !== sock) return;
      const m = apply(term, e.data as ArrayBuffer | string);
      if (!m) {
        placeInput();
        return;
      }
      if (m.type === "paint" && m.repaint && fresh) {
        // the connection's first paint: the Fit the owner left on comes back, unless another view holds the pane or
        // this view may not write (web.control off: Fit resizes the pane)
        fresh = false;
        wait = 1000;
        if (fitCan && !held && !noWrite && fitter.want) fitNow(() => fitter.resume());
        fit = fitter.on;
      }
      if (m.type === "end") {
        ended = true;
        endCode = m.code;
        reason = m.error || "the stream ended";
      }
      // obor web's line says whether it was typed: "not typed" only for a refusal before sending
      if (m.type === "error") say((m.error || "Typing failed") + ".");
      if (m.type === "fit") {
        fitCan = !!m.can;
        fitNote = m.note || "";
        const h = heldElsewhere(m);
        // ended elsewhere: this view's Fit was on, or the owner's choice finds another view holding the pane; this
        // browser's choice ends with it
        if (!m.on && (fitter.on || (fitter.want && h))) {
          fitter.ended();
          fitSave(false);
        }
        fit = fitter.on;
        held = h;
        if (m.error) say("Fit: " + m.error);
      }
      // where the pane's view is in the terminal, or why a scroll was refused
      if (m.type === "scroll") {
        if (m.error) say("Scroll: " + m.error);
        else scrolled = (m.back ?? 0) > 0;
      }
      // which mouse reports the pane's program takes, or why a mouse message was refused
      if (m.type === "mouse") {
        if (m.error) say("Mouse: " + m.error);
        else {
          mouseOn = !!m.on;
          mouseMotion = !!m.motion;
        }
      }
    };
    sock.onclose = () => {
      if (gone || ws !== sock) return;
      ws = null;
      fitter.dropped(); // obor web gave the pane its size back when the connection dropped
      scroller.stop();
    wheeler.stop();
      fit = false;
      held = null;
      scrolled = false;
      mouseOff();
      if (!opened && !ended) reason = "obor web did not answer";
      if (waitsForRow(endCode)) {
        phase = "waiting";
        return;
      }
      phase = "lost";
      timer = setTimeout(connect, wait);
      wait = Math.min(wait * 2, 10000);
    };
  }

  // the row closes the view (stopped, web.control off) or opens it again; a view waiting on the row connects when the
  // row changes
  $effect(() => {
    void rowKey;
    const shut = closed;
    untrack(() => {
      if (!term) return;
      if (shut) {
        drop();
        phase = "closed";
      } else if (phase === "closed" || phase === "waiting") {
        connect();
      }
    });
  });

  // back after 5 s hidden: the socket may be dead with no close (a phone asleep), so connect again at once
  function visibility() {
    if (document.hidden) {
      hiddenAt = Date.now();
      return;
    }
    if (!hiddenAt || Date.now() - hiddenAt < hiddenLong) return;
    hiddenAt = 0;
    if (phase === "live" || phase === "connecting" || phase === "lost") {
      drop();
      wait = 1000;
      connect();
    }
  }

  // linkAt is the printed URL under a point of the screen (client coordinates), null when none is
  function linkAt(x: number, y: number): string | null {
    const m = term?.renderer?.getMetrics();
    const buf = term?.buffer?.active;
    const canvas = host.querySelector("canvas");
    if (!term || !m || !buf?.getLine || buf.length === undefined || !canvas) return null;
    const r = canvas.getBoundingClientRect();
    const col = Math.floor((x - r.left) / m.width);
    const vy = Math.floor((y - r.top) / m.height);
    if (col < 0 || vy < 0) return null;
    const line = buf.getLine(bufferRow(vy, buf.length - (term.rows ?? 0), term.getViewportY?.() ?? 0));
    if (!line) return null;
    const codes: number[] = [];
    for (let i = 0; i < line.length; i++) codes.push(line.getCell(i)?.getCode() ?? 0);
    return urlAt(rowText(codes), col);
  }

  // a touch on the terminal: a one-finger drag scrolls (the box's own scroll while it can move that way, sideways
  // too; else the pane in the terminal, row by row: Scroller, flung on at the release's speed: flingSpeed) and never
  // focuses; a touch stops a fling; a tap on a link opens LinkSheet (no focus); with an
  // open dock a tap does nothing (no keyboard); any other tap is the terminal's own (it focuses)
  type Drag = { x: number; y: number; lastY: number; acc: number; mode: "" | "box" | "term"; moves: { t: number; y: number }[] };
  let touchAt: Drag | null = null;
  function touchstart(e: TouchEvent) {
    scroller.stopFling();
    const t = e.touches[0];
    touchAt = e.touches.length === 1 && t ? { x: t.clientX, y: t.clientY, lastY: t.clientY, acc: 0, mode: "", moves: [] } : null;
  }
  function touchmove(e: TouchEvent) {
    const t = e.touches[0];
    if (!touchAt || !t || e.touches.length !== 1) return;
    const dx = t.clientX - touchAt.x, dy = t.clientY - touchAt.y;
    if (!touchAt.mode) {
      if (Math.abs(dx) < 4 && Math.abs(dy) < 4) return;
      const b = { top: box.scrollTop, height: box.scrollHeight, client: box.clientHeight };
      touchAt.mode = Math.abs(dx) > Math.abs(dy) || boxScrolls(dy, b) ? "box" : "term";
    }
    if (touchAt.mode !== "term") return;
    e.preventDefault();
    const m = term?.renderer?.getMetrics();
    if (!m) return;
    const r = dragLines(touchAt.acc, t.clientY - touchAt.lastY, m.height);
    touchAt.acc = r.acc;
    touchAt.lastY = t.clientY;
    const now = Date.now();
    touchAt.moves.push({ t: now, y: t.clientY });
    while (touchAt.moves.length > 1 && now - touchAt.moves[0].t > flingWindow) touchAt.moves.shift();
    scroller.add(r.lines);
  }

  // a wheel on the terminal scrolls the pane in the terminal (Scroller); while the pane's program takes the mouse it
  // is the program's wheel instead, at the cell under the pointer with the modifiers held (wheeler: a terminal
  // emulator's wheel reports, so a selection the program draws follows it); sideways, a pinch (Ctrl with no program
  // taking the mouse), or while the box can still move that way, it is the box's own scroll. ghostty's own handler
  // never sees it (it would scroll its empty scrollback, or send the wheel as typed bytes): taken on the box, before
  // the terminal's element
  let wheelAcc = 0;
  let wheelAt: Cell = { col: 1, row: 1 };
  let wheelMods = { altKey: false, ctrlKey: false };
  const wheeler = new Scroller(control, scrollEvery, () => Date.now(), () => (ws?.bufferedAmount ?? 0) > 0,
    (n) => wheelFrame(n, wheelAt, mouseOn, wheelMods));
  function wheel(e: WheelEvent) {
    e.stopPropagation();
    const m = term?.renderer?.getMetrics();
    if (!m || (e.ctrlKey && !mouseOn) || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    if (boxScrolls(-e.deltaY, { top: box.scrollTop, height: box.scrollHeight, client: box.clientHeight })) return;
    e.preventDefault();
    scroller.stopFling();
    const r = wheelLines(wheelAcc, e.deltaY, e.deltaMode, m.height, term?.rows ?? 24);
    wheelAcc = r.acc;
    const at = mouseOn ? cellAt(e.clientX, e.clientY, true) : null;
    if (!at) {
      scroller.add(r.lines);
      return;
    }
    wheelAt = at;
    wheelMods = { altKey: e.altKey, ctrlKey: e.ctrlKey };
    wheeler.add(r.lines);
  }
  function touchend(e: TouchEvent) {
    const t = e.changedTouches[0];
    const dragged = touchAt?.mode !== "";
    const tap = touchAt && t && !dragged && Math.abs(t.clientX - touchAt.x) < 10 && Math.abs(t.clientY - touchAt.y) < 10;
    const cellH = term?.renderer?.getMetrics()?.height;
    if (touchAt?.mode === "term" && cellH) {
      const v = flingSpeed(touchAt.moves, Date.now(), cellH);
      if (v) scroller.fling(v);
    }
    touchAt = null;
    if (dragged || !tap || !t) {
      e.stopPropagation(); // a drag scrolled: the terminal's handler would focus it (and open the keyboard)
      return;
    }
    touchedAt = Date.now();
    // a tap is a press and its release at the tapped cell; a link's tap opens the link sheet while the program takes no
    // mouse reports
    const url = mouseOn ? null : linkAt(t.clientX, t.clientY);
    const at = url ? null : cellAt(t.clientX, t.clientY, false);
    if (at) {
      control(mouseFrame(0, "press", at, mouseOn));
      control(mouseFrame(0, "release", at, mouseOn));
    }
    if (url || (dock && dockOpen)) {
      e.preventDefault();
      e.stopPropagation();
    }
    if (url) tapped = { text: url, href: url, terminal: false };
  }

  // cellAt is the cell under a point of the screen (client coordinates); off the screen null, or with edge the edge's
  // cell (a drag or a release outside it)
  function cellAt(x: number, y: number, edge: boolean): Cell | null {
    const m = term?.renderer?.getMetrics();
    const canvas = host.querySelector("canvas");
    if (!term || !m || !canvas) return null;
    const r = canvas.getBoundingClientRect();
    const cols = term.cols ?? 80, rows = term.rows ?? 24;
    const px = x - r.left, py = y - r.top;
    if (!edge && (px < 0 || py < 0 || px >= cols * m.width || py >= rows * m.height)) return null;
    return mouseCell(px, py, m.width, m.height, cols, rows);
  }

  // a press with a mouse on the screen goes to obor web at its cell, its moves (while the program takes motion) and
  // its release after it; while the program takes the mouse the press is the program's alone (no selection of the
  // view's own, the input box focused), taken before the terminal's own handler. Shift keeps the view's selection, and
  // a touch's own mouse events (after a tap, which sent its click) are no press.
  function mousedown(e: MouseEvent) {
    const button = mouseButton(e.button);
    if (e.shiftKey || button === null || pressed || ws?.readyState !== WebSocket.OPEN) return;
    if (Date.now() - touchedAt < 800) return;
    const at = cellAt(e.clientX, e.clientY, false);
    if (!at) return;
    pressed = { button, ...at, on: mouseOn };
    control(mouseFrame(button, "press", at, mouseOn, e));
    document.addEventListener("mousemove", mousemove, true);
    document.addEventListener("mouseup", mouseup, true);
    if (!mouseOn) return;
    e.preventDefault();
    e.stopPropagation();
    if (!(touch.current && dock && dockOpen)) focus();
  }
  function mousemove(e: MouseEvent) {
    if (!pressed || !mouseMotion) return;
    const at = cellAt(e.clientX, e.clientY, true);
    if (!at || (at.col === pressed.col && at.row === pressed.row)) return;
    pressed = { ...pressed, ...at };
    control(mouseFrame(pressed.button, "motion", at, pressed.on, e));
  }
  function mouseup(e: MouseEvent) {
    if (!pressed || mouseButton(e.button) !== pressed.button) return;
    const at = cellAt(e.clientX, e.clientY, true) ?? pressed;
    control(mouseFrame(pressed.button, "release", at, pressed.on, e));
    mouseOff(true);
  }
  // endPress ends a press whose release will not come (the window lost the focus, or a menu of the page's opened and
  // takes the release): its release goes at the press's last cell, so later presses are not blocked
  function endPress() {
    if (!pressed) return;
    control(mouseFrame(pressed.button, "release", pressed, pressed.on));
    mouseOff(true);
  }
  // mouseOff ends a press (its listeners gone); keep: the mode obor web said stays (a connection's end drops it too)
  function mouseOff(keep = false) {
    pressed = null;
    document.removeEventListener("mousemove", mousemove, true);
    document.removeEventListener("mouseup", mouseup, true);
    if (keep) return;
    mouseOn = false;
    mouseMotion = false;
  }
  // a right click the program takes opens no menu of the page's; a menu the page opens ends the press (endPress)
  function contextmenu(e: MouseEvent) {
    if (!mouseOn || e.shiftKey) {
      endPress();
      return;
    }
    e.preventDefault();
    e.stopPropagation();
  }

  // a click with a mouse on a link opens it in a new tab (with Ctrl or ⌘ ghostty opens it itself; not after a drag
  // that selected, nor while the program takes the mouse: the click was its)
  function click(e: MouseEvent) {
    if (e.ctrlKey || e.metaKey || term?.hasSelection?.()) return;
    const url = mouseOn && !e.shiftKey ? null : linkAt(e.clientX, e.clientY);
    if (url) {
      window.open(url, "_blank", "noopener,noreferrer");
      return;
    }
    if (!(touch.current && dock && dockOpen)) focus();
  }

  let hoverAt = 0;
  function hover(e: MouseEvent) {
    if (Date.now() - hoverAt < 100) return;
    hoverAt = Date.now();
    const url = linkAt(e.clientX, e.clientY);
    if (url) host.title = url;
    else host.removeAttribute("title");
  }

  // ↓ Live: the pane back to the live screen in the terminal (the terminal's next scroll message hides it)
  function live() {
    control(bottomFrame);
  }

  onMount(async () => {
    full = fullSaved();
    // the box resizing (a phone's keyboard, the dock) keeps the cursor's row in view; the window or the visual viewport
    // resizing (a rotation, a desktop window, a phone's keyboard) refits, once it has settled, and so does the box's own
    // size changing (a row above or under it: Fit's line, a strip, the slot's Resume), a phone's keyboard open or not:
    // one settled refit, so a keyboard's animation and the viewport's resize send one Fit, and a size Fit already sent
    // sends nothing (Fitter); a dock leaves the room Fit measures as it was (fitArea), so it refits nothing
    watch = new ResizeObserver((entries) => {
      panNow();
      if (entries.length && entries.every((e) => e.target === host)) return; // the terminal's own size: its touch-action only
      for (const e of entries) if (e.target === root) wide = root.clientWidth >= besideAt;
      keepCursor();
      resized();
    });
    watch.observe(box);
    watch.observe(host);
    watch.observe(root);
    wide = root.clientWidth >= besideAt;
    window.addEventListener("resize", resized);
    window.addEventListener("blur", endPress);
    window.visualViewport?.addEventListener("resize", resized);
    document.addEventListener("visibilitychange", visibility);
    try {
      const g = await import("ghostty-web");
      await g.init();
      if (gone) return;
      const css = getComputedStyle(document.documentElement);
      const tok = (n: string) => css.getPropertyValue(n).trim() || undefined;
      const t = new g.Terminal({ cols: 80, rows: 24, fontSize: 13, fontFamily: tok("--mono"), scrollback,
        theme: { background: tok("--sunk"), foreground: tok("--fg"), cursor: tok("--accent") } }) as unknown as Term;
      // on a touch screen the terminal opens without the focus ghostty-web gives it (no keyboard opens for it, and the
      // page reads a focused box as an open keyboard): a tap focuses it
      const own = t.focus;
      if (touch.current) t.focus = () => {};
      t.open(host);
      t.focus = own;
      if (t.wasmTerm) cacheCells(t.wasmTerm);
      // the input box: invisible, taps go through it to the terminal, 16 px (no zoom on a phone's focus)
      input = t.textarea ?? null;
      if (input) Object.assign(input.style, { fontSize: "16px", clipPath: "none", opacity: "0", color: "transparent",
        background: "transparent", caretColor: "transparent", pointerEvents: "none" });
      t.onData(send);
      t.onCursorMove?.(() => {
        placeInput();
        if (dock || keyboard) keepCursor();
      });
      host.addEventListener("beforeinput", typed, true);
      // a composition's text is typed at its end (ghostty-web's own handler); the box is emptied after, so a phone's
      // keyboard has no text there to compose again or replace (and type twice)
      host.addEventListener("compositionend", () => setTimeout(() => {
        if (input) input.value = "";
      }));
      // Shift+Enter goes as a new line (newlineFrame), taken before ghostty's own handler, which sends it as Enter;
      // Ctrl+V as its byte (isCtrlV), which ghostty's handler leaves to the browser
      t.attachCustomKeyEventHandler((e) => {
        if (e.type === "keydown" && isCtrlV(e)) {
          send(ctrlV);
          return true;
        }
        if (!isNewline(e)) return false;
        control(newlineFrame);
        return true;
      });
      // a paste goes framed (framePaste), taken before ghostty's own handler, which frames only in the mode the stream
      // does not carry
      host.addEventListener("paste", (e: ClipboardEvent) => {
        e.preventDefault();
        e.stopImmediatePropagation();
        const text = e.clipboardData?.getData("text/plain") ?? "";
        if (text) send(framePaste(text));
      }, true);
      // taken before the terminal's own touch handler, which focuses on every tap
      host.addEventListener("touchstart", touchstart, { capture: true, passive: true });
      host.addEventListener("touchmove", touchmove, { capture: true, passive: false });
      host.addEventListener("touchend", touchend, { capture: true });
      box.addEventListener("wheel", wheel, { capture: true, passive: false });
      host.addEventListener("mousedown", mousedown, true);
      host.addEventListener("contextmenu", contextmenu, true);
      term = t;
      placeInput();
      connect();
    } catch (err) {
      phase = "lost";
      reason = "the terminal did not load: " + (err instanceof Error ? err.message : String(err));
    }
  });

  function resized() {
    clearTimeout(refitTimer);
    refitTimer = setTimeout(() => fitter.refit(), 150);
  }

  // the key bar's height, kept while it shows: the room Fit gives back when the open dock hides it
  $effect(() => {
    if (keysEl) keybarH = keysEl.offsetHeight + 6;
  });

  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
    clearTimeout(refitTimer);
    clearTimeout(noteTimer);
    scroller.stop();
    wheeler.stop();
    mouseOff();
    watch?.disconnect();
    window.removeEventListener("resize", resized);
    window.removeEventListener("blur", endPress);
    window.visualViewport?.removeEventListener("resize", resized);
    document.removeEventListener("visibilitychange", visibility);
    // the browser's own full screen was the view's: it ends with the view (the owner's choice is kept)
    if ((document as Document & { fullscreenElement?: Element | null }).fullscreenElement) {
      void Promise.resolve(document.exitFullscreen?.()).catch(() => {});
    }
    ws?.close();
    term?.dispose();
  });

  const stateWord = $derived(
    phase === "live" ? "Live" : phase === "lost" ? "Reconnecting…" : phase === "loading" ? "Loading…"
      : phase === "connecting" ? "Connecting…" : "Not connected",
  );
</script>

<div class="term-view" data-state={phase} bind:this={root}>
  <div class="bar">
    <span class="small muted state">{stateWord}{#if reason && (phase === "lost" || phase === "waiting")}<span class="reason">: {reason}</span>{/if}</span>
    {#if status}<span class="small status">{status}</span>{/if}
    {#if noWrite}<span class="small muted view-only">{viewOnlyLine}</span>{/if}
    {#if note}<span class="small note" role="status">{note}</span>{/if}
    <span class="toggles">
      <Button class="btn sm toggle" aria-pressed={fit} disabled={phase !== "live" || (!fit && (!fitCan || noWrite))}
        onclick={toggleFit}>Fit</Button>
      <Button class="btn sm toggle" aria-pressed={keys} onclick={() => (keys = !keys)}>Keys</Button>
      <Button class="btn sm" onclick={toggleFull}>{full ? "Exit full screen" : "Full screen"}</Button>
    </span>
    {#if fitNote && (fit || !fitCan) && phase === "live"}<span class="small muted fit-note">{fitNote}</span>{/if}
    {#if held && phase === "live"}
      <span class="small fit-held">
        <span class="muted">Fitted to another screen ({held.cols}×{held.rows})</span>
        <Button class="btn sm" onclick={() => control(restoreFrame)}>Restore</Button>
      </span>
    {/if}
  </div>
  <div class="region" data-dock={dockSide ?? undefined} bind:this={region}>
    <div class="boxwrap">
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (a click focuses the terminal, which takes the keys, or opens the link under it) -->
      <div class="scroll" bind:this={box} onclick={click} onmousemove={hover} onscroll={panNow} hidden={phase === "closed"}>
        <div class="screen" bind:this={host} aria-label="Terminal of {agent}" style:touch-action={pan}
          onfocusin={() => (focused = true)} onfocusout={() => (focused = false)}></div>
      </div>
      {#if phase === "closed"}
        <p class="closed small" role="status">{closed}</p>
      {/if}
      {#if scrolled && phase !== "closed"}
        <Button class="btn sm live-chip" onclick={live}>↓ Live</Button>
      {/if}
    </div>
    {#if dock}<div class="dock" bind:this={dockEl}>{@render dock()}</div>{/if}
  </div>
  {#if keyBarShown}
    <div class="keys" role="toolbar" aria-label="Keys" bind:this={keysEl}>
      {#each keyRow as k (k.name)}
        <!-- the pointerdown keeps the focus (and a phone's keyboard) where it is -->
        <Button class="btn sm key" aria-label={k.name} disabled={phase !== "live" || noWrite}
          onpointerdown={(e: PointerEvent) => e.preventDefault()}
          onclick={() => ("frame" in k ? control(k.frame) : send(k.bytes))}>{k.label}</Button>
      {/each}
    </div>
  {/if}
</div>
<LinkSheet link={tapped} onclose={() => (tapped = null)} />

<style>
  /* the bar, the box's region, and the key bar's row only while it shows (no gap under the box without it) */
  .term-view { display: grid; grid-template-rows: auto minmax(0, 1fr); grid-auto-rows: auto; height: 100%; min-height: 0; gap: 6px; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; min-width: 0; padding: 0 12px; }
  .reason { overflow-wrap: anywhere; }
  .status { color: var(--fg); overflow-wrap: anywhere; }
  .note { color: var(--bad); overflow-wrap: anywhere; }
  .toggles { display: flex; gap: 6px; margin-left: auto; }
  .bar :global(.toggle[aria-pressed="true"]) { color: var(--accent); }
  .fit-note { flex-basis: 100%; overflow-wrap: anywhere; }
  .fit-held { display: flex; flex-basis: 100%; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
  /* the box and the dock: under it, or beside it as a 380 px column (an open dock on a wide view) */
  .region { display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr); gap: 6px; min-height: 0; }
  .region[data-dock="under"] { grid-template-rows: minmax(0, 1fr) auto; }
  .region[data-dock="beside"] { grid-template-columns: minmax(0, 1fr) 380px; }
  .dock { min-width: 0; min-height: 0; overflow: auto; }
  /* under, at most 55 % of what the screen shows (the visual viewport while a box has focus) */
  .region[data-dock="under"] > .dock { max-height: calc(var(--vvh, 100dvh) * 0.55); }
  .boxwrap { position: relative; display: grid; min-height: 0; min-width: 0; }
  /* the pane's own size: a narrow screen scrolls sideways, never scales (Fit makes the pane's size the room's) */
  .scroll {
    min-height: 0; overflow: auto; overscroll-behavior: none; background: var(--sunk); border-radius: 8px;
    outline: 1px solid transparent; outline-offset: -1px;
  }
  .scroll:focus-within { outline-color: var(--accent); }
  .scroll[hidden] { display: none; }
  .screen { position: relative; width: max-content; } /* the input box sits on the cursor's cell */
  .closed { margin: 0; padding: 12px 16px; border-radius: 8px; background: var(--sunk); overflow-wrap: anywhere; }
  .boxwrap :global(.live-chip) { position: absolute; bottom: 8px; left: 50%; transform: translateX(-50%); }
  .keys { display: flex; flex-wrap: nowrap; gap: 4px; padding: 0 8px 6px; overflow-x: auto; overscroll-behavior-x: contain; }
  .keys :global(.key) { flex: none; min-width: var(--ui-touch); min-height: var(--ui-touch); font-family: var(--mono); }
</style>
