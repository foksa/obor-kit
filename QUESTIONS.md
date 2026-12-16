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
- docs/design.md (the web's agent-session API): the reads paragraph still describes `/api/v1/agent/messages`, the
  stream's `messages` read and its `messages_from`/`messages_session` values, the `message` event, `can.messages` and
  the `no_messages` code; the stream's `want` is `status` and `screen`. Their kind-protocol half is gone from
  `docs/agents/kind-protocol.md`.
- docs/design.md (models): the Models paragraph says an unknown-model refusal carries the entry to paste and that
  `obor setup agents` adds the entry of each name the levels or roles use, naming the frozen `config.UpgradeModels`
  table. Neither exists: the refusal lists the names `agents.models` has, and only `obor init` writes model entries
  (its starter list).
- docs/design.md (the delay): the worker's-dialog paragraph names only the Mac's unlock, idle, front app and focused
  terminal pane as looking. A fresh `seen` report from obor web's visible, focused terminal view (`wire.SeenReq`,
  fresh for 15 s) also counts, from the Mac or the phone, without the Mac's lock state or the terminal in front.
