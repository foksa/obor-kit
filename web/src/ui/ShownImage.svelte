<script lang="ts">
  // ShownImage is a page's one shown image at a revision, whole and never larger than its own size; ShownZoom draws it and
  // opens it large. A new revision is loaded aside (drawImage) and the shown one stays until it is there (ondrawn). An
  // image the browser cannot draw is cannot; stale is a failed read's error while an older revision is the one drawn.
  import { drawImage } from "../lib/drawimage";
  import type { Snippet } from "svelte";
  import ShownZoom from "./ShownZoom.svelte";

  let { project, id, rev, path, name, stale = $bindable(""), ondrawn, cannot }: {
    project: string; id: string; rev: number; path: string; name: string; stale?: string;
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
</script>

{#if bad === "draw"}
  {@render cannot(path)}
{:else if drawn}
  <div class="card box"><ShownZoom src={drawn.src} w={drawn.w} h={drawn.h} {name} /></div>
{:else}
  <p class={bad ? "failed" : "loading"}>{bad ? "Could not load this image; trying again." : "loading…"}</p>
{/if}

<style>
  .box {
    --room: max(320px, calc(100vh - var(--top, 64px) - 200px)); --room: max(320px, calc(100dvh - var(--top, 64px) - 200px));
    display: flex; max-height: var(--room); padding: 16px; overflow: hidden; background: var(--sunk);
  }
  .box > :global(img) { flex: none; display: block; margin: auto; max-width: 100%; max-height: calc(var(--room) - 34px); }
  @media (max-width: 860px) {
    .box { --room: max(320px, calc(100vh - var(--top, 64px) - 280px)); --room: max(320px, calc(100dvh - var(--top, 64px) - 280px)); padding: 8px; }
    .box > :global(img) { max-height: calc(var(--room) - 18px); }
  }
</style>
