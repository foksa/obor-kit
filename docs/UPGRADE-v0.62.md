# Upgrading an obor project from v0.61 to v0.62

## v0.62.0 (a notification click opens the terminal)

From v0.61.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **A click on a Mac notification** now focuses the pane in the project's terminal; to keep obor web, choose "obor web"
  on the Settings page (or set `"notifications": {"click": "web"}` in `~/.obor/settings.json`).
- **Rex:** turn on Remote Control in Rex's Settings → General, or a click opens obor web.
- **herdr:** obor brings forward the app the lead runs in once the lead has started again under v0.62 (`obor lead`).
