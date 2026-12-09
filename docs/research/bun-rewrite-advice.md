# Should obor be rewritten in Bun (TypeScript)?

Advisor answer (ob-fable), 2026-12-09, at staging `570a77832` (v0.52.0). Question from the owner through the lead: a
JS/TS runtime would make obor easier to extend with plugins and mods, and most agent CLIs are on that stack for a
reason; should obor move to Bun?

Sources: `docs/design.md`, `AGENTS.md`, `docs/decisions.md`, `BACKLOG.md`, `docs/observations.md`,
`docs/research/agent-kinds-advice.md`, `docs/research/cleanup-verdict.md`, `docs/plan/architecture-target.md` §2 and
§8, `docs/research/architecture-advice-fable.md` §4, `docs/agents/kind-protocol.md`, `docs/agents/integrations.md`,
the configs of the nine projects that have one, obor-kit's event store (read-only), and probes run today with Bun
1.3.14 in a scratch directory (section 5). **Fact** = read or measured today. **Opinion** = mine, marked.

Extended the same day with section 7, on the owner's follow-up "106k loc is quite a lot". It counts with the owner's
12-09 decision: the agent kinds (pi included) and `obor drive`/`land`/`tell-lead` stay, so the cleanup list's B4 and
B6 are in no shrink figure here.

## Recommendation

**Stay on Go (option d). Do not rewrite, and do not build a TypeScript plugin layer now.** Decide the plugin question
by naming the first plugin, not by choosing a runtime.

1. **The extension points a rewrite is meant to buy mostly exist, and nobody has used them.** A kind can already be
   an executable in any language, a Bun script included (`docs/agents/kind-protocol.md:4-5, 69-72`). An integration
   can already be a script on the event feed with role verbs (`docs/agents/integrations.md`). Zero third-party kinds
   and zero integrations exist in nine configs. What the projects do use is config: custom roles, commands, lane
   setup, deny rules (section 1).
2. **Nothing an adopter asked for in six weeks was plugin-shaped.** 63 lines from four projects' leads: upgrade
   acknowledgements, core bugs, one workflow review, one feature proposal the owner parked as feature creep. The one
   item a plugin could have served (a screenshot step at merge) the project built itself as a script and a config
   command (section 1.3).
3. **"Needs an obor release" is cheap here.** 73 release commits since 10-30, about two a day. A plugin API trades
   that for a compatibility promise, and the standing owner rule is the opposite: compatibility only for obor-kit and
   axis-alies (`docs/decisions.md:241`).
4. **A rewrite is about three months of the whole swarm with features frozen** (106k production and 147k test lines
   of Go, 2,565 tests), and what it buys is one thing the current design cannot give: plugins loaded *inside* serve.
   The probes say Bun can do the job (section 5); they also say hooks get 2 to 8 times slower, binaries 3 to 5 times
   larger and each `obor mcp` process 2 to 4 times heavier.
5. **The premise holds for agent CLIs and not for an orchestrator** (section 4). Of the five CLIs obor drives, three
   are TypeScript, one is Rust (rewritten *from* TypeScript) and one is Go; the three terminals are Rust and Go. obor
   is itself a Claude Code plugin and contains no TypeScript for it: Claude Code's own plugin system is markdown, hook
   commands and an MCP server, all out of process.
6. **A rewrite would not make obor small** (section 7). 84k of the 106k lines are in the binary; the rest is test
   support. The size is breadth: five agent CLIs, three terminals, the web console, each verified live. A port of
   the same design saves perhaps 10 to 15% of the shipped lines and none of the 147k test lines. The known
   accidental code is under 1% of the tree.

**What to do instead, in order** (none of it now; each waits for its first user):

| # | Step | When | Size |
|---|---|---|---|
| 1 | Record "Go stays" with the triggers of section 6 in `docs/decisions.md` | now | lead, by hand |
| 2 | The owner names the first mod he wants (a phone push on needs-you, a ticket sync, a new kind). It is written in TypeScript as a Bun script against today's points. What it cannot do is the spec of the next extension point | when the owner has one | one task |
| 3 | **Event commands**: `on.<step>` in config names a `commands.<name>` that serve runs with the record as JSON on stdin (a rule-tier action; the script is idempotent by `seq`). My pick for the first new point: the parked phone push (`BACKLOG.md:142`) and owner notifications (`BACKLOG.md:134`) both fit it | when step 2 shows a script has to poll the feed | S to M |
| 4 | A TypeScript reference kind (a script) and the protocol's request and reply types, run by the static conformance row that already runs one kind as an external command (`docs/decisions.md:211`) | when a kind outside the kit is wanted | S |

