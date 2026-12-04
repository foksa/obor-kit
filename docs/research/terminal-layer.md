# DD — the terminal layer (herdr, hc on herdr-app, rex)

Brief (owner 12-04): "Do we have a layer of abstraction between all terminals (multiplexers) we use? Is there more
stuff there that should be abstracted?" Read at `562308c9` (v0.50.1). Read-only. One probe: a `go test -overlay` guard
test under the probe dir (finding 1).

**Answer in short.** Yes. The port (`internal/app/port`) is real and it holds: no package outside `cmd/obor/terminal.go`
imports an adapter (tests/conformance aside), and the core reads no terminal kind, only capabilities
(`Snapshot.PaneRuns`, the `AgentStarter`/`Adopter` assertions, nil `Check`/`Note`). What leaks is **static per-terminal
data**, spread over six packages because they sit below `cmd/obor` and cannot read its `terminals` table: pane
variables (config), identity names (project), CLI guard rules (guard), usage text (setup, help), test isolation
(testkit). Those want one descriptor per terminal in a leaf package, as kinds have manifests. The one behaviour bug
the spread caused is on **herdr**, not hc/rex: the guard has CLI rules for hc, herdr-app and rex, none for `herdr`.

## Findings (ranked: wrong behaviour, then cost of a terminal, then names)

