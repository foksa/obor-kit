# Integrations

An integration (a ticket tracker such as Jira, a chat bot, a dashboard) is a process the project runs next to obor:
a script or a service, out of process, nothing compiled in (`docs/plan/architecture-target.md` §2c). It uses
three things obor provides: a custom role with **verbs** to take a task and brief the lead, the **event feed** to
follow what happens, and a spec's **`Ref:` line** to tie a task to the external id.

## The role and its verbs

The integration runs as a custom role: an `agents.roles.<name>` row with a doc `docs/agents/<name>.md`, and
`OBOR_ROLE=<name>` in its environment. Its `verbs` are the wire methods serve admits it to as it admits the lead and
the owner:

```json
"agents": {
  "roles": {
    "tracker": {"verbs": ["spec_set", "dispatch"]}
  }
}
```

The role has no model: it is a script or a service, never started as an agent, and its verbs are what make the row
valid. A custom role's object with neither a model nor verbs is refused, as is a built-in role's (lead, reviewer …)
with no model.

| Verb | The CLI that sends it | What it lets the role do |
|---|---|---|
| `spec_set` | `obor spec set <T-xx> <path>` | store a task's spec (set by `<project.agent_prefix>-<name>`) |
| `dispatch` | `obor dispatch <T-xx> …` | run a task, or queue it |
| `watch` | `obor watch <T-xx>` | a line to the lead when tasks merge |
| `send` | `obor send <project> "<text>"` | a line to another project's lead (that project's config grants it) |
| `brief` | `obor brief <role-agent> "<text>"` | a brief to a role agent |

- Verbs add rights, never remove one: the owner and the lead keep every method, a built-in role (worker,
  integrator, reviewer …) never takes verbs.
