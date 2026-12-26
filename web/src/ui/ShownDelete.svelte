<script lang="ts">
  // The Delete button of shown pages and its question. The question's pages are fixed when it opens: pages that change
  // behind it change neither its words nor what the answer removes. A remove that fails says why in the question.
  import { AlertDialog, AlertDialogBackdrop, AlertDialogClose, AlertDialogContent, AlertDialogDescription, AlertDialogTitle, AlertDialogTrigger } from "@ui-sdk/svelte/alert-dialog";
  import { deleteWords } from "../lib/shown";
  import type { Shown } from "../client/types";

  let { pages, remove, ondeleted }: { pages: Shown[]; remove: (ids: string[]) => Promise<void>; ondeleted: () => void } = $props();
  let asked = $state.raw<Shown[]>([]);
  const one = $derived(asked.length === 1);
</script>

<!-- focusable when disabled: after a delete the focus comes back to it with nothing ticked -->
<AlertDialog pendingAnnouncement={one ? "Deleting the page" : "Deleting the pages"}
  onOpenChange={(open, details) => { if (open) asked = [...pages]; else if (details.returnValue === "confirm") ondeleted(); }}>
  <AlertDialogTrigger class="btn" disabled={!pages.length} focusableWhenDisabled>Delete</AlertDialogTrigger>
  <AlertDialogBackdrop />
  <AlertDialogContent>
    <AlertDialogTitle>{one ? "Delete this page?" : `Delete ${asked.length} pages?`}</AlertDialogTitle>
    <AlertDialogDescription>{deleteWords(asked)}</AlertDialogDescription>
    <AlertDialogClose value="confirm" action={() => remove(asked.map((p) => p.id))}>
      {#snippet render({ props, state })}
        <p class="wrong" role="alert">{state.error instanceof Error ? `Could not delete ${one ? "it" : "them"}: ${state.error.message}` : ""}</p>
        <div class="answers">
          <AlertDialogClose class="btn">Cancel</AlertDialogClose>
          <button {...props} class="btn danger">{state.pending ? "Deleting…" : "Delete"}</button>
        </div>
      {/snippet}
    </AlertDialogClose>
  </AlertDialogContent>
</AlertDialog>

<style>
  /* a line per file that could not be removed, in a box of its own so the answers stay in view */
  .wrong {
    margin: 0; max-height: 30vh; overflow-y: auto; color: var(--bad); font-size: 13px; white-space: pre-line;
    overflow-wrap: anywhere;
  }
  .wrong:empty { display: none; }
  .answers { display: flex; justify-content: flex-end; gap: 8px; }
  .danger { color: var(--bad); }
  @media (max-width: 860px) { .answers :global(.btn) { height: var(--ui-touch); } }
</style>
