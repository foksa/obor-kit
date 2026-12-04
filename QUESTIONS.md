# Questions for the lead

- docs/design.md: the stable kit `~/.obor/kit` is a link to the newest versioned tree (`~/.obor/kits/<tag>`, moved by
  one rename), and the no-binary rule runs the newest release binary already in `~/.obor/bin` that verifies against
  `bin/checksums.txt`, saying so on stderr, before the repair hint. The "Stable channel" and "Hooks" paragraphs
  should name both.
- docs/design.md (agy): the paragraph on the start's `--settings` file still says obor names `agentMode: "auto"` for
  every agent, and the policy-flags list (Claude, Codex, OpenCode) leaves agy out. That key is now the project's
  `agents.kinds.agy.args` (`--settings '{"agentMode":"auto"}'`, the seed), which the kind folds into that file;
  `"args": []` leaves agy's own mode. The paragraph should say so, keep `toolPermission` as code's (lane-only), and the
  list should name agy's seed.
- docs/design.md (O-F2b, v0.50.0): the ship paragraph says "`scripts/ship` restarts nothing: its last line says they
  follow within a minute." That sentence should read "…its last line says they follow within 30 s when idle, else when
  their work ends (30 minutes at most)." The paragraph already gives serve's first idle pass and the 30-minute bound.
- docs/design.md (terminal port): the start paragraph says the terminal starts the agent through `port.AgentStarter`,
  asked of its `PaneControl`. It should say `port.PaneOps.Start`: the start is part of the pane operations every
  terminal implements, and `port.Control` builds the `PaneControl` in front of `Prompt`.
