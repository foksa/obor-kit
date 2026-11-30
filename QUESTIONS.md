# Questions for the lead

## T-1680: `docs/design.md` still describes the `.obor/<kind>/*_override` layer

The per-kind defaults paragraph hands every start the project's override files (`agents.Start.Overrides`, `.obor/<kind>/`)
and the paragraphs on Claude, Codex and OpenCode merge them over the user's files; settings live in the CLI's own
project config now (owner 2026-11-30), and `agents.ProjectConfig` names each kind's file. Proposal: that paragraph says
a project's settings are its CLI's own committed project files (`.claude/settings.json`, `.codex/config.toml`,
`opencode.json`, `.pi/settings.json`; agy's is the user's saved settings), and the kind paragraphs drop the override
merges; `obor config validate` warns on a file left in `.obor/<kind>/`.

## T-1673: `docs/design.md`'s pi start names `--session-id` on a resume only

The "pi lanes" section says a start passes `--session-id <id>` on a resume. A fresh start gets obor's id too now: pi's
manifest is `named_session`, obor records the id before the start and passes it, and pi creates the session under it,
so the session is obor's from its first line (the session-start hook confirms it with its transcript). Proposal:
"`--session-id <id>` (obor's on a fresh start, the resumed one on a resume)" in that sentence; "a fresh start leaves
it unset" stays as it is, for `OBOR_PI_RESUME`.

## T-1640: `docs/design.md`'s inbox paragraphs do not name pi

"Lines to the lead" describes Claude's, OpenCode's and agy's inboxes, and the role-agent bullet lists the kinds with
an inbox as "(Claude, OpenCode, agy)". pi's sessions have one too now: its extension binds
`${HOME}/.obor/pi/<session>.sock`, names it in the session-start hook's env as `OBOR_PI_INBOX` (`inbox_record`), and
`deliver` posts a `{"type":"user","text"}` line that the extension sends to pi, a turn when idle or a steer when busy.
Proposal: name pi beside OpenCode's inbox and add it to the role-agent kinds that get a posted line.

## T-1572: `docs/design.md`'s hc paragraph names the old identity lists

The "hc's core" paragraph says serve starts a core "from a scrubbed environment (no `HERDR_`, `OBOR_`, `HC_TERMINAL_`
name)" and refuses "a core whose environment holds a `HERDR_` or `OBOR_` name". One list now decides both
(`project.ForeignIdentity`: each terminal kind's identity, obor's `OBOR_`, a Claude session's markers), hc's own
`HC_TERMINAL_` is that kind's identity and stays, and a core started from a Rex block is refused. Proposal: "from a
scrubbed environment (no other terminal's identity name)" and "refuse a core whose environment holds another terminal's
identity".
