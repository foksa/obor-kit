# Role: advisor — obor-kit specifics

Role text: `templates/agents/advisor.md` in the obor kit.

- `agents.roles.advisor` is not configured in `.obor/config.json` (this project configures `gemini_advisor` and
  `astra_advisor`). When configured (for example `"advisor": "fable"`), its agent name is `ob-advisor` (Claude Fable,
  auto mode, writes only under `docs/research/` and `docs/plan/`; `obor restart ob-advisor` restores it) — config
  schema, hook semantics, plugin layout, hard bugs. Tighter usage limits: a few questions a day.
