<script lang="ts">
  // The terminal view: the agent's pane in a real terminal emulator (ghostty's, compiled to wasm: ghostty-web), fed by
  // obor web's WebSocket of the pane (a first paint, then live bytes) at the pane's own size: on a narrow screen it
  // scrolls sideways, never scaled. The Fit toggle asks obor web to hold the pane at the size that fits the view's box
  // at the terminal's font (the program redraws at it), and again when the box changes (a rotation); off, a lost
  // connection or another view's Fit ends it and the pane gets its size back. Its line says what else a Fit moves in
  // the terminal's own window, or why this terminal cannot. A pane another screen's Fit holds shows that size with
  // Restore, which releases that Fit (as `obor fit off` does): the pane gets its own size back. What is typed in it goes to the pane as the bytes a
  // terminal sends, a paste as one bracketed paste (the pane gets it whole, its newlines no Enter), Shift+Enter as a new
  // line in the agent's input (never a submit); a toggle shows a key bar of the keys a phone's keyboard lacks (arrows,
  // Tab, Enter, a new line, Esc, digits, Space, Ctrl-C). A phone's keyboard shrinks the box to the screen above it (the
  // console follows the visual viewport while the terminal has focus) with the cursor's row in view. A lost connection
  // connects again after a pause and starts with a fresh first paint. ghostty-web loads only when the view opens.
  import { onDestroy, onMount } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import { apply, cursorScroll, fitSize, Fitter, framePaste, heldElsewhere, isNewline, keyBar, newlineFrame, restoreFrame, termURL } from "../lib/term";
  import type { Size } from "../lib/term";

  let { project, agent }: { project: string; agent: string } = $props();

  type Term = { write(d: string | Uint8Array): void; reset(): void; resize(c: number, r: number): void;
    open(el: HTMLElement): void; focus(): void; dispose(): void; onData(cb: (d: string) => void): unknown;
    attachCustomKeyEventHandler(h: (e: KeyboardEvent) => boolean): void;
    renderer?: { getMetrics(): { width: number; height: number } }; buffer?: { active: { cursorY: number } } };

  let host: HTMLDivElement;
  let box: HTMLDivElement;
  let phase = $state<"loading" | "connecting" | "live" | "lost">("loading");
  let note = $state("");
  const touch = new MediaQuery("pointer: coarse");
  // svelte-ignore state_referenced_locally (the key bar starts shown on a touch screen; the toggle owns it after)
  let keys = $state(touch.current);
  let fit = $state(false);
  let fitCan = $state(false);
  let fitNote = $state("");
  let held = $state<Size | null>(null);
  let term: Term | null = null;
  let ws: WebSocket | null = null;
  let gone = false;
  let wait = 1000;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let refitTimer: ReturnType<typeof setTimeout> | undefined;
  let watch: ResizeObserver | null = null;
  const encode = new TextEncoder();

  // send types data into the pane, while the connection is open: typed bytes go as a binary message
  function send(data: string) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(encode.encode(data));
  }

  // control sends a control message (a text message: Fit, a new line), while the connection is open
  function control(msg: string) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(msg);
  }

  // measure is the size in cells that fits the view's box at the terminal's font
  function measure() {
    const m = term?.renderer?.getMetrics();
    return m ? fitSize(box.clientWidth, box.clientHeight, m.width, m.height) : null;
  }

  const fitter = new Fitter(control, measure);

  // keepCursor scrolls the box to the cursor's row while the terminal has focus (a phone's keyboard took the room below)
  function keepCursor() {
    const m = term?.renderer?.getMetrics();
    const y = term?.buffer?.active.cursorY;
    if (!m || y === undefined || !host.contains(document.activeElement)) return;
    box.scrollTop = cursorScroll(box.scrollTop, box.clientHeight, y * m.height, m.height);
  }

  function toggleFit() {
    if (fitter.on) fitter.stop();
    else fitter.start();
    fit = fitter.on;
  }

  function connect() {
    if (gone) return;
    phase = "connecting";
    let opened = false;
    // svelte-ignore state_referenced_locally (the view is keyed by its project and agent)
    const sock = new WebSocket(termURL(location, project, agent));
    sock.binaryType = "arraybuffer";
    ws = sock;
    sock.onopen = () => {
      opened = true;
      wait = 1000;
      phase = "live";
      note = "";
    };
    sock.onmessage = (e: MessageEvent) => {
      if (!term) return;
      const m = apply(term, e.data as ArrayBuffer | string);
      if (m?.type === "end") note = "The stream ended: " + (m.error || "") + ".";
      // obor web's line says whether it was typed: "not typed" only for a refusal before sending
      if (m?.type === "error") note = (m.error || "Typing failed") + ".";
      if (m?.type === "fit") {
        fitCan = !!m.can;
        fitNote = m.note || "";
        if (!m.on && fitter.on) fitter.ended();
        fit = fitter.on;
        held = heldElsewhere(m);
        if (m.error) note = "Fit: " + m.error;
      }
    };
    sock.onclose = () => {
      if (gone || ws !== sock) return;
      phase = "lost";
      fitter.ended(); // obor web gave the pane its size back when the connection dropped
      fit = false;
      held = null;
      if (!opened) note = "Could not open the terminal (web.control must be on, and the agent's pane found).";
      timer = setTimeout(connect, wait);
      wait = Math.min(wait * 2, 10000);
    };
  }

  onMount(async () => {
    // a rotation, a resize or a phone's keyboard (the console follows the visual viewport) resizes the box: the cursor's
    // row stays in view, and a Fit that is on refits once the box has settled, not at each frame of the keyboard
    watch = new ResizeObserver(() => {
      keepCursor();
      clearTimeout(refitTimer);
      refitTimer = setTimeout(() => fitter.refit(), 150);
    });
    watch.observe(box);
    try {
      const g = await import("ghostty-web");
      await g.init();
      if (gone) return;
      const css = getComputedStyle(document.documentElement);
      const tok = (n: string) => css.getPropertyValue(n).trim() || undefined;
      const t = new g.Terminal({ cols: 80, rows: 24, fontSize: 13, fontFamily: tok("--mono"), scrollback: 2000,
        theme: { background: tok("--sunk"), foreground: tok("--fg"), cursor: tok("--accent") } }) as unknown as Term;
      t.open(host);
      t.onData(send);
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
      term = t;
      connect();
    } catch (err) {
      phase = "lost";
      note = "The terminal did not load: " + (err instanceof Error ? err.message : String(err));
    }
  });

  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
    clearTimeout(refitTimer);
    watch?.disconnect();
    ws?.close();
    term?.dispose();
  });
