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
