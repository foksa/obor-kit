<script lang="ts">
  // ShownIcon is a shown page's kind as a drawing: a picture, a document, code (text too), a window.
  import type { Shown } from "../client/types";
  let { kind, size = 14 }: { kind: Shown["kind"]; size?: number } = $props();
</script>

<svg width={size} height={size} viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
  {#if kind === "image" || kind === "images"}<rect x="2" y="3" width="12" height="10" rx="1.5"></rect><circle cx="5.6" cy="6.4" r="1.1"></circle><path d="M2.5 12l3.8-3.6 2.4 2 2.3-2.2 2.6 2.6"></path>
  {:else if kind === "markdown"}<path d="M4 1.8h5.2L12.5 5v9.2H4z"></path><path d="M9 1.8V5.2h3.5M6.2 8.2h4M6.2 11h4"></path>
  {:else if kind === "text"}<path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5"></path>
  {:else}<rect x="2" y="3" width="12" height="10" rx="1.5"></rect><path d="M2 6h12M4 4.6h.01M6 4.6h.01"></path>{/if}
</svg>

<style>
  svg { flex: none; }
</style>
