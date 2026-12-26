<script lang="ts">
  // The Delete button of shown pages and its question. The question's pages are fixed when it opens: ids that change
  // behind it change neither its number nor what the answer removes. A remove that fails says why in the question.
  import { AlertDialog, AlertDialogBackdrop, AlertDialogClose, AlertDialogContent, AlertDialogDescription, AlertDialogTitle, AlertDialogTrigger } from "@ui-sdk/svelte/alert-dialog";

  let { ids, remove, ondeleted }: { ids: string[]; remove: (ids: string[]) => Promise<void>; ondeleted: () => void } = $props();
  let asked = $state.raw<string[]>([]);
  const one = $derived(asked.length === 1);
</script>

<!-- focusable when disabled: after a delete the focus comes back to it with nothing ticked -->
<AlertDialog pendingAnnouncement={one ? "Deleting the page" : "Deleting the pages"}
  onOpenChange={(open, details) => { if (open) asked = [...ids]; else if (details.returnValue === "confirm") ondeleted(); }}>
  <AlertDialogTrigger class="btn" disabled={!ids.length} focusableWhenDisabled>Delete</AlertDialogTrigger>
  <AlertDialogBackdrop />
  <AlertDialogContent>
    <AlertDialogTitle>{one ? "Delete this page?" : `Delete ${asked.length} pages?`}</AlertDialogTitle>
    <AlertDialogDescription>
      {one ? "obor deletes its copy and the link stops working. The agent's own file stays. This cannot be undone."
        : "obor deletes its copies and their links stop working. The agents' own files stay. This cannot be undone."}
    </AlertDialogDescription>
    <AlertDialogClose value="confirm" action={() => remove(asked)}>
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
