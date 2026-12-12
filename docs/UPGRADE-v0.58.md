# Upgrading an obor project from v0.57 to v0.58

## v0.58.0 (the obor app opens obor web; obor web on port 6267)

From v0.57.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **obor web moves from `http://127.0.0.1:8787` to `http://127.0.0.1:6267`.** A running obor web follows the new release
  by itself, within about 30 seconds when idle. Change what names the old port yourself: bookmarks and Home Screen
  pages, saved SSH tunnels (`ssh -L 6267:127.0.0.1:6267 <mac>`), and Tailscale's HTTPS proxy
  (`tailscale serve --bg 6267`). An `obor web --listen <ip>:<port>` you start by hand keeps its own port.
- **A click on the obor app** in `~/Applications` opens obor web, and starts it first when it does not run.
- **Linux:** the port is the same; there is no app.
