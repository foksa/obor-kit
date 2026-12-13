# The notification probe: the owner's steps

A scratch app, `dist/obor-probe.app` (bundle id `dev.foksa.obor.probe`, name "obor probe", the obor icon, no Dock icon,
URL scheme `obor-probe`), built from `macos/probe/` and signed by `sh scripts/sign probe`. It shares nothing with
obor.app: its own bundle id means its own Notifications row and its own prompt. It touches no launchd job, `tccutil`
or `sfltool`. It is not notarized and is never downloaded.

It answers the six questions of `docs/research/platform-plan-fable.md` O-1 (from `desktop-integration.md` §A.6):

1. A Developer ID app needs no entitlement to post notifications.
2. What the permission prompt says and what the Settings row looks like.
3. A click on a delivered notification after the app quit relaunches it and reaches the delegate.
4. A second post with the same identifier replaces the first.
5. `open -g -a dist/obor-probe.app 'obor-probe://post?…'` reaches the app running and not running.
6. The app tells three launches apart: a click on its icon, a URL, a notification click.

The probe appends every event to `~/Library/Logs/obor-probe.log`, one line each, with a timestamp and its pid:

| Line | Meaning |
|---|---|
| `launch: bundle=… args=…` | the process started |
| `requestAuthorization: granted=<0/1> error=<…>` | the answer to the permission request |
| `settings: authorization=… alert=… sound=… style=…` | what the Settings row allows (`authorization` 2 = allowed) |
| `url: obor-probe://…` | a URL reached the app |
| `post: id=<id> text="probe <n>" error=<…>` | a notification was handed to the system (`error=(null)` = accepted) |
| `present: id=<id> …` | the system showed a notification while the app runs |
| `notification click: id=<id> …` | the delegate got a click |
| `reopen: icon click on the running app` | the running app was opened again from its icon |
| `launched by: url \| notification click \| icon click …` | printed 1.5 s after a launch: the first thing that arrived |
| `quit` | `obor-probe://quit` ended the app |

Read the log in a second terminal: `tail -f ~/Library/Logs/obor-probe.log`. In every step below, "post" means
`open -g -a dist/obor-probe.app 'obor-probe://post?id=<id>&n=<n>'` from the repo root. Quote the log lines (and a
screenshot of the prompt, step 3) in your answer to the lead.

## Steps

1. **Build and sign.** `sh scripts/sign probe`. It ends `sign: signed dist/obor-probe.app (dev.foksa.obor.probe)`.
   Check the signature and that it carries no entitlements:
   `codesign -dvv dist/obor-probe.app 2>&1 | grep -E 'Identifier|flags'` shows `Identifier=dev.foksa.obor.probe` and
   `flags=0x10000(runtime)`; `codesign -d --entitlements - dist/obor-probe.app` prints nothing after the executable
   line.
2. **Start it (question 1).** `rm -f ~/Library/Logs/obor-probe.log; open dist/obor-probe.app`. No Dock icon appears.
   Read the log: `launch:` then `requestAuthorization: granted=…`. Question 1 holds when the prompt appears and the
   app signed with no entitlement gets `granted=1 error=(null)` after you click Allow.
3. **The prompt and the row (question 2).** Copy the prompt's text exactly (or take a screenshot) before you click
   Allow. Then open System Settings > Notifications: find the row, copy its name and icon, and the options it offers
   (style, sounds, badges, Notification Center). The log's `settings:` line shows what the row allows.
4. **A post reaches the running app (question 5, running).** Post `id=a&n=1`. Read the log: `url:`, `post: … error=(null)`,
   `present:`. A banner "obor probe / probe 1" appears; the app does not come to the front.
5. **Replacement (question 4).** Post `id=a&n=2`. Read the log (`post: id=a text="probe 2"`). Open Notification Center:
   one row from obor probe reads "probe 2" and "probe 1" is gone. Post `id=b&n=3`: two rows, "probe 3" and "probe 2".
   If "probe 1" still shows beside "probe 2", the answer to question 4 is no.
6. **A click after the app quit (question 3).** Leave both notifications in Notification Center.
   `open -g -a dist/obor-probe.app 'obor-probe://quit'`; the log shows `quit`, and `pgrep -x obor-probe` prints
   nothing. Click the "probe 3" row in Notification Center. Read the log: a `launch:` line with a new pid, then
   `notification click: id=b …`, then `launched by: notification click`. The click reaches the delegate when the
   `notification click:` line follows the new `launch:` line.
7. **A post to an app that is not running (question 5, not running).** Quit it again (as in step 6). Post `id=c&n=4`.
   Read the log: `launch:`, `url: …`, `post: … error=(null)`, `launched by: url`. The app starts without coming to
   the front. Then check the notification showed: if the banner is missing, write that down with the `post:` line.
8. **The three launches (question 6).** Each launch prints its own `launched by:` line:
   - a click on a notification: step 6 (`launched by: notification click`);
   - a URL: step 7 (`launched by: url`);
   - a click on its icon: quit it, then `open dist/obor-probe.app` (`launched by: icon click (no url, no notification
     click within 1.5s)`). With it running, `open dist/obor-probe.app` again logs `reopen: icon click on the running app`.
   Question 6 holds when the three lines differ as listed.
9. **A re-sign keeps the row.** Quit the app, run `sh scripts/sign probe` again, `open dist/obor-probe.app`. The log
   shows `requestAuthorization: granted=1` and the `settings:` line is unchanged; no second prompt and no second row
   in System Settings > Notifications means a re-signed build keeps its row.
10. **Remove it.** `open -g -a dist/obor-probe.app 'obor-probe://quit'`; `rm -rf dist/obor-probe.app`;
    `rm -f ~/Library/Logs/obor-probe.log`. In System Settings > Notifications the "obor probe" row goes with the
    deleted app; if it stays listed, quit System Settings and open it again. Clear the delivered notifications from
    Notification Center (Clear on its group).
