# Upgrading an obor project from v0.60 to v0.61

## v0.61.0 (disk: `obor stop --free`, the nightly's worktree removed after each run)

From v0.60.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **The first nightly after the upgrade** removes `merge-nightly` when it ends; each later nightly adds it and runs
  `lanes.setup` there again, so a nightly takes as long as a fresh lane setup on top of its checks.
- **To give a stopped project's disk back:** `obor stop --free --dry-run` lists what would go, `obor stop --free`
  removes it; `obor start` sets the worktrees up again.
