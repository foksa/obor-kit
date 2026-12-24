<script lang="ts">
  // One shown page: its header (the title, who showed it, for which task and when, its size and path, the kind's own
  // controls, Copy link and Delete) and its body by kind. It reads the project's list and picks its own from it: an id the
  // list lacks after a good read is no page, or one deleted while it was open. The content is asked for when the revision
  // changes and swapped in place, so the reader's place, Fit or Full size and Wrap lines stay. Everything an agent wrote
  // reaches the page as a text node, through md, in an <img> or in ShownFrame's sandbox, never as HTML of obor web's own.
  // A page of several images is ShownImages', with no controls of its own.
  import { onDestroy, tick, untrack } from "svelte";
  import { AlertDialog, AlertDialogBackdrop, AlertDialogClose, AlertDialogContent, AlertDialogDescription, AlertDialogTitle, AlertDialogTrigger } from "@ui-sdk/svelte/alert-dialog";
  import { Drawer, DrawerBackdrop, DrawerContent, DrawerTitle } from "@ui-sdk/svelte/drawer";
  import { Toggle } from "@ui-sdk/svelte/toggle";
  import { Live } from "../lib/live.svelte";
  import { api } from "../lib/client";
  import { ApiError } from "../client/api";
  import { docLinks, outline, paths, splitTitle } from "../lib/docs";
  import { md } from "../lib/md";
  import { projects, rootOf } from "../lib/projects.svelte";
  import { href } from "../lib/route";
  import { go } from "../lib/router.svelte";
  import { kindWord, lineCount, repoPath, sizeText, startsWrapped, titleHeading } from "../lib/shown";
  import { topBar } from "../lib/topbar.svelte";
  import type { DocList, Shown } from "../client/types";
  import AgentLink from "../ui/AgentLink.svelte";
  import DocOutline from "../ui/DocOutline.svelte";
  import Rel from "../ui/Rel.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import ShownFrame from "../ui/ShownFrame.svelte";
  import ShownIcon from "../ui/ShownIcon.svelte";
  import ShownImage from "../ui/ShownImage.svelte";
  import ShownImages from "../ui/ShownImages.svelte";
  import ShownText from "../ui/ShownText.svelte";
  import Stale from "../ui/Stale.svelte";
  import TaskLink from "../ui/TaskLink.svelte";

  let { project, id, ontitle = undefined }: { project: string; id: string; ontitle?: (title: string) => void } = $props();
  // svelte-ignore state_referenced_locally (the page is keyed by its route: another page is a new component)
  const live = new Live<Shown[]>((s) => api.shown(project, s));
  live.start();
  onDestroy(() => live.stop());
  const bar = topBar();

  const page = $derived(live.data?.find((p) => p.id === id) ?? null);
  let last = $state.raw<Shown | null>(null); // the page as last listed: a deleted one keeps its title
  $effect(() => { if (page) last = page; });
  const head = $derived(page ?? last);
  const rev = $derived(page?.rev ?? 0);
  const kind = $derived(page?.kind ?? "");
  const title = $derived(head?.title ?? "");
  $effect(() => { if (title) ontitle?.(title); });
  const path = $derived(head ? repoPath(head.path, rootOf(project)) : "");

  // The text of a markdown, text or HTML page, asked for once per revision. A failed read is tried again after the list's
  // next good read; a 404 is a revision that has just gone, which that read settles, so it says nothing.
  let body = $state.raw<{ rev: number; kind: string; text: string } | null>(null);
  let failed = $state.raw<{ rev: number; error: string } | null>(null);
  let again = $state(0);
  $effect(() => {
    void again;
    const want = rev;
    const k = kind;
    if (!want || k === "image" || k === "images" || untrack(() => body?.rev === want)) return;
    const ctl = new AbortController();
    api.shownText(project, id, want, ctl.signal).then(
      (t) => {
        if (ctl.signal.aborted) return;
        body = { rev: want, kind: k, text: t.text };
        failed = null;
      },
      (e) => {
        if (!ctl.signal.aborted) failed = { rev: want, error: e instanceof ApiError && e.status === 404 ? "" : (e as Error).message };
      },
    );
    return () => ctl.abort();
  });
  $effect(() => {
    void live.at;
    untrack(() => { if (failed && failed.rev === rev) again++; });
  });
  const content = $derived(body && body.kind === kind ? body : null);
  const text = $derived(content?.text ?? "");

  // Markdown: the heading the title came from is cut from the body, and paths link to the docs git tracks.
  let docs = $state.raw<DocList | null>(null);
  $effect(() => {
    if (kind !== "markdown") return;
    const ctl = new AbortController();
    api.docs(project, ctl.signal).then((d) => (docs = d), () => { /* its paths stay plain text */ });
    return () => ctl.abort();
  });
  const source = $derived(kind === "markdown" ? text.replace(/\r\n?/g, "\n") : ""); // md's lines end in \n
  const links = $derived({ ...docLinks(project, new Set(paths(docs)), path), section: undefined });
  const html = $derived(source ? splitTitle(md(source, links), titleHeading(source, title)).rest : "");
  const heads = $derived(outline(source));
  let sections = $state(false);

  // Text: wrapped as its name says until the reader picks.
  let wrapped = $state<boolean | null>(null);
  const wrap = $derived(wrapped ?? startsWrapped(head?.path ?? ""));
  let pre: HTMLElement | undefined = $state();

  // The image: what is drawn now, why that is an older revision ("": it is not, or the new one is still loading), and
  // whether Fit | Full size has anything to switch.
  let image = $state.raw<{ rev: number; w: number; h: number } | null>(null);
  let imageStale = $state("");
  let full = $state(false);
  let fits = $state(true);
  let anyDrawn = $state(false); // of several images, one is drawn

  // Seen: once per revision, when its content (of several images, the first one drawn) is on the page and the page is
  // visible. A write that failed is sent again
  // after the list's next read; one that landed refreshes the sidebar's count.
  let visible = $state(document.visibilityState === "visible");
  let sent = 0;
  const shownRev = $derived((kind === "image" ? image?.rev : kind === "images" ? (anyDrawn ? rev : 0) : content?.rev) ?? 0);
  $effect(() => {
    const r = shownRev;
    if (!visible || !page || r <= page.seen_rev || r === sent) return;
    sent = r;
    api.shownSeen({ project, id, rev: r }).then(
      () => void projects.read().catch(() => { /* the next poll has it */ }),
      () => { if (sent === r) sent = 0; },
    );
  });

  // size is the header's: an image's pixels or a text's lines, once they are read, before the bytes.
  const size = $derived.by(() => {
    const bytes = sizeText(head?.bytes ?? 0);
    if (kind === "image") return image?.w ? `${image.w} × ${image.h} · ${bytes}` : bytes;
    if (!content || kind === "html") return bytes;
    const n = lineCount(text);
    return `${n} ${n === 1 ? "line" : "lines"} · ${bytes}`;
  });

  // Copy: a browser gives no clipboard on a plain http address that is not localhost. The text itself is then selected (a
  // link or a path on a line of its own), to copy by hand.
  let copied = $state("");
  let manual = $state("");
  let manualEl: HTMLElement | undefined = $state();
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));
  async function copy(what: "link" | "text" | `path ${string}`, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      manual = "";
      copied = what;
      clearTimeout(timer);
      timer = setTimeout(() => (copied = ""), 1500);
    } catch {
      if (what !== "text") manual = value;
      await tick();
      const el = what === "text" ? pre : manualEl;
      if (el) getSelection()?.selectAllChildren(el);
    }
  }
  const link = () => location.origin + location.pathname + href.shownPage(project, id);

  let deleting = $state(false);
  async function remove() {
    deleting = true;
    try {
      await api.shownDelete({ project, id });
    } catch (e) {
      deleting = false;
      throw e;
    }
  }
