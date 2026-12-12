<script lang="ts">
  // The start page: what "/" shows on a machine with no obor project (Fleet decides). README's opening and its first
  // steps, each with what obor web knows of it. A project that registers while the page is open changes the steps'
  // states, not the page; the first one seen is followed while it is listed. Every read is a Live, so when obor web goes
  // away the page keeps its last states under the Stale mark.
  import { api } from "../lib/client";
  import { Live } from "../lib/live.svelte";
  import { projects } from "../lib/projects.svelte";
  import { md } from "../lib/md";
  import { href } from "../lib/route";
  import { go, replace } from "../lib/router.svelte";
  import { FIRST_STEPS, mergedTask, stepStates, stepsOf, whereText } from "../lib/start";
  import type { Help, ProjectView, TaskRow } from "../client/types";
  import { Button } from "@ui-sdk/svelte/button";
  import Section from "../ui/Section.svelte";
  import Stale from "../ui/Stale.svelte";
  import Steps from "../ui/Steps.svelte";
  import icon from "../icon-full.svg";

  // At "/" a click on Fleet or the logo would change the hash and end the steps; at "#/" it does nothing.
  if (!location.hash) replace(href.fleet());

  // README's text is read until it is there, then no more: it does not change under the reader.
  const help = new Live<Help>((s) => api.help(s));
  $effect(() => {
    help.start();
    return () => help.stop();
  });
  $effect(() => {
    if (help.data) help.stop();
  });
  const steps = $derived(stepsOf(help.data?.sections ?? []));
  const noTask = () => "#/"; // README's opening names no task

  let name = $state(""); // the project the steps follow
  $effect(() => {
    const listed = projects.data || [];
    if (listed.length && !listed.some((p) => p.name === name)) name = listed[0].name;
  });
  const project = $derived((projects.data || []).find((p) => p.name === name) ?? null);
  const shown = $derived(project?.name ?? "");

  let view = $state.raw<Live<ProjectView> | null>(null);
  let tasks = $state.raw<Live<TaskRow[]> | null>(null);
  $effect(() => {
    if (!shown) return;
    const p = shown;
    const v = new Live<ProjectView>((s) => api.view(p, s), p);
    const t = new Live<TaskRow[]>((s) => api.tasks(p, s), p);
    view = v;
    tasks = t;
    v.start();
    t.start();
    return () => {
      v.stop();
      t.stop();
      view = tasks = null;
    };
  });

  const states = $derived(stepStates(project, view?.data ?? null, tasks?.data ?? null));
  const done = $derived(states.filter((s) => s.done).length);
  const merged = $derived(mergedTask(tasks?.data ?? null));
  // a project that does not load fails its own reads too: its step says why
  const stale = $derived(projects.error || (project && !project.error ? view?.error || tasks?.error : "") || "");
</script>

<div class="page start">
  <header>
    <img src={icon} width="44" height="44" alt="">
    <div class="where">
      <h1>Set up your first project</h1>
      <span class="muted">{whereText(project, states)}</span>
    </div>
    <Stale error={stale} />
  </header>

  {#if help.data}
    <div class="prose intro">{@html md(help.data.intro, noTask)}</div>
    <Section title={FIRST_STEPS} count="{done} of {states.length} done">
      <p class="note">Run the commands in a terminal on the Mac that has obor. This page only shows them, and looks every few seconds at what is done.</p>
      <Steps {steps} {states} />
    </Section>

    {#if project && merged}
      <div class="banner ok">
        <span class="text"><strong>{merged} is merged.</strong> Give the lead the next change the same way. From now on this address opens on your projects; these steps are in <a href={href.help()}>Help</a>.</span>
        <span class="acts">
          <a class="btn primary" href={href.project(project.name)}>Open {project.name}</a>
          <Button class="btn" onclick={() => go(href.fleet())}>All projects</Button>
        </span>
      </div>
    {:else}
      <p class="note">Once a project is set up, this address opens on your projects. The steps stay on this page until you leave it, and are always in <a href={href.help()}>Help</a>.</p>
    {/if}
  {:else if help.error}
    <div>
      <p class="unread">Could not load the steps: {help.error}</p>
      {#if !project}<p class="muted">No obor project known on this machine yet: <code>obor init</code> in a project sets one up.</p>{/if}
    </div>
  {:else}
    <p class="loading">loading…</p>
  {/if}
</div>

<style>
  .start { max-width: 860px; }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 14px; }
  header img { flex: none; }
  .where { flex: 1; display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 13px; overflow-wrap: anywhere; }
  h1 { margin: 0; font-size: 20px; font-weight: 600; letter-spacing: -0.01em; }
  .intro :global(p) { margin: 0; max-width: 72ch; }
  .intro :global(strong) { color: var(--fg); font-weight: 600; }
  .note { margin: 0; max-width: 80ch; font-size: 13px; color: var(--muted); }
  .banner { gap: 12px 16px; padding: 14px 18px; }
  .banner .text { flex: 1 1 300px; color: var(--fg-2); }
  .banner strong { color: var(--fg); font-weight: 600; }
  .acts { display: flex; flex-wrap: wrap; gap: 8px; }
  .acts a:hover { text-decoration: none; }
  .unread { margin: 0 0 6px; color: var(--bad); }
  .unread + p { margin: 0; }
  @media (max-width: 860px) { .acts :global(.btn) { height: var(--ui-touch); } }
</style>
