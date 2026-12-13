<script lang="ts">
  // Toggle is a setting on or off that acts at once: ui-sdk's switch (a button with the switch role, Space toggles it),
  // named by its label. It shows checked as given: a press asks onchange, and the switch moves when checked does.
  import { Switch, SwitchThumb } from "@ui-sdk/svelte/switch";

  let { checked, label, disabled = false, title = undefined, onchange }:
    { checked: boolean; label: string; disabled?: boolean; title?: string; onchange: (on: boolean) => void } = $props();
</script>

<Switch class="ui-toggle" {checked} {disabled} aria-label={label} {title}
  onCheckedChange={(next, details) => { details.cancel(); onchange(next); }}>
  <SwitchThumb />
</Switch>

<style>
  :global(.ui-toggle[data-slot="switch"]) { width: 34px; height: 20px; padding: 2px; border: 0; }
  :global(.ui-toggle [data-slot="switch-thumb"]) { width: 16px; height: 16px; }
  :global(.ui-toggle[data-disabled]) { cursor: default; }
  @media (max-width: 700px) {
    :global(.ui-toggle[data-slot="switch"]) { width: 44px; height: 26px; padding: 3px; }
    :global(.ui-toggle [data-slot="switch-thumb"]) { width: 20px; height: 20px; }
  }
</style>
