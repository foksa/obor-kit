# Observations (lead; read at session start, rewrite at each handoff)

Patterns about obor and how we work on it that a fresh session would otherwise rediscover. Curated, not a log: at
each handoff merge, update or delete items (an item goes when its cause is fixed). Keep it under ~40 lines. Decisions
live in `docs/decisions.md`, open work in `BACKLOG.md`, the lead's own working rules in its memory.

## Where we go in circles
- **Coverage-based test cuts lose assertions** (12-03 RV-303; 12-08 four of ~140 cut tests in T-2021..T-2031 had
  keepers on another path: restart replay, a fold from a gate result). A "kept elsewhere" claim that combines tests or
  crosses a fold/restart needs a mutation probe; the reviewer's probes caught every one. Test cuts stopped 12-08.
- **We rebuilt in the page what the terminal already does** (12-04..12-07: a text Screen with reflow, a form walk,
  a scrollback replay, a text-matching trim; two days and most review findings). The real terminal (ghostty-web +
  the terminal's stream, scroll and input) replaced it in a day. Before building a page-side imitation, check what
  the terminal, ghostty or the agent CLI already offers, across all three terminals (12-05 checked only herdr).
- **Two guesses at a system UI effect** (12-08/09: the iPad Full screen blur took T-2038, T-2041, then T-2042). The third
  task read WebKit's source first and found the rule (top edge sampled once, before the first tap). For OS/browser
  chrome behaviour, spec "find the mechanism in the source, explain every observation" before the first fix.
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
- **A second path that re-derives a rule diverges** (12-13 RV-413: the quiet summary re-derived note eligibility and
  missed `lead_handles_needs` a day after it was added). Spec one decision function that every path calls.
- **A spec that forbids a file leaves the feature dormant**: name who wires it in the same wave.
- **Fix chains**: specs list every consumer of a new state and every entry point; a spec touching the terminal cites
  the probe findings.
- **Replacing a mechanism grows, deleting one shrinks**: name the deletions in the spec.
- **A research claim became a premise without a grep**: grep the field before relaying "X is only used for Y".

- **A lead's own CLI call can wake things up** (12-09: `opencode models` started opencode's service, which resumed
  dropped workers into idle lanes). Agent CLIs grow background daemons: run them only in the forms obor's guard allows,
  and when a lane shows edits no job made, look for a CLI process first (`ps`, its log), not at obor.
- **A rule that works from state also acts on the past** (12-09: the session reaper deleted the whole recorded backlog
  on its first serve, before the owner saw counts; the release's serves restart on their own, so "do X before the
  install" advice is moot). Ask "what does it do on its first pass over old data?" in the spec.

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
- **Any change under `macos/` stops `make release`** until the owner runs `sh scripts/sign app --force` (12-13: a
  comment in `main.m` from T-2214). A spec that touches `macos/` says so, so the signing is asked before the release.
- **The handoff reminder fires at 500k** (the window is larger since 12-07's /config: 700k auto-compact); hand off at
  the reminder's next break.
- **Agents may not drive terminals**: live probes go in `tests/conformance` through obor's adapters.
- **The lead cannot kill processes**: give the owner the exact `! kill <pid>` (pid checked by port or cwd).
- **Every `web/src` task rewrites `internal/web/dist`**: page tasks merge one at a time; chain them with `--after`.
- A temporary role-model switch (the second deep dive on sol): edit config, brief, wait for the agent to start, then
  `git checkout -- .obor/config.json`; never leave the main checkout's config dirty during merges.
- `obor web` does not follow a new binary: rebuild (`make -s build`) and restart the dev web after console merges;
  the dev web is not launchd: a reboot leaves it down.
- **Specs leaked `Model: opus`** onto backend work (12-07, the 5 h limit hit): only UI specs name a model.
- **A tooling task must test the real use, not the script alone** (T-1972's dependency link broke every page gate).
- Serve fires waiting work on its old binary for ~30 s after a merge, before its self-restart.
- `cmd | tail` hides a failed exit; SSE filters in shell: use a small python filter, not awk tricks.
- External CLIs change under us (Codex auto-upgrades; Gatekeeper per binary per version).
- **Disk:** the Linux guest images (~10 GB plus the builder's cache) and the Go cache (~9 GB in a day of lanes) push
  this Mac under the 5 GiB `needs-you disk`; trim the Go cache and stale `container image list` tags first.
- A worker that copies its lane directory copies its `.git` file: a commit in the copy lands on the lane branch
  (12-13 T-2191; a mixed reset to the parent fixed it).
