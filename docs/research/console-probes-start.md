# Console probe: start a stopped role agent or lead from serve (Q6)

Probe Q6 of `docs/research/agent-console-plan.md` §2. It decides N9's scope for S14: role agents only, or the lead
too. Background: `docs/ui/agent-control.md`, N9 and the control slot's "stopped, no pane" row.

- Date: 2026-12-05, one machine (macOS, Darwin 27.2). herdr 0.9.5, Claude Code 2.1.337 (haiku).
- Code: `tests/conformance/live_start.go`. Run it with `make conformance TIER=live KIND=start TURN=1`. It is live only,
  runs only when named, and makes two model calls: one reply per agent, plus whatever `/obor:lead` does in the
  scratch kit.
- Method:
  - One throwaway herdr session (`obor-conf-start`), with the conformance lab's scratch project (`newLab`):
    `roles.lead` and `roles.advisor` are both `haiku`; the kit is the repository's own obor (`realKit`); the lab's stub
    serve listens on the app socket.
  - Every start goes through serve's launcher path: `launch.Launcher.Launch` (`port.Launch{Agent, NoStop}`), the same
    launcher `serveLauncher` builds (`cmd/obor/restore.go:35`). Its `Where` answers `none`, which is what serve's
    identity table says for a stopped agent. Its `Sessions` and `Report` act as serve's session record.
  - For the placed rows, `Place` is herdr's `Setup.Place` with obor setup's placement (kind `role` or `lead`, the
    role's cwd, `setup.PlaceProjectOf`).
  - No obor-kit agent was touched, and neither was the owner's default herdr session.

## Answer

- **Serve cannot start an agent that has no pane.** `Launch{Agent, NoStop}` without `Place` refuses with
  `no pane labelled cf-advisor (pass --pane)` and places nothing. `cf-lead` gets the same refusal. Serve passes
  `Place` only for a lane's worker (`PlaceLane`), never for a role or the lead.
- **With a `Place`, the pane goes where `obor setup role` puts it.** The advisor got a new `roles` tab, in a new
  workspace named after the project. The lead got a new `lead` tab. Each pane was alone in its tab.
- **A stopped agent at its labelled pane is restarted there, and its recorded session is resumed.** This held for
  the role and for the lead. The launcher said `resuming <sid> (from record)` and ran Claude with
  `--resume <sid>`. The earlier reply was on screen, the agent came up idle, and no prompt was typed.
- **The first prompt:**
  - A fresh start with `Prompt` carries it in argv. It arrived and was answered.
  - A fresh start without one gets the role's own prompt. For the lead that is `/obor:lead`, which showed on screen.
    The advisor, a custom role with no skill, gets nothing.
  - A resume carries no first prompt.
- **Trust dialog:** the first start in the scratch checkout was held by Claude's trust dialog. The launcher
  returned it as `*port.TrustDialog` with the agent started, which is the same thing serve's brief start handles with
  `trustNeeds`. The lead's start, which came later in the same checkout, met no trust dialog.
- **A race right after a stop.** In one of the three runs, both agents' starts failed when they were made right
  after the stop:
  - `agent.get` on the pane already said no agent ran there.
  - Yet herdr's `agent.start` refused the agent's own name as taken (`agent_name_taken`, the candidate being the
    same pane at `Idle`).
  - The herdr adapter's clear of the kept name answered `agent_not_found`, so the start failed with
    `start failed in w1:p2 (no agent runs there: the pane is at its shell, maybe mid-command: …)`.

  In the next run, the same sequence started at once.

**Recommendation: N9 covers the lead too.** The launcher starts the lead from serve exactly as it starts a role
agent; rows 1-4 have the same outcome for both. What the lead needs on top of a role is small, and is listed below.
Keep the integrator and lane agents out of N9:

- The integrator takes its work from serve. Serve's launcher has no `Job` hook (`cmd/obor/serve.go:202`), so a
  start from the page would come up without its review job's wake.
- A worker has the Resume box and dispatch.

## Rows (the run that passed)

| Row | Agent | Request | Outcome |
|---|---|---|---|
| ST-advisor-1 | cf-advisor, never started, no pane | `Launch{NoStop}` | refused: `no pane labelled cf-advisor (pass --pane)`, 0 → 0 panes |
| ST-advisor-2 | the same | `Launch{NoStop, Fresh, Place, Prompt}` | `RESTARTED cf-advisor (pane w1:p2, session new)`; placement said "workspace w1 created for conf; tab roles: pane w1:p2"; trust dialog held it (answered); reply on screen |
| ST-advisor-3 | quit, its labelled pane at its shell | `Launch{NoStop}` | `RESTARTED cf-advisor (pane w1:p2, session babceaa8-…)`; `resuming babceaa8-… (from record)`; argv `… --resume babceaa8-… --name conf cf-advisor`; earlier reply on screen; idle, nothing typed |
| ST-advisor-4 | quit again | `Launch{NoStop, Fresh}` | `RESTARTED … (session new)`; no first prompt (the role has no skill) |
| ST-lead-1 | cf-lead, never started, no pane | `Launch{NoStop}` | refused: `no pane labelled cf-lead (pass --pane)` |
| ST-lead-2 | the same | `Launch{NoStop, Fresh, Place, Prompt}` | `RESTARTED cf-lead (pane w1:p3, session new)`; "tab lead: pane w1:p3"; no trust dialog; reply on screen |
| ST-lead-3 | quit, its labelled pane at its shell | `Launch{NoStop}` | `RESTARTED cf-lead (pane w1:p3, session 2b64c014-…)`; `resuming … (from record)`; argv `… --resume 2b64c014-… --name conf cf-lead`; earlier reply on screen; idle |
| ST-lead-4 | quit again | `Launch{NoStop, Fresh}` | `RESTARTED … (session new)`; `/obor:lead` on screen as its first prompt |

`conformance: 8 pass, 0 fail, 0 skip, 0 warn`.

In the run before that one, ST-advisor-3 and ST-lead-3 failed on the race above, after 0.0 s between the shell
coming back and herdr dropping the agent from `agent.get`. In the passing run that gap was 0.4 s and 0.2 s.

The probe made one substitution. The Claude SessionStart hook's record did not reach the lab's stub serve, so the
probe recorded the session id obor named at the start (`port.Started.Session`, the `--session-id` obor passes). For
Claude, that is the id the hook reports.

## How each command starts an agent (code)

### The launcher (`internal/launch/launch.go`)

- **`launch` (542-694)** is the one start path. Locate runs first, under the agent's restart lock (554).
- **`NoStop`** refuses a running agent with a `*port.Running` (559-561) and refuses a pane that runs another program
  (638-640). It never stops or schedules anything (618).
- **No pane:** an agent with no pane of its own is placed only when `req.Place` is set (564, then `place` at
  941-962). Otherwise `resolve` refuses it with `no pane labelled <agent> (pass --pane)` (324-326).
- **Session (`sessionOf`, 786-833):**
  - A recorded session of the agent's kind is resumed after its transcript is checked (800-812).
  - With no record, a role agent at a pane running nothing starts fresh and says so (823-825). The lead is
    excluded from that rule: it fails with `no session to resume for <lead> (pass --fresh to start a new one)`
    (826-827).
  - `Fresh` skips all of this (794-796).
- **First prompt (`firstPrompt`, 858-898):**
  - A job's wake applies only to a lane worker or the integrator, and only when the launcher has a `Job` hook
    (860-870).
  - A resume carries no prompt (879-880).
  - A fresh start with no prompt gets the role's `StartPrompt` (883-895): `/obor:<skill>` on a kind with skills, else
    the skill-file sentence (`internal/roles/roles.go:226-237`). Only the lead has a skill (`roles.go:61`); the custom
    roles have none (`roles.go:82-86`).
  - `Handoff` gives the lead's `HandoffPrompt` (892-893).
- **Trust and quarantine:**
  - A fresh start held by a trust dialog counts as started and is returned as a `*port.TrustDialog` (`outcome`,
    905-914).
  - The lead's quarantine is a warning, and the start goes on (576-582). For any other agent it is a refusal.
    Serve's launcher writes its `Out` to `io.Discard`, so that warning would be lost.

### The commands

- **`obor restart <agent>` (`cmd/obor/restart.go:25-96`):**
  - A `launch.Request` with no `Place` (81-93), so an agent with no pane is refused.
  - Its `Job` hook asks serve for the open job (85-87).
  - `--handoff` is allowed for the lead only (70-75), and implies `--fresh` (41).
  - Default: resume the recorded session.
- **`obor brief <role> <text>` (`cmd/obor/send.go:86-126`)** is a request to serve (`briefCall`,
  `internal/app/brief.go:191`):
  - It refuses the lead (215).
  - For a role agent that is stopped at a labelled pane at its shell (`shellPane`,
    `internal/app/rolestop.go:148`), the brief's line becomes the first prompt of a fresh start in that pane
    (`routeOf`, `internal/app/deliver.go:125`; `deliverLine`, 262-268). That start passes no `Place`.
  - With no shell pane, the brief is held ("… not running and no shell pane of it is there to start it in").
  - `--fresh` stops a running role agent first (`freshStop`).
- **`obor lead [--resume]` (`cmd/obor/lead.go:54-153`):**
  1. Wakes a stopped project first, with `obor start`'s steps (90-98).
  2. Calls Locate (107). If the lead runs, it says `OK … runs` and touches nothing (112-123).
  3. If the lead has a labelled home pane at its shell, it calls `Restart` there (147-148). That start is fresh
     unless `--resume` is given (56-63), the opposite default to `obor restart`. Run from that pane itself, the
     start is scheduled to run once `obor lead` has exited (149-150).
  4. With no home pane, it asks for `roles.lead`'s type (126-128), then takes the caller's own pane when the terminal
     allows it (`LeadHere`, `internal/setup/agent.go:217`).
  5. Failing that, it runs `obor setup role lead --start`: a new `lead` tab, a fresh start (136-139), and a last line
     naming the workspace, tab and pane (`sayWhere`).
- **`obor setup role <role> --start` (`internal/setup/agent.go:298-310`)** is the one start with a `Place`. Its
  placer is `s.placement` (339-350): kind `lead`, `lane` or `role`, the role's cwd and the start's env. herdr's
  `Setup.Place` (`internal/herdr/setup.go:57`) then asks `app/layout` where the pane goes
  (`internal/app/layout/layout.go:7-15`):
  - The lead goes in the first `lead` tab that has no pane, else a new `lead` tab.
  - A role goes in the first tab with room whose panes are all roles' panes, else a new `roles` tab.

### Serve's launcher (`cmd/obor/restore.go:35-42`, used at `cmd/obor/serve.go:202`)

It is `Cfg`, `Env`, the terminal's `Control` and `Out` (`io.Discard`), plus serve's in-process `Where`, `Sessions`,
`Report` and `Started`. Compared with the commands above:

- **What it does the same:** it locates the agent, refuses a running one under `NoStop`, resumes a recorded session,
  gives a fresh start its role's first prompt, and returns a trust hold as started.
- **What it does not do:**
  - It places no pane for a role or the lead: `PlaceLane` covers only a lane's worker (`serve.go:211`).
  - It has no `Job` hook, which matters only for the integrator and a lane worker.
  - It does not wake a stopped project.
  - It does not take a caller's pane (serve has none).
  - It does not say where a new pane went.
  - It does not show the lead's quarantine warning, because `Out` is discarded.

## S14: the request and what serve must add

**Socket call:** `wire.AgentStartReq{Envelope, Source, Fresh bool}`, method `agent_start`, in
`internal/app/wire/request.go`. It follows `InterruptReq`'s pattern: a call id, `joinCall` for a repeat, and a
fact recorded with the source and the reply.

**Serve (`internal/app/agentstart.go`):**

1. Take the agent. Allowed: the project's lead, or a role agent on no lane (`p.roleAgent`), minus the integrator.
   `roleAgentOf` excludes the lead, and the brief path refuses it, so S14 needs its own predicate.
2. Call `fx.Agents.Launch(ctx, port.Launch{Agent: to, Fresh: c.Fresh, NoStop: true, Place: placer})`.
3. Map the outcome:
   - a `*port.Running` → `running`;
   - a `TrustHeld` → started, plus `trustNeeds`, as `deliverLine` does;
   - a FAIL → `failed`, carrying its line;
   - the lead's `no session to resume` → `no_session`.

   The reply is the launcher's `RESTARTED <agent> (pane …, session …)` line.

**Placement:** a new `Loop` hook that mirrors `PlaceLane`, for example
`PlaceAgent func(ctx, agent string, env []string) (string, error)`. In `cmd/obor/serve.go` it is built from `setup`
the way `PlaceLane` is, with `setup.start`'s place closure (`s.placement(a, where{}, env)`, `Starts: true`).
`setup` would need to export that. A new pane for an agent whose role has no type is refused with `no_type`, as
`obor lead` refuses one (`lead.go:126-128`).

**Session (`fresh`):** without `fresh`, the start resumes the recorded session. This is what `obor restart` does, the
CLI twin the design names, and it keeps the lead's context. The lead with nothing recorded is refused with
`no_session`, and the page then offers "Start fresh", which sends `fresh: true` and gets the role's first prompt
(`/obor:lead`). A role agent with nothing recorded starts fresh anyway (`sessionOf` 823-825). `Handoff` stays the
CLI's.

**Refusal codes:**

- `disabled`: web.control is off.
- `integrator` and `lane`: not N9's agents.
- `not_identified`: Locate's refusal, an ambiguous agent.
- `stopped`: the project is stopped. Serve does not run `obor start`'s steps; the page links to that.
- `running`, `no_session`, `no_type`, `failed`: from the outcome mapping above.

**The web route:** `POST /api/v1/agent/start {project, agent, fresh, call}` in `internal/web/control.go`, beside
`interruptAPI`, with the same mapping from code to HTTP status. The row's one field is `can.start`: true for N9's
agents when web.control is on.

**What `obor lead` does that serve must copy:**

1. Placing a new pane with kind `lead`. The layout rule is the terminal adapter's, so this is only the `Place`
   hook above.
2. Refusing a new lead pane when `roles.lead` has no type.
3. Saying where a new pane went: the page can name the pane from the reply.

What it must not copy:

- Waking a stopped project: refuse with `stopped`.
- `LeadHere`, since serve has no caller pane.
- The self-pane schedule: `NoStop` never schedules.
- The fresh default: the page resumes, as `obor restart` does.

**Two more things for S14:**

- Return the lead's quarantine warning in the reply, since serve's `Out` is discarded.
- Treat the race as retryable. A Stop followed quickly by Start from the page can meet herdr's kept name. Either the
  herdr adapter retries the start within its shell bound, as it already does for `PaneBusy`, or the reply carries
  the launcher's retry hint and the page offers Start again.

## Concern

The herdr adapter's name clear does not cover this race (`startAgent` and `clearName`,
`internal/herdr/socket.go:635-670`):

- `agent.get` by name says no agent holds the name.
- `agent.start` says the name is taken by the same pane at `Idle`.
- Renaming by the name answers `agent_not_found`.

So the start fails, even though the pane is a shell and nothing runs. `obor restart` starts through the same
`startAgent`, so it can meet this too right after an agent's exit (not run here). The probe saw it in one run of three
and did not try to reproduce it on purpose.

Recommendation: retry `agent_name_taken` for the start's own pane within the launcher's shell bound, as `PaneBusy` is
retried. Do it in the herdr adapter, not in S14.