</script>

<svelte:document onvisibilitychange={() => (visible = document.visibilityState === "visible")} />

{#snippet all()}<a href={href.shown(project)}>All shown →</a>{/snippet}

{#snippet cannot(path: string)}
  <div class="card state">
    <strong>This browser cannot draw this image.</strong>
    <p class="mono small where">{path}</p>
    <button type="button" class="btn" onclick={() => copy(`path ${path}`, path)}><span aria-live="polite">{copied === `path ${path}` ? "Copied" : "Copy path"}</span></button>
  </div>
{/snippet}

<div class="page shown-page" style="--top: {bar.h}px">
  {#if !live.data}
    <p class={live.error ? "failed" : "loading"}>{live.error ? "Could not load this page: " + live.error : "loading…"}</p>
  {:else if !head}
    <div class="card state">
      <strong>There is no page {id} in {project}.</strong>
      <p>It was deleted, or the link lost its end where the terminal broke the line.</p>
      {@render all()}
    </div>
  {:else}
    <header class="head">
      <div class="who">
        <h1>{head.title}</h1>
        <div class="meta">
          <span class="kind"><ShownIcon kind={head.kind} />{kindWord(head)}</span>
          {#if head.agent}<span>shown by <AgentLink {project} agent={head.agent} /></span>{/if}
          {#if head.task}<span>for <TaskLink {project} task={head.task} chip /></span>{/if}
          <span>shown <Rel at={head.shown} /></span>
          {#if head.rev > 1}<span>updated <Rel at={head.updated} /></span>{/if}
          <span class="mono">{size}</span>
          <Stale error={live.error || (kind === "image" ? imageStale : content ? failed?.error : "") || ""} />
        </div>
        {#if head.path}<div class="mono small muted ell" title={head.path}>{path}</div>{/if}
      </div>
      {#if page || deleting}
        <div class="acts">
          {#if kind === "image" && image && (!fits || full)}
            <Segmented label="Size" options={[["fit", "Fit"], ["full", "Full size"]]} bind:value={() => (full ? "full" : "fit"), (v) => (full = v === "full")} />
          {:else if kind === "text" && content}
            <Toggle class="btn" pressed={wrap} onPressedChange={(on) => (wrapped = on)}>Wrap lines</Toggle>
            <button type="button" class="btn" onclick={() => copy("text", text)}><span aria-live="polite">{copied === "text" ? "Copied" : "Copy text"}</span></button>
          {:else if kind === "markdown" && heads.length >= 2}
            <button type="button" class="btn sections" onclick={() => (sections = true)}>Sections · {heads.length}</button>
          {/if}
          <button type="button" class="btn" onclick={() => copy("link", link())}><span aria-live="polite">{copied === "link" ? "Copied" : "Copy link"}</span></button>
          <AlertDialog pendingAnnouncement="Deleting the page"
            onOpenChange={(open, details) => { if (!open && details.returnValue === "confirm") go(href.shown(project)); }}>
            <AlertDialogTrigger class="btn">Delete</AlertDialogTrigger>
            <AlertDialogBackdrop />
            <AlertDialogContent class="shown-delete">
              <AlertDialogTitle>Delete this page?</AlertDialogTitle>
              <AlertDialogDescription>obor deletes its copy and the link stops working. The agent's own file stays. This cannot be undone.</AlertDialogDescription>
              <AlertDialogClose value="confirm" action={remove}>
                {#snippet render({ props, state })}
                  <p class="wrong" role="alert">{state.error instanceof Error ? "Could not delete it: " + state.error.message : ""}</p>
                  <div class="answers">
                    <AlertDialogClose class="btn">Cancel</AlertDialogClose>
                    <button {...props} class="btn danger">{state.pending ? "Deleting…" : "Delete"}</button>
                  </div>
                {/snippet}
              </AlertDialogClose>
            </AlertDialogContent>
          </AlertDialog>
        </div>
      {/if}
      {#if manual}
        <p class="manual small">This browser allows no copy at this address. Copy it by hand: <span class="mono" bind:this={manualEl}>{manual}</span></p>
      {/if}
    </header>

    {#if !page}
      {#if !deleting}
        <div class="card state">
          <strong>This page was deleted.</strong>
          <p>obor's copy is gone. The agent's own file was not touched.</p>
          {@render all()}
        </div>
      {/if}
    {:else if page.kind === "image"}
      <ShownImage {project} {id} {rev} path={page.path} alt={page.title} bind:full bind:fits bind:stale={imageStale} {cannot} ondrawn={(rev, w, h) => (image = { rev, w, h })} />
    {:else if page.kind === "images"}
      <ShownImages {project} {id} {rev} images={page.images ?? []} {cannot} ondrawn={() => (anyDrawn = true)} />
    {:else if !content}
      <p class={failed?.error ? "failed" : "loading"}>{failed?.error ? "Could not load this page: " + failed.error : "loading…"}</p>
    {:else if page.kind === "markdown"}
      <div class="read" class:outlined={heads.length >= 2}>
        <article class="card pad"><div class="prose">{@html html}</div></article>
        {#if heads.length >= 2}
          <aside class="toc" aria-label="On this page">
            <h2 class="lbl">On this page · {heads.length}</h2>
            <DocOutline headings={heads} />
          </aside>
        {/if}
      </div>
      <Drawer bind:open={sections}>
        <DrawerBackdrop />
        <DrawerContent class="shown-sections" initialFocus="content">
          <DrawerTitle>Sections</DrawerTitle>
          <DocOutline headings={heads} compact onpick={() => (sections = false)} />
        </DrawerContent>
      </Drawer>
    {:else if page.kind === "text"}
      <ShownText {text} {wrap} bind:pre />
    {:else}
      <ShownFrame html={text} agent={page.agent} rev={content.rev} />
    {/if}
  {/if}
</div>

<style>
  .shown-page { --scroll-clear: calc(var(--top) + 12px); gap: 16px; }
  .head { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 12px 20px; }
  .who { flex: 1 1 420px; min-width: 0; display: flex; flex-direction: column; gap: 8px; }
  h1 { margin: 0; font-size: 22px; font-weight: 600; line-height: 1.3; letter-spacing: -0.01em; overflow-wrap: anywhere; }
  .meta { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 14px; font-size: 12px; color: var(--muted); }
  .kind { display: inline-flex; align-items: center; gap: 6px; color: var(--fg-2); }
  .acts { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .acts :global(.btn[data-pressed]) { background: var(--surface-3); border-color: var(--fg-2); }
  .sections { display: none; }
  .manual { flex-basis: 100%; margin: 0; color: var(--fg-2); overflow-wrap: anywhere; }
  .state { display: flex; flex-direction: column; align-items: flex-start; gap: 10px; padding: 20px; }
  .state p { margin: 0; color: var(--muted); }
  .where { overflow-wrap: anywhere; }
  .pad { min-width: 0; padding: 24px 28px; }
  .read { display: grid; gap: 28px; align-items: start; grid-template-columns: minmax(0, 1fr); }
  .read.outlined { grid-template-columns: minmax(0, 1fr) 220px; }
  .toc {
    position: sticky; top: calc(var(--top) + 12px); max-height: calc(100vh - var(--top) - 24px); overflow-y: auto;
    display: flex; flex-direction: column; gap: 8px;
  }
  :global(.shown-delete) .wrong { margin: 0; color: var(--bad); font-size: 13px; }
  :global(.shown-delete) .wrong:empty { display: none; }
  .answers { display: flex; justify-content: flex-end; gap: 8px; }
  .danger { color: var(--bad); }
  :global(.shown-sections[data-slot="drawer-content"]) { gap: 8px; padding: 16px 12px calc(16px + var(--sab)); }

  @media (max-width: 1279px) {
    .read.outlined { grid-template-columns: minmax(0, 1fr); }
    .toc { display: none; }
    .sections { display: inline-flex; }
  }
  @media (max-width: 860px) {
    .who { flex-basis: 100%; }
    h1 { font-size: 18px; }
    .acts :global(.btn), .answers :global(.btn), .state .btn { height: var(--ui-touch); }
    .acts :global(.ui-seg [data-slot="segmented-control-item"]) { height: 36px; }
    .pad { padding: 14px 16px; }
  }
</style>
