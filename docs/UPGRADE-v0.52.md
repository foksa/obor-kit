# Upgrading an obor project from v0.51 to v0.52

## v0.52.0 (HTTPS on the tailnet, the iPad Home Screen app, cleanups)

From v0.51.0. No pause and no edit before the install. Running agents keep working.

```sh
# After updating the kit, in each project's main checkout:
obor config validate     # a FAIL on project.terminal: delete the key (below)
```

**`project.terminal` is retired.** Nothing reads it: the terminal kind is the one recorded in
`.obor/state/terminal-kind` (v0.51's upgrade recorded it). A config still holding the key fails `obor config validate`
(every other command warns and ignores it). Check that `cat .obor/state/terminal-kind` names the terminal the project
runs in, then delete the key from `.obor/config.json` and commit it.

**Upgrades from releases before v0.51 are not covered.** The config and setup migrations for v0.43-era model entries,
v0.45's plugin line and pre-v0.23 configs are gone. A project on an older release upgrades to v0.51.0 first.

**HTTPS on the tailnet.** `tailscale serve --bg 8787` (once, on the Mac) serves obor web at
`https://<machine>.<tailnet>.ts.net` with Tailscale's certificate. Enable HTTPS certificates in the Tailscale admin
console's DNS page first; the machine and tailnet names then appear in public certificate logs. obor web reads the
Mac's Tailscale name at its start and retries until Tailscale answers; it accepts that name and nothing else. As with
`--listen`, every device of the tailnet has full control.

**The iPad and iPhone Home Screen app.** Add obor web to the Home Screen (Share → Add to Home Screen) for a window with
no Safari bars and a working keyboard. In Safari, Full screen is the page's own: Safari ends its own full screen when
the keyboard opens.

**The question hook is gone.** A blocked agent still raises needs-you and the owner's notice, worded from its dialog's
type, without the question's text. A Claude session started before v0.51.0 may log an unknown `obor hook question`
until it restarts.

**`obor config validate` checks the checkout it runs in.** In a lane or a merge's scratch worktree it reads that
worktree's `.obor/config.json`, so the merge guard now fails a candidate whose config fails. Every other command still
reads the main checkout's config.

**agy role agents.** A reviewer or deep dive on agy writes, edits and reads its probe dir with no prompt (the kind adds
`write_file(<dir>)` and `read_file(<dir>)` for that dir only), in every project. agy's file-access and edit dialogs
read as blocked.

**Back to v0.51.0.** Install v0.51.0 and run `obor serve restart`. Nothing to restore: v0.51 reads the recorded
terminal kind. Untested beyond reading the code.