| # | Finding | Files | Likelihood | Cheapest fix | Deletes / moves |
|---|---|---|---|---|---|
| 1 | **The `herdr` CLI is not guarded.** On a herdr project (the default) any agent but the lead can run `herdr agent prompt`, `pane send-keys`, `pane close`, `agent start`, `pane rename`: the "way around dispatch and the role's write limits" that hc, herdr-app and rex are denied for. **Probe-verified**: all five pass the guard for a worker. Every agent's `obor whoami` names `herdr --skill` as its terminal's manual, and `gotchas.md` teaches `herdr agent prompt`. The SessionStart banner says "the hc/herdr-app/rex commands that drive terminals are denied". | `internal/guard/shell.go:699` (no `herdr` case), `:717-743`; `internal/guard/session.go:89-95`; `cmd/obor/config.go:120` | **Medium**: workers are told where the manual is; one `herdr pane send-keys` to answer a dialog or `herdr agent prompt` to another agent is enough. | A `herdr` rule in **allowlist** form (rex's shape: reads `pane list/get/read/layout/process-info`, `agent list/get/wait/explain`, `api schema`, `--skill`, `--help`, `integration status`; all else denied outside the lead) + one test row; banner names `herdr` too. ~25 lines, or one descriptor row after #4. | — |
| 2 | **Test isolation is herdr-only.** `testkit.Isolate` unsets `OBOR_*`/`HERDR_*` and points `HERDR_SOCKET_PATH` nowhere; `HC_TERMINAL_ID`, `HC_SESSION`, `REX_BLOCK`, `REX_SESSION` survive. `initEnv` (init's end-to-end tests) appends to `os.Environ()` and blanks only `HERDR_PANE_ID`/`OBOR_PANE`, so `obor init` there detects the caller's terminal: rex from a Rex block (fails: no `rex` on the test PATH), hc from an hc terminal (dials hc's socket by the inherited `HC_SESSION`). | `internal/testkit/testkit.go:276-293`; `cmd/obor/setup_integration_test.go:121-122`; `cmd/obor/main_test.go:84` | **Low**: obor-kit runs on herdr; only a `make check` from an hc/rex pane. Result: false failures; a real hc core reached only if its socket is at the inherited path. | `Isolate` unsets every name `project.ForeignIdentity("", k)` reports plus hc's `EnvNames`, and sets `HC_SOCKET` to a missing path as it does herdr's. ~5 lines. | the `HERDR_`-only prefix test |
| 3 | **Per-terminal tables live outside the adapters** (the brief's four, confirmed, and more): `config.TerminalKinds` + `TerminalPaneVars` + 3 constants; `project.identityNames`' four terminal rows; the guard's `hcWrites`, `rexReads`, `rexReadMethods`, `rexValueOpts` and their two parsers; `InitUsage`, `help.go:78`, `init.go:16` spelling `herdr\|hc\|rex`; `Isolate`'s prefix; `cmd/obor/terminal.go`'s row (`PaneVar`, `Manual`, `Env`, `Group`) and `callerTerminal`'s Rex rule. All are data a terminal release can change (CLI verbs, manual command, env names): the owner's rule puts them in descriptors. | `internal/config/config.go:240-262`; `internal/project/identity.go:22-31`, `pane.go:21-27`; `internal/guard/shell.go:713-805`, `session.go:87-95`; `internal/setup/oborinit.go:89`, `init.go:16`; `internal/help/help.go:78`; `cmd/obor/terminal.go:25-60,240-267` | Certain (structure) | **One descriptor per terminal** in a leaf package (shape below); every reader derives from `terminal.All`. | moves all of the left column into 3 literals; deletes `TerminalPaneVars`, `paneVarOf`, the 4 identity rows, the per-name guard switch and its 4 tables, the 3 usage spellings; #1 and #2 become data |
| 4 | **`AgentStarter` is optional in the port but every terminal implements it** (herdr, hc, rex, testkit's and launch's fakes). The optional path costs `guardedStart`, the assertion in `GuardPrompts`, the assertion and its Fail in launch; no test reaches that Fail. | `internal/app/port/terminal.go:55-90,111-122`; `internal/launch/start.go:103-106` | Certain (dead flexibility) | Put `Start` in `PaneControl`. | deletes `guardedStart`, `AgentStarter` as a separate interface, the dead Fail; ~25 lines |
| 5 | **Four port methods are the same on two or three adapters**, so a 4th terminal writes them again: `Named` (hc and rex: the live pane labelled name with an agent, from the pane list), `Notify` (hc and rex: osnotify wrapped in `NotShown`, each with a `Notifier` field), `Note` (herdr and hc: `Snapshot().Note`), `ResumeHint` (hc and rex: `""`). | `internal/hc/control.go:93-112`, `rex/control.go:272-288`; `hc/panes.go:140-155`, `rex/panes.go:338-346`, `herdr/panes.go:114-121`; `hc/setup.go:29`, `rex/setup.go:32` | Certain (structure) | Defaults where the terminal is built: a label-scan `Named` over `Panes` unless the adapter has its own (herdr's name registry); osnotify unless the adapter notifies; `Note` from the snapshot unless set; `ResumeHint` an optional interface. | deletes ~45 adapter lines; a 4th terminal implements `Panes`, the pane operations, `Start` and setup, nothing else |
| 6 | **`serveTerminal` type-asserts `hc.Panes` and compares the kind** to give serve hc's core hold. | `cmd/obor/terminal.go:96-104` | Certain (structure) | A `Serve func(port.Terminal) port.Terminal` field on the terminals row (nil: unchanged). | deletes the assertion and the kind check |
| 7 | **A plugin kind's name must be herdr's `--kind` on herdr, but nothing says or checks it.** herdr's `agent.start` gets obor's kind name as is and herdr's detection names `Pane.Agent` by its own list; hc and rex map an OSC 7501 `app` to a kind (`Caps.App`, else the kind's name). A project's plugin kind outside herdr's agent list runs on hc/rex and cannot start on herdr. | `internal/herdr/socket.go:663-670`; `internal/agents/agents.go:30,770-783`; `docs/agents/kind-protocol.md:76` | **Low** (plugin kinds of a project's own are rare; the five kit kinds are in herdr's list) | Say it in `kind-protocol.md` ("on herdr the kind's name must be one of herdr's agent kinds"); no code list (it is herdr's, release-dependent). | — |
| 8 | **Docs and skills say herdr where every terminal is meant** (user-facing, misleading on hc/rex): the lead skill "the owner is notified through herdr too" (hc/rex: the OS notification); `commands.md` "a herdr notification" ×2, "herdr unreachable", "when herdr does not answer"; `gotchas.md` "send `/clear` via `herdr agent prompt`" (the lead on hc/rex has no herdr); `kind-protocol.md` "herdr's agent detection still gives every pane its status", the hooks read "the pane's `HERDR_PANE_ID`", and a `Panes.Turn` in `internal/herdr/panes.go` that does not exist (it is `internal/activity`). | `skills/lead/SKILL.md:108`; `skills/lead/commands.md:94,98,309,320`; `templates/agents/gotchas.md:54`; `docs/agents/kind-protocol.md:243,268-273,283` | Certain (text) | "the terminal" / "the terminal's notification" / per-terminal line; kind-protocol: "the terminal's status (herdr's detection; OSC 7501 on hc and Rex)", "the terminal's pane variable", `internal/activity`. | — |
| 9 | Code names and comments (no behaviour; list below). Two mislead a reader: the `herdrun` import alias for `internal/run`, which is no herdr code, and `agents.StatusTerminal`'s "herdr's --kind" (on hc/rex `terminal` means OSC 7501). | see "Rename leftovers" | Certain (names) | Rename in one sweep task. | — |

## Proposed shape (finding 3)

A leaf package `internal/terminal` (imports nothing of obor; config, project, guard, testkit, setup, help, cmd/obor and
the adapters read it):

```go
type Descriptor struct {
	Name     string   // project.terminal
	PaneVar  string   // the variable the terminal sets in each pane (PaneOf's fallback)
	Identity []string // names saying a process runs in it; a trailing "_" is a prefix (ForeignIdentity, Isolate)
	Inherits bool     // its panes inherit the server's whole environment, so PaneVar wins over other kinds' (Rex)
	Env      []string // the variables that pick the caller's server: forwarded to a launchd serve
	Manual   string   // the command printing its CLI's manual (obor whoami)
	Group    string   // its word for a pane's group (workspace, space, session)
	CLIs     []CLI    // the commands that drive it: the guard's rules
}

type CLI struct {
	Program   string
	ValueOpts []string            // options that take the next word
	Reads     map[string][]string // command → subcommands that only read (nil: any); everything else is denied
	Calls     []string            // read methods of a generic call command (rex api call, block call)
	Object    string              // the denial's object: "terminals", "the window", "sessions, windows or blocks"
}

var All = []Descriptor{Herdr, HC, Rex} // herdr first: the default
```

The guard's two parsers (`terminalCLI`'s hc denylist and `rexCLI`'s allowlist) become one allowlist walk over
`CLIs`; hc's denylist turns into its read list (safer: a verb hc adds is denied until read, as Rex's already is). The
build stays in `cmd/obor/terminal.go`: `{Name, Build, Serve}` per terminal, the rest read from the descriptor.
`detectTerminal`'s hc-leak rules stay there (they are hc's core, not data).

## Capability matrix (what each terminal gives the port, and what the core does without it)

| Capability | herdr | hc (on herdr-app) | rex | Core when missing |
|---|---|---|---|---|
| Agent detection / status | herdr's own detection (`agent.list`, per-pane `agent_status_changed`) | OSC 7501 relayed in the terminal record, read by `progstatus` | OSC 7501 root record, counted only while its owner holds the foreground | `Agent ""`: `GuardPrompts` refuses ("runs no agent"), a start ends `NotReady` at its bound |
| Agent kind (`Pane.Agent`) | herdr's kind name = obor's kind name (implicit; #7) | `ByApp(app)`, else the `obor.kind` label obor's start set | `ByApp(app)` only (Rex keeps no kind) | as above; on rex a report whose `app` maps to no kind never counts as the started agent |
| Blocked + note | `blocked`, no note | 7501 kind/msg → `Note` | same | `Note ""` (shown only, never decided on) |
| Session id / transcript | `agent_session` (id or path) | none | none | resume reads obor's record (SessionStart hook; Codex: the rollout the agent holds open); no "adopt the terminal's session" fallback (`launch.go:801-804`), `CrossCheck` inert, transcript by session glob |
| completion_seq | not read by obor | — | — | nothing reads it on any terminal |
| Notifications | `notification.show` (`NotShown` reasons) | OS notification (osnotify) | OS notification | best effort, logged |
| Typed prompt | `agent.prompt`, refuses a blocked agent atomically | `terminal.send`, refuses a blocked program | paste via `block.event`, refuses nothing | `GuardPrompts` reads the pane first on all three; on rex the read-then-paste race is the only guard |
| Send keys | `pane/agent.send_keys` | `terminal.keys` | `rex send-key` (CLI) | — |
| Agent start | `agent.start` (herdr names the agent, `launch_pending`, `NameHeld`) | shellpane: command line typed, labels `obor.agent` + `obor.kind` | shellpane: command line typed, block label | (#4: every terminal has one) |
| `Named` | herdr's name registry (global names) | label scan | label scan | (#5) |
| Process info | the whole foreground group | the group leader only | the leader only (ancestors for the shell) | stop's leftover proofs see one process on hc/rex |
| Screen / Recent | visible vs recent output | one text | `format` without / with unwrap | Recent = Screen |
| Pane labels | `pane.rename` | `obor.agent`, `obor.project` labels | block label (Rex's default labels read as none) | — |
| Groups / tabs | workspace / tab | herdr-app space / tab (window may be closed) | session / window | `Group` word per terminal |
| Restore evidence | `Instance` = socket mtime; `PaneRuns` false (a restart loses every pane) | `PaneRuns` (shell pid); `Instance` = core id | `PaneRuns` (child pid); `instance_id` | capability-driven (`internal/app/restore.go`) |
| Events | `events.subscribe` with per-pane subscriptions; refresh on workspace change | `events.subscribe` + heartbeat | `rex events --all --json` subprocess; its end is a refresh | — |
| Version note | protocol newer than obor's | `hello` lacks a method obor sends | API revision ≠ 19 | — |
| Own check | none | the core's env holds no foreign identity | `rex` on PATH | "no check of its own" |
| ResumeHint | herdr's `resume_agents_on_restore` | `""` | `""` | — |
| Adopt hidden panes | no | yes (made while the window was closed) | no | serve skips adoption |
| Trust dialog | herdr's `agent_not_ready`; launch reads the screen | 7501 `blocked` (Claude, agy) or silent (Codex) → `NotReady` at the bound; launch reads the screen | same | launch's screen read and the kind's trust hint, same on all |
| Server env scrub | none (only init's detection handles an inherited `HC_TERMINAL_ID`) | refuses a leaked core; serve starts a down core scrubbed | `env -u` per block | — |

Open (verify, not a finding): pi on hc/rex depends on pi emitting OSC 7501; `docs/research/osc7501.md` §4 tests four
CLIs, not pi. The live tier (`TERMINAL=hc|rex KIND=pi`) is the check.

## Where the core branches on the terminal, or assumes herdr

No core package compares the project's terminal kind to make a decision, except:
- `internal/app/restore.go:115-148` `dropOtherKind`: a kind change drops the old terminal's records; no `KindFile`
  reads as herdr (the one kind before it was kept). Legitimate.
- `internal/project/pane.go:39`, `identity.go:44-55`: table lookups by kind (#3).
- `internal/guard/shell.go:699`: branches on the *program* typed (all terminals guarded on every project), missing herdr (#1).
- `cmd/obor/terminal.go`: `serveTerminal` (#6), `callerTerminal`'s Rex rule, `detectTerminal`'s hc leak rules and
  probes (herdr and hc probed, Rex never), `adopter` (capability).

herdr-only assumptions that degrade, not break, on hc/rex: terminal-session adoption and `CrossCheck` (no `Session`
there), `Pane.Transcript` (none: the session glob serves), stop's leftover proofs (one process listed), kind name =
herdr kind (#7).

## What a 4th terminal touches

**Today:** (1) the adapter package: `Panes` (3), the pane operations (12 + `Named`), `Start` (or shellpane's 4),
setup (7), optional `Check`/`Note`/`Adopter`, its contract file, fake and conformance tier; (2)
`config/config.go:243-254` constant, `TerminalKinds`, `TerminalPaneVars`; (3) `project/identity.go` rows; (4)
`cmd/obor/terminal.go` row, plus `callerTerminal`/`detectTerminal`/`serveTerminal` when its panes inherit env, it
should be probed or serve needs a hook; (5) `guard/shell.go` a CLI rule and parser, `guard/session.go` 4 banners; (6)
`setup/oborinit.go:89`, `setup/init.go:16`, `help/help.go:78`, `cmd/obor/setup.go:54`; (7) `testkit.Isolate`; (8)
`Makefile` `TERMINAL=`; (9) docs (design, setup skill, gotchas, lead commands); (10) if its agent detection has its
own kind names: a mapping no kind field holds today.

**After #3-#6:** the adapter (`Panes`, pane operations without `Named`/`Notify`/`Note`/`ResumeHint`, `Start`, setup),
one `Descriptor` literal, one `{Name, Build, Serve}` row, its conformance tier and its docs. (2), (3), (5), (6), (7)
derive.

## Rename leftovers

Misleading (fix with #8/#9): listed in #8 (skills, gotchas, kind-protocol); `herdrun "obor/internal/run"`
(`internal/checks/lane.go:16`, `cmd/obor/run.go:12`); `agents.StatusTerminal` "herdr's --kind" and
`agents.Kind.Name` "herdr's --kind" (`internal/agents/agents.go:555,30`); `agents.Delivery.Typed` "herdr
agent.prompt" (`agents.go:478`: it is the terminal's Prompt); `app/toast.go:41` logs "through hc"/"through rex" for an
OS notification.

Cosmetic (comments and field names): `identity.Registry.herdrSession` and its doc (`internal/app/identity/identity.go:40,48,53,260`;
"herdr reports" in `CrossCheck`); `launch` `src: "herdr"` (`launch.go:737,802,804`; only printed when the terminal
reported a session, i.e. on herdr, so the line is true where it shows); `port.TerminalSetup` "The herdr adapter
(herdr.Setup) implements it" (`port/terminal.go:242`, all three do); `ProcessInfo.AtShell` "false when herdr did not
say" (`:372`); `port.Started` "the session id herdr reported" (`port/launch.go:27`); `launch/restore.go:199` "panes is
herdr's pane list", `:184` herdr settle; `project/pane.go:18` "the herdr plugin's command" (no herdr plugin ships);
`guard/session.go:24-25` a `paneLabel` parameter that no longer exists; `guard/guard.go:21` "agents run in herdr
panes"; `cmd/obor/sleep.go:46`; `app/app.go:54,114,133`, `app/steps.go:133`, `app/serve.go:147,151`,
`setup/rename.go:124`; `AGENTS.md:35` runtime deps "git, herdr, jq" (hc or rex instead of herdr); `design.md` heading
"herdr integration". Keep as they are: the JSON key `workspace` (`app/wire/status.go:341`, `app/event/log.go:60`,
`web/src/lib/types.ts:132`): a wire and log contract, renaming it costs a migration for no reader.

## docs/accepted.md (terminal lines only; the full sweep was outside this brief)

- RV-151 (line 10, herdr's omitted `launch_pending`): KEEP (low, at herdr upgrades; `herdr/socket.go:1243` unchanged).
- RV-149 (line 11): KEEP; its "or the herdr plugin" is GONE (no plugin ships): restore is serve's only.
- hc uninstall leaves kept terminals (line 88): KEEP (owner 11-20); `hc/close.go` still sends no `terminal.keep false`.
- RV-299 (line 98): KEEP; "herdr's snapshot gives no transition history" holds for all three terminals.

## Design concerns

- The guard's terminal rules track three tools' CLI surfaces by hand (hc's denylist lets a new hc write verb through
  silently; Rex's allowlist does not). With descriptors, make every rule an allowlist and keep each terminal's list
  beside its manual command, so a release bump updates one literal.
- `cmd/obor/terminal.go` says "a second terminal is a case here and nothing else"; that is true for the adapter build
  and false for the data (#3). Either the descriptor lands or that comment should name the other places.
