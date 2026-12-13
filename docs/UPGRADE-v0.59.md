# Upgrading an obor project from v0.58 to v0.59

## v0.59.0 (notifications from the obor app; Linux in progress)

From v0.58.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **The obor app is replaced by version 1.1** in `~/Applications` by the installer. Its first notification asks
  "“obor” Notifications": open **Options** and choose **Allow**. Its row is in System Settings → Notifications.
- **Script Editor's notifications stop** once the app can post. If you turn obor's notifications off there, obor
  shows none from Script Editor either; the terminal's own (herdr's) still can.
- **Focus modes** hold obor's banners like any app's: the notes wait in Notification Center.
- **`obor status --json`** keeps its `launchd` field and adds `backend`, `state` and `pid`.
- **Linux:** not yet tried on a Linux desktop; see README's Linux section for what `install.sh` and `obor init` set up.
