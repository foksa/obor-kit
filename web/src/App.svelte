<script lang="ts">
  // The shell: the sidebar (Fleet, Help and Settings; the fleet's projects, a struck bell on one whose notifications
  // are muted, its end on the host's clock (its zone named where the browser's offset differs), and none while the
  // settings file does not load; the shown project's pages
  // and its lead; each project's agents blocked at a dialog, from the projects list), the top bar (where
  // you are, a jump box, the live mark, the theme), and the routed page. An agent's console is viewport-tall and the shell does not scroll
  // around it; on a narrow screen the console's own header stands in for the top bar, and for the sidebar's bar too
  // while a phone's keyboard is open there. The Terminal's full screen hides the sidebar and the top bar.
  import { onDestroy } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import { router, go } from "./lib/router.svelte";
  import { href, pageKey } from "./lib/route";
  import { Live, mark } from "./lib/live.svelte";
  import { api } from "./lib/client";
  import { projects, holdProjects } from "./lib/projects.svelte";
  import { build, reload } from "./lib/build.svelte";
  import { needsYouOf, ownerWaitsOf, projectState, sidebarNeeds, waitingTitle, whyWord } from "./lib/fleet";
  import { feed, holdFeed } from "./lib/feed.svelte";
  import type { AgentRow, Machine, Waiting } from "./client/types";
  import Fleet from "./pages/Fleet.svelte";
  import Project from "./pages/Project.svelte";
  import Task from "./pages/Task.svelte";
  import Agent from "./pages/Agent.svelte";
  import Job from "./pages/Job.svelte";
  import Setup from "./pages/Setup.svelte";
  import Tasks from "./pages/Tasks.svelte";
  import Docs from "./pages/Docs.svelte";
  import ShownList from "./pages/Shown.svelte";
  import ShownPage from "./pages/ShownPage.svelte";
  import Help from "./pages/Help.svelte";
  import Settings from "./pages/Settings.svelte";
  import { agentsOf, dotState, findAgent, waitingOf, waitWord } from "./lib/agents";
  import { browserOffset, hostZone } from "./lib/settings";
  import Dot from "./ui/Dot.svelte";
  import NewBuild from "./ui/NewBuild.svelte";
  import icon from "./icon.svg?no-inline"; // the file index.html's tab icon names, not a second copy in the script

  const route = $derived(router.route);
  const narrow = new MediaQuery("max-width: 700px");
  const onConsole = $derived(route.kind === "a");

  // The projects list feeds the sidebar on every page (the fleet page shows the same read).
  onDestroy(holdProjects());

  const none = $derived(projects.data?.length === 0);
  let machine = $state.raw<Live<Machine> | null>(null);
  $effect(() => {
    if (!none) return;
    const read = new Live<Machine>((s) => api.machine(s)); // a new one each time: an old answer never decides
    machine = read;
    read.start();
    return () => {
      read.stop();
      machine = null;
    };
  });

  // The list feed feeds the shown project's Lead item (whatever the lead's status; the other agents are reached from the
  // project page, the console's switcher and the jump box, and while blocked at a dialog from the sidebar, which reads
  // them from the projects list), the console's switcher and the jump box's agent names.
  const shown = $derived(route.project !== "");
  $effect(() => {
    if (shown) return holdFeed();
  });
  const agentsWaiting = $derived(waitingOf(feed.items));

  // needs is what needs the owner in every project: needs-you records plus agents blocked at a dialog (an agent's
  // recorded wait on the owner waits for the owner and is not counted).
  const needs = $derived((projects.data || []).reduce((n, p) => n + needsYouOf(p), 0));

  // shownTitle is the title of the shown page at key (its route), once that page has read it; its id stands in until then.
  let shownTitle = $state({ key: "", title: "" });
  const shownKey = $derived(`${route.project}/${route.id}`);

  // crumbs is where you are, after the fleet.
  const crumbs = $derived.by(() => {
    const r = route;
    const c: { text: string; href?: string; mono?: boolean }[] = [];
    if (r.kind === "h") c.push({ text: "Help" });
    if (r.kind === "settings") c.push({ text: "Settings" });
    if (!r.project) return c;
    c.push({ text: r.project, href: r.kind === "p" ? undefined : href.project(r.project) });
    if (r.kind === "s") c.push({ text: "Setup" });
    if (r.kind === "tasks") c.push({ text: "Tasks" });
    if (r.kind === "docs") c.push({ text: "Docs", href: r.id ? href.docs(r.project) : undefined });
    if (r.kind === "docs" && r.id) c.push({ text: r.id, mono: true });
    if (r.kind === "shown") c.push({ text: "Shown" });
    if (r.kind === "x") {
      const title = shownTitle.key === shownKey ? shownTitle.title : "";
      c.push({ text: "Shown", href: href.shown(r.project) }, { text: title || r.id, mono: !title });
    }
    if (r.kind === "t") c.push({ text: r.id, mono: true });
    if (r.kind === "a") c.push({ text: "agent " + r.id, mono: true });
    if (r.kind === "j") c.push({ text: "job " + r.id, mono: true });
    return c;
  });
  $effect(() => {
    const tail = crumbs.map((c) => c.text).reverse();
    document.title = (needs ? `(${needs}) ` : "") + [...tail, "obor"].join(" · ");
  });

  // The jump box: a task id goes to its page, a project's name to the project, an agent's name (findAgent: the shown
  // project's first, then any project's, or the one name holding the text) to its console, anything else to the agent
  // of that name in the shown project.
  let jump = $state("");
  function onJump(e: SubmitEvent) {
    e.preventDefault();
    const q = jump.trim();
    if (!q) return;
    const list = projects.data || [];
    const proj = list.find((p) => p.name === q);
    const cur = route.project || (list.length === 1 ? list[0].name : "");
    let found: AgentRow | null;
    if (proj) go(href.project(proj.name));
    else if (/^t-\d+$/i.test(q) && cur) go(href.task(cur, q.toUpperCase()));
    else if ((found = findAgent(feed.rows, q, cur))) go(href.agent(found.project || cur, found.name));
    else if (cur) go(href.agent(cur, q));
    jump = "";
  }
  let jumpEl: HTMLInputElement | undefined = $state();
  function onKey(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") { e.preventDefault(); jumpEl?.focus(); }
  }

  // The theme: the system's until the toggle picks one (kept in localStorage "obor-theme").
  function toggleTheme() {
    const el = document.documentElement;
    const dark = matchMedia("(prefers-color-scheme: dark)").matches;
    let cur = el.getAttribute("data-theme") || (dark ? "dark" : "light");
    const next = cur === "dark" ? "light" : "dark";
    el.setAttribute("data-theme", next);
    try { localStorage.setItem("obor-theme", next); } catch { /* the choice lasts this page only */ }
  }
  let navOpen = $state(false);
