# Questions for the lead

- docs/design.md: the stable kit `~/.obor/kit` is a link to the newest versioned tree (`~/.obor/kits/<tag>`, moved by
  one rename), and the no-binary rule runs the newest release binary already in `~/.obor/bin` that verifies against
  `bin/checksums.txt`, saying so on stderr, before the repair hint. The "Stable channel" and "Hooks" paragraphs
  should name both.
