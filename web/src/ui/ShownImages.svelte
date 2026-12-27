<script lang="ts">
  // ShownImages is a page of several shown images, one after another in the order given: each whole, never larger than its
  // own size, under a label with its letter (A, B, C …) and its file's name, so the owner can say "B" in the chat. Two
  // columns where each is as wide as a phone or wider, else one. ShownZoom draws each and opens it large. An image that does
  // not draw says so in its own place (cannot, given its path, when the browser cannot draw it); ondrawn is called at each
  // one drawn.
  import type { Snippet } from "svelte";
  import type { ShownImage } from "../client/types";
  import { drawImage } from "../lib/drawimage";
  import { imageLetter, imageNames } from "../lib/shown";
  import ShownZoom from "./ShownZoom.svelte";

  let { project, id, rev, images, ondrawn, cannot }: {
    project: string; id: string; rev: number; images: ShownImage[]; ondrawn: () => void; cannot: Snippet<[path: string]>;
  } = $props();

  const names = $derived(imageNames(images.map((im) => im.path)));
  const count = $derived(images.length); // the list's next read is a new array of the same images: they load once
  let got = $state<Record<number, { src: string; w: number; h: number } | "draw" | "read">>({});
  $effect(() => {
    const stops = Array.from({ length: count }, (_, i) => drawImage({ project, id, rev, n: i + 1 }, {
      drawn: (src, w, h) => { got[i] = { src, w, h }; ondrawn(); },
      failed: (error) => { got[i] = error ? "read" : "draw"; },
    }));
    return () => stops.forEach((stop) => stop());
  });
</script>

<div class="several">
  <div class="grid">
    {#each images as im, i (i)}
      {@const it = got[i]}
      <figure>
        <figcaption title={im.path}><strong>{imageLetter(i)}</strong><span class="mono small">{names[i]}</span></figcaption>
        {#if it === "draw"}
          {@render cannot(im.path)}
        {:else if !it || it === "read"}
          <p class={it ? "failed" : "loading"}>{it ? "Could not load this image; trying again." : "loading…"}</p>
        {:else}
          <div class="card box"><ShownZoom src={it.src} w={it.w} h={it.h} name={names[i]} letter={imageLetter(i)} width={it.w || undefined} /></div>
        {/if}
      </figure>
    {/each}
  </div>
</div>

<style>
  .several { container-type: inline-size; }
  .grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 28px 20px; align-items: start; }
  @container (min-width: 800px) { .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  figure { margin: 0; min-width: 0; display: flex; flex-direction: column; gap: 8px; }
  figcaption { display: flex; align-items: baseline; gap: 10px; min-width: 0; color: var(--fg-2); }
  figcaption strong { color: var(--fg); font-size: 18px; line-height: 1.2; }
  figcaption span { min-width: 0; overflow-wrap: anywhere; }
  .box { overflow: hidden; background: var(--sunk); }
  .box > :global(img) { display: block; margin: 0 auto; max-width: 100%; height: auto; }
  @media (max-width: 860px) {
    /* an image as wide as the screen: the box takes back .page's side padding */
    .several { margin: 0 -16px; }
    figcaption, .loading, .failed { padding: 0 16px; }
    .box { border-width: 1px 0; border-radius: 0; }
    figure :global(.state) { margin: 0 16px; }
  }
</style>
