<script lang="ts" module>
  import type { MessageRow } from "../client/types";

  // Item is one drawn entry of the chat: a message (user, assistant or a role the page does not know, drawn as plain
  // text), or a tool call folded with its result (either may be missing: a call not answered yet, or a result whose
  // call is on a page not read). key is stable across pages read back: a row's line offset and its place in the line.
  export type Item =
    | { kind: "message"; key: string; row: MessageRow }
    | { kind: "tool"; key: string; call: MessageRow | null; result: MessageRow | null };

  // chatItems is rows as the view draws them: each message its own item, each tool call one item with the result that
  // carries its id (a result whose call is not held is an item of its own).
  export function chatItems(rows: MessageRow[]): Item[] {
    const out: Item[] = [];
    const calls = new Map<string, Extract<Item, { kind: "tool" }>>();
    let off = -1;
    let n = 0;
    for (const row of rows) {
      n = row.off === off ? n + 1 : 0;
      off = row.off;
      const key = `${row.off}:${n}`;
      if (row.role === "tool") {
        const it = { kind: "tool" as const, key, call: row, result: null };
        out.push(it);
        if (row.id) calls.set(row.id, it);
      } else if (row.role === "result") {
        const call = row.id ? calls.get(row.id) : undefined;
        if (call && !call.result) call.result = row;
        else out.push({ kind: "tool", key, call: null, result: row });
      } else {
        out.push({ kind: "message", key, row });
      }
    }
    return out;
  }
</script>

<script lang="ts">
  // ChatView is an agent's transcript as chat (the Chat tab): the owner's messages as bubbles, the assistant's as the
  // page's markdown, each tool call folded with its result into one line (its name and a failed mark; open, its input
  // and output, marked when obor cut them), times muted. Append-only in one scroll area that fills its parent: it
  // follows the end (follow.ts): only the reader's own scroll up holds it, never a scroll the layout causes; held, it
  // counts the rows that came on the "Live ↓" chip, which returns to the end, and the view back within a row of its end
  // follows again. Reaching the top (or a view the rows do not fill) asks
  // for the page before (more); the rows read back keep what is on view in place. While blocked a line at its foot
  // says the agent waits at a dialog and takes the owner to the Screen (answer); Chat never answers a dialog itself.
  import { tick, untrack } from "svelte";
  import { Button } from "@ui-sdk/svelte/button";
  import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@ui-sdk/svelte/collapsible";
  import { ScrollArea, ScrollAreaContent, ScrollAreaViewport } from "@ui-sdk/svelte/scroll-area";
  import { nextPage, type Chat } from "../client/chat";
  import { followEnd, type Follow } from "../lib/follow";
  import { clock } from "../lib/format";
  import { md } from "../lib/md";
  import { href } from "../lib/route";

  interface Props {
    chat: Chat;
    project: string;
    label: string;
    more: () => Promise<void>;
    blocked?: boolean;
    answer?: () => void;
  }

  let { chat, project, label, more, blocked = false, answer = () => {} }: Props = $props();

  const items = $derived(chatItems(chat.rows));
  const taskHref = (id: string) => href.task(project, id);
  const hhmm = (at: number) => new Date(at * 1000).toLocaleTimeString([], { hour12: false, hour: "2-digit", minute: "2-digit" });

  let box: HTMLElement | undefined = $state();
  const viewport = () => box?.querySelector<HTMLElement>("[data-slot='scroll-area-viewport']") ?? null;

  // held counts the rows appended since the reader scrolled away (away); last is the chat as the view last took it
  let held = $state(0);
  let away = $state(false);
  let follow: Follow | null = null;
  const following = () => {
    follow?.check();
    return !away;
  };
  // ROW is one row of the chat's text in px: the end's tolerance
  const ROW = 20;
  $effect(() => {
    const vp = box && viewport();
    if (!vp) return;
    const f = followEnd(vp, () => ROW, (a) => {
      away = a;
      if (!a) held = 0;
    });
    follow = f;
    return () => {
      f.stop();
      follow = null;
    };
  });
  let last = untrack(() => ({ gen: chat.gen, end: chat.end, start: chat.start }));
  // fromEnd is the viewport's distance from its content's end before rows read back are drawn above (null: none)
  let fromEnd: number | null = null;

  $effect.pre(() => {
    const c = chat;
    untrack(() => {
      const vp = viewport();
      if (c.gen !== last.gen) held = 0;
      else {
        if (c.end > last.end && !following()) held += c.rows.filter((r) => r.off >= last.end).length;
        if (c.start < last.start && vp && !following()) fromEnd = vp.scrollHeight - vp.scrollTop;
      }
      last = { gen: c.gen, end: c.end, start: c.start };
    });
  });

  // after a draw: rows read back keep the view where it was, and a view the rows do not fill asks for the page before
  $effect(() => {
    void chat;
    untrack(() => {
      const vp = viewport();
      if (vp && fromEnd !== null) vp.scrollTop = vp.scrollHeight - fromEnd;
      fromEnd = null;
      follow?.check();
      if (vp && chat.paged && !chat.failed && vp.scrollHeight <= vp.clientHeight) void earlier();
    });
  });

  async function earlier() {
    if (nextPage(chat) === null) return;
    await more();
    await tick();
  }

  function scrolled() {
    const vp = viewport();
    if (vp && vp.scrollTop <= 40 && chat.paged && !chat.failed) void earlier();
  }

  const hasEarlier = $derived(chat.paged && nextPage(chat) !== null);
  const failedOf = (t: Extract<Item, { kind: "tool" }>) => !!(t.call?.error || t.result?.error);
