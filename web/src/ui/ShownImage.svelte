<script lang="ts">
  // ShownImage is a shown image at a revision, an <img> and nothing else (an SVG in one runs no script and loads nothing).
  // Fit is the whole image, never larger than its own size; full is one image pixel to one page pixel, scrolling in the
  // box. A click switches and keeps the clicked point in view; fits says that Fit already draws it at full size, so there is
  // nothing to switch. A new revision is loaded aside (drawImage) and the shown one stays until it is there (ondrawn). An
  // image the browser cannot draw is cannot; stale is a failed read's error while an older revision is the one drawn.
  import { tick } from "svelte";
  import { drawImage } from "../lib/drawimage";
  import type { Snippet } from "svelte";

  let { project, id, rev, path, alt, full = $bindable(false), fits = $bindable(true), stale = $bindable(""), ondrawn, cannot }: {
    project: string; id: string; rev: number; path: string; alt: string; full?: boolean; fits?: boolean; stale?: string;
    ondrawn: (rev: number, width: number, height: number) => void; cannot: Snippet<[path: string]>;
  } = $props();

  let drawn = $state.raw<{ src: string; w: number; h: number } | null>(null);
  let bad = $state<"" | "draw" | "read">("");

  $effect(() => {
    const want = rev;
    return drawImage({ project, id, rev: want }, {
      drawn: (src, w, h) => {
        drawn = { src, w, h };
        bad = "";
        stale = "";
        ondrawn(want, w, h);
      },
      failed: (error) => {
        bad = error ? "read" : "draw";
        stale = drawn ? error : "";
      },
    });
  });

  let box: HTMLElement | undefined = $state();
  let img: HTMLImageElement | undefined = $state();
  function measure() {
    if (!box || !img || !drawn) return;
    const r = img.getBoundingClientRect();
    fits = full
      ? box.scrollWidth <= box.clientWidth && box.scrollHeight <= box.clientHeight
      : r.width >= drawn.w - 0.5 && r.height >= drawn.h - 0.5;
  }
  $effect(() => {
    void full;
    if (!box || !img || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(box);
    ro.observe(img);
    measure();
    return () => ro.disconnect();
  });

  async function toggle(e: MouseEvent) {
    if (!box || !img || (fits && !full)) return;
    const was = img.getBoundingClientRect();
    const x = (e.clientX - was.left) / was.width;
    const y = (e.clientY - was.top) / was.height;
    full = !full;
    await tick();
    const now = img.getBoundingClientRect();
    box.scrollLeft += now.left + x * now.width - e.clientX;
    box.scrollTop += now.top + y * now.height - e.clientY;
  }
</script>

{#if bad === "draw"}
  {@render cannot(path)}
{:else if drawn}
  <div class="card box" class:full bind:this={box}>
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions (the page's Fit | Full size control is the keyboard's way) -->
    <img bind:this={img} src={drawn.src} {alt} class:still={fits && !full} onclick={toggle} onload={measure} />
  </div>
{:else}
  <p class={bad ? "failed" : "loading"}>{bad ? "Could not load this image; trying again." : "loading…"}</p>
{/if}

<style>
  .box {
    --room: max(320px, calc(100vh - var(--top, 64px) - 200px)); --room: max(320px, calc(100dvh - var(--top, 64px) - 200px));
    display: flex; max-height: var(--room); padding: 16px; overflow: auto; background: var(--sunk);
  }
  /* auto margins center it and, unlike justify-content, keep its left and top edges reachable when it is larger */
  img { flex: none; display: block; margin: auto; max-width: 100%; max-height: calc(var(--room) - 34px); cursor: zoom-in; }
  .full img { max-width: none; max-height: none; cursor: zoom-out; }
  img.still { cursor: default; }
  @media (max-width: 860px) {
    .box { --room: max(320px, calc(100vh - var(--top, 64px) - 280px)); --room: max(320px, calc(100dvh - var(--top, 64px) - 280px)); padding: 8px; }
    img { max-height: calc(var(--room) - 18px); }
  }
</style>
