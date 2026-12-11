# Upgrading an obor project from v0.55 to v0.56

## v0.56.0 (signed macOS binaries, launchd through `~/.obor/bin/obor`)

From v0.55.0. Nothing to change in a project's config.

```sh
# macOS, after updating the kit, in each project's main checkout when the project is idle:
obor serve install   # rewrites obor.serve.<name> and obor.web to start ~/.obor/bin/obor; restarts that serve
```

- **First check the signed binary:** `codesign -dv ~/.obor/bin/obor` prints `Identifier=dev.foksa.obor`. If the file is
  missing, the installer stopped at its copy step: run the installer again before `obor serve install`, or the plists
  are written in the direct form.
- **Until you run it,** a project's plists keep starting `<kit>/bin/obor` directly, which keeps working: serve still
  follows the new binary. launchd then still starts the unsigned shim, so macOS's background-item rows and
  notifications for obor stay as they were. `obor start` rewrites that project's serve plist only; `obor.web` switches
  at the first `obor serve install` or `obor init` on the machine.
- **`obor.web` belongs to the project that last ran `obor serve install`** (its kit and its `PATH`). On a machine with
  more than one kit (a self-hosting checkout), run it last in the project whose kit should serve the page.
- **Expect one more round of macOS "background item" notifications** when the plists switch (each item's program
  changes). Later upgrades should not change the plists again.
- **Linux:** nothing to do.
