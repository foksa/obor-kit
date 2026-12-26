<script lang="ts">
  // ShownRow is one shown page as a list item (its parent is a <ul>): the kind's icon, the title, whether the owner has
  // opened it (a word and a bold title, no colour), its agent, task and path, and when it was last shown. The title is
  // the link and covers the row; the agent and the task keep theirs above it. A narrow screen drops the path; brief (a
  // task's card) drops the task and the path. A page of several images says how many in the path's place, everywhere.
  // With onpick (the list) it starts with a checkbox above the link, ticked only as its caller says (its own
  // change is cancelled: it would hide a later one of the caller's); shift: Shift was held.
  import { Checkbox, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { kindWord, news, repoPath } from "../lib/shown";
  import { rootOf } from "../lib/projects.svelte";
  import { href } from "../lib/route";
  import type { Shown } from "../client/types";
  import AgentLink from "./AgentLink.svelte";
  import Rel from "./Rel.svelte";
  import ShownIcon from "./ShownIcon.svelte";
  import TaskLink from "./TaskLink.svelte";

  let { project, page, brief = false, ticked = false, onpick = undefined }: {
    project: string; page: Shown; brief?: boolean; ticked?: boolean; onpick?: (on: boolean, shift: boolean) => void;
  } = $props();
  const word = $derived(news(page));
</script>

<li class="srow">
  {#if onpick}
    <Checkbox class="tick" checked={ticked} aria-label="Select {page.title}"
      onCheckedChange={(on, d) => { d.cancel(); onpick(on === true, !!d.event && "shiftKey" in d.event && d.event.shiftKey); }}>
      <CheckboxIndicator />
    </Checkbox>
  {/if}
  <span class="kind"><ShownIcon kind={page.kind} size={18} /></span>
  <div class="what">
    <span class="line">
      <a class="title ell" class:unseen={!!word} href={href.shownPage(project, page.id)}>{page.title}</a>
      {#if word}<span class="news">{word}</span>{/if}
    </span>
    <span class="from">
      <AgentLink {project} agent={page.agent} />
      {#if page.task && !brief}<TaskLink {project} task={page.task} chip />{/if}
      {#if page.kind === "images"}<span>{kindWord(page)}</span>
      {:else if !brief}<span class="path mono ell" title={page.path}>{repoPath(page.path, rootOf(project))}</span>{/if}
    </span>
  </div>
  <span class="when"><Rel at={page.updated} /></span>
</li>

<style>
  .srow {
    position: relative; display: flex; align-items: center; gap: 14px; min-height: 62px; padding: 12px 16px;
    border-bottom: 1px solid var(--line-soft);
  }
  .srow:last-child { border-bottom: 0; }
  .srow:hover { background: var(--surface-2); }
  /* the checkbox takes clicks on the row's whole left edge, above the title's link: a near miss does not open the page.
     static: ui-sdk positions a checkbox on a touch screen, and the strip is the row's */
  .srow :global(.tick) { position: static; user-select: none; -webkit-user-select: none; }
  .srow :global(.tick)::after { content: ""; position: absolute; inset: 0 auto 0 0; z-index: 1; width: 40px; }
  .kind { display: flex; color: var(--muted); }
  .what { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
  .line { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .title { color: var(--fg-2); }
  .title.unseen { color: var(--fg); font-weight: 600; }
  /* the link covers its row, so its focus ring goes around the row (.ell would clip it) */
  .title::after { content: ""; position: absolute; inset: 0; }
  .title:focus-visible { outline: 0; }
  .title:focus-visible::after { outline: 2px solid var(--accent); outline-offset: -2px; border-radius: 10px; }
  .news {
    flex: none; padding: 0 7px; border: 1px solid var(--line-strong); border-radius: 999px; color: var(--fg); font-size: 11px;
    font-weight: 600;
  }
  .from { display: flex; align-items: center; gap: 10px; min-width: 0; font-size: 12px; color: var(--muted); }
  .from :global(a) { position: relative; z-index: 1; flex: none; }
  .when { flex: none; font-size: 12px; color: var(--muted); white-space: nowrap; }
  @media (max-width: 860px) {
    .path { display: none; }
    .srow :global(.tick) { width: 20px; height: 20px; }
    .srow :global(.tick)::after { width: var(--ui-touch); }
  }
</style>
