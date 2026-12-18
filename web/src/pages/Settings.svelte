<script lang="ts">
  // The Settings page: what belongs to this machine rather than to a project, in groups that each read and fail by
  // themselves, with a jump row above them. Plugins (ui/Plugins) are the programs obor web runs for the owner: their state,
  // settings and log, read again every 2 s. Other devices (ui/Reach) says whether other devices can open obor web, read
  // again every 30 s and when the window gets the focus back. Notifications are saved at once to the settings file
  // (~/.obor/settings.json): whether the desktop backend takes notes (and a test note),
  // each kind on or off, the wait before a "waits on you" note, what a click on a note opens (macOS), quiet hours, and
  // per project a mute or kinds that differ. Each change saves the whole document on the revision the page read
  // (lib/settingsave); a file that does not load, or holds a key obor does not know, makes the page read only; one that
  // does not load shows no value at all (each serve keeps the last settings it read). Go decides every effective value,
  // mute end and whether quiet hours hold now, and words every end on the host's clock; the page presents its answer
  // (lib/settings), naming the host's zone where the browser's differs.
  import { onDestroy, tick } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { Checkbox, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { Menu, MenuContent, MenuItem, MenuTrigger } from "@ui-sdk/svelte/menu";
  import { Live } from "../lib/live.svelte";
  import { api } from "../lib/client";
  import { href } from "../lib/route";
  import { scrollClear } from "../lib/jump";
  import {
    browserOffset, choiceOptions, clickOf, CLICKS, clockText, DELAYED, delayChip, delayOf, delayOptions, headCard,
    heldText, hostZone, KIND_TEXT, KINDS, PROJECT_KINDS, kindsDiffer, kindsText, leadHandlesOf, machineKind, muteChoiceText, muteText,
    projectChoice, quietOf, readOnlyReason, removeProject, setClick, setDelay, setKind, setLeadHandles, setMute,
    setProjectKind, setQuiet, testText, type Edit,
  } from "../lib/settings";
  import { Saver, type SaveState } from "../lib/settingsave";
  import type { Click, NoteKind, Reach as ReachAnswer, SettingsAnswer } from "../client/types";
  import Toggle from "../ui/Toggle.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import QuietHours from "../ui/QuietHours.svelte";
  import Pill from "../ui/Pill.svelte";
  import Stale from "../ui/Stale.svelte";
  import Reach from "../ui/Reach.svelte";
  import Plugins from "../ui/Plugins.svelte";
  import { PluginStore } from "../lib/pluginstore.svelte";
  import { needYouText } from "../lib/plugins";

  // open is the project whose row the page opens at, Customise open (#/settings/<project>; "": none), plugin the plugin
  // it opens at (#/settings/plugin/<name>), at its log with log.
  let { open = "", plugin = "", log = false }: { open?: string; plugin?: string; log?: boolean } = $props();

  const narrow = new MediaQuery("max-width: 700px");

  let pending = $state.raw<Edit[]>([]);
  let save = $state.raw<SaveState>({ kind: "" });
  const live: Live<SettingsAnswer> = new Live<SettingsAnswer>((sig) => saver.guard(() => api.settings(sig)));
  const saver: Saver<SettingsAnswer> = new Saver<SettingsAnswer>({
    current: (): SettingsAnswer | null => live.data,
    show: (a) => { live.data = a; live.error = ""; },
    read: () => api.settings(),
    save: (base, doc) => api.settingsSave({ base, settings: doc }),
    changed: (s, p) => { save = s; pending = p; },
  });
  live.start();
  const reach = new Live<ReachAnswer>((sig) => api.reach(sig), "", 30_000);
  reach.start();
  const plugins = new PluginStore(api);
  plugins.live.start();
  const again = () => { for (const l of [reach, plugins.live]) void l.read().catch(() => {}); }; // a failed read is the section's error
  onDestroy(() => { live.stop(); reach.stop(); plugins.live.stop(); });
  const needYou = $derived(needYouText(plugins.live.data?.plugins ?? []));

  // ---- the jump row ----
  let notesHead: HTMLElement | undefined = $state();
  let pluginsHead: HTMLElement | undefined = $state();
  let reachHead: HTMLElement | undefined = $state();
  function jump(e: MouseEvent, to: HTMLElement | undefined) {
    e.preventDefault(); // the hash is the page's route
    if (!to) return;
    scrollClear(to);
    to.focus({ preventScroll: true });
  }

  const a = $derived(live.data);
  // doc is the file as the controls show it: the last answer with the changes not saved yet applied (null, as defs: the
  // file does not load, and the page shows no control)
  const doc = $derived(a?.settings ? pending.reduce((s, e) => e(s), a.settings) : null);
  const defs = $derived(a?.defaults ?? null);
  const locked = $derived(!a || readOnlyReason(a) !== "");
  const head = $derived(a ? headCard(a) : null);
  const zone = $derived(a ? hostZone(a, browserOffset()) : "");
  const example = $derived(a?.projects[0]?.name || "<project>");
  const delay = $derived(doc && defs ? delayOf(doc, defs) : 0);
  const click = $derived(doc && defs ? clickOf(doc, defs) : "terminal");
  const quiet = $derived(doc ? quietOf(doc) : null);
  const choices = $derived(a?.mute_choices ?? []);

  const change = (e: Edit) => { if (!locked) saver.change(e); };

  const saveText = $derived(
    save.kind === "saving" ? "Saving…" : save.kind === "saved" ? `Saved ${clockText(save.at)}` :
    save.kind === "conflict" || save.kind === "error" ? "Not saved" : "");

  // ---- the test note ----
  let testing = $state(false);
  let tested = $state<{ ok: boolean; text: string } | null>(null);
  async function sendTest() {
    testing = true;
    try {
      tested = { ok: true, text: testText(await api.settingsTest(), Date.now()) };
    } catch (e) {
      tested = { ok: false, text: (e as Error).message };
    } finally {
      testing = false;
    }
  }

  // ---- projects ----
  let opened = $state(""); // the project whose Customise is open
  let rows: Record<string, HTMLElement> = {};
  let jumped = false;
  $effect(() => {
    if (jumped || !a || !open) return;
    jumped = true;
    if (!a.projects.some((p) => p.name === open)) return;
    opened = open;
    void tick().then(() => rows[open]?.scrollIntoView({ block: "center" }));
  });
</script>

{#snippet icon(name: string)}
  <svg width="18" height="18" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
    {#if name === "moon"}<path d="M13 9.5A5.5 5.5 0 1 1 6.5 3a4.5 4.5 0 0 0 6.5 6.5z"></path>
    {:else if name === "muted"}<path d="M4 11V7a4 4 0 0 1 6.5-3.1M12 7v4l1 1H5M6.5 13.5a1.6 1.6 0 0 0 3 0M2 2l12 12"></path>
    {:else if name === "warn"}<path d="M8 2l6.5 11.5h-13zM8 6.5v3.2M8 11.6v.2"></path>
    {:else}<path d="M4 11V7a4 4 0 0 1 8 0v4l1 1H3zM6.5 13.5a1.6 1.6 0 0 0 3 0"></path>{/if}
  </svg>
{/snippet}

<svelte:window onfocus={again} />

<div class="page settings">
  <div class="page-head">
    <h1>Settings</h1>
    <span class="small muted">this machine, for every project</span>
  </div>
  <nav class="jump" aria-label="On this page">
    <a href={href.settings()} onclick={(e) => jump(e, notesHead)}>Notifications</a>
    <a href={href.settings()} onclick={(e) => jump(e, pluginsHead)}>Plugins{#if needYou}{#if narrow.current}<span class="alarm wait" role="img" aria-label={needYou}></span>{:else}<span class="small need">{needYou}</span>{/if}{/if}</a>
    <a href={href.settings()} onclick={(e) => jump(e, reachHead)}>Other devices{#if reach.data?.state === "funnel"}<span class="alarm" role="img" aria-label="open to the internet"></span>{/if}</a>
  </nav>

  <div class="sh">
    <h2 class="lbl" tabindex="-1" bind:this={notesHead}>Notifications</h2>
    <span class="small muted path">saved at once to <code>{a?.path || "~/.obor/settings.json"}</code></span>
    <span class="save small" class:bad={save.kind === "error" || save.kind === "conflict"} aria-live="polite">{saveText}</span>
    {#if a}<Stale error={live.error} />{/if}
  </div>
  <div class="lines" aria-live="polite">
    {#if save.kind === "conflict"}<p class="line wait">{save.text}</p>
    {:else if save.kind === "error"}<p class="line bad">{save.text}</p>{/if}
  </div>

  {#if !a}
    <p class={live.error ? "failed" : "loading"}>{live.error ? "Could not load the settings: " + live.error : "loading…"}</p>
  {:else}
    {#if head}
      <section class="card head t-{head.tone}" aria-label="Notifications">
        <span class="hicon">{@render icon(head.icon)}</span>
        <div class="htext">
          <h2>{head.title}{#if zone} <span class="zone small muted">{zone}</span>{/if}</h2>
          <p class="muted small">{head.text}</p>
        </div>
        <button class="btn" type="button" disabled={testing} onclick={sendTest}>{testing ? "Sending…" : "Send a test note"}</button>
      </section>
    {/if}
    {#if tested}
      <section class="card head" class:t-info={tested.ok} class:t-bad={!tested.ok} aria-label="Test note" aria-live="polite">
        <span class="hicon">{@render icon(tested.ok ? "bell" : "warn")}</span>
        <div class="htext">
          <h2>{tested.ok ? "Test note sent" : "The test note did not go"}</h2>
          <p class="muted small">{tested.text}</p>
        </div>
      </section>
    {/if}

    {#if doc && defs && quiet}
    <section class="sec" aria-labelledby="kinds-h">
      <div class="sh"><h2 class="lbl" id="kinds-h">What notifies you</h2>
        <span class="muted small">each kind on or off for every project; a project can differ, below · off by default: the lead asks you, a project is idle</span></div>
      <div class="card">
        {#each KINDS as k (k)}
          {@const t = KIND_TEXT[k]}
          {@const chip = DELAYED.includes(k) ? delayChip(delay) : ""}
          <div class="kind" title={narrow.current ? t.title(example) : undefined}>
            <Toggle checked={machineKind(doc, defs, k)} label={t.name} disabled={locked} onchange={(on) => change(setKind(k, on))} />
            <div class="ktext">
              <strong>{t.name}</strong>{#if chip} <span class="chip">{chip}</span>{/if}
              <div class="muted small">{t.what}</div>
              {#if k === "needs_you"}
                <label class="lead">
                  <Checkbox checked={leadHandlesOf(doc, defs)} disabled={locked} aria-label="only when no lead is running"
                    onCheckedChange={(v, d) => { d.cancel(); change(setLeadHandles(v === true)); }}>
                    <CheckboxIndicator />
                  </Checkbox>
                  <span>only when no lead is running <span class="muted">· while the lead runs, it acts on these</span></span>
                </label>
              {/if}
            </div>
            <code class="ktitle small">{t.title(example)}</code>
          </div>
        {/each}
      </div>
    </section>

    <section class="sec" aria-labelledby="delay-h">
      <div class="sh"><h2 class="lbl" id="delay-h">Wait before “waits on you”</h2><span class="muted small">for a dialog and the lead's question</span></div>
      <div class="card pad delay">
        <Segmented label="Wait before a waits-on-you note" options={delayOptions(delay)} value={String(delay)} disabled={locked}
          onchange={(v) => change(setDelay(Number(v)))} />
        <span class="muted small">No dialog note goes while you are looking at the agent's pane or its obor web view. Otherwise a worker's dialog notifies after 5 s (or this wait, if shorter), other agents' dialogs and the lead's question after this wait. Answer before then and no note goes; a dialog's note goes away once answered.</span>
      </div>
    </section>

    {#if a.click_focus}
    <section class="sec" aria-labelledby="click-h">
      <div class="sh"><h2 class="lbl" id="click-h">A click on a note opens</h2><span class="muted small">the note's agent, task or project</span></div>
      <div class="card pad delay">
        <Segmented label="A click on a note opens" options={CLICKS} value={click} disabled={locked}
          onchange={(v) => change(setClick(v as Click))} />
        <span class="muted small">Falls back to obor web when the terminal cannot be focused.</span>
      </div>
    </section>
    {/if}

    <section class="sec" aria-labelledby="quiet-h">
      <div class="sh"><h2 class="lbl" id="quiet-h">Quiet hours</h2><span class="muted small">every day, in every project · a failed restart and obor web open to the internet still show</span></div>
      <div class="card pad">
        <QuietHours {...quiet} {zone} disabled={locked} onchange={(p) => change(setQuiet(p))} />
      </div>
    </section>
    {/if}

    <section class="sec" aria-labelledby="projects-h">
      <div class="sh"><h2 class="lbl" id="projects-h">Projects</h2><span class="muted small">mute one for a while, or let it differ from this machine</span></div>
      {#if a.projects.length}
        <div class="card plist">
          {#if doc}<div class="phead lbl" aria-hidden="true"><span>Project</span><span>Notes</span><span>Kinds</span><span></span></div>{/if}
          {#each a.projects as p (p.name)}
            {@const st = p.state}
            {@const custom = st && doc && defs ? kindsDiffer(st, doc, defs).length > 0 : false}
            {@const isOpen = opened === p.name}
            <div class="prow" class:stopped={p.stopped} class:muted-row={st?.muted} class:custom={custom && !st?.muted}
              bind:this={rows[p.name]} data-project={p.name}>
              <div class="pmain">
                <span class="pname"><strong class="ell" title={p.name}>{p.name}</strong>{#if p.stopped}<span class="muted small">stopped</span>{/if}</span>
                {#if st && doc && defs}
                <span class="pnotes"><Pill text={muteText(st)} tone={st.muted ? "wait" : "idle"} dot={false} /></span>
                <span class="pkinds small" class:muted={!custom}>{kindsText(st, doc, defs)}</span>
                <span class="pacts">
                  {#if st.muted}
                    <button class="btn" type="button" disabled={locked} onclick={() => change(setMute(p.name, null))}>Unmute</button>
                  {:else}
                    <Menu presentation={narrow.current ? "sheet" : "popover"}
                      onAction={(id) => { const c = choices.find((m) => m.id === id); if (c) change(setMute(p.name, c.mute)); }}>
                      <MenuTrigger class="btn" disabled={locked} aria-label="Mute {p.name}…">Mute…</MenuTrigger>
                      <MenuContent class="mute-menu" align="end">
                        {#each choices as c (c.id)}<MenuItem value={c.id}>{muteChoiceText(c)}</MenuItem>{/each}
                      </MenuContent>
                    </Menu>
                  {/if}
                  <button class="btn" class:ghost={!isOpen} type="button" aria-expanded={isOpen}
                    aria-controls="kinds-{p.name}" onclick={() => (opened = isOpen ? "" : p.name)}>{isOpen ? "Done" : "Customise"}</button>
                </span>
                {/if}
              </div>
              {#if isOpen && st && doc && defs}
                <div class="pkindsedit" id="kinds-{p.name}">
                  {#each PROJECT_KINDS as k (k)}
                    {@const choice = projectChoice(doc, p.name, k)}
                    <div class="kr">
                      <span class="krname" class:set={choice !== "machine"}>{KIND_TEXT[k].name}</span>
                      <Segmented label="{KIND_TEXT[k].name} in {p.name}" options={choiceOptions(machineKind(doc, defs, k))}
                        value={choice} disabled={locked}
                        onchange={(v) => change(setProjectKind(p.name, k as NoteKind, v === "machine" ? null : v === "on"))} />
                    </div>
                  {/each}
                  <p class="muted small">“This machine” follows the kind's switch above; On or Off holds for this project whatever that switch says. A mute sits over all of it.</p>
                </div>
              {/if}
            </div>
          {/each}
        </div>
        {#if doc}<p class="muted small foot">Every project on this machine, stopped ones too. A mute holds every kind; when it ends, nothing is sent for what came in meanwhile.</p>{/if}
      {:else}
        <p class="muted small">No project on this machine yet.</p>
      {/if}
      {#each a.left_behind ?? [] as l (l.name)}
        {@const held = heldText(l)}
        <div class="card left">
          <strong class="ell" title={l.name}>{l.name}</strong>
          <span class="small muted ltext">not a project on this machine any more{held ? " · " + held : ""}</span>
          <button class="btn" type="button" disabled={locked} onclick={() => change(removeProject(l.name))}>Remove</button>
        </div>
      {/each}
    </section>

    <p class="muted small">You change this file here or by hand. A project's lead may change it too; obor denies every other agent.</p>
  {/if}

  <section class="sec group" aria-labelledby="plugins-h">
    <div class="sh">
      <h2 class="lbl" id="plugins-h" tabindex="-1" bind:this={pluginsHead}>Plugins</h2>
      <span class="muted small">{narrow.current ? "run by obor web" : "programs you added, run by obor web for as long as it runs"}</span>
      {#if plugins.live.data}<Stale error={plugins.live.error} />{/if}
    </div>
    <Plugins store={plugins} at={plugin} {log} />
  </section>

  <section class="sec group" aria-labelledby="devices-h">
    <div class="sh">
      <h2 class="lbl" id="devices-h" tabindex="-1" bind:this={reachHead}>Other devices</h2>
      {#if reach.data?.local}<span class="muted small path">this machine always has <code>{reach.data.local}</code></span>{/if}
      {#if reach.data}<Stale error={reach.error} />{/if}
    </div>
    <Reach reach={reach.data} error={reach.error} />
  </section>
</div>

<style>
  .settings { max-width: 980px; margin: 0; gap: 26px; }
  .path { min-width: 0; overflow-wrap: anywhere; }
  .jump { display: flex; flex-wrap: wrap; gap: 8px; }
  .jump a { display: inline-flex; align-items: center; gap: 8px; height: 32px; padding: 0 12px; border-radius: 8px;
    border: 1px solid var(--line); color: var(--fg-2); }
  .jump a:hover { border-color: var(--faint); text-decoration: none; }
  .alarm { width: 8px; height: 8px; border-radius: 50%; background: var(--bad); }
  .alarm.wait { background: var(--wait); }
  .need { color: var(--wait); }
  .sh h2:focus { outline: none; }
  .save { margin-left: auto; color: var(--ok); }
  .save.bad { color: var(--bad); }
  .lines:empty { display: none; }
  .line { margin: 0; padding: 10px 14px; border-radius: 10px; font-size: 13px; color: var(--c);
    border: 1px solid color-mix(in srgb, var(--c) 35%, transparent); background: color-mix(in srgb, var(--c) 8%, transparent); }
  .line.wait { --c: var(--wait); }
  .line.bad { --c: var(--bad); }

  .head { display: flex; flex-wrap: wrap; align-items: center; gap: 14px; padding: 16px 18px; --c: var(--ok); }
  .head.t-wait { --c: var(--wait); } .head.t-bad { --c: var(--bad); } .head.t-info { --c: var(--info); }
  .head:not(.t-ok) { border-color: color-mix(in srgb, var(--c) 40%, var(--line)); }
  .hicon { width: 40px; height: 40px; border-radius: 10px; flex: none; display: flex; align-items: center; justify-content: center;
    color: var(--c); background: color-mix(in srgb, var(--c) var(--tint), transparent); }
  .htext { flex: 1; min-width: 220px; }
  .htext h2 { margin: 0; font-size: 15px; }
  .htext h2 .zone { font-weight: 400; white-space: nowrap; }
  .htext p { margin: 2px 0 0; overflow-wrap: anywhere; }

  .sec { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
  .sh { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; }
  .pad { padding: 14px 16px; }

  .kind { display: flex; align-items: flex-start; gap: 14px; padding: 12px 16px; border-top: 1px solid var(--line-soft); }
  .kind:first-child { border-top: 0; }
  .kind :global(.ui-toggle) { margin-top: 1px; }
  .ktext { flex: 1; min-width: 0; }
  .ktitle { flex: none; width: 260px; background: none; padding: 0; color: var(--muted); overflow-wrap: anywhere; }
  .chip { font-size: 11px; font-weight: 500; padding: 1px 7px; border-radius: 999px; white-space: nowrap; color: var(--wait);
    background: color-mix(in srgb, var(--wait) var(--tint), transparent); }
  .lead { display: flex; align-items: center; gap: 8px; margin-top: 8px; font-size: 12px; color: var(--fg-2); cursor: pointer; }

  .delay { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 16px; }
  .delay > span { flex: 1; min-width: 240px; }

  .phead, .pmain { display: grid; grid-template-columns: minmax(0, 240px) 170px minmax(0, 1fr) auto; align-items: center; gap: 12px; }
  .phead { padding: 10px 16px; }
  .prow { border-top: 1px solid var(--line-soft); }
  .pmain { padding: 9px 16px; }
  .prow.stopped .pmain { opacity: 0.6; }
  .prow.muted-row { box-shadow: inset 3px 0 0 var(--wait); }
  .prow.custom { box-shadow: inset 3px 0 0 var(--accent); }
  .pname { display: flex; align-items: baseline; gap: 8px; min-width: 0; }
  .pacts { display: flex; gap: 6px; justify-content: flex-end; }
  .pacts :global(.btn) { height: 28px; }
  .pkindsedit { padding: 0 16px 10px 19px; }
  .kr { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 10px; padding: 8px 0; border-top: 1px solid var(--line-soft); }
  .krname { flex: 1; min-width: 200px; }
  .krname.set { font-weight: 600; }
  .pkindsedit p { margin: 8px 0 0; }
  .foot { margin: 0; }
  .group { border-top: 1px solid var(--line-soft); padding-top: 26px; }
  .left { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 12px 16px; }
  .ltext { flex: 1; min-width: 200px; }
  :global(.mute-menu[data-presentation="sheet"]) { padding: 8px 8px calc(8px + var(--sab)); }
  :global(.mute-menu[data-presentation="sheet"] [data-slot="menu-item"]) { min-height: var(--ui-touch); padding-inline: 12px; font-size: 15px; }

  @media (max-width: 700px) {
    .jump a { height: var(--ui-touch); }
    .kind { flex-direction: row-reverse; padding: 12px 14px; }
    .ktitle { display: none; }
    .lead { min-height: var(--ui-touch); margin-top: 4px; }
    .lead :global([data-slot="checkbox"]) { width: 20px; height: 20px; }
    .delay :global(.ui-seg) { width: 100%; flex-wrap: nowrap; }
    .delay :global(.ui-seg [data-slot="segmented-control-item"]) { flex: 1 1 0; height: 40px; padding: 0 4px; font-size: 13px; }
    .delay > span { min-width: 0; }
    .phead { display: none; }
    .pmain { grid-template-columns: minmax(0, 1fr) auto; grid-template-areas: "name notes" "kinds kinds" "acts acts"; padding: 12px 14px; gap: 8px; }
    .pname { grid-area: name; }
    .pnotes { grid-area: notes; }
    .pkinds { grid-area: kinds; }
    .pacts { grid-area: acts; }
    .pacts > :global(*) { flex: 1 1 0; }
    .pacts :global(.btn) { height: var(--ui-touch); width: 100%; }
    .pkindsedit { padding: 0 14px 10px 17px; }
    .kr :global(.ui-seg) { width: 100%; }
    .kr :global(.ui-seg [data-slot="segmented-control-item"]) { flex: 1 1 auto; height: 40px; }
    .krname { min-width: 0; flex-basis: 100%; }
    .left :global(.btn) { height: var(--ui-touch); }
  }
</style>