- `obor config validate` refuses a verb that is not in the table (`unknown wire method`), one listed twice, and
  `verbs` on a built-in role. `obor setup show` lists each role's verbs (`tracker - (no model named) [verbs spec_set
  dispatch]`).
- A call the role has no verb for is refused with the method's own refusal, then the verb and the key that grants it:
  `dispatch: the lead or the owner dispatches, not pj-tracker (role tracker): role tracker has no verb dispatch (add
  it to agents.roles.tracker.verbs)`.
- The role is otherwise a custom role: no pane or lane of its own unless someone places one (`obor setup role`), git
  reads only, writes only its `write` list, never pushes. The feed and `obor status` need no verb.

## The event feed

`obor events [--follow] [--all] [--after <cursor>] [--json]` prints an event log after a cursor, one line per
record, in seq order within a project. Without `--all` it is the cwd project's log and `--after <seq>` (0, the
default: from the first record) is its cursor.

- `--json`: each line is one record as serve wrote it plus its task's ref:
  `{"seq":42,"ts":"2026-11-08T10:00:00Z","task":"T-xx","attempt":1,"step":"merged","kind":"fact","data":{"head":"…"},"ref":"TICKET-1"}`.
  `seq` is the cursor; `kind` is `intent`, `result` or `fact`; `step` and `data` are the log's
  (`internal/app/event`: `merged`, `dispatched`, `submitted`, `needs-you` …); `ref` is the task's stored spec's
  `Ref:` line (absent when the task has none, and on records of no task: messages, sessions, pauses). With
  `--all` each line also carries `"project":"<name>"`, the project the record belongs to.
- Without `--json`: `<seq> <ts> <task> <kind> <step>[ ref <ref>][ — <line>]`, the line as `obor status` and obor web
  word the record; with `--all` the line starts `<name> ` before `<seq>`.
- **The cursor rule**: a record is printed once per cursor, in seq order, nothing skipped. The integration stores the
  seq of the last record it handled and asks `--after` that seq next time: a restart repeats nothing it had and misses
  nothing after it. Handle a record idempotently by its seq.
- Serve up: serve's feed (the `events` wire method). Serve down: the same records from the store
  (`.obor/state/obor.db`, read-only). A cursor past the end prints nothing and exits 0.
- `--follow` keeps the connection and prints each new record as serve writes it; across a serve restart (or while
  serve is down) it reads the store, then serve again, from the last seq it printed. INT or TERM ends it, exit 0.
- `--after end` (with or without `--all`): start at each project's last seq at the moment the feed first reads it.
  Without `--follow` it prints nothing and exits 0; with `--follow` only records written after the start print.
- `--all` follows every project `obor projects` lists, from any directory (no project needed), each through the same
  serve/store path side by side, one writer so lines never interleave: across projects, records print in the order
  they arrive; within a project, in seq order. Its `--after` is `end` or a list `<name>=<seq>,…` (seqs are per
  project, so a plain `--after <seq>` with `--all` is a usage error, and a list without `--all` is one): a named
  project starts after its seq, a project the list does not name starts at its end, and a name that is not a known
  project is ignored. A name may hold a space or `=` (a list part cuts at its last `=`); a new project name
  holds no comma, but the list reads an existing name with a comma — a part that does not end in `=<digits>`
  belongs to the next part's name, rejoined with its `,`. Read `--json`: the text line `<name> <seq> …`
  is ambiguous for a name with a space. With no `--after`, the projects listed at the start start at 0. One
  project's failure (an unreadable store) prints one `WARN events <name>: …` line to stderr and, with
  `--follow`, that project is retried after a second; it never ends the others. A failed write to stdout is the
  exception: with `--follow` it prints its one `WARN events <name>: …` line, stops every follower and exits 1.
- With `--all`, each project's feed prints three **`feed`** lines in its own order with its records, under the
  one writer above: a **joined** line when the project joins, a **caught_up** line when its backlog is done
  and a **left** line when it leaves. They delimit a membership interval — `joined` … `left`, with the
  project's records and its `caught_up` line inside it; the next interval begins at its next `joined`.
  - **joined**: printed at the start, at a late join and at a rejoin, before any of its records and before its
    `caught_up` line: JSON `{"project":"<name>","kind":"feed","step":"joined","seq":<N>}` or text
    `<name> joined after <N>`, where N is the cursor it starts after (the end, for an at-end join).
  - **caught_up**: printed when that project's records after its cursor are all printed (its backlog up to the
    end read at join; with `--after end`, at once; once per join of that project): JSON
    `{"project":"<name>","kind":"feed","step":"caught_up","seq":<N>}` or text `<name> caught up at <N>`, where N is
    the last seq printed for that project, or the cursor it started at when none was printed (the end, for `end`).
    Store N as that project's cursor: it is a correct cursor for it, including when the project printed no record.
    A project that fails before catching up prints none until a retry gets there. Without `--follow`, each project
    that completes prints its line; the exit code is unchanged (1 when any project failed).
  - **left**: printed once its follower has stopped after the project left the list, so no record of it follows
    until its next `joined`: JSON `{"project":"<name>","kind":"feed","step":"left","seq":<N>}` or text
    `<name> left at <N>`, where N is the last seq printed for that project (the cursor it started at when it
    printed no record). Only with `--follow`: without it the feed ends with no `left` lines, and INT or TERM
    prints none either.
  A single project's feed prints none of the three lines.
- `--all --follow` rereads the project list every 5 s: a project registered while following joins at its end when
  first seen, whatever a cursor list says for its name, and a project the list does not name stops after its
  `left` line. A project that leaves and comes back prints a new `joined` line, resumes after the seq of its
  `left` line at the same root (nothing repeated, nothing skipped), and prints its own `caught_up` line again
  inside the new interval; at another root, or when it never joined, it joins at its end as a new project does.
  Without `--follow`, `--all` prints each listed project's
  `joined` line, its records after its cursor and its `caught_up` line, then exits.

## The sample: a ticket to merged

`internal/app/loop_integration_test.go` is the sample integration as a Go test helper (`tracker`), run end to end on fakes:
it takes `TICKET-1` of a fake tracker into obor (`spec_set` with `Ref: TICKET-1`, then `dispatch`), follows the feed
from its cursor, and on the task's `merged` record marks the ticket done. The same as a script:

The caller picks the task id in `id`: it matches `project.task_id_pattern` (default `T-[0-9]+[a-z]?`) and is unused.

```sh
export OBOR_ROLE=tracker
id=T-7
cursor=$(cat .tracker-cursor 2>/dev/null || echo 0)
printf '# %s — Fix the widget\n\nDifficulty: medium\nRef: TICKET-1\n' "$id" > "/tmp/$id.md"
obor spec set "$id" "/tmp/$id.md" && obor dispatch "$id"
obor events --follow --json --after "$cursor" | while read -r line; do
  seq=$(printf '%s' "$line" | jq -r .seq)
  if [ "$(printf '%s' "$line" | jq -r '.step + " " + .kind')" = "merged fact" ]; then
    ticket_done "$(printf '%s' "$line" | jq -r .ref)"   # the tracker's own API
  fi
  echo "$seq" > .tracker-cursor
done
```

## Plugins: packaging an integration

To run an integration machine-wide under `obor web` with declared settings, logs, and crash restarts, package it as a plugin: see `docs/agents/plugins.md` for the `obor-plugin.json` manifest, environment variables, settings file, stop signal, and API 1 contract.

`mods/needs-you-telegram/` is the reference plugin: a Bun script, outside the binary, that pushes an agent's wait on the owner's input (`agent.waiting` still open after `push_after_min` minutes) to Telegram and marks the message answered on `agent.waiting.ended`. It runs one `obor events --follow --all --json` child with per-project cursors (`--after end` on a first run, `<name>=<seq>,…` from `OBOR_PLUGIN_DATA/state.json` after that), reads its settings from `OBOR_PLUGIN_SETTINGS`, and restarts its child with backoff when it exits. See `mods/needs-you-telegram/README.md` to add and configure it.
