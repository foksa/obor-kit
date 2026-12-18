<script lang="ts">
  // PluginForm is a plugin's settings, drawn from its manifest: a row per setting in its order, and one save for all of
  // them, since a save restarts the plugin. The edits are the store's (lib/pluginstore), so a refresh, or closing the row,
  // changes none.
  import { tick } from "svelte";
  import type { PluginRow, PluginSetting } from "../client/types";
  import type { PluginStore } from "../lib/pluginstore.svelte";
  import { changesText, choiceOf, choiceOptions, hintOf, idleText, onOf, own, saveLabel, textOf, titleOf, type Edit } from "../lib/plugins";
  import Pieces from "./Pieces.svelte";
  import SecretField from "./SecretField.svelte";
  import Select from "./Select.svelte";
  import TextField from "./TextField.svelte";
  import Toggle from "./Toggle.svelte";

  let { p, store }: { p: PluginRow; store: PluginStore } = $props();
  const f = $derived(store.form(p.name));
  const n = $derived(f.count(p));
  const elsewhere = $derived(f.changedElsewhere(p));
  const id = (s: PluginSetting) => `set-${p.name}-${s.key}`;
  // a stored value that the setting does not take says so until it is edited
  const errorOf = (s: PluginSetting) => own(f.errors, s.key) ?? (Object.hasOwn(f.edits, s.key) ? "" : (s.problem ?? ""));
  const edit = (s: PluginSetting, v: Edit) => f.edit(p, s, v);

  let form: HTMLFormElement | undefined = $state();
  // A save locks the form (the fieldset), and a disabled control loses the focus: it goes back to where it was, unless the
  // person has put it somewhere else meanwhile (another plugin's form is usable during a save).
  async function save(e: SubmitEvent) {
    e.preventDefault();
    const was = document.activeElement instanceof HTMLElement && form?.contains(document.activeElement) ? document.activeElement : null;
    const refused = await store.save(p, elsewhere);
    await tick();
    const now = document.activeElement;
    if (now && now !== document.body && !form?.contains(now)) return;
    if (refused) form?.querySelector<HTMLElement>(`[data-key="${CSS.escape(refused)}"] .control :is(input, button)`)?.focus();
    else (was?.isConnected ? was : was?.id ? form?.querySelector<HTMLElement>(`#${CSS.escape(was.id)}`) : null)?.focus();
  }
</script>

{#if p.manifest_error}
  <p class="muted">There is no form: <bdi>{p.manifest_error}</bdi></p>
{:else if p.settings_error}
  <p class="bad">The settings cannot be shown: <bdi>{p.settings_error}</bdi>. Fix the file by hand.</p>
{:else if !p.settings.length}
  <p class="muted">This plugin has no settings.</p>
{:else}
  <form bind:this={form} onsubmit={save} novalidate autocomplete="off">
    <fieldset disabled={f.saving}>
    <p class="small muted">Names and descriptions below are the plugin author’s words, not obor’s.</p>
    {#if elsewhere}
      <div class="banner wait" role="status"><p><strong>These settings changed since you opened them</strong>, in a terminal or another tab. Your edits are kept and not saved. The other fields show the values as they are now.</p></div>
    {/if}
    <div>
      {#each p.settings as s (s.key)}
        {@const title = titleOf(s)}
        {@const error = errorOf(s)}
        {@const hint = hintOf(s)}
        <div class="f" data-key={s.key}>
          <div class="text">
            <span><label class="title" for={id(s)}><bdi>{title}</bdi></label>{#if s.required}{" "}<span class="small muted">required</span>{/if}</span>
            {#if s.description}<span class="small muted"><bdi>{s.description}</bdi></span>{/if}
            {#if !s.title}<span class="small muted">This setting has no title; obor shows its key</span>{/if}
          </div>
          <div class="control">
            {#if s.type === "secret"}
              {#key f.round}
                <SecretField {s} {title} id={id(s)} plugin={p.name} edit={own(f.edits, s.key)} {error} onedit={(v) => edit(s, v)} />
              {/key}
            {:else}
              {#if s.type === "boolean"}
                <Toggle checked={onOf(s, own(f.edits, s.key))} label={title} onchange={(on) => edit(s, on)} />
              {:else if s.type === "choice"}
                <Select class="choice" wrap options={choiceOptions(s)} value={choiceOf(s, own(f.edits, s.key))} label={title} placeholder="Not set" onchange={(v) => edit(s, v)} />
              {:else}
                <TextField class={s.type === "number" ? "field num" : "field"} id={id(s)} label={title} value={textOf(s, own(f.edits, s.key))}
                  placeholder={s.default === undefined ? "" : String(s.default)} inputmode={s.type === "number" ? "decimal" : undefined}
                  invalid={error !== ""} describedby={error || hint.length ? `${id(s)}-note` : undefined} oninput={(v) => edit(s, v)} />
              {/if}
              {#if error || hint.length}
                <span class={error ? "small error" : "small muted"} id="{id(s)}-note">{#if error}{error}{:else}<Pieces pieces={hint} />{/if}</span>
              {/if}
            {/if}
          </div>
        </div>
      {/each}
    </div>
    <div class="foot" class:stuck={n > 0}>
      <span class="said small" aria-live="polite" data-kind={f.saving ? "" : f.result?.kind}>
        {f.saving ? "Saving…" : f.result ? f.result.text : n ? changesText(n) : idleText(p)}
      </span>
      {#if n}<button class="btn discard" type="button" onclick={() => f.discard()}>Discard</button>{/if}
      <button class="btn primary" type="submit" disabled={!n}>{elsewhere ? "Save mine" : saveLabel(p)}</button>
    </div>
    </fieldset>
  </form>
{/if}

<style>
  form { min-width: 0; }
  fieldset { display: flex; flex-direction: column; gap: 14px; min-width: 0; margin: 0; padding: 0; border: 0; }
  p { margin: 0; min-width: 0; overflow-wrap: anywhere; }
  .bad, .error { color: var(--bad); }
  .banner strong { color: var(--c); }
  .f { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 6px 24px; padding: 12px 0; border-top: 1px solid var(--line-soft); }
  .f:first-child { border-top: 0; padding-top: 2px; }
  .text, .control { display: flex; flex-direction: column; gap: 4px; min-width: 0; overflow-wrap: anywhere; }
  .text { gap: 2px; }
  .title { font-weight: 500; }
  .control :global(.field) { width: 100%; max-width: 100%; }
  .control :global(.field.num) { max-width: 120px; }
  .control :global(.choice) { width: 100%; font-family: inherit; }
  .foot { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; border-top: 1px solid var(--line-soft); padding-top: 12px; background: var(--sunk); }
  .foot.stuck { position: sticky; bottom: 0; z-index: 1; padding-bottom: calc(12px + var(--sab)); margin-bottom: -12px; }
  .said { flex: 1 1 180px; min-width: 0; color: var(--muted); overflow-wrap: anywhere; }
  .said[data-kind="saved"] { color: var(--ok); }
  .said[data-kind="refused"] { color: var(--bad); }
  .said:is([data-kind="maybe"], [data-kind="dropped"]) { color: var(--wait); }
  @media (max-width: 700px) {
    .f { display: flex; flex-direction: column; }
    .control :global(:is(.field, .choice)) { height: var(--ui-touch); font-size: 16px; }
    .foot .btn { flex: 1 1 130px; height: var(--ui-touch); }
    .said { flex-basis: 100%; }
  }
</style>
