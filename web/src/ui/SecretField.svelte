<script lang="ts">
  // SecretField is a secret setting in its three forms: not set (a password field), set (Replace… and, when it is not
  // required, Clear) and replacing. The stored value never reaches the page, so Show reveals only what is typed here. A
  // text with a line break is refused, as the field would drop it: the command that keeps it is shown instead.
  import { Input } from "@ui-sdk/svelte/input";
  import type { PluginSetting } from "../client/types";
  import type { Edit } from "../lib/plugins";
  import Command from "./Command.svelte";
  import Pill from "./Pill.svelte";

  let { s, title, id, plugin, edit, error = "", onedit }: {
    s: PluginSetting; title: string; id: string; plugin: string; edit: Edit | undefined; error?: string; onedit: (v: Edit) => void;
  } = $props();

  let replacing = $state(false);
  let shown = $state(false);
  let breaks = $state(false); // the last text put in had a line break
  const typed = $derived(typeof edit === "string" ? edit : "");
  const typing = $derived(!s.set || replacing || typed !== "");

  function put(e: Event, text: string | undefined) {
    breaks = /[\r\n]/.test(text ?? "");
    if (breaks) e.preventDefault();
  }
  function type(v: string) {
    breaks = false;
    onedit(v);
  }
  function cancel() {
    replacing = shown = breaks = false;
    onedit("");
  }
</script>

{#if typing}
  <div class="line">
    <!-- svelte-ignore a11y_autofocus -- it takes the place of the button just pressed -->
    <Input class="ui-input secret" type={shown ? "text" : "password"} {id} value={typed} aria-label={title}
      aria-invalid={error || breaks ? true : undefined} aria-describedby="{id}-note" autocomplete="off" autocapitalize="off" spellcheck={false}
      placeholder={s.set ? "Paste the new value" : "Paste the value"} autofocus={replacing} onValueChange={type}
      onpaste={(e: ClipboardEvent) => put(e, e.clipboardData?.getData("text"))}
      ondrop={(e: DragEvent) => put(e, e.dataTransfer?.getData("text"))} />
    <button class="btn" type="button" aria-pressed={shown} aria-label="Show {title}" onclick={() => (shown = !shown)}>{shown ? "Hide" : "Show"}</button>
    {#if s.set}<button class="btn ghost" type="button" aria-label="Cancel replacing {title}" onclick={cancel}>Cancel</button>{/if}
  </div>
{:else if edit === null}
  <div class="line">
    <Pill text="Cleared when you save" tone="wait" />
    <button class="btn" type="button" aria-label="Keep {title}" onclick={() => onedit("")}>Keep it</button>
  </div>
{:else}
  <div class="line">
    <Pill text="Set" tone="ok" />
    <button class="btn" type="button" aria-label="Replace {title}…" onclick={() => (replacing = true)}>Replace…</button>
    {#if !s.required}<button class="btn ghost" type="button" aria-label="Clear {title}" onclick={() => onedit(null)}>Clear</button>{/if}
  </div>
{/if}
<span class="notes small" id="{id}-note">
  {#if breaks}<span class="error" role="alert">This has line breaks, which this box would lose. Set it in a terminal from a file:</span>
  {:else if error}<span class="error">{error}</span>{/if}
  {#if !breaks}
    <span class="muted">{!typing ? "obor never shows a stored secret" : s.set ? "The stored one stays until you save" :
      (s.default === undefined ? "Not set · goes" : "Not set, so the plugin uses its default · goes") + " to this plugin, not to obor"}</span>
  {/if}
</span>
{#if breaks}<Command text="obor plugin set {plugin} {s.key} < " placeholder="<file>" />{/if}

<style>
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; min-width: 0; }
  .line :global(.secret) { flex: 1 1 150px; width: auto; min-width: 0; max-width: 100%; }
  .notes { display: flex; flex-direction: column; gap: 2px; overflow-wrap: anywhere; }
  .error { color: var(--bad); }
  @media (max-width: 700px) {
    .line .btn { height: var(--ui-touch); }
    .line :global(.secret) { height: var(--ui-touch); font-size: 16px; }
  }
</style>
