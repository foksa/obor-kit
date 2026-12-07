<script lang="ts">
  // The terminal view: the agent's pane in a real terminal emulator (ghostty's, compiled to wasm: ghostty-web), fed by
  // obor web's WebSocket of the pane (a first paint, then live bytes) at the pane's size, which Fit makes the visible
  // box's. The view keeps no history of its own (its terminal keeps no scrollback): the terminal owns scrolling. A
  // wheel, or a one-finger drag on a touch screen, on the terminal (where the box itself has nowhere left to move that
  // way) asks obor web to scroll the pane in the terminal (Scroller: the rows gathered, one message at most every
  // 80 ms), for every viewer of it, the herdr app too, and the stream shows the scrolled view; a full-screen program
  // that takes the wheel scrolls its own content. While the terminal says the pane is scrolled back, "↓ Live" at the
  // box's foot brings it back to the live screen. Without Fit the pane keeps its own size: the box is the scroll area,
  // both ways, never scaled, and the page never scrolls.
  //
  // The bar: the connection ("Live", "Connecting…", "Reconnecting…" with the reason the server's end message gave),
  // the status line the page gives (status), Fit and Keys. A lost connection connects again after a pause (1 s,
  // doubling to 10 s) with a fresh first paint, and at once when the page comes back after 5 s hidden (a phone's lock
  // drops the socket); web.control off (disabled) and no such agent (no_agent) wait for the agent's row to change
  // instead. A row that says the agent is stopped or web.control is off opens no socket: its line stands in the box's
  // place. While not live a key typed or pressed says "Not typed: reconnecting" and the key bar is disabled.
  //
  // Fit (off until the owner turns it on; each browser keeps the choice) asks obor web to hold the pane at the size of
  // the room the view has with no dock and no keyboard (fitArea):
  // a rotation or a window resize refits, a dock or a phone's keyboard does not (the box scrolls to the cursor's row
  // instead, and wide the rows under the dock's column scroll sideways). The owner's choice outlives a lost
  // connection: Fit comes back after the next first paint, unless another view took the Fit or `obor fit off`
  // released it meanwhile; a Fit ended elsewhere also turns this browser's choice off, so the next view does not fit
  // again. Its line says what else a Fit moves in the terminal's own window, or why this terminal cannot. A pane another screen's Fit holds shows that size with Restore, which releases that Fit.
  //
  // What is typed goes to the pane as the bytes a terminal sends, a paste as one bracketed paste (its newlines no
  // Enter), Shift+Enter as a new line in the agent's input (never a submit); the key bar (one row that scrolls
  // sideways, shown by default on a touch screen) has the keys a phone's keyboard lacks, the digits and Space only
  // while that keyboard is closed. A phone's keyboard shrinks the box to the screen above it with the cursor's row in
  // view. The side that takes the keys is outlined.
  //
  // The dock: the page's control for the agent (dock, its keys face while the agent waits at a dialog) goes beside the
  // box (an open dock on a view 1000 px or wider, a 380 px column) or under it. While an open dock is there the key
  // bar hides, and on a touch screen a tap on the terminal does not focus it (the keyboard would collapse the dock):
  // the dock's Type calls focus. A printed http(s) URL is a link: a click opens it in a new tab (its URL the title on
  // hover), a tap on a touch screen opens LinkSheet first. ghostty-web loads only when the view opens.
  import { onDestroy, onMount, untrack, type Snippet } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import { href } from "../lib/route";
  import {
    apply, bufferRow, closedLine, cursorScroll, fitArea, fitSize, Fitter, framePaste, heldElsewhere, isNewline, keysShown,
    newlineFrame, restoreFrame, rowText, termURL, urlAt, waitsForRow, dragLines, boxScrolls, scrollback, Scroller,
    wheelLines, bottomFrame,
  } from "../lib/term";
  import type { Row, Size } from "../lib/term";
  import LinkSheet, { type Tapped } from "./LinkSheet.svelte";

  let { project, agent, row = undefined, status = "", dock = undefined, dockOpen = false }: {
    project: string;
    agent: string;
    row?: Row | null;
    status?: string;
    dock?: Snippet;
    dockOpen?: boolean;
  } = $props();

  type Line = { length: number; getCell(x: number): { getCode(): number } | undefined };
  type Term = { write(d: string | Uint8Array): void; resize(c: number, r: number): void;
    open(el: HTMLElement): void; focus(): void; dispose(): void; onData(cb: (d: string) => void): unknown;
    attachCustomKeyEventHandler(h: (e: KeyboardEvent) => boolean): void; rows?: number;
    onCursorMove?: (cb: () => void) => unknown; getViewportY?(): number; hasSelection?(): boolean;
    renderer?: { getMetrics(): { width: number; height: number } };
    buffer?: { active: { cursorY: number; length?: number; getLine?(y: number): Line | undefined } } };

  const besideAt = 1000; // an open dock goes beside the box from this view width
  const hiddenLong = 5000; // back after this long hidden: connect again at once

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
  let tapped = $state<Tapped | null>(null);
  let keybarH = 0;
  let term: Term | null = null;
  let ws: WebSocket | null = null;
  let fresh = false;
  let endCode: string | undefined;
  let gone = false;
  let wait = 1000;
  let hiddenAt = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let refitTimer: ReturnType<typeof setTimeout> | undefined;
  let watch: ResizeObserver | null = null;
  const encode = new TextEncoder();

  const closed = $derived(closedLine(row, agent));
  const rowKey = $derived(row ? `${row.status}|${row.can.answer}` : "");
  const dockSide = $derived<"beside" | "under" | null>(dock ? (dockOpen && wide ? "beside" : "under") : null);
  const keyboard = $derived(touch.current && focused);
  const keyRow = $derived(keysShown(keyboard));
  const keyBarShown = $derived(keys && !(dock && dockOpen));

  // focus puts the keys in the terminal: the dock's Type (on a touch screen a tap on the terminal does not, while the
  // dock is open)
  export function focus() {
    term?.focus();
  }

  // send types data into the pane, while the connection is open: typed bytes go as a binary message
  function send(data: string) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(encode.encode(data));
    else note = "Not typed: reconnecting.";
  }

  // control sends a control message (a text message: Fit, a new line), while the connection is open
  function control(msg: string) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(msg);
    else if (msg === newlineFrame) note = "Not typed: reconnecting.";
  }

  // measure is the size in cells that fits the room the view has with no dock and no keyboard (fitArea)
  function measure() {
    const m = term?.renderer?.getMetrics();
    if (!m) return null;
    const vv = window.visualViewport;
    const a = fitArea({
      box: { w: box.clientWidth, h: box.clientHeight },
      region: { w: region.clientWidth, h: region.clientHeight },
      dock: dockSide,
      keyboard: keyboard && vv ? Math.max(0, window.innerHeight - vv.height) : 0,
      keybar: keys && !keyBarShown ? keybarH : 0,
    });
    return fitSize(a.w, a.h, m.width, m.height);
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

  // the wheel's and the drag's rows go to the terminal as scroll messages (Scroller)
  const scroller = new Scroller(control);

  // keepCursor scrolls the box to the cursor's row while the terminal has focus or a dock is there (a phone's keyboard
  // or the dock took the room below; the pane keeps its rows)
  function keepCursor() {
    const m = term?.renderer?.getMetrics();
    const y = term?.buffer?.active.cursorY;
    if (!m || y === undefined || !(dock || host.contains(document.activeElement))) return;
    box.scrollTop = cursorScroll(box.scrollTop, box.clientHeight, y * m.height, m.height);
  }

  function toggleFit() {
    if (fitter.on) fitter.stop();
    else fitter.start();
    fit = fitter.on;
    fitSave(fitter.want);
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
    fit = false;
    held = null;
    scrolled = false;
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
      note = "";
    };
    sock.onmessage = (e: MessageEvent) => {
      if (!term || ws !== sock) return;
      const m = apply(term, e.data as ArrayBuffer | string);
      if (!m) return;
      if (m.type === "paint" && m.repaint && fresh) {
        // the connection's first paint: the Fit the owner left on comes back, unless another view holds the pane
        fresh = false;
        wait = 1000;
        if (fitCan && !held) fitter.resume();
        fit = fitter.on;
      }
      if (m.type === "end") {
        ended = true;
        endCode = m.code;
        reason = m.error || "the stream ended";
      }
      // obor web's line says whether it was typed: "not typed" only for a refusal before sending
      if (m.type === "error") note = (m.error || "Typing failed") + ".";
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
        if (m.error) note = "Fit: " + m.error;
      }
      // where the pane's view is in the terminal, or why a scroll was refused
      if (m.type === "scroll") {
        if (m.error) note = "Scroll: " + m.error;
        else scrolled = (m.back ?? 0) > 0;
      }
    };
    sock.onclose = () => {
      if (gone || ws !== sock) return;
      ws = null;
      fitter.dropped(); // obor web gave the pane its size back when the connection dropped
      scroller.stop();
      fit = false;
      held = null;
      scrolled = false;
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
  // too; else the pane in the terminal, row by row: Scroller) and never focuses; a tap on a link opens LinkSheet (no focus); with an
  // open dock a tap does nothing (no keyboard); any other tap is the terminal's own (it focuses)
  let touchAt: { x: number; y: number; lastY: number; acc: number; mode: "" | "box" | "term" } | null = null;
  function touchstart(e: TouchEvent) {
    const t = e.touches[0];
    touchAt = e.touches.length === 1 && t ? { x: t.clientX, y: t.clientY, lastY: t.clientY, acc: 0, mode: "" } : null;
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
    scroller.add(r.lines);
  }

  // a wheel on the terminal scrolls the pane in the terminal (Scroller); sideways, a pinch (Ctrl), or while the box can
  // still move that way, it is the box's own scroll. ghostty's own handler never sees it (it would scroll its empty
  // scrollback, or send the wheel as typed bytes): taken on the box, before the terminal's element
  let wheelAcc = 0;
  function wheel(e: WheelEvent) {
    e.stopPropagation();
    const m = term?.renderer?.getMetrics();
    if (!m || e.ctrlKey || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    if (boxScrolls(-e.deltaY, { top: box.scrollTop, height: box.scrollHeight, client: box.clientHeight })) return;
    e.preventDefault();
    const r = wheelLines(wheelAcc, e.deltaY, e.deltaMode, m.height, term?.rows ?? 24);
    wheelAcc = r.acc;
    scroller.add(r.lines);
  }
  function touchend(e: TouchEvent) {
    const t = e.changedTouches[0];
    const dragged = touchAt?.mode !== "";
    const tap = touchAt && t && !dragged && Math.abs(t.clientX - touchAt.x) < 10 && Math.abs(t.clientY - touchAt.y) < 10;
    touchAt = null;
    if (dragged || !tap || !t) {
      e.stopPropagation(); // a drag scrolled: the terminal's handler would focus it (and open the keyboard)
      return;
    }
    const url = linkAt(t.clientX, t.clientY);
    if (url || (dock && dockOpen)) {
      e.preventDefault();
      e.stopPropagation();
    }
    if (url) tapped = { text: url, href: url, terminal: false };
  }

  // a click with a mouse on a link opens it in a new tab (with Ctrl or ⌘ ghostty opens it itself; not after a drag
  // that selected)
  function click(e: MouseEvent) {
    if (e.ctrlKey || e.metaKey || term?.hasSelection?.()) return;
    const url = linkAt(e.clientX, e.clientY);
    if (url) {
      window.open(url, "_blank", "noopener,noreferrer");
      return;
    }
    if (!(touch.current && dock && dockOpen)) term?.focus();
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
    // the box resizing (a phone's keyboard, the dock) keeps the cursor's row in view; only the window resizing (a
    // rotation, a desktop window) refits, once it has settled
    watch = new ResizeObserver((entries) => {
      for (const e of entries) if (e.target === root) wide = root.clientWidth >= besideAt;
      keepCursor();
    });
    watch.observe(box);
    watch.observe(root);
    wide = root.clientWidth >= besideAt;
    window.addEventListener("resize", resized);
    document.addEventListener("visibilitychange", visibility);
    try {
      const g = await import("ghostty-web");
      await g.init();
      if (gone) return;
      const css = getComputedStyle(document.documentElement);
      const tok = (n: string) => css.getPropertyValue(n).trim() || undefined;
      const t = new g.Terminal({ cols: 80, rows: 24, fontSize: 13, fontFamily: tok("--mono"), scrollback,
        theme: { background: tok("--sunk"), foreground: tok("--fg"), cursor: tok("--accent") } }) as unknown as Term;
      t.open(host);
      t.onData(send);
      t.onCursorMove?.(() => {
        if (dock) keepCursor();
      });
      // Shift+Enter goes as a new line (newlineFrame), taken before ghostty's own handler, which sends it as Enter
      t.attachCustomKeyEventHandler((e) => {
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
      term = t;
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
    scroller.stop();
    watch?.disconnect();
    window.removeEventListener("resize", resized);
    document.removeEventListener("visibilitychange", visibility);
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
    {#if note}<span class="small note" role="status">{note}</span>{/if}
    <span class="toggles">
      <Button class="btn sm toggle" aria-pressed={fit} disabled={!fitCan || phase !== "live"}
        onclick={toggleFit}>Fit</Button>
      <Button class="btn sm toggle" aria-pressed={keys} onclick={() => (keys = !keys)}>Keys</Button>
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
      <div class="scroll" bind:this={box} onclick={click} onmousemove={hover} hidden={phase === "closed"}>
        <div class="screen" bind:this={host} aria-label="Terminal of {agent}"
          onfocusin={() => (focused = true)} onfocusout={() => (focused = false)}></div>
      </div>
      {#if phase === "closed"}
        <p class="closed small" role="status">{closed}{#if row && !row.can.answer && row.status !== "stopped"}{" "}Turn it on under <a href={href.setup(project)}>Setup → Web</a>.{/if}</p>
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
        <Button class="btn sm key" aria-label={k.name} disabled={phase !== "live"}
          onpointerdown={(e: PointerEvent) => e.preventDefault()}
          onclick={() => ("frame" in k ? control(k.frame) : send(k.bytes))}>{k.label}</Button>
      {/each}
    </div>
  {/if}
</div>
<LinkSheet link={tapped} onclose={() => (tapped = null)} />

<style>
  .term-view { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; height: 100%; min-height: 0; gap: 6px; }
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
    min-height: 0; overflow: auto; overscroll-behavior: contain; background: var(--sunk); border-radius: 8px;
    outline: 1px solid transparent; outline-offset: -1px;
  }
  .scroll:focus-within { outline-color: var(--accent); }
  .scroll[hidden] { display: none; }
  .screen { width: max-content; }
  .closed { margin: 0; padding: 12px 16px; border-radius: 8px; background: var(--sunk); overflow-wrap: anywhere; }
  .boxwrap :global(.live-chip) { position: absolute; bottom: 8px; left: 50%; transform: translateX(-50%); }
  .keys { display: flex; flex-wrap: nowrap; gap: 4px; padding: 0 8px 6px; overflow-x: auto; overscroll-behavior-x: contain; }
  .keys :global(.key) { flex: none; min-width: var(--ui-touch); min-height: var(--ui-touch); font-family: var(--mono); }
</style>
