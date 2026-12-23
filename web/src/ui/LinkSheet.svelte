<script lang="ts" module>
  // Tapped is the link a tap on the screen opened: the text it had there, its URL, and whether the terminal kept it
  // (an OSC 8 link) or it was printed in a row's text; own: href is a page of obor web, at the address the browser is
  // using (lib/ownlink.ts).
  export type Tapped = { text: string; href: string; terminal: boolean; own?: boolean };

  // urlParts splits a URL around its host, the part a reader checks: [before, host, after].
  export function urlParts(href: string): [string, string, string] {
    const host = new URL(href).host;
    const at = href.indexOf(host);
    return at < 0 ? ["", href, ""] : [href.slice(0, at), host, href.slice(at + host.length)];
  }
</script>

<script lang="ts">
  // LinkSheet is the phone's link sheet (ui-sdk's Drawer, from the bottom): the text the link had on the screen and
  // what kind it was, the full URL, then Open in a new tab, Copy link and Cancel. Nothing is fetched until Open.
  // An own link (a page of obor web) shows the address it opens alone, and Open goes there in this tab, so Back returns
  // to the Terminal.
  // The sheet starts focused on itself, so no key press follows the link by accident.
  import { Drawer, DrawerBackdrop, DrawerClose, DrawerContent, DrawerDescription, DrawerTitle } from "@ui-sdk/svelte/drawer";

  interface Props {
    link: Tapped | null;
    onclose: () => void;
  }

  let { link, onclose }: Props = $props();

  let copied = $state(false);
  $effect(() => {
    void link;
    copied = false;
  });

  async function copy() {
    if (!link) return;
    await navigator.clipboard?.writeText(link.href);
    copied = true;
  }

  const parts = $derived(link ? urlParts(link.href) : null);
</script>

<Drawer bind:open={() => link !== null, (open) => { if (!open) onclose(); }}>
  <DrawerBackdrop />
  <DrawerContent class="link-sheet" initialFocus="content">
    {#if link && parts}
      {#if link.own}
        <DrawerTitle>Open in obor web?</DrawerTitle>
        <DrawerDescription>An agent printed it. It opens in this tab; Back returns to the Terminal.</DrawerDescription>
      {:else}
        <DrawerTitle>Open this link?</DrawerTitle>
        <DrawerDescription>An agent printed it. It opens in a new tab; nothing is fetched until you open it.</DrawerDescription>
        <p class="said"><span class="said-text mono">{link.text}</span><span class="said-kind">{link.terminal ? "a terminal link" : "a printed URL"}</span></p>
      {/if}
      <p class="url mono" data-url>{parts[0]}<span class="host">{parts[1]}</span>{parts[2]}</p>
      <div class="acts">
        {#if link.own}
          <a class="btn primary" href={link.href} onclick={onclose}>Open</a>
        {:else}
          <a class="btn primary" href={link.href} target="_blank" rel="noopener noreferrer" onclick={onclose}>Open in a new tab</a>
        {/if}
        <button type="button" class="btn" onclick={copy}><span aria-live="polite">{copied ? "Copied" : "Copy link"}</span></button>
        <DrawerClose class="btn ghost">Cancel</DrawerClose>
      </div>
    {/if}
  </DrawerContent>
</Drawer>

<style>
  :global(.link-sheet[data-slot="drawer-content"]) { gap: 12px; padding: 16px 16px calc(16px + env(safe-area-inset-bottom)); }
  .said { display: flex; flex-direction: column; gap: 2px; margin: 0; min-width: 0; }
  .said-text { color: var(--fg); overflow-wrap: anywhere; }
  .said-kind { color: var(--muted); font-size: 12px; }
  .url {
    margin: 0; padding: 8px 10px; border-radius: 8px; background: var(--surface-3); color: var(--muted); font-size: 12px;
    overflow-wrap: anywhere;
  }
  .host { color: var(--fg); }
  .acts { display: flex; flex-direction: column; gap: 8px; }
  .acts :global(.btn) { height: var(--ui-touch-lg); width: 100%; text-decoration: none; }
</style>
