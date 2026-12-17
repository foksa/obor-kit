# Upgrading an obor project from v0.62 to v0.63

## v0.63.2 (a worker that stops without a report asks at once)

From v0.63.1. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

## v0.63.1 (no note while you look at the agent; "waits on you" notes withdrawn)

From v0.63.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- A lead or role note shown by v0.63.0 and still open at the upgrade may be withdrawn and sent again once.

## v0.63.0 (workers notify at once unless you are looking; notes are withdrawn once answered)

From v0.62.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **macOS:** withdrawal needs the obor.app this release installs; an older app ignores it, and its notes stay.
- **herdr:** "looking at the pane" needs the app herdr runs in, recorded when `obor lead` starts inside herdr. Until
  then, a herdr worker's dialog always notifies after 5 s.
- **obor web:** an open page counts as watching only once it is reloaded on v0.63.
