# Windows backlog

Windows-only work left out of the Linux port (owner 2026-12-13: what changes, changes for both platforms where it
can; Windows-only work may wait, but each item is recorded here). A row is added in the same diff that defers it.
Details and first proofs per item: `docs/research/platform-plan-astra.md` ("Windows ledger") and
`docs/research/platform-inventory.md` (inventory numbers). Plan: `docs/plan/platform.md`.

| Item | Seam it needs | First proof |
|---|---|---|
| Install: `obor.exe`, no `bin/obor` bash shim, `install.ps1`, Authenticode | hooks and plugins call `obor.exe` directly | install, upgrade, rollback, git hooks with no Unix shell |
| IPC: named pipes or loopback TCP + token, in Go and in `opencode/obor.js`, `pi/obor.js` | `internal/ipc` (Listen, Dial, Probe, error classes) | serve clients and both JS inboxes, lost replies |
| Locks: `LockFileEx`, no unlink while open | `internal/project/lock_{unix,windows}.go` | one listener, one writer across crash and update |
| Process control: Job Objects, console signals, no `execve` | `internal/sysproc`, `internal/selfexec` exec split | orphan cleanup; nothing unrelated killed |
| Paths: profile roots, drives, UNC, `PATHEXT`, `.exe`, junctions, SQLite URIs, guard's `/` (`otherProject` loops on `C:\`) | path helpers in the packages that own them | guarded writes and link refusals on plain NTFS |
| Shell: PowerShell/cmd guard or enforced Git Bash | shell `Dialect` (`internal/project/shell.go`, `internal/run`, `internal/guard`) | the guard's command, file and kill rules hold |
| Terminal: a Windows mux or ConPTY host; `AtShell` evidence | `port.Terminal`, `ProcessInfo` | the terminal contract and an agent lifecycle |
| Service: Task Scheduler or manual mode | `internal/service` backend | clean restart, last-project removal |
| Notifications: toast with AUMID and a Start-menu shortcut | `internal/osnotify` backend | cold click opens the target, cgo off |
| Agent CLIs: plugin paths, Codex rollouts, JS inboxes, agy URIs, MCP registrations | the kinds | live conformance per kind |
