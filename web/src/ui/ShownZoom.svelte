<script lang="ts">
  // ShownZoom is a shown image on its page, an <img> and nothing else (an SVG in one runs no script and loads nothing), and
  // its viewer: a dialog over the whole window that a click, Enter or Space opens when the image has more pixels than the
  // page draws. The viewer fits the whole image to the window or draws it at full size, one image pixel to one page pixel;
  // a click on it switches and keeps the clicked point in view. It opens at full size when fitted would be hardly larger
  // than on the page. Both draw the same src, so the viewer loads nothing and follows a new revision. The page's own layout
  // of the <img> is the caller's CSS.
  import { tick } from "svelte";
  import type { HTMLImgAttributes } from "svelte/elements";
  import { Dialog, DialogClose, DialogContent, DialogTitle } from "@ui-sdk/svelte/dialog";

  let { src, w, h, name, letter = "", ...rest }: {
    src: string; w: number; h: number; name: string; letter?: string;
  } & Omit<HTMLImgAttributes, "name" | "src" | "alt"> = $props();
  const alt = $derived(letter ? `${letter}: ${name}` : name);

  const HARDLY = 1.25; // fitted is worth a step of its own from this many times the width on the page
  const DRAG_PX = 4;
  type Point = { x: number; y: number };

  let img: HTMLImageElement | undefined = $state();
  let more = $state(false); // the image has more pixels than the page draws
  function measure() {
    if (!img) return;
    const r = img.getBoundingClientRect();
    more = r.width < w - 0.5 || r.height < h - 0.5;
  }
  $effect(() => {
    void [w, h];
    if (!img) return;
    const ro = new ResizeObserver(measure);
    ro.observe(img);
    measure();
    return () => ro.disconnect();
  });

  let open = $state(false);
  let stage: HTMLElement | undefined = $state();
  let big: HTMLImageElement | undefined = $state();
  let sw = $state(0);
  let sh = $state(0);
  let full = $state(false);
  let dragging = $state(false);
  const fit = $derived(Math.min(1, sw / w, sh / h));
  const switches = $derived(fit < 1);

  // where a click was; null for one from the keyboard or a screen reader, which has no place
  const clicked = (e: MouseEvent): Point | null => (e.detail ? { x: e.clientX, y: e.clientY } : null);
  // the point of el at `at`, as parts of its size
  function partOf(el: Element, at: Point): Point {
    const r = el.getBoundingClientRect();
    const part = (v: number) => Math.min(1, Math.max(0, v));
    return { x: part((at.x - r.left) / r.width), y: part((at.y - r.top) / r.height) };
  }
  function middle(): Point {
    const r = stage!.getBoundingClientRect();
    return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
  }

  let start: { at: Point | null; part: Point; drawn: number } | null = null;
  function enlarge(e: MouseEvent) {
    if (!more || !img) return;
    const at = clicked(e);
    start = { at, part: at ? partOf(img, at) : { x: 0.5, y: 0.5 }, drawn: img.getBoundingClientRect().width };
    full = false;
    open = true;
  }
  // the first size of the window's stage decides how the viewer opens, before it is painted
  $effect(() => {
    if (!sw || !sh || !big || !start) return;
    const { at, part, drawn } = start;
    start = null;
    if (switches && fit * w < HARDLY * drawn) void draw(true, at ?? middle(), part);
  });

  // draw switches the size and scrolls the image's point `part` to `at` on the screen
  async function draw(large: boolean, at: Point, part: Point) {
    full = large;
    await tick();
    if (!stage || !big) return;
    const now = big.getBoundingClientRect();
    stage.scrollLeft += now.left + part.x * now.width - at.x;
    stage.scrollTop += now.top + part.y * now.height - at.y;
  }

  // The mouse drags the image; touch and trackpad scroll the stage by themselves. The click that ends a drag is none.
  let from: { x: number; y: number; left: number; top: number } | null = null;
  let dragged = false;
  function down(e: PointerEvent) {
    dragged = false;
    from = null;
    if (e.pointerType !== "mouse" || e.button !== 0 || !stage) return;
    const r = stage.getBoundingClientRect();
    if (e.clientX - r.left >= stage.clientWidth || e.clientY - r.top >= stage.clientHeight) return; // its scrollbar
    from = { x: e.clientX, y: e.clientY, left: stage.scrollLeft, top: stage.scrollTop };
  }
  function move(e: PointerEvent) {
    if (!from || !stage) return;
    const dx = e.clientX - from.x;
    const dy = e.clientY - from.y;
    if (!dragged) {
      if (Math.hypot(dx, dy) < DRAG_PX) return;
      dragged = dragging = true;
      stage.setPointerCapture(e.pointerId); // only now: a captured pointer's click would miss the image
    }
    stage.scrollLeft = from.left - dx;
    stage.scrollTop = from.top - dy;
  }
  function up() {
    from = null;
    dragging = false;
  }

  function press(e: MouseEvent) {
    if (dragged) return;
    if (e.target !== big) open = false;
    else if (switches) {
      const at = clicked(e) ?? middle();
      void draw(!full, at, partOf(big!, at));
    }
  }
  function key(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    if (e.key !== "Enter" && e.key !== " ") return;
    e.preventDefault();
    if (e.repeat) return;
    dragged = false;
    e.currentTarget.click();
  }
