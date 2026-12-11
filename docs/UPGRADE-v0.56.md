# Upgrading an obor project from v0.55 to v0.56

## v0.56.0 (signed macOS binaries, launchd through `~/.obor/bin/obor`)

From v0.55.0. Nothing to change in a project's config.

```sh
# macOS, after updating the kit, in each project's main checkout when the project is idle:
obor serve install   # rewrites obor.serve.<name> and obor.web to start ~/.obor/bin/obor; restarts that serve
```

- **Until you run it,** a project's plists keep starting `<kit>/bin/obor` directly, which keeps working: serve still
  follows the new binary. `obor start` and `obor init` rewrite the plists too.
- **Expect one more round of macOS "background item" notifications** when the plists switch (each item's program
  changes). Later upgrades should not change the plists again.
- **Linux:** nothing to do.
