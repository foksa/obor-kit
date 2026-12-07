<script lang="ts">
  // The terminal view: the agent's pane in a real terminal emulator (ghostty's, compiled to wasm: ghostty-web), fed by
  // obor web's WebSocket of the pane (a first paint, then live bytes) at the pane's own size: on a narrow screen it
  // scrolls sideways, never scaled. What is typed in it goes to the pane as the bytes a terminal sends, a paste as one
  // bracketed paste (the pane gets it whole, its newlines no Enter); a toggle shows a key bar of the keys a phone's
  // keyboard lacks (arrows, Tab, Enter, Esc, digits, Space, Ctrl-C). A lost connection connects again after a pause and
  // starts with a fresh first paint. ghostty-web loads only when the view opens.
  import { onDestroy, onMount } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Button } from "@ui-sdk/svelte/button";
  import { apply, framePaste, keyBar, termURL } from "../lib/term";

  let { project, agent }: { project: string; agent: string } = $props();

  type Term = { write(d: string | Uint8Array): void; reset(): void; resize(c: number, r: number): void;
    open(el: HTMLElement): void; focus(): void; dispose(): void; onData(cb: (d: string) => void): unknown };

  let host: HTMLDivElement;
  let phase = $state<"loading" | "connecting" | "live" | "lost">("loading");
  let note = $state("");
  const touch = new MediaQuery("pointer: coarse");
  // svelte-ignore state_referenced_locally (the key bar starts shown on a touch screen; the toggle owns it after)
  let keys = $state(touch.current);
  let term: Term | null = null;
  let ws: WebSocket | null = null;
  let gone = false;
  let wait = 1000;
  let timer: ReturnType<typeof setTimeout> | undefined;

  // send types data into the pane, while the connection is open
  function send(data: string) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(data);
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
      if (m?.type === "error") note = "Not typed: " + (m.error || "") + ".";
    };
    sock.onclose = () => {
      if (gone || ws !== sock) return;
      phase = "lost";
      if (!opened) note = "Could not open the terminal (web.control must be on, and the agent's pane found).";
      timer = setTimeout(connect, wait);
      wait = Math.min(wait * 2, 10000);
    };
  }

  onMount(async () => {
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
    ws?.close();
    term?.dispose();
  });
</script>

<div class="term-view" data-state={phase}>
  <div class="bar">
    <span class="small muted state">{phase === "live" ? "Live" : phase === "lost" ? "Reconnecting…" : phase === "loading" ? "Loading…" : "Connecting…"}</span>
    {#if note}<span class="small note" role="status">{note}</span>{/if}
    <Button class="btn sm toggle" aria-pressed={keys} onclick={() => (keys = !keys)}>Keys</Button>
  </div>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (a tap focuses the terminal, which takes the keys) -->
  <div class="scroll" onclick={() => term?.focus()}>
    <div class="screen" bind:this={host} aria-label="Terminal of {agent}"></div>
  </div>
  {#if keys}
    <div class="keys" role="toolbar" aria-label="Keys">
      {#each keyBar as k (k.name)}
        <!-- the pointerdown keeps the focus (and a phone's keyboard) where it is -->
        <Button class="btn sm key" aria-label={k.name} onpointerdown={(e: PointerEvent) => e.preventDefault()}
          onclick={() => send(k.bytes)}>{k.label}</Button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .term-view { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; height: 100%; min-height: 0; gap: 6px; }
  .bar { display: flex; align-items: center; gap: 10px; min-width: 0; padding: 0 12px; }
  .note { color: var(--bad); overflow-wrap: anywhere; }
  .bar :global(.toggle) { margin-left: auto; }
  .bar :global(.toggle[aria-pressed="true"]) { color: var(--accent); }
  /* the pane's own size: a narrow screen scrolls sideways, never scales */
  .scroll { min-height: 0; overflow: auto; overscroll-behavior: contain; background: var(--sunk); border-radius: 8px; }
  .screen { width: max-content; }
  .keys { display: flex; flex-wrap: wrap; gap: 4px; padding: 0 8px 6px; }
  .keys :global(.key) { min-width: var(--ui-touch); min-height: var(--ui-touch); font-family: var(--mono); }
</style>