</script>

{#snippet time(at: number | undefined)}{#if at}<time class="at" datetime={new Date(at * 1000).toISOString()} title={clock(at)}>{hhmm(at)}</time>{/if}{/snippet}

<div class="chat" bind:this={box} data-stale={chat.stale ? "" : undefined}>
  <ScrollArea class="chat-area">
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling region is reached by keyboard to scroll it) -->
    <ScrollAreaViewport class="chat-viewport" role="region" aria-label={label} tabindex={0} onscroll={scrolled}>
      <ScrollAreaContent class="chat-content">
        {#if hasEarlier || chat.failed}
          <div class="top">
            {#if chat.failed}<p class="small failed">Earlier messages could not be read: {chat.failed}</p>{/if}
            <Button class="btn sm ghost" onclick={() => void earlier()}>Earlier messages</Button>
          </div>
        {:else if chat.paged && chat.rows.length}
          <p class="top small muted">Start of the session</p>
        {/if}
        {#if !chat.paged && !chat.failed}
          <p class="empty">loading…</p>
        {:else if chat.paged && !chat.rows.length && !hasEarlier}
          <p class="empty">No messages yet.</p>
        {/if}
        <ol class="rows">
          {#each items as it (it.key)}
            {#if it.kind === "message"}
              <li class="msg" data-role={it.row.role}>
                {#if it.row.role === "assistant"}
                  <div class="prose">{@html md(it.row.text, taskHref)}</div>
                {:else}
                  <p class="text">{it.row.text}</p>
                {/if}
                {#if it.row.cut}<span class="small muted">(cut)</span>{/if}
                {@render time(it.row.at)}
              </li>
            {:else}
              <li class="msg tool" data-role="tool" data-error={failedOf(it) ? "" : undefined}>
                <Collapsible class="fold">
                  <CollapsibleTrigger class="fold-head">
                    <span class="chev" aria-hidden="true">›</span>
                    <span class="mono name">{it.call?.name || it.result?.name || (it.call ? "tool" : "result")}</span>
                    {#if failedOf(it)}<span class="mark" title="the tool failed">failed</span>{/if}
                    {#if it.call && !it.result}<span class="small muted">no result yet</span>{/if}
                    {@render time(it.call?.at ?? it.result?.at)}
                  </CollapsibleTrigger>
                  <CollapsiblePanel class="fold-body">
                    {#if it.call}<pre class="io">{it.call.text}</pre>{#if it.call.cut}<p class="small muted">cut: the input is longer than shown</p>{/if}{/if}
                    {#if it.result}<pre class="io" data-out>{it.result.text}</pre>{#if it.result.cut}<p class="small muted">cut: the output is longer than shown</p>{/if}{/if}
                  </CollapsiblePanel>
                </Collapsible>
              </li>
            {/if}
          {/each}
        </ol>
      </ScrollAreaContent>
    </ScrollAreaViewport>
    <Button class="btn sm chat-end" data-visible={away ? "" : undefined} inert={!away} onclick={() => follow?.toEnd()}
      >Live ↓{held ? ` · ${held} new` : ""}</Button>
    {#if chat.stale}<p class="chat-stale" role="status"><span class="ld"></span><span>chat not read: {chat.stale}</span></p>{/if}
  </ScrollArea>
  {#if blocked}
    <Button class="btn sm dialog-line" onclick={answer}>Waiting at a dialog — answer it</Button>
  {/if}
</div>

<style>
  /* the block takes its parent's height: its viewport is the tab's one scroll area; the chips sit over it */
  .chat {
    display: flex; flex-direction: column; gap: 6px; height: 100%; min-width: 0; min-height: 0; border: 1px solid var(--line);
    border-radius: 10px; overflow: clip; background: var(--surface);
  }
  .chat[data-stale] { border-color: color-mix(in srgb, var(--wait) 45%, var(--line)); }
  .chat :global(.chat-area) { position: relative; flex: 1 1 0; min-width: 0; min-height: 0; overflow: clip; }
  .chat :global(.chat-area[data-slot="scroll-area"]) { border: 0; border-radius: 0; }
  /* no scroll anchoring: rows drawn or read back never scroll the viewport by themselves (follow.ts) */
  .chat :global(.chat-viewport) {
    width: 100%; height: 100%; overflow-y: auto; overflow-x: hidden; overscroll-behavior: contain; overflow-anchor: none;
  }
  .chat :global(.chat-content[data-slot="scroll-area-content"]) { padding: 12px 14px 16px; }
  .top { display: flex; flex-direction: column; align-items: center; gap: 4px; margin: 0 0 12px; text-align: center; }
  .failed { margin: 0; color: var(--bad); overflow-wrap: anywhere; }
  .empty { margin: 0; color: var(--muted); font-size: 13px; }
  .rows { display: flex; flex-direction: column; gap: 10px; margin: 0; padding: 0; list-style: none; }
  .msg { display: flex; flex-direction: column; gap: 2px; min-width: 0; max-width: 80ch; font-size: 14px; }
  .msg[data-role="user"] {
    align-self: flex-end; align-items: flex-end; max-width: min(80ch, 85%);
  }
  .msg[data-role="user"] .text {
    padding: 8px 12px; border-radius: 14px 14px 4px 14px; color: var(--fg);
    background: color-mix(in srgb, var(--accent) var(--tint), var(--surface-2));
  }
  .text { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; color: var(--fg-2); }
  .msg .prose :global(p:last-child), .msg .prose :global(ul:last-child) { margin-bottom: 0; }
  .at { font-size: 11px; color: var(--faint); font-variant-numeric: tabular-nums; }
  .tool { max-width: 100%; }
  .tool :global(.fold-head) {
    display: flex; align-items: center; gap: 8px; width: 100%; min-width: 0; padding: 3px 6px; border: 0; border-radius: 6px;
    background: none; color: var(--muted); font-size: 12px; text-align: left; cursor: pointer;
  }
  .tool :global(.fold-head:hover) { background: var(--surface-2); }
  .chev { transition: transform 0.12s; }
  .tool :global(.fold-head[data-open] .chev) { transform: rotate(90deg); }
  .name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--fg-2); }
  .mark {
    padding: 0 6px; border-radius: 999px; font-size: 11px; color: var(--bad);
    background: color-mix(in srgb, var(--bad) var(--tint), transparent);
  }
  .tool :global(.fold-head .at) { margin-left: auto; }
  .io {
    margin: 4px 0 0 20px; padding: 6px 8px; border-radius: 6px; background: var(--sunk); font: 12px/1.45 var(--mono);
    white-space: pre-wrap; overflow-wrap: anywhere; max-height: 360px; overflow-y: auto; color: var(--fg-2);
  }
  .tool :global(.fold-body p) { margin: 2px 0 0 20px; }
  .chat :global(.chat-end) { position: absolute; right: 10px; bottom: 10px; display: none; }
  .chat :global(.chat-end[data-visible]) { display: inline-flex; }
  .chat-stale {
    position: absolute; top: 8px; right: 10px; max-width: calc(100% - 20px); display: flex; align-items: center; gap: 6px;
    margin: 0; padding: 2px 8px; border-radius: 999px; font-size: 12px; color: var(--wait); background: var(--surface);
    border: 1px solid color-mix(in srgb, var(--wait) 45%, var(--line)); overflow-wrap: anywhere;
  }
  .ld { width: 7px; height: 7px; border-radius: 50%; background: var(--wait); flex: none; }
  .chat :global(.dialog-line) {
    flex: none; margin: 0 10px 10px; justify-content: flex-start; color: var(--wait);
    background: color-mix(in srgb, var(--wait) var(--tint), transparent); border-color: color-mix(in srgb, var(--wait) 45%, var(--line));
  }
  @media (max-width: 700px) { .chat :global(.chat-content[data-slot="scroll-area-content"]) { padding: 10px; } }
</style>
