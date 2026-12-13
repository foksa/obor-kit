<script lang="ts">
  // QuietHours is the daily quiet hours: a switch, From and To (every day; no weekdays), on the host's clock — zone
  // names it ("host time, CET") where the browser's clock differs, "" shows nothing. Off keeps the times, shown
  // disabled. A time is committed on blur or Enter; one that is not a whole time, or equal to the other, stays in its
  // field with its message and changes nothing. onchange gets the whole period each time.
  import { timeError } from "../lib/settings";
  import Toggle from "./Toggle.svelte";
  import TimeField from "./TimeField.svelte";

  type Period = { enabled: boolean; from: string; to: string };
  let { enabled, from, to, zone = "", disabled = false, onchange }:
    Period & { zone?: string; disabled?: boolean; onchange: (p: Period) => void } = $props();

  function commit(which: "from" | "to", v: string | null): string {
    const err = timeError(v, which === "from" ? to : from);
    if (!err) onchange({ enabled, from, to, [which]: v as string });
    return err;
  }
</script>

<div class="quiet">
  <div class="qrow">
    <span class="qname">Quiet hours</span>
    <Toggle checked={enabled} label="Quiet hours" {disabled} onchange={(on) => onchange({ enabled: on, from, to })} />
    <span class="qtimes">
      <span class="qfield"><span class="small muted" aria-hidden="true">From</span>
        <TimeField value={from} label="Quiet from" disabled={disabled || !enabled} commit={(v) => commit("from", v)} /></span>
      <span class="qfield"><span class="small muted" aria-hidden="true">to</span>
        <TimeField value={to} label="Quiet to" disabled={disabled || !enabled} commit={(v) => commit("to", v)} /></span>
    </span>
    {#if zone}<span class="qzone small muted">{zone}</span>{/if}
  </div>
  <p class="muted small">At {to}, one note per project listing what fell due in these hours and is still open. What you
    answered or what ended sends nothing; idle is never listed.</p>
</div>

<style>
  .quiet { display: flex; flex-direction: column; gap: 12px; }
  .qrow { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 16px; }
  .qname { display: none; }
  .qtimes { display: flex; flex-wrap: wrap; gap: 12px 16px; }
  .qfield { display: inline-flex; align-items: center; gap: 8px; }
  .qzone { white-space: nowrap; }
  p { margin: 0; }
  @media (max-width: 700px) {
    .qname { display: block; flex: 1; }
    .qtimes { flex: 1 0 100%; flex-wrap: nowrap; gap: 10px; }
    .qfield { flex: 1 1 0; min-width: 0; flex-direction: column; align-items: stretch; gap: 4px; }
  }
</style>
