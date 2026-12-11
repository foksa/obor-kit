# obor 0.47 to 0.55: brief for the next blog post

For foksa.dev's writer. The post follows "obor 0.43 to 0.46" (`content/blog/obor-0-43-to-0-46.md` in foksa-dev,
2026-11-24) and covers v0.47.0 through v0.55.0. Owner's pick (2026-12-11): **one themed post**, built around the big
changes rather than one section per release, ending with one upgrade checklist like the previous post.

## Sources (read these; claim nothing they do not say)
- v0.47–v0.50: the GitHub release notes, `https://github.com/foksa/obor-kit/releases/tag/v0.47.0` … `v0.50.0`
  (`gh release view v0.4x.0` prints them), and the patch releases between them.
- v0.51–v0.55: `~/Work/obor-kit/docs/releases/v0.51.0.md` … `v0.55.0.md` (the same text as the GitHub notes).
- Upgrade steps: `~/Work/obor-kit/docs/UPGRADE-v0.47.md` … `UPGRADE-v0.55.md` (older ones are on GitHub at their tag).
- Background on what obor is: `~/Work/obor-kit/docs/marketing/obor-content-brief.md`, the README.
- Link each release to its GitHub tag, as the previous post does.

## Themes (a suggested order; regroup if the post reads better)
1. **Watch and steer from anywhere.** The agent page in obor web is a real terminal you can read and type into, from
   the desktop or the phone (v0.51); obor web over HTTPS on the tailnet and as an iPad/iPhone Home Screen app (v0.52);
   a phone push when an agent waits on you, the first mod (v0.53), following every project on the machine (v0.54).
2. **Settings are config, not releases.** Each CLI's permission and sandbox flags live in `agents.kinds.<kind>.args`
   (v0.50), a custom role gets its own CLI flags, efforts are read from each CLI; settings live at project level,
   never per lane (v0.49); subagents are a per-role switch for every role and every kind (v0.55).
3. **More agent CLIs, one mechanism.** pi joins as a kind (v0.48, experimental); Claude Code and Codex now run through
   the same kind mechanism as OpenCode, agy and pi (v0.50); Rex can be a project's terminal (v0.47, experimental); an
   agent's own status (a permission prompt, an error) shows on its status line, needs-you and web card (v0.47).
4. **obor cleans up after itself.** Sessions obor starts are disposable: deleted once nothing will resume them, the
   lead's excepted, plus a one-time `obor sessions prune` (v0.53); OpenCode's background service can no longer resume
   obor's workers (v0.53).
5. **A door for extensions.** One machine-wide event feed, `obor events --all`, with cursors and joined/caught_up/left
   lines (v0.54): the phone mod is built on it, and anyone can build the next one.
6. **Fewer interruptions for the lead and the owner.** `obor idle --owner` stops re-pinging while the lead waits on
   you (v0.49); a Codex agent stopped by its usage limit is a stop, woken after the reset, not silence (v0.54); a brief
   is not finished while the agent's subagent still works, and agy no longer asks you to approve its own bookkeeping
   (v0.55).

## Upgrade checklist (from the upgrade guides; check each against its guide)
- v0.50: after the install, in each project `obor serve restart`, `obor setup agents`, commit `.obor/config.json`,
  `obor config validate`; a project with its own args list pauses first and adds the flags the warning names.
- v0.53: the first serve deletes the backlog of finished sessions, and that cannot be undone.
- v0.55: agy 1.5.29 or newer for agy subagents and for lines posted to an agy agent's inbox.
- Every other release: read its upgrade guide; most say "nothing to do".

## Tone and limits
- Same reader as the previous posts: developers who already run Claude Code, Codex, OpenCode or agy.
- Say "experimental" wherever the notes do (Rex, pi). No numbers, benchmarks or quotes that the sources do not hold.
- Plain words; command and key names in code spans, exactly as the notes spell them.
