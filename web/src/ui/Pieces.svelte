<script lang="ts">
  // Pieces is a line made of obor's words and somebody else's, each of theirs isolated.
  import type { Piece } from "../lib/plugins";
  let { pieces }: { pieces: Piece[] } = $props();
</script>

{#each pieces as piece}{#if piece.theirs}<bdi>{piece.text}</bdi>{:else}{piece.text}{/if}{/each}
