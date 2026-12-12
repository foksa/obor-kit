<script lang="ts">
  // Steps is README's first steps in one card: each its number, title, text and commands, and, with states, what the
  // page knows of it: a check when it is done, the accent number on the first one that is not, its state beside the
  // title (announced when it changes). Nothing folds or moves by itself.
  import { md } from "../lib/md";
  import type { Step, StepState } from "../lib/start";
  import Command from "./Command.svelte";
  import Pill from "./Pill.svelte";

  let { steps, states = undefined }: { steps: Step[]; states?: StepState[] } = $props();
  const next = $derived(states ? states.findIndex((s) => !s.done) : -1);
  const noTask = () => "#/"; // README's steps name no task
</script>

<ol class="card steps">
  {#each steps as step, i (step.title)}
    {@const state = states?.[i]}
    <li class="step" data-done={state?.done ? "" : undefined} aria-current={i === next ? "step" : undefined}>
      <span class="no">
        {#if state?.done}<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" role="img" aria-label="{i + 1}, done"><path d="M3.5 8.5l3 3 6-7"></path></svg>
        {:else}{i + 1}{/if}
      </span>
      <div class="body">
        <div class="head">
          <h3>{step.title}</h3>
          {#if states}
            <span class="state" aria-live="polite">
              {#if state?.text}
                {#if state.href}<a href={state.href}><Pill tone={state.tone} text={state.text} /></a>
                {:else}<Pill tone={state.tone} text={state.text} />{/if}
              {/if}
            </span>
          {/if}
        </div>
        {#each step.parts as part, k (k)}
          {#if part.kind === "text"}<div class="prose">{@html md(part.text, noTask)}</div>
          {:else}<Command text={part.text} prose={part.kind === "paste"} />{/if}
          {#if state?.error && part.kind === "command"}<p class="error mono small">{state.error}</p>{/if}
        {/each}
      </div>
    </li>
  {/each}
</ol>

<style>
  .steps { list-style: none; margin: 0; padding: 0; }
  .step { display: grid; grid-template-columns: 28px minmax(0, 1fr); gap: 16px; padding: 18px 20px; border-bottom: 1px solid var(--line-soft); }
  .step:last-child { border-bottom: 0; }
  .no {
    width: 28px; height: 28px; border-radius: 50%; display: flex; align-items: center; justify-content: center;
    font-size: 13px; font-weight: 600; color: var(--muted); border: 1px solid var(--line-strong);
  }
  .step[aria-current] .no { background: var(--accent); color: var(--accent-fg); border-color: var(--accent); }
  .step[data-done] .no { background: color-mix(in srgb, var(--ok) var(--tint), transparent); color: var(--ok); border-color: transparent; }
  .body { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; min-height: 28px; }
  h3 { margin: 0; font-size: 15px; font-weight: 600; color: var(--fg); }
  .state { min-width: 0; }
  .state:empty { display: none; }
  /* a state is a sentence: it wraps where it has no room */
  .state :global(.pill) { height: auto; min-height: 22px; padding-block: 2px; border-radius: 11px; white-space: normal; overflow-wrap: anywhere; }
  .prose :global(:is(p, ul, ol)) { max-width: 72ch; }
  .prose :global(ul) { list-style: disc; } /* a list inside the steps' own list would get a nested one's circles */
  .prose :global(> :last-child) { margin-bottom: 0; }
  .prose :global(strong) { color: var(--fg); font-weight: 600; }
  .error { margin: 0; color: var(--bad); overflow-wrap: anywhere; }
  @media (max-width: 860px) { .step { gap: 12px; padding: 16px 14px; } }
</style>
