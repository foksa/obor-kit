<script lang="ts">
  // Reach is the Settings page's other-devices card: whether other devices can open obor web, at which addresses, and
  // if not, why, in Go's words (GET /api/reach). It is read only: a command that changes Tailscale is shown to copy.
  // The no-login warning shows exactly while a way in is open.
  import { href } from "../lib/route";
  import { reachTone, waysIn } from "../lib/reach";
  import type { Reach } from "../client/types";
  import Command from "./Command.svelte";

  let { reach, error = "" }: { reach: Reach | null; error?: string } = $props();
  const open = $derived(reach ? waysIn(reach) : []);
  const offWays = $derived(open.filter((way) => way.kind !== "listen"));
</script>

{#if !reach}
  <p class={error ? "none bad" : "none muted"}>{error ? "Could not read whether other devices can open obor web: " + error : "loading…"}</p>
{:else}
  <div class="card reach t-{reachTone(reach)}" data-state={reach.state}>
    <div class="head" aria-live="polite">
      <span class="icon">
        <svg width="18" height="18" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><circle cx="8" cy="8" r="6.2"></circle><path d="M1.8 8h12.4M8 1.8c2 2 2.6 4 2.6 6.2S10 12.2 8 14.2C6 12.2 5.4 10.2 5.4 8S6 3.8 8 1.8"></path></svg>
      </span>
      <div class="text">
        <h3>{reach.title}</h3>
        {#if reach.reason}<p class="small muted">{reach.reason}</p>{/if}
        {#if reach.state === "could-not-ask"}<p class="small muted">obor asks again every 30 s.</p>{/if}
      </div>
    </div>

    {#each open as way (way.address + way.kind)}
      <div class="part">
        {#if way.kind !== "listen"}<p class="small muted">through <code>tailscale {way.kind}</code></p>{/if}
        <Command text={way.address + "/"} />
      </div>
    {/each}

    {#if reach.warning}<p class="warning"><strong>No login.</strong> {reach.warning}</p>{/if}

    {#if offWays.length}
      <div class="part">
        <p class="small muted">To turn {offWays.length > 1 ? "them" : "it"} off, in a terminal tab on this machine:</p>
        {#each offWays as way (way.address + way.kind)}
          {#if way.off}<Command text={way.off} />
          {:else}<p class="small muted"><code>{way.address}/</code> is open for as long as its <code>tailscale {way.kind}</code> runs in a terminal: end it there with Ctrl-C.</p>{/if}
        {/each}
        {#if reach.off_note}<p class="small muted">{reach.off_note}</p>{/if}
      </div>
    {:else if reach.on_note && reach.on}
      <div class="part">
        <p class="small muted">To {reach.state === "other-port" ? "point it at obor web" : "turn it on"}, in a terminal tab on this machine:</p>
        <Command text={reach.on} />
        <p class="small muted">{reach.on_note}</p>
        <p class="small muted">Your tailnet needs HTTPS certificates switched on once: <a href={href.help("Other devices")}>Help, Other devices</a> has that step.</p>
      </div>
    {/if}
  </div>
{/if}

<style>
  .none { margin: 0; overflow-wrap: anywhere; }
  .none.bad { color: var(--bad); }
  .reach { display: flex; flex-direction: column; gap: 14px; padding: 16px 18px; --c: var(--idle); }
  .t-ok { --c: var(--ok); } .t-wait { --c: var(--wait); } .t-bad { --c: var(--bad); } .t-info { --c: var(--info); }
  .t-bad, .t-wait { border-color: color-mix(in srgb, var(--c) 40%, var(--line)); }
  .head { display: flex; align-items: center; gap: 14px; }
  .icon { width: 40px; height: 40px; border-radius: 10px; flex: none; display: flex; align-items: center; justify-content: center;
    color: var(--c); background: color-mix(in srgb, var(--c) var(--tint), transparent); }
  .text { flex: 1; min-width: 0; }
  h3 { margin: 0; font-size: 15px; }
  p { margin: 0; overflow-wrap: anywhere; }
  .text p { margin-top: 2px; }
  .part { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .warning { --w: var(--wait); padding: 10px 14px; border-radius: 10px; font-size: 13px;
    border: 1px solid color-mix(in srgb, var(--w) 40%, transparent); background: color-mix(in srgb, var(--w) 8%, transparent); }
  .warning strong { color: var(--w); }
  .t-bad .warning { --w: var(--bad); }
  @media (max-width: 700px) { .icon { display: none; } }
</style>
