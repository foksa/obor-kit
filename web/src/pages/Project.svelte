<script lang="ts">
  // A project's dashboard: the Lead button beside its name (the lead's console), what needs you (the needs-you records, then the agents blocked at a dialog), what waits for you (the agents with a recorded wait on the owner), the running
  // agents' strip, what agents showed that you have not opened, the open review, the briefed role agents, the status row, the pipeline, the lanes, then the lead's watches, the
  // queue and the role agents beside the events.
  import { onDestroy } from "svelte";
  import { Live } from "../lib/live.svelte";
  import Stale from "../ui/Stale.svelte";
  import { api } from "../lib/client";
  import { href } from "../lib/route";
  import { agentStatusText, dur, now, roleName, splitTasks, unixOf } from "../lib/format";
  import { idleText, ownerWaitBanner } from "../lib/idle";
  import { fileName, reviewActive, reviewStageText, reviewTone } from "../lib/review";
  import { briefActive, briefCards, briefFirstLine, briefFull, briefStage, briefTone } from "../lib/brief";
  import { stageOf, taskOf } from "../lib/stages";
  import { WAITS_NEVER, laneSteps, pipelineOf, queuedForLane, waitChips } from "../lib/pipeline";
  import { projects, holdProjects } from "../lib/projects.svelte";
  import { news } from "../lib/shown";
  import type { AgentRow, Lane, ProjectView, Role, Shown, WaitItem } from "../client/types";
  import Pill from "../ui/Pill.svelte";
  import Note from "../ui/Note.svelte";
  import Dot from "../ui/Dot.svelte";
  import Stat from "../ui/Stat.svelte";
  import Section from "../ui/Section.svelte";
  import Stepper from "../ui/Stepper.svelte";
  import TaskLink from "../ui/TaskLink.svelte";
  import AgentLink from "../ui/AgentLink.svelte";
  import Linked from "../ui/Linked.svelte";
  import Rel from "../ui/Rel.svelte";
  import EventList from "../ui/EventList.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Background from "../ui/Background.svelte";
  import WaitRow from "../ui/WaitRow.svelte";
  import AgentStrip from "../ui/AgentStrip.svelte";
  import ShownRow from "../ui/ShownRow.svelte";

  let { project }: { project: string } = $props();
  // svelte-ignore state_referenced_locally (the page is keyed by its route: a new project or id is a new page)
  const live = new Live<ProjectView>((s) => api.view(project, s), project);
  live.start();
  onDestroy(() => live.stop());
  // The agents waiting for the owner are the projects list's (the shell's read, shared); the strip's agents are
  // /api/v1/agents', read again with the page.
  onDestroy(holdProjects());
  // svelte-ignore state_referenced_locally (keyed by its route, as above)
  const agentsLive = new Live<AgentRow[]>((s) => api.agents(project, s));
  agentsLive.start();
  onDestroy(() => agentsLive.stop());
  // What the project's agents showed, last shown first; a failed read leaves the section as it was (absent at first).
  // svelte-ignore state_referenced_locally (keyed by its route, as above)
  const shownLive = new Live<Shown[]>((s) => api.shown(project, s));
  shownLive.start();
  onDestroy(() => shownLive.stop());
  const unseen = $derived((shownLive.data || []).filter((p) => news(p)));
  const waitingAgents = $derived((projects.data || []).find((p) => p.name === project)?.waiting || []);
  // An agent blocked at a dialog needs you (one that also has a recorded wait too); a recorded wait alone waits for you.
  const blockedAgents = $derived(waitingAgents.filter((w) => w.blocked));
  const ownerWaits = $derived(waitingAgents.filter((w) => !w.blocked));
  const toRoleAgents = () => document.getElementById("role-agents")?.scrollIntoView({ behavior: "smooth", block: "start" });

  const v = $derived(live.data);
  // Needs you counts its records and the agents blocked at a dialog.
  const needCount = $derived((v?.needs_you.length || 0) + blockedAgents.length);
  // The owner-wait is in force whatever the pipeline does; the idle banner words it too while the project is idle.
  const ownerWait = $derived(ownerWaitBanner(v?.idle, v?.owner_wait));
  const lanes = $derived(v?.lanes || []);
  const busy = $derived(lanes.filter((l) => !l.free));
  const free = $derived(lanes.filter((l) => l.free));
  // task is the view's task of an id: its title, phase, lane and step read the same on every section.
  const task = (id: string | null | undefined) => taskOf(v, id);
  const q = $derived(v?.queue);
  const waiting = $derived(q?.waiting || []);

  // The pipeline's six blocks.
  const pipeline = $derived(pipelineOf(q, busy));
  // The queue counts only the dispatches with no lane yet: a task in the merge loop holds its lane.
  const queued = $derived(queuedForLane(waiting, busy));
  const never = $derived(waiting.filter((w) => w.waits_on === WAITS_NEVER).length);

  const roles = $derived.by((): Role[] => {
    const rs = v?.roles || [];
    return v?.lead ? [v.lead, ...rs] : rs;
  });
  // ageOf is how long serve has seen agent's pane in its status (seconds; undefined: serve sees no pane of it).
  const ageOf = (agent: string | undefined, lane = "") =>
    (v?.agents || []).find((a) => a.name === agent && (a.lane || "") === lane)?.age;
  const jobStep = (id: string) => id.split("/").slice(2).join("/") || id;
  const briefed = $derived(briefCards(v?.roles || []));
  const events = $derived((v?.events || []).map((e) => ({ ...e, project })));
  let filter = $state("All");
  const warn = $derived.by(() => {
    const s = v?.serve;
    const w: { text: string; state: string; title?: string }[] = [];
    if (!s) return w;
    if (s.up && !s.project) w.push({ text: "project not loaded", state: "pending" });
    if (s.up && !s.merging) w.push({ text: "merge loop off", state: "idle" });
    if (s.up && !s.terminal) w.push({ text: "terminal not connected", state: "blocked" });
    if (s.log_error) w.push({ text: "log: " + s.log_error, state: "fail" });
    for (const n of v?.notes || []) w.push({ text: n, state: "pending" });
    return w;
  });
  const laneStage = (l: Lane) => stageOf(task(l.task));
  const waitWhy = (w: WaitItem) => {
    if (w.waits_on === "after") return "after " + (w.after || []).join(", ") + (w.why ? " · " + w.why : "");
    if (w.waits_on === "never dispatched") return "spec r" + (task(w.task).spec_rev || 0) + " stored, never dispatched";
    return "waits for a free " + (w.level ? w.level + " " : "") + "lane" +
      (w.types?.length ? " (" + w.types.join(", ") + ")" : "") + (w.why ? " · " + w.why : "");
  };
  let copied = $state("");
  async function copy(text: string) {
    try { await navigator.clipboard.writeText(text); copied = text; setTimeout(() => (copied = ""), 1500); } catch { /* no clipboard */ }
  }
