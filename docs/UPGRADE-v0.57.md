# Upgrading an obor project from v0.56 to v0.57

## v0.57.0 (macOS shows `obor` for the background processes)

From v0.56.0. Nothing to change in a project's config.

```sh
# macOS, after updating the kit, in each project's main checkout when the project is idle:
obor serve install   # rewrites obor.serve.<name> and obor.web to name the obor app; restarts that serve
```

- **If Login Items still shows the certificate's name afterwards,** macOS kept what it recorded for the old entries:
  run `obor serve uninstall` in every project, open System Settings > General > Login Items & Extensions, wait some
  seconds, quit System Settings, then run `obor serve install` in every project again.
- **Until you run it,** the old plists keep working and macOS keeps the old name.
- **`obor.web` belongs to the project that last ran `obor serve install`.** On a machine with more than one kit (a
  self-hosting checkout), run it last in the project whose kit should serve the page.
- **Expect one round of macOS "background item" notifications** when the plists switch.
- **An `obor.app` of another vendor in `~/Applications`** stops the installer before anything changes: move it away, then
  run the installer again.
- **Linux:** nothing to do.