</script>

<svelte:window onkeydown={onKey} />

<!-- A project's needs-you agents in the sidebar (sidebarNeeds): each opens its console; past the cap, "+N more" opens the
     project page, whose Needs you lists them all. -->
{#snippet needsYou(project: string, shown: Waiting[], more: number)}
  {#each shown as w (w.agent)}
    <a class="item sub need" class:on={route.kind === "a" && route.project === project && route.id === w.agent}
      href={href.agent(project, w.agent)} title={waitingTitle(w)}>
      <Dot state="needs-you" />
      {#if w.role === "lead"}<span class="ell nm">Lead</span>{:else}<span class="ell nm mono">{w.agent}</span>{/if}
      <span class="why">· {whyWord(w)}</span>
    </a>
  {/each}
  {#if more}<a class="item sub more-needs" href={href.project(project)} title="every agent that needs you, on the project page">+{more} more</a>{/if}
{/snippet}

<div class="shell" data-console={onConsole ? "" : undefined}>
  <nav class="side" class:open={navOpen} aria-label="obor">
    <div class="brand">
      <a href={href.fleet()} class="logo">
        <img src={icon} width="18" height="18" alt="">
        <span>obor</span>
      </a>
      <button class="btn ghost sm menu" aria-label="Menu" aria-expanded={navOpen} onclick={() => (navOpen = !navOpen)}>
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M2 4h12M2 8h12M2 12h12"></path></svg>
      </button>
    </div>
    <div class="items">
      <a class="item" class:on={route.kind === ""} href={href.fleet()}>
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="2" y="2" width="5" height="5" rx="1"></rect><rect x="9" y="2" width="5" height="5" rx="1"></rect><rect x="2" y="9" width="5" height="5" rx="1"></rect><rect x="9" y="9" width="5" height="5" rx="1"></rect></svg>
        Fleet
      </a>
      <a class="item" class:on={route.kind === "h"} href={href.help()}>
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><circle cx="8" cy="8" r="6.2"></circle><path d="M6.2 6.2a1.9 1.9 0 1 1 2.6 1.75c-.5.2-.8.6-.8 1.1v.4"></path><circle cx="8" cy="11.6" r="0.4" fill="currentColor"></circle></svg>
        Help
      </a>
      <a class="item" class:on={route.kind === "settings"} href={href.settings()}>
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M2 4h7M12 4h2M2 8h2M7 8h7M2 12h9M14 12h0"></path><circle cx="10.5" cy="4" r="1.5"></circle><circle cx="5.5" cy="8" r="1.5"></circle><circle cx="12.5" cy="12" r="1.5"></circle></svg>
        Settings
      </a>
    </div>
    <div class="items">
      <h2 class="lbl group">Projects</h2>
      {#each projects.data || [] as p (p.name)}
        {@const here = route.project === p.name}
        {@const state = projectState(p)}
        {@const need = needsYouOf(p)}
        {@const owner = ownerWaitsOf(p).length}
        <a class="item" class:on={here && route.kind === "p"} href={href.project(p.name)}>
          <Dot state={state} title={state} />
          <span class="ell">{p.name}</span>
          {#if p.muted}
            {@const zone = p.mute_until_text ? hostZone(p, browserOffset()) : ""}
            {@const why = p.mute_until_text ? `notifications muted until ${p.mute_until_text}${zone ? ` (${zone})` : ""}` : "notifications muted"}
            <svg class="bell" width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" role="img" aria-label={why}><title>{why}</title><path d="M4 11V7a4 4 0 0 1 6.5-3.1M12 7v4l1 1H5M6.5 13.5a1.6 1.6 0 0 0 3 0M2 2l12 12"></path></svg>
          {/if}
          <span class="meta mono">{p.busy}/{p.busy + p.free}</span>
          {#if need}<span class="badge bad" title="needs you">{need}</span>
          {:else if owner}<span class="badge wait" title="waiting for you">{owner}</span>{/if}
        </a>
        {#if here}
          <a class="item sub" class:on={route.kind === "s"} href={href.setup(p.name)}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><circle cx="8" cy="8" r="2.2"></circle><path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4"></path></svg>
            Setup
          </a>
          <a class="item sub" class:on={route.kind === "tasks"} href={href.tasks(p.name)}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M6 4h8M6 8h8M6 12h8"></path><circle cx="2.8" cy="4" r="0.9" fill="currentColor"></circle><circle cx="2.8" cy="8" r="0.9" fill="currentColor"></circle><circle cx="2.8" cy="12" r="0.9" fill="currentColor"></circle></svg>
            Tasks
          </a>
          <a class="item sub" class:on={route.kind === "docs"} href={href.docs(p.name)}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M4 1.8h5.2L12.5 5v9.2H4z"></path><path d="M9 1.8V5.2h3.5M6.2 8.2h4M6.2 11h4"></path></svg>
            Docs
          </a>
          <a class="item sub" class:on={route.kind === "shown" || route.kind === "x"} href={href.shown(p.name)}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="2" y="2.5" width="12" height="8.5" rx="1.5"></rect><path d="M5.5 13.8h5M8 11v2.8"></path></svg>
            Shown
            {#if p.shown_new}<span class="meta">{p.shown_new} new</span>{/if}
          </a>
          {@const lead = agentsOf(feed.rows, p.name).find((r) => r.role === "lead")}
          {@const needs = sidebarNeeds(p, false)}
          {#if lead || needs.shown.length}<h3 class="lbl sublbl">Agents</h3>{/if}
          {#if lead}
            {@const word = waitWord(lead, agentsWaiting)}
            <a class="item sub" class:on={route.kind === "a" && route.id === lead.name} href={href.agent(p.name, lead.name)} title={lead.name}>
              <Dot state={dotState(lead, agentsWaiting)} />
              <span class="ell nm">Lead</span>
              {#if word}<span class="word">{word}</span>{/if}
            </a>
          {/if}
          {@render needsYou(p.name, needs.shown, needs.more)}
        {:else}
          {@const needs = sidebarNeeds(p, true)}
          {@render needsYou(p.name, needs.shown, needs.more)}
        {/if}
      {:else}
        {#if projects.error}<p class="note">{projects.error}</p>
        {:else if projects.data}<p class="none">{machine?.data?.stopped.length ? "none running" : "none yet"}</p>{/if}
      {/each}
    </div>
  </nav>

  <div class="main">
    {#if !(onConsole && narrow.current)}
    <header class="top">
      <nav class="crumbs" aria-label="Breadcrumb">
        <a href={href.fleet()} class:here={!crumbs.length}>Fleet</a>
        {#each crumbs as c, i (i)}
          <span class="sep">/</span>
          {#if c.href}<a href={c.href} class:mono={c.mono}>{c.text}</a>{:else}<span class="here ell" class:mono={c.mono}>{c.text}</span>{/if}
        {/each}
      </nav>
      <form class="jump" onsubmit={onJump} role="search">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><circle cx="7" cy="7" r="5"></circle><path d="M11 11l3 3"></path></svg>
        <input bind:this={jumpEl} bind:value={jump} aria-label="Jump to a task, agent or project" placeholder="Jump to T-…, an agent, a project" />
        <kbd>⌘K</kbd>
      </form>
      <NewBuild newer={build.newer} onreload={reload} />
      <span class="live {mark.state}" title={mark.state === "on" ? "live: new records and a refresh every few seconds update the page" : mark.text}>
        <span class="ld"></span>{mark.state === "off" ? "" : mark.text}
      </span>
      <button class="btn ghost sm" aria-label="Light or dark" onclick={toggleTheme}>
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="1.5"></circle><path d="M8 2a6 6 0 0 1 0 12z" fill="currentColor"></path></svg>
      </button>
    </header>
    {/if}

    <main>
      {#key pageKey(route, router.n)}
        {#if route.kind === ""}<Fleet {machine} />
        {:else if route.kind === "p"}<Project project={route.project} />
        {:else if route.kind === "s"}<Setup project={route.project} />
        {:else if route.kind === "tasks"}<Tasks project={route.project} />
        {:else if route.kind === "docs"}<Docs project={route.project} path={route.id} section={route.section} />
        {:else if route.kind === "shown"}<ShownList project={route.project} />
        {:else if route.kind === "x"}{@const key = shownKey}<ShownPage project={route.project} id={route.id} ontitle={(title) => (shownTitle = { key, title })} />
        {:else if route.kind === "t"}<Task project={route.project} id={route.id} />
        {:else if route.kind === "a"}<Agent project={route.project} id={route.id} view={route.view} />
        {:else if route.kind === "j"}<Job project={route.project} id={route.id} />
        {:else if route.kind === "h"}<Help section={route.section} />
        {:else if route.kind === "settings"}<Settings open={route.id} plugin={route.plugin} log={route.log} />
        {/if}
      {/key}
    </main>
  </div>
</div>

<style>
  /* the screen's height is the dynamic viewport's (100dvh): Android Chrome's 100vh counts its URL bar's room even while
     the bar shows */
  /* the safe-area insets (app.css, 0 but on an iPhone's or iPad's Home Screen app and an iPhone in landscape): the shell
     keeps clear of the sides, the sidebar and the top bar of the status bar */
  .shell { display: flex; min-height: 100vh; min-height: 100dvh; padding: 0 var(--sar) 0 var(--sal); }
  .side {
    width: 240px; flex: none; background: var(--side); border-right: 1px solid var(--line-soft); padding: calc(14px + var(--sat)) 12px 14px;
    display: flex; flex-direction: column; gap: 18px; position: sticky; top: 0; height: 100vh; height: 100dvh; overflow-y: auto;
  }
  .brand { display: flex; align-items: center; justify-content: space-between; padding: 2px 6px; }
  .logo { display: flex; align-items: center; gap: 10px; color: var(--fg); font-weight: 700; font-size: 15px; }
  .logo:hover { text-decoration: none; }
  .menu { display: none; }
  .items { display: flex; flex-direction: column; gap: 2px; }
  .group { padding: 0 10px 6px; }
  .item {
    display: flex; align-items: center; gap: 10px; height: 34px; padding: 0 10px; border-radius: 7px;
    color: var(--fg-2); font-size: 13px; min-width: 0;
  }
  .item:hover { background: var(--surface-2); color: var(--fg); text-decoration: none; }
  .item.on { background: var(--surface-3); color: var(--fg); font-weight: 500; }
  .item.sub { padding-left: 28px; height: 30px; }
  .meta { margin-left: auto; flex: none; white-space: nowrap; font-size: 11px; color: var(--muted); }
  .bell { margin-left: auto; flex: none; color: var(--muted); }
  .bell + .meta { margin-left: 0; }
  .badge { flex: none; white-space: nowrap; font-size: 11px; font-weight: 600; padding: 1px 7px; border-radius: 999px; }
  .badge.bad { color: var(--bad); background: color-mix(in srgb, var(--bad) var(--tint), transparent); }
  .badge.wait { color: var(--wait); background: color-mix(in srgb, var(--wait) var(--tint), transparent); }
  .sublbl { margin: 6px 0 2px; padding: 0 10px 0 28px; }
  .word { margin-left: auto; font-size: 11px; color: var(--wait); }
  .need { gap: 8px; }
  .need .nm.mono { font-size: 12px; }
  .why { flex: none; font-size: 12px; color: var(--muted); }
  .more-needs { color: var(--muted); font-size: 12px; }
  .note { margin: 0; padding: 0 10px; font-size: 12px; color: var(--bad); }
  .none { margin: 0; padding: 0 10px; font-size: 12px; color: var(--muted); }

  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .top {
    display: flex; flex-wrap: wrap; align-items: center; gap: 10px 14px; padding: calc(10px + var(--sat)) 28px 10px;
    border-bottom: 1px solid var(--line-soft); position: sticky; top: 0; z-index: 5;
    background: color-mix(in srgb, var(--bg) 88%, transparent); backdrop-filter: blur(8px);
  }
  .crumbs { display: flex; align-items: center; gap: 8px; font-size: 13px; min-width: 0; flex: 1 1 200px; }
  /* one line: the page's own name gives way first, the links only when it has none left */
  .crumbs a { color: var(--muted); min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .crumbs .here { color: var(--fg); font-weight: 600; }
  .crumbs .here:not(a) { flex: 1 1 0; }
  .sep { color: var(--faint); }
  .jump {
    display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; border-radius: 8px;
    background: var(--surface); border: 1px solid var(--line); color: var(--muted); width: 280px; max-width: 100%;
  }
  .jump input { flex: 1; min-width: 0; background: transparent; border: 0; outline: 0; color: var(--fg); font-size: 13px; }
  kbd { font: 11px var(--mono); padding: 1px 5px; border-radius: 4px; border: 1px solid var(--line-strong); }
  .live { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--muted); }
  .ld { width: 7px; height: 7px; border-radius: 50%; background: var(--faint); }
  .live.on .ld { background: var(--ok); }
  .live.stale { color: var(--wait); }
  .live.stale .ld { background: var(--wait); }
  main { flex: 1; }
  /* an agent's console: the shell is what the screen shows (the visual viewport's, while a box has focus), exactly:
     no minimum makes it taller than that */
  .shell[data-console] {
    position: fixed; inset: var(--vvt, 0px) 0 auto 0; height: 100vh; height: var(--vvh, 100dvh); min-height: 0; overflow: hidden;
  }
  .shell[data-console] .side { height: 100%; }
  .shell[data-console] .main, .shell[data-console] main { min-height: 0; }
  .shell[data-console] main { display: flex; flex-direction: column; }
  /* the Terminal's full screen: the console alone */
  .shell[data-console]:has(:global(.agent-console[data-full])) :is(.side, .top) { display: none; }
  /* a phone's keyboard open on the console (a box has the focus): the console's one-line header is the top */
  @media (max-width: 700px) {
    .shell[data-console]:has(:global(.agent-console :is(textarea, [contenteditable="true"]):focus)) .side { display: none; }
  }

  @media (max-width: 860px) {
    .shell { flex-direction: column; }
    .side { width: auto; height: auto; position: static; gap: 8px; padding: calc(10px + var(--sat)) 16px 10px; }
    .menu { display: inline-flex; }
    .side:not(.open) .items { display: none; }
    /* below the sidebar here: stuck at the top, it keeps below the status bar (what scrolls under it is the system's) */
    .top { padding: 10px 16px; top: var(--sat); }
    .jump { width: 100%; }
    .shell[data-console] .side { height: auto; max-height: 60%; overflow-y: auto; flex: none; }
  }
</style>
