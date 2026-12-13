# macOS names obor for what `obor serve` starts: making a child its own responsible process

Date 2026-12-13 · researcher for the lead · macOS 27.2.1, Go 1.27.1 darwin/arm64. Read-only: no `launchctl`, `tccutil` or
`sfltool` was run; no code changed. Marks: **[src]** source code read, **[Apple]** Apple staff, **[reported]** others,
**[probe]** run here, **[inferred]**.

## Answer

1. **The premise is off: Terminal, iTerm2, VS Code, CLion and Ghostty do not make a child its own responsible
   process; they are its responsible process, on purpose** (the user granted *them* Files, Camera, and so on). Qt's
   test with `launchctl procinfo` showed `responsible path = …/iTerm.app/…/iTerm2`, `…/CLion.app/…/clion`,
   `…/Visual Studio Code.app/…/Electron` for a child started from each [reported, Qt blog, "Postscript"]. I found no
   source that Ghostty or Terminal.app disclaims; a Ghostty discussion treats Ghostty as the responsible app
   [reported, ghostty-org/ghostty #12947, search snippet only]. The ones that disclaim are tools that launch *someone
   else's program*: LLDB, Chromium (an option), Qt Creator ≥ 7 (through `disclaim`).
2. **The mechanism is one private libSystem function, with `posix_spawn`**:
   `int responsibility_spawnattrs_setdisclaim(posix_spawnattr_t attrs, int disclaim)`, called on the spawn attributes
   before the spawn. The child then "breaks free from its parent process and becomes responsible for its own
   permissions" [Qt blog]. Undeclared in the SDK headers (every user declares it by hand), weak-imported,
   macOS ≥ 10.14 [src]. Apple documents nothing of it (below). It exists on this Mac [probe: `dlsym` finds it and
   `responsibility_get_pid_responsible_for_pid`].
3. **There is no public equivalent for a bare executable.** `open` / Finder / LaunchServices parent an app under
   launchd and make it its own responsible, but "only works for application bundles and not for standalone
   executables" [Qt blog]. Apple DTS: "There is no general API for managing this" [Apple, thread 731504].
4. **For obor, with `CGO_ENABLED=0`: the cheapest way is obor re-executing itself** (a hidden mode that
   `posix_spawn`s the real command with `POSIX_SPAWN_SETEXEC` + disclaim, as the `disclaim` tool does). It keeps
   `exec.Cmd`, the pid, the process group, stdio and `project.Group` as they are, needs four libSystem calls, and adds
   no binary. It applies to the commands serve starts for the project (gates, lane setup, nightly `also_run`, the
   git calls that run the project's hooks), not to `obor run` typed by a person, not to agents.
5. **Not known, and the main risk:** what macOS then *names*. Disclaiming makes the command's own binary
   (`/bin/bash`) the responsible one; App Management's text would name that (or nothing), not obor. Nobody I found
   tested App Management with a disclaimed child. It needs a live trial by the owner (below).

## 1. Facts: what "responsible" is and how a child gets it

- TCC "figures out which process is the responsible one, and uses that as basis for requesting and persisting the
  result"; "permissions are inherited by child processes": a child of iTerm2 is attributed to iTerm2; one started from
  Finder or `open` is its own [Qt blog, https://www.qt.io/blog/the-curious-case-of-the-responsible-process].
- `disclaim`'s README: "when an application launches its own child processes, those will defer to its parent process
  for any permission responsibility … the terminal application (Terminal, iTerm2, etc) is the responsible process"
  [https://github.com/torarnv/disclaim README].
- Apple DTS (Quinn): "macOS will follow the chain from child process to parent process to determine process
  responsibility … There are also situations where macOS doesn't follow the chain as you might expect" [Apple,
  thread 805245]; "Apple systems have complex machinery to track responsibility … set up by the system as it starts
  and manages processes. There is no general API for managing this"; the only API mention is read-only, Endpoint
  Security's `responsible_audit_token` [Apple, thread 731504]; "responsible process" ≠ "responsible code" (code can be
  responsible with no process, e.g. a login item) [same]. Neither thread mentions the disclaim function, calls it
  private, or mentions App Management.
- Who calls it [src]:
  - LLDB: `lldb/source/Host/macosx/objcxx/PosixSpawnResponsible.h` (looked up with `dlsym`, macOS 10.14 gate).
  - Chromium `base/process/launch_mac.cc` (tag 141.0.7390.122): declares it `extern "C"` (lines 99-100) and calls
    `responsibility_spawnattrs_setdisclaim(attr.get(), 1)` under `options.disclaim_responsibility` (lines 305-306).
  - `torarnv/disclaim` `main.cpp`: attributes with `POSIX_SPAWN_SETEXEC | SETSIGMASK | SETSIGDEF`, the disclaim call
    guarded by `__builtin_available(macOS 10.14)` and a weak-import test, then `posix_spawnp(nullptr, …)`: it replaces
    itself, so pid, process group, fds and cwd stay.
  - Firefox `process_util_mac.mm` logs a warning when the call fails (search snippet only, not read).
  - iTerm2 `NSArray+iTerm.m` carries a comment that disclaiming "requires posix_spawn, not fork+exec" (search
    snippet only; the file's URL returned 404 when fetched, so **unverified**).
- Cost named by Qt: a disclaimed child "will no longer inherit hardened runtime entitlements from" the parent
  [Qt Creator 7 change log, quoted in the blog].

## 2. What it changes for the child's TCC checks

- **Attribution moves** from the ancestor (here obor, through serve's launchd job) to the child itself. Prompts and
  stored grants for Camera, Files and folders, Full Disk Access, App Management and the rest are then keyed to the
  child. For a bundled app that is the app; for a bare executable, TCC keys by absolute path [reported, claude-code
  issue snippets]. For obor's commands the child is `/bin/bash` (`run.Execute`) or `git`, so the key would be those.
- **Grants the parent held stop applying** to it. If a user had given serve's chain access (Files in the project
  folder, say) a disclaimed `make check` loses it and meets a prompt or a silent denial. A claude-code report
  describes silent denial with `Failed to create Attribution Chain` for background children [reported, claudeissues
  59065, snippet only].
- **Entitlements are not inherited** (Qt, above).
- **App Management (`kTCCServiceSystemPolicyAppBundles`)**: nothing found on how disclaim interacts with it. The
  2026-12-13 event is the same attribution: serve → bash → test → Chrome → updater, the first signed ancestor
  being `dev.foksa.obor`. Disclaiming at bash would end the chain at bash: the updater's denial would name
  bash/Chrome's own chain, not obor **[inferred]**.
- The `responsible_for_pid` probe here (a small C program in the scratchpad calling
  `responsibility_get_pid_responsible_for_pid`) answered *itself* for every pid I asked about, including `claude` and
  `herdr` and their children, with or without disclaim. So inside this session's sandbox the call does not show
  inheritance and I could not confirm disclaim's effect; the check belongs to a trial in a normal terminal.

## 3. How obor could do it with `CGO_ENABLED=0`

What the toolchain gives [src, Go 1.27.1 and `golang.org/x/sys` v0.48.0, already in `go.mod` as indirect]:
- Go's own spawn is `fork` + `execve` through libSystem trampolines (`syscall/exec_libc2.go:86`), no `posix_spawn`,
  and `SysProcAttr` has no disclaim field.
- `x/sys/unix` has no `posix_spawn` wrapper (only the syscall-number table `zsysnum_darwin_arm64.go`).
- A plain Go file may import a libSystem symbol: `//go:cgo_import_dynamic libc_x x "/usr/lib/libSystem.B.dylib"`
  is allowed everywhere (`cmd/compile/internal/noder/noder.go:315-334`); x/sys uses it in
  `zsyscall_darwin_arm64.go:28…`, calls through `//go:linkname syscall_syscall6 syscall.syscall6`
  (`syscall_darwin_libSystem.go:20-24`) and a `.s` file with `JMP libc_x(SB)` trampolines. The same pattern reaches
  the private `responsibility_spawnattrs_setdisclaim`: it is a libSystem export (found by `dlsym` here).

| Option | What it takes | Verdict |
|---|---|---|
| **A. obor re-executes itself** as the helper: `exec.Cmd` runs `obor <hidden verb> -- bash -c …` unchanged (Group, cwd, env, stdio, timeouts stay); the verb does `posix_spawnattr_init`, `setflags(SETEXEC\|SETSIGMASK\|SETSIGDEF)`, `responsibility_spawnattrs_setdisclaim(&attr,1)`, `posix_spawn` (what `disclaim` does) | one small package: 4-5 trampolines (init, setflags, setdisclaim, posix_spawn, sigmask set/def) in a `_darwin_arm64.s`/`_amd64.s` pair, plain Go for the rest; the binary is already signed `dev.foksa.obor` | **recommended**; the weak import must fail soft (symbol missing → plain exec, one log line) |
| B. in-process spawn replacing `exec.Cmd` | also file actions (dup2 per stdio fd, `addchdir_np`), `POSIX_SPAWN_SETPGROUP`, an `os.Process` by hand, the cancel/kill code of `project.Group` rewritten | more trampolines and a second spawn path to keep equal to `exec.Cmd` |
| C. a small C helper like `macos/main.c` | `cc` at signing, a second signed/notarized artifact (or a committed one, as `macos/obor.app`), installer and shim step | works, but adds a release artifact for 40 lines `disclaim` already is |
| D. `purego` or another dlsym library | a dependency | outside AGENTS.md's policy (specs and databases only) |
| E. a public route | `open` for `.app` bundles only; a launchd job per command (launchd was off-limits here, and heavy) | no use for `bash -c` |

Two things the re-exec shows in A and not in B: the helper's own pid is the command's pid, so `Setpgid`,
`cmd.Cancel`'s `kill(-pgid)` and `Wait` need no change; and when the helper dies before the exec the command simply
fails with 127 as a missing program does.

## 4. Where `obor serve` starts commands, and where it would apply

One choke point for configured commands, one for git.

| Start | Where | Apply? |
|---|---|---|
| Gates (merge slot, lane tests, nightly checks), nightly `also_run`, `check_milestone` | `run.Execute` (`internal/run/run.go:243-252`, `bash -c`, `project.Group`), called by `internal/checks/runner.go:137` (`execCommand`, also for `nightly.go`'s `s.run(name)`, line ~145) | **yes** |
| `lane_setup`, `lanes.ready` | `run.Execute` from `internal/checks/lane.go:512` (`runIn`) and `internal/setup/lane.go:70,169` | **yes** |
| The project's git hooks (`githooks/chain/*` run the project's own pre-commit, post-checkout, …) when serve runs git | `project.GitCtx` (`internal/project/project.go:183`), `checks.go:147`, `checks/lane.go:447`, `project/worktree.go:30`, `setup/git.go:42` | **yes**, at the same helper: the hook is a descendant of serve's git; a hook running a browser or an installer would be named obor too |
| `obor run <name>` typed by a person or an agent | `internal/run/run.go:145` → `Execute` | **no**: the terminal or the agent's host *should* stay responsible; the helper must be opt-in per call site (`Execute` has no "from serve" input today) |
| Agents | serve does not exec an agent CLI; panes are made through `herdr`, `hc`, `herdr-app`, `rex` (`internal/herdr/setup.go:434`, `internal/hc/env.go:137`, `internal/rex/client.go:130`, `internal/herdrapp/client.go:101`) | **no**: those CLIs ask their own server, which owns the pane's process tree. The agent's own hooks (`hooks/hooks.json`) run in the agent's tree, not serve's |
| Kind probes: `claude --version`, `agy models`, `pi --list-models`, codex efforts, `plugin/calls.go:72` | `internal/launch/versions.go:60`, `kinds/*/kind/*.go`, `agents/efforts.go:82`, `agents/plugin/calls.go:72` | no: obor's own known tools, fast, no side effects |
| `launchctl`, `lsof`, `ps`, `osascript`, `open <url>` | `service.go:735`, `gitlock.go:174`, `launch.go:457`, `osnotify.go:60`, `cmd/obor/webopen.go:139` | no: obor's own actions; the notification being obor's is wanted |
| `obor` re-exec for scheduled restarts | `internal/launch/self.go:77` (`Setsid`) | no: it is obor |

Serve's own path to a gate or hook is therefore two functions: `run.Execute` (add a "disclaim" parameter, passed by the
serve-side callers) and the git runner (`GitCtx` and its three siblings).

## 5. What is not known, and how to find out

1. **What macOS names after a disclaim** (the point of the work). Trial: owner, in a normal terminal, with a
   throwaway project: a disclaimed child that calls something App-Management-gated (copy over an app bundle) and
   one that does not; look at the notification and System Settings › Privacy & Security › App Management. The probe in
   §2 would also read right there.
2. **Whether a stale-looking prompt appears** for `/bin/bash` / `git` for Files and folders in the project (a signed
   platform binary path-keyed): the same trial, on a project under `~/Documents`.
3. **Weak-import behavior on macOS 27**: the symbol is present here [probe]; whether it stays is not promised by
   Apple (private). The fail-soft in A covers a missing symbol; a symbol that stops working would show as the
   notification returning, with the unit tests unable to see it.
4. Not read, only snippets: Firefox `process_util_mac.mm`, iTerm2's `NSArray+iTerm.m`, ghostty-org/ghostty #12947 and
   the claude-code issues (59065, 36832, 94878).

## Flag

The 2026-12-13 trigger (the nightly's web test starting `/Applications/Google Chrome.app`) is already gone: T-2152
(`6a9c609ae`) runs Playwright's own Chromium. The class stays: any project command can start any app, and the
disclaim route has a real cost (grants of the parent stop applying, entitlements are not inherited, one private
symbol), so the owner may prefer to leave serve responsible and only tell users that gates run under obor's name.

## 6. Second shape: attribute serve's commands to the terminal app (lead's addendum)

Two ways to get there; neither is better than disclaiming for gates and the nightly.

1. **Run the command in a pane** (`herdr pane run <pane> <command>`, then `pane wait-output --match`): the command is
   then a descendant of the terminal app's process tree and macOS blames the terminal, as seen 12-12 19:12
   (`so.pen.herdr-gpui`). The contract is verified for text+Enter and a marker match
   (`docs/research/agent-cli-and-herdr-capabilities.md:598`: `pane run MARK_$((6*7))` + `wait-output --match MARK_42`).
   What it lacks, for `run.Execute`'s job: no exit code, no stdout/stderr (a wrapper must print `MARK_$?` and write the
   output to a file); no timeout or process-group kill (only `send-keys ctrl+c`); one foreground command per pane,
   typed among whatever the pane's shell and the owner are doing (`agent_pane_busy` exists); the screen is the
   channel. It also needs the terminal up: serve is a launchd agent and the nightly ran at 02:14, with no one at the
   window. And it is not the app by itself: a `herdr server` started from a shell or launchd is a bare binary that is
   its own responsible (here `herdr` pid 1184 reports itself [probe, inconclusive as in §2]); only a server started by
   the app is blamed as the app. **[inferred from the 12-12 sighting; not tested]**
2. **Set another process as the child's responsible one**: the only private calls I found are the disclaim setter and
   the read-only `responsibility_get_pid_responsible_for_pid`; no setter that names a chosen pid, public or private
   **[not found, not proven absent]**. Apple: "no general API for managing this" (thread 731504).

Weighed against disclaiming:

| | Terminal app (pane run) | Disclaim (the child is its own) |
|---|---|---|
| Who macOS names | the terminal app, which the user did not run at 02:14 and has not granted App Management | the command's own binary (`/bin/bash`, `git`): unknown how App Management words it (§5.1) |
| Grants that apply | the terminal's (Files, FDA), which the owner chose to give it | none inherited: prompts or silent denial per child |
| Gate/nightly result | scraped from a screen; exit code by wrapper | `exec.Cmd` as today |
| Needs | a running terminal, a free pane, per-pane serialization | nothing but one private symbol |
| Failure mode | blame moves to another app; headless runs break | the naming is unproven |

**Recommendation: disclaim (option A, §3), after the §5.1 owner trial.** Attributing to the terminal trades one
misleading name for another, drops the exit code and process-group handling `run.Execute` relies on, and makes
unattended runs depend on a GUI. It stays right for what is *meant* to be a terminal's: an agent and `obor run` typed by a
person, which already are. If the trial shows the disclaimed name is no better, the fallback is not the pane but
leaving serve responsible and putting the cause out of reach of the gates (the T-2152 route).

## Sources

- https://www.qt.io/blog/the-curious-case-of-the-responsible-process (Tor Arne Vestbø; function, `procinfo` outputs,
  postscript on iTerm2/CLion/VS Code, `open` limit, Qt Creator 7 entitlements note)
- https://github.com/torarnv/disclaim (README, `main.cpp`)
- https://chromium.googlesource.com/chromium/src/+/141.0.7390.122/base/process/launch_mac.cc
- https://lldb.llvm.org/cpp_reference/PosixSpawnResponsible_8h_source.html
- https://developer.apple.com/forums/thread/731504 and /805245 (Apple DTS)
- Local: Go 1.27.1 `src/syscall/exec_libc2.go`, `src/cmd/compile/internal/noder/noder.go`; `golang.org/x/sys@v0.48.0/unix`
  (`zsyscall_darwin_arm64.go`, `syscall_darwin_libSystem.go`, `zsysnum_darwin_arm64.go`)
- Probe sources and outputs: `/private/tmp/claude-501/s/685594572142/scratchpad/{p,q,r}.c` (scratch, not kept)