This is the third time the language question is answered (11-05: `docs/decisions.md:346`; 11-08:
`docs/decisions.md:268`, measured in `docs/plan/architecture-target.md:412-448`). What changed since: the tree doubled
(54k → 106k production lines), the out-of-process plugin points were built and found no user, and the owner then
linked the kit's kinds back into the binary to stop shipping extra files (`docs/decisions.md:211`).

## 1. What "plugins and mods" would mean for obor's users

obor's users are the owner and the leads (agents) of his projects: obor-kit, axis-alies, city-defender,
multiply-game, tunnel-game (`~/.obor/projects.json`), plus four older checkouts with a config.

### 1.1 What they could extend, and what serves it today

| To extend | Today's point | Needs a release? | Used by |
|---|---|---|---|
| **An agent kind** | The kind protocol: `agents.kinds.<name>.plugin` names an executable, any language, one JSON request on stdin and one reply on stdout per call (`docs/agents/kind-protocol.md:69-105`). The five kit kinds speak the same protocol in process | No, unless the kind needs a call the protocol lacks (agy needed three: `agent-kinds-advice.md` §2) | Kit kinds only. No config names a third-party kind (the three `"plugin": "obor-kind-opencode"` lines in older configs name the kit's own) |
| **A terminal adapter** | None. herdr, hc and Rex are compiled in (10.2k lines) | Yes | Three adapters, all written here. cmux is parked for cmux's gaps, not obor's (`BACKLOG.md:135-139`) |
| **A merge or gate step** | Config: `merge.check`, `compile`, `after`, `by_path` rules, `nightly.also_run`, each a `commands.<name>` (`docs/design.md:132-141`) | No | All five projects. axis-alies's nightly is already TypeScript run by Bun (`bun scripts/nightlyStep.ts …`) |
| **A role** | Config and a markdown file: `agents.roles.<name>` with a model, a write list, args; `docs/agents/<name>.md` | No | Four of five projects: designer, buddy, triage, code_research, researcher |
| **A hook rule** | Config: `rules.deny_commands` (regex, message), `protected_files`, `may_push`. A project's own CLI hooks also run beside obor's | Beyond a regex: yes | `deny_commands`: obor-kit only. `protected_files`: three projects |
| **A command** | `commands.<name>` → `obor run <name>`; a project's own MCP servers and skills reach its agents | A new serve verb: yes | `commands`: obor-kit only |
| **An integration** (tracker, bot) | A custom role with `verbs`, `obor events --follow --json` with a cursor, a spec's `Ref:` line (`docs/agents/integrations.md`) | No | Nobody (`cleanup-verdict.md:191`, B9: "no user"); `obor events` is read by agents, 45 runs |
| **A web panel** | None. The page is Svelte built into the binary. A separate page can read `/api/v1` | Yes | Nobody asked. The owner removes UI on sight (`docs/observations.md:20-21`) |

So three of the eight need a release today: a terminal adapter, a web panel, and a hook rule or serve verb that
config cannot express.

### 1.2 Would a TypeScript runtime serve those three?

- **Terminal adapter.** The work in hc and Rex was probing each terminal's undocumented behaviour
  (`docs/research/hc-probes.md`, `rex-probes.md`), and the port is a stream plus about thirty calls. A plugin API for
  it is larger than an adapter. The only author in sight is this swarm. No.
- **Web panel.** The page is already TypeScript. Loading a project's panel is a feature of the page (an extra module
  served from the project), independent of the server's language. Not asked for.
- **Hook rule or verb beyond config.** This is the real candidate. It can be served out of process (a rule that runs
  a command; step 3 above) at 10 to 20 ms per call. It needs in-process code only if the rule must decide inside
  serve's loop, and no such request exists.

### 1.3 What adopters asked for

