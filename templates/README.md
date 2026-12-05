# Templates

`obor init` copies these into a project, replacing the placeholders below.
Files written once; after that the project owns them.

| Template | Becomes | For |
|---|---|---|
| `BACKLOG.md` | `BACKLOG.md` | The lead's working file, prose only. Accepted review findings are not here: `obor review close --accept` writes them to `docs/accepted.md`. Handoff (the `obor restart <you> --handoff` session continues from its next steps), Owner decisions pending, Open, Concerns, Ideas. Running and waiting tasks come from `obor status`. |
| `decisions.md` | `docs/decisions.md` | Owner decisions and trial defaults, newest first. |
| `task-spec.md` | the spec skeleton (`obor spec set`) | What the lead fills for every task. A protected file the task may edit goes under `## Protected files this task may edit` (exact path). |
| `agents/*.md` | read in place from the kit | The role texts (lead → the `obor:lead` skill, integrator, worker, reviewer, advisor, deep-dive, triage) and `gotchas.md`. `obor init` writes a short project stub per role into the agents docs dir (title, pointer line, the text's **This project** prompts); who runs now is `obor status` (or obor web), and `README.md` stays in the kit. |
| `worker-prompt.txt` | the work job's intro (`obor serve` stores it, `job_next` hands it out; read in place from the kit) | `{{task}}` and `{{base}}`; the worker's role texts follow it in the job. |
| `AGENTS-section.md` | nothing by itself: the project's lead pastes the block by hand into `AGENTS.md` / `CLAUDE.md` (`obor init` writes no rule text) | The rules every coding agent in the swarm obeys. |

`config.example.json` and `local.example.json` are separate.

## Placeholders
| Placeholder | Config source | Meaning |
|---|---|---|
| `{{project}}` | `project.name` | Display name of the project |
| `{{prefix}}` | `project.agent_prefix` | Agent-name / tab prefix (`{{prefix}}-o1`) |
| `{{lanes.dir}}` | `lanes.dir` | Directory holding the lane worktrees |

Anything else is literal: `docs/reviews/`, `docs/research/` and `AGENTS.md` appear as the defaults (`reviews.dir`
can differ; edit the copied docs if so).