</script>

<!-- What git alone tells of a lane, when its read failed: how old the shown row is, or that no row is known yet. The error is the title. -->
{#snippet laneRead(l: Lane)}
  {#if l.read_age !== undefined}<span class="small muted lread" title={l.reason || undefined}>read {dur(l.read_age)} ago</span>
  {:else if l.state === "reading"}<span class="small muted lread" title={l.reason || undefined}>reading…</span>{/if}
{/snippet}

<div class="page">
  {#if !v}
    <p class={live.error ? "failed" : "loading"}>{live.error ? "Could not load this project: " + live.error : "loading…"}</p>
  {:else}
    <div class="page-head">
      <h1>{project}</h1>
      {#if v.lead?.agent}
        <a class="btn sm lead-btn" href={href.agent(project, v.lead.agent)} title="{v.lead.agent}: {v.lead.status ? agentStatusText(v.lead.status, v.lead.age) : 'no pane'}">
          <Dot state={v.lead.status || "idle"} />Lead
        </a>
      {/if}
      {#if v.serve.up}<Pill state="up" text="serve up {v.serve.since ? dur(now() - unixOf(v.serve.since)) : ''}" />
      {:else}<Pill state="down" text="serve down" title={v.serve.error} />{/if}
      {#each warn as w (w.text)}<Pill state={w.state} text={w.text} title={w.title} />{/each}
      {#each v.running || [] as r (r.step + r.task)}
        <Pill state="running" text="{r.step}{r.task ? ' ' + r.task : ''} · {dur(now() - r.since)}" title={r.command} />
      {/each}
      <Stale error={live.data ? live.error : ""} />
      <a class="btn sm head-btn" href={href.setup(project)}>Setup</a>
    </div>
    {#if !v.serve.up && v.serve.error}<p class="muted small down"><Linked {project} text={v.serve.error} /></p>{/if}

    {#if v.paused}
      <div class="banner wait">
        <strong>Dispatch paused{#if v.paused.until}&nbsp;<Rel at={v.paused.until} mode="in" />{/if}</strong>
        {#if v.paused.reason}<span>{v.paused.reason}</span>{/if}
        {#if v.paused.by}<span class="muted small">by {v.paused.by}</span>{/if}
        <a class="btn sm" href={href.setup(project)} style="margin-left: auto">Resume in Setup</a>
      </div>
    {/if}

    {#if ownerWait}
      <div class="banner wait">
        <strong>{ownerWait}</strong>
      </div>
    {/if}

    {#if v.idle}
      <div class="banner" class:wait={!v.idle.acked} class:ok={v.idle.acked}>
        <strong>{idleText(v.idle)}</strong>
        {#if v.idle.last}<span class="muted small">last: {v.idle.last}</span>{/if}
        {#if !v.idle.acked}
          <span class="muted small" style="margin-left: auto">dispatch next, or acknowledge with <code>obor idle "&lt;why&gt;"</code></span>
        {/if}
      </div>
    {/if}

    {#if needCount}
      <Section title="Needs you" count={needCount}>
        <div class="card needs">
          {#each v.needs_you as n (n.task + n.reason)}
            <div class="need">
              <div class="need-head">
                <Dot state="needs-you" /><TaskLink {project} task={n.task} chip />
                {#if task(n.task).lane}<span class="mono small muted">{task(n.task).lane}</span>{/if}
                <span class="muted small" style="margin-left: auto"><Rel at={n.since} /></span>
              </div>
              <p class="why"><Linked {project} text={n.reason} /></p>
              {#if n.answer}
                <div class="answer">
                  <code>{n.answer}</code>
                  <button class="btn sm" onclick={() => copy(n.answer!)}>{copied === n.answer ? "Copied" : "Copy"}</button>
                </div>
              {/if}
            </div>
          {/each}
          {#each blockedAgents as w (w.agent)}<WaitRow {project} {w} />{/each}
        </div>
      </Section>
    {:else}
      <div class="banner ok">
        <svg width="18" height="18" viewBox="0 0 16 16" fill="none" stroke="var(--ok)" stroke-width="1.8" aria-hidden="true"><circle cx="8" cy="8" r="6.5"></circle><path d="M5 8.2l2 2 4-4.4"></path></svg>
        <strong>Nothing needs you</strong>
        <span class="muted small">Questions, dialogs, red gates, sendbacks and failed starts show here first, with the command or console that answers them.</span>
      </div>
    {/if}

    {#if ownerWaits.length}
      <Section title="Waiting for you" count={ownerWaits.length}>
        <div class="card needs">
          {#each ownerWaits as w (w.agent)}<WaitRow {project} {w} />{/each}
        </div>
      </Section>
    {/if}

    <Section title="Agents">
      {#snippet actions()}<button class="btn ghost sm" onclick={toRoleAgents}>all agents →</button>{/snippet}
      {#if agentsLive.data}<AgentStrip {project} rows={agentsLive.data} />
      {:else}<p class={agentsLive.error ? "failed small" : "loading small"}>{agentsLive.error || "loading…"}</p>{/if}
    </Section>

    {#if unseen.length}
      <Section title="Shown to you" count="{unseen.length} new">
        {#snippet actions()}<a class="small" href={href.shown(project)}>all {shownLive.data?.length} →</a>{/snippet}
        <ul class="card rows">
          {#each unseen.slice(0, 3) as p (p.id)}<ShownRow {project} page={p} />{/each}
        </ul>
      </Section>
    {/if}

    {#if v.review_open}
      {@const r = v.review_open}
      <div class="card review" class:active={reviewActive(r.stage)}>
        <Pill tone={reviewTone(r.stage)} text={reviewStageText(r.stage)} />
        <strong class="mono">{r.id}</strong>
        {#if r.tasks?.length}<span class="rtasks">{#each r.tasks as t (t)}<TaskLink {project} task={t} chip />{/each}</span>{/if}
        {#if r.fixes?.length}
          <span class="muted small">fixes {#each r.fixes as f, j (f.task)}{j ? " · " : ""}<TaskLink {project} task={f.task} /> {f.state}{/each}</span>
        {/if}
        {#if r.file}<span class="mono small muted" title={r.file}>{fileName(r.file)}</span>{/if}
        <span class="rwho small">
          {#if r.agent}<AgentLink {project} agent={r.agent} />{#if r.agent_status}<Pill state={r.agent_status} text={agentStatusText(r.agent_status, ageOf(r.agent))} />{/if}{/if}
          {#if r.since}<span class="mono muted"><Rel at={r.since} mode="for" /></span>{/if}
        </span>
      </div>
    {/if}

    {#each briefed as r (r.agent)}
      {@const st = briefStage(r)}
      {@const full = briefFull(r.brief)}
      <div class="card review brief" class:active={briefActive(r)}>
        <Pill tone={briefTone(st)} text={st} />
        <strong>{roleName(r.role)}</strong>
        {#if r.type}<span class="mono small muted">{r.type}</span>{/if}
        {#if full}
          <details class="btext small">
            <summary title={full}>{briefFirstLine(full)}</summary>
            <p>{full}</p>
            {#if r.brief?.text_clipped}<a href={href.agent(project, r.agent)}>full brief on {r.agent} →</a>{/if}
          </details>
        {:else}<span class="muted small">brief carried by its fresh start</span>{/if}
        <span class="rwho small">
          <AgentLink {project} agent={r.agent} />{#if r.status}<Pill state={r.status === "done" ? "idle" : r.status} text={agentStatusText(r.status, r.age)} />{/if}
          {#if r.brief?.since}<span class="mono muted"><Rel at={r.brief.since} mode="for" /></span>{/if}
        </span>
      </div>
    {/each}

    <div class="stats">
      <Stat label="Lanes">{busy.length}<span class="of">of {lanes.length} busy</span>
        {#snippet foot()}{laneSteps(busy) || "every lane free"}{/snippet}</Stat>
      <Stat label="Queue">{queued.length}
        {#snippet foot()}queued for a lane{#if never} · {never} never dispatched{/if}{/snippet}</Stat>
      <Stat label="Watches">{(v.watches || []).length}</Stat>
      <Stat label="Last full check">
        {#if v.full_check}<Pill state={v.full_check.verdict === "GREEN" ? "green" : "fail"} text={v.full_check.verdict} />{:else}<span class="muted">—</span>{/if}
        {#snippet foot()}
          {#if v.full_check}<span class="mono">{v.full_check.sha.slice(0, 7)}</span> · <Rel at={v.full_check.at} />{/if}
          {#if q?.nightly}<div>next {q.nightly.at} · <Rel at={q.nightly.next} mode="in" /></div>{/if}
        {/snippet}
      </Stat>
    </div>

    <Section title="Pipeline" sub="tasks by stage now">
      <div class="pipe">
        {#each pipeline as c (c.name)}
          <div class="stage t-{c.tasks.length ? c.tone : 'none'}">
            <span class="sname">{c.name}</span>
            <span class="n">{c.tasks.length}</span>
            {#if c.tasks.length}
              <div class="chips">{#each c.tasks.slice(0, 4) as t (t)}<TaskLink {project} task={t} chip />{/each}{#if c.tasks.length > 4}<span class="muted small">+{c.tasks.length - 4}</span>{/if}</div>
            {/if}
          </div>
        {/each}
      </div>
      {#if q?.scratch}<p class="muted small">Merge worktree: <TaskLink {project} task={q.scratch.task} /> ({q.scratch.why})</p>{/if}
    </Section>

    <Section title="Lanes" sub="{busy.length} busy · {free.length} free">
      {#snippet actions()}<a class="small" href={href.setup(project)}>Configure →</a>{/snippet}
      <div class="lanes">
        {#each busy as l (l.lane)}
          {@const st = laneStage(l)}
          {@const tk = task(l.task)}
          <article class="card lane busy t-{st.tone}">
            <div class="lhead">
              <span class="mono lname">{l.lane}</span>
              {#if l.column !== "reading"}<Pill state={l.column} />{/if}
              {@render laneRead(l)}
              <span class="mono small muted ell">{[l.type, tk.spec_rev ? "spec r" + tk.spec_rev : "", tk.attempt && tk.attempt > 1 ? "attempt " + tk.attempt : "", tk.effort ? "effort " + tk.effort : ""].filter(Boolean).join(" · ")}</span>
              <span class="mono elapsed"><Rel at={l.since} mode="for" /></span>
            </div>
            {#if l.task}
              <div class="ltitle"><TaskLink {project} task={l.task} chip /><a class="title" href={href.task(project, l.task)}>{tk.title || "no title"}</a></div>
            {:else}<p class="muted small">no task</p>{/if}
            <Stepper stage={st} compact />
            <div class="lfoot small">
              {#if l.agent}<span>agent <AgentLink {project} agent={l.agent} />{#if l.agent_status === "blocked"} · <Pill state="blocked" text={agentStatusText(l.agent_status, ageOf(l.agent, l.lane))} />{:else if l.agent_status}<span class="muted"> · {l.agent_status}</span>{/if}</span><Note text={l.agent_note} />{/if}
              {#if tk.job}<span>job <a class="mono" href={href.job(project, tk.job.id)}>{jobStep(tk.job.id)}</a>{#if !tk.job.delivered} <Pill state="not fetched" />{/if}</span>{/if}
              {#if l.branch}<span class="muted">branch <span class="mono">{l.branch}</span>{#if l.dirty}<span class="dirty"> · dirty</span>{/if}</span>{/if}
              {#if l.op}<span class="muted">{l.op}</span>{/if}
              {#if l.reason && l.read_age === undefined && l.state !== "reading"}<Pill state="fail" text={l.reason} />{/if}
              {#if l.warning}<Pill state="fail" text={l.warning} />{/if}
            </div>
            <Background list={l.background} />
          </article>
        {/each}
        {#each free as l (l.lane)}
          <article class="card lane free">
            <div class="lhead">
              <span class="mono lname">{l.lane}</span>
              <Pill state={l.state} text={l.state === "dirty-free" ? "free · dirty" : "free"} />
              {@render laneRead(l)}
              <span class="mono small muted" style="margin-left: auto">{l.type || "pooled"}</span>
            </div>
            <span class="small muted ell">
              {#if l.task}last <TaskLink {project} task={l.task} />{:else}never used{/if}
              {#if l.agent} · <AgentLink {project} agent={l.agent} />{/if}
            </span>
          </article>
        {/each}
      </div>
    </Section>

    <div class="cols">
      <div class="wide">
        {#if v.watches?.length}
          <Section title="Watches" count={v.watches.length} sub="the lead acts when these tasks land">
            <div class="card">
              {#each v.watches as w, i (i)}
                <article class="watch">
                  <div class="whead">
                    <span class="muted small">when</span>
                    {#each splitTasks(w.task) as t (t)}<TaskLink {project} task={t} chip />{/each}
                    <span class="muted small wby">{w.by || ""}{w.by ? " · " : ""}<Rel at={w.since} /></span>
                  </div>
                  {#if w.note}<p class="wnote"><Linked {project} text={w.note} /></p>{:else}<p class="wnote muted">no note</p>{/if}
                </article>
              {/each}
            </div>
          </Section>
        {/if}

        {#if waiting.length || (q?.review || []).length || v.review || (q?.outbox || []).length}
          <Section title="Queue">
            <div class="card">
              {#each waiting as w (w.task)}
                <div class="qrow">
                  <Pill state={w.waits_on === "never dispatched" ? "idle" : "waiting"} text={w.waits_on} />
                  <div class="qbody">
                    <span><TaskLink {project} task={w.task} /> {task(w.task).title || ""}</span>
                    <span class="qmeta">{#each waitChips(w) as c, k (k)}<span class="wchip mono">{c}</span>{/each}<span class="muted small"><Linked {project} text={waitWhy(w)} /></span></span>
                  </div>
                  <span class="muted small"><Rel at={w.since} /></span>
                </div>
              {/each}
              {#each q?.review || [] as r, i (i)}
                <div class="qrow">
                  <Pill state={r.state === "ready" ? "ready" : "waiting"} text="review {r.state}" />
                  <div class="qbody">
                    <span><Linked {project} text={r.note || "review requested"} /></span>
                    <span class="muted small">
                      {#if r.after?.length}after {#each r.after as t, j (t)}{j ? ", " : ""}<TaskLink {project} task={t} />{/each}{/if}
                      {#if r.waiting?.length} · waits on {#each r.waiting as t, j (t)}{j ? ", " : ""}<TaskLink {project} task={t} />{/each}{/if}
                      {#if r.held} · holds <TaskLink {project} task={r.held} />{/if}
                      {#if r.by} · by {r.by}{/if}
                    </span>
                  </div>
                  <span class="muted small"><Rel at={r.since} /></span>
                </div>
              {/each}
              {#if !(q?.review || []).length && v.review}
                <div class="qrow"><Pill state="waiting" text="review" /><div class="qbody"><Linked {project} text={v.review} /></div></div>
              {/if}
              {#each q?.outbox || [] as o, i (i)}
                <div class="qrow">
                  <Pill state={o.held ? "waiting" : "pending"} text={o.kind === "line" ? "line" : "brief"} />
                  <div class="qbody">
                    {#if o.kind === "line"}
                      <span>→ <AgentLink {project} agent={o.to} />: <Linked {project} text={o.line} /></span>
                      {#if o.from || o.held}<span class="muted small">{o.from ? "from " + o.from : ""}{o.held ? " · undelivered: " + o.held : ""}</span>{/if}
                    {:else}
                      <span>brief to <AgentLink {project} agent={o.to} /> <span class="muted">{o.worked ? "being worked" : o.delivered ? "delivered" : "not delivered"}</span></span>
                    {/if}
                  </div>
                  <span class="muted small"><Rel at={o.since} /></span>
                </div>
              {/each}
            </div>
          </Section>
        {/if}

        <Section title="Role agents" id="role-agents" count={roles.length}>
          <div class="card table-wrap">
            <table>
              <thead><tr><th>Role</th><th>Agent</th><th>Status</th><th>Doing</th><th class="r">For</th></tr></thead>
              <tbody>
                {#each roles as r (r.role + r.agent)}
                  <tr>
                    <td>{roleName(r.role)}</td>
                    <td><AgentLink {project} agent={r.agent} /></td>
                    <td class="st">{#if r.status}<Pill state={r.status === "done" ? "idle" : r.status} text={agentStatusText(r.status, r.age)} />{:else}<Pill state="idle" text="no pane" />{/if}<Note text={r.note} /></td>
                    <td class="small">
                      {#if r.brief}brief {r.brief.worked ? "being worked" : r.brief.delivered ? "delivered" : "not delivered"} · <Rel at={r.brief.since} />{/if}
                      <Background list={r.background} />
                    </td>
                    <td class="r muted small">{r.age ? dur(r.age) : ""}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </Section>
      </div>

      <div class="narrow">
        <Section title="Events">
          {#snippet actions()}<Segmented label="Show" options={["All", "Flow", "Messages", "Problems"]} bind:value={filter} />{/snippet}
          <EventList {events} bind:filter />
        </Section>
      </div>
    </div>
  {/if}
</div>

<style>
  .review { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; padding: 12px 16px; margin-bottom: 16px; }
  .review.active { border-color: var(--ok); }
  .review .rtasks { display: inline-flex; flex-wrap: wrap; gap: 4px; }
  .review .rwho { display: inline-flex; align-items: center; gap: 8px; margin-left: auto; }
  .brief .btext { flex: 1 1 240px; min-width: 0; color: var(--fg-2); }
  .brief .btext summary { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; cursor: pointer; }
  .brief .btext p { margin: 6px 0 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  .head-btn { margin-left: auto; }
  .lead-btn { display: inline-flex; align-items: center; gap: 6px; }
  .down { margin: -12px 0 0; }
  .of { font-size: 16px; color: var(--muted); font-weight: 500; }
  .needs { overflow: hidden; }
  .need { padding: 14px 16px; border-bottom: 1px solid var(--line-soft); display: flex; flex-direction: column; gap: 8px; }
  .need:last-child { border-bottom: 0; }
  .need-head { display: flex; align-items: center; gap: 10px; }
  .why { margin: 0; overflow-wrap: anywhere; }
  .answer { display: flex; align-items: center; gap: 8px; }
  .answer code { flex: 1; min-width: 0; padding: 6px 10px; overflow-x: auto; white-space: nowrap; }

  .pipe { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 6px; }
  .stage {
    display: flex; flex-direction: column; gap: 6px; padding: 10px 12px; border-radius: 8px; min-width: 0;
    border: 1px solid color-mix(in srgb, var(--c) 40%, transparent); background: color-mix(in srgb, var(--c) 9%, transparent);
  }
  .stage.t-none { --c: var(--line); background: var(--sunk); border-color: var(--line-soft); }
  .t-ok { --c: var(--ok); } .t-wait { --c: var(--wait); } .t-bad { --c: var(--bad); } .t-info { --c: var(--info); }
  .t-done { --c: var(--done); } .t-accent { --c: var(--accent); } .t-idle { --c: var(--idle); }
  .sname { font-size: 12px; color: var(--fg-2); }
  .n { font-size: 22px; font-weight: 600; color: var(--c); line-height: 1; }
  .t-none .n { color: var(--faint); }
  .chips { display: flex; flex-wrap: wrap; gap: 4px; }

  .lanes { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 12px; }
  .lane { padding: 14px 16px; display: flex; flex-direction: column; gap: 10px; min-width: 0; }
  .lane.busy { grid-column: span 2; border-color: color-mix(in srgb, var(--c) 40%, var(--line)); }
  .lane.free { background: var(--sunk); gap: 8px; }
  @media (max-width: 700px) { .lane.busy { grid-column: auto; } }
  .lhead { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .lname { font-weight: 600; }
  .lread { flex: none; }
  .elapsed { margin-left: auto; font-size: 13px; color: var(--fg-2); flex: none; }
  .ltitle { display: flex; gap: 8px; align-items: baseline; min-width: 0; }
  .title { color: var(--fg); font-weight: 500; line-height: 1.4; }
  .lfoot { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 14px; padding-top: 10px; border-top: 1px solid var(--line-soft); color: var(--muted); }
  .dirty { color: var(--wait); }

  .watch { padding: 14px 16px; border-bottom: 1px solid var(--line-soft); display: flex; flex-direction: column; gap: 8px; }
  .watch:last-child { border-bottom: 0; }
  .whead { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .wby { margin-left: auto; }
  .wnote { margin: 0; font-size: 13px; line-height: 1.55; color: var(--fg-2); overflow-wrap: anywhere; }

  .qrow { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 12px; align-items: start; padding: 11px 16px; border-bottom: 1px solid var(--line-soft); }
  .qrow:last-child { border-bottom: 0; }
  .qbody { display: flex; flex-direction: column; gap: 2px; min-width: 0; overflow-wrap: anywhere; font-size: 13px; }
  .qmeta { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; }
  .wchip { font-size: 11px; padding: 0 6px; border-radius: 4px; background: var(--sunk); border: 1px solid var(--line-soft); color: var(--fg-2); }

  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; min-width: 520px; }
  th { text-align: left; font-size: 11px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); font-weight: 600; padding: 10px 12px; }
  td { padding: 10px 12px; border-top: 1px solid var(--line-soft); vertical-align: top; }
  td.st { max-width: 320px; }
  td.st :global(.note) { display: block; margin-top: 4px; }
  th:first-child, td:first-child { padding-left: 16px; }
  .r { text-align: right; padding-right: 16px; }
</style>
