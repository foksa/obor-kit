# Observations (lead; read at session start, rewrite at each handoff)

Patterns about obor and how we work on it that a fresh session would otherwise rediscover. Curated, not a log: at
each handoff merge, update or delete items (an item goes when its cause is fixed). Keep it under ~40 lines. Decisions
live in `docs/decisions.md`, open work in `BACKLOG.md`, the lead's own working rules in its memory.

## Where we go in circles
- **An accepted recommendation became a constraint** (12-05: "no PTY stream"). Record such picks as trial defaults;
  name one when it blocks a request. Owner answers that go against the recommendation are owner decisions.
- **The owner trims UI on sight** (12-05/06: the rail, the sidebar's agent list, fit-to-width all cut after one look at
  the dev web). Put each UI wave on the dev web before stacking more on it; ask "is this element needed?" in specs.
- **A design rule that couples two questions looks broken** (12-05: "cannot join" also meant "cannot wrap" → strips
  and scrollbars). When the owner calls a result weird, ask the advisor for the model, not a patch.
- **Two strikes in one small function** (12-06: the Replace-input offer, RV-337): the second miss gets a whole-function
  rewrite with a case table and a fail-closed rule, not a third patch.
- **The page re-derives serve's state** (RV-322, RV-325, RV-337, both deep dives): specs for console features say
  which fact comes from serve; the client renders it.
- **A spec that forbids a file leaves the feature dormant**: name who wires it in the same wave.
- **Fix chains**: specs list every consumer of a new state and every entry point; a spec touching the terminal cites
  the probe findings.
- **Replacing a mechanism grows, deleting one shrinks**: name the deletions in the spec.
- **A research claim became a premise without a grep**: grep the field before relaying "X is only used for Y".

## Load is the hidden tax
- Flaky reds track machine load; run a release with the lanes idle and dispatch after it.
- **Serve restarts on each merge that changes its binary** (obor-kit only): the console flashed warnings at every
  restart until T-1869. Expect short serve gaps during merge-heavy waves; judge "intermittent" UI bugs against
  `.obor/state/logs/serve.log`'s restart lines first.

## Premises to check before proposing
- Measure before a rework; stop a cleanup batch when the per-task yield drops.
- Check processes, logs and code first; reviewers rate mixed-version findings from the window alone (check tags).
- **BACKLOG candidates go stale:** grep git log before offering one.
- **The Claude 5h limit is shared by Fable and opus.**
- **Only obor-kit and axis-alies count for compat** (owner 11-10).

## Local traps
- **The handoff reminder never fires** (500k threshold vs ~400k window): hand off by your own count at a wave end.
- **Agents may not drive terminals**: live probes go in `tests/conformance` through obor's adapters.
- **The lead cannot kill processes**: give the owner the exact `! kill <pid>` (pid checked by port or cwd).
- **Every `web/src` task rewrites `internal/web/dist`**: page tasks merge one at a time; chain them with `--after`.
- A temporary role-model switch (the second deep dive on sol): edit config, brief, wait for the agent to start, then
  `git checkout -- .obor/config.json`; never leave the main checkout's config dirty during merges.
- `obor web` does not follow a new binary: rebuild (`make -s build`) and restart the dev web after console merges.
- Serve fires waiting work on its old binary for ~30 s after a merge, before its self-restart.
- `cmd | tail` hides a failed exit; SSE filters in shell: use a small python filter, not awk tricks.
- External CLIs change under us (Codex auto-upgrades; Gatekeeper per binary per version).
