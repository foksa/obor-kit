# The notification probe: the owner's steps

A scratch app, `dist/obor-probe.app` ("obor probe", bundle id `dev.foksa.obor.probe`), built from `macos/probe/`.
It has its own Notifications row and never touches obor.app's. It only writes a log; it touches no launchd job,
`tccutil` or `sfltool`. Step 10 removes it. About 10 minutes.

What it answers (`docs/research/platform-plan-fable.md` O-1): (1) no entitlement needed, (2) the prompt and the
Settings row, (3) a click after the app quit reaches it, (4) the same id replaces a notification, (5) a URL reaches
the app running and not running, (6) the app tells three kinds of launch apart.

## Before you start

**Terminal 2** (leave it open, it shows the log):

```sh
touch ~/Library/Logs/obor-probe.log; tail -f ~/Library/Logs/obor-probe.log
```

**Terminal 1** (every step below runs here):

```sh
cd ~/Work/obor-kit
post() { open -g -a ~/Work/obor-kit/dist/obor-probe.app "obor-probe://post?id=$1&n=$2"; }
quitprobe() { open -g -a ~/Work/obor-kit/dist/obor-probe.app 'obor-probe://quit'; }
```

`post a 1` posts "probe 1" with id `a`. `quitprobe` quits the app.

## Steps

### 1. Build and sign

```sh
sh scripts/sign probe
```

Expect the last line: `sign: signed dist/obor-probe.app (dev.foksa.obor.probe) …`. If the keychain asks, click
**Allow**, not Always Allow. Then check it:

```sh
codesign -dvv dist/obor-probe.app 2>&1 | grep -E 'Identifier|flags'
codesign -d --entitlements - dist/obor-probe.app
```

Expect `Identifier=dev.foksa.obor.probe`, `flags=0x10000(runtime)`, and no entitlements printed.

### 2. First start: the prompt (questions 1 and 2)

This empties the log (terminal 2 keeps following it) and starts the app:

```sh
cat /dev/null > ~/Library/Logs/obor-probe.log
open dist/obor-probe.app
```

A prompt appears. **Before clicking Allow**, take a screenshot of it (or copy its text). Then click **Allow**.

Expect in the log: `launch: …`, then `requestAuthorization: granted=1 error=(null)`.

### 3. The Settings row (question 2)

Open **System Settings → Notifications** and find "obor probe". Note its name, icon and options (style, sounds,
badges, Notification Center). The log's `settings: …` line should match.

### 4. A post to the running app (question 5, running)

```sh
post a 1
```

Expect a banner "obor probe / probe 1"; the app does not come to the front. Log: `url: …`, `post: id=a … error=(null)`,
`present: id=a …`.

### 5. Replacement (question 4)

```sh
post a 2
```

Open **Notification Center**: one obor probe row reading "probe 2", and "probe 1" gone.

```sh
post b 3
```

Now two rows: "probe 3" and "probe 2". (If "probe 1" is still there next to "probe 2", the answer is no.)

### 6. A click after the app quit (question 3)

Leave both notifications in Notification Center.

```sh
quitprobe; sleep 1; pgrep -x obor-probe || echo "not running"
```

Expect `quit` in the log and `not running` here. Now **click the "probe 3" row** in Notification Center.

Expect in the log, in this order: `launch: …` (a new pid), `notification click: id=b …`,
`launched by: notification click`.

### 7. A post to an app that is not running (question 5, not running)

```sh
quitprobe; sleep 1; post c 4
```

Expect a banner "probe 4", and in the log: `launch: …`, `url: …`, `post: id=c … error=(null)`, `launched by: url`.
The app does not come to the front.

### 8. Three kinds of launch (question 6)

Steps 6 and 7 already logged `launched by: notification click` and `launched by: url`. The third:

```sh
quitprobe; sleep 1; open dist/obor-probe.app
```

Expect `launched by: icon click …`. Then, with it still running:

```sh
open dist/obor-probe.app
```

Expect `reopen: icon click on the running app`.

### 9. A re-sign keeps the row

```sh
quitprobe; sleep 1; sh scripts/sign probe && open dist/obor-probe.app
```

Expect no new prompt, `requestAuthorization: granted=1`, the same `settings:` line, and still one "obor probe" row
in System Settings → Notifications.

### 10. Send the answers, then remove it

Copy the whole log for the lead:

```sh
pbcopy < ~/Library/Logs/obor-probe.log
```

Paste it to the lead with the step 2 screenshot and what step 3 showed. Then remove the probe:

```sh
quitprobe; sleep 1; rm -rf dist/obor-probe.app; rm -f ~/Library/Logs/obor-probe.log
```

Clear obor probe's notifications in Notification Center. Its row in System Settings → Notifications goes with the
app (if it is still listed, quit and reopen System Settings).

## Results (owner's run, 2026-12-13, macOS 27.2.1; log read from the owner's panes)

| # | Question | Answer | Evidence |
|---|---|---|---|
| 1 | No entitlement needed | yes | hardened runtime, no entitlements: `requestAuthorization: granted=1 error=(null)` |
| 2 | Prompt and Settings row | the prompt: "“obor probe” Notifications — Notifications may include alerts, sounds, and icon badges. [Options ▾]" (Allow is under Options), with the app's icon; the row allows `authorization=2 alert=2 sound=2 style=1` (banners) | owner's screenshot; `settings:` line after Allow |
| 3 | A click after quit relaunches and reaches the delegate | yes | new pid: `launch:`, `notification click: id=b action=com.apple.UNNotificationDefaultActionIdentifier`, `launched by: notification click`; the click arrives before `requestAuthorization`'s answer, so the delegate must be set at launch |
| 4 | Same id replaces | yes | owner: after `post a 2` one row "probe 2", "probe 1" gone; `post b 3` gave two rows |
| 5 | `open -g -a <app> obor-probe://…` reaches the app running and not running | yes, both | running: `url:` then `post: … error=(null)`; not running: `url:`, `launch:`, `post: id=c … error=(null)`, `launched by: url`; the app did not come to the front |
| 6 | Three launches told apart | yes | `launched by: notification click` / `url` / `icon click`, and `reopen:` for an icon click on the running app |
| 9 | A re-sign keeps the permission and the row | yes | after `sh scripts/sign probe` again: `granted=1` with no prompt, the same `settings:` line; owner: still one row in System Settings |

Also seen: with a Focus mode on, notes are delivered to Notification Center without a banner (`post:` accepted, no
`present:` line). Breaking through Focus would need the Time Sensitive interruption level, a later decision.
The first `settings:` line of the first run is from before the owner's answer (RV-405 #1, accepted).