</script>

<div class="term-view" data-state={phase}>
  <div class="bar">
    <span class="small muted state">{phase === "live" ? "Live" : phase === "lost" ? "Reconnecting…" : phase === "loading" ? "Loading…" : "Connecting…"}</span>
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
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (a tap focuses the terminal, which takes the keys) -->
  <div class="scroll" bind:this={box} onclick={() => term?.focus()}>
    <div class="screen" bind:this={host} aria-label="Terminal of {agent}"></div>
  </div>
  {#if keys}
    <div class="keys" role="toolbar" aria-label="Keys">
      {#each keyBar as k (k.name)}
        <!-- the pointerdown keeps the focus (and a phone's keyboard) where it is -->
        <Button class="btn sm key" aria-label={k.name} onpointerdown={(e: PointerEvent) => e.preventDefault()}
          onclick={() => ("frame" in k ? control(k.frame) : send(k.bytes))}>{k.label}</Button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .term-view { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; height: 100%; min-height: 0; gap: 6px; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; min-width: 0; padding: 0 12px; }
  .note { color: var(--bad); overflow-wrap: anywhere; }
  .toggles { display: flex; gap: 6px; margin-left: auto; }
  .bar :global(.toggle[aria-pressed="true"]) { color: var(--accent); }
  .fit-note { flex-basis: 100%; overflow-wrap: anywhere; }
  .fit-held { display: flex; flex-basis: 100%; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
  /* the pane's own size: a narrow screen scrolls sideways, never scales (Fit makes the pane's size the box's) */
  .scroll { min-height: 0; overflow: auto; overscroll-behavior: contain; background: var(--sunk); border-radius: 8px; }
  .screen { width: max-content; }
  .keys { display: flex; flex-wrap: wrap; gap: 4px; padding: 0 8px 6px; }
  .keys :global(.key) { min-width: var(--ui-touch); min-height: var(--ui-touch); font-family: var(--mono); }
</style>