Fact (obor-kit's store, `message` records from other projects, 10-28 to 12-09): 63 lines, 53 from axis-alies. By kind:

- Upgrade acknowledgements and config edits: more than half.
- Core bug reports: a stuck review state, the nightly's due rule, merge subjects, pane labels at dispatch, a
  submit that staged an ignored path. All in serve's state machine or launch: fixes, not extensions.
- One workflow review (city-defender, 11-27, seven items): a report command, pane reads under Rex, a default line in
  the worker brief, the idle acknowledgement, lane display, small CLI messages, and "the lead cannot see the game".
  The first six are core behaviour. The seventh the project built itself (a Playwright shots script as a task).
- One feature proposal (axis-alies, 11-10: `obor run <name> --after`): parked by the owner as feature creep
  (`BACKLOG.md:72`).

Opinion: the pattern is that obor's users want the core to behave differently, and get that in a day. Nobody has
wanted to add behaviour beside the core. A plugin system serves the second need.

### 1.4 The owner's own record on extension points

- "A setting an agent CLI's release or the owner may change lives in config, never in code"
  (`docs/design.md:173`): the chosen extension mechanism is data.
- Out-of-process kind binaries were built (11-08, `docs/decisions.md:264`) and two weeks later linked back in, "no
  `obor-kind-*` release assets" (`docs/decisions.md:211`).
- Integration verbs sit on the cleanup list with "no user" (`BACKLOG.md:35-36`).
- 11-08, the owner's concern "Go may make plugins harder" was answered "out-of-process plugins are
  language-neutral; the language is judged after the boundary is designed" (`docs/decisions.md:270`). The boundary
  was designed and built. It has had no outside caller, so it has not yet been judged by use.

## 2. Options

| Option | Cost | Risk | Buys |
|---|---|---|---|
| **(a) Full rewrite in Bun** | About three months of the whole swarm, features frozen (section 3.4). A second toolchain for the gate (type check, lint, dead code, affected tests). npm dependencies in a tool with merge authority | High: the behaviour lives in 147k test lines; serve's concurrency model changes; the guard's shell parser has no equal in TypeScript; five live CLIs and three terminals to re-verify | In-process TypeScript plugins. One language across server, page and the two JS transports. Union types for the state machine. `bun:sqlite` and the reference MCP SDK built in |
| **(b1) Go core, out-of-process plugins** (a command per call, or JSON-RPC on stdio) | Mostly built. Each new point is 100 to 300 lines of Go (step 3) | Low. A plugin cannot block or corrupt serve; a timeout and a process group bound it (`AGENTS.md:37`) | Plugins in any language, TypeScript on Bun included, at 10 to 20 ms per call |
| **(b2) Go core, embedded JS** (goja, or QuickJS through a cgo-free build) | Two new dependencies (the engine, and a type stripper for TypeScript); a host API to design, document and keep | Medium: the API is a permanent surface; no Node or Bun APIs inside it, so plugin authors get a dialect | Sandboxed in-process hooks: a plugin does only what the host exposes |
| **(c) Move parts to TypeScript** | Per part: hooks, kinds or `obor web` in Bun means shipping Bun or a 63 MB binary per part | Medium: two runtimes in shipped code, against `AGENTS.md:35-36` | Little. The page is TypeScript already; the OpenCode and pi transports are JS because they run inside those CLIs |
| **(d) Stay as is** | None | The owner's wish for mods stays untested until a mod is named | Time for the product |

**I recommend (d) now and (b1) as the way to grow**, one point at a time, each with a named first user.

Why not the others:

- **(a)** buys in-process plugins and nothing else that a user would notice. Section 1 finds no request that needs
  them. The other gains (one language, union types) are real and are developer comfort; they do not pay for three
  months.
- **(b2)** is the only way to get *sandboxed* in-process plugins, which Bun cannot give (section 5: a loaded module
  has the host's whole authority). It is the right answer to a need that has not appeared: a decision a plugin must
  make synchronously, many times a second, inside serve. Plugin calls in an orchestrator happen at an agent start, a
  merge, a needs-you: seconds apart.
- **(c)**: moving hooks to Bun makes every tool call of every agent slower for no new ability. Moving kinds undoes
  the 11-22 decision. Moving `obor web` (4.4k lines) would share types with the page; generating the page's types from
  the Go structs gets the same for a fraction (flagged under Concerns).

## 3. If the owner decides to rewrite anyway

### 3.1 Size

Fact (today): 106,218 production and 147,330 test lines of Go, 2,565 test functions, 31 `internal/` packages.
`internal/app` alone is 26.8k production and 54.1k test lines. `web/` is 18.8k lines of TypeScript and Svelte and
stays. JS already in the kit: `opencode/obor.js` (889 lines) and `pi/obor.js` (857).

### 3.2 What ports line by line and what needs a new design

| Part | Port | Why |
|---|---|---|
| Config, spec, roles, view, help, the five kinds (5.3k), most of setup, CLI verbs, wire types | Mechanical | String and data logic; the kinds are "pure functions over strings and bytes" |
| herdr, hc and Rex clients (10.2k) | Mostly mechanical | JSON over unix sockets and streams (a unix socket server and client ran in the probe). Must be re-proven live on each terminal |
| launchd service, self-update, the per-version shim | Mechanical | Text and `launchctl`. The binary each version keeps is 63 to 100 MB in place of 20 |
| MCP server | Mechanical, simpler | The TypeScript SDK is the reference one. But one `obor mcp` runs per agent session (section 5: memory) |
| Web server, the embedded page, the terminal stream | Mechanical | Bun serves HTTP and WebSockets natively and embeds files |
| **Serve's loop** (`internal/app`) | **Redesign** | Goroutines, 35 mutex sites and `context` deadlines become one event loop. Every `await` is a point where another request can run, so each guarantee stated as "under serve's lock" has to be proven again. Kernel steps (intent, result, replay) depend on that order |
| **The app rig tests** (54k lines) | **Redesign** | They run in `testing/synctest` bubbles (`AGENTS.md:73-75`): virtual time plus "every goroutine is blocked". Bun's fake timers passed a basic probe, but draining promises deterministically is a different rig |
| **The guard** (3.4k; `internal/guard/shell.go` is 1,614) | **Redesign, risky** | It parses commands with `mvdan.cc/sh`. TypeScript has no parser of that quality natively; the choices are that same parser compiled to WASM (a WASM start in every hook), another grammar, or a new parser. Any of them can change a verdict of the safety layer |
| **Hooks within budget** | **Redesign** | A hook that loads the whole bundle measured 82 ms (38 ms with bytecode) against Go's 10 ms. The hook path needs its own small entry or its own binary |
| **Event store and folds** | Mechanical logic, new hazards | `bun:sqlite` reads the same files. Its API is synchronous (a long fold blocks the web streams) and it sets no busy timeout (the probe hit `SQLITE_BUSY` with two openers) |
| **Processes** | Small redesign | Process groups and spawn timeouts work (probe). `flock` (2 sites) needs FFI or another lock. Serve's in-place re-exec (`internal/selfexec`) needs `process.execve`, present in 1.3.14 and not exercised |
| **The gate's own tools** | Rebuild | `gofmt`, `vet`, `deadcode`, the layer rule (`boundary_test.go`), `check-affected` by package graph, the test budget, `govulncheck`: each needs a TypeScript equivalent before the first ported package can merge |
| **Conformance probes** (15.9k) | Mechanical, then live | "Stubs do not catch a real CLI's behaviour" (`AGENTS.md:108-110`): five kinds on three terminals, re-run for real |

### 3.3 A migration path that keeps every feature working

The process boundaries obor already has are the seams. Two contracts are frozen for the duration: the wire protocol
between the CLI and serve (`internal/app/wire`) and the store's record shapes.

1. **Tooling first**: the TypeScript gate (type check, lint, dead code, affected tests, budget) and the fake-time rig.
2. **Leaves**: config, spec, roles, view, store, kinds, with their tests. The shim (`bin/obor`) picks the binary per
   verb; two binaries ship.
3. **Edge processes**, each a separate process today: `obor web`, `obor mcp`, the read-only CLI verbs.
4. **Hooks and the guard**, behind a differential test: both guards judge every recorded command of the five
   projects' transcripts and must agree.
5. **Serve last**, behind a replay test: the TypeScript folds read the five projects' real event logs and must
   produce the same `lanes` and `specs` projections as Go's. Then a week of shadow runs (it folds and decides, Go
   acts, differences are logged) before the switch.
6. **Each moved verb deletes its Go body in the same task** (change rule 2, `docs/design.md:43-44`). The bash to Go
   port was stopped once for running double (`docs/decisions.md:517`).

Opinion: steps 4 and 5 are what make it safe, and they exist only because obor keeps an event log. They are also
most of the calendar time.

### 3.4 How long with our lanes

Fact: the swarm merged 123 to 378 tasks a week in the last six weeks (git subjects `Merge T-`), on four lanes, with
Fable and Opus sharing one 5 h limit (`docs/observations.md:44`).

Opinion, by phase: tooling and rig 1 week; leaves 2; `internal/app` with its tests 3 to 4; terminals, launch, setup,
checks 2; guard, hooks, CLI, web, MCP, service, release 1 to 2; live conformance, the five projects' upgrade and
settling 2 to 3. **11 to 14 weeks, 8 if everything ports cleanly.** The one earlier data point argues against
planning on "cleanly": the bash to Go rewrite aimed at 12k lines (`docs/decisions.md:512`) and the tree is 106k.
During those weeks obor is rewritten by the tool being rewritten, and serve restarts on each of its own merges
(`docs/observations.md:36-38`).

## 4. Is the premise right?

**Why agent CLIs are TypeScript** (opinion, from their public history and what is on this machine):

| Reason | Applies to obor? |
|---|---|
| A rich interactive terminal UI (Ink and React in Claude Code, OpenCode's TUI) | No. obor has no TUI; its UI is the web page, already TypeScript, and the terminals |
| LLM provider SDKs and streaming, most complete in TypeScript | No. obor makes no model calls |
| npm distribution and a large user base writing extensions | No. One owner, five projects, releases through GitHub and the shim |
| In-process extensions that need rich session state on every token or tool call | No. obor's calls to an extension are at agent start, merge, needs-you |
| The agent extends its own tool (pi's stated idea) | Partly. A lead could write a mod. But a lead today asks the owner before it edits `.obor/config.json`; a mod running inside serve has more authority than that file |

**What the tools on this machine show** (fact, from each binary today):

| Tool | Built with | How obor extends it |
|---|---|---|
| Claude Code 2.1.340 | TypeScript on Bun | A plugin: manifest, markdown skills, hook **commands**, an MCP server (`docs/design.md:59-71`). No TypeScript |
| OpenCode 2.2.0 | TypeScript on Bun | An in-process JS plugin (`opencode/obor.js`), because it has no command hooks |
| pi 1.7.0 | TypeScript on Node | An in-process extension (`pi/obor.js`), same reason |
| Codex 0.174.0 | Rust | `-c` options and MCP. No in-process API |
| agy 1.5.27 | Go | `.agents/hooks.json` commands and `.agents/mcp_config.json` |
| herdr, hc | Rust | Their socket APIs |
| Rex | Go | Its CLI and stream |

- **Codex left TypeScript.** OpenAI rewrote it in Rust in 2025 and gave as reasons an install with no Node, native
  sandboxing, lower memory, and a wire protocol so that others extend it in any language. That is option (b1).
- **The two in-process APIs obor uses are its most fragile ties.** `pi/verified-version` exists because "a pi update
  may move a hook's event or a path rule" (`docs/agents/kind-protocol.md:36-37`); OpenCode's inbox has no
  acknowledgement (`BACKLOG.md:128`). An in-process API is the largest compatibility surface a host can offer. As a
  host, obor would be taking that on for its plugin authors.
- **The daemons are native.** obor serve is closer to herdr than to Claude Code: a long-running process with a
  durable store, a crash and replay contract, and a guard on every tool call.

Opinion: the owner's instinct is right about one thing. pi and OpenCode show how much an in-process API lets an
outsider do; obor's own inbox inside pi is such an extension. It is right for a tool with many users who are not its
maintainers. obor's maintainer and its user are the same person, with a release twice a day.

## 5. Probes (today, Bun 1.3.14, arm64 macOS, load average 6 to 7, medians of 30 runs)

| Measure | Go (obor v0.52.0) | Bun |
|---|---:|---:|
| `hook pre-tool-use` in the project, the full guard path (a denied `git push`) | 10.4 ms | — |
| The same through `bash bin/obor`, as `hooks/hooks.json` runs it | 30.1 ms | — |
| A hook-shaped program (stdin JSON, a config read, one read-only SQLite row, a regex), compiled | — | 19.5 ms |
| The same carrying a synthetic 74k-line bundle (5 MB of JS) | — | 81.8 ms; 38.4 ms with `--bytecode` |
| Runtime floor (`sh -c true` 3.4 ms) | — | `bun -e 0` 10.1 ms; `node -e 0` 25.9 ms |
| Binary, darwin-arm64 | 20.6 MB, static | 63.4 MB; 68 MB with the bundle; 100 MB with bytecode |
| Binary, linux-x64 (cross-compiled in 1 to 2 s) | static | 90 MB, dynamically linked (glibc); musl is a separate target |
| Idle memory | `obor mcp` 6 to 15 MB each (6 running); `obor serve` 28 to 107 MB (5 running) | 27 MB with SQLite open and a unix socket; 54 MB holding a 50k-record fold |

Also fact:

- `bun build --compile` with `bun:sqlite` works with no extra file; the binary is ad-hoc signed like Go's.
- **A compiled binary loads a `.ts` plugin from disk at run time in 8 ms**, and that module can read any file and
  call `process.exit`: in-process plugins in Bun are possible and unsandboxed.
- A compiled binary autoloads the current directory's `.env` and `bunfig.toml` unless built with
  `--no-compile-autoload-dotenv --no-compile-autoload-bunfig` (`bun build --help`). obor runs inside other projects'
  checkouts, two of which use Bun: a missed flag puts a project's `.env` into serve's environment.
- Process groups (`detached` and a kill of the negative pid), spawn timeouts and fake timers in `bun test` passed a
  basic case each. obor opens no PTY (the terminals own them), so Bun's PTY support does not matter.
- `--version` of the agent CLIs: Claude Code 15 ms, Codex 15, OpenCode 43, agy 69, pi 141; herdr 5.

Reading: Bun is fit for the job. Every hook budget holds (the bound is 200 ms, `docs/design.md:20`). The costs are
size, memory per process, and a hook time that grows with the bundle unless the hook is split out.

## 6. What would change this answer

- A person outside the owner's projects wants to write an extension, and a script on today's points cannot do it.
- Three requests in a quarter that need a decision *inside* serve (a custom step of the merge flow, a custom state),
  where a command per call is the wrong grain. Then compare (b2) with (a) again.
- obor grows its own agent loop or TUI (it makes model calls, renders a rich terminal UI). Then the CLIs' reasons
  apply.
- The web app becomes the product and its server logic is rewritten on both sides. Then move `obor web` alone: it is
  already a separate process on serve's wire.

## 7. The size: what is essential, what a rewrite shrinks, what shrinks it in Go

### 7.1 What the 106k lines are

Fact (today; `go list -deps ./cmd/obor` for what the binary links):

| Part | Lines |
|---|---:|
| **Linked into `dist/obor`** (46 packages) | **84.4k** |
| Test support in files not named `_test.go`: the conformance harness 14.9k, `internal/testkit` 2.7k, the terminal fakes 3.0k (`herdrtest`, `hctest`, `herdrapptest`), the budget and affected tools 1.1k | 21.8k |
| Tests (`_test.go`), 2,565 test functions | 147.3k |

Of the non-test lines under `internal/`, `cmd/` and `kinds/`, 76% are code, 17% comments and 7% blank. So the binary
is about **64k lines of code**.

The 84.4k by job:

| Job | Lines | What drives it |
|---|---:|---|
| Serve core: `internal/app` with its event log, port, wire, outbox and review packages; store, view, spec, roles | 32.2k | the merge loop with crash and replay, reviews, lines and briefs, the idle and stop rules, the web's control |
| Agents: five kinds 5.3k, the bridge 2.9k, launch 4.2k | 12.4k | five agent CLIs |
| Setup, config, project | 10.6k | the per-CLI trim of the user's settings (`docs/design.md:184-263`), validate, panes |
| Terminals: herdr 2.8k, hc 2.2k, Rex 2.5k, the hc layout 0.6k, the shared part 0.2k | 8.4k | three terminals |
| CLI (`cmd/obor`) | 6.4k | one file or so per verb |
| Checks: merge, gate, nightly | 4.6k | |
| Web server | 4.4k | the console and its terminal stream |
| Guard and hooks | 3.4k | 1.6k of it the shell reader |
| MCP, launchd service, run, self-exec, help | 2.0k | |

### 7.2 Where it came from

Fact (`git diff --numstat v0.30.0 HEAD`, 11-08 to today): the non-test Go grew by 52k lines, and each large part is a
feature on record in `docs/decisions.md`.

| Growth | Lines | Decision |
|---|---:|---|
| Conformance harness (live probes of each CLI and terminal) | +10.7k | follows every kind and terminal below |
| Serve core | +8.8k | the web's control, interrupt, owner prompts, question handling |
| Terminals: hc +3.3k, Rex +2.5k, herdr +1.5k, the hc layout +0.9k | +8.2k | hc 11-20, Rex 11-25, the Terminal view 12-07 |
| Web server | +3.7k | the console 12-03 to 12-07 (the page itself is 18.8k lines of TypeScript and Svelte) |
| Kinds: agy +1.5k, pi +0.8k, and claude, codex, opencode moved out of the bridge | +5.3k | 11-22, 11-28 |
| CLI, launch, bridge, checks, config, project, testkit | +11k | spread over the same features |

### 7.3 Essential and accidental

Opinion: the size is breadth, not mess. It is a matrix (five CLIs by three terminals by start, trim, hooks, inbox,
dialogs, status), and every cell is verified against tools that update themselves under obor
(`docs/observations.md:61`).

What one more of each costs, all in (the adapter or kind, its tests, its fake, its live probes):

- **A terminal: 5k to 9k lines.** herdr about 9.2k (2.8k adapter, 1.5k fake, 3.9k tests, 1.0k probes), hc about 8.5k
  with its layout, Rex about 5.0k. Together about 23k.
- **A kind: 3k to 5k lines.** agy about 5k and pi about 4.8k (`cleanup-verdict.md:186, 194`), OpenCode about 4.5k with
  its JS, Claude about 3.1k, Codex about 2.7k. Together about 20k.

That is about 43k lines for the variety alone, before its share of launch, setup and config. It is essential to the
feature set the owner chose and keeps (kinds: owner 12-09).

The three adapters are not copies of each other: they implement the same 35 or so port methods (`Panes`, `Place`,
`Start`, `Attach`, `Fit`, `SendKeys`, `Screen`, `Subscribe`, …) against three different APIs (a socket protocol, a
core with streams, a CLI).

What is accidental, as far as anyone has found:

- **The cleanup list is nearly spent.** List A ran on 12-08 and 12-09 (T-2012 to T-2020, and T-2021 to T-2033 for
  tests): since the verdict the Go tree lost 3.1k production and 1.7k test lines and gained 1.4k and 0.6k.
- **What is left of it, without B4 and B6, is about 2k lines**: `obor answer` (B5, ~1.1k), the History prompt box
  (B7, ~300 web), two unused routes (B8, ~200), integration verbs (B9, ~300), the installer's legacy branch (A4,
  ~100), two config keys (B1, B2, ~40). The Docs page (B10, ~3.9k with tests) stays by the owner's word. That is
  under 1% of the 253k Go lines.
- **Go's ceremony** is measurable: 1,086 `if err != nil` blocks, about 3.3k lines, 5% of the code lines.
- Smaller design twins are on record (`BACKLOG.md` Concerns: History's two shapes of a send, the two readers of a
  dialog frame, the page deciding from state strings). Each is tens to a few hundred lines.

### 7.4 What a rewrite shrinks and what it carries over

| | Go today | The same design in TypeScript (opinion) |
|---|---:|---|
| Shipped | 84.4k (64k code) | 10 to 15% fewer: the error blocks go (3.3k), JSON decoding and some loops get shorter. The matrix, the state machine, the trim rules and the guard are the same size |
| Tests | 147.3k | about the same. A rig, a fake and an assertion port one for one |
| Test support | 21.8k | the same. The probes drive the same CLIs |
| Page | 18.8k | the same |

So a port of the same design moves 253k Go lines to about 240k TypeScript lines. A rewrite with a redesign would
shrink more, but then the redesign is what shrinks it, and that work is open in Go at a fraction of the risk. The
one earlier rewrite went the other way: 12k planned, 106k now (`docs/decisions.md:512`), because features were added,
not because of the language.

### 7.5 What shrinks it in Go, with every feature kept

Opinion, by yield. I give a number only where something was measured.

| # | Lever | Yield | Evidence |
|---|---|---|---|
| 1 | **The rest of the cleanup list** (B1, B2, B5, B7, B8, B9, A4) | ~2k | 7.3 |
| 2 | **Tests above the terminal port run on a port fake, not on a fake herdr server.** `herdrtest` (1.5k) is imported by 25 test files outside the adapter, 16 of them in `cmd/obor`: CLI and setup tests reach the terminal through herdr's socket shape. A port-level fake (the app rig already has one) lets each adapter's fake stay inside its adapter | not measured; hundreds to low thousands, and it removes the herdr shape from tests of hc and Rex projects | the 11-08 target, `architecture-target.md` §2b |
| 3 | **The conformance harness as data.** 14.9k lines, one file per kind (agy 1,248, pi 939, Claude 859, OpenCode 826, Codex 466) and per terminal (hc 1,017, herdr 905, Rex 490). If the kinds' probes are one ladder with per-kind rows, a table could carry them | not measured: one researcher pass to count the shared steps before any task | file sizes only |
| 4 | **Test weight by tables, as mechanisms are touched; no cut campaign.** `internal/app` has 860 tests at 62 lines each and 8.1k lines of rig files. Cutting by coverage took eight tasks and three restore tasks; the whole cleanup wave's net was 1.1k test lines, and was stopped (`docs/observations.md:8-10`). Change rule 6 already names the way: a rule's test is one table, and deleting a mechanism prunes its tests | no figure promised | `docs/decisions.md:220`: "Test cuts buy time, not lines" |
| 5 | **The number of terminals (a product choice, not a simplification).** herdr gets security updates only and hc is its makers' focus (owner 12-08). When the projects on herdr have moved, the herdr adapter, its fake, tests and probes are about 9k lines that no project uses | ~9k, on the owner's timing; counted as zero now | 7.3 |

Not levers: the serve core (a package boundary there "cuts nothing", `docs/research/internal-app-split.md` §3); the
guard's shell reader; the kinds (owner 12-09); drive, land and tell-lead (owner 12-09).

**Reading for the owner.** With every feature kept, levers 1 to 4 are a few percent of the tree. The size follows
from what obor supports, and the only large lever is how many terminals and CLIs it supports. Size is also not the
cost that hurts: the cost is how many places one change has to touch, and how long the gate runs. Both are already
tracked (the change rules, `tests/budget.json`), and neither depends on the language.

Two checks keep it from growing back unseen: `deadcode -test` runs in the nightly since T-2013, and the verdict's
second one (every capture file is named by some test, `cleanup-verdict.md:258-261`) is worth its small task.

## Owner decisions

- **D1. Go stays, no rewrite, no TypeScript plugin layer now.** Recommended.
- **D2. Name the first mod.** What is the first thing you want to add to obor without a release? It gets built as a
  TypeScript script on today's points, and its gaps decide the next point (steps 2 to 4 of the recommendation).
- **D3. Integration verbs (B9) and external kind commands (B13).** If D2 gets an answer, both stay: they are the
  plugin door. If you want no mods for now, B9 goes as recommended on 12-08 and B13 stays (the kit's kinds share its
  protocol).

## Concerns

- Two thirds of a hook's 30 ms is the bash shim, not the Go binary (section 5). Not this question; worth one look if
  hook time under load ever matters, since flaky reds track load (`docs/observations.md:35`).
- If shared types between the page and serve are the pain behind this question, generating the page's types from the
  Go structs is a small task (11-05 advice, item 7) and needs no runtime change.

## Not verified

- That the guard's parser has a workable TypeScript replacement: no WASM build of `mvdan.cc/sh` or other grammar was
  installed or timed.
- Bun as a daemon over days (memory growth of a long-running serve); `process.execve` for the in-place restart;
  `flock` through FFI.
- The 74k-line bundle is synthetic (tables and small functions); a real port's start time may differ either way.
- Claude Code's runtime is from Anthropic's public statements (`strings` could not read the binary). Codex's reasons
  are from news coverage of OpenAI's 2025 announcement, not the announcement itself:
  [InfoQ](https://www.infoq.com/news/2025/06/codex-cli-rust-native-rewrite),
  [DevClass](https://www.devclass.com/ai-ml/2025/06/02/nodejs-frustrating-and-inefficient-openai-rewrites-ai-coding-tool-in-rust/1619589).
  Bun's compile behaviour: [Bun docs](https://bun.com/docs/bundler/executables).
- The week estimates in 3.4 are judgment, not a measured rate of porting.
- Section 7: the "10 to 15% fewer shipped lines" of a port is an estimate from the measured error blocks plus
  judgment; no package was ported to check it. The yields of levers 2 and 3 were not measured (I read file sizes and
  import lists, not the probes' bodies). The per-terminal and per-kind totals add my line counts to the verdict's
  figures and are rounded. Whether the capture-file check exists already was not looked up.
- What Claude Code's newer in-process extension forms offer; the table in section 4 describes only what obor uses.