</script>

<!-- the <img> itself is the button: one in a <button> would load again each time the window's size makes it one or not -->
<!-- svelte-ignore a11y_no_noninteractive_element_to_interactive_role, a11y_no_noninteractive_tabindex -->
<img {...rest} bind:this={img} {src} {alt} class="shown-zoom" onload={measure} onclick={enlarge} onkeydown={more ? key : undefined}
  role={more ? "button" : undefined} tabindex={more ? 0 : undefined} aria-haspopup={more ? "dialog" : undefined}
  aria-label={more ? `Open ${alt} larger` : undefined} />

<Dialog bind:open>
  <DialogContent class="shown-viewer" initialFocus={() => big ?? null} finalFocus={() => img ?? null}>
    <div class="bar">
      <DialogTitle>{#if letter}<strong>{letter}</strong> <span class="mono small">{name}</span>{:else}{name}{/if}</DialogTitle>
      <DialogClose class="btn">Close</DialogClose>
    </div>
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (Escape and Close are the keyboard's way) -->
    <div class="stage" class:dragging bind:this={stage} bind:offsetWidth={sw} bind:offsetHeight={sh} onclick={press}
      onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up}>
      <!-- svelte-ignore a11y_no_noninteractive_element_to_interactive_role, a11y_no_noninteractive_tabindex -->
      <img bind:this={big} {src} {alt} class:full class:switches width={full ? w : undefined} draggable="false"
        onkeydown={switches ? key : undefined} role={switches ? "button" : undefined} tabindex={switches ? 0 : -1}
        aria-pressed={switches ? full : undefined} aria-label={switches ? `${alt}, full size` : undefined} />
    </div>
  </DialogContent>
</Dialog>

<style>
  .shown-zoom[role="button"] { cursor: zoom-in; }
  /* inside its edges: the box around it clips */
  img:focus-visible { outline-offset: -2px; }
  :global(.shown-viewer[data-slot="dialog-content"]) {
    width: 100%; height: 100%; max-height: none; margin: 0; padding: 0; gap: 0; border: 0; border-radius: 0; overflow: hidden;
    background: var(--sunk);
  }
  .bar {
    flex: none; display: flex; align-items: center; justify-content: space-between; gap: 12px; border-bottom: 1px solid var(--line);
    padding: calc(6px + var(--sat)) calc(12px + var(--sar)) 6px calc(16px + var(--sal)); background: var(--surface);
  }
  .bar :global([data-slot="dialog-title"]) { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bar strong { margin-right: 6px; font-size: 18px; line-height: 1.2; }
  .stage { flex: 1; min-height: 0; display: flex; overflow: auto; overscroll-behavior: contain; }
  /* auto margins center it and, unlike justify-content, keep its left and top edges reachable when it is larger */
  .stage img { flex: none; display: block; margin: auto; max-width: 100%; max-height: 100%; user-select: none; }
  .stage img.switches { cursor: zoom-in; }
  .stage img.full { max-width: none; max-height: none; }
  .stage img.full.switches { cursor: zoom-out; }
  .stage.dragging, .stage.dragging img.switches { cursor: grabbing; }
  @media (max-width: 860px) { .bar :global(.btn) { flex: none; height: var(--ui-touch); } }
</style>
